package certwatch

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
)

func TestTierBoundaries(t *testing.T) {
	cases := []struct {
		days float64
		want string
	}{
		{-0.5, "expired"},
		{0, "expired"},
		{0.1, "1"},
		{1, "1"},
		{1.5, "3"},
		{3, "3"},
		{3.5, "7"},
		{7, "7"},
		{7.5, "ok"},
		{365, "ok"},
	}
	for _, c := range cases {
		if got := Tier(c.days); got != c.want {
			t.Errorf("Tier(%v) = %q, want %q", c.days, got, c.want)
		}
	}
}

func TestTierDaysBuckets(t *testing.T) {
	cases := []struct {
		days      float64
		wantDays  int
		wantAlert bool
	}{
		{30, 0, false},
		{7, 7, true},
		{5, 7, true},
		{3, 3, true},
		{2, 3, true},
		{1, 1, true},
		{0, 1, true},
		{-3, 1, true},
	}
	for _, c := range cases {
		days, alert := TierDays(c.days)
		if days != c.wantDays || alert != c.wantAlert {
			t.Errorf("TierDays(%v) = (%d,%v), want (%d,%v)", c.days, days, alert, c.wantDays, c.wantAlert)
		}
	}
}

// Integration: the newest reading per (node, task) wins, a reading outside the
// lookback is absent, a task that no longer exists is dropped, and tags do not
// collapse two tasks on one node into one row.
func TestRowsReadsNewestPerTaskAndNode(t *testing.T) {
	ctx := context.Background()
	// A rollup policy is part of the fixture, not scenery: without one the store
	// has no tier that spans the lookback, and a 24-hour read legitimately finds
	// nothing. Production always has tiers (1m/5m/1h).
	store, err := metric.Open(ctx, metric.SQLite(":memory:",
		metric.WithMaxOpenConns(1),
		metric.WithRollupPolicy(metric.RollupPolicy{
			RawRetention: 10 * time.Minute,
			Tiers:        []metric.RollupTier{{Interval: time.Minute, Retention: 48 * time.Hour}},
		}),
	))
	if err != nil {
		t.Fatalf("open metric store: %v", err)
	}
	defer store.Close()
	if err := metricstore.EnsureBuiltinMetricDefinitions(ctx, store); err != nil {
		t.Fatalf("create metric definitions: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	bucket := func(entityID, taskID string, at time.Time, value float64) metric.PersistedRollup {
		var tags map[string]string
		if taskID != "" {
			tags = map[string]string{"task_id": taskID}
		}
		return metric.PersistedRollup{
			MetricName: metricstore.MetricHTTPTLSExpiryDays, EntityID: entityID, Tags: tags,
			Resolution: time.Minute, Bucket: at,
			Count: 1, Sum: value, SumSq: value * value, Min: value, Max: value,
			FirstValue: value, FirstTime: at, LastValue: value, LastTime: at, CreatedAt: at,
		}
	}
	rollups := []metric.PersistedRollup{
		bucket("node-a", "1", now.Add(-40*time.Minute), 30),
		bucket("node-a", "1", now.Add(-10*time.Minute), 5),
		bucket("node-a", "2", now.Add(-10*time.Minute), 1.5),
		bucket("node-b", "1", now.Add(-10*time.Minute), 0.5),
		// Deleted task: its samples are still inside the window.
		bucket("node-a", "99", now.Add(-10*time.Minute), 2),
		// Outside the lookback.
		bucket("node-b", "2", now.Add(-30*time.Hour), 100),
	}
	if err := store.ImportRollups(ctx, rollups); err != nil {
		t.Fatalf("import rollups: %v", err)
	}

	tasks := []models.PingTask{
		{Id: 1, Name: "site", Target: "https://example.test", Type: "http"},
		{Id: 2, Name: "api", Target: "https://api.example.test", Type: "http"},
	}
	nodes := []models.Client{
		{UUID: "node-a", Name: "alpha"},
		{UUID: "node-b", Name: "beta"},
	}

	rows, err := Rows(ctx, store, tasks, nodes, now)
	if err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3 (two tasks on node-a, one on node-b): %+v", len(rows), rows)
	}
	// Sorted by remaining days ascending: the soonest expiry is what the page is
	// opened for.
	if rows[0].Client != "node-b" || rows[0].TaskID != 1 || rows[0].Tier != "1" {
		t.Errorf("first row = %+v, want node-b task 1 at tier 1", rows[0])
	}
	if rows[1].Client != "node-a" || rows[1].TaskID != 2 {
		t.Errorf("second row = %+v", rows[1])
	}
	if rows[2].Client != "node-a" || rows[2].TaskID != 1 || rows[2].DaysLeft != 5 {
		t.Errorf("third row = %+v, want node-a task 1 with the newest reading (5 days, not 30)", rows[2])
	}
	for _, row := range rows {
		if row.TaskName == "" || row.ClientName == "" {
			t.Errorf("row lost its display names: %+v", row)
		}
	}
}
