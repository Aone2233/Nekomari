package models

import "time"

// TrafficCycle is one node's billing period as the panel computes it, beside the total the node's
// agent reports for the same period.
//
// It exists to answer a question the panel could not: does the number it publishes match what the
// node measured? Today the published total is the agent's own ledger (report.network.cycleUp), and
// nothing in the panel can check it -- a node whose agent was reinstalled with a different
// --month-rotate reports a total for a different window under the same name.
//
// So this table is a shadow: it is written on every report and publishes nothing. The panel-side
// accumulation is In/Out, built from the kernel counters with the rules in internal/trafficcycle;
// AgentIn/AgentOut is what the node said. When the two disagree by more than a rounding error, one of
// the two is wrong and the row says which node to look at.
//
// LastIn/LastOut are the raw counters the next delta is taken from, kept in this row rather than in
// memory for the reason the reboot counter got its own event log: a panel restart must not lose the
// baseline, or the next report silently re-counts the whole cycle.
type TrafficCycle struct {
	ClientUUID string    `json:"client_uuid" gorm:"type:varchar(36);primaryKey;autoIncrement:false"`
	Period     string    `json:"period" gorm:"type:varchar(10);primaryKey;autoIncrement:false"`
	In         int64     `json:"in" gorm:"type:bigint;not null;default:0"`
	Out        int64     `json:"out" gorm:"type:bigint;not null;default:0"`
	AgentIn    int64     `json:"agent_in" gorm:"type:bigint;not null;default:0"`
	AgentOut   int64     `json:"agent_out" gorm:"type:bigint;not null;default:0"`
	LastIn     int64     `json:"last_in" gorm:"type:bigint;not null;default:-1"`
	LastOut    int64     `json:"last_out" gorm:"type:bigint;not null;default:-1"`
	LastBootID string    `json:"last_boot_id" gorm:"type:varchar(16)"`
	LastEpoch  string    `json:"last_epoch" gorm:"type:varchar(16)"`
	LastScope  string    `json:"-" gorm:"type:varchar(16);not null;default:''"`
	UpdatedAt  time.Time `json:"updated_at"`
}
