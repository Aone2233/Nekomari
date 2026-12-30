package jsonrpc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

// An agent token is a credential: whoever holds it can post as that node, which
// means it can invent telemetry, close alerts and move traffic counters.
//
// The methods below describe nodes, and each once decided for itself who sees the
// token in its answer. The list gave it to a `viewer`, the single-node read missed
// the check the list had, and all but the public one gave every token to an admin
// session that had shown no second factor. The model does not serialize it now, so
// what counts here is the JSON a caller receives, not the value a handler returns.
func TestNodeAnswersCarryNoAgentToken(t *testing.T) {
	db := dbcore.GetDBInstance()
	node := models.Client{UUID: "token-visibility-node", Name: "token-visibility", Token: "secret-agent-token"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatalf("seed node: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", node.UUID).Delete(&models.Client{}) })

	principals := map[string]*rpc.Principal{
		"viewer":                       rpc.NewUserPrincipalWithRole("u", rpc.RoleViewer),
		"operator":                     rpc.NewUserPrincipalWithRole("u", rpc.RoleOperator),
		"admin":                        rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin),
		"plugin":                       rpc.PrincipalFromRole(rpc.RoleAdmin),
		"API key that reads nodes":     rpc.NewScopedAPIKeyPrincipal("key-1", []string{rpc.ScopeNodesRead}),
		"API key that may read tokens": rpc.NewScopedAPIKeyPrincipal("key-2", []string{rpc.ScopeNodesRead, rpc.ScopeAgentTokenRead}),
	}
	one := map[string]any{"uuid": node.UUID}
	for _, method := range []struct {
		name   string
		call   rpc.Handler
		params map[string]any
	}{
		{"admin:listClients", adminListClients, nil},
		{"admin:getClient", adminGetClient, one},
		{"common:getNodes", getNodes, nil},
		{"common:getNodes", getNodes, one},
		{"public:getNodesInformation", publicGetNodesInformation, nil},
	} {
		for caller, principal := range principals {
			ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{Principal: principal})
			result, jerr := method.call(ctx, &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: method.name, Params: method.params})
			if jerr != nil {
				t.Fatalf("%s as %s: %+v", method.name, caller, jerr)
			}
			answer, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(answer), node.Name) {
				t.Errorf("%s as %s does not describe the node, so the check proves nothing", method.name, caller)
			}
			// The field is absent, not empty: an empty one reads as a node without a token.
			if strings.Contains(string(answer), node.Token) || strings.Contains(string(answer), `"token"`) {
				t.Errorf("%s as %s carries the agent token", method.name, caller)
			}
		}
	}
}

// `admin:getSettings` is viewer-tier and redacted exactly one key. It leaked
// `auto_discovery_key`, which authenticates node registration — a viewer holding it
// can register arbitrary nodes. Measured before the fix: a viewer's
// `admin:getSettings` returned `"auto_discovery_key": "<the real key>"`.
//
// The shape is the one `admin.configxport.go` already uses: an allowlist of
// reviewed scalars, because a denylist cannot work when settings are free-form.
func TestGetSettingsHidesUnreviewedKeysBelowAdmin(t *testing.T) {
	previous, _ := config.GetAs[string](config.AutoDiscoveryKeyKey, "")
	t.Cleanup(func() { _ = config.Set(config.AutoDiscoveryKeyKey, previous) })
	previousName, _ := config.GetAs[string](config.SitenameKey, "")
	t.Cleanup(func() { _ = config.Set(config.SitenameKey, previousName) })

	const secret = "SUPER-SECRET-ADKEY-123"
	if err := config.Set(config.AutoDiscoveryKeyKey, secret); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := config.Set(config.SitenameKey, "Visible name"); err != nil {
		t.Fatalf("seed sitename: %v", err)
	}

	settings := func(principal *rpc.Principal) map[string]any {
		ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{Principal: principal})
		result, jerr := adminGetSettings(ctx, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION, Method: "admin:getSettings",
		})
		if jerr != nil {
			t.Fatalf("getSettings: %+v", jerr)
		}
		return result.(map[string]any)
	}

	for _, role := range []string{rpc.RoleViewer, rpc.RoleOperator} {
		got := settings(rpc.NewUserPrincipalWithRole("u", role))
		if value, present := got[config.AutoDiscoveryKeyKey]; present {
			t.Fatalf("%s received %s = %v", role, config.AutoDiscoveryKeyKey, value)
		}
		// A reviewed scalar is still there, so the filter is not just "empty".
		if got[config.SitenameKey] != "Visible name" {
			t.Fatalf("%s lost a reviewed setting; the filter is too broad", role)
		}
	}

	scoped := rpc.NewScopedAPIKeyPrincipal("key-3", []string{rpc.ScopeNodesRead})
	if _, present := settings(scoped)[config.AutoDiscoveryKeyKey]; present {
		t.Fatal("an API key received the auto-discovery key")
	}

	// The admin still needs the full set: the settings form edits these keys.
	if got := settings(rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin)); got[config.AutoDiscoveryKeyKey] != secret {
		t.Fatalf("the admin lost %s: %v", config.AutoDiscoveryKeyKey, got[config.AutoDiscoveryKeyKey])
	}
}
