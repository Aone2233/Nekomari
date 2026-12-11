package jsonrpc

import (
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/database/tasks"
	"github.com/Aone2233/nekomari/internal/scheduler"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

// G7 is additive and opt-in: the task field must round-trip through the real
// create/edit RPCs, the zero value must stay legacy GET, and an unknown value
// must be rejected instead of silently stored.
func TestPingTaskHTTPProbeMethodRoundTrip(t *testing.T) {
	db := dbcore.GetDBInstance()
	t.Cleanup(func() { scheduler.RemovePrefix("ping:") })

	params := map[string]any{
		"name": "probe-method-fixture", "target": "127.0.0.1:18080",
		"type": "http", "interval": 3600, "default_on": true,
		"probe_attempts": 1, "http_probe_method": "head",
	}
	if _, err := adminAddPingTaskWith(nil, &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: "admin:addPingTask", Params: params}, nil); err != nil {
		t.Fatalf("create with http_probe_method=head: %+v", err)
	}
	var task models.PingTask
	if err := db.Where("name = ?", "probe-method-fixture").Take(&task).Error; err != nil {
		t.Fatalf("load created task: %v", err)
	}
	t.Cleanup(func() { _ = db.Delete(&models.PingTask{}, task.Id) })
	if task.HTTPProbeMethod != "head" {
		t.Fatalf("persisted http_probe_method = %q, want head", task.HTTPProbeMethod)
	}

	// Edit to range, through the same RPC the panel uses.
	_, editErr := adminEditPingTaskWith(&rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: "admin:editPingTask", Params: map[string]any{
		"tasks": []map[string]any{{
			"id": task.Id, "name": task.Name, "type": task.Type, "target": task.Target,
			"interval": task.Interval, "clients": []string{}, "probe_attempts": 1,
			"http_probe_method": "range",
		}},
	}}, true, tasks.EditPingTask)
	if editErr != nil {
		t.Fatalf("edit to range: %+v", editErr)
	}
	var after models.PingTask
	if err := db.First(&after, task.Id).Error; err != nil {
		t.Fatalf("reload task: %v", err)
	}
	if after.HTTPProbeMethod != "range" {
		t.Fatalf("http_probe_method after edit = %q, want range", after.HTTPProbeMethod)
	}

	// An unknown verb must be refused, not coerced.
	bad := map[string]any{
		"name": "probe-method-bad", "target": "127.0.0.1:18080",
		"type": "http", "interval": 3600, "default_on": true,
		"probe_attempts": 1, "http_probe_method": "post",
	}
	if _, err := adminAddPingTaskWith(nil, &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: "admin:addPingTask", Params: bad}, nil); err == nil {
		t.Fatal("create accepted http_probe_method=post")
	} else if err.Code != rpc.InvalidParams {
		t.Fatalf("unexpected error code for invalid method: %+v", err)
	}
	var count int64
	if err := db.Model(&models.PingTask{}).Where("name = ?", "probe-method-bad").Count(&count).Error; err != nil {
		t.Fatalf("count rejected task: %v", err)
	}
	if count != 0 {
		t.Fatalf("rejected task was persisted")
	}
}

func TestPingTaskHTTPProbeMethodDefaultsToEmpty(t *testing.T) {
	opts, err := pingTaskOptions(nil, nil, nil, "", "", "", "")
	if err != nil {
		t.Fatalf("default options: %v", err)
	}
	if opts.HTTPProbeMethod != "" {
		t.Fatalf("default http_probe_method = %q, want empty (legacy GET)", opts.HTTPProbeMethod)
	}
	for _, method := range []string{"", "get", "head", "range"} {
		got, err := pingTaskOptions(nil, nil, nil, "", "", method, "")
		if err != nil || got.HTTPProbeMethod != method {
			t.Fatalf("method %q: opts=%+v err=%v", method, got, err)
		}
	}
	if _, err := pingTaskOptions(nil, nil, nil, "", "", "post", ""); err == nil {
		t.Fatal("pingTaskOptions accepted an unknown probe method")
	}
}
