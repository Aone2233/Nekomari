package agent

import (
	"sync"
	"testing"
	"time"

	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

func TestRecordReportKeepsLatestAndShortRecentWindow(t *testing.T) {
	mu.Lock()
	previousLatest := latestReport
	previousRecent := recentReports
	latestReport = make(map[string]*v2.Report)
	recentReports = make(map[string][]v2.Report)
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		latestReport = previousLatest
		recentReports = previousRecent
		mu.Unlock()
	})

	now := time.Now().UTC()
	RecordReport(v2.Report{UUID: "node-a", UpdatedAt: now.Add(-2 * time.Minute), CPU: v2.CPUReport{Usage: 10}})
	RecordReport(v2.Report{UUID: "node-a", UpdatedAt: now.Add(-30 * time.Second), CPU: v2.CPUReport{Usage: 20}})
	RecordReport(v2.Report{UUID: "node-a", UpdatedAt: now.Add(-45 * time.Second), CPU: v2.CPUReport{Usage: 15}})
	RecordReport(v2.Report{UUID: "node-a", UpdatedAt: now.Add(-30 * time.Second), CPU: v2.CPUReport{Usage: 99}})

	recent := GetRecentReports("node-a")
	if len(recent) != 1 || recent[0].CPU.Usage != 20 {
		t.Fatalf("recent reports = %#v", recent)
	}
	recent[0].CPU.Usage = 99
	if got := GetRecentReports("node-a"); len(got) != 1 || got[0].CPU.Usage != 20 {
		t.Fatalf("recent report cache was mutated through returned slice: %#v", got)
	}

	latest := GetLatestReport()
	if latest["node-a"] == nil || latest["node-a"].CPU.Usage != 20 {
		t.Fatalf("latest report = %#v", latest["node-a"])
	}
	latest["node-a"].CPU.Usage = 99
	if got := GetLatestReport()["node-a"]; got == nil || got.CPU.Usage != 20 {
		t.Fatalf("latest report cache was mutated through returned map: %#v", got)
	}

	DeleteLatestReport("node-a")
	if len(GetRecentReports("node-a")) != 0 || GetLatestReport()["node-a"] != nil {
		t.Fatal("deleting latest report did not clear runtime report state")
	}
}

// A node whose counters were rebased once disagrees with the panel for the rest of
// its billing period, so the old unconditional log line fired every five seconds:
// 1,538 of 3,000 sampled OC424 lines came from that one call. The warning is
// still worth having once per period, per node.
func TestCycleShadowDriftWarnsOncePerPeriod(t *testing.T) {
	const uuid = "cycle-shadow-drift"
	t.Cleanup(func() { DeleteLatestReport(uuid) })
	if !NoteCycleShadowDrift(uuid, "2026-11") {
		t.Fatal("the first drift of a period did not warn")
	}
	for i := 0; i < 3; i++ {
		if NoteCycleShadowDrift(uuid, "2026-11") {
			t.Fatal("a node still drifting in the same period warned again")
		}
	}
	if NoteCycleShadowDrift(uuid, "") {
		t.Fatal("clearing the drift state reported a warning")
	}
	if !NoteCycleShadowDrift(uuid, "2026-11") {
		t.Fatal("a node that recovered and drifted again did not warn")
	}
	if !NoteCycleShadowDrift(uuid, "2026-12") {
		t.Fatal("a new billing period must warn even while the last one drifted")
	}
	DeleteLatestReport(uuid)
	if !NoteCycleShadowDrift(uuid, "2026-12") {
		t.Fatal("a deleted node retained drift state")
	}
}

func TestCycleShadowDriftIsPerNodeAndRaceFree(t *testing.T) {
	const first, second = "drift-a", "drift-b"
	t.Cleanup(func() {
		DeleteLatestReport(first)
		DeleteLatestReport(second)
	})
	if !NoteCycleShadowDrift(first, "2026-11") || !NoteCycleShadowDrift(second, "2026-11") {
		t.Fatal("drift state is not isolated per node")
	}
	if NoteCycleShadowDrift(second, "2026-11") {
		t.Fatal("the second node warned again for the same period")
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				NoteCycleShadowDrift(first, "2026-11")
				NoteCycleShadowDrift(first, "")
				NoteCycleShadowDrift(second, "2026-12")
				DeleteLatestReport(second)
			}
		}()
	}
	wg.Wait()
}
