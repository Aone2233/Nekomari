package rpc

import "testing"

func TestAPIKeyScopesNeverProvideAnAdministratorEscape(t *testing.T) {
	all := NewScopedAPIKeyPrincipal("key-id", APIKeyScopes())
	for _, method := range []string{"admin:createAPIKey", "admin:rotateAPIKey", "admin:revokeAPIKey", "admin:listAPIKeys",
		"admin:dbQuery", "admin:dbExec", "admin:getSettings", "admin:editSettings", "admin:getSessions", "admin:deleteAllSessions",
		"admin:exportConfigSecrets", "admin:importConfig", "admin:getPluginConfiguration", "admin:setPluginEnabled",
		"client:report", "admin:newUnreviewedMethod", "plugin:privileged",
		"admin:rotateClientToken", "admin:queryPanelMetrics", "admin:getRequestMetrics", "admin:getFleetFreshness",
		"public:exportMetrics", "public:getSlaReportPage"} {
		if CheckPrincipal(all, method) || APIKeySensitiveGrant(all, method) {
			t.Errorf("all scopes allowed privileged escape %s", method)
		}
	}
	for method, scope := range apiKeyMethodScopes {
		if !CheckPrincipal(NewScopedAPIKeyPrincipal("key-id", []string{scope}), method) {
			t.Errorf("required scope %s failed for %s", scope, method)
		}
		for _, other := range APIKeyScopes() {
			if other != scope && CheckPrincipal(NewScopedAPIKeyPrincipal("key-id", []string{other}), method) {
				t.Errorf("scope %s leaked into %s", other, method)
			}
		}
	}
	for _, method := range []string{"admin:exec", "admin:rollAgentUpdate", "admin:getClientToken"} {
		if !APIKeySensitiveGrant(all, method) || APIKeySensitiveGrant(NewAPIKeyPrincipal(), method) {
			t.Errorf("sensitive grant policy failed for %s", method)
		}
	}
	if NewScopedAPIKeyPrincipal("key-id", []string{ScopeTasksExec}).CanReadPrivateNodes() {
		t.Fatal("execution grant also disclosed private nodes")
	}
	Allow("scope-test:guestPlugin", RoleGuest)
	if CheckPrincipal(all, "scope-test:guestPlugin") || CheckPrincipal(all, "public:guestPlugin") {
		t.Fatal("plugin methods inherit key access without review")
	}
	for _, route := range []string{"/api/admin/download/backup", "/api/admin/settings/", "/api/admin/2fa/generate", "/api/admin/update/user",
		"/api/admin/client/:uuid/terminal", "/api/admin/client/:uuid/file/download", "/api/admin/upload/merge", "/api/admin/plugin/:short/*filepath",
		"/api/admin/database-recovery/status", "/plugin/custom", "/api/admin/api-keys"} {
		if APIKeyHTTPAllowed(all, "GET", route) || APIKeyHTTPAllowed(all, "POST", route) {
			t.Errorf("all scopes allowed unreviewed route %s", route)
		}
	}
	// /metrics is reachable with a key, because that is how Prometheus presents
	// one. It was not, at first: the route gate listed only the JSON reads, so a
	// key with diagnostics:read got 403 while the endpoint's own check would have
	// accepted it. The smoke test found it; this pins it.
	diagnostics := NewScopedAPIKeyPrincipal("key-id", []string{ScopeDiagnostics})
	if !APIKeyHTTPAllowed(diagnostics, "GET", "/metrics") {
		t.Error("a key with diagnostics:read cannot scrape /metrics")
	}
	if APIKeyHTTPAllowed(diagnostics, "POST", "/metrics") {
		t.Error("POST /metrics must stay closed for keys")
	}
	if APIKeyHTTPAllowed(NewScopedAPIKeyPrincipal("key-id", []string{ScopeNodesRead}), "GET", "/metrics") {
		t.Error("nodes:read alone must not scrape /metrics")
	}
	// The CSV record exports are the same data and visibility as their JSON
	// siblings, which keys may already read.
	for _, route := range []string{"/api/records/load.csv", "/api/records/ping.csv"} {
		if !APIKeyHTTPAllowed(all, "GET", route) {
			t.Errorf("all scopes denied the CSV sibling of %s", route)
		}
		if APIKeyHTTPAllowed(all, "POST", route) {
			t.Errorf("POST %s must stay closed for keys", route)
		}
	}
}
