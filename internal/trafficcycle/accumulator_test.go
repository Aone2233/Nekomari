package trafficcycle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/cycle"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/cycles.db"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.TrafficCycle{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func monthly11() cycle.Config {
	return cycle.Config{Mode: cycle.ModeMonthly, ResetDay: 11, Timezone: "UTC"}
}

func at(day int, hour int) time.Time {
	return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC)
}

// The first report of a period establishes the baseline and adds nothing: there is no previous sample
// to subtract, and inventing the gap would be worse than losing one interval.
func TestFirstReportOnlyEstablishesTheBaseline(t *testing.T) {
	db := openDB(t)
	res, err := Apply(context.Background(), db, monthly11(), Sample{
		ClientUUID: "node-a", At: at(12, 0), TotalUp: 1000, TotalDown: 2000,
		BootIDHash: "aaaa", CounterEpoch: "e1", AgentUp: 1, AgentDown: 2,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !res.Rebased || res.In != 0 || res.Out != 0 {
		t.Fatalf("first report = %+v, want a rebase with no traffic", res)
	}
}

func TestEachReportAddsItsDelta(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	base := Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 1000, TotalDown: 2000, BootIDHash: "aaaa", CounterEpoch: "e1"}
	if _, err := Apply(ctx, db, monthly11(), base); err != nil {
		t.Fatalf("first: %v", err)
	}
	next := base
	next.At, next.TotalUp, next.TotalDown = at(12, 1), 1500, 2600
	res, err := Apply(ctx, db, monthly11(), next)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if res.In != 500 || res.Out != 600 {
		t.Fatalf("delta = in %d out %d, want 500/600", res.In, res.Out)
	}
}

// The measured case: the host rebooted inside its cycle, so the kernel counter restarted while the
// cycle total kept growing. What is visible after the reboot is a real increment and must be added.
func TestARebootAddsTheCountersRatherThanResettingThem(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	first := Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 39_000_000_000, TotalDown: 8_900_000_000, BootIDHash: "before", CounterEpoch: "e1"}
	if _, err := Apply(ctx, db, monthly11(), first); err != nil {
		t.Fatalf("first: %v", err)
	}
	after := Sample{ClientUUID: "node-a", At: at(19, 6), TotalUp: 12_605_060_423, TotalDown: 2_973_687_622, BootIDHash: "after", CounterEpoch: "e1"}
	res, err := Apply(ctx, db, monthly11(), after)
	if err != nil {
		t.Fatalf("after reboot: %v", err)
	}
	if res.In != 12_605_060_423 {
		t.Fatalf("post-reboot increment = %d, want the counter value", res.In)
	}
	if res.Rebased {
		t.Fatal("a reboot is not a rebase: the increment is real")
	}
}

// A counter that moves backwards with no reboot and no declared rebase is evidence the measurement
// changed, not evidence of negative traffic: rebase and count nothing.
func TestAnUnexplainedRegressionOnlyRebases(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	first := Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 5000, TotalDown: 5000, BootIDHash: "aaaa", CounterEpoch: "e1"}
	if _, err := Apply(ctx, db, monthly11(), first); err != nil {
		t.Fatalf("first: %v", err)
	}
	second := first
	second.At, second.TotalUp, second.TotalDown = at(12, 1), 800, 900
	res, err := Apply(ctx, db, monthly11(), second)
	if err != nil {
		t.Fatalf("regression: %v", err)
	}
	if !res.Rebased || res.In != 0 || res.Out != 0 {
		t.Fatalf("regression = %+v, want a rebase with no traffic", res)
	}
	// The next report is a normal delta from the new baseline.
	third := second
	third.At, third.TotalUp = at(12, 2), 1000
	res, err = Apply(ctx, db, monthly11(), third)
	if err != nil {
		t.Fatalf("after rebase: %v", err)
	}
	if res.In != 200 {
		t.Fatalf("post-rebase delta = %d, want 200", res.In)
	}
}

// A changed epoch is the agent saying it rebased its own counters: differencing across it would add a
// whole cycle as if it were one sample.
func TestAChangedEpochRebasesWithoutCounting(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	first := Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 5000, TotalDown: 5000, BootIDHash: "aaaa", CounterEpoch: "e1"}
	if _, err := Apply(ctx, db, monthly11(), first); err != nil {
		t.Fatalf("first: %v", err)
	}
	second := first
	second.At, second.TotalUp, second.TotalDown, second.CounterEpoch = at(12, 1), 9000, 9000, "e2"
	res, err := Apply(ctx, db, monthly11(), second)
	if err != nil {
		t.Fatalf("epoch change: %v", err)
	}
	if !res.Rebased || res.In != 0 {
		t.Fatalf("epoch change = %+v, want a rebase with no traffic", res)
	}
}

// A new period is a new row, and the old one is history rather than a baseline to difference against.
func TestANewPeriodStartsFromZero(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	first := Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 1000, BootIDHash: "aaaa", CounterEpoch: "e1"}
	if _, err := Apply(ctx, db, monthly11(), first); err != nil {
		t.Fatalf("first: %v", err)
	}
	second := first
	second.At, second.TotalUp = at(13, 0), 3000
	if _, err := Apply(ctx, db, monthly11(), second); err != nil {
		t.Fatalf("second: %v", err)
	}
	// 2027-01-11 is the next reset for a day-11 node.
	next := Sample{ClientUUID: "node-a", At: time.Date(2027, 1, 11, 1, 0, 0, 0, time.UTC), TotalUp: 4000, BootIDHash: "aaaa", CounterEpoch: "e1"}
	res, err := Apply(ctx, db, monthly11(), next)
	if err != nil {
		t.Fatalf("next period: %v", err)
	}
	if res.Period != "2027-01-11" || res.In != 0 {
		t.Fatalf("next period = %+v, want a fresh row for 2027-01-11", res)
	}

	var rows []models.TrafficCycle
	if err := db.Order("period").Find(&rows).Error; err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 2 || rows[0].Period != "2026-12-11" || rows[0].In != 2000 {
		t.Fatalf("rows = %+v, want the December row kept with its 2000", rows)
	}
}

// A node whose period the panel does not define must not be given one.
func TestAgentModeIsSkippedNotGuessed(t *testing.T) {
	db := openDB(t)
	res, err := Apply(context.Background(), db, cycle.Config{}, Sample{ClientUUID: "node-a", At: at(12, 0), TotalUp: 1000})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !res.Skipped {
		t.Fatalf("result = %+v, want skipped", res)
	}
	var count int64
	if err := db.Model(&models.TrafficCycle{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("%d rows written for a node the panel does not define", count)
	}
}

func TestDriftUsesTheAgentsNumberAsTheReference(t *testing.T) {
	cases := []struct {
		in, agent int64
		want      bool
	}{
		{1000, 1000, false},
		{1050, 1000, false},
		{1200, 1000, true},
		{0, 0, false},
		{500, 0, false},
	}
	for _, tc := range cases {
		got := Result{In: tc.in, AgentIn: tc.agent}.Drifted(5)
		if got != tc.want {
			t.Fatalf("Drifted(in=%d, agent=%d) = %v, want %v", tc.in, tc.agent, got, tc.want)
		}
	}
}

var _ = errors.Is
