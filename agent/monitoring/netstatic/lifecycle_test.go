package netstatic

import (
	"path/filepath"
	"testing"
)

func TestColdReadsDoNotInitializeSampler(t *testing.T) {
	resetState(t)
	store = NetStatic{}
	staticCache = nil
	config = NetStaticConfig{}
	snapshot, err := GetNetStatic()
	if err != nil || snapshot.Config.DetectInterval != DefaultDetectInterval {
		t.Fatal("missing defaults", err)
	}
	_, _ = GetNetStaticBetween(0, 0)
	_, _, _ = GetCycleTraffic()
	_, _ = GetTotalTraffic()
	_, _ = GetTotalTrafficBetween(0, 0)
	if store.Interfaces != nil || staticCache != nil || config.DetectInterval != 0 {
		t.Fatal("reader initialized shared state under RLock")
	}
}

func TestConcurrentSamplerLifecycle(t *testing.T) {
	resetState(t)
	SaveFilePath = filepath.Join(t.TempDir(), "traffic.json")
	t.Cleanup(func() {
		if err := Stop(); err != nil {
			t.Error(err)
		}
	})
	for round := range 3 {
		start := make(chan struct{})
		results := make(chan error, 8)
		for range cap(results) {
			go func() {
				<-start
				results <- StartOrContinue()
			}()
		}
		close(start)
		for range cap(results) {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		first := stopCh
		if err := StartOrContinue(); err != nil || first != stopCh {
			t.Fatalf("start was not idempotent: %v", err)
		}
		if err := SetNewConfig(NetStaticConfig{DetectInterval: float64(30 + round)}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-first:
		default:
			t.Fatal("reconfiguration kept previous sampler alive")
		}
		if err := Stop(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stopCh:
		default:
			t.Fatal("sampler did not stop")
		}
	}
}
