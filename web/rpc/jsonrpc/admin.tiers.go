package jsonrpc

import "github.com/Aone2233/nekomari/pkg/rpc"

// Method permission tiers for the admin namespace.
//
// Every admin method is registered in the `admin` namespace, and
// `RegisterWithGroupAndMeta`'s second argument is that namespace — not a role,
// even though `rpc.RoleAdmin` happens to equal the string "admin". So the tier a
// method requires is declared here, as an ACL rule, and the default stays
// `Allow("admin:*", RoleAdmin)` from the permission package's init: a method that
// is not listed below is admin-only, and adding a method does not silently widen
// anything.
//
// The split is deliberate:
//
//	viewer   read-only data an operator would need to answer "what is happening".
//	         No credentials, no SQL, no config import/export, no sessions.
//	operator day-to-day node and task operations: create/edit/delete, ordering,
//	         maintenance windows, record clearing. Still no credentials and no
//	         SQL, so a compromised operator account cannot mint a lasting
//	         credential or read the database directly.
//	admin    everything else, by omission: credentials, SQL, settings writes,
//	         plugin install/enable, config import/export, session control.
//
// Tiers are compared by the staff chain in pkg/rpc (viewer < operator < admin),
// so an admin can call every method an operator can and every method a viewer
// can; only client/agent methods keep exact-match semantics.
var methodTiers = map[string]map[string]struct{}{
	rpc.RoleViewer: nameSet(
		"listClients",
		"getClient",
		"getLogs",
		"getAllPingTasks",
		"getTrafficForecast",
		"agentVersions",
		"listMaintenanceWindows",

		"listPlugins",

		"getPingScheduleState",
		"getPinnedPingDiagnostic",
		"getUploadStats",
		"getSettings",
	),
	rpc.RoleOperator: nameSet(
		"addClient",
		"editClient",
		"removeClient",
		"orderClients",
		"bulkEditClients",
		"addPingTask",
		"editPingTask",
		"deletePingTask",
		"orderPingTask",
		"clearRecords",
		"saveMaintenanceWindow",
		"deleteMaintenanceWindow",
		"setTrafficCycleDay",
		// A plugin's stored configuration is free-form and the manifest has no way
		// to mark an item secret, so this returns whatever a plugin chose to save —
		// which for some plugins is an API key. `setPluginConfiguration` is
		// admin-only; leaving the read at viewer made that asymmetry the only guard.
		// Operator, not viewer: reading it is part of running plugins, writing them
		// is not.
		"getPluginConfiguration",
		// A plugin's console output is whatever the plugin chose to print, which
		// regularly includes the configuration it was given — the same free-form
		// problem as getPluginConfiguration. Keeping the logs at viewer while the
		// configuration moved to operator would have left the same values reachable
		// through the other door.
		"getPluginLogs",
		// `addClient` already hands an operator the new node's token — it has to,
		// or the install command it generates cannot work — so refusing the
		// deliberate read of the same credential produced a boundary that blocked
		// the honest path and not the equivalent one. Same tier for both, decided
		// 2026-12-09.
		"getClientToken",
		"netcheck",
	),
}

func nameSet(names ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

func init() {
	for tier, names := range methodTiers {
		for name := range names {
			// Exact method-level rules outrank the namespace wildcard, which is
			// what computeSpecificity guarantees for a pattern without "*".
			rpc.Allow("admin:"+name, tier)
		}
	}
}
