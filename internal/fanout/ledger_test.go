package fanout

import (
	"sync"
	"testing"
	"time"
)

func TestPlanConsumeOncePerRole(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1}
	if !l.Plan(key, "identity-a", []uint{2, 3}, now.Add(time.Minute), 1, "ticket-1") {
		t.Fatal("plan was refused")
	}
	entry, ok := l.Consume(key, "ticket-1", "", now)
	if !ok || len(entry.Followers) != 2 || entry.Identity != "identity-a" {
		t.Fatalf("consume = %+v, %v", entry, ok)
	}
	if _, ok := l.Consume(key, "ticket-1", "", now); ok {
		t.Fatal("the same role must not consume twice")
	}
	if l.Len() != 0 {
		t.Fatalf("a single-role entry should be gone, len=%d", l.Len())
	}
}

// A leader with a reference owes two results; both answer the followers.
func TestTwoRolesShareOneEntry(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 7}
	l.Plan(key, "id", []uint{8}, now.Add(time.Minute), 2, "ticket-1")
	if _, ok := l.Consume(key, "ticket-1", "", now); !ok {
		t.Fatal("the main result should consume the entry")
	}
	if l.Len() != 1 {
		t.Fatal("the entry must survive for the reference result")
	}
	if _, ok := l.Consume(key, "ticket-1", "reference", now); !ok {
		t.Fatal("the reference result should consume the entry")
	}
	if l.Len() != 0 {
		t.Fatalf("both roles arrived, entry should be gone, len=%d", l.Len())
	}
}

func TestConsumeDropsExpired(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1}
	l.Plan(key, "id", []uint{2}, now.Add(30*time.Second), 1, "ticket-1")
	if _, ok := l.Consume(key, "ticket-1", "", now.Add(31*time.Second)); ok {
		t.Fatal("an expired entry must not answer followers")
	}
	if l.Len() != 0 {
		t.Fatalf("expired entry should be removed, len=%d", l.Len())
	}
}

func TestSweepOnlyRemovesExpired(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	l.Plan(Key{Client: "a", Leader: 1}, "i", []uint{2}, now.Add(-time.Second), 1, "")
	l.Plan(Key{Client: "a", Leader: 3}, "i", []uint{4}, now.Add(time.Minute), 1, "")
	if removed := l.Sweep(now); removed != 1 {
		t.Fatalf("sweep removed %d, want 1", removed)
	}
	if l.Len() != 1 {
		t.Fatalf("live entry should survive, len=%d", l.Len())
	}
}

func TestPlanRefusesGarbage(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	if l.Plan(Key{}, "i", []uint{1}, now.Add(time.Minute), 1, "") {
		t.Fatal("an empty client must be refused")
	}
	if l.Plan(Key{Client: "a", Leader: 1}, "i", nil, now.Add(time.Minute), 1, "") {
		t.Fatal("an entry without followers is pointless and must be refused")
	}
}

func TestLedgerStaysBounded(t *testing.T) {
	l := New(3)
	now := time.Unix(1000, 0)
	for i := 0; i < 3; i++ {
		l.Plan(Key{Client: "a", Leader: uint(i + 1)}, "i", []uint{9}, now.Add(time.Duration(i+1)*time.Minute), 1, "")
	}
	l.Plan(Key{Client: "a", Leader: 99}, "i", []uint{9}, now.Add(time.Hour), 1, "")
	if l.Len() != 3 {
		t.Fatalf("len=%d, want the bound 3", l.Len())
	}
	if _, ok := l.Consume(Key{Client: "a", Leader: 1}, "", "", now); ok {
		t.Fatal("the soonest-expiring entry should have been evicted")
	}
	if _, ok := l.Consume(Key{Client: "a", Leader: 99}, "", "", now); !ok {
		t.Fatal("the newest entry should be present")
	}
}

func TestLedgerIsConcurrencySafe(t *testing.T) {
	l := New(64)
	now := time.Unix(1000, 0)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := Key{Client: "a", Leader: uint(i)}
			l.Plan(key, "i", []uint{uint(i + 100)}, now.Add(time.Minute), 2, "t")
			l.Consume(key, "t", "", now)
			l.Consume(key, "t", "reference", now)
			l.Sweep(now)
			l.Len()
		}(i)
	}
	wg.Wait()
}

// G9: a delayed result from the previous cycle must not consume the current
// plan, an old Agent (no ticket echoed) still matches, and re-planning replaces
// the previous ticket instead of leaving an old entry that could revive.
func TestTicketSeparatesDelayedResultsFromTheCurrentCycle(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1}
	if !l.Plan(key, "id", []uint{2}, now.Add(time.Minute), 1, "cycle-2") {
		t.Fatal("plan refused")
	}

	before := Snapshot()
	if _, ok := l.Consume(key, "cycle-1", "", now); ok {
		t.Fatal("a stale ticket must not consume the current entry")
	}
	if l.Len() != 1 {
		t.Fatalf("a rejected ticket must leave the entry in place, len=%d", l.Len())
	}
	if Snapshot()["fanout_dropped_ticket"] <= before["fanout_dropped_ticket"] {
		t.Fatal("a ticket mismatch must be counted")
	}

	// An old Agent echoes no ticket; the legacy match must still work.
	if _, ok := l.Consume(key, "", "", now); !ok {
		t.Fatal("an empty ticket must keep the legacy match")
	}
}

func TestReplanReplacesTheTicket(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1}
	l.Plan(key, "id", []uint{2}, now.Add(time.Minute), 1, "cycle-1")
	l.Plan(key, "id", []uint{2}, now.Add(time.Minute), 1, "cycle-2")
	if _, ok := l.Consume(key, "cycle-1", "", now); ok {
		t.Fatal("the superseded ticket must not match the new plan")
	}
	if _, ok := l.Consume(key, "cycle-2", "", now); !ok {
		t.Fatal("the current ticket must match")
	}
}
