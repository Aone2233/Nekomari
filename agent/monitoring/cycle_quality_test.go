package monitoring

import (
	"errors"
	"testing"
	"time"
)

// The panel publishes traffic_up only for a literal "ok", because an absent key has
// to keep meaning "an Agent whose TotalUp was the cycle total". Every condition that
// makes the cycle total meaningful therefore has to be visible as an explicit marker,
// not as silence — and "no billing cycle configured" has to stay distinguishable from
// "the ledger could not be read", which used to be the same value.
func TestCycleQualityIsExplicit(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name        string
		err         error
		monthRotate int
		sampledAt   time.Time
		want        string
	}{
		{"healthy", nil, 11, now, "ok"},
		{"netstatic failed", errors.New("no such interface"), 11, now, "unknown"},
		{"netstatic failed and no sample", errors.New("boom"), 11, time.Time{}, "unknown"},
		{"billing cycle not configured", nil, 0, now, "disabled"},
		{"billing cycle not configured, read failed too", errors.New("boom"), 0, now, "disabled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cycleQuality(tt.err, tt.monthRotate, tt.sampledAt); got != tt.want {
				t.Fatalf("cycleQuality = %q, want %q", got, tt.want)
			}
		})
	}
}
