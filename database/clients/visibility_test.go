package clients

import "testing"

// The caller must own the map it gets back. Returning the cached map let one
// caller's write change what every later caller saw until the next client write.
func TestHiddenClientsReturnsOwnedSnapshot(t *testing.T) {
	newTargetVersionClient(t, "visible-node")

	first, err := HiddenClients()
	if err != nil {
		t.Fatal(err)
	}
	if first["visible-node"] {
		t.Fatal("new client reported hidden")
	}
	first["visible-node"] = true
	first["injected"] = true

	second, err := HiddenClients()
	if err != nil {
		t.Fatal(err)
	}
	if second["visible-node"] {
		t.Fatal("caller mutation leaked into the cache")
	}
	if second["injected"] {
		t.Fatal("caller-added entry leaked into the cache")
	}
}
