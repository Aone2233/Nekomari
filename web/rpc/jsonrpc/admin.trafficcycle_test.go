package jsonrpc

import (
	"testing"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

// The pair belongs together: configuring a period the panel never accumulates, or accumulating one
// nobody can configure, are both silent failures.
func TestTrafficCycleMethodsAreRegistered(t *testing.T) {
	methods := map[string]bool{}
	for _, name := range rpc.ListMethods() {
		methods[name] = true
	}
	for _, name := range []string{"admin:setClientCycle", "admin:getTrafficCycle"} {
		if !methods[name] {
			t.Fatalf("%s is not registered", name)
		}
	}
}
