package jsonrpc

import (
	"testing"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

// TestEveryAPIKeyScopeNamesARegisteredMethod pins the direction that fails silently. A
// renamed method leaves its old name in the scope table: the table still compiles, the
// test of the table still passes, and the key quietly loses the method. That is how
// admin:getTrafficCycle and admin:setClientCycle shipped in v1.8.28 unreachable — the
// table is exact on purpose, so the entry has to be added by hand, and nothing noticed
// when it was not.
//
// The other direction — a registered method with no entry — cannot be checked here
// without a list of every method that is *meant* to stay admin-only, which would be
// larger than the table it guards. It is handled at the point of failure instead:
// Dispatch now answers "This method has no API-key scope" rather than "Permission denied".
func TestEveryAPIKeyScopeNamesARegisteredMethod(t *testing.T) {
	for method := range rpc.APIKeyMappedMethods() {
		if rpc.MetaOf(method) == nil {
			t.Errorf("%s is mapped to an API-key scope but no such method is registered", method)
		}
		if _, known := rpc.APIKeyScopeFor(method); !known {
			t.Errorf("%s is mapped to a scope but APIKeyScopeFor reports it as unknown", method)
		}
	}
}
