package utils

import (
	"reflect"
	"testing"

	"github.com/Aone2233/nekomari/database/models"
)

func baseTask(id uint) models.PingTask {
	return models.PingTask{
		Id: id, Type: "http", Target: "target.example:443", Interval: 60,
		Clients: models.StringArray{"node-a", "node-b"},
	}
}

func TestProbeIdentityOfIsParameterSensitive(t *testing.T) {
	base, ok := ProbeIdentityOf(baseTask(1))
	if !ok {
		t.Fatal("a plain http task must be mergeable")
	}
	same := baseTask(2)
	other, ok := ProbeIdentityOf(same)
	if !ok || other.Key() != base.Key() {
		t.Fatalf("identical tasks must share an identity: %q vs %q", base.Key(), other.Key())
	}

	mutations := map[string]func(*models.PingTask){
		"type":            func(task *models.PingTask) { task.Type = "tcp" },
		"target":          func(task *models.PingTask) { task.Target = "other.example:443" },
		"reference":       func(task *models.PingTask) { task.Reference = "gw.example" },
		"attempts":        func(task *models.PingTask) { task.ProbeAttempts = 3 },
		"spacing":         func(task *models.PingTask) { task.ProbeSpacingMS = 500 },
		"timeout":         func(task *models.PingTask) { task.ProbeTimeoutMS = 900 },
		"http mode":       func(task *models.PingTask) { task.HTTPMode = "status_aware" },
		"expected status": func(task *models.PingTask) { task.HTTPExpectedStatus = "200" },
		"probe method":    func(task *models.PingTask) { task.HTTPProbeMethod = "head" },
		"ip preference":   func(task *models.PingTask) { task.IPVersionPreference = "6" },
	}
	for name, mutate := range mutations {
		task := baseTask(3)
		mutate(&task)
		got, ok := ProbeIdentityOf(task)
		if !ok {
			t.Fatalf("%s: denied as mergeable", name)
		}
		if got.Key() == base.Key() {
			t.Fatalf("%s: a different probe produced the same identity", name)
		}
	}
}

func TestProbeIdentityOfRejectsPinnedAndUnknown(t *testing.T) {
	pinned := baseTask(1)
	pinned.TargetFamily = "ipv4"
	if _, ok := ProbeIdentityOf(pinned); ok {
		t.Fatal("family-pinned tasks must never be merged")
	}
	unknownType := baseTask(1)
	unknownType.Type = "quic"
	if _, ok := ProbeIdentityOf(unknownType); ok {
		t.Fatal("an unknown probe type must not be merged")
	}
	noTarget := baseTask(1)
	noTarget.Target = ""
	if _, ok := ProbeIdentityOf(noTarget); ok {
		t.Fatal("a task without a target must not be merged")
	}
	noInterval := baseTask(1)
	noInterval.Interval = 0
	if _, ok := ProbeIdentityOf(noInterval); ok {
		t.Fatal("a paused task must not be merged")
	}
}

func TestPlanProbeGroupsMergesSameProbePerClient(t *testing.T) {
	tasks := []models.PingTask{baseTask(3), baseTask(1), baseTask(2)}
	groups := PlanProbeGroups(tasks, []string{"node-a", "node-b"})
	want := []ProbeGroup{
		{Client: "node-a", Leader: 1, Followers: []uint{2, 3}},
		{Client: "node-b", Leader: 1, Followers: []uint{2, 3}},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("groups = %+v, want %+v", groups, want)
	}
	if got := FollowerCount(groups); got != 4 {
		t.Fatalf("FollowerCount = %d, want 4", got)
	}
}

func TestPlanProbeGroupsKeepsDifferentProbesApart(t *testing.T) {
	head := baseTask(1)
	head.HTTPProbeMethod = "head"
	get := baseTask(2)
	reference := baseTask(3)
	reference.Reference = "gateway.example"
	groups := PlanProbeGroups([]models.PingTask{head, get, reference}, []string{"node-a"})
	if len(groups) != 0 {
		t.Fatalf("different probe parameters must not merge: %+v", groups)
	}
}

func TestPlanProbeGroupsRespectsClientMembership(t *testing.T) {
	both := baseTask(1)
	onlyA := baseTask(2)
	onlyA.Clients = models.StringArray{"node-a"}
	groups := PlanProbeGroups([]models.PingTask{both, onlyA}, []string{"node-a", "node-b"})
	want := []ProbeGroup{{Client: "node-a", Leader: 1, Followers: []uint{2}}}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("groups = %+v, want %+v", groups, want)
	}
}

// default_on (all_clients) decides which nodes are ADDED to a task when they
// join; membership at dispatch is the stored client list (PingTask.
// AppliesToClient only reads Clients). The plan must follow that, or it would
// merge probes for a node the task is not actually dispatched to.
func TestPlanProbeGroupsFollowsStoredClientList(t *testing.T) {
	everywhere := baseTask(1)
	everywhere.DefaultOn = true
	everywhere.Clients = nil
	named := baseTask(2)
	named.Clients = models.StringArray{"node-c"}
	if groups := PlanProbeGroups([]models.PingTask{everywhere, named}, []string{"node-c"}); len(groups) != 0 {
		t.Fatalf("a task with no stored client must cover nobody: %+v", groups)
	}

	// After the join-time append the same node is in both lists, so they merge.
	everywhere.Clients = models.StringArray{"node-c"}
	groups := PlanProbeGroups([]models.PingTask{everywhere, named}, []string{"node-c"})
	want := []ProbeGroup{{Client: "node-c", Leader: 1, Followers: []uint{2}}}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("groups = %+v, want %+v", groups, want)
	}
}

func TestPlanProbeGroupsIgnoresPinnedAndSingletons(t *testing.T) {
	pinnedA, pinnedB := baseTask(1), baseTask(2)
	pinnedA.TargetFamily, pinnedB.TargetFamily = "ipv4", "ipv4"
	single := baseTask(3)
	single.Clients = models.StringArray{"node-z"}
	groups := PlanProbeGroups([]models.PingTask{pinnedA, pinnedB, single}, []string{"node-a", "node-z"})
	if len(groups) != 0 {
		t.Fatalf("pinned tasks and singletons must not group: %+v", groups)
	}
}

func TestProbeGroupPlanIsDeterministic(t *testing.T) {
	tasks := []models.PingTask{baseTask(9), baseTask(4), baseTask(7)}
	first := PlanProbeGroups(tasks, []string{"node-b", "node-a"})
	for i := 0; i < 5; i++ {
		if got := PlanProbeGroups(tasks, []string{"node-a", "node-b"}); !reflect.DeepEqual(got, first) {
			t.Fatalf("plan is not deterministic: %+v vs %+v", got, first)
		}
	}
	if first[0].Client != "node-a" || first[1].Client != "node-b" {
		t.Fatalf("groups are not sorted by client: %+v", first)
	}
}
