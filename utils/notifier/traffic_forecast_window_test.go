package notifier

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/cycle"
)

// The node's own definition wins over the fleet-wide fallback. The case is the one measured on this
// deployment: a node whose agent resets on the 11th in CET, projected against a fallback of day 1 in
// the panel's zone, was ten days out.
func TestCycleWindowPrefersTheNodesOwnDefinition(t *testing.T) {
	if _, err := time.LoadLocation("Europe/Berlin"); err != nil {
		t.Skipf("timezone unavailable: %v", err)
	}
	client := models.Client{
		UUID:          "node-a",
		CycleMode:     "monthly",
		CycleResetDay: 11,
		CycleTimezone: "Europe/Berlin",
	}
	now := time.Date(2026, 12, 23, 7, 2, 8, 0, time.UTC)
	window, err := cycleWindowFor(client, 1, now)
	if err != nil {
		t.Fatalf("cycleWindowFor: %v", err)
	}
	if got := window.Start.Format(time.RFC3339); got != "2026-12-10T23:00:00Z" {
		t.Fatalf("start = %s, want the node's own 2026-12-10T23:00:00Z", got)
	}
}

// A node the panel does not define keeps the window every forecast used before per-node cycles.
func TestCycleWindowFallsBackForAgentMode(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 2, 8, 0, time.UTC)
	for _, client := range []models.Client{{UUID: "node-b"}, {UUID: "node-b", CycleMode: "agent"}} {
		window, err := cycleWindowFor(client, 5, now)
		if err != nil {
			t.Fatalf("cycleWindowFor(%+v): %v", client, err)
		}
		want, err := cycle.Bounds(5, time.Local, now)
		if err != nil {
			t.Fatalf("fallback: %v", err)
		}
		if !window.Start.Equal(want.Start) || !window.End.Equal(want.End) {
			t.Fatalf("window = %v..%v, want the fallback %v..%v", window.Start, window.End, want.Start, want.End)
		}
	}
}

// A configured period the panel cannot use must be reported, not silently replaced by the fallback: an
// operator who configured one wants to hear that it is wrong.
func TestCycleWindowReportsABrokenConfig(t *testing.T) {
	client := models.Client{UUID: "node-c", CycleMode: "monthly", CycleResetDay: 0}
	if _, err := cycleWindowFor(client, 1, time.Now()); err == nil {
		t.Fatal("expected an error for a configured but invalid period")
	}
}
