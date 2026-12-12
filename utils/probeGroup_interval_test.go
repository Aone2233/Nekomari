package utils

import (
	"testing"

	"github.com/Aone2233/nekomari/database/models"
)

// Tasks that fire on different schedules never share a cycle, so they must
// never share a dispatch even if a caller hands them over together.
func TestPlanProbeGroupsNeverMixesIntervals(t *testing.T) {
	tasks := []models.PingTask{
		{Id: 1, Type: "icmp", Target: "10.0.0.9", Interval: 30, Clients: models.StringArray{"node-a"}},
		{Id: 2, Type: "icmp", Target: "10.0.0.9", Interval: 60, Clients: models.StringArray{"node-a"}},
	}
	if groups := PlanProbeGroups(tasks, []string{"node-a"}); len(groups) != 0 {
		t.Fatalf("tasks with different intervals were merged: %+v", groups)
	}
}

// The probe type is part of the identity: an ICMP and a TCP task that happen to
// name the same host measure different things and must both run.
func TestPlanProbeGroupsSeparatesProbeTypes(t *testing.T) {
	tasks := []models.PingTask{
		{Id: 1, Type: "icmp", Target: "10.0.0.9", Interval: 30, Clients: models.StringArray{"node-a"}},
		{Id: 2, Type: "tcp", Target: "10.0.0.9", Interval: 30, Clients: models.StringArray{"node-a"}},
		{Id: 3, Type: "icmp", Target: "10.0.0.9", Interval: 30, Clients: models.StringArray{"node-a"}},
	}
	groups := PlanProbeGroups(tasks, []string{"node-a"})
	if len(groups) != 1 {
		t.Fatalf("groups = %+v, want exactly the two ICMP tasks", groups)
	}
	if groups[0].Leader != 1 || len(groups[0].Followers) != 1 || groups[0].Followers[0] != 3 {
		t.Fatalf("group = %+v, want leader 1 and follower 3", groups[0])
	}
}
