package jsonrpc

import (
	"context"
	"strconv"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/eventlog"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

// admin.events.go
// 节点生命周期事件（重启、公网地址变化）的读取入口。
//
// 这些行由上报路径写入（web/api/client），这里只读：查询是运维动作，写入是运行的副作用，
// 两者共用一个表就是它们要回答同一个问题的原因 ——「这台机器什么时候重启过、什么时候换过地址」。

const (
	maxAdminEventLimit = 500
	maxAdminEventDays  = 90
)

func init() {
	RegisterWithGroupAndMeta("getEvents", rpc.RoleAdmin, adminGetEvents, &rpc.MethodMeta{
		Name:    "admin:getEvents",
		Summary: "Recent node lifecycle events (reboot, public-address change), newest first",
		Params: []rpc.ParamMeta{
			{Name: "client_uuid", Type: "string", Description: "Optional exact node filter"},
			{Name: "kind", Type: "string", Description: "Optional exact kind filter, e.g. reboot or ip_change"},
			{Name: "days", Type: "string", Description: "Look-back window in days (default 7, max 90)"},
			{Name: "limit", Type: "string", Description: "Page size (default 100, max 500)"},
			{Name: "page", Type: "string", Description: "One-based page number (default 1)"},
		},
	})
}

func adminGetEvents(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ClientUUID string `json:"client_uuid"`
		Kind       string `json:"kind"`
		Days       string `json:"days"`
		Limit      string `json:"limit"`
		Page       string `json:"page"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}

	limit, rpcErr := adminEventIntParam(params.Limit, 100, maxAdminEventLimit, "limit")
	if rpcErr != nil {
		return nil, rpcErr
	}
	page, rpcErr := adminEventIntParam(params.Page, 1, 0, "page")
	if rpcErr != nil {
		return nil, rpcErr
	}
	days, rpcErr := adminEventIntParam(params.Days, 7, maxAdminEventDays, "days")
	if rpcErr != nil {
		return nil, rpcErr
	}
	// The same overflow guard adminGetLogs applies: (page-1)*limit must stay representable.
	if page-1 > int(^uint(0)>>1)/limit {
		return nil, rpc.MakeError(rpc.InvalidParams, "page and limit produce an offset that is too large", nil)
	}

	events, total, err := eventlog.List(ctx, dbcore.GetDBInstance(), eventlog.Filter{
		ClientUUID: params.ClientUUID,
		Kind:       params.Kind,
		Since:      time.Now().UTC().AddDate(0, 0, -days),
		Limit:      limit,
		Offset:     (page - 1) * limit,
	})
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to retrieve events: "+err.Error(), nil)
	}
	return map[string]any{"events": events, "total": total}, nil
}

// adminEventIntParam parses one optional numeric string parameter. An empty value takes def, and
// max caps a value that is too large instead of rejecting it: a caller asking for more than the
// ceiling gets the ceiling, which is what the panel's own UI does.
func adminEventIntParam(raw string, def, max int, name string) (int, *rpc.JsonRpcError) {
	if raw == "" {
		return def, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, rpc.MakeError(rpc.InvalidParams, "Invalid "+name+": "+raw, nil)
	}
	if max > 0 && value > max {
		return max, nil
	}
	return value, nil
}
