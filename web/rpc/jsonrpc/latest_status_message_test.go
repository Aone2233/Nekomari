package jsonrpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
)

// TestLatestStatusMessageNeedsPrivateNodeAccess: the panel's warning icon shows what a node says
// is wrong with itself. That can name a path on the server, so whoever may not see private nodes
// must not learn that there is a message at all. The key is absent then, not empty.
func TestLatestStatusMessageNeedsPrivateNodeAccess(t *testing.T) {
	const troubled, healthy = "message-troubled", "message-healthy"
	const message = "backup status: cannot read backup status file /srv/backup/status.json\n"
	now := time.Now().UTC()
	for uuid, text := range map[string]string{troubled: message, healthy: ""} {
		agent_runtime.RecordReport(v2.Report{UUID: uuid, UpdatedAt: now, SampledAt: now, ReceivedAt: now, Message: text})
		t.Cleanup(func() { agent_runtime.DeleteLatestReport(uuid) })
	}

	// call returns the records as a client gets them: only the wire shows an omitted key.
	call := func(t *testing.T, ctx context.Context, params map[string]any, into any) {
		t.Helper()
		params["include_ping"] = false
		result, rpcErr := getNodesLatestStatus(ctx, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION, Method: "common:getNodesLatestStatus", Params: params,
		})
		if rpcErr != nil {
			t.Fatalf("getNodesLatestStatus: %+v", rpcErr)
		}
		if err := json.Unmarshal([]byte(mustMarshalJSON(t, result)), into); err != nil {
			t.Fatal(err)
		}
	}
	withKey := func(scopes ...string) context.Context {
		return rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{
			Principal: rpc.NewScopedAPIKeyPrincipal("key", scopes),
		})
	}
	withRole := func(role string) context.Context {
		return rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{
			Principal: rpc.NewUserPrincipalWithRole("user", role),
		})
	}

	for _, tc := range []struct {
		name string
		ctx  context.Context
		sees bool
	}{
		{"visitor", guestContext(), false},
		{"no principal", rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{}), false},
		{"viewer", withRole(rpc.RoleViewer), false},
		{"operator", withRole(rpc.RoleOperator), false},
		{"API key for tasks", withKey(rpc.ScopeTasksExec), false},
		{"API key for nodes", withKey(rpc.ScopeNodesRead), true},
		{"administrator", withRole(rpc.RoleAdmin), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The home page asks for all nodes at once, a node's page for one.
			var fleet map[string]map[string]any
			call(t, tc.ctx, map[string]any{"uuids": []string{troubled, healthy}}, &fleet)
			var single map[string]any
			call(t, tc.ctx, map[string]any{"uuid": troubled}, &single)

			for shape, record := range map[string]map[string]any{"map": fleet[troubled], "single": single} {
				if record["client"] != troubled {
					t.Fatalf("%s: got the record %v", shape, record)
				}
				got, present := record["message"]
				if tc.sees && got != message {
					t.Errorf("%s: message = %q, want what the node reported", shape, got)
				}
				if !tc.sees && present {
					t.Errorf("%s: message %q reached somebody who may not see private nodes", shape, got)
				}
			}
			if got, present := fleet[healthy]["message"]; present {
				t.Errorf("a node without problems carries the message %q", got)
			}
		})
	}
}
