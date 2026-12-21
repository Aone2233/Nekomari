package jsonrpc

// admin.certificates.go
//
// 证书资产视图。指标 http.tls_expiry_days 从 Probe Truth 就在上报了，但没有
// 任何地方按"证书"这个维度把它读出来：节点详情里的曲线能看出某条线掉下来，
// 看不出"全舰队还有几张证书进了一周"。

import (
	"context"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/internal/certwatch"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

func init() {
	reg("listCertificateExpiry", adminListCertificateExpiry,
		"HTTP probe certificates with their remaining validity, newest reading per node and task")
}

func adminListCertificateExpiry(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	store := metricstore.GetStore()
	if store == nil {
		return nil, rpc.MakeLocalizedError(rpc.InternalError, "Metric store is not initialized", "metric_store_unavailable")
	}
	pingTasks, err := getAllPingTasksCached()
	if err != nil {
		return nil, rpc.MakeLocalizedError(rpc.InternalError, "Failed to load probe tasks", "ping_tasks_unavailable")
	}
	nodes, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return nil, rpc.MakeLocalizedError(rpc.InternalError, "Failed to load nodes", "clients_unavailable")
	}
	rows, err := certwatch.Rows(ctx, store, pingTasks, nodes, time.Now().UTC())
	if err != nil {
		return nil, rpc.MakeLocalizedError(rpc.InternalError, "Failed to read certificate readings", "certificate_read_failed")
	}
	if rows == nil {
		// An empty inventory is an empty list, not null: a client should not have
		// to distinguish "no certificates" from "the field was absent".
		rows = []certwatch.Row{}
	}
	return map[string]any{
		"rows":           rows,
		"tiers":          certwatch.AlertTiers,
		"lookback_hours": int(certwatch.Lookback.Hours()),
	}, nil
}
