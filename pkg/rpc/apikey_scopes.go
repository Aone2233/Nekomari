package rpc

import "strings"

const (
	ScopeNodesRead      = "nodes:read"
	ScopeNodesWrite     = "nodes:write"
	ScopeLogsRead       = "logs:read"
	ScopeTasksRead      = "tasks:read"
	ScopeTasksExec      = "tasks:exec"
	ScopeAgentUpdate    = "agents:update"
	ScopeAgentTokenRead = "agents:token:read"
	ScopeDiagnostics    = "diagnostics:read"
)

func APIKeyScopes() []string {
	return []string{ScopeNodesRead, ScopeNodesWrite, ScopeLogsRead, ScopeTasksRead,
		ScopeTasksExec, ScopeAgentUpdate, ScopeAgentTokenRead, ScopeDiagnostics}
}

// Deliberately exact, not prefix- or role-based. New/plugin methods are denied
// until reviewed. SQL, settings, sessions, key management and arbitrary uploads
// are never available to keys: each could manufacture a broader credential.
var apiKeyMethodScopes = map[string]string{
	"admin:getClient": ScopeNodesRead,
	// The billing-period pair sits on the same row and the same metadata as the two
	// entries around it: the config is written by editClient already, and the shadow
	// is read from the same table getClient reads. Leaving them unmapped did not
	// protect anything — it only made a key with all eight scopes unable to read the
	// number it exists to verify (measured 2026-12-24 against production: "Permission
	// denied" with every scope granted).
	"admin:getTrafficCycle":          ScopeNodesRead,
	"admin:listClients":              ScopeNodesRead,
	"admin:getAllPingTasks":          ScopeNodesRead,
	"admin:listMaintenanceWindows":   ScopeNodesRead,
	"admin:listOfflineNotifications": ScopeNodesRead,
	"admin:getAllLoadNotifications":  ScopeNodesRead,
	"admin:getTrafficForecast":       ScopeNodesRead,
	"admin:agentVersions":            ScopeNodesRead,
	"admin:getDatabaseSize":          ScopeNodesRead,
	"admin:addClient":                ScopeNodesWrite,
	"admin:editClient":               ScopeNodesWrite,
	"admin:setClientCycle":           ScopeNodesWrite,
	"admin:removeClient":             ScopeNodesWrite,
	"admin:orderClients":             ScopeNodesWrite,
	"admin:bulkEditClients":          ScopeNodesWrite,
	"admin:getLogs":                  ScopeLogsRead,
	"admin:getTasks":                 ScopeTasksRead,
	"admin:getTaskById":              ScopeTasksRead,
	"admin:getTaskResultsByTaskId":   ScopeTasksRead,
	"admin:getSpecificTaskResult":    ScopeTasksRead,
	"admin:getTasksByClientId":       ScopeTasksRead,
	"admin:listExecHistory":          ScopeTasksRead,
	"admin:getExecHistoryDetail":     ScopeTasksRead,
	"admin:readExecHistoryChunk":     ScopeTasksRead,
	"admin:exec":                     ScopeTasksExec,
	"admin:rollAgentUpdate":          ScopeAgentUpdate,
	"admin:getClientToken":           ScopeAgentTokenRead,
	"admin:getUploadStats":           ScopeDiagnostics,
}

func apiKeyAllows(p *Principal, method string) bool {
	if scope := apiKeyMethodScopes[method]; scope != "" {
		return p.HasScope(scope)
	}
	return apiKeyPublicMethod(method)
}

// apiKeyPublicMethod is the allowlist branch: methods any live key may call because the
// panel already serves them to guests. A public plugin method does not inherit it.
func apiKeyPublicMethod(method string) bool {
	if !strings.Contains(method, ":") && !strings.HasPrefix(method, "rpc.") {
		method = "common:" + method
	}
	switch method {
	case "common:getNodes", "common:getNodesLatestStatus", "common:getMe", "common:getPublicInfo",
		"common:getVersion", "common:getNodeRecentStatus", "common:getRecords",
		"public:getMe", "public:getNodesInformation", "public:getPublicSettings", "public:getVersion",
		"public:getClientRecentRecords", "public:getRecordsByUUID", "public:getPingRecords", "public:getPublicPingTasks",
		"public:getNodeInsights", "public:getSlaReport", "public:listMetricDefinitions", "public:queryMetrics",
		"public:getPingMetricStats", "rpc.ping", "rpc.version", "rpc.methods", "rpc.help":
		return RequiredRole(method) == RoleGuest
	default:
		return false
	}
}

// APIKeyScopeFor answers what an API key would need for a method, and whether keys can
// reach it at all. known is true for a mapped method (scope names the grant) and for the
// public allowlist (scope is empty: any live key may call it); false is the default deny,
// which is what makes a newly added admin method invisible to keys until someone
// classifies it. Callers use the difference to say which of the two refusals happened —
// "no scope was ever defined" and "your key lacks the scope" need different fixes.
func APIKeyScopeFor(method string) (scope string, known bool) {
	if scope := apiKeyMethodScopes[method]; scope != "" {
		return scope, true
	}
	return "", apiKeyPublicMethod(method)
}

// APIKeyMappedMethods is a copy of the method-to-scope table, for tests that need to
// check every entry still names a registered method.
func APIKeyMappedMethods() map[string]string {
	out := make(map[string]string, len(apiKeyMethodScopes))
	for method, scope := range apiKeyMethodScopes {
		out[method] = scope
	}
	return out
}

// APIKeySensitiveGrant is the only noninteractive alternative to session 2FA.
func APIKeySensitiveGrant(p *Principal, method string) bool {
	if p == nil || p.Type != PrincipalAPIKey {
		return false
	}
	switch method {
	case "admin:exec", "admin:rollAgentUpdate", "admin:getClientToken":
		return CheckPrincipal(p, method)
	default:
		return false
	}
}

// APIKeyRouteMethod covers only reviewed REST bridges.
// Other direct/unknown handlers (recovery, terminal, files, plugins) fail closed.
func APIKeyRouteMethod(verb, route string) string {
	return apiKeyRoutes[verb+" "+route]
}

func APIKeyHTTPAllowed(p *Principal, verb, route string) bool {
	if method := APIKeyRouteMethod(verb, route); method != "" {
		return CheckPrincipal(p, method)
	}
	if route == "/api/rpc2" {
		return verb == "GET" || verb == "POST"
	}
	if verb != "GET" {
		return false
	}
	// /metrics takes a Bearer key because that is how a scraper authenticates.
	// It is not in the method map because it binds no RPC method; the route gate
	// and the handler both check the same scope, so a key that was never granted
	// diagnostics cannot read the fleet through it.
	if route == "/metrics" {
		return p.HasScope(ScopeDiagnostics)
	}
	switch route {
	case "/ping", "/api/me", "/api/nodes", "/api/public", "/api/version", "/api/recent/:uuid",
		"/api/records/load", "/api/records/ping", "/api/records/load.csv", "/api/records/ping.csv",
		"/api/task/ping", "/api/clients":
		return true
	default:
		return false
	}
}

var apiKeyRoutes = map[string]string{
	"GET /api/admin/database/size":              "admin:getDatabaseSize",
	"POST /api/admin/client/add":                "admin:addClient",
	"GET /api/admin/client/list":                "admin:listClients",
	"GET /api/admin/client/:uuid":               "admin:getClient",
	"POST /api/admin/client/:uuid/edit":         "admin:editClient",
	"POST /api/admin/client/:uuid/remove":       "admin:removeClient",
	"POST /api/admin/client/order":              "admin:orderClients",
	"GET /api/admin/client/:uuid/token":         "admin:getClientToken",
	"GET /api/admin/logs":                       "admin:getLogs",
	"GET /api/admin/ping/":                      "admin:getAllPingTasks",
	"GET /api/admin/notification/offline":       "admin:listOfflineNotifications",
	"GET /api/admin/notification/load/":         "admin:getAllLoadNotifications",
	"GET /api/admin/task/all":                   "admin:getTasks",
	"POST /api/admin/task/exec":                 "admin:exec",
	"GET /api/admin/task/:task_id":              "admin:getTaskById",
	"GET /api/admin/task/:task_id/result":       "admin:getTaskResultsByTaskId",
	"GET /api/admin/task/:task_id/result/:uuid": "admin:getSpecificTaskResult",
	"GET /api/admin/task/client/:uuid":          "admin:getTasksByClientId",
}
