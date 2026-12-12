// Package fanout keeps the memory-only ledger that lets one probe result answer
// several tasks describing the same probe on the same node.
//
// The panel dispatches one probe per task, so two tasks pointing at one target
// from one node measure it twice in a cycle. The grouping half
// (utils/probeGroup.go) decides which tasks are the same probe; this ledger
// records, per dispatch, which followers may reuse the leader's result, and is
// consumed exactly once so a retried result cannot answer a later cycle.
package fanout

import (
	"sync"
	"time"
)

// Key identifies one dispatch: the node, the leader task, and the dispatch
// ticket the panel minted for that delivery.
type Key struct {
	Client string
	Leader uint
	Nonce  string
}

// Entry is one planned cycle: the leader measures, the followers reuse that
// measurement as long as their definition has not changed since the dispatch.
type Entry struct {
	Identity  string
	Followers []uint
	Expires   time.Time
}

// Ledger is bounded and memory only: a restart loses at most one cycle, which
// is indistinguishable from that cycle's probe failing.
type Ledger struct {
	mu      sync.Mutex
	max     int
	entries map[Key]Entry
}

// New returns a ledger holding at most max entries.
func New(max int) *Ledger {
	if max <= 0 {
		max = 1024
	}
	return &Ledger{max: max, entries: make(map[Key]Entry)}
}

// Plan records one dispatch and the followers that may reuse its result. It
// returns false when the entry was not stored, which must never block the
// dispatch itself.
func (l *Ledger) Plan(key Key, identity string, followers []uint, expires time.Time) bool {
	if key.Client == "" || len(followers) == 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.entries[key]; !exists && len(l.entries) >= l.max {
		l.evictSoonestLocked()
	}
	followersCopy := make([]uint, len(followers))
	copy(followersCopy, followers)
	l.entries[key] = Entry{Identity: identity, Followers: followersCopy, Expires: expires}
	return true
}

// Consume takes the entry for one result and removes it, so a duplicate result
// finds nothing. An expired entry is dropped rather than reused.
func (l *Ledger) Consume(key Key, now time.Time) (Entry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		return Entry{}, false
	}
	delete(l.entries, key)
	if !entry.Expires.After(now) {
		return Entry{}, false
	}
	return entry, true
}

// Sweep drops expired entries and reports how many it removed.
func (l *Ledger) Sweep(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	removed := 0
	for key, entry := range l.entries {
		if !entry.Expires.After(now) {
			delete(l.entries, key)
			removed++
		}
	}
	return removed
}

// Len reports how many entries are held.
func (l *Ledger) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// evictSoonestLocked drops the entry that expires first, keeping the ledger
// bounded without a timer.
func (l *Ledger) evictSoonestLocked() {
	var soonest Key
	var soonestAt time.Time
	first := true
	for key, entry := range l.entries {
		if first || entry.Expires.Before(soonestAt) {
			soonest, soonestAt, first = key, entry.Expires, false
		}
	}
	if !first {
		delete(l.entries, soonest)
	}
}
