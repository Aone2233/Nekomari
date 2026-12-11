package monitoring

import (
	"errors"
	"testing"
	"time"

	unit "github.com/Aone2233/nekomari/agent/monitoring/unit"
)

func fixtureGPU(t *testing.T) (*int, *int, *time.Time) {
	t.Helper()
	resetGPUProbeCacheForTest()
	infoCalls, hostCalls := 0, 0
	now := time.Unix(1000, 0)
	origInfo, origHost, origNow := gpuInfoSource, gpuHostSource, gpuPollNow
	gpuInfoSource = func() ([]unit.DetailedGPUInfo, error) {
		infoCalls++
		return []unit.DetailedGPUInfo{{Name: "fixture-gpu", Utilization: 42}}, nil
	}
	gpuHostSource = func() ([]string, error) {
		hostCalls++
		return []string{"fixture-gpu"}, nil
	}
	gpuPollNow = func() time.Time { return now }
	t.Cleanup(func() {
		gpuInfoSource, gpuHostSource, gpuPollNow = origInfo, origHost, origNow
		resetGPUProbeCacheForTest()
	})
	return &infoCalls, &hostCalls, &now
}

func TestGPUPollIsRateLimited(t *testing.T) {
	infoCalls, _, now := fixtureGPU(t)

	for i := 0; i < 6; i++ {
		info, err := cachedDetailedGPUInfo()
		if err != nil || len(info) != 1 || info[0].Name != "fixture-gpu" {
			t.Fatalf("call %d: %v %v", i, info, err)
		}
		*now = now.Add(5 * time.Second)
	}
	if *infoCalls != 1 {
		t.Fatalf("gpu polled %d times across 30 s of 5 s reports, want 1", *infoCalls)
	}

	// Crossing the interval must poll again, and serve the new value.
	*now = now.Add(1 * time.Second)
	if _, err := cachedDetailedGPUInfo(); err != nil {
		t.Fatal(err)
	}
	if *infoCalls != 2 {
		t.Fatalf("gpu polled %d times after the interval, want 2", *infoCalls)
	}
}

func TestGPUPollCachesFailures(t *testing.T) {
	infoCalls, _, now := fixtureGPU(t)
	gpuInfoSource = func() ([]unit.DetailedGPUInfo, error) {
		*infoCalls++
		return nil, errors.New("nvidia-smi missing")
	}
	for i := 0; i < 5; i++ {
		if _, err := cachedDetailedGPUInfo(); err == nil {
			t.Fatal("expected the cached failure")
		}
		*now = now.Add(5 * time.Second)
	}
	if *infoCalls != 1 {
		t.Fatalf("a failing poll ran %d times in one interval, want 1", *infoCalls)
	}
}

func TestGPUHostPollIsIndependent(t *testing.T) {
	infoCalls, hostCalls, now := fixtureGPU(t)
	if _, err := cachedDetailedGPUHost(); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedDetailedGPUHost(); err != nil {
		t.Fatal(err)
	}
	if *hostCalls != 1 {
		t.Fatalf("host lookup ran %d times, want 1", *hostCalls)
	}
	if *infoCalls != 0 {
		t.Fatalf("info source ran %d times for a host lookup, want 0", *infoCalls)
	}
	*now = now.Add(31 * time.Second)
	if _, err := cachedDetailedGPUHost(); err != nil {
		t.Fatal(err)
	}
	if *hostCalls != 2 {
		t.Fatalf("host lookup ran %d times after the interval, want 2", *hostCalls)
	}
}

// The wiring, not just the cache: a report with --enable-gpu must not reach the
// poller more than once per interval.
func TestGenerateReportRateLimitsGPU(t *testing.T) {
	infoCalls, _, now := fixtureGPU(t)
	saved := flags.EnableGPU
	flags.EnableGPU = true
	t.Cleanup(func() { flags.EnableGPU = saved })

	for i := 0; i < 6; i++ {
		GenerateReport()
		*now = now.Add(5 * time.Second)
	}
	if *infoCalls != 1 {
		t.Fatalf("GenerateReport polled the GPU %d times in one interval, want 1", *infoCalls)
	}
}
