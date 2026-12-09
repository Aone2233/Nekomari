package jsonrpc

import (
	"testing"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

// These assert the real registration tiers, so a future edit that re-tiers a
// method without thinking fails here instead of in production. They live in this
// package because the tiers are declared as ACL rules in admin.tiers.go and only
// this package's init() registers them.
func TestAdminMethodTiers(t *testing.T) {
	cases := []struct {
		role   string
		method string
		want   bool
	}{
		// viewer: read-only
		{rpc.RoleViewer, "admin:listClients", true},
		{rpc.RoleViewer, "admin:getClient", true},
		{rpc.RoleViewer, "admin:getLogs", true},
		{rpc.RoleViewer, "admin:getSettings", true},
		{rpc.RoleViewer, "admin:getTrafficForecast", true},
		// viewer must not reach credentials, SQL, sessions, config, plugins
		{rpc.RoleViewer, "admin:getClientToken", false},
		{rpc.RoleViewer, "admin:dbQuery", false},
		{rpc.RoleViewer, "admin:dbExec", false},
		{rpc.RoleViewer, "admin:dbTables", false},
		{rpc.RoleViewer, "admin:getSessions", false},
		{rpc.RoleViewer, "admin:exportConfigSecrets", false},
		{rpc.RoleViewer, "admin:deletePlugin", false},
		{rpc.RoleViewer, "admin:editSettings", false},
		// viewer must not operate
		{rpc.RoleViewer, "admin:editClient", false},
		{rpc.RoleViewer, "admin:addPingTask", false},
		{rpc.RoleViewer, "admin:clearRecords", false},

		// operator: day-to-day operations
		{rpc.RoleOperator, "admin:listClients", true},
		{rpc.RoleOperator, "admin:addClient", true},
		{rpc.RoleOperator, "admin:editClient", true},
		{rpc.RoleOperator, "admin:removeClient", true},
		{rpc.RoleOperator, "admin:addPingTask", true},
		{rpc.RoleOperator, "admin:clearRecords", true},
		{rpc.RoleOperator, "admin:setTrafficCycleDay", true},
		// operator still must not reach credentials, SQL, config, sessions
		// Operator, not admin: `addClient` already hands an operator the new node's
		// token so the install command it generates can work, and refusing the
		// deliberate read of the same credential blocked the honest path only.
		// Decided 2026-12-09.
		{rpc.RoleOperator, "admin:getClientToken", true},
		// Rotating is a different act from reading: it disconnects the running
		// Agent until someone reinstalls it.
		{rpc.RoleOperator, "admin:rotateClientToken", false},
		{rpc.RoleOperator, "admin:rotateClientToken", false},
		{rpc.RoleOperator, "admin:dbQuery", false},
		{rpc.RoleOperator, "admin:exportConfigSecrets", false},
		{rpc.RoleOperator, "admin:getSessions", false},
		{rpc.RoleOperator, "admin:deleteAllSessions", false},
		{rpc.RoleOperator, "admin:setPluginEnabled", false},

		// admin: everything, including all of the above
		{rpc.RoleAdmin, "admin:listClients", true},
		{rpc.RoleAdmin, "admin:editClient", true},
		{rpc.RoleAdmin, "admin:getClientToken", true},
		{rpc.RoleAdmin, "admin:dbQuery", true},
		{rpc.RoleAdmin, "admin:getSessions", true},
		{rpc.RoleAdmin, "admin:setPluginEnabled", true},
	}
	for _, tc := range cases {
		p := rpc.NewUserPrincipalWithRole("u", tc.role)
		if got := rpc.CheckPrincipal(p, tc.method); got != tc.want {
			t.Errorf("%s calling %s = %v, want %v", tc.role, tc.method, got, tc.want)
		}
	}
}

// An admin must not be able to call an agent-only method: the previous model
// closed that lateral path and the staff chain must not reopen it.
func TestAdminCannotCallAgentMethods(t *testing.T) {
	for _, role := range []string{rpc.RoleViewer, rpc.RoleOperator, rpc.RoleAdmin} {
		p := rpc.NewUserPrincipalWithRole("u", role)
		if rpc.CheckPrincipal(p, "client:report") {
			t.Errorf("%s must not satisfy a client-only method", role)
		}
	}
}

// A method that nobody listed stays admin-only. This is the direction that
// matters for new methods: forgetting to tier one must not expose it.
func TestUnlistedAdminMethodStaysAdminOnly(t *testing.T) {
	const unlisted = "admin:someMethodThatDoesNotExistYet"
	if rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleViewer), unlisted) {
		t.Fatal("an unlisted admin method must not be readable by a viewer")
	}
	if rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleOperator), unlisted) {
		t.Fatal("an unlisted admin method must not be callable by an operator")
	}
	if !rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin), unlisted) {
		t.Fatal("an unlisted admin method must still be callable by an admin")
	}
}

// A plugin's stored configuration is free-form: the manifest has no way to mark an
// item secret, so `getPluginConfiguration` returns whatever the plugin saved — and
// for some plugins that is an API key. `setPluginConfiguration` is admin-only, so a
// viewer-tier read made the write restriction the only guard.
func TestPluginConfigurationRequiresOperator(t *testing.T) {
	cases := []struct {
		role string
		want bool
	}{
		{rpc.RoleViewer, false},
		{rpc.RoleOperator, true},
		{rpc.RoleAdmin, true},
	}
	for _, tc := range cases {
		principal := rpc.NewUserPrincipalWithRole("u", tc.role)
		if got := rpc.CheckPrincipal(principal, "admin:getPluginConfiguration"); got != tc.want {
			t.Errorf("%s reading plugin configuration = %v, want %v", tc.role, got, tc.want)
		}
	}
	// Writing stays admin-only, which is the asymmetry this closes from the other side.
	for _, role := range []string{rpc.RoleViewer, rpc.RoleOperator} {
		if rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", role), "admin:setPluginConfiguration") {
			t.Errorf("%s can write plugin configuration", role)
		}
	}
}

// Plugin configuration and plugin logs leak the same values by different doors: a
// plugin's console output regularly prints the configuration it was given. Moving
// one to operator and leaving the other at viewer would have fixed nothing.
func TestPluginConfigurationAndLogsShareATier(t *testing.T) {
	pairs := []string{"admin:getPluginConfiguration", "admin:getPluginLogs"}
	tiers := make([]string, len(pairs))
	for i, method := range pairs {
		switch {
		case rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleViewer), method):
			tiers[i] = "viewer"
		case rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleOperator), method):
			tiers[i] = "operator"
		case rpc.CheckPrincipal(rpc.NewUserPrincipalWithRole("u", rpc.RoleAdmin), method):
			tiers[i] = "admin"
		default:
			t.Fatalf("%s is not reachable by any tier", method)
		}
	}
	if tiers[0] != tiers[1] {
		t.Fatalf("%s is %s but %s is %s; they expose the same values",
			pairs[0], tiers[0], pairs[1], tiers[1])
	}
	if tiers[0] != "operator" {
		t.Fatalf("plugin configuration and logs are %s; operator was the decided tier", tiers[0])
	}
}
