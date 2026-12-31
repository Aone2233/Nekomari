package utils

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// useOwnLedger gives the test a fan-out ledger of its own. A plan stays in the ledger until its cycle
// is over, so in the shared one a second run would find the plan of the first.
func useOwnLedger(t *testing.T) {
	t.Helper()
	previous := fanout.Default
	fanout.Default = fanout.New(64)
	t.Cleanup(func() { fanout.Default = previous })
}

// The 14-task fixture from the audit, at the dispatch seam: 14 tasks describing
// one probe on one node must produce ONE dispatch for that target, i.e. the
// target sees 1/14 of the probes and (N-1)/N of the bytes it used to write.
func TestFanoutFixtureFourteenTasksDispatchOnce(t *testing.T) {
	const n = 14
	tasks := make([]models.PingTask, 0, n)
	followers := make([]uint, 0, n-1)
	for i := 1; i <= n; i++ {
		tasks = append(tasks, models.PingTask{
			Id: uint(i), Type: "icmp", Target: "probe.example.test", Interval: 60,
			Clients: models.StringArray{"node-a"},
		})
		if i > 1 {
			followers = append(followers, uint(i))
		}
	}

	useOwnLedger(t)

	var mu sync.Mutex
	dispatched := make([]uint, 0, n)
	previousDispatch := dispatchProbe
	var leaderTicket string
	dispatchProbe = func(_ string, params v2.PingParams) bool {
		mu.Lock()
		dispatched = append(dispatched, params.TaskID)
		leaderTicket = params.Ticket
		mu.Unlock()
		return true
	}
	t.Cleanup(func() { dispatchProbe = previousDispatch })

	m := new(PingTaskManager)
	skip, tickets := m.planFanout(tasks, 60)
	if len(skip) != len(followers) {
		t.Fatalf("skip set has %d entries, want %d followers", len(skip), len(followers))
	}
	for _, id := range followers {
		if _, ok := skip[fanoutSkipKey("node-a", id)]; !ok {
			t.Fatalf("task %d should be skipped on node-a", id)
		}
	}
	if fanout.Default.Len() != 1 {
		t.Fatalf("ledger holds %d entries, want exactly one plan", fanout.Default.Len())
	}

	// Dispatch the whole group the way the scheduler does.
	addresses := newClientAddressLookup()
	var work sync.WaitGroup
	for i := range tasks {
		task := tasks[i]
		work.Add(1)
		go func() {
			defer work.Done()
			m.executePingTaskTracked(context.Background(), task, addresses, new(atomic.Uint64), nil, skip, tickets)
		}()
	}
	work.Wait()

	if len(dispatched) != 1 {
		t.Fatalf("dispatched %d probes (%v), want exactly one leader", len(dispatched), dispatched)
	}
	if dispatched[0] != 1 {
		t.Fatalf("dispatching task %d, want the leader (lowest id)", dispatched[0])
	}
	if leaderTicket == "" || leaderTicket != tickets[fanoutSkipKey("node-a", 1)] {
		t.Fatalf("leader ticket = %q, want the planned ticket %q", leaderTicket, tickets[fanoutSkipKey("node-a", 1)])
	}
	// Target-side cost: 1 of 14 probes, i.e. (N-1)/N fewer bytes.
	reduction := float64(n-len(dispatched)) / float64(n)
	if got, want := reduction, 13.0/14.0; got != want {
		t.Fatalf("target-side reduction = %.4f, want %.4f", got, want)
	}
}
