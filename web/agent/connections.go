package agent

import (
	"sort"
	"sync"
	"time"

	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"github.com/Aone2233/nekomari/web/connection"
)

var (
	connectedClients = make(map[string]*connection.SafeConn)
	v2Clients        = make(map[string]uint64)
	v2Generation     uint64
	latestReport     = make(map[string]*v2.Report)
	recentReports    = make(map[string][]v2.Report)
	reportClamps     = make(map[string]string)
	cycleShadowDrift = make(map[string]string)
	// presenceOnly stores online state for non-WebSocket agents.
	// value keeps connectionID and a soft expiration to avoid flicker
	presenceOnly = make(map[string]struct {
		id     int64
		expire time.Time
	})
	// lastDisconnect records when a node's socket went away, so the status list
	// can keep it online for a short grace period instead of blinking whenever a
	// lossy path reconnects. Command and exec paths still require a live
	// connection: only GetAllOnlineUUIDs reads this map.
	lastDisconnect = make(map[string]time.Time)
	mu             = sync.RWMutex{}
)

// onlineGrace is how long a node stays listed as online after its socket drops.
var onlineGrace = 60 * time.Second

// nowFn is a seam for the grace window's clock.
var nowFn = time.Now

const recentReportRetention = time.Minute

func GetConnectedClients() map[string]*connection.SafeConn {
	mu.RLock()
	defer mu.RUnlock()
	clientsCopy := make(map[string]*connection.SafeConn)
	for k, v := range connectedClients {
		clientsCopy[k] = v
	}
	return clientsCopy
}

// GetConnectedClient 返回指定节点的连接；节点不在线时返回 nil。
//
// 为什么单独开一个单键访问器：GetConnectedClients 会复制整张连接表，调用方却
// 大多只查一个 key。adminExec 这类每个客户端查一次、每个在线客户端再查一次的
// 路径，用整表复制就是每个请求复制整表好几遍。
func GetConnectedClient(uuid string) *connection.SafeConn {
	mu.RLock()
	defer mu.RUnlock()
	return connectedClients[uuid]
}

func SetConnectedClients(uuid string, conn *connection.SafeConn) {
	ReplaceConnectedClient(uuid, conn)
}

// ReplaceConnectedClient makes connection replacement and generation fencing
// atomic. A concurrent handshake cannot leave an untracked old socket current.
func ReplaceConnectedClient(uuid string, conn *connection.SafeConn) *connection.SafeConn {
	unlock := lockPinnedSessionLifecycle(uuid)
	defer unlock()
	mu.Lock()
	defer mu.Unlock()
	old := connectedClients[uuid]
	retirePinnedWSLocked(uuid)
	connectedClients[uuid] = conn
	return old
}

func MarkV2Client(uuid string) {
	mu.Lock()
	defer mu.Unlock()
	if v2Clients[uuid] == 0 {
		v2Generation++
		v2Clients[uuid] = v2Generation
	}
}

func IsV2Client(uuid string) bool {
	mu.RLock()
	defer mu.RUnlock()
	_, ok := v2Clients[uuid]
	return ok
}

func DeleteClientConditionally(uuid string, connToRemove *connection.SafeConn) {
	unlock := lockPinnedSessionLifecycle(uuid)
	defer unlock()
	mu.Lock()
	defer mu.Unlock()

	// 检查当前 map 里的 conn 是否就是要删除的这一个
	if currentConn, exists := connectedClients[uuid]; exists && currentConn == connToRemove {
		delete(connectedClients, uuid)
		delete(v2Clients, uuid)
		retirePinnedWSLocked(uuid)
		lastDisconnect[uuid] = nowFn()
	}
}
func DeleteConnectedClients(uuid string) {
	unlock := lockPinnedSessionLifecycle(uuid)
	defer unlock()
	mu.Lock()
	defer mu.Unlock()
	// 只从 map 中删除，不再负责关闭连接
	delete(connectedClients, uuid)
	delete(v2Clients, uuid)
	retirePinnedWSLocked(uuid)
	lastDisconnect[uuid] = nowFn()
}

// ResetClient retires connection/presence/commands but preserves measurements.
// Transport close bypasses the writer mutex so a stalled peer cannot pin reset.
func ResetClient(uuid string) {
	unlock := lockPinnedSessionLifecycle(uuid)
	defer unlock()
	mu.Lock()
	conn := connectedClients[uuid]
	delete(connectedClients, uuid)
	delete(v2Clients, uuid)
	retirePinnedWSLocked(uuid)
	delete(presenceOnly, uuid)
	delete(lastDisconnect, uuid)
	delete(reportClamps, uuid)
	delete(cycleShadowDrift, uuid)
	DeleteV2EventQueue(uuid)
	mu.Unlock()
	if conn != nil {
		conn.Abort()
	}
}

// SetPresence sets or clears presence for non-WebSocket agents.
// When present=false, it only clears if the connectionID matches current one.
// KeepAlivePresence sets presence with TTL for non-WebSocket agents.
func KeepAlivePresence(uuid string, connectionID int64, ttl time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	presenceOnly[uuid] = struct {
		id     int64
		expire time.Time
	}{id: connectionID, expire: time.Now().Add(ttl)}
}

var defaultPresenceTTL = 20 * time.Second

// SetPresence keeps compatibility with existing callers.
func SetPresence(uuid string, connectionID int64, present bool) {
	mu.Lock()
	defer mu.Unlock()
	if present {
		presenceOnly[uuid] = struct {
			id     int64
			expire time.Time
		}{id: connectionID, expire: time.Now().Add(defaultPresenceTTL)}
		return
	}
	if cur, ok := presenceOnly[uuid]; ok && cur.id == connectionID {
		delete(presenceOnly, uuid)
		lastDisconnect[uuid] = nowFn()
	}
}

// GetAllOnlineUUIDs returns a de-duplicated list of online UUIDs from both WebSocket and non-WebSocket agents.
func GetAllOnlineUUIDs() []string {
	// A write lock: expired grace entries are pruned on the same pass.
	mu.Lock()
	defer mu.Unlock()
	set := make(map[string]struct{})
	for k := range connectedClients {
		set[k] = struct{}{}
	}
	now := nowFn()
	for k, v := range presenceOnly {
		if v.expire.After(now) {
			set[k] = struct{}{}
		}
	}
	// The grace window: a node whose socket just dropped stays listed, so a
	// reconnect on a lossy path does not blink the status in the panel.
	for k, at := range lastDisconnect {
		if now.Sub(at) < onlineGrace {
			set[k] = struct{}{}
		} else {
			delete(lastDisconnect, k)
		}
	}
	res := make([]string, 0, len(set))
	for k := range set {
		res = append(res, k)
	}
	return res
}
func GetLatestReport(ids ...string) map[string]*v2.Report {
	mu.RLock()
	defer mu.RUnlock()
	reportCopy := make(map[string]*v2.Report)
	if len(ids) > 0 {
		for _, id := range ids {
			if v := latestReport[id]; v != nil {
				item := *v
				reportCopy[id] = &item
			}
		}
		return reportCopy
	}
	for k, v := range latestReport {
		if v == nil {
			continue
		}
		item := *v
		reportCopy[k] = &item
	}
	return reportCopy
}

// RecordReport updates the latest runtime state and keeps only the short raw
// window used by recent-status compatibility endpoints.
func RecordReport(report v2.Report) {
	if report.UUID == "" {
		return
	}
	if report.UpdatedAt.IsZero() {
		report.UpdatedAt = time.Now().UTC()
	} else {
		report.UpdatedAt = report.UpdatedAt.UTC()
	}
	mu.Lock()
	defer mu.Unlock()
	if latest := latestReport[report.UUID]; latest != nil && !report.UpdatedAt.After(latest.UpdatedAt) {
		return
	}
	item := report
	latestReport[report.UUID] = &item
	cutoff := time.Now().UTC().Add(-recentReportRetention)
	reports := reportsAfter(recentReports[report.UUID], cutoff)
	if report.UpdatedAt.Before(cutoff) {
		recentReports[report.UUID] = reports
		return
	}
	insertAt := sort.Search(len(reports), func(i int) bool {
		return reports[i].UpdatedAt.After(report.UpdatedAt)
	})
	reports = append(reports, v2.Report{})
	copy(reports[insertAt+1:], reports[insertAt:])
	reports[insertAt] = report
	recentReports[report.UUID] = reports
}

func GetRecentReports(uuid string) []v2.Report {
	mu.Lock()
	defer mu.Unlock()
	reports := reportsAfter(recentReports[uuid], time.Now().UTC().Add(-recentReportRetention))
	if len(reports) == 0 {
		delete(recentReports, uuid)
		return []v2.Report{}
	}
	recentReports[uuid] = reports
	return append([]v2.Report(nil), reports...)
}

func reportsAfter(reports []v2.Report, cutoff time.Time) []v2.Report {
	first := 0
	for first < len(reports) && reports[first].UpdatedAt.Before(cutoff) {
		first++
	}
	if first == 0 {
		return reports
	}
	remaining := copy(reports, reports[first:])
	clear(reports[remaining:])
	return reports[:remaining]
}

func DeleteLatestReport(uuid string) {
	mu.Lock()
	defer mu.Unlock()
	delete(latestReport, uuid)
	delete(recentReports, uuid)
	delete(reportClamps, uuid)
	delete(cycleShadowDrift, uuid)
}

// NoteReportClamp emits one warning per resource set until a valid sample
// recovers or the node is removed. Call only after the report is accepted.
func NoteReportClamp(uuid, fields string) bool {
	mu.Lock()
	defer mu.Unlock()
	if fields == "" {
		delete(reportClamps, uuid)
		return false
	}
	warn := reportClamps[uuid] != fields
	reportClamps[uuid] = fields
	return warn
}

// NoteCycleShadowDrift emits one warning per drift episode instead of one
// per report. A report that agrees again clears the state, so a node that
// recovers and then drifts a second time warns again, and a new billing
// period always warns. Mirrors NoteReportClamp: call only for accepted reports.
func NoteCycleShadowDrift(uuid, period string) bool {
	mu.Lock()
	defer mu.Unlock()
	if period == "" {
		delete(cycleShadowDrift, uuid)
		return false
	}
	warn := cycleShadowDrift[uuid] != period
	cycleShadowDrift[uuid] = period
	return warn
}
