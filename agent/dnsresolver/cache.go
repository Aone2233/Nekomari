package dnsresolver

import (
	"context"
	"sync"
	"time"
)

// Probe DNS answers are re-resolved on every probe by default, and that stays
// the default: a cache trades freshness for fewer upstream queries, so the
// operator opts in through --dns-cache-ttl.
//
// Why this exists: one lookup is two upstream queries (A and AAAA), and every
// probe and every probe attempt repeats it. Measured on 5 names x 60 probes,
// the uncached path issued 600 queries where a 60 s TTL issued 10. A plain map
// is not enough: 200 concurrent probes miss together and all 200 reach the
// resolver (measured), so in-flight lookups are deduplicated here as well.

const (
	// probeCacheEntryLimit is a safety bound, not a tuning knob: probe targets
	// are few, but a misconfigured fleet must not grow the map without limit.
	probeCacheEntryLimit = 1024
)

type probeLookupFunc func(ctx context.Context, host string) ([]string, error)

type probeCacheEntry struct {
	addrs   []string
	expires time.Time
}

type probeCacheFlight struct {
	done  chan struct{}
	addrs []string
	err   error
}

type probeCache struct {
	ttl     time.Duration
	lookup  probeLookupFunc
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]probeCacheEntry
	flights map[string]*probeCacheFlight
}

func newProbeCache(ttl time.Duration, lookup probeLookupFunc, now func() time.Time) *probeCache {
	if now == nil {
		now = time.Now
	}
	return &probeCache{
		ttl:     ttl,
		lookup:  lookup,
		now:     now,
		entries: make(map[string]probeCacheEntry),
		flights: make(map[string]*probeCacheFlight),
	}
}

// Lookup returns the cached address list for host, joining an in-flight lookup
// when one exists. Failures are never cached: a transient resolver error must
// not become a TTL-long outage.
func (c *probeCache) Lookup(ctx context.Context, host string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := c.now()
	c.mu.Lock()
	if entry, ok := c.entries[host]; ok && now.Before(entry.expires) {
		addrs := entry.addrs
		c.mu.Unlock()
		return addrs, nil
	}
	if flight, ok := c.flights[host]; ok {
		c.mu.Unlock()
		select {
		case <-flight.done:
			return flight.addrs, flight.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	flight := &probeCacheFlight{done: make(chan struct{})}
	c.flights[host] = flight
	c.mu.Unlock()

	addrs, err := c.lookup(ctx, host)

	c.mu.Lock()
	delete(c.flights, host)
	if err == nil && len(addrs) > 0 {
		if len(c.entries) >= probeCacheEntryLimit {
			for key, entry := range c.entries {
				if !c.now().Before(entry.expires) {
					delete(c.entries, key)
				}
			}
		}
		if len(c.entries) < probeCacheEntryLimit {
			c.entries[host] = probeCacheEntry{addrs: addrs, expires: c.now().Add(c.ttl)}
		}
	} else {
		delete(c.entries, host)
	}
	c.mu.Unlock()

	flight.addrs, flight.err = addrs, err
	close(flight.done)
	return addrs, err
}

var (
	probeCacheMu sync.RWMutex
	probeCacheV  *probeCache
)

func systemProbeLookup(ctx context.Context, host string) ([]string, error) {
	return GetCustomResolver().LookupHost(ctx, host)
}

// SetProbeCacheTTL enables the probe DNS cache. Zero or negative disables it and
// restores the legacy resolve-on-every-probe behaviour.
func SetProbeCacheTTL(ttl time.Duration) {
	probeCacheMu.Lock()
	defer probeCacheMu.Unlock()
	if ttl <= 0 {
		probeCacheV = nil
		return
	}
	probeCacheV = newProbeCache(ttl, systemProbeLookup, time.Now)
}

// ProbeCacheTTL reports the active cache TTL (zero when disabled).
func ProbeCacheTTL() time.Duration {
	probeCacheMu.RLock()
	defer probeCacheMu.RUnlock()
	if probeCacheV == nil {
		return 0
	}
	return probeCacheV.ttl
}

// LookupProbeHost resolves a probe target through the opt-in cache. With the
// cache disabled this is exactly the legacy system-resolver call.
func LookupProbeHost(ctx context.Context, host string) ([]string, error) {
	probeCacheMu.RLock()
	cache := probeCacheV
	probeCacheMu.RUnlock()
	if cache == nil {
		return systemProbeLookup(ctx, host)
	}
	return cache.Lookup(ctx, host)
}
