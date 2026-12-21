package netstatic

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/host"
	gnet "github.com/shirou/gopsutil/v4/net"
)

/*
统计每个网卡的流量情况，保存最近DataPreserveDay天的数据，每DetectInterval秒采集一次

默认保存到当前目录下的net_static.json文件中
net_static.json 中有字段 config，表示当前的配置，如果没有则使用默认值
unix时间戳，单位秒

所有操作都尽可能在内存中完成，避免频繁的IO操作

只有在启动、停止和保存时，才会进行文件的读写操作
*/
// legacyDetectInterval 是旧版本的 DefaultDetectInterval。存量 net_static.json 的 config 里
// 记着 detect_interval=2，agent 从不下发这个字段（cmd/root.go 只下发 Nics），所以它只是当时
// 默认值的残留；见 migrateConfig。
const legacyDetectInterval = 2.0

// netStaticConfigVersion 当前配置代次。没有 config_version 字段的文件属于第 1 代。
const netStaticConfigVersion = 2

var (
	DefaultDataPreserveDay = 31.0 // in days，保存最近多少天的数据，过期数据会被删除
	// in seconds，采集间隔。落盘时 flushCacheLocked 会把 SaveInterval 窗口内的样本合并成一个桶，
	// 所以比 SaveInterval 细得多的采集间隔换不到任何分辨率，只换来 /proc/net/dev 的读取次数：
	// 2 秒 = 43200 次/天/节点，30 秒 = 2880 次/天/节点。取 30 秒（600 秒桶的 1/20），
	// 一个桶里因计数器重置最多丢一个采集间隔的流量（≤5%），并留出 20 个样本/桶的余量，
	// 避免采集与保存 tick 相邻时把桶拉空。
	DefaultDetectInterval = 30.0
	DefaultSaveInterval   = 60.0 * 10 // in seconds，写入到磁盘的间隔，避免大量IO操作，保存到文件的间隔也是这个值，而不是DetectInterval
	// DefaultRewriteInterval in seconds，两次整体重写 net_static.json 之间的最小间隔。
	// saveToFileLocked 每次都要把 31 天的全量数据重新序列化一遍（OC424 实测单网卡 216644 字节），
	// 按 SaveInterval 每 600 秒写一次是 144 次/天/节点；限流到 1800 秒后是 48 次/天/节点。
	// 代价是最多 3 个桶（30 分钟）只存在于内存，进程被 SIGKILL 时丢失；报表路径读的是内存，
	// 不受影响，Stop() 仍然无条件落盘。
	DefaultRewriteInterval = 60.0 * 30
	SaveFilePath           = "./net_static.json"
)

var (
	staticCache map[string][]TrafficData // key: interface name，统计缓存，当前没有被保存到文件中的，间隔DetectInterval，触发保存时，合并所有的tx/rx数据，以SaveInterval，写入到文件中，随后清空缓存
	config      NetStaticConfig
)

// NetStatic 网卡流量统计数据
type NetStatic struct {
	Interfaces map[string][]TrafficData `json:"interfaces"` // key: interface name
	Config     NetStaticConfig          `json:"config"`
	// LastCounters 记录上一次采集到的累计字节数，随账本一起落盘。
	//
	// 它为什么必须落盘：增量是 `当前 - 上次`，而"上次"原先只存在内存里。进程一重启，
	// 基线就没了，重启后第一次采样拿到的是一个**已经很高的累计值**，而基线是零 —— 于是
	// 整个累计量被当成一个采样间隔的增量。现场证据：一台节点在 agent 启动的那一分钟上报了
	// 单点 59.5 GB（真实速率约 7 GB/天，接口自开机累计仅 187 MB），把面板"今日流量"
	// 从 7 GB 抬到 160 GB。sampleOnceLocked 现在还会核对数值是否可信（见
	// plausibleDeltaBytes），这条字段是让重启后仍有基线可用，而不是只能丢弃一个间隔。
	LastCounters map[string]CounterSample `json:"last_counters,omitempty"`
	// Cycles 是按"计费周期"累计的流量，每张网卡一份，随账本一起落盘。
	//
	// ## 为什么不能用 Interfaces 求和代替
	//
	// 原先的周期累计是"对账本里 [重置日, 现在] 的样本求和"，而 `purgeExpiredLocked` 会按
	// `DataPreserveDay` 删除样本。于是**周期长度一旦超过保留天数，累计值就会自己变小** ——
	// 而"变小"在下游被解读成计数器重置，让面板把整个累计值当成一次增量记下来。现场证据：
	// 一台配置 `--month-rotate 9` 的节点（重置日距今 19 天）在 06:12 与 09:58 各上报了
	// 一次 41 GB 的单点读数，而该网卡自开机累计只有 0.29 GB。
	//
	// 累加器在采样时就地把增量累加进去，**与样本是否还在账本里无关**，所以周期累计不再依赖
	// TTL 保留期。它同时也是"今天用了多少"的来源：周期累计在一天内的增量就等于当天的流量，
	// 不需要再按样本求和 —— 后者正是把累计值按采样次数反复累加的错法。
	//
	// 只由 `Clear` 与显式重置清零，不随 TTL 裁剪变化。
	Cycles map[string]CycleTraffic `json:"cycles,omitempty"`
}

// CycleTraffic 是一张网卡自"上次计费周期重置日"以来的累计流量。
type CycleTraffic struct {
	Tx uint64 `json:"tx"`
	Rx uint64 `json:"rx"`
	// ResetDay 是这份累计所对应的重置日（unix 秒，当天 00:00）。它与当前的期望重置日不一致时，
	// 说明跨过了计费周期，累计要从零重新开始 —— 这个判断放在采样路径上做，因为它必须发生在
	// 任何读取之前，否则跨周期后的第一次读取会看到上一个周期的旧值。
	ResetDay uint64 `json:"reset_day"`
	// StartedAt 是本累加器开始记账的时刻（unix 秒）。
	//
	// 读取时用它把账本样本切成两段：**早于**它的样本累加器没见过，需要补上；**不早于**它的样本已经
	// 计入累加器，再加就重复。没有这条边界，两者相加必然重复计算。
	StartedAt uint64 `json:"started_at,omitempty"`
}

// cycleResetDay 返回给定时刻所属周期的重置日（unix 秒）。day==0 表示不按周期统计。
//
// 与 `utils.GetLastResetDate` 同一语义，但这里只需要一个可比较的日期戳，所以不引入依赖。
func cycleResetDay(monthRotate int, at time.Time) uint64 {
	if monthRotate <= 0 {
		return 0
	}
	year, month, _ := at.Date()
	day := monthRotate
	if day > 28 {
		// 没有哪个月有 29~31 号都存在的保证，取 28 保证每个月都有这一天；
		// 与 utils.GetLastResetDate 的边界处理保持一致。
		day = 28
	}
	candidate := time.Date(year, month, day, 0, 0, 0, 0, at.Location())
	if candidate.After(at) {
		// 本月的重置日还没到，用上个月的
		candidate = time.Date(year, month-1, day, 0, 0, 0, 0, at.Location())
	}
	return uint64(candidate.Unix())
}

// CounterSample 是一次采集到的累计值，以及读到它的时刻（unix 秒）。
// 时刻是判断"增量是否可信"的依据：增量的上限随时间线性增长。
type CounterSample struct {
	Tx uint64 `json:"tx"`
	Rx uint64 `json:"rx"`
	At uint64 `json:"at"`
}

type NetStaticConfig struct {
	DataPreserveDay float64  `json:"data_preserve_day"`        // in days，保存最近多少天的数据，过期数据会被删除
	DetectInterval  float64  `json:"detect_interval"`          // in seconds，采集间隔
	SaveInterval    float64  `json:"save_interval"`            // in seconds，写入到磁盘的间隔，避免大量IO操作
	Nics            []string `json:"nics"`                     // 仅监控指定的网卡名称列表，空表示监控所有网卡
	ConfigVersion   int      `json:"config_version,omitempty"` // 这份配置是哪一代默认值写出来的，用于迁移
	// MonthRotate 是计费周期的重置日（1-28）。0 表示不按周期统计。
	//
	// 它必须在这里，而不是只由调用方按 `GetTotalTrafficBetween(重置日, 现在)` 使用：重置日决定了
	// 周期账本何时归零（见 accumulateCycleLocked），而那件事必须发生在采样路径上。由调用方传日期的
	// 做法还让累计依赖账本保留期，这是错误的来源之一。
	MonthRotate int `json:"month_rotate,omitempty"`
}

type TrafficData struct {
	Timestamp uint64 `json:"timestamp"`
	Tx        uint64 `json:"tx"` // 第n与n-1次采集的差值
	Rx        uint64 `json:"rx"` // 第n与n-1次采集的差值
}

var (
	mu           sync.RWMutex
	running      bool
	detectTicker *time.Ticker
	saveTicker   *time.Ticker
	stopCh       chan struct{}

	// 内存持久区（与文件内容一致，但仅在启动、保存、停止时与磁盘交互）
	store NetStatic

	// storeDirty 表示内存中的 store 自上次成功落盘后是否变过（新桶、过期清理、整体替换等）。
	// 没变过就没必要把整个文件重写一遍。
	storeDirty bool

	// lastWriteUnix 上次成功落盘的时间，用于限流整体重写（见 DefaultRewriteInterval）
	lastWriteUnix uint64

	// 上次采集到的累计字节数（用于计算 delta）。初值从账本恢复，见
	// NetStatic.LastCounters：重启后丢基线正是把累计值当增量上报的成因。
	lastCounters = map[string]CounterSample{}
)

func nowUnix() uint64 { return uint64(time.Now().Unix()) }

// isNicAllowed 判断网卡是否在监控白名单内；当未配置白名单（空切片或nil）时，允许所有网卡
func isNicAllowed(name string) bool {
	if len(config.Nics) == 0 {
		return true
	}
	for _, n := range config.Nics {
		if n == name {
			return true
		}
	}
	return false
}

func ensureInitLocked() {
	if store.Interfaces == nil {
		store.Interfaces = make(map[string][]TrafficData)
	}
	if staticCache == nil {
		staticCache = make(map[string][]TrafficData)
	}
	if config.DataPreserveDay == 0 {
		config.DataPreserveDay = DefaultDataPreserveDay
	}
	if config.DetectInterval == 0 {
		config.DetectInterval = DefaultDetectInterval
	}
	if config.SaveInterval == 0 {
		config.SaveInterval = DefaultSaveInterval
	}
}

func loadFromFileLocked() error {
	// 读完盘之后内存状态至少要落盘一次：配置可能被迁移过（见 migrateConfig），
	// 坏文件也会在这一轮被一份干净的文件替换掉。
	storeDirty = true

	// 不存在则用默认配置
	f, err := os.Open(SaveFilePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ensureInitLocked()
			store.Config = configOrDefault(config)
			loadCycleStateLocked()
			return nil
		}
		return err
	}
	// 显式关闭而不是 defer：下面的损坏分支要把这个文件改名成 .bak，而 Windows 不允许改名一个
	// 还打开着的文件 —— 那里的失败原先被丢弃，于是"留下坏账本"这件事在 Windows 上从未发生过。
	data, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		return err
	}
	if len(data) == 0 {
		ensureInitLocked()
		store.Config = configOrDefault(config)
		loadCycleStateLocked()
		return nil
	}
	var ns NetStatic
	if err := json.Unmarshal(data, &ns); err != nil {
		// 文件损坏不阻塞使用，但**不能静默**：原先这里只把文件改名成 .bak 就从零开始，于是这个
		// 周期的累计在面板上归零，而且没有任何痕迹说明它是丢了而不是用完了。日志与旁文件各补一半：
		// 一行说清发生了什么，loadCycleStateLocked 把周期累计从另一份文件接回来。
		log.Println("netstatic: the traffic ledger is unreadable, keeping it as",
			SaveFilePath+".bak", "and restarting the sample ledger from zero:", err)
		if rerr := os.Rename(SaveFilePath, SaveFilePath+".bak"); rerr != nil {
			log.Println("netstatic: cannot keep the unreadable ledger beside the new one:", rerr)
		}
		ensureInitLocked()
		store.Config = configOrDefault(config)
		loadCycleStateLocked()
		return nil
	}
	store = ns
	config = configOrDefault(ns.Config)
	ensureInitLocked()
	// 恢复上次采集到的累计值。这就是"重启后仍有基线"的那一步：没有它，重启后第一次
	// 采样会把整个累计量当成一个间隔的增量（见 NetStatic.LastCounters 的说明）。
	restoreLastCountersLocked()
	// 旁文件里那两份小状态比主账本更新（每 10 分钟一次 vs 至多 30 分钟一次），主账本损坏时
	// 它们还是本周期累计唯一的副本，所以以旁文件为准。
	loadCycleStateLocked()
	// 启动时清理过期数据
	purgeExpiredLocked()
	return nil
}

// cycleStatePath 是周期状态旁文件的名字，由 SaveFilePath 派生
// （net_static.json → net_static.cycles.json）。
//
// ## 为什么拆成两个文件
//
// 两份数据的大小差三个数量级：账本里是 31 天的样本（OC424 实测单网卡 216644 字节），而周期累计
// 与增量基线只有几百字节。放在同一个文件里意味着"为了让周期累计不丢，必须每 10 分钟重写几百 KB"
// —— 这正是 DefaultRewriteInterval 把它限流到 30 分钟的原因，代价是进程被 SIGKILL（硬断电、OOM、
// 未走 Stop 的容器重启）时最多丢 30 分钟的增量，而面板上显示的正是这个累计值。
// 拆开之后：小的一半每次保存 tick 都落盘（几十字节的写放大），大的一半仍按原节奏重写。
func cycleStatePath() string {
	if strings.HasSuffix(SaveFilePath, ".json") {
		return strings.TrimSuffix(SaveFilePath, ".json") + ".cycles.json"
	}
	return SaveFilePath + ".cycles.json"
}

// cycleState 是账本里"小"的那一半：每张网卡的周期累计，以及算增量用的计数器基线。
type cycleState struct {
	Cycles       map[string]CycleTraffic  `json:"cycles,omitempty"`
	LastCounters map[string]CounterSample `json:"last_counters,omitempty"`
	// WrittenAt 是这份旁文件的写入时刻，只用于排查"哪一份更新"。
	WrittenAt uint64 `json:"written_at"`
}

// bootTime 返回主机开机时刻（unix 秒），用来判断一个跨了空档的计数器差值是否跨越了一次重启。
// 测试替换它；生产读 gopsutil 的 host.BootTime（Linux 上是 /proc/stat 的 btime）。
var bootTime = func() (uint64, error) { return host.BootTime() }

// restoreLastCountersLocked 把账本里的基线搬回内存。
//
// At 缺失（旧账本没有这个字段）时保留 0，让 plausibleDelta 以"没有流逝时间"为由拒绝
// 第一次增量 —— 宁可丢一个间隔，也不能拿一个来路不明的基线去算差值。
//
// lastWriteUnix 归零是这一步的一半，不是附带效果：启动时落盘的文件写于**基线还空着**
// 的时候，而 shouldRewriteFileLocked 会把那次落盘当成"刚写过"，于是真正的基线要等一个
// 完整重写周期（默认 30 分钟）才可能落盘。归零让下一次保存 tick 立刻把它写下去 ——
// 现场第一次部署就是这样：账本在 12:41 被写过（空基线），14 分钟后读到的仍是没有基线的
// 版本，而修复看起来"没生效"。
func restoreLastCountersLocked() {
	lastCounters = make(map[string]CounterSample, len(store.LastCounters))
	for name, sample := range store.LastCounters {
		lastCounters[name] = sample
	}
	// 内存里的基线还没有对应的文件内容，下一次保存必须落盘。
	lastWriteUnix = 0
}

// snapshotLastCountersLocked 复制内存基线，供落盘使用。
//
// 复制而不是直接把 map 交给 store：落盘之后采集还会继续改 lastCounters，共享同一个 map
// 会让"内存中的基线"和"文件里的基线"变成一份东西，purgeExpiredLocked 之类的清理一旦
// 动它，文件内容就跟着变了。
func snapshotLastCountersLocked() map[string]CounterSample {
	if len(lastCounters) == 0 {
		return nil
	}
	out := make(map[string]CounterSample, len(lastCounters))
	for name, sample := range lastCounters {
		out[name] = sample
	}
	return out
}

// snapshotCyclesLocked 复制周期累计，理由与 snapshotLastCountersLocked 相同：落盘之后采样还会
// 继续累加，共享同一个 map 会让"文件里的累计"跟着内存一起变。
func snapshotCyclesLocked() map[string]CycleTraffic {
	if len(store.Cycles) == 0 {
		return nil
	}
	out := make(map[string]CycleTraffic, len(store.Cycles))
	for name, entry := range store.Cycles {
		out[name] = entry
	}
	return out
}

// saveCycleStateLocked 把周期状态写进旁文件（tmp + rename，与主账本同样的原子性）。
func saveCycleStateLocked() error {
	path := cycleStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(cycleState{
		Cycles:       snapshotCyclesLocked(),
		LastCounters: snapshotLastCountersLocked(),
		WrittenAt:    nowUnix(),
	})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cycleSaveFailureLogged 与 saveFailureLogged 同理：保存是每 SaveInterval 一次，持续失败不能
// 每轮一行，否则一次只读挂载就会把 journal 写爆。
var cycleSaveFailureLogged bool

// persistCycleStateLocked 写旁文件并记录失败，调用方需持有 mu。
func persistCycleStateLocked() {
	err := saveCycleStateLocked()
	if err == nil {
		if cycleSaveFailureLogged {
			cycleSaveFailureLogged = false
			log.Println("netstatic: the cycle ledger is being persisted again after a previous failure")
		}
		return
	}
	if !cycleSaveFailureLogged {
		cycleSaveFailureLogged = true
		log.Println("netstatic: cannot persist the cycle ledger, the billing-cycle total is only in memory (repeats suppressed until it recovers):", err)
	}
}

// loadCycleStateLocked 用旁文件覆盖周期累计与计数器基线。调用方需持有 mu。
//
// 以旁文件为准而不是"谁更新用谁"：主账本写的时候也带着同样的两份数据，所以内容一致时怎么选都
// 一样；不一致时旁文件是更近的那一份（每 SaveInterval 一次，主账本至多 DefaultRewriteInterval
// 一次），而且主账本可能根本读不出来（损坏、被截断、被 SIGKILL 截在半路）。
//
// 读不到或读不懂都只记一行日志、不删文件：下次保存就会覆盖它，而"这一轮数字是丢过的"必须留下
// 痕迹 —— 静默从零开始正是本文件要修的东西（见 docs/SILENT-FAILURES.md）。
func loadCycleStateLocked() {
	path := cycleStatePath()
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Println("netstatic: cannot read the cycle ledger, the billing-cycle total restarts from the sample ledger:", err)
		}
		return
	}
	var st cycleState
	if err := json.Unmarshal(data, &st); err != nil {
		log.Println("netstatic: the cycle ledger is unreadable and will be rewritten from the sample ledger:", path, err)
		return
	}
	if st.Cycles != nil {
		store.Cycles = st.Cycles
	}
	if len(st.LastCounters) > 0 {
		lastCounters = make(map[string]CounterSample, len(st.LastCounters))
		for name, sample := range st.LastCounters {
			lastCounters[name] = sample
		}
	}
}

func saveToFileLocked() error {
	// 确保目录存在
	if err := os.MkdirAll(filepath.Dir(SaveFilePath), 0o755); err != nil {
		return err
	}
	// 写入时带上当前 config
	store.Config = configOrDefault(config)
	// 基线随账本落盘，重启才能接上（见 NetStatic.LastCounters）。
	store.LastCounters = snapshotLastCountersLocked()
	b, err := json.Marshal(store) // 紧凑格式（不缩进）
	if err != nil {
		return err
	}
	tmp := SaveFilePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, SaveFilePath); err != nil {
		return err
	}
	// 落盘成功：内存与文件一致，刷新限流时间戳
	storeDirty = false
	lastWriteUnix = nowUnix()
	return nil
}

// saveFailureLogged 记录「当前这一轮失败是否已经打过日志」。
//
// 保存是每秒级的，磁盘满或文件不可写会一直失败；不做限流的话，一次写不进去会变成
// 每秒一行日志，把 journal 写爆 —— 那本身就是一场事故。
var saveFailureLogged bool

// persistLocked 写盘并记录失败，调用方需持有 mu。
//
// 为什么不能像以前那样直接丢弃返回值：流量统计会静默停止持久化，而第一个症状是
// 重启之后数字不对（或者到套餐上限时才发现），那时已经无从追查是哪一天开始没写进去的。
// 这里只记「每轮失败一条 + 恢复一条」，和面板侧上传清理路径的处理方式一致。
func persistLocked() {
	err := saveToFileLocked()
	if err == nil {
		if saveFailureLogged {
			saveFailureLogged = false
			log.Println("netstatic: traffic ledger is being persisted again after a previous failure")
		}
		return
	}
	if !saveFailureLogged {
		saveFailureLogged = true
		log.Println("netstatic: cannot persist the traffic ledger, traffic history is not being saved (repeats suppressed until it recovers):", err)
	}
}

// shouldRewriteFileLocked 判断这次周期保存是否需要整体重写文件。
// store 没变过就不写；变过也要等离上次落盘至少 DefaultRewriteInterval 秒，
// 避免每 SaveInterval 都把 31 天的全量数据重新序列化一遍。
func shouldRewriteFileLocked(now uint64) bool {
	if !storeDirty {
		return false
	}
	if lastWriteUnix == 0 || DefaultRewriteInterval <= 0 {
		return true
	}
	return now >= lastWriteUnix+uint64(DefaultRewriteInterval)
}

// migrateConfig 把上一代默认值写出来的配置升级到当前代次。
// 第 1 代文件里的 detect_interval=2 是当时的默认值（agent 只会通过 SetNewConfig 下发 Nics，
// 从不主动设置采集间隔），不迁移的话把 DefaultDetectInterval 调大对存量节点完全不生效。
// 只有恰好等于旧默认值时才替换，其它值视为用户/面板的选择，原样保留。
func migrateConfig(c NetStaticConfig) NetStaticConfig {
	if c.ConfigVersion >= netStaticConfigVersion {
		return c
	}
	if c.DetectInterval == legacyDetectInterval {
		c.DetectInterval = DefaultDetectInterval
	}
	c.ConfigVersion = netStaticConfigVersion
	return c
}

func configOrDefault(c NetStaticConfig) NetStaticConfig {
	c = migrateConfig(c)
	if c.DataPreserveDay == 0 {
		c.DataPreserveDay = DefaultDataPreserveDay
	}
	if c.DetectInterval == 0 {
		c.DetectInterval = DefaultDetectInterval
	}
	if c.SaveInterval == 0 {
		c.SaveInterval = DefaultSaveInterval
	}
	return c
}

func purgeExpiredLocked() {
	// 根据 DataPreserveDay 删除过期数据
	ttl := time.Duration(config.DataPreserveDay * 24 * float64(time.Hour))
	cutoff := uint64(time.Now().Add(-ttl).Unix())
	for name, arr := range store.Interfaces {
		// 仅保留 >= cutoff 的数据
		kept := arr[:0]
		for _, td := range arr {
			if td.Timestamp >= cutoff {
				kept = append(kept, td)
			}
		}
		if len(kept) == 0 {
			delete(store.Interfaces, name)
			storeDirty = true
		} else {
			if len(kept) != len(arr) {
				storeDirty = true
			}
			store.Interfaces[name] = kept
		}
	}
}

func safeDelta(cur, prev uint64) uint64 {
	if cur >= prev {
		return cur - prev
	}
	// 处理计数器回绕或重置，视为 0 增量
	return 0
}

// deltaGapLimit 是"上次记录与本次之间的时差"超过多少就拒绝一个区间增量。
//
// 一个桶代表不到一个 SaveInterval 的时间。若基线比这还旧（进程停了很久、或账本被
// 手工搬到了别的机器），把整段累计值记成一个桶会污染日/月统计，而这段时间的数据本来
// 也无法归到某一天。拒绝它并重新取基线，代价是这段时间的流量不计入 —— 与"重启丢一个
// 采集间隔"的既有取舍同向。
func deltaGapLimit() time.Duration {
	limit := time.Duration(DefaultSaveInterval * float64(time.Second))
	if limit <= 0 {
		return time.Minute
	}
	return limit
}

// invalidDeltaLogged 记录"当前这一轮"是否已经就丢弃增量打过日志，避免每次采集一行。
var invalidDeltaLogged bool

// plausibleDelta 判断一个增量是否物理上可信，并返回原因（可信时为空）。
//
// name 只用于让原因自带上下文：调用方会把它连同 reason 一起写进日志，而"哪个网卡"是
// 排查时第一个要问的问题。
func plausibleDelta(name string, dtx, drx uint64, elapsed time.Duration) (bool, string) {
	if elapsed <= 0 {
		return false, fmt.Sprintf("%s: no elapsed time since the previous sample", name)
	}
	if elapsed > deltaGapLimit() {
		return false, fmt.Sprintf(
			"%s: the previous sample is %s old, older than the %s bucket it would be attributed to",
			name, elapsed.Round(time.Second), deltaGapLimit())
	}
	// 上限按这张网卡的真实链路速率算：10G/25G 节点的繁忙区间必须通过，而同样的增量在
	// 1 Gbps 链路上仍然要被拒绝。速率读不到时回退到 1 Gbps 假定值（见 linkspeed.go）。
	rate := linkRateFor(name)
	ceiling := rate.ceiling(elapsed)
	if dtx > ceiling || drx > ceiling {
		return false, fmt.Sprintf(
			"%s: counted %s up / %s down in %s, more than the %s a %s link can carry in that time",
			name, humanBytes(dtx), humanBytes(drx), elapsed.Round(time.Second), humanBytes(ceiling), rate.String())
	}
	return true, ""
}

// gapAttributable 判断一个被拒的增量是否仍应计入**周期累计**。
//
// 两个问题在这里有不同答案。日桶需要一个时间归属，而"距上次采集太久"的增量落不到某一天，所以它
// 必须被丢弃（见 deltaGapLimit：宁可缺这一段，也不要把它记成一个桶）；周期累计问的是"从重置日到
// 现在的总量"，与归属无关 —— 只要这段流量真的发生了，就该算进去。这正是"重启后本周期累计仍连续"
// 的那一半：进程被 SIGKILL、主机挂起、网卡短暂消失之后，增量不会因为"太旧"而从周期数字里消失。
//
// 判据是**主机在基线之后没有再重启**：增量单调（safeDelta 已保证当前 ≥ 基线），且开机时刻不晚于
// 基线时刻，说明这个差值是这台机器在两次采集之间真实搬运的字节。反过来，重启过的机器计数器已经
// 清零，"差值"只是两个不同计数的差，收下它就是把一次重启记成一段流量。速率上限仍按流逝时间校验，
// 所以"账本被搬到另一台机器"这类极端情况里那个巨大的差值依然会被拒绝。
//
// 另一条拒绝理由（超过链路速率）不在这里翻身：那说的是"这个数值不可信"，不是"没有时间归属"。
func gapAttributable(name string, prev CounterSample, dtx, drx uint64, elapsed time.Duration) (bool, string) {
	if elapsed <= deltaGapLimit() {
		// 空档之外被拒的增量（速率不可信）没有资格进任何账本。
		return false, ""
	}
	if prev.At == 0 {
		// 没有基线时刻就没有空档可比，只可能是首次采样。
		return false, ""
	}
	boot, err := bootTime()
	if err != nil {
		return false, fmt.Sprintf("%s: cannot tell whether the host rebooted during the %s gap (%v)",
			name, elapsed.Round(time.Second), err)
	}
	if boot > prev.At {
		return false, fmt.Sprintf("%s: the host rebooted inside the %s gap, so the counter delta spans the boot",
			name, elapsed.Round(time.Second))
	}
	rate := linkRateFor(name)
	if ceiling := rate.ceiling(elapsed); dtx > ceiling || drx > ceiling {
		return false, fmt.Sprintf("%s: %s up / %s down across the %s gap is more than a %s link can carry in that time (%s)",
			name, humanBytes(dtx), humanBytes(drx), elapsed.Round(time.Second), rate.String(), humanBytes(ceiling))
	}
	return true, ""
}

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	for _, suffix := range []string{"KiB", "MiB", "GiB", "TiB"} {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, suffix)
		}
	}
	return fmt.Sprintf("%.1f PiB", value/unit)
}

func sampleOnceLocked() {
	// 白名单不是启动快照：每次采样前问一次，之后才出现的网桥/热插拔网卡才会被统计（见
	// nicprovider.go）。刷新只在列表真的变化时写 store，所以这里的成本是一次枚举上网卡。
	refreshNicsLocked()
	ios, err := gnet.IOCounters(true)
	if err != nil {
		return
	}
	ts := nowUnix()
	// 用真实时钟而不是 ts：测试会把 nowUnix 换成受控时钟，而"距上次采集多久"必须反映
	// 真实流逝时间，否则上限判断会随之失真。
	sampledAt := uint64(time.Now().Unix())
	for _, io := range ios {
		// 仅监控指定网卡（当配置了 Nics 时）
		if !isNicAllowed(io.Name) {
			continue
		}
		sampleInterfaceLocked(io.Name, io.BytesSent, io.BytesRecv, ts, sampledAt)
	}
}

// sampleInterfaceLocked 处理一张网卡的一次采集。
//
// 抽出来是因为"这条增量能不能收"有两个不同的问题要回答，而驱动它们的循环需要真实网卡：可信的
// 增量同时进日桶与周期累计；跨了空档的增量只进周期累计（见 gapAttributable）。
func sampleInterfaceLocked(name string, curTx, curRx, ts, sampledAt uint64) {
	prev, ok := lastCounters[name]
	if ok {
		elapsed := time.Duration(sampledAt-prev.At) * time.Second
		dtx := safeDelta(curTx, prev.Tx)
		drx := safeDelta(curRx, prev.Rx)
		if plausible, reason := plausibleDelta(name, dtx, drx, elapsed); plausible {
			// 首次采样不记录
			if dtx > 0 || drx > 0 {
				staticCache[name] = append(staticCache[name], TrafficData{Timestamp: ts, Tx: dtx, Rx: drx})
				// 累加到周期账本。**这是周期累计与"今日流量"的唯一来源**，与账本样本
				// 是否会被 TTL 删除无关（见 NetStatic.Cycles 的说明）。
				accumulateCycleLocked(name, dtx, drx, sampledAt)
			}
			// 即便为 0，也可以记录，但为了降低噪音与占用，这里忽略 0
		} else if dtx > 0 || drx > 0 {
			// 不可信的增量要留下痕迹：静默丢弃会让"数字不对"这件事无从追查，
			// 而这正是这个字段存在的意义（见 docs/SILENT-FAILURES.md 的同类问题）。
			if !invalidDeltaLogged {
				invalidDeltaLogged = true
				log.Printf("netstatic: discarded an implausible traffic delta on %s (%s); "+
					"re-baselining from the current counters, this interval is not counted",
					name, reason)
			}
			// 日桶收不下它，但周期累计问的是另一个问题：这段流量到底发生了没有。
			// 这一行不跟随 invalidDeltaLogged 限流，因为它改变的是面板上那个累计值本身。
			if attributable, why := gapAttributable(name, prev, dtx, drx, elapsed); attributable {
				accumulateCycleLocked(name, dtx, drx, sampledAt)
				log.Printf("netstatic: counted %s up / %s down on %s to the billing cycle across a %s gap "+
					"(the day buckets cannot hold it: %s)", humanBytes(dtx), humanBytes(drx), name,
					elapsed.Round(time.Second), reason)
			} else if why != "" {
				log.Println("netstatic: a gap delta was not counted to the billing cycle:", why)
			}
			lastCounters[name] = CounterSample{Tx: curTx, Rx: curRx, At: sampledAt}
			storeDirty = true
			return
		}
	}
	lastCounters[name] = CounterSample{Tx: curTx, Rx: curRx, At: sampledAt}
	storeDirty = true
}

// accumulateCycleLocked 把一个可信增量累加进该网卡的周期账本，并在跨周期时先归零。
//
// 归零必须在累加之前判断，且判断依据是**当次采样的时刻**而不是读取时刻：跨过重置日之后到达的
// 第一个采样，它携带的增量有一部分属于上一个周期，无法切分，所以计入新周期 —— 这是刻意的取舍，
// 误差上限是一个采样间隔（默认 30 秒），而另一种做法（计入旧周期）会让新周期的累计从负数开始。
func accumulateCycleLocked(name string, dtx, drx uint64, sampledAt uint64) {
	resetDay := cycleResetDay(config.MonthRotate, time.Unix(int64(sampledAt), 0))
	if resetDay == 0 {
		// 没有配置计费周期：不记账，也不留下 ResetDay=0 的条目 —— 后者会让「本周期累计」
		// 与「没有周期」两种情况在读取时无法区分。
		return
	}
	if store.Cycles == nil {
		store.Cycles = map[string]CycleTraffic{}
	}
	entry := store.Cycles[name]
	if entry.ResetDay != resetDay || entry.StartedAt == 0 {
		// 跨周期、首次记录、或来自还没有 StartedAt 字段的旧账本：从这一笔重新开始记账。
		//
		// 旧账本没有 StartedAt 时必须重设，否则读取时无法把账本样本切开、相加会重复计算。代价是
		// 升级后第一轮的周期累计偏低（累计器从零起），准确性优先于"看起来连续"。
		entry = CycleTraffic{Tx: 0, Rx: 0, ResetDay: resetDay, StartedAt: sampledAt}
	}
	entry.Tx += dtx
	entry.Rx += drx
	store.Cycles[name] = entry
	storeDirty = true
}

func flushCacheLocked(ts uint64) {
	if len(staticCache) == 0 {
		return
	}
	for name, arr := range staticCache {
		var sumTx, sumRx uint64
		for _, td := range arr {
			sumTx += td.Tx
			sumRx += td.Rx
		}
		if sumTx > 0 || sumRx > 0 {
			store.Interfaces[name] = append(store.Interfaces[name], TrafficData{Timestamp: ts, Tx: sumTx, Rx: sumRx})
			storeDirty = true
		}
	}
	// 清空缓存
	staticCache = make(map[string][]TrafficData)
}

// startGoroutinesLocked 启动采集和保存的 goroutines（调用前必须已持有锁）
func startGoroutinesLocked() {
	// 配置切换会替换全局 ticker 和 stopCh。每组协程只监听自己这一轮的通道。
	detect, save, stop := detectTicker.C, saveTicker.C, stopCh
	// 采集 goroutine
	go func() {
		for {
			select {
			case <-detect:
				mu.Lock()
				// tick 可能先于 Stop 到达，但在最后一次落盘之后才拿到锁。
				if !running || stop != stopCh {
					mu.Unlock()
					return
				}
				sampleOnceLocked()
				mu.Unlock()
			case <-stop:
				return
			}
		}
	}()

	// 保存 goroutine
	go func() {
		for {
			select {
			case t := <-save:
				mu.Lock()
				if !running || stop != stopCh {
					mu.Unlock()
					return
				}
				flushCacheLocked(uint64(t.Unix()))
				purgeExpiredLocked()
				// 小的那一半每次都写（几百字节），全量账本仍按 DefaultRewriteInterval 限流
				// 重写（见 cycleStatePath）。
				persistCycleStateLocked()
				if shouldRewriteFileLocked(uint64(t.Unix())) {
					persistLocked()
				}
				mu.Unlock()
			case <-stop:
				return
			}
		}
	}()
}

// GetNetStatic 获取当前的所有流量统计数据
func GetNetStatic() (*NetStatic, error) {
	mu.RLock()
	defer mu.RUnlock()
	// 合并 store + cache（cache 不合并为单点，直接以原样返回临时视图）
	merged := NetStatic{Interfaces: map[string][]TrafficData{}, Config: configOrDefault(config)}
	for name, arr := range store.Interfaces {
		cp := make([]TrafficData, len(arr))
		copy(cp, arr)
		merged.Interfaces[name] = cp
	}
	for name, arr := range staticCache {
		merged.Interfaces[name] = append(merged.Interfaces[name], arr...)
	}
	return &merged, nil
}

// StartOrContinue 开始或继续流量统计
func StartOrContinue() error {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return nil
	}
	ensureInitLocked()
	// 读取历史
	if err := loadFromFileLocked(); err != nil {
		return err
	}
	// 启动 ticker
	detectTicker = time.NewTicker(time.Duration(config.DetectInterval * float64(time.Second)))
	saveTicker = time.NewTicker(time.Duration(config.SaveInterval * float64(time.Second)))
	stopCh = make(chan struct{})
	running = true

	// 启动 goroutines
	startGoroutinesLocked()
	return nil
}

// Clear 清除所有流量统计数据
func Clear() error {
	mu.Lock()
	defer mu.Unlock()
	ensureInitLocked()
	store.Interfaces = make(map[string][]TrafficData)
	staticCache = make(map[string][]TrafficData)
	lastCounters = map[string]CounterSample{}
	storeDirty = true
	// 不落盘，等下次保存或停止时写
	return nil
}

// Stop 停止流量统计
func Stop() error {
	mu.Lock()
	if !running {
		mu.Unlock()
		return nil
	}
	running = false
	if detectTicker != nil {
		detectTicker.Stop()
	}
	if saveTicker != nil {
		saveTicker.Stop()
	}
	close(stopCh)
	// 最后一轮 flush + 保存
	flushCacheLocked(nowUnix())
	purgeExpiredLocked()
	persistCycleStateLocked()
	err := saveToFileLocked()
	mu.Unlock()
	return err
}

// GetNetStaticBetween 获取指定时间段内的流量统计数据，start和end为unix时间戳
func GetNetStaticBetween(start, end uint64) (*NetStatic, error) {
	mu.RLock()
	defer mu.RUnlock()
	res := NetStatic{Interfaces: map[string][]TrafficData{}, Config: configOrDefault(config)}
	inRange := func(ts uint64) bool { return (start == 0 || ts >= start) && (end == 0 || ts <= end) }
	for name, arr := range store.Interfaces {
		var filtered []TrafficData
		for _, td := range arr {
			if inRange(td.Timestamp) {
				filtered = append(filtered, td)
			}
		}
		if len(filtered) > 0 {
			res.Interfaces[name] = filtered
		}
	}
	// 合并缓存
	for name, arr := range staticCache {
		for _, td := range arr {
			if inRange(td.Timestamp) {
				res.Interfaces[name] = append(res.Interfaces[name], td)
			}
		}
	}
	return &res, nil
}

// GetCycleTraffic 返回每张网卡自**当前计费周期**重置日以来的累计流量。
//
// ## 两个来源相加，因为它们覆盖的时间不重叠
//
//   - **累加器**（`store.Cycles`）：采样时就地累加，只覆盖**本进程开始记账之后**的流量。它不依赖账本
//     保留期，所以周期长于 `DataPreserveDay` 时不会变小 —— 这是它存在的理由。
//   - **账本样本**：累加器开始记账**之前**那段历史，如果还在保留期内就仍然留在账本里。
//
// 两者以 `StartedAt` 为界，时间上不重叠，因此相加不会重复计算。
//
// ## 为什么不能只用其中一个
//
// 只用累加器：周期累计会在部署当天从零开始。现场：一台节点的服务商侧本周期是 57 GB，而只算累加器时
// 面板显示 0.14 GB —— 偏低到没有参考价值。
//
// 只用账本求和：即原先的实现，周期长于保留期时累计会变小，下游把它误判为计数器重置，把整个累计当成
// 一次增量（41 GB 单点幻影）。
//
// 相加同时避开两者。边界取 `StartedAt` 而不是重置日，因为累加器只对它运行期间采到的增量累加，
// 历史样本它读不到。
func GetCycleTraffic() (map[string]CycleTraffic, uint64, error) {
	mu.RLock()
	defer mu.RUnlock()

	expected := cycleResetDay(config.MonthRotate, time.Now())
	res := make(map[string]CycleTraffic, len(store.Cycles))

	names := map[string]struct{}{}
	for name := range store.Cycles {
		names[name] = struct{}{}
	}
	for name := range store.Interfaces {
		names[name] = struct{}{}
	}
	for name := range staticCache {
		names[name] = struct{}{}
	}

	for name := range names {
		var tx, rx, since uint64
		if entry, ok := store.Cycles[name]; ok && entry.ResetDay == expected {
			tx, rx, since = entry.Tx, entry.Rx, entry.StartedAt
		}

		// 补上账本里落在本周期内、且早于累加器起始时刻的样本。
		//
		// `since == 0` 表示这张网卡还没有累加器记录（刚配置、或本进程还没采到样），此时整个本周期都
		// 由账本提供 —— 它是仅有的历史来源。
		addFromLedger := func(arr []TrafficData) {
			for _, td := range arr {
				if td.Timestamp < expected {
					continue
				}
				if since != 0 && td.Timestamp >= since {
					continue
				}
				tx += td.Tx
				rx += td.Rx
			}
		}
		addFromLedger(store.Interfaces[name])
		addFromLedger(staticCache[name])

		if tx == 0 && rx == 0 {
			continue
		}
		res[name] = CycleTraffic{Tx: tx, Rx: rx, ResetDay: expected}
	}
	return res, expected, nil
}

// GetTotalTraffic 获取账本中全部网卡的流量总额
func GetTotalTraffic() (map[string]TrafficData, error) {
	mu.RLock()
	defer mu.RUnlock()
	res := map[string]TrafficData{}
	add := func(name string, tx, rx uint64) {
		cur := res[name]
		cur.Tx += tx
		cur.Rx += rx
		res[name] = cur
	}
	for name, arr := range store.Interfaces {
		var tx, rx uint64
		for _, td := range arr {
			tx += td.Tx
			rx += td.Rx
		}
		add(name, tx, rx)
	}
	for name, arr := range staticCache {
		var tx, rx uint64
		for _, td := range arr {
			tx += td.Tx
			rx += td.Rx
		}
		add(name, tx, rx)
	}
	return res, nil
}

// GetTotalTrafficBetween 获取指定时间段内的总流量统计数据，start和end为unix时间戳
func GetTotalTrafficBetween(start, end uint64) (map[string]TrafficData, error) {
	mu.RLock()
	defer mu.RUnlock()
	res := map[string]TrafficData{}
	inRange := func(ts uint64) bool { return (start == 0 || ts >= start) && (end == 0 || ts <= end) }
	add := func(name string, tx, rx uint64) {
		cur := res[name]
		cur.Tx += tx
		cur.Rx += rx
		res[name] = cur
	}
	for name, arr := range store.Interfaces {
		var tx, rx uint64
		for _, td := range arr {
			if inRange(td.Timestamp) {
				tx += td.Tx
				rx += td.Rx
			}
		}
		if tx > 0 || rx > 0 {
			add(name, tx, rx)
		}
	}
	for name, arr := range staticCache {
		var tx, rx uint64
		for _, td := range arr {
			if inRange(td.Timestamp) {
				tx += td.Tx
				rx += td.Rx
			}
		}
		if tx > 0 || rx > 0 {
			add(name, tx, rx)
		}
	}
	return res, nil
}

// SetNewConfig 设置新的配置，config中的值如果为0则表示不修改对应的配置项
func SetNewConfig(newCfg NetStaticConfig) error {
	mu.Lock()
	defer mu.Unlock()
	ensureInitLocked()
	// 合并新配置
	if newCfg.DataPreserveDay != 0 {
		store.Config.DataPreserveDay = newCfg.DataPreserveDay
	}
	if newCfg.DetectInterval != 0 {
		store.Config.DetectInterval = newCfg.DetectInterval
	}
	if newCfg.SaveInterval != 0 {
		store.Config.SaveInterval = newCfg.SaveInterval
	}
	// MonthRotate: 0 表示不修改（与其它字段一致）。调用方只在配置了周期统计时才传非零值，
	// 所以"显式清零"这个场景不存在 —— 取消周期统计时 agent 以 MonthRotate=0 重启，而那种情况下
	// netstatic 根本不会启动。
	if newCfg.MonthRotate != 0 {
		store.Config.MonthRotate = newCfg.MonthRotate
	}
	// Nics: nil 表示不修改；非 nil 则更新（空切片表示监控所有网卡）
	if newCfg.Nics != nil {
		// 做一份拷贝以避免外部切片后续修改影响内部配置
		tmp := make([]string, len(newCfg.Nics))
		copy(tmp, newCfg.Nics)
		store.Config.Nics = tmp
	}
	// 更新生效配置
	cfg := configOrDefault(store.Config)
	store.Config = cfg
	config = cfg
	// 重新配置 ticker（若运行中）
	if running {
		// 先停止旧的 ticker 和 goroutines
		if detectTicker != nil {
			detectTicker.Stop()
		}
		if saveTicker != nil {
			saveTicker.Stop()
		}
		close(stopCh)

		// 重新创建 ticker 和 channel
		detectTicker = time.NewTicker(time.Duration(cfg.DetectInterval * float64(time.Second)))
		saveTicker = time.NewTicker(time.Duration(cfg.SaveInterval * float64(time.Second)))
		stopCh = make(chan struct{})

		// 重新启动 goroutines
		startGoroutinesLocked()

		// 当配置了指定网卡白名单时，清理不在白名单内的缓存与上次计数，避免无用数据积累
		pruneUnmonitoredLocked()
	}
	// 立即写盘
	persistCycleStateLocked()
	persistLocked()
	// 同时做一次过期清理
	purgeExpiredLocked()
	return nil
}
