package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// Client represents a registered client device
type Client struct {
	UUID string `json:"uuid,omitempty" gorm:"type:varchar(36);primaryKey"`
	// Token is the credential the agent signs in with, so it is never serialized. What has
	// to carry it names it: admin:getClientToken and the export with credentials do.
	Token            string `json:"-" gorm:"type:varchar(255);unique;not null"`
	Name             string `json:"name" gorm:"type:varchar(100)"`
	CpuName          string `json:"cpu_name" gorm:"type:varchar(100)"`
	Virtualization   string `json:"virtualization" gorm:"type:varchar(50)"`
	Arch             string `json:"arch" gorm:"type:varchar(50)"`
	CpuCores         int    `json:"cpu_cores" gorm:"type:int"`
	CpuPhysicalCores int    `json:"cpu_physical_cores" gorm:"type:int"`
	OS               string `json:"os" gorm:"type:varchar(100)"`
	KernelVersion    string `json:"kernel_version" gorm:"type:varchar(100)"`
	GpuName          string `json:"gpu_name" gorm:"type:varchar(100)"`
	IPv4             string `json:"ipv4,omitempty" gorm:"type:varchar(100)"`
	IPv6             string `json:"ipv6,omitempty" gorm:"type:varchar(100)"`
	Region           string `json:"region" gorm:"type:varchar(100)"`
	Remark           string `json:"remark,omitempty" gorm:"type:longtext"`
	PublicRemark     string `json:"public_remark,omitempty" gorm:"type:longtext"`
	MemTotal         int64  `json:"mem_total" gorm:"type:bigint"`
	SwapTotal        int64  `json:"swap_total" gorm:"type:bigint"`
	DiskTotal        int64  `json:"disk_total" gorm:"type:bigint"`
	Version          string `json:"version,omitempty" gorm:"type:varchar(100)"`
	// LastBootIDHash is the boot identity this node last reported, kept in the panel's database.
	// The metric store compares boot ids inside an in-memory report batch, so a panel restart
	// forgets what it was comparing against and the next reboot goes uncounted; this column is the
	// durable copy that the event log reads. Never serialised: it is panel bookkeeping, and an
	// operator has no use for a truncated hash.
	LastBootIDHash string `json:"-" gorm:"type:varchar(16);not null;default:''"`
	// RestartCount is how many reboots the panel has recorded for this node, and it is the number
	// the system.restarts metric publishes. The metric used to derive its own count inside an
	// in-memory report batch, whose evidence a panel restart erased and whose history was kept one
	// day, so the count restarted at zero and disagreed with the event timeline for exactly the
	// reboots that happened while the panel was down. Incremented in the same transaction that
	// records the reboot event, so a row and a count cannot diverge.
	//
	// Not serialised: it is panel bookkeeping, and the metric is how a reader sees it.
	RestartCount int64 `json:"-" gorm:"not null;default:0"`
	// LastBootIDSince is when the stored boot identity was first seen, and the reason it exists is
	// the opposite of an optimisation: an identity change is only a reboot when the identity it
	// replaces had been stable. Two reporters behind one node UUID alternate identities every few
	// seconds, and without this the timeline records a reboot per report (32 rows in eleven minutes
	// for one node on 2026-12-24). The report path stamps it the first time it observes the stored
	// identity, so this is NULL only for a row written before the column existed and not yet seen.
	//
	// Not serialised: panel bookkeeping.
	LastBootIDSince *time.Time `json:"-"`
	// 最近接纳的采样时刻。与启动标识的首次观测时间、元数据修改时间互相独立。
	LastReportAtNS int64 `json:"-" gorm:"column:last_report_at_ns;not null;default:0"`
	// TargetVersion is the release the panel pinned this node to, or empty when
	// the node should track releases again. It lives in the panel's database, not
	// only in the agent's memory, so a rollout survives a panel restart: the panel
	// re-sends it whenever the node connects (see web/api/client/report_v2.go).
	TargetVersion string `json:"target_version,omitempty" gorm:"type:varchar(100)"`
	// TargetVersionPendingClear records that a cleared rollout target has not
	// reached the node yet, because the node was offline when the operator cleared
	// it. The agent only keeps its target in memory, so nothing else would tell
	// that node to stop tracking the old pin: it is re-sent an explicit empty
	// target when it connects (see web/api/client/report_v2.go).
	//
	// Not part of the client JSON: it is panel bookkeeping, not a property of the
	// node, and the admin agentVersions row exposes it explicitly instead.
	TargetVersionPendingClear bool `json:"-" gorm:"default:false"`
	// What the agent reported about this host's ICMP sockets: "raw", "ping",
	// "none", or "" when an older agent has not said. The empty value means
	// *unknown*, and the UI must render it as unknown rather than as a denial --
	// an agent that has never reported is not a node that cannot probe.
	ICMPCapability string     `json:"icmp_capability,omitempty" gorm:"type:varchar(10)"`
	Weight         int        `json:"weight" gorm:"type:int"`
	Price          float64    `json:"price"`
	BillingCycle   int        `json:"billing_cycle"`
	AutoRenewal    bool       `json:"auto_renewal" gorm:"default:false"` // 是否自动续费
	Currency       string     `json:"currency" gorm:"type:varchar(20);default:'$'"`
	ExpiredAt      *time.Time `json:"expired_at" gorm:"type:timestamp"`
	Group          string     `json:"group" gorm:"type:varchar(100)"`
	Tags           string     `json:"tags" gorm:"type:text"` // split by ';'
	Hidden         bool       `json:"hidden" gorm:"default:false"`
	// The billing period as the panel defines it, when it defines it at all. Mode defaults to
	// "agent", which means the node's own --month-rotate decides and the panel computes nothing --
	// the old behaviour, and the only value an upgrade can land on. See internal/cycle for the modes
	// and the rules; a node's own agent is in its host's timezone, which is why Timezone is here at
	// all and not inherited from the panel.
	CycleMode         string     `json:"cycle_mode,omitempty" gorm:"type:varchar(16);not null;default:'agent'"`
	CycleResetDay     int        `json:"cycle_reset_day,omitempty" gorm:"type:int;not null;default:0"`
	CycleResetTime    string     `json:"cycle_reset_time,omitempty" gorm:"type:varchar(8);not null;default:''"`
	CycleIntervalDays int        `json:"cycle_interval_days,omitempty" gorm:"type:int;not null;default:0"`
	CycleAnchorAt     *time.Time `json:"cycle_anchor_at,omitempty" gorm:"type:timestamp"`
	CycleTimezone     string     `json:"cycle_timezone,omitempty" gorm:"type:varchar(64);not null;default:''"`
	TrafficLimit      int64      `json:"traffic_limit" gorm:"type:bigint"`
	TrafficLimitType  string     `json:"traffic_limit_type" gorm:"type:varchar(10);default:'max'"` // 流量阈值类型：sum max min up down
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// UserRole is the account's permission tier. The empty string is the legacy
// value for every row written before roles existed and is read as RoleAdmin, so
// an upgrade never demotes the account that was already able to do everything.
const (
	UserRoleAdmin    = "admin"
	UserRoleOperator = "operator"
	UserRoleViewer   = "viewer"
)

// User represents an authenticated user
type User struct {
	UUID      string `json:"uuid,omitempty" gorm:"type:varchar(36);primaryKey"`
	Username  string `json:"username" gorm:"type:varchar(50);unique;not null"`
	Passwd    string `json:"passwd,omitempty" gorm:"type:varchar(255);not null"` // Hashed password
	SSOType   string `json:"sso_type" gorm:"type:varchar(20)"`                   // e.g., "github", "google"
	SSOID     string `json:"sso_id" gorm:"type:varchar(100)"`                    // OAuth provider's user ID
	TwoFactor string `json:"two_factor,omitempty" gorm:"type:varchar(255)"`      // 2FA secret
	// Role 是账号权限档位。空值表示角色功能上线前的行，一律按 admin 读取，
	// 迁移时也会被 backfill 成 admin —— 升级不会让既有账号失去权限。
	Role      string    `json:"role,omitempty" gorm:"type:varchar(16);not null;default:''"`
	Sessions  []Session `json:"sessions,omitempty" gorm:"foreignKey:UUID;references:UUID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EffectiveRole returns the stored role, treating the legacy empty value as admin.
func (u User) EffectiveRole() string {
	switch u.Role {
	case UserRoleAdmin, UserRoleOperator, UserRoleViewer:
		return u.Role
	default:
		// Unknown or legacy: never silently narrow or widen to something else.
		return UserRoleAdmin
	}
}

// Session manages user sessions
type Session struct {
	UUID string `json:"uuid" gorm:"type:varchar(36)"`
	// Session is the token that signs in, so it is never serialized. What a listing
	// shows in its place is accounts.SessionID.
	Session         string    `json:"-" gorm:"type:varchar(255);primaryKey;uniqueIndex:idx_sessions_session;not null"`
	UserAgent       string    `json:"user_agent" gorm:"type:text"`
	Ip              string    `json:"ip" gorm:"type:varchar(100)"`
	LoginMethod     string    `json:"login_method" gorm:"type:varchar(50)"`
	LatestOnline    time.Time `json:"latest_online" gorm:"type:timestamp"`
	LatestUserAgent string    `json:"latest_user_agent" gorm:"type:text"`
	LatestIp        string    `json:"latest_ip" gorm:"type:varchar(100)"`
	Expires         time.Time `json:"expires" gorm:"not null"`
	CreatedAt       time.Time `json:"created_at"`
}

// Record logs client metrics over time
type Record struct {
	Client         string    `json:"client" gorm:"type:varchar(36);index"`
	Time           time.Time `json:"time" gorm:"index"`
	Cpu            float32   `json:"cpu" gorm:"type:decimal(5,2)"` // e.g., 75.50%
	Gpu            float32   `json:"gpu" gorm:"type:decimal(5,2)"`
	Ram            int64     `json:"ram" gorm:"type:bigint"`
	RamTotal       int64     `json:"ram_total" gorm:"type:bigint"`
	Swap           int64     `json:"swap" gorm:"type:bigint"`
	SwapTotal      int64     `json:"swap_total" gorm:"type:bigint"`
	Load           float32   `json:"load" gorm:"type:decimal(5,2)"`
	Temp           float32   `json:"temp" gorm:"type:decimal(5,2)"`
	Disk           int64     `json:"disk" gorm:"type:bigint"`
	DiskTotal      int64     `json:"disk_total" gorm:"type:bigint"`
	NetIn          int64     `json:"net_in" gorm:"type:bigint"`
	NetOut         int64     `json:"net_out" gorm:"type:bigint"`
	NetTotalUp     int64     `json:"net_total_up" gorm:"type:bigint"`
	NetTotalDown   int64     `json:"net_total_down" gorm:"type:bigint"`
	TrafficUp      int64     `json:"traffic_up" gorm:"type:bigint"`
	TrafficDown    int64     `json:"traffic_down" gorm:"type:bigint"`
	Process        int       `json:"process"`
	Connections    int       `json:"connections"`
	ConnectionsUdp int       `json:"connections_udp"`
	// BackupAge 距最后一次成功备份的秒数（-1 = 未知）。
	// 命名保持与其它字段一致，使负载告警的反射取值路径可直接使用 "BackupAge"。
	BackupAge int64 `json:"backup_age" gorm:"type:bigint"`
	// BackupOk 1=最近一次备份成功，0=失败或未知。
	BackupOk int `json:"backup_ok" gorm:"type:int"`
	//Uptime         int64     `json:"uptime" gorm:"type:bigint"`
}

// GPURecord logs individual GPU metrics over time
type GPURecord struct {
	Client      string    `json:"client" gorm:"type:varchar(36);index"` // 客户端UUID
	Time        time.Time `json:"time" gorm:"index"`                    // 记录时间
	DeviceIndex int       `json:"device_index" gorm:"index"`            // GPU设备索引 (0,1,2...)
	DeviceName  string    `json:"device_name" gorm:"type:varchar(100)"` // GPU型号
	MemTotal    int64     `json:"mem_total" gorm:"type:bigint"`         // 显存总量(字节)
	MemUsed     int64     `json:"mem_used" gorm:"type:bigint"`          // 显存使用(字节)
	Utilization float32   `json:"utilization" gorm:"type:decimal(5,2)"` // GPU使用率(%)
	Temperature int       `json:"temperature"`                          // GPU温度(°C)
}

// StringArray represents a slice of strings stored as JSON in the database
// StringArray 存储为 JSON 的字符串切片类型
type StringArray []string

func (sa *StringArray) Scan(value interface{}) error {
	var bytes []byte
	switch v := value.(type) {
	case nil:
		*sa = StringArray{}
		return nil
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return fmt.Errorf("failed to scan StringArray: unsupported value type %T", value)
	}
	if len(bytes) == 0 {
		*sa = StringArray{}
		return nil
	}
	return json.Unmarshal(bytes, sa)
}

func (sa StringArray) Value() (driver.Value, error) {
	return json.Marshal(sa)
}
