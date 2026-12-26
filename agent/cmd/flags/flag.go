package flags_pkg

import "time"

type Config struct {
	RouteTargets         string  `json:"route_targets" env:"AGENT_ROUTE_TARGETS"`
	RouteStateFile       string  `json:"route_state_file" env:"AGENT_ROUTE_STATE_FILE"`
	AutoDiscoveryKey     string  `json:"auto_discovery_key" env:"AGENT_AUTO_DISCOVERY_KEY"`         // 自动发现密钥
	DisableAutoUpdate    bool    `json:"disable_auto_update" env:"AGENT_DISABLE_AUTO_UPDATE"`       // 禁用自动更新
	DisableWebSsh        bool    `json:"disable_web_ssh" env:"AGENT_DISABLE_WEB_SSH"`               // 禁用远程控制（web ssh 和 rce）
	MemoryModeAvailable  bool    `json:"memory_mode_available" env:"AGENT_MEMORY_MODE_AVAILABLE"`   // [deprecated] 已弃用，请使用 MemoryIncludeCache
	Token                string  `json:"token" env:"AGENT_TOKEN"`                                   // Token
	TokenFile            string  `json:"token_file" env:"AGENT_TOKEN_FILE"`                         // 从文件读取 Token；避免 token 出现在进程命令行
	Endpoint             string  `json:"endpoint" env:"AGENT_ENDPOINT"`                             // 面板地址
	Interval             float64 `json:"interval" env:"AGENT_INTERVAL"`                             // 数据采集间隔，单位秒
	IgnoreUnsafeCert     bool    `json:"ignore_unsafe_cert" env:"AGENT_IGNORE_UNSAFE_CERT"`         // 忽略不安全的证书
	MaxRetries           int     `json:"max_retries" env:"AGENT_MAX_RETRIES"`                       // 最大重试次数
	ReconnectInterval    int     `json:"reconnect_interval" env:"AGENT_RECONNECT_INTERVAL"`         // 重连间隔，单位秒
	InfoReportInterval   int     `json:"info_report_interval" env:"AGENT_INFO_REPORT_INTERVAL"`     // 基础信息上报间隔，单位分钟
	IncludeNics          string  `json:"include_nics" env:"AGENT_INCLUDE_NICS"`                     // 仅统计网卡，逗号分隔的网卡名称列表，支持通配符
	ExcludeNics          string  `json:"exclude_nics" env:"AGENT_EXCLUDE_NICS"`                     // 统计时排除的网卡，逗号分隔的网卡名称列表，支持通配符
	IncludeMountpoints   string  `json:"include_mountpoints" env:"AGENT_INCLUDE_MOUNTPOINTS"`       // 磁盘统计的包含挂载点列表，使用分号分隔
	MonthRotate          int     `json:"month_rotate" env:"AGENT_MONTH_ROTATE"`                     // 流量统计的月份重置日期（0表示禁用）
	MemoryIncludeCache   bool    `json:"memory_include_cache" env:"AGENT_MEMORY_INCLUDE_CACHE"`     // 包括缓存/缓冲区的内存使用情况
	MemoryReportRawUsed  bool    `json:"memory_report_raw_used" env:"AGENT_MEMORY_REPORT_RAW_USED"` // 使用原始内存使用情况报告
	CustomDNS            string  `json:"custom_dns" env:"AGENT_CUSTOM_DNS"`                         // 使用的自定义DNS服务器
	DNSCacheTTL          int     `json:"dns_cache_ttl" env:"AGENT_DNS_CACHE_TTL"`                   // 探针 DNS 缓存秒数（0=关闭，保持每次探测重新解析；opt-in）
	EnableGPU            bool    `json:"enable_gpu" env:"AGENT_ENABLE_GPU"`                         // 启用详细GPU监控
	ShowWarning          bool    `json:"show_warning" env:"AGENT_SHOW_WARNING"`                     // Windows 上显示安全警告，作为子进程运行一次
	CustomIpv4           string  `json:"custom_ipv4" env:"AGENT_CUSTOM_IPV4"`                       // 自定义 IPv4 地址
	CustomIpv6           string  `json:"custom_ipv6" env:"AGENT_CUSTOM_IPV6"`                       // 自定义 IPv6 地址
	GetIpAddrFromNic     bool    `json:"get_ip_addr_from_nic" env:"AGENT_GET_IP_ADDR_FROM_NIC"`     // 从网卡获取IP地址
	HostProc             string  `json:"host_proc" env:"HOST_PROC"`                                 // 容器环境下宿主机/proc目录的挂载点，用于监控宿主机进程
	ConfigFile           string  `json:"config_file" env:"AGENT_CONFIG_FILE"`                       // JSON配置文件路径
	BackupStatusFile     string  `json:"backup_status_file" env:"AGENT_BACKUP_STATUS_FILE"`         // 备份状态 JSON 路径；配置后上报 backup.age_seconds / backup.ok
	UpdateRepo           string  `json:"update_repo" env:"AGENT_UPDATE_REPO"`                       // 自动更新的 GitHub 仓库（owner/name），默认本 fork
	DisableCompression   bool    `json:"disable_compression" env:"AGENT_DISABLE_COMPRESSION"`       // 禁用v2传输压缩（gzip 与 permessage-deflate）
	DisableWSCompression bool    `json:"disable_ws_compression" env:"AGENT_DISABLE_WS_COMPRESSION"` // 只禁用 WebSocket 的 permessage-deflate；POST gzip 仍按 disable_compression 控制
	PreferIPVersion      string  `json:"prefer_ip_version" env:"AGENT_PREFER_IP_VERSION"`           // 面板连接优先使用的 IP 版本：4 或 6
	MemoryProfile        string  `json:"memory_profile" env:"AGENT_MEMORY_PROFILE"`                 // Go 运行时软堆上限档位：guard（默认，防尖峰）| small（opt-in，更小 RSS）| off
	MemoryCeilingMiB     int     `json:"memory_ceiling_mib" env:"AGENT_MEMORY_CEILING_MIB"`         // 显式软堆上限（MiB），>0 时覆盖 profile 默认

}

var GlobalConfig = &Config{}

// ReportInterval 让实际采样和上报给面板的间隔一致。面板接受 1 到 300 秒。
func (c *Config) ReportInterval() time.Duration {
	if !(c.Interval >= 1) {
		return time.Second
	}
	return time.Duration(min(c.Interval, 300) * float64(time.Second))
}
