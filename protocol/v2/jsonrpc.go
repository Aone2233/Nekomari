package v2

import (
	"bytes"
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
	// MethodAgentUpdate 让面板指定一个节点要运行的版本（roadmap H6）。
	//
	// 这份文件与 agent/protocol/v2/jsonrpc.go 是同一协议的两份副本（面板与 agent 是两个模块，无法共享
	// 代码），手工保持同步 —— 两侧各有一个测试断言方法名集合一致，否则漂移只会表现为「事件发出去了但
	// agent 说 unknown method」。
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

// UnlockParams 是 agent.unlock 的负载：探针从自己的出口测得的解锁结论。
//
// 为什么由探针测而不是服务端测：解锁取决于【发起请求的那个 IP】，服务端在别的机房，
// 只能测到它自己。出口地址随结果一起上来，因为它不总是节点自己的地址 —— 本机群里
// 有主机是经由另一台节点出网的。
type UnlockParams struct {
	EgressIP       string       `json:"egress_ip,omitempty"`
	EgressRegion   string       `json:"egress_region,omitempty"`
	ProbedAt       time.Time    `json:"probed_at"`
	Results        []UnlockItem `json:"results"`
	Routes         []RouteItem  `json:"routes,omitempty"`
	RoutesProbedAt time.Time    `json:"routes_probed_at,omitempty"`
}

type RouteItem struct {
	Carrier string `json:"carrier"`
	Target  string `json:"target"`
	Label   string `json:"label"`
	Reached bool   `json:"reached"`
	Hops    int    `json:"hops"`
	Error   string `json:"error,omitempty"`
}

// UnlockItem 是单个服务的结论。字段与 agent/unlock.Result 一一对应；服务端与探针是
// 两个独立模块，所以这里重新声明而不是共享类型 —— 线上形状就是这个结构体。
type UnlockItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Region string `json:"region,omitempty"`
	Basis  string `json:"basis"`
	Detail string `json:"detail,omitempty"`
}

type Request struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
	ID      any    `json:"id,omitempty"`
}

// RawRequest is the wire shape of one inbound JSON-RPC request whose params
// have not been decoded yet.
//
// The panel has to hand the params to a method-specific struct. Decoding them
// through Request.Params (an untyped `any`) builds a map[string]any for the
// whole payload — every number, nested object and string — only to marshal it
// back to JSON and unmarshal it into the typed struct. RawRequest keeps the
// params as the bytes that arrived, so the payload is decoded exactly once, by
// the code that knows what it is.
//
// Request itself is unchanged: it is the shape this protocol uses when the
// panel *builds* a message (web/agent, web/rpc/jsonrpc), where the params are
// Go values that still have to be marshalled onto the wire.
type RawRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	ID      any             `json:"id,omitempty"`
}

// DecodeParams unmarshals the request params into target.
//
// Params are optional in JSON-RPC, and an omitted or explicitly null value
// leaves target untouched and reports no error, so method defaults keep
// applying exactly as they did when the params travelled through an untyped
// map.
func (r RawRequest) DecodeParams(target any) error {
	params := bytes.TrimSpace(r.Params)
	if len(params) == 0 || bytes.Equal(params, []byte("null")) {
		return nil
	}
	return json.Unmarshal(params, target)
}

type Response struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

// UpdateParams 是一次指定版本升级的请求，或一次取消。Target 为空表示取消指定、回到跟随最新发布。
type UpdateParams struct {
	Target string `json:"target"`
}

type Event struct {
	ID        string    `json:"id"`
	Method    string    `json:"method"`
	Params    any       `json:"params,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type ReportParams struct {
	Report      Report   `json:"report"`
	AckEventIDs []string `json:"ack_event_ids,omitempty"`
}

type Message struct {
	Type      string `json:"type"`
	Content   string `json:"content"`
	Sender    string `json:"sender"`
	Timestamp int64  `json:"timestamp"`
}

type IPAddress struct {
	Ipv4 string `json:"ipv4"`
	Ipv6 string `json:"ipv6"`
}

type Report struct {
	UUID        string            `json:"uuid,omitempty"`
	CPU         CPUReport         `json:"cpu"`
	Ram         RamReport         `json:"ram"`
	Swap        RamReport         `json:"swap"`
	Load        LoadReport        `json:"load"`
	Disk        DiskReport        `json:"disk"`
	Network     NetworkReport     `json:"network"`
	Connections ConnectionsReport `json:"connections"`
	GPU         *GPUDetailReport  `json:"gpu,omitempty"`
	Uptime      int64             `json:"uptime"`
	Process     int               `json:"process"`
	// Backup 是可选的备份新鲜度上报。agent 未配置备份状态文件时为 nil，
	// 因此不影响未使用该功能的部署，也不会写入任何 point。
	Backup                *BackupReport `json:"backup,omitempty"`
	Message               string        `json:"message"`
	Method                string        `json:"method,omitempty"`
	UpdatedAt             time.Time     `json:"updated_at"`
	SampledAt             time.Time     `json:"sampled_at,omitempty"`
	ReceivedAt            time.Time     `json:"received_at,omitempty"`
	SampleIntervalSeconds float64       `json:"sample_interval_seconds,omitempty"`
	CounterEpoch          string        `json:"counter_epoch,omitempty"`
	CounterScope          string        `json:"counter_scope,omitempty"`
	// BootIDHash is a hash of the Linux boot id. It is empty when unavailable
	// (non-Linux, unreadable procfs) and must never be treated as a restart.
	BootIDHash string            `json:"boot_id_hash,omitempty"`
	Quality    map[string]string `json:"quality,omitempty"`
}

// BoundedPayload limits retained strings and GPU cardinality before queueing.
func (r Report) BoundedPayload() bool {
	size := len(r.UUID) + len(r.CPU.Name) + len(r.CPU.Arch) + len(r.Message) + len(r.Method) + len(r.CounterEpoch) + len(r.CounterScope) + len(r.BootIDHash)
	if len(r.CounterScope) > 16 || len(r.CounterEpoch) > 128 || len(r.BootIDHash) > 128 || len(r.Quality) > 16 {
		return false
	}
	if len(r.Disk.Mounts) > 64 {
		return false
	}
	for _, mount := range r.Disk.Mounts {
		size += len(mount.Device) + len(mount.Mountpoint) + len(mount.FSType)
	}
	for key, value := range r.Quality {
		size += len(key) + len(value)
	}
	if r.Backup != nil {
		size += len(r.Backup.Message)
	}
	if r.GPU != nil {
		if len(r.GPU.DetailedInfo) > 32 {
			return false
		}
		for _, gpu := range r.GPU.DetailedInfo {
			size += len(gpu.Name)
		}
	}
	return size <= 4096
}

// BackupReport 是备份新鲜度上报。
//
// 动机：备份「有没有在跑」和「最后一次成功是什么时候」往往没有人看，
// 直到真需要恢复时才发现已经坏了几个月。把最后成功时间变成可监控的指标，
// 就能用与主机指标相同的方式设阈值/基线告警。
type BackupReport struct {
	// AgeSeconds 距最后一次【成功】备份的秒数；-1 表示无法确定
	//（状态文件缺失或不可解析），此时 Ok 必为 0。
	AgeSeconds int64 `json:"age_seconds"`
	// Ok 为 1 表示最近一次备份成功，0 表示失败或状态未知。
	Ok int `json:"ok"`
	// Message 是可选的人类可读说明（例如失败原因），便于排查。
	Message string `json:"message,omitempty"`
}

type CPUReport struct {
	Name  string  `json:"name,omitempty"`
	Cores int     `json:"cores,omitempty"`
	Arch  string  `json:"arch,omitempty"`
	Usage float64 `json:"usage,omitempty"`
	// IntervalSeconds is the actual interval the host usage was averaged over.
	// Empty/zero means the Agent could not state it; the Panel then treats the
	// sample as unknown rather than presenting an unqualified percentage.
	IntervalSeconds float64          `json:"interval_seconds,omitempty"`
	Cgroup          *CgroupCPUReport `json:"cgroup,omitempty"`
}

type CgroupCPUReport struct {
	UsagePercent          *float64 `json:"usage_percent,omitempty"`
	QuotaCores            *float64 `json:"quota_cores,omitempty"`
	ThrottledSecondsTotal *float64 `json:"throttled_seconds_total,omitempty"`
}

type GPUDetailReport struct {
	Count        int             `json:"count"`
	AverageUsage float64         `json:"average_usage"`
	DetailedInfo []GPUDeviceInfo `json:"detailed_info"`
}

type GPUDeviceInfo struct {
	Name        string  `json:"name"`
	MemoryTotal int64   `json:"memory_total"`
	MemoryUsed  int64   `json:"memory_used"`
	Utilization float64 `json:"utilization"`
	Temperature int     `json:"temperature"`
}

type RamReport struct {
	Total int64 `json:"total"`
	Used  int64 `json:"used"`
	// Additive detail from /proc/meminfo. Pointers keep "not collected"
	// distinct from a measured zero.
	Available *int64 `json:"available,omitempty"`
	Cached    *int64 `json:"cached,omitempty"`
	Buffers   *int64 `json:"buffers,omitempty"`
	Zswap     *int64 `json:"zswap,omitempty"`
	Mode      string `json:"mode,omitempty"`
}

type LoadReport struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

type DiskReport struct {
	Total int64 `json:"total"`
	Used  int64 `json:"used"`
	// Mounts is the additive per-mount detail. It is capped by the Agent and
	// may be partial; missing mounts are not zero. The sum above remains the
	// compatibility value.
	Mounts []DiskMountReport `json:"mounts,omitempty"`
}

type DiskMountReport struct {
	Device     string `json:"device,omitempty"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype,omitempty"`
	Total      int64  `json:"total"`
	Used       int64  `json:"used"`
}

type NetworkReport struct {
	TCPRetransPercent *float64 `json:"tcp_retrans_percent,omitempty"`
	// Additive TCP counters. Empty means the Agent could not read
	// /proc/net/snmp; a measured zero is a present pointer to 0.
	TCPOutSegs     *uint64 `json:"tcp_outsegs,omitempty"`
	TCPRetransSegs *uint64 `json:"tcp_retranssegs,omitempty"`
	Up             int64   `json:"up"`
	Down           int64   `json:"down"`
	// TotalUp / TotalDown 是内核自开机以来的累计字节数：单调，可以做差得到"这段时间用了多少"。
	TotalUp   int64 `json:"totalUp"`
	TotalDown int64 `json:"totalDown"`
	// CycleUp / CycleDown 是自计费周期重置日以来的累计流量（--month-rotate）。
	//
	// 它**不是**计数器：跨周期会归零。面板必须按 gauge 存它的最后值，而不是对采样求和
	// （求和等于"累计值 × 采样次数"），也不要对它取差值（那会把整个累计当增量）。
	CycleUp   int64 `json:"cycleUp,omitempty"`
	CycleDown int64 `json:"cycleDown,omitempty"`
}

type ConnectionsReport struct {
	TCP int `json:"tcp"`
	UDP int `json:"udp"`
}

type BasicInfoParams struct {
	Info map[string]interface{} `json:"info"`
}

// HTTPProbeReport is the additive HTTP phase breakdown. Every field is a
// pointer so an absent measurement is distinguishable from a measured zero.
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
	// single legacy GET that replaced a rejected HEAD. Additive: absent on
	// legacy probes, ignored by an older panel.
	Method   string `json:"method,omitempty"`
	Fallback bool   `json:"fallback,omitempty"`
}

// PingProbeStats is the additive multi-probe summary. Old Agents omit it;
// old Panels ignore it. A measured zero (success=0, loss_pct=0) is distinct
// from an absent field because every field is a pointer.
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

type PingResultParams struct {
	TaskID   uint   `json:"task_id"`
	PingType string `json:"ping_type"`
	Value    int    `json:"value"`
	// ValueUS 是同一测量结果的微秒精度值（新 agent 上报的 value_us）。
	//
	// 旧 agent 不发这个字段，此时为 0，面板回退到 Value（整数毫秒）。落库形态不变：
	// 仍然写 ping.latency_ms 这一条序列，只是值从整数毫秒变成小数毫秒
	// （420 µs → 0.42 ms）—— 不新增指标、不新增标签、不新增序列。
	ValueUS    int64     `json:"value_us,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
	// Role 为空表示主目标；"reference" 表示这是参考点的结果。
	Role string `json:"role,omitempty"`
	// Family 是本次测量实际使用的地址族（"ipv4"/"ipv6"）。
	// 目标是域名时由各节点自行解析，双栈域名可能落到不同族；面板靠它把
	// 「同一任务、不同路径」拆成两条序列。旧 agent 不发该字段，此时为空，
	// 行为与改动前完全一致。
	Family string `json:"family,omitempty"`
	// Ticket echoes the panel's per-dispatch fan-out ticket. Empty means the
	// panel did not send one (old panel) or the Agent did not echo it (old
	// Agent); the panel then falls back to the pre-ticket (node, task) match.
	Ticket string `json:"ticket,omitempty"`
	// Additive v1.8 probe-truth fields. Omitted by old Agents; zero values are
	// always accompanied by the pointer, so `success=0` is not an absent field.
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

type TaskResultParams struct {
	TaskID     string    `json:"task_id"`
	Result     string    `json:"result"`
	ExitCode   int       `json:"exit_code"`
	FinishedAt time.Time `json:"finished_at"`
}

type PullParams struct {
	Capabilities []string `json:"capabilities,omitempty"`
	AckEventIDs  []string `json:"ack_event_ids,omitempty"`
	LastEventID  string   `json:"last_event_id,omitempty"`
}

type ExecParams struct {
	TaskID  string `json:"task_id"`
	Command string `json:"command"`
}

type PingParams struct {
	TaskID uint   `json:"ping_task_id"`
	Type   string `json:"ping_type"`
	Target string `json:"ping_target"`
	// Reference 非空时，agent 会在同一周期额外探测该目标，
	// 并以 role="reference" 上报，用于主机 vs 网关的路径归因。
	Reference string `json:"ping_reference,omitempty"`
	// Additive v1.8 fields. Zero/empty means legacy single-probe behavior, so an
	// old panel talking to a new agent is unchanged.
	ProbeAttempts       int    `json:"probe_attempts,omitempty"`
	ProbeSpacingMS      int    `json:"probe_spacing_ms,omitempty"`
	ProbeTimeoutMS      int    `json:"probe_timeout_ms,omitempty"`
	HTTPMode            string `json:"http_mode,omitempty"`
	HTTPExpectedStatus  string `json:"http_expected_status,omitempty"`
	HTTPProbeMethod     string `json:"http_probe_method,omitempty"`
	IPVersionPreference string `json:"ip_version_preference,omitempty"`
	// Ticket correlates the result with one planned fan-out cycle on the
	// panel. Additive: old Agents ignore it and report no ticket, which the
	// panel accepts as the legacy match; new Agents echo it so a delayed
	// result cannot consume the next cycle's followers.
	Ticket string `json:"ticket,omitempty"`
}

type MessageParams struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type EventParams struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

type TerminalRequestParams struct {
	RequestID string `json:"request_id"`
}

// FileOperation is metadata-only. File contents travel through the dedicated
// HTTP transfer endpoint rather than through JSON-RPC.
type FileOperation struct {
	UUID      string         `json:"uuid"`
	RequestID string         `json:"request_id"`
	Op        string         `json:"op"`
	Args      map[string]any `json:"args,omitempty"`
}

type FileResult struct {
	UUID      string          `json:"uuid"`
	RequestID string          `json:"request_id"`
	OK        bool            `json:"ok"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
}

func Success(id any, result any) Response {
	return Response{JSONRPC: Version, ID: id, Result: result}
}

func Error(id any, code int, message string, data any) Response {
	return Response{JSONRPC: Version, ID: id, Error: &RPCError{Code: code, Message: message, Data: data}}
}
