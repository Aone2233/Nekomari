package agent

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/web/connection"
)

func onlineContains(uuid string) bool {
	for _, got := range GetAllOnlineUUIDs() {
		if got == uuid {
			return true
		}
	}
	return false
}

// A socket drop must not blink the node: it stays online for the grace window,
// then disappears. The grace only feeds the status list, never command paths.
func TestOnlineGraceKeepsRecentlyDisconnectedNodeVisible(t *testing.T) {
	mu.Lock()
	previousLast := lastDisconnect
	previousGrace := onlineGrace
	previousNow := nowFn
	lastDisconnect = make(map[string]time.Time)
	onlineGrace = 60 * time.Second
	base := time.Unix(1700000000, 0)
	nowFn = func() time.Time { return base }
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		lastDisconnect = previousLast
		onlineGrace = previousGrace
		nowFn = previousNow
		mu.Unlock()
	})

	uuid := "node-grace"
	conn := &connection.SafeConn{}
	ReplaceConnectedClient(uuid, conn)
	if !onlineContains(uuid) {
		t.Fatal("a connected node must be online")
	}

	DeleteClientConditionally(uuid, conn)
	if !onlineContains(uuid) {
		t.Fatal("a node that just dropped must stay online inside the grace window")
	}

	nowFn = func() time.Time { return base.Add(onlineGrace + time.Second) }
	if onlineContains(uuid) {
		t.Fatal("a node past the grace window must be offline")
	}
}

// Retiring a credential is not a transient disconnect: the node goes offline at
// once, grace or not.
func TestResetClientClearsGrace(t *testing.T) {
	mu.Lock()
	previousLast := lastDisconnect
	previousGrace := onlineGrace
	previousNow := nowFn
	base := time.Unix(1700000000, 0)
	lastDisconnect = map[string]time.Time{"node-reset": base}
	onlineGrace = 60 * time.Second
	nowFn = func() time.Time { return base }
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		lastDisconnect = previousLast
		onlineGrace = previousGrace
		nowFn = previousNow
		mu.Unlock()
	})

	if !onlineContains("node-reset") {
		t.Fatal("expected the grace entry to count as online")
	}
	ResetClient("node-reset")
	if onlineContains("node-reset") {
		t.Fatal("a retired credential must be offline immediately")
	}
}
