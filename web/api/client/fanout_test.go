package client

import (
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
	"github.com/Aone2233/nekomari/utils"
)

func fanoutTask(id uint, target string, clients ...string) models.PingTask {
	return models.PingTask{Id: id, Type: "icmp", Target: target, Interval: 60, Clients: models.StringArray(clients)}
}

// A follower keeps its point only when it still describes the same probe and
// still applies to the node; every other case must drop, not guess.
func TestFollowerTargetsFiltersChangedAndGone(t *testing.T) {
	leader := fanoutTask(1, "1.1.1.1", "node-a")
	identity, ok := utils.ProbeIdentityOf(leader)
	if !ok {
		t.Fatal("the fixture task must be mergeable")
	}
	entry := fanout.Entry{Identity: identity.Key(), Followers: []uint{2, 3, 4, 5}}
	byID := map[uint]models.PingTask{
		2: fanoutTask(2, "1.1.1.1", "node-a"), // same probe, same node
		3: fanoutTask(3, "9.9.9.9", "node-a"), // edited since dispatch
		4: fanoutTask(4, "1.1.1.1", "node-b"), // node no longer applies
		// 5 is absent: deleted since dispatch
	}
	got := followerTargets(entry, byID, "node-a")
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("writable = %v, want only task 2", got)
	}
	before := fanout.Snapshot()
	_ = followerTargets(entry, map[uint]models.PingTask{
		2: fanoutTask(2, "1.1.1.1", "node-a"),
		3: fanoutTask(3, "9.9.9.9", "node-a"),
	}, "node-a")
	after := fanout.Snapshot()
	if after["fanout_dropped_identity"] <= before["fanout_dropped_identity"] {
		t.Fatal("an identity change must be counted")
	}
	if after["fanout_dropped_membership"] <= before["fanout_dropped_membership"] {
		t.Fatal("a deleted follower must be counted")
	}
}
