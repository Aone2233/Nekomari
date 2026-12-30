package utils

import (
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
)

// Two tasks describing one probe must dispatch once: the leader is planned and
// the follower lands in the skip set for that node.
func TestPlanFanoutSkipsFollowers(t *testing.T) {
	m := new(PingTaskManager)
	tasks := []models.PingTask{
		{Id: 1, Type: "icmp", Target: "1.1.1.1", Interval: 60, Clients: models.StringArray{"node-a"}},
		{Id: 2, Type: "icmp", Target: "1.1.1.1", Interval: 60, Clients: models.StringArray{"node-a"}},
		{Id: 3, Type: "icmp", Target: "8.8.8.8", Interval: 60, Clients: models.StringArray{"node-a"}},
	}
	useOwnLedger(t)
	before := fanout.Default.Len()
	skip, _ := m.planFanout(tasks, 60)
	if len(skip) != 1 {
		t.Fatalf("skip set = %v, want exactly the follower of task 1", skip)
	}
	if _, ok := skip[fanoutSkipKey("node-a", 2)]; !ok {
		t.Fatalf("task 2 on node-a should be skipped, got %v", skip)
	}
	if _, ok := skip[fanoutSkipKey("node-a", 3)]; ok {
		t.Fatal("a different target must not be skipped")
	}
	if fanout.Default.Len() <= before {
		t.Fatal("planFanout must leave one entry in the ledger")
	}
}

// Tasks with different intervals never share a cycle in production; passing
// only one interval's tasks must group only those.
func TestPlanFanoutIgnoresSingletons(t *testing.T) {
	m := new(PingTaskManager)
	skip, _ := m.planFanout([]models.PingTask{
		{Id: 11, Type: "tcp", Target: "example.com:443", Interval: 60, Clients: models.StringArray{"node-a"}},
	}, 60)
	if len(skip) != 0 {
		t.Fatalf("a single task has nothing to skip, got %v", skip)
	}
}
