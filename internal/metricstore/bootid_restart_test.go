package metricstore

import (
	"context"
	"fmt"
	"testing"
	"time"

	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// TestRestartIdentityChangeAlonePublishesNothing pins the responsibility this batch gave up. A
// changed boot id is evidence for the ingest path, which can read the identity persisted on the
// client row; the batch no longer counts one by itself, because it cannot keep what it would need
// to decide (the batch's copy died with a panel restart, and the metric's own history was kept one
// day).
func TestRestartIdentityChangeAlonePublishesNothing(t *testing.T) {
	ctx := context.Background()
	s := useReportTestStore(t, nil)
	uuid := fmt.Sprintf("restart-bootid-only-%d", time.Now().UnixNano())
	base := time.Now().UTC().Truncate(time.Second)
	for i, bootID := range []string{"a", "a", "b"} {
		report := v2.Report{
			UUID: uuid, UpdatedAt: base.Add(time.Duration(i) * time.Second), Uptime: 100000 + int64(i)*60,
			BootIDHash: bootID, Quality: map[string]string{"uptime": "ok"},
		}
		if _, err := WriteReport(ctx, report); err != nil {
			t.Fatal(err)
		}
	}
	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Second), base.Add(5*time.Second), nil)
}

// TestRestartNeverPublishesATotalBehindThePublishedOne covers the migration shape: an install whose
// last published point says 5 and whose client row starts at 0 (the column is new, or was restored
// from an older backup). The metric is a counter, so the lower number is not published; the row
// catches up on the next reboot.
func TestRestartNeverPublishesATotalBehindThePublishedOne(t *testing.T) {
	ctx := context.Background()
	s := useReportTestStore(t, nil)
	uuid := fmt.Sprintf("restart-monotone-%d", time.Now().UnixNano())
	base := time.Now().UTC().Truncate(time.Minute).Add(-4 * time.Minute)
	write := func(offset int, bootID string, total float64) {
		t.Helper()
		if _, err := WriteIngestReport(ctx, IngestReport{
			Report: v2.Report{
				UUID: uuid, UpdatedAt: base.Add(time.Duration(offset) * time.Minute),
				Uptime: int64(1000 + offset*60), BootIDHash: bootID,
				Quality: map[string]string{"uptime": "ok"},
			},
			Restarts: &total,
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(0, "a", 5)
	// A panel restart loses the in-memory comparison, and the row is behind the published point.
	clearReportTrafficStates()
	write(1, "a", 0)
	write(2, "a", 3)
	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Minute), base.Add(3*time.Minute), []float64{5})
	// The next real reboot publishes the row's new total, which is now ahead again.
	write(3, "b", 6)
	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Minute), base.Add(4*time.Minute), []float64{5, 6})
}

// TestRestartUptimeFallbackDoesNotMoveADurableCount covers the mixed shape a rolling upgrade can
// produce: a node whose reports carry a boot identity, so the client row owns the count, and then a
// report that carries none. The uptime inference must not add to a number the row did not move --
// the next identity-bearing report would publish the row's value over it, which is a counter going
// backwards, the exact defect this release removed.
func TestRestartUptimeFallbackDoesNotMoveADurableCount(t *testing.T) {
	ctx := context.Background()
	s := useReportTestStore(t, nil)
	uuid := fmt.Sprintf("restart-durable-fallback-%d", time.Now().UnixNano())
	base := time.Now().UTC().Truncate(time.Minute).Add(-4 * time.Minute)
	total := 0.0
	if _, err := WriteIngestReport(ctx, IngestReport{
		Report: v2.Report{
			UUID: uuid, UpdatedAt: base, Uptime: 100000, BootIDHash: "a",
			Quality: map[string]string{"uptime": "ok"},
		},
		Restarts: &total,
	}); err != nil {
		t.Fatal(err)
	}
	// No identity this time, and an uptime reading that the fallback would call a reboot.
	if _, err := WriteReport(ctx, v2.Report{
		UUID: uuid, UpdatedAt: base.Add(time.Minute), Uptime: 30,
		Quality: map[string]string{"uptime": "ok"},
	}); err != nil {
		t.Fatal(err)
	}
	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Minute), base.Add(2*time.Minute), nil)
}

// TestRestartPublishesTheDurableTotalAndSurvivesAPanelRestart is the property the in-memory
// counter could not have: the published value comes from the client row, so it is the same number
// before and after the panel forgets everything, a reboot recorded while the panel was down is
// published as soon as the node reports again, and the number never goes backwards.
func TestRestartPublishesTheDurableTotalAndSurvivesAPanelRestart(t *testing.T) {
	ctx := context.Background()
	s := useReportTestStore(t, nil)
	uuid := fmt.Sprintf("restart-durable-%d", time.Now().UnixNano())
	base := time.Now().UTC().Truncate(time.Second)
	write := func(offset int, bootID string, total float64) {
		t.Helper()
		report := v2.Report{
			UUID: uuid, UpdatedAt: base.Add(time.Duration(offset) * time.Second), Uptime: int64(1000 + offset*60),
			BootIDHash: bootID, Quality: map[string]string{"uptime": "ok"},
		}
		if _, err := WriteIngestReport(ctx, IngestReport{Report: report, Restarts: &total}); err != nil {
			t.Fatal(err)
		}
	}

	// The first report of a node that has already rebooted twice publishes 2, not 0: the count is
	// the row's, and the row outlives this process.
	write(0, "a", 2)
	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Second), base.Add(time.Second), []float64{2})

	// One reboot reaches the row, and the same total arrives again on the next report: one point.
	write(1, "b", 3)
	write(2, "b", 3)

	// A panel restart forgets every in-memory value; it cannot reach the row, so the same total
	// publishes nothing and the number does not restart at zero.
	clearReportTrafficStates()
	write(3, "b", 3)

	// A reboot that happened while the panel was down arrives with the node's next report.
	write(4, "c", 4)

	assertMetricValues(t, s, MetricRestarts, uuid, base.Add(-time.Second), base.Add(6*time.Second), []float64{2, 3, 4})
}
