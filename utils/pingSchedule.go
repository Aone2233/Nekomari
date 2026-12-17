package utils

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
	"github.com/Aone2233/nekomari/internal/scheduler"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	logger "github.com/Aone2233/nekomari/utils/log"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
)

// PingTaskManager 管理定时器和任务
type PingTaskManager struct {
	mu        sync.Mutex
	tasks     map[int][]scheduledPingTask
	scheduler pingScheduler
	pinned    *pinnedPingExecutor
}

type scheduledPingTask struct {
	task     models.PingTask
	rotation atomic.Uint64
}

type pingScheduler interface {
	AddContextFunc(string, string, bool, scheduler.Func) error
	RemovePrefix(string)
}

type defaultPingScheduler struct{}

func (defaultPingScheduler) AddContextFunc(name, spec string, immediate bool, fn scheduler.Func) error {
	return scheduler.AddContextFunc(name, spec, immediate, fn)
}

func (defaultPingScheduler) RemovePrefix(prefix string) { scheduler.RemovePrefix(prefix) }

var manager = newPingTaskManager(defaultPingScheduler{}, agent_runtime.DispatchPinnedPing)

// NewPingTaskManagerWithScheduler creates an isolated schedule with an
// explicitly supplied dispatcher.
func NewPingTaskManagerWithScheduler(s *scheduler.Manager, pinned func(context.Context, string, models.PingTask) error) *PingTaskManager {
	if s == nil {
		s = scheduler.NewManager()
	}
	return newPingTaskManager(s, pinned)
}

func newPingTaskManager(s pingScheduler, dispatch func(context.Context, string, models.PingTask) error) *PingTaskManager {
	m := &PingTaskManager{tasks: make(map[int][]scheduledPingTask), scheduler: s}
	if dispatch != nil {
		m.pinned = newPinnedPingExecutor(dispatch, pinnedScheduleParallelism)
	}
	return m
}

// Stop cancels future firings and in-flight work for this manager's scheduler.
func (m *PingTaskManager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduler.RemovePrefix("ping:")
	m.tasks = make(map[int][]scheduledPingTask)
}

// Reload 重载时间表
func (m *PingTaskManager) Reload(pingTasks []models.PingTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.scheduler.RemovePrefix("ping:")
	m.tasks = make(map[int][]scheduledPingTask)

	// 按Interval分组任务
	taskGroups := make(map[int][]models.PingTask)
	for _, task := range pingTasks {
		if task.Interval <= 0 || int64(task.Interval) > math.MaxInt64/int64(time.Second) {
			logger.Errorf("pingschedule", "task %d has invalid interval %d; skipping", task.Id, task.Interval)
			continue
		}
		taskGroups[task.Interval] = append(taskGroups[task.Interval], task)
	}

	// 为每个唯一的Interval创建协程
	for interval, group := range taskGroups {
		interval := interval
		tasks := make([]scheduledPingTask, len(group))
		for i, task := range group {
			tasks[i].task = task
			tasks[i].task.Clients = append(models.StringArray(nil), task.Clients...)
		}
		m.tasks[interval] = tasks
		if err := m.scheduler.AddContextFunc(fmt.Sprintf("ping:%d", interval), scheduler.Every(time.Duration(interval)*time.Second), false, func(ctx context.Context) {
			// 一次调度共用一份地址族信息：地址族是这一批任务的共同输入，逐任务
			// 查询会让 N 个任务产生 N 次 clients 全表读取。
			addresses := newClientAddressLookup()
			// G9: one probe per target per node. Plan the cycle first, dispatch only
			// the leaders, and let the result path write the followers.
			cycle := make([]models.PingTask, 0, len(tasks))
			for i := range tasks {
				cycle = append(cycle, tasks[i].task)
			}
			fanoutSkip, fanoutTickets := m.planFanout(cycle, interval)
			var work sync.WaitGroup
			for i := range tasks {
				entry := &tasks[i]
				work.Add(1)
				go func() {
					defer work.Done()
					m.executePingTaskTracked(ctx, entry.task, addresses, &entry.rotation, &work, fanoutSkip, fanoutTickets)
				}()
			}
			// The scheduler can only drain work that its callback owns. Pinned
			// dispatch workers join this same scope before their parent returns.
			work.Wait()
		}); err != nil {
			return err
		}
	}

	// 配置加载时汇报一次因地址族被跳过的节点。放在这里而不是每次调度里：调度是
	// 秒级的，逐次打印会刷满日志，而这是配置属性，配置不变就不会变。
	for _, note := range describeFamilySkips(pingTasks) {
		logger.Infof("pingschedule", "[family-skip] %s", note)
	}

	return nil
}

// executePingTask 执行单个PingTask
//
// addresses 是本次调度共享的地址族查询；nil 表示自己查一次。
func executePingTask(ctx context.Context, task models.PingTask, addresses *clientAddressLookup) {
	manager.executePingTask(ctx, task, addresses, new(atomic.Uint64))
}

func (m *PingTaskManager) executePingTask(ctx context.Context, task models.PingTask, addresses *clientAddressLookup, rotation *atomic.Uint64) {
	m.executePingTaskTracked(ctx, task, addresses, rotation, nil, nil, nil)
}

func (m *PingTaskManager) executePingTaskTracked(ctx context.Context, task models.PingTask, addresses *clientAddressLookup, rotation *atomic.Uint64, work *sync.WaitGroup, fanoutSkip map[string]struct{}, fanoutTickets map[string]string) {
	// A partial deployment or imported future configuration must not send a
	// family-pinned hostname to a legacy Agent, which ignores unknown fields.
	if task.TargetFamily != "" {
		if m.pinned != nil && (task.TargetFamily == "ipv4" || task.TargetFamily == "ipv6") {
			m.pinned.dispatchTaskTracked(ctx, task, rotation, work)
		}
		return
	}
	for _, clientUUID := range targetPingClientUUIDs(task, addresses) {
		// A follower of this cycle's fan-out is measured by its leader, so it is
		// not dispatched on its own.
		key := fanoutSkipKey(clientUUID, task.Id)
		if _, skip := fanoutSkip[key]; skip {
			continue
		}
		select {
		case <-ctx.Done():
			// Context was canceled, stop sending pings.
			return
		default:
			// Context is still active, continue.
		}

		params := v2.PingParams{
			TaskID:              task.Id,
			Type:                task.Type,
			Target:              task.Target,
			Reference:           task.Reference,
			ProbeAttempts:       task.ProbeAttempts,
			ProbeSpacingMS:      task.ProbeSpacingMS,
			ProbeTimeoutMS:      task.ProbeTimeoutMS,
			HTTPMode:            task.HTTPMode,
			HTTPExpectedStatus:  task.HTTPExpectedStatus,
			HTTPProbeMethod:     task.HTTPProbeMethod,
			IPVersionPreference: task.IPVersionPreference,
		}
		// G9: only a planned leader carries the cycle's ticket. The Agent echoes
		// it so a delayed result cannot consume the next cycle's followers; an
		// old Agent ignores the unknown field and still matches by (node, task).
		if ticket := fanoutTickets[key]; ticket != "" {
			params.Ticket = ticket
		}
		dispatchProbe(clientUUID, params)
	}
}

// targetPingClientUUIDs 根据任务配置计算本次调度需要下发的在线服务器列表。
//
// 会剔除【地址族不匹配】的节点：目标是 IPv4 字面量时，纯 IPv6 节点永远不可能成功，
// 下发只会换来一条恒定的 100% 丢包曲线，看起来像目标故障，实际是结构上做不到。
// 域名目标不筛选——由 agent 自行解析，可能双栈。
//
// addresses 由调用方在一次调度内共享（见 clientAddressLookup）；nil 表示本次调用
// 自己查一次库。
func targetPingClientUUIDs(task models.PingTask, addresses *clientAddressLookup) []string {
	family := pingTargetFamily(task.Target)
	if family == familyAny {
		return task.Clients
	}

	// 共享一次批量查询，而不是每个节点查一次库。
	byUUID, err := addresses.addresses()
	if err != nil {
		// 拿不到地址就不筛选：多下发一次远好过把正常节点排除掉。
		return task.Clients
	}

	keep, _ := filterClientsByTargetFamily(task.Clients, byUUID, family)
	return keep
}

// describeFamilySkips 在重载时间表时汇报被跳过的节点，只在配置变化时打印一次。
//
// 放在 Reload 而不是每次调度里：调度是秒级的，逐次打印会把日志刷满；而"哪些节点
// 因为地址族被跳过"是配置属性，配置不变就不会变。
func describeFamilySkips(pingTasks []models.PingTask) []string {
	needsAddresses := false
	for _, task := range pingTasks {
		if task.TargetFamily == "" && pingTargetFamily(task.Target) != familyAny {
			needsAddresses = true
			break
		}
	}
	if !needsAddresses {
		return nil
	}
	// 跳过判断和下面的名字映射共用一份地址族信息：原来这里会查两次 clients。
	addresses := newClientAddressLookup()
	byTask, err := pingTasksFamilySkips(pingTasks, addresses)
	if err != nil {
		return nil
	}
	byUUID, _ := addresses.addresses()
	nameOf := make(map[string]string, len(byUUID))
	for uuid, c := range byUUID {
		nameOf[uuid] = c.Name
	}

	var notes []string
	for _, task := range pingTasks {
		skipped := byTask[task.Id]
		if len(skipped) == 0 {
			continue
		}
		names := make([]string, 0, len(skipped))
		for _, uuid := range skipped {
			if n, ok := nameOf[uuid]; ok {
				names = append(names, n)
			} else {
				names = append(names, uuid[:min(8, len(uuid))]+" (removed)")
			}
		}
		fam := "IPv4"
		if pingTargetFamily(task.Target) == familyIPv6 {
			fam = "IPv6"
		}
		notes = append(notes, fmt.Sprintf("task %d (%s, %s target %s): skipping %s",
			task.Id, task.Name, fam, task.Target, strings.Join(names, ", ")))
	}
	return notes
}

// PingTasksFamilySkips 返回每个任务里会因地址族不匹配而被跳过的节点 UUID。
//
// 供管理界面标注：让用户看到"这个节点被跳过了"，而不是只发现某条曲线没有数据。
// 与实际调度共用 filterClientsByTargetFamily，所以界面显示的和真正下发的不会分叉。
func PingTasksFamilySkips(pingTasks []models.PingTask) (map[uint][]string, error) {
	return pingTasksFamilySkips(pingTasks, newClientAddressLookup())
}

func pingTasksFamilySkips(pingTasks []models.PingTask, addresses *clientAddressLookup) (map[uint][]string, error) {
	out := make(map[uint][]string)
	needsAddresses := false
	for _, task := range pingTasks {
		if task.TargetFamily == "" && pingTargetFamily(task.Target) != familyAny {
			needsAddresses = true
			break
		}
	}
	if !needsAddresses {
		return out, nil
	}
	byUUID, err := addresses.addresses()
	if err != nil {
		return nil, err
	}

	for _, task := range pingTasks {
		if task.TargetFamily != "" {
			continue // Pinned probes do not use legacy node-address filtering.
		}
		family := pingTargetFamily(task.Target)
		if family == familyAny {
			continue // 域名目标不筛选
		}
		_, skipped := filterClientsByTargetFamily(task.Clients, byUUID, family)
		if len(skipped) > 0 {
			out[task.Id] = skipped
		}
	}
	return out, nil
}

// ReloadPingSchedule 加载或重载时间表
func ReloadPingSchedule(pingTasks []models.PingTask) error {
	return manager.Reload(pingTasks)
}

// dispatchProbe is the seam the fan-out fixture counts dispatches with; the
// panel always dispatches through the agent runtime.
var dispatchProbe = agent_runtime.DispatchPing

// fanoutSlack is how long past one interval a planned entry may still answer a
// result: long enough for a slow probe, short enough that a lost leader result
// cannot bleed into the next cycle.
const fanoutSlack = 10 * time.Second

// fanoutSkipKey identifies one (node, task) pair in a cycle's skip set.
func fanoutSkipKey(client string, taskID uint) string {
	return client + "\x00" + strconv.FormatUint(uint64(taskID), 10)
}

// unionTaskClients is the candidate node list for one interval's plan.
func unionTaskClients(tasks []models.PingTask) []string {
	seen := make(map[string]struct{}, len(tasks))
	out := make([]string, 0, len(tasks))
	for _, task := range tasks {
		for _, client := range task.Clients {
			if _, ok := seen[client]; ok {
				continue
			}
			seen[client] = struct{}{}
			out = append(out, client)
		}
	}
	return out
}

// planFanout records, for one interval cycle, which task on which node measures
// a probe and which tasks reuse that measurement. It returns the skip set the
// per-task dispatch consults, so a follower is never probed twice, and the
// per-leader tickets attached to those dispatches.
//
// The entry is keyed by (node, leader) and lives for one interval plus a small
// slack. The ticket on the dispatch lets a new Agent's echoed result prove it
// belongs to this cycle; an old Agent ignores the field and reports no ticket,
// which the result path still accepts with the pre-ticket (node, leader) match.
func (m *PingTaskManager) planFanout(tasks []models.PingTask, interval int) (map[string]struct{}, map[string]string) {
	if len(tasks) < 2 || interval <= 0 {
		return nil, nil
	}
	logFanoutOnce.Do(func() {
		fanout.Logf = func(format string, args ...any) { logger.Infof("pingschedule", format, args...) }
	})
	now := time.Now()
	if expired := fanout.Default.Sweep(now); expired > 0 {
		fanout.AddExpired(expired)
	}
	groups := PlanProbeGroups(tasks, unionTaskClients(tasks))
	if len(groups) == 0 {
		fanout.LogCounters(now, time.Minute)
		return nil, nil
	}
	byID := make(map[uint]models.PingTask, len(tasks))
	for _, task := range tasks {
		byID[task.Id] = task
	}
	expires := now.Add(time.Duration(interval)*time.Second + fanoutSlack)
	skip := make(map[string]struct{}, len(groups))
	tickets := make(map[string]string, len(groups))
	for _, group := range groups {
		leader, ok := byID[group.Leader]
		if !ok {
			continue
		}
		identity, ok := ProbeIdentityOf(leader)
		if !ok {
			continue
		}
		pending := 1
		if identity.Reference != "" {
			pending = 2 // main target plus the reference point
		}
		ticket := newFanoutTicket()
		if !fanout.Default.Plan(fanout.Key{Client: group.Client, Leader: group.Leader}, identity.Key(), group.Followers, expires, pending, ticket) {
			continue
		}
		fanout.AddDispatched()
		tickets[fanoutSkipKey(group.Client, group.Leader)] = ticket
		for _, follower := range group.Followers {
			skip[fanoutSkipKey(group.Client, follower)] = struct{}{}
		}
	}
	fanout.LogCounters(now, time.Minute)
	return skip, tickets
}

// fanoutTicketCounter backs the fallback when crypto/rand is unavailable. A
// ticketed result only needs to be unique within this process's ledger.
var fanoutTicketCounter atomic.Uint64

// newFanoutTicket returns one per-dispatch correlation token. crypto/rand
// failing is not a reason to skip the cycle: the counter still separates
// concurrent dispatches in this process.
func newFanoutTicket() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return "fanout-" + strconv.FormatUint(fanoutTicketCounter.Add(1), 10)
}

// logFanoutOnce installs the panel logger on the fan-out counters once.
var logFanoutOnce sync.Once
