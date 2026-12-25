package metricstore

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// useReportBenchStore opens the store the way InitializeStore does and makes it
// the package's active store, so writeReportBatch runs its real path.
//
// The store is a file in the benchmark's temporary directory, not :memory:. The
// point of this benchmark is the cost the mapping benchmark cannot see —
// transaction commit, WAL append, rollup maintenance — and every one of those
// disappears when there is no file.
func useReportBenchStore(b *testing.B) *metric.Store {
	b.Helper()
	ctx := context.Background()
	dsn := filepath.Join(b.TempDir(), "metrics.db")
	cfg, err := buildMetricConfig(&MetricStoreConfig{Driver: "sqlite", DSN: dsn}, true)
	if err != nil {
		b.Fatalf("build metric config: %v", err)
	}
	s, err := metric.Open(ctx, cfg)
	if err != nil {
		b.Fatalf("open metric store: %v", err)
	}
	if err := createMetricDefinitions(ctx, s); err != nil {
		_ = s.Close()
		b.Fatalf("create metric definitions: %v", err)
	}
	storeMu.Lock()
	previous := store
	store = s
	storeMu.Unlock()
	clearReportTrafficStates()
	b.Cleanup(func() {
		clearReportTrafficStates()
		storeMu.Lock()
		store = previous
		storeMu.Unlock()
		_ = s.Close()
	})
	return s
}

// benchReports builds one report per node, the shape a 3 s flush of a fleet
// produces after the batcher has drained its queue.
func benchReports(nodes int, at time.Time) []v2.Report {
	reports := make([]v2.Report, nodes)
	for i := range reports {
		reports[i] = v2.Report{
			UUID:                  fmt.Sprintf("bench-node-%02d", i),
			UpdatedAt:             at,
			CounterEpoch:          "b",
			SampleIntervalSeconds: 60,
			Uptime:                int64(3600 + i),
			BootIDHash:            fmt.Sprintf("boot%02d", i),
			Network:               v2.NetworkReport{TotalUp: 1000 + int64(i), TotalDown: 2000 + int64(i), CycleUp: 500, CycleDown: 900},
			Quality:               map[string]string{"network": "ok", "uptime": "ok", "cpu": "ok", "ram": "ok", "traffic_cycle": "ok", "net_rate": "ok", "disk": "ok"},
		}
	}
	return reports
}

// BenchmarkWriteReportBatchPersistence measures the whole server-side write for
// one flush: mapping plus the database transaction, on a real file.
//
// Interpretation, which is what the benchmark is for:
//
//   - fleet=1 is one report per flush, what a small deployment actually does.
//   - fleet=20 is this fleet a minute after every node reported.
//   - fleet=128 is the batch the mapping benchmark uses, so the two numbers
//     subtract into a per-report persistence cost.
//
// The first flush per node is not what this measures: it also restores four
// baselines per node (see writeReportBatch), which happens once per panel start
// or restart and not once per report. A warm-up flush runs before the timer
// starts so the loop is steady state.
func BenchmarkWriteReportBatchPersistence(b *testing.B) {
	for _, fleet := range []int{1, 20, 128} {
		b.Run(fmt.Sprintf("fleet=%d", fleet), func(b *testing.B) {
			ctx := context.Background()
			useReportBenchStore(b)
			reports := benchReports(fleet, time.Unix(1700000000, 0).UTC())

			advance := func() {
				for i := range reports {
					reports[i].UpdatedAt = reports[i].UpdatedAt.Add(time.Minute)
					reports[i].Uptime += 60
					reports[i].Network.TotalUp += 900
					reports[i].Network.TotalDown += 2500
				}
			}

			// Warm-up: create the series, the definitions and the per-node
			// traffic state, none of which a steady-state flush pays for.
			advance()
			if _, err := writeReportBatch(ctx, reports); err != nil {
				b.Fatalf("warm-up flush: %v", err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				advance()
				if _, err := writeReportBatch(ctx, reports); err != nil {
					b.Fatalf("flush: %v", err)
				}
			}
		})
	}
}
