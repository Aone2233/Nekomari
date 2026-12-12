package client

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"github.com/Aone2233/nekomari/utils"
)

// The other half of the 14-task fixture: one leader result must leave every one
// of the 14 tasks with exactly one point this cycle. That is the assertion a
// byte-count alone cannot make -- a panel that stopped writing followers would
// look cheaper and be wrong.
func TestFanoutFixtureFourteenTasksEveryTaskGetsAPoint(t *testing.T) {
	const n = 14
	rows := make([]models.PingTask, 0, n)
	followers := make([]uint, 0, n-1)
	for i := 1; i <= n; i++ {
		rows = append(rows, fanoutTask(uint(i), "probe.example.test", "node-a"))
		if i > 1 {
			followers = append(followers, uint(i))
		}
	}
	identity, ok := utils.ProbeIdentityOf(rows[0])
	if !ok {
		t.Fatal("the fixture tasks must be mergeable")
	}

	ledger := fanout.New(64)
	key := fanout.Key{Client: "node-a", Leader: 1}
	if !ledger.Plan(key, identity.Key(), followers, time.Now().Add(time.Minute), 1) {
		t.Fatal("the fixture plan should be accepted")
	}

	points := make(map[uint]int, n)
	// The leader's own record is written by the caller (report_v2) before the fan-out.
	points[1]++
	deps := followerDeps{
		load:   func(context.Context, []uint) ([]models.PingTask, error) { return rows, nil },
		guard:  func(_ context.Context, _ []uint, fn func() error) error { return fn() },
		locked: func(context.Context, uint) error { return nil },
		write: func(_ context.Context, record models.PingRecord) error {
			points[record.TaskId]++
			return nil
		},
	}

	params := v2.PingResultParams{TaskID: 1, PingType: "icmp", Value: 42}
	written := fanoutPingFollowersWith(context.Background(), "node-a", params, deps, ledger)
	if written != n-1 {
		t.Fatalf("wrote %d follower records, want %d", written, n-1)
	}
	if len(points) != n {
		t.Fatalf("%d tasks have a point, want all %d", len(points), n)
	}
	for id := uint(1); id <= n; id++ {
		if points[id] != 1 {
			t.Fatalf("task %d has %d points this cycle, want exactly 1", id, points[id])
		}
	}

	// The same result arriving twice (an Agent retry) must not duplicate points.
	if again := fanoutPingFollowersWith(context.Background(), "node-a", params, deps, ledger); again != 0 {
		t.Fatalf("a duplicate result wrote %d follower records, want 0", again)
	}
}
