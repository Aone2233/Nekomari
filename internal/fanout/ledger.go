// Package fanout keeps the memory-only ledger that lets one probe result answer
// several tasks describing the same probe on the same node.
//
// The panel dispatches one probe per task, so two tasks pointing at one target
// from one node measure it twice in a cycle. The grouping half
// (utils/probeGroup.go) decides which tasks are the same probe; this ledger
// records, per dispatch, which followers may reuse the leader's result.
//
// One dispatch can produce two results for the same leader: the main target and,
// when the task has a Reference, the role="reference" point. The entry is
// therefore consumed once per role and dropped when the roles the leader owes
// have arrived (or when it expires).
package fanout

import (
	"sync"
	"time"
)

// Key identifies one dispatch: the node and the leader task. The per-delivery
// ticket lives on the Entry rather than in the map key so the newest plan for a
// leader always replaces the previous one: a delayed result then fails the
// ticket check instead of reviving an old plan or consuming the new one.
type Key struct {
	Client string
	Leader uint
}

// Entry is one planned cycle: the leader measures, the followers reuse that
// measurement when their definition has not changed since the dispatch.
type Entry struct {
	Identity  string
	Followers []uint
	Expires   time.Time
	Ticket    string          // panel-generated correlation token; empty means pre-ticket plan
	Pending   int             // results the leader still owes (1, or 2 with a reference)
	Seen      map[string]bool // roles already answered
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

// Plan records one dispatch. pending is how many results the leader will send:
// one, or two when the task also probes a reference. It returns false when the
// entry was not stored, which must never block the dispatch.
func (l *Ledger) Plan(key Key, identity string, followers []uint, expires time.Time, pending int, ticket string) bool {
	if key.Client == "" || len(followers) == 0 {
		return false
	}
	if pending <= 0 {
		pending = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.entries[key]; !exists && len(l.entries) >= l.max {
		l.evictSoonestLocked()
	}
	followersCopy := make([]uint, len(followers))
	copy(followersCopy, followers)
	l.entries[key] = Entry{
		Identity:  identity,
		Followers: followersCopy,
		Expires:   expires,
		Ticket:    ticket,
		Pending:   pending,
		Seen:      make(map[string]bool, pending),
	}
	return true
}

// Consume takes the entry for one result of the given role. The same role never
// consumes twice (so an Agent retry writes only the leader), and the entry goes
// away once the leader owes nothing more.
//
// A non-empty ticket must match the planned entry when both are non-empty: a
// result from a previous cycle or another dispatch is refused without touching
// the current entry, so it cannot write stale follower points. An empty ticket
// keeps the pre-ticket behaviour for old Agents that do not echo the field.
func (l *Ledger) Consume(key Key, ticket, role string, now time.Time) (Entry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		return Entry{}, false
	}
	if !entry.Expires.After(now) {
		delete(l.entries, key)
		return Entry{}, false
	}
	if ticket != "" && entry.Ticket != "" && ticket != entry.Ticket {
		AddDroppedTicket()
		return Entry{}, false
	}
	if entry.Seen[role] {
		return Entry{}, false
	}
	entry.Seen[role] = true
	if len(entry.Seen) >= entry.Pending {
		delete(l.entries, key)
	} else {
		l.entries[key] = entry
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
