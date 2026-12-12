package utils

import (
	"sort"
	"strconv"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
)

// G9: the panel dispatches one probe per *task*, so two tasks that point at the
// same target from the same node probe it twice in the same cycle. Measured on a
// 14-task fixture that is 14x the probe traffic for 14x the same measurement
// (evidence: .runtest/lean-2026-12-10/REPORT.md, section 9).
//
// This file is the safe half of the fix: it decides which tasks describe the
// same probe on the same node. It does NOT dispatch anything. Delivery still has
// to gain a fan-out ledger -- the Agent answers with one task_id, so the panel
// has to accept that answer for the leader and write the same measurement for
// its followers, with a TTL covering one interval -- and that ledger is the part
// which must be verified against a real canary before it is wired in.
//
// The identity below is deliberately every field that changes what the Agent
// sends. A field missing here would merge two probes that are not the same
// measurement, which is worse than probing twice.

// probeIdentitySeparator cannot appear in a target, a status spec or a mode, so
// the joined key is unambiguous.
const probeIdentitySeparator = string(rune(0))

// ProbeIdentity is the probe a task describes, independent of its name, id,
// interval and client list.
type ProbeIdentity struct {
	Type                string
	Target              string
	Reference           string
	TargetFamily        string
	ProbeAttempts       int
	ProbeSpacingMS      int
	ProbeTimeoutMS      int
	HTTPMode            string
	HTTPExpectedStatus  string
	HTTPProbeMethod     string
	IPVersionPreference string
}

// Key is a comparable string form of the identity.
func (id ProbeIdentity) Key() string {
	return strings.Join([]string{
		id.Type, id.Target, id.Reference, id.TargetFamily,
		strconv.Itoa(id.ProbeAttempts), strconv.Itoa(id.ProbeSpacingMS), strconv.Itoa(id.ProbeTimeoutMS),
		id.HTTPMode, id.HTTPExpectedStatus, id.HTTPProbeMethod, id.IPVersionPreference,
	}, probeIdentitySeparator)
}

// ProbeIdentityOf returns the probe a task describes. Family-pinned tasks are
// reported as not mergeable: they have their own admission ledger keyed by
// (task, dispatch), and a legacy result is already refused for them.
func ProbeIdentityOf(task models.PingTask) (ProbeIdentity, bool) {
	if task.TargetFamily != "" || task.Interval <= 0 || task.Target == "" {
		return ProbeIdentity{}, false
	}
	switch task.Type {
	case "icmp", "tcp", "http", "auto", "dual":
	default:
		return ProbeIdentity{}, false
	}
	return ProbeIdentity{
		Type:                task.Type,
		Target:              task.Target,
		Reference:           strings.TrimSpace(task.Reference),
		TargetFamily:        task.TargetFamily,
		ProbeAttempts:       task.ProbeAttempts,
		ProbeSpacingMS:      task.ProbeSpacingMS,
		ProbeTimeoutMS:      task.ProbeTimeoutMS,
		HTTPMode:            task.HTTPMode,
		HTTPExpectedStatus:  task.HTTPExpectedStatus,
		HTTPProbeMethod:     task.HTTPProbeMethod,
		IPVersionPreference: task.IPVersionPreference,
	}, true
}

// ProbeGroup is one probe shared by several tasks on one node. The leader is the
// task the Agent is asked about; the followers are tasks whose measurement is
// the same probe and must receive the leader's outcome.
type ProbeGroup struct {
	Client    string
	Leader    uint
	Followers []uint
}

// PlanProbeGroups finds every (client, identity) pair covered by more than one
// task. clients is the universe of nodes a dispatch would target; a task only
// joins a group for a client it applies to. The result is sorted by client and
// leader id so a plan is reproducible in tests and logs.
func PlanProbeGroups(tasks []models.PingTask, clients []string) []ProbeGroup {
	type groupKey struct {
		client   string
		interval int
		identity string
	}
	groups := make(map[groupKey][]uint)
	for _, task := range tasks {
		identity, ok := ProbeIdentityOf(task)
		if !ok {
			continue
		}
		for _, client := range clients {
			if !task.AppliesToClient(client) {
				continue
			}
			// The interval is part of the key even though callers pass one interval's
			// tasks: two tasks that fire on different schedules must never share a
			// dispatch, and relying on the caller for that is a silent trap.
			key := groupKey{client: client, interval: task.Interval, identity: identity.Key()}
			groups[key] = append(groups[key], task.Id)
		}
	}
	out := make([]ProbeGroup, 0, len(groups))
	for key, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		out = append(out, ProbeGroup{Client: key.client, Leader: ids[0], Followers: ids[1:]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Client != out[j].Client {
			return out[i].Client < out[j].Client
		}
		return out[i].Leader < out[j].Leader
	})
	return out
}

// FollowerCount reports how many probes a plan removes, i.e. how many tasks stop
// being probed on their own. It is the number a rollout should watch.
func FollowerCount(groups []ProbeGroup) int {
	total := 0
	for _, group := range groups {
		total += len(group.Followers)
	}
	return total
}
