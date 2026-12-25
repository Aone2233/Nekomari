package metricstore

import (
	"context"
	"testing"

	"github.com/Aone2233/nekomari/pkg/metric"
)

// openRepairTestStore opens an isolated store the repair can run against.
func openRepairTestStore(t *testing.T) (*metric.Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	s, err := metric.Open(ctx, metric.SQLite(":memory:", metric.WithMaxOpenConns(1)))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, ctx
}

// putRetention writes one definition the way an older version left it behind.
func putRetention(t *testing.T, s *metric.Store, ctx context.Context, name string, typ metric.MetricType, days int) {
	t.Helper()
	err := s.UpsertMetric(ctx, metric.Definition{
		Name: name, Type: typ, Unit: "count", Description: "repair fixture", RetentionDays: days,
	})
	if err != nil {
		t.Fatalf("upsert %s at %d days: %v", name, days, err)
	}
}

func retentionOf(t *testing.T, s *metric.Store, ctx context.Context, name string) int {
	t.Helper()
	def, err := s.GetMetric(ctx, name)
	if err != nil {
		t.Fatalf("get %s: %v", name, err)
	}
	return def.RetentionDays
}

// TestRepairMovesTheLegacyOneDayNodeMetricsToTheNodeDefault reproduces the production state
// measured on 2026-12-25: system.uptime_seconds and system.restarts stored at the legacy
// import's one-day span while every sibling node metric kept 90.
func TestRepairMovesTheLegacyOneDayNodeMetricsToTheNodeDefault(t *testing.T) {
	s, ctx := openRepairTestStore(t)
	putRetention(t, s, ctx, MetricUptime, metric.TypeGauge, legacyImportSpanDays)
	putRetention(t, s, ctx, MetricRestarts, metric.TypeCounter, legacyImportSpanDays)
	putRetention(t, s, ctx, MetricCPU, metric.TypeGauge, 90)

	if err := createMetricDefinitions(ctx, s); err != nil {
		t.Fatalf("create definitions: %v", err)
	}

	for _, tc := range []struct {
		name string
		want int
	}{
		{MetricUptime, defaultNodeMetricRetentionDays},
		{MetricRestarts, defaultNodeMetricRetentionDays},
		{MetricCPU, 90}, // already a node metric at the node span: not the legacy value, untouched
	} {
		if got := retentionOf(t, s, ctx, tc.name); got != tc.want {
			t.Errorf("%s retention = %d, want %d", tc.name, got, tc.want)
		}
	}
	done, err := s.StateMarker(ctx, legacyImportRetentionMarker)
	if err != nil {
		t.Fatalf("read state marker: %v", err)
	}
	if !done {
		t.Error("the repair ran but recorded no marker, so the next start would run it again")
	}
}

// TestRepairLeavesAStoredChoiceAloneAndRunsOnce covers the two ways a broad rule would be wrong.
func TestRepairLeavesAStoredChoiceAloneAndRunsOnce(t *testing.T) {
	s, ctx := openRepairTestStore(t)
	putRetention(t, s, ctx, MetricRestarts, metric.TypeCounter, 3)

	if err := createMetricDefinitions(ctx, s); err != nil {
		t.Fatalf("create definitions: %v", err)
	}
	if got := retentionOf(t, s, ctx, MetricRestarts); got != 3 {
		t.Fatalf("an operator's 3 days became %d: the repair is not limited to the legacy span", got)
	}

	// And once the repair has run, picking one day on purpose is a choice, not a defect.
	putRetention(t, s, ctx, MetricRestarts, metric.TypeCounter, legacyImportSpanDays)
	if err := createMetricDefinitions(ctx, s); err != nil {
		t.Fatalf("create definitions again: %v", err)
	}
	if got := retentionOf(t, s, ctx, MetricRestarts); got != legacyImportSpanDays {
		t.Errorf("retention = %d after a second start, want the operator's %d", got, legacyImportSpanDays)
	}
}
