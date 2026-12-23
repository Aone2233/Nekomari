package cycle

import (
	"errors"
	"testing"
	"time"
)

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("timezone %s unavailable in this environment: %v", name, err)
	}
	return location
}

// The measured case: the node's agent resets on the 11th at its own local midnight, and it is in CET.
// 2026-12-11 00:00 CET is 2026-12-10 23:00 UTC, which is what the node's own ledger reported.
func TestMonthlyUsesTheNodesTimezoneNotThePanels(t *testing.T) {
	location := mustLocation(t, "Europe/Berlin")
	window, err := BoundsFor(Config{Mode: ModeMonthly, ResetDay: 11, Timezone: "Europe/Berlin"},
		time.Date(2026, 12, 23, 7, 2, 8, 0, time.UTC))
	if err != nil {
		t.Fatalf("BoundsFor: %v", err)
	}
	wantStart := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	if !window.Start.Equal(wantStart) {
		t.Fatalf("start = %v, want %v", window.Start, wantStart)
	}
	if got := window.Start.In(location).Format("02 15:04"); got != "11 00:00" {
		t.Fatalf("start in the node's zone = %s, want 11 00:00", got)
	}
}

// A reset time is a boundary like any other: an instant before it on the reset day belongs to the
// previous period, which is the case a plain shift-by-offset gets wrong.
func TestMonthlyResetTimeMovesTheBoundary(t *testing.T) {
	location := mustLocation(t, "UTC")
	cfg := Config{Mode: ModeMonthly, ResetDay: 5, ResetTime: "08:00:00", Timezone: "UTC"}

	before, err := BoundsFor(cfg, time.Date(2026, 12, 5, 7, 59, 0, 0, location))
	if err != nil {
		t.Fatalf("BoundsFor before: %v", err)
	}
	if got := before.Start.Format(time.RFC3339); got != "2026-11-05T08:00:00Z" {
		t.Fatalf("before the reset time the period starts at %s, want 2026-11-05T08:00:00Z", got)
	}

	after, err := BoundsFor(cfg, time.Date(2026, 12, 5, 8, 0, 0, 0, location))
	if err != nil {
		t.Fatalf("BoundsFor after: %v", err)
	}
	if got := after.Start.Format(time.RFC3339); got != "2026-12-05T08:00:00Z" {
		t.Fatalf("at the reset time the period starts at %s, want 2026-12-05T08:00:00Z", got)
	}
}

// The agent's rollover rule has to survive the new entry point: a 31st-of-the-month node resets on the
// 1st in a month that has no 31st.
func TestMonthlyKeepsTheRolloverRule(t *testing.T) {
	window, err := BoundsFor(Config{Mode: ModeMonthly, ResetDay: 31, Timezone: "UTC"},
		time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("BoundsFor: %v", err)
	}
	if got := window.Start.Format(time.RFC3339); got != "2027-01-31T00:00:00Z" {
		t.Fatalf("start = %s, want 2027-01-31T00:00:00Z", got)
	}
	// The rollover shows up at the end: February has no 31st, so the reset falls on the 1st of March
	// and the period is 29 days rather than 31.
	if got := window.End.Format(time.RFC3339); got != "2027-03-01T00:00:00Z" {
		t.Fatalf("end = %s, want 2027-03-01T00:00:00Z", got)
	}
}

func TestFixedDaysWalksFromTheAnchor(t *testing.T) {
	anchor := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	cfg := Config{Mode: ModeFixedDays, IntervalDays: 30, Anchor: &anchor, Timezone: "UTC"}
	window, err := BoundsFor(cfg, time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("BoundsFor: %v", err)
	}
	if got := window.Start.Format(time.RFC3339); got != "2027-01-11T00:00:00Z" {
		t.Fatalf("start = %s, want 2027-01-11T00:00:00Z", got)
	}
	if window.Duration() != 30*24*time.Hour {
		t.Fatalf("duration = %v, want 30 days", window.Duration())
	}
}

// A manual period that has run out must not be reported as current: a caller would treat stale usage
// as this period's.
func TestManualRefusesAnExpiredPeriod(t *testing.T) {
	anchor := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	cfg := Config{Mode: ModeManual, IntervalDays: 30, Anchor: &anchor}
	if _, err := BoundsFor(cfg, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("expected an error for a manual period that ended")
	}
}

// The default must mean "the panel has no opinion", not "monthly on the 1st": the latter is the
// behaviour that produced a window ten days away from the node's.
func TestAgentModeHasNoPanelWindow(t *testing.T) {
	for _, cfg := range []Config{{}, {Mode: ModeAgent, ResetDay: 1}} {
		if _, err := BoundsFor(cfg, time.Now()); !errors.Is(err, ErrNoPanelCycle) {
			t.Fatalf("BoundsFor(%+v) = %v, want ErrNoPanelCycle", cfg, err)
		}
	}
}

func TestNormalizeRejectsWhatItCannotUse(t *testing.T) {
	anchor := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	cases := []Config{
		{Mode: ModeMonthly, Timezone: "Mars/Olympus"},
		{Mode: ModeMonthly, ResetDay: 0},
		{Mode: ModeMonthly, ResetDay: 5, ResetTime: "25:00:00"},
		{Mode: ModeFixedDays, IntervalDays: 30},
		{Mode: ModeFixedDays, Anchor: &anchor},
		{Mode: ModeManual},
		{Mode: "weekly"},
	}
	for _, cfg := range cases {
		if _, err := cfg.Normalize(); err == nil {
			t.Fatalf("Normalize(%+v) accepted an unusable config", cfg)
		}
	}
}
