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
		// Certificate inventory is read-only metadata about targets that this
		// tier can already read through getAllPingTasks.
		"listCertificateExpiry",
		"getLogs",
		"getAllPingTasks",
		"getTrafficForecast",
		"agentVersions",
		"listMaintenanceWindows",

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
		// `addClient` already hands an operator the new node's token — it has to,
		// or the install command it generates cannot work — so refusing the
		// deliberate read of the same credential produced a boundary that blocked
		// the honest path and not the equivalent one. Same tier for both, decided
		// 2026-12-09.
		"getClientToken",
		"netcheck",
	),
}

// Plugin management is admin-only, by omission: `listPlugins`,
// `getPluginConfiguration`, `getPluginLogs`, `setPluginEnabled`, `deletePlugin`,
// `setPluginConfiguration` and the market calls.
//
// They were spread across three tiers — `listPlugins` at viewer,
// `getPluginConfiguration`/`getPluginLogs` at operator, the writes at admin — while
// the menu entry that leads to them is admin-only. A plugin declares capabilities
// it asks the panel to grant (`allowSystemRPC` even lets it call RPCs as an admin),
// so listing and configuring one is not a read-only act. The same reasoning keeps
// `theme.*` at admin.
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
