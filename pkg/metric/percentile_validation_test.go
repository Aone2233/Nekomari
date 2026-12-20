package metric

import (
	"errors"
	"testing"
	"time"
)

func TestRejectNonFinitePercentile(t *testing.T) {
	start := time.Unix(1700000000, 0)
	for _, agg := range []Aggregation{"pNaN", "PNAN", "pnan", "p+Inf", "p-Inf", "p5e-324"} {
		q := AggregateQuery{Query: Query{MetricName: "latency", Start: start, End: start.Add(time.Minute)}, Aggregation: agg, Interval: time.Minute}
		if err := q.Validate(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("accepted %q: %v", agg, err)
		}
		if _, ok := percentileFractionString(agg); ok {
			t.Errorf("rendered %q as a SQL fraction", agg)
		}
	}
}
