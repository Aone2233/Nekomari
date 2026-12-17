package fanout

import (
	"sync/atomic"
	"time"
)

// Counters for the canary: a fan-out that silently stops writing followers
// would look exactly like a healthy panel until somebody misses a data point.
type Counters struct {
	Dispatched      atomic.Int64
	Written         atomic.Int64
	DroppedIdentity atomic.Int64
	DroppedMember   atomic.Int64
	DroppedReserved atomic.Int64
	DroppedTicket   atomic.Int64
	Expired         atomic.Int64
}

// Default is the process-wide ledger. Panel hooks and the result path share it.
var (
	Default  = New(4096)
	counters = &Counters{}
)

// Snapshot returns the counters as plain numbers, for a log line.
func Snapshot() map[string]int64 {
	return map[string]int64{
		"fanout_dispatched":         counters.Dispatched.Load(),
		"fanout_written":            counters.Written.Load(),
		"fanout_dropped_identity":   counters.DroppedIdentity.Load(),
		"fanout_dropped_membership": counters.DroppedMember.Load(),
		"fanout_dropped_reserved":   counters.DroppedReserved.Load(),
		"fanout_dropped_ticket":     counters.DroppedTicket.Load(),
		"fanout_expired":            counters.Expired.Load(),
	}
}

// AddDispatched records one planned fan-out.
func AddDispatched() { counters.Dispatched.Add(1) }

// AddWritten records one follower record written from a leader's result.
func AddWritten() { counters.Written.Add(1) }

// AddDroppedIdentity records a follower dropped because its definition changed.
func AddDroppedIdentity() { counters.DroppedIdentity.Add(1) }

// AddDroppedMembership records a follower dropped because the node no longer
// applies to it.
func AddDroppedMembership() { counters.DroppedMember.Add(1) }

// AddDroppedReserved records a follower skipped because it is being edited.
func AddDroppedReserved() { counters.DroppedReserved.Add(1) }

// AddDroppedTicket records a result whose ticket did not match the planned
// cycle, e.g. a genuinely delayed result arriving after the next dispatch.
func AddDroppedTicket() { counters.DroppedTicket.Add(1) }

// AddExpired records entries swept past their expiry.
func AddExpired(n int) { counters.Expired.Add(int64(n)) }

// Logf is the caller's logging hook; kept here so the package has no logger
// dependency and the tests can swap it.
var Logf = func(format string, args ...any) {}

// LogSnapshot logs the counters at most once per interval.
var lastLog time.Time

// LogCounters writes one line when interval has passed since the last one.
func LogCounters(now time.Time, interval time.Duration) {
	if !lastLog.IsZero() && now.Sub(lastLog) < interval {
		return
	}
	lastLog = now
	s := Snapshot()
	Logf("fanout counters: dispatched=%d written=%d dropped_identity=%d dropped_membership=%d dropped_reserved=%d dropped_ticket=%d expired=%d",
		s["fanout_dispatched"], s["fanout_written"], s["fanout_dropped_identity"],
		s["fanout_dropped_membership"], s["fanout_dropped_reserved"], s["fanout_dropped_ticket"], s["fanout_expired"])
}
