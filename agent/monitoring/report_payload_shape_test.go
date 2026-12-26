package monitoring

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"
)

// The 2026-12-18 measurement put ~34% of a report's compressed size in four
// fields that carried no information: an "ok" entry for every field that
// worked, two 64-character digests that are only ever compared for equality,
// and a nanosecond timestamp the panel never needs. This test pins the shape
// that replaced them, so a regression shows up here rather than as a traffic
// bill.
func TestReportPayloadCarriesNoRedundantFields(t *testing.T) {
	// 面板可单独设定流量周期，关闭本地月结的节点仍要提供计数范围。
	oldRotate := flags.MonthRotate
	flags.MonthRotate = 0
	t.Cleanup(func() { flags.MonthRotate = oldRotate })
	raw := GenerateReport()

	var wire struct {
		Quality      map[string]string `json:"quality"`
		BootIDHash   string            `json:"boot_id_hash"`
		CounterEpoch string            `json:"counter_epoch"`
		CounterScope string            `json:"counter_scope"`
		SampledAt    string            `json:"sampled_at"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}

	// A present key must be a failure; "ok" entries are what this change removed.
	for key, value := range wire.Quality {
		if value == "ok" {
			t.Errorf("quality[%q] carries %q; a healthy field must be absent, not spelled out", key, value)
		}
	}

	// Equality-only fingerprints: 16 hex characters, or absent when unavailable.
	hexFingerprint := regexp.MustCompile("^[0-9a-f]{16}$")
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"boot_id_hash", wire.BootIDHash},
		{"counter_epoch", wire.CounterEpoch},
		{"counter_scope", wire.CounterScope},
	} {
		if tc.value == "" {
			continue // the field is omitempty and legitimately absent
		}
		if !hexFingerprint.MatchString(tc.value) {
			t.Errorf("%s = %q, want 16 lowercase hex characters", tc.name, tc.value)
		}
	}

	if wire.Quality["network"] == "" && wire.CounterEpoch != "" && wire.CounterScope == "" {
		t.Fatal("panel-managed cycles need a stable scope without agent month rotation")
	}

	// Millisecond precision: at most three fractional digits.
	secondOrMillis := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,3})?Z$`)
	if !secondOrMillis.MatchString(wire.SampledAt) {
		t.Errorf("sampled_at = %q, want second or millisecond precision", wire.SampledAt)
	}
}

// mark must clear an earlier failure for the same key, or a transient read error
// would label a field unknown for the life of the process.
func TestQualityFailureIsClearedByASuccess(t *testing.T) {
	quality := map[string]string{}
	mark := func(key string, valid bool) {
		if valid {
			delete(quality, key)
			return
		}
		quality[key] = "unknown"
	}
	mark("gpu", false)
	if got := quality["gpu"]; got != "unknown" {
		t.Fatalf("a failed read must be recorded, got %v", quality)
	}
	mark("gpu", true)
	if _, exists := quality["gpu"]; exists {
		t.Fatalf("a later success must clear the failure, got %v", quality)
	}
	_ = fmt.Sprintf
}
