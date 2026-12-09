package jsonrpc

import (
	"os"
	"strings"
	"testing"
)

// Privileged plugin actions must leave a line in the audit log.
//
// This reads the source rather than calling the handlers, and that is the honest
// description of what it proves: each listed function contains an `auditlog.Log`
// call. It cannot tell a call that always runs from one behind a condition — the
// point is narrower and still worth pinning, because the failure it prevents is
// silent. `setPluginEnabled` with `approved=true` is how an operator agrees to a
// plugin's declared permissions, and `allowSystemRPC` in that list means the plugin
// can call admin RPCs with admin authority; deleting a plugin is equally final.
// Until this change none of the three wrote anything, so a plugin could be granted
// admin authority and removed again with the log showing only the login.
//
// A behavioural test would need a database, a running plugin and RPC context meta;
// this one fails immediately if the audit line is dropped, which is the regression
// that matters.
func TestPluginLifecycleWritesAuditLines(t *testing.T) {
	source, err := os.ReadFile("admin.plugin.go")
	if err != nil {
		t.Fatalf("read admin.plugin.go: %v", err)
	}
	text := string(source)
	for _, name := range []string{
		"adminSetPluginEnabled",
		"adminDeletePlugin",
		"adminSetPluginConfiguration",
	} {
		start := strings.Index(text, "func "+name+"(")
		if start < 0 {
			t.Fatalf("%s is gone; update this test rather than deleting the assertion", name)
		}
		// The function body ends at the next top-level `func ` — good enough for this
		// file, where every handler is short and none contains a nested declaration.
		end := strings.Index(text[start+1:], "\nfunc ")
		if end < 0 {
			end = len(text)
		} else {
			end += start + 1
		}
		body := text[start:end]
		if !strings.Contains(body, "auditlog.Log(") {
			t.Errorf("%s does not write an audit line.\n"+
				"A plugin can be granted admin-authority RPC access by enabling it with "+
				"approved=true, and deleting one removes that code for good; neither is "+
				"reconstructable after the fact unless it is logged when it happens.", name)
		}
		if !strings.Contains(body, "auditActor(ctx)") {
			t.Errorf("%s logs without naming the actor; an audit line that cannot say who "+
				"took the action answers the least useful half of the question", name)
		}
	}
}
