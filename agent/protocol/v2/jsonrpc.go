package v2

import (
	"encoding/json"
	"time"
)

const (
	Version                      = "2.0"
	MethodAgentReport            = "agent.report"
	MethodAgentBasicInfo         = "agent.basicInfo"
	MethodAgentPingResult        = "agent.pingResult"
	MethodAgentTaskResult        = "agent.taskResult"
	MethodAgentExec              = "agent.exec"
	MethodAgentPing              = "agent.ping"
	MethodAgentPingFamilySession = "agent.pingFamily.session.v1"
	MethodAgentPingFamilyPermit  = "agent.pingFamily.permit.v1"
	MethodAgentPingFamilyRetired = "agent.pingFamily.retired.v1"
	MethodAgentPingFamilyProbe   = "agent.pingFamily.probe.v1"
	MethodAgentPingFamilyResult  = "agent.pingFamily.result.v1"
	MethodAgentMessage           = "agent.message"
	MethodAgentEvent             = "agent.event"
	MethodAgentTerminal          = "agent.terminal.request"
	MethodAgentPull              = "agent.pull"
	MethodAgentFile              = "agent.file"
	MethodAgentFileResult        = "agent.file.result"
	MethodAgentUnlock            = "agent.unlock"
	// MethodAgentUpdate 让面板指定这个节点要运行的版本（roadmap H6）。
	//
	// 走事件通道而不是配置：agent 的配置是部署级的（环境变量/systemd），面板没有运行时通道能改它，
	// 而事件队列是既有的面板→agent 指令路径 —— 能立刻送达在线节点，也能留在队列里等离线节点回来。
	MethodAgentUpdate = "agent.update"
)

type PingFamilySessionParams struct {
	Action    string `json:"action"`
	Version   int    `json:"version"`
	Instance  string `json:"instance"`
	Challenge string `json:"challenge,omitempty"`
}

type PingFamilySessionResult struct {
	Challenge string `json:"challenge"`
}

type PingFamilyPermitParams struct {
	Instance   string `json:"instance"`
	Session    string `json:"session"`
	DispatchID string `json:"dispatch_id"`
	Sequence   uint64 `json:"sequence"`
}

type PingFamilyPermitResult struct {
	DispatchID      string `json:"dispatch_id"`
	Sequence        uint64 `json:"sequence"`
	FreshnessTicket string `json:"freshness_ticket"`
}

// PingFamilyProbeParams is separate from legacy agent.ping. Old Agents must
// reject this method rather than ignore a family field and probe unpinned.
type PingFamilyProbeParams struct {
	TaskID           uint   `json:"task_id"`
	Type             string `json:"type"`
	Target           string `json:"target"`
	Reference        string `json:"reference,omitempty"`
	Family           string `json:"family"`
	ConfigGeneration string `json:"config_generation"`
	Instance         string `json:"instance"`
	Session          string `json:"session"`
	DispatchID       string `json:"dispatch_id"`
	FreshnessTicket  string `json:"freshness_ticket"`
}

// A diagnostic omits both value fields; an attempted probe carries both.
type PingFamilyResultParams struct {
	TaskID           uint   `json:"task_id"`
	ConfigGeneration string `json:"config_generation"`
	Instance         string `json:"instance"`
	Session          string `json:"session"`
	DispatchID       string `json:"dispatch_id"`
	Role             string `json:"role"`
	PingType         string `json:"ping_type"`
	Family           string `json:"family,omitempty"`
	Value            *int   `json:"value,omitempty"`
	ValueUS          *int64 `json:"value_us,omitempty"`
	Diagnostic       string `json:"diagnostic,omitempty"`
}

type Request struct {
	JSONRPC string      `json:"jsonrpc"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
	ID      interface{} `json:"id,omitempty"`
}

type Response struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id,omitempty"`
	Result  interface{} `json:"result,omitempty"`
	Error   *RPCError   `json:"error,omitempty"`
}

type RPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type TaskResultParams struct {
	TaskID     string    `json:"task_id"`
	Result     string    `json:"result"`
	ExitCode   int       `json:"exit_code"`
	FinishedAt time.Time `json:"finished_at"`
}

// UpdateParams 是一次指定版本升级的请求，或一次取消。
//
// Target 为空表示取消指定、回到跟随最新发布；这正是回滚的操作方式 —— 把一个更早的版本写进去，
// 或者清空让它重新跟随。
type UpdateParams struct {
	Target string `json:"target"`
}

type Event struct {
	ID        string      `json:"id"`
	Method    string      `json:"method"`
	Params    interface{} `json:"params,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	ExpiresAt time.Time   `json:"expires_at"`
}

type EventResult struct {
	Status string  `json:"status,omitempty"`
	Events []Event `json:"events,omitempty"`
}

// FileOperation is metadata-only. File contents travel through the dedicated
// HTTP transfer endpoint rather than through JSON-RPC.
type FileOperation struct {
	UUID      string                 `json:"uuid"`
	RequestID string                 `json:"request_id"`
	Op        string                 `json:"op"`
	Args      map[string]interface{} `json:"args,omitempty"`
}

type FileResult struct {
	UUID      string          `json:"uuid"`
	RequestID string          `json:"request_id"`
	OK        bool            `json:"ok"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
}

func NewNotification(method string, params interface{}) []byte {
	payload, _ := json.Marshal(Request{JSONRPC: Version, Method: method, Params: params})
	return payload
}

func NewRequest(id interface{}, method string, params interface{}) []byte {
	payload, _ := json.Marshal(Request{JSONRPC: Version, Method: method, Params: params, ID: id})
	return payload
}

func BuildReportPayload(report []byte) []byte {
	return NewNotification(MethodAgentReport, reportParams{Report: json.RawMessage(report)})
}

func BuildReportRequest(id interface{}, report []byte, ackEventIDs []string) []byte {
	return NewRequest(id, MethodAgentReport, reportParams{Report: json.RawMessage(report), AckEventIDs: ackEventIDs})
}

func BuildBasicInfoPayload(info map[string]interface{}) []byte {
	return NewNotification(MethodAgentBasicInfo, map[string]interface{}{"info": info})
}

// BuildUnlockPayload 把一次解锁探测的结果包成通知。
// report 由 agent/unlock 构造；协议层只负责包外壳，不关心它的字段。
func BuildUnlockPayload(report interface{}) Request {
	return Request{JSONRPC: Version, Method: MethodAgentUnlock, Params: report}
}

type reportParams struct {
	Report      json.RawMessage `json:"report"`
	AckEventIDs []string        `json:"ack_event_ids,omitempty"`
}

// PingParams mirrors the panel's dispatch shape. Additive v1.8 fields are
// zero/empty for legacy tasks.
type PingParams struct {
	TaskID             uint   `json:"ping_task_id"`
	Type               string `json:"ping_type"`
	Target             string `json:"ping_target"`
	Reference          string `json:"ping_reference,omitempty"`
	ProbeAttempts      int    `json:"probe_attempts,omitempty"`
	ProbeSpacingMS     int    `json:"probe_spacing_ms,omitempty"`
	ProbeTimeoutMS     int    `json:"probe_timeout_ms,omitempty"`
	HTTPMode           string `json:"http_mode,omitempty"`
	HTTPExpectedStatus string `json:"http_expected_status,omitempty"`
	// HTTPProbeMethod is the additive G7 opt-in verb: empty/get keeps the
	// legacy GET, head sends HEAD (falling back to GET on 405/501), range
	// sends "Range: bytes=0-0" and accepts 206.
	HTTPProbeMethod     string `json:"http_probe_method,omitempty"`
	IPVersionPreference string `json:"ip_version_preference,omitempty"`
	// Ticket is the panel's panel-side fan-out correlation token. It is
	// optional and must be echoed back unchanged; old panels omit it, in which
	// case the result carries no ticket either.
	Ticket string `json:"ticket,omitempty"`
}

// HTTPProbeReport is the additive HTTP phase breakdown. Pointers keep an
// absent measurement distinct from a measured zero.
type HTTPProbeReport struct {
	DNSUS         *int64   `json:"dns_us,omitempty"`
	TCPUS         *int64   `json:"tcp_us,omitempty"`
	TLSUS         *int64   `json:"tls_us,omitempty"`
	TTFBUS        *int64   `json:"ttfb_us,omitempty"`
	TotalUS       *int64   `json:"total_us,omitempty"`
	StatusCode    *int     `json:"status_code,omitempty"`
	Redirects     *int     `json:"redirects,omitempty"`
	TLSExpiryDays *float64 `json:"tls_expiry_days,omitempty"`
	Reachable     *bool    `json:"reachable,omitempty"`
	Available     *bool    `json:"available,omitempty"`
	// Method is the verb the probe sent (get/head/range); Fallback marks the
	// single legacy GET that replaced a rejected HEAD. Both are additive and
	// absent for legacy probes.
	Method   string `json:"method,omitempty"`
	Fallback bool   `json:"fallback,omitempty"`
}

// PingProbeStats is the additive multi-probe summary. The zero value means
// "old single-probe Agent" and writes no new wire fields.
type PingProbeStats struct {
	Attempts       *int             `json:"attempts,omitempty"`
	Success        *int             `json:"success,omitempty"`
	LossPct        *float64         `json:"loss_pct,omitempty"`
	MinUS          *int64           `json:"min_us,omitempty"`
	AvgUS          *int64           `json:"avg_us,omitempty"`
	MaxUS          *int64           `json:"max_us,omitempty"`
	JitterUS       *int64           `json:"jitter_us,omitempty"`
	HTTP           *HTTPProbeReport `json:"http,omitempty"`
	ResolvedIP     string           `json:"resolved_ip,omitempty"`
	ResolvedFamily string           `json:"resolved_family,omitempty"`
	ProbeMode      string           `json:"probe_mode,omitempty"`
	ProbeStatus    string           `json:"probe_status,omitempty"`
	ProbeReason    string           `json:"probe_reason,omitempty"`
}

func BuildPingResultPayload(taskID uint, pingType string, value int, finishedAt time.Time) interface{} {
	return BuildPingResultPayloadWithRoleAndFamily(taskID, pingType, "", "", value, finishedAt)
}

// BuildPingResultPayloadWithRole 在基础负载上附加 role。
// role 为空表示测的是主目标；"reference" 表示测的是参考点（路径归因用）。
// 空 role 不写入字段，保持与旧服务端/旧数据的兼容。
func BuildPingResultPayloadWithRole(taskID uint, pingType, role string, value int, finishedAt time.Time) interface{} {
	return BuildPingResultPayloadWithRoleAndFamily(taskID, pingType, role, "", value, finishedAt)
}

// BuildPingResultPayloadWithRoleAndFamily 在基础负载上附加 role 与 family。
//
// family 是本次测量【实际使用】的地址族（"ipv4"/"ipv6"）。为什么需要它：目标是
// 域名时由各节点自行解析，双栈域名在不同节点上可能落到不同族，两条路径的延迟与
// 丢包不可比。面板靠这个字段把它们拆成两条序列，而不是混成一条曲线。
//
// 空 family 不写入字段：旧服务端会忽略它，旧 agent 也不会发它，两侧都保持兼容。
//
// 本函数保持旧签名与旧线缆形状（没有 value_us）：value 是毫秒，这是旧面板唯一认识的
// 单位。真实测量路径请用 BuildPingResultPayloadWithRoleFamilyAndMicros 附带微秒值。
func BuildPingResultPayloadWithRoleAndFamily(taskID uint, pingType, role, family string, value int, finishedAt time.Time) interface{} {
	return buildPingResultPayload(taskID, pingType, role, family, value, nil, PingProbeStats{}, "", finishedAt)
}

// BuildPingResultPayloadWithRoleFamilyAndMicros 在带 role/family 的负载上再附加微秒精度。
//
// ## 为什么同时发两个字段
//
// 面板把 value 存成 ping 记录的毫秒值（Value<0 记为丢包），历史上只能到毫秒。亚毫秒的
// 目标（同机房、loopback）在毫秒单位下不是 0 就是 1，图表上变成阶梯；而 ICMP 的平均
// RTT 本来就有微秒分辨率。所以：
//
//   - value 仍是毫秒（微秒值 / 1000，截断），旧面板照旧工作；
//   - value_us 是测量到的微秒值，新面板可以用它画出真实分辨率；失败时也是 -1，
//     与 value 的丢包哨兵一致，避免"字段缺失"和"未知"两种含义混在一起；
//   - 旧面板直接忽略不认识的 value_us（Go 的 json.Unmarshal 会跳过未知字段）。
//
// 本函数是 agent 真实测量路径唯一该用的构建函数。
func BuildPingResultPayloadWithRoleFamilyAndMicros(taskID uint, pingType, role, family string, value int, valueUS int64, ticket string, finishedAt time.Time) interface{} {
	return buildPingResultPayload(taskID, pingType, role, family, value, &valueUS, PingProbeStats{}, ticket, finishedAt)
}

// BuildPingResultPayloadWithStats is the v1.8 additive path: the legacy
// value/value_us fields are unchanged, and the multi-probe/HTTP/address fields
// are written only when the corresponding pointer or string is present.
func BuildPingResultPayloadWithStats(taskID uint, pingType, role, family string, value int, valueUS int64, stats PingProbeStats, ticket string, finishedAt time.Time) interface{} {
	return buildPingResultPayload(taskID, pingType, role, family, value, &valueUS, stats, ticket, finishedAt)
}

// buildPingResultPayload 组装 ping 结果通知；valueUS 为 nil 时不写 value_us（旧形状）。
func buildPingResultPayload(taskID uint, pingType, role, family string, value int, valueUS *int64, stats PingProbeStats, ticket string, finishedAt time.Time) interface{} {
	params := map[string]interface{}{
		"task_id":     taskID,
		"ping_type":   pingType,
		"value":       value,
		"finished_at": finishedAt.Format(time.RFC3339Nano),
	}
	if role != "" {
		params["role"] = role
	}
	if family != "" {
		params["family"] = family
	}
	if ticket != "" {
		params["ticket"] = ticket
	}
	if valueUS != nil {
		params["value_us"] = *valueUS
	}
	if stats.Attempts != nil {
		params["attempts"] = *stats.Attempts
	}
	if stats.Success != nil {
		params["success"] = *stats.Success
	}
	if stats.LossPct != nil {
		params["loss_pct"] = *stats.LossPct
	}
	if stats.MinUS != nil {
		params["min_us"] = *stats.MinUS
	}
	if stats.AvgUS != nil {
		params["avg_us"] = *stats.AvgUS
	}
	if stats.MaxUS != nil {
		params["max_us"] = *stats.MaxUS
	}
	if stats.JitterUS != nil {
		params["jitter_us"] = *stats.JitterUS
	}
	if stats.HTTP != nil {
		params["http"] = buildHTTPProbeReportPayload(stats.HTTP)
	}
	if stats.ResolvedIP != "" {
		params["resolved_ip"] = stats.ResolvedIP
	}
	if stats.ResolvedFamily != "" {
		params["resolved_family"] = stats.ResolvedFamily
	}
	if stats.ProbeStatus != "" {
		params["probe_status"] = stats.ProbeStatus
	}
	if stats.ProbeReason != "" {
		params["probe_reason"] = stats.ProbeReason
	}
	if stats.ProbeMode != "" {
		params["probe_mode"] = stats.ProbeMode
	}
	return Request{
		JSONRPC: Version,
		Method:  MethodAgentPingResult,
		Params:  params,
	}
}

// buildHTTPProbeReportPayload keeps the nested HTTP keys out of the top-level
// ping-builder contract test. The shared HTTPProbeReport struct is compared
// across the two protocol copies; this helper only decides which present
// pointers reach the wire.
func buildHTTPProbeReportPayload(http *HTTPProbeReport) map[string]interface{} {
	out := map[string]interface{}{}
	if http.DNSUS != nil {
		out["dns_us"] = *http.DNSUS
	}
	if http.TCPUS != nil {
		out["tcp_us"] = *http.TCPUS
	}
	if http.TLSUS != nil {
		out["tls_us"] = *http.TLSUS
	}
	if http.TTFBUS != nil {
		out["ttfb_us"] = *http.TTFBUS
	}
	if http.TotalUS != nil {
		out["total_us"] = *http.TotalUS
	}
	if http.StatusCode != nil {
		out["status_code"] = *http.StatusCode
	}
	if http.Redirects != nil {
		out["redirects"] = *http.Redirects
	}
	if http.TLSExpiryDays != nil {
		out["tls_expiry_days"] = *http.TLSExpiryDays
	}
	if http.Reachable != nil {
		out["reachable"] = *http.Reachable
	}
	if http.Available != nil {
		out["available"] = *http.Available
	}
	return out
}

func BindParams(raw interface{}, target interface{}) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

func BindResult(raw interface{}, target interface{}) error {
	return BindParams(raw, target)
}
