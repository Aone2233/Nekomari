package fanout

import (
	"sync"
	"testing"
	"time"
)

func TestPlanConsumeOnce(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1, Nonce: "ticket-1"}
	if !l.Plan(key, "identity-a", []uint{2, 3}, now.Add(time.Minute)) {
		t.Fatal("plan was refused")
	}
	entry, ok := l.Consume(key, now)
	if !ok || len(entry.Followers) != 2 || entry.Identity != "identity-a" {
		t.Fatalf("consume = %+v, %v", entry, ok)
	}
	if _, ok := l.Consume(key, now); ok {
		t.Fatal("a second result must not consume the same entry")
	}
}

func TestConsumeDropsExpired(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	key := Key{Client: "node-a", Leader: 1, Nonce: "t"}
	l.Plan(key, "id", []uint{2}, now.Add(30*time.Second))
	if _, ok := l.Consume(key, now.Add(31*time.Second)); ok {
		t.Fatal("an expired entry must not answer followers")
	}
	if l.Len() != 0 {
		t.Fatalf("expired entry should be removed, len=%d", l.Len())
	}
}

func TestSweepOnlyRemovesExpired(t *testing.T) {
	l := New(8)
	now := time.Unix(1000, 0)
	l.Plan(Key{Client: "a", Leader: 1, Nonce: "1"}, "i", []uint{2}, now.Add(-time.Second))
	l.Plan(Key{Client: "a", Leader: 3, Nonce: "2"}, "i", []uint{4}, now.Add(time.Minute))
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
	if l.Plan(Key{}, "i", []uint{1}, now.Add(time.Minute)) {
		t.Fatal("an empty client must be refused")
	}
	if l.Plan(Key{Client: "a", Leader: 1}, "i", nil, now.Add(time.Minute)) {
		t.Fatal("an entry without followers is pointless and must be refused")
	}
}

func TestLedgerStaysBounded(t *testing.T) {
	l := New(3)
	now := time.Unix(1000, 0)
	for i := 0; i < 3; i++ {
		l.Plan(Key{Client: "a", Leader: uint(i + 1)}, "i", []uint{9}, now.Add(time.Duration(i+1)*time.Minute))
	}
	// The one expiring soonest goes, not the newest.
	l.Plan(Key{Client: "a", Leader: 99}, "i", []uint{9}, now.Add(time.Hour))
	if l.Len() != 3 {
		t.Fatalf("len=%d, want the bound 3", l.Len())
	}
	if _, ok := l.Consume(Key{Client: "a", Leader: 1}, now); ok {
		t.Fatal("the soonest-expiring entry should have been evicted")
	}
	if _, ok := l.Consume(Key{Client: "a", Leader: 99}, now); !ok {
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
			l.Plan(key, "i", []uint{uint(i + 100)}, now.Add(time.Minute))
			l.Consume(key, now)
			l.Sweep(now)
			l.Len()
		}(i)
	}
	wg.Wait()
}
