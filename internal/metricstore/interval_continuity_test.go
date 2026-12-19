package metricstore

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// Even a pair of increasing readings can cross a reboot. A bad counter
// must break the chain on both sides, but the next good pair can resume.
func TestIntervalTrafficBaselineContinuity(t *testing.T) {
	for _, tc := range []struct {
		name                string
		firstUp, firstDown  int64
		firstBoot, nextBoot string
		want                float64
	}{
		{"changed boot", 100, 100, "a", "b", 10},
		{"missing boot", 100, 100, "a", "", 20},
		{"previous missing boot", 100, 100, "", "b", 20},
		{"negative up", -1, 100, "a", "a", 10},
		{"negative down", 100, -1, "a", "a", 10},
		{"int64 underflow baseline", math.MinInt64, 100, "a", "a", 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := useReportTestStore(t, nil)
			base := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
			report := func(sec, up, down int64, boot string) v2.Report {
				return v2.Report{UUID: "continuity-" + tc.name, UpdatedAt: base.Add(time.Duration(sec) * time.Second),
					Uptime: 100 + sec, BootIDHash: boot, CounterEpoch: "same", SampleIntervalSeconds: 5,
					Network: v2.NetworkReport{TotalUp: up, TotalDown: down}}
			}
			_, err := writeReportBatch(ctx, []v2.Report{
				report(5, tc.firstUp, tc.firstDown, tc.firstBoot),
				report(10, 110, 110, tc.nextBoot),
				report(15, 120, 120, tc.nextBoot),
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{MetricTrafficIntervalUp, MetricTrafficIntervalDown, MetricTrafficIntervalValid} {
				pts, err := s.Series(ctx, metric.AggregateQuery{
					Query:       metric.Query{MetricName: name, EntityID: "continuity-" + tc.name, Start: base, End: base.Add(time.Minute)},
					Aggregation: metric.AggSum, Interval: time.Minute}, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				want, count := tc.want, int(tc.want/10)
				if name == MetricTrafficIntervalValid {
					want, count = tc.want/10, 3
				}
				if len(pts) != 1 || pts[0].Count != count || pts[0].Value != want {
					t.Errorf("%s want sum=%v count=%d, got %+v", name, want, count, pts)
				}
			}
		})
	}
}
