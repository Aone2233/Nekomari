package dnsresolver

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeCacheHitAvoidsSecondLookup(t *testing.T) {
	var calls atomic.Int64
	cache := newProbeCache(time.Minute, func(context.Context, string) ([]string, error) {
		calls.Add(1)
		return []string{"127.0.0.1"}, nil
	}, nil)
	for i := 0; i < 5; i++ {
		addrs, err := cache.Lookup(context.Background(), "a.example")
		if err != nil || len(addrs) != 1 || addrs[0] != "127.0.0.1" {
			t.Fatalf("lookup %d: %v %v", i, addrs, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one resolver call, got %d", calls.Load())
	}
}

func TestProbeCacheExpiresAfterTTL(t *testing.T) {
	var calls atomic.Int64
	now := time.Unix(1000, 0)
	cache := newProbeCache(time.Minute, func(context.Context, string) ([]string, error) {
		n := calls.Add(1)
		return []string{"10.0.0." + string(rune('0'+n))}, nil
	}, func() time.Time { return now })

	if _, err := cache.Lookup(context.Background(), "a.example"); err != nil {
		t.Fatal(err)
	}
	// Within the TTL: served from cache.
	if addrs, _ := cache.Lookup(context.Background(), "a.example"); addrs[0] != "10.0.0.1" {
		t.Fatalf("expected cached answer, got %v", addrs)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one resolver call before expiry, got %d", calls.Load())
	}
	// After the TTL: a refresh is required.
	now = now.Add(2 * time.Minute)
	if addrs, _ := cache.Lookup(context.Background(), "a.example"); addrs[0] != "10.0.0.2" {
		t.Fatalf("expected refreshed answer, got %v", addrs)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected two resolver calls after expiry, got %d", calls.Load())
	}
}

func TestProbeCacheSingleFlight(t *testing.T) {
	var calls atomic.Int64
	release := make(chan struct{})
	cache := newProbeCache(time.Minute, func(context.Context, string) ([]string, error) {
		calls.Add(1)
		<-release
		return []string{"192.0.2.10"}, nil
	}, nil)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cache.Lookup(context.Background(), "slow.example"); err != nil {
				t.Errorf("lookup: %v", err)
			}
		}()
	}
	// Let the first lookup become in flight before releasing.
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("50 concurrent lookups must collapse to one resolver call, got %d", calls.Load())
	}
}

func TestProbeCacheDoesNotCacheFailures(t *testing.T) {
	var calls atomic.Int64
	cache := newProbeCache(time.Minute, func(context.Context, string) ([]string, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("resolver down")
		}
		return []string{"192.0.2.11"}, nil
	}, nil)
	if _, err := cache.Lookup(context.Background(), "flaky.example"); err == nil {
		t.Fatal("expected the first lookup to fail")
	}
	addrs, err := cache.Lookup(context.Background(), "flaky.example")
	if err != nil || len(addrs) != 1 {
		t.Fatalf("a failure must not be cached: %v %v", addrs, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected a retry after the failure, got %d calls", calls.Load())
	}
}

func TestProbeCacheSeparatesHosts(t *testing.T) {
	var calls atomic.Int64
	cache := newProbeCache(time.Minute, func(_ context.Context, host string) ([]string, error) {
		calls.Add(1)
		return []string{host + ".ip"}, nil
	}, nil)
	_, _ = cache.Lookup(context.Background(), "a.example")
	_, _ = cache.Lookup(context.Background(), "b.example")
	if calls.Load() != 2 {
		t.Fatalf("different hosts must not share an entry, got %d calls", calls.Load())
	}
}

func TestSetProbeCacheTTLDisabledByDefault(t *testing.T) {
	SetProbeCacheTTL(0)
	if got := ProbeCacheTTL(); got != 0 {
		t.Fatalf("cache must be disabled by default, got %s", got)
	}
	SetProbeCacheTTL(90 * time.Second)
	if got := ProbeCacheTTL(); got != 90*time.Second {
		t.Fatalf("expected 90s, got %s", got)
	}
	SetProbeCacheTTL(0)
	if got := ProbeCacheTTL(); got != 0 {
		t.Fatalf("cache must turn off again, got %s", got)
	}
}
