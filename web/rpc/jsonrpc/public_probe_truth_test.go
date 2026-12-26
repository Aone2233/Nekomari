package jsonrpc

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/metric"
)

func TestPublicPingStatsCarriesMultiProbeSummary(t *testing.T) {
	base := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	groups := publicPingMetricAggregateGroups{
		Avg: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 3, Value: 20}},
		},
		Loss: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 3, Value: 0}},
		},
		LossAvailable: true,
		Attempts: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 4, Value: 12}},
		},
		SuccessCount: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 4, Value: 10}},
		},
		LossPct: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 4, Value: 16.666666666666668}},
		},
		Jitter: map[string][]metric.AggregatePoint{
			"7": {{Bucket: base, Count: 4, Value: 2.5}},
		},
	}
	stats := publicPingStatsFromAggregateGroups("node-a", groups, nil, nil)
	if len(stats) != 1 {
		t.Fatalf("stats = %#v, want one group", stats)
	}
	got := stats[0]
	if got.Attempts == nil || *got.Attempts != 12 {
		t.Fatalf("attempts = %v, want 12", got.Attempts)
	}
	if got.Success == nil || *got.Success != 10 {
		t.Fatalf("success = %v, want 10", got.Success)
	}
	if got.LossPct == nil || *got.LossPct < 16.66 || *got.LossPct > 16.67 {
		t.Fatalf("loss_pct = %v, want 16.666...", got.LossPct)
	}
	if got.Jitter == nil || *got.Jitter != 2.5 {
		t.Fatalf("jitter = %v, want 2.5", got.Jitter)
	}
}

func TestPublicPingAttemptLossNeedsCompleteCounters(t *testing.T) {
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	group := func(count int, value float64) map[string][]metric.AggregatePoint {
		return map[string][]metric.AggregatePoint{"7": {{Bucket: base, Count: count, Value: value}}}
	}
	for _, tc := range []struct {
		name                          string
		cycles, successes             int
		attempts, success, loss, want float64
	}{
		{"one of one and three of five", 2, 2, 6, 4, 0, 100.0 / 3},
		{"no losses", 2, 2, 4, 4, 0, 0},
		{"all failed", 2, 2, 6, 0, 1, 100},
		{"legacy coverage", 1, 1, 5, 3, 0, -1},
		{"partial successes", 2, 1, 6, 3, 0, -1},
		{"zero denominator", 2, 2, 0, 0, 1, -1},
		{"impossible success count", 2, 2, 4, 5, 0, -1},
		{"inconsistent cycle totals", 2, 2, 3, 0, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups := publicPingMetricAggregateGroups{Avg: group(2, 12), Loss: group(2, tc.loss), Attempts: group(tc.cycles, tc.attempts), SuccessCount: group(tc.successes, tc.success), LossPct: group(2, 20)}
			rows := publicPingStatsFromAggregateGroups("node", groups, nil, nil)
			if len(rows) != 1 {
				t.Fatalf("got %d rows", len(rows))
			}
			data, err := json.Marshal(rows[0])
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Loss   *float64 `json:"loss"`
				Mean   *float64 `json:"loss_pct"`
				Pooled *float64 `json:"attempt_loss_pct"`
			}
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Loss == nil || *wire.Loss != 100*tc.loss || wire.Mean == nil || *wire.Mean != 20 {
				t.Fatalf("changed legacy fields: %s", data)
			}
			if tc.want < 0 {
				if wire.Pooled != nil {
					t.Fatalf("published partial counters: %s", data)
				}
			} else if wire.Pooled == nil || math.Abs(*wire.Pooled-tc.want) > 1e-8 {
				t.Errorf("want weighted loss %.3f: %s", tc.want, data)
			}
		})
	}
}
