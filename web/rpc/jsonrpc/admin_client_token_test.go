package jsonrpc

import (
	"context"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

// An agent token is a credential: whoever holds it can post as that node, which
// means it can invent telemetry, close alerts and move traffic counters.
//
// `adminListClients` stripped it for API keys and nobody else, so the `viewer`
// tier added in v1.8.14 — which may call this method — received every node's real
// token. Measured before the fix: `admin:listClients` as a viewer returned
// `"token": "<real agent token>"`. Only `admin` sees it now.
func TestListClientsHidesAgentTokensBelowAdmin(t *testing.T) {
	db := dbcore.GetDBInstance()
	const uuid = "token-visibility-node"
	if err := db.Create(&models.Client{
		UUID: uuid, Name: "token-visibility", Token: "secret-agent-token",
	}).Error; err != nil {
		t.Fatalf("seed node: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", uuid).Delete(&models.Client{}) })

	call := func(principal *rpc.Principal) []models.Client {
		ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{Principal: principal})
		result, jerr := adminListClients(ctx, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION, Method: "admin:listClients",
		})
		if jerr != nil {
			t.Fatalf("listClients: %+v", jerr)
		}
		clients, ok := result.([]models.Client)
		if !ok {
			t.Fatalf("listClients returned %T", result)
		}
		return clients
	}

	for _, role := range []string{rpc.RoleViewer, rpc.RoleOperator} {
		clients := call(rpc.NewUserPrincipalWithRole("u", role))
		if len(clients) == 0 {
			t.Fatalf("%s: listClients returned no nodes, so the check proves nothing", role)
		}
		for _, client := range clients {
			if client.Token != "" {
				t.Fatalf("%s received the agent token for %s: %q", role, client.Name, client.Token)
			}
		}
	}

	// The admin still needs it: the node installer's command is generated from
	// this list, and `admin:getClientToken` is admin-only for the same reason.
	clients := call(rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin))
	var seen bool
	for _, client := range clients {
		if client.UUID == uuid {
			seen = true
			if client.Token != "secret-agent-token" {
				t.Fatalf("the admin lost the token: %q", client.Token)
			}
		}
	}
	if !seen {
		t.Fatal("the seeded node is missing from the admin's list")
	}
}

// `admin:getClient` returns one node and is viewer-tier too, so the same rule has
// to hold there. It had the same one-branch check as the list method, which is how
// a single missing condition became two leaks.
func TestGetClientHidesAgentTokenBelowAdmin(t *testing.T) {
	db := dbcore.GetDBInstance()
	const uuid = "token-visibility-single-node"
	if err := db.Create(&models.Client{
		UUID: uuid, Name: "token-visibility-single", Token: "secret-agent-token",
	}).Error; err != nil {
		t.Fatalf("seed node: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", uuid).Delete(&models.Client{}) })

	get := func(principal *rpc.Principal) models.Client {
		ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{Principal: principal})
		result, jerr := adminGetClient(ctx, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION, Method: "admin:getClient",
			Params: map[string]any{"uuid": uuid},
		})
		if jerr != nil {
			t.Fatalf("getClient: %+v", jerr)
		}
		client, ok := result.(models.Client)
		if !ok {
			t.Fatalf("getClient returned %T", result)
		}
		return client
	}

	for _, role := range []string{rpc.RoleViewer, rpc.RoleOperator} {
		if got := get(rpc.NewUserPrincipalWithRole("u", role)).Token; got != "" {
			t.Fatalf("%s received the agent token from getClient: %q", role, got)
		}
	}
	scoped := rpc.NewScopedAPIKeyPrincipal("key-2", []string{rpc.ScopeNodesRead})
	if got := get(scoped).Token; got != "" {
		t.Fatalf("an API key received the agent token from getClient: %q", got)
	}
	if got := get(rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin)).Token; got != "secret-agent-token" {
		t.Fatalf("the admin lost the token from getClient: %q", got)
	}
}

// An API key keeps the behaviour it already had, so the change above cannot have
// regressed it.
func TestListClientsHidesAgentTokensForAPIKeys(t *testing.T) {
	db := dbcore.GetDBInstance()
	const uuid = "token-visibility-apikey-node"
	if err := db.Create(&models.Client{
		UUID: uuid, Name: "token-visibility-apikey", Token: "secret-agent-token",
	}).Error; err != nil {
		t.Fatalf("seed node: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", uuid).Delete(&models.Client{}) })

	key := rpc.NewScopedAPIKeyPrincipal("key-1", []string{rpc.ScopeNodesRead})
	ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{Principal: key})
	result, jerr := adminListClients(ctx, &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION, Method: "admin:listClients",
	})
	if jerr != nil {
		t.Fatalf("listClients: %+v", jerr)
	}
	for _, client := range result.([]models.Client) {
		if client.Token != "" {
			t.Fatalf("an API key received the agent token for %s: %q", client.Name, client.Token)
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
