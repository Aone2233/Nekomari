package jsonrpc

// admin.trafficcycle.go
// 节点的计费周期配置，以及面板侧影子累计的读取。
//
// 为什么这两件事在同一个文件里：配置决定"面板是否定义这个节点的周期"，影子累计是它的唯一
// 消费者。分成两处会让"配置了但没人算"和"算了但没人看"都变得看不出来。

import (
	"context"
	"errors"
	"time"

	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/cycle"
	"github.com/Aone2233/nekomari/internal/trafficcycle"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"gorm.io/gorm"
)

func init() {
	RegisterWithGroupAndMeta("setClientCycle", rpc.RoleAdmin, adminSetClientCycle, &rpc.MethodMeta{
		Name:    "admin:setClientCycle",
		Summary: "Set how one node's billing period is defined (mode, reset day/time, interval, anchor, timezone)",
		Params: []rpc.ParamMeta{
			{Name: "client_uuid", Type: "string", Required: true, Description: "Node to configure"},
			{Name: "mode", Type: "string", Required: true, Description: "agent | monthly | fixed_days | manual"},
			{Name: "reset_day", Type: "integer", Description: "monthly: day of the month the period starts, 1-31"},
			{Name: "reset_time", Type: "string", Description: "monthly: HH:MM:SS in the node's timezone, default 00:00:00"},
			{Name: "interval_days", Type: "integer", Description: "fixed_days/manual: length of one period"},
			{Name: "anchor_at", Type: "string", Description: "fixed_days/manual: RFC3339 instant the periods are counted from"},
			{Name: "timezone", Type: "string", Description: "IANA name, e.g. Europe/Berlin; empty means the panel's zone"},
		},
	})
	RegisterWithGroupAndMeta("getTrafficCycle", rpc.RoleAdmin, adminGetTrafficCycle, &rpc.MethodMeta{
		Name:    "admin:getTrafficCycle",
		Summary: "Read the panel's own billing-period total for one node, beside the number the node reports",
		Params: []rpc.ParamMeta{
			{Name: "client_uuid", Type: "string", Required: true, Description: "Node to read"},
		},
	})
}

func adminSetClientCycle(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ClientUUID   string `json:"client_uuid"`
		Mode         string `json:"mode"`
		ResetDay     int    `json:"reset_day"`
		ResetTime    string `json:"reset_time"`
		IntervalDays int    `json:"interval_days"`
		AnchorAt     string `json:"anchor_at"`
		Timezone     string `json:"timezone"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if params.ClientUUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "client_uuid is required", nil)
	}
	cfg := cycle.Config{
		Mode:         cycle.Mode(params.Mode),
		ResetDay:     params.ResetDay,
		ResetTime:    params.ResetTime,
		IntervalDays: params.IntervalDays,
		Timezone:     params.Timezone,
	}
	if params.AnchorAt != "" {
		anchor, err := time.Parse(time.RFC3339Nano, params.AnchorAt)
		if err != nil {
			return nil, rpc.MakeError(rpc.InvalidParams, "anchor_at must be RFC3339", nil)
		}
		cfg.Anchor = &anchor
	}
	// Validate before writing: a stored mode the panel cannot resolve would make every later report
	// log a failure, and a mode that silently degrades to "agent" would hide the intent.
	cfg, err := cfg.Normalize()
	if err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
	}

	db := dbcore.GetDBInstance().WithContext(ctx)
	var exists models.Client
	if err := db.Select("uuid").Where("uuid = ?", params.ClientUUID).Take(&exists).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, rpc.MakeError(rpc.InvalidParams, "no such node", nil)
		}
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	updates := map[string]any{
		"cycle_mode":          string(cfg.Mode),
		"cycle_reset_day":     cfg.ResetDay,
		"cycle_reset_time":    cfg.ResetTime,
		"cycle_interval_days": cfg.IntervalDays,
		"cycle_anchor_at":     cfg.Anchor,
		"cycle_timezone":      cfg.Timezone,
	}
	if err := db.Model(&models.Client{}).Where("uuid = ?", params.ClientUUID).Updates(updates).Error; err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}

	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, "node "+params.ClientUUID+" billing cycle set to "+string(cfg.Mode), "info")
	return map[string]any{"client_uuid": params.ClientUUID, "mode": string(cfg.Mode)}, nil
}

func adminGetTrafficCycle(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ClientUUID string `json:"client_uuid"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if params.ClientUUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "client_uuid is required", nil)
	}
	db := dbcore.GetDBInstance().WithContext(ctx)
	var client models.Client
	if err := db.Where("uuid = ?", params.ClientUUID).Take(&client).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, rpc.MakeError(rpc.InvalidParams, "no such node", nil)
		}
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	cfg := cycle.Config{
		Mode:         cycle.Mode(client.CycleMode),
		ResetDay:     client.CycleResetDay,
		ResetTime:    client.CycleResetTime,
		IntervalDays: client.CycleIntervalDays,
		Anchor:       client.CycleAnchorAt,
		Timezone:     client.CycleTimezone,
	}
	row, err := trafficcycle.Current(ctx, db, cfg, params.ClientUUID, time.Now().UTC())
	if errors.Is(err, cycle.ErrNoPanelCycle) {
		// The answer to "why is there no shadow" has to be a sentence, not an absent row.
		return map[string]any{"client_uuid": params.ClientUUID, "defined": false,
			"reason": "the panel does not define this node's cycle; its agent's --month-rotate is the only definition"}, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return map[string]any{"client_uuid": params.ClientUUID, "defined": true, "present": false}, nil
	}
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return map[string]any{
		"client_uuid": params.ClientUUID,
		"defined":     true,
		"present":     true,
		"period":      row.Period,
		"in":          row.In,
		"out":         row.Out,
		"agent_in":    row.AgentIn,
		"agent_out":   row.AgentOut,
		"drift_in":    row.In - row.AgentIn,
		"drift_out":   row.Out - row.AgentOut,
		"updated_at":  row.UpdatedAt,
	}, nil
}
