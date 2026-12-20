package update

import "testing"

// A stable agent scans the available releases, even if GitHub's Latest
// label still points to an older release. An explicit rollback is separate.
func TestUnpinnedStableTrackOnlyMovesForward(t *testing.T) {
	const asset = "komari-agent-linux-amd64"
	current, err := parseVersion("1.8.22")
	if err != nil {
		t.Fatal(err)
	}
	releases := []githubRelease{
		release("v1.8.2", false, false, asset, "SHA256SUMS.txt"),
		release("v1.8.22", false, false, asset, "SHA256SUMS.txt"),
		release("v1.8.23", false, false, "manual-"+asset, "SHA256SUMS.txt"),
	}
	if got, ok := selectStableRelease(releases, asset, current); ok {
		t.Fatalf("unexpected automatic update to %s", got.TagName)
	}
	if got, ok := findReleaseByTag(releases, "1.8.2", asset); !ok || got.TagName != "v1.8.2" {
		t.Fatal("explicit rollback lost")
	}
	releases = append(releases, release("v1.8.24", false, false, asset, "SHA256SUMS.txt"))
	if got, ok := selectStableRelease(releases, asset, current); !ok || got.TagName != "v1.8.24" {
		t.Fatal("newer stable asset missed")
	}
}

func TestReleaseTrackingRespectsKnownPins(t *testing.T) {
	if isContainerAgent() {
		t.Skip("container agents follow the image")
	}
	oldRepo, oldCurrent := Repo, CurrentVersion
	oldTarget, _ := requested.Load().(string)
	t.Cleanup(func() { Repo, CurrentVersion = oldRepo, oldCurrent; SetRequestedVersion(oldTarget) })
	// This sentinel fails locally before any GitHub request if tracking runs.
	Repo, CurrentVersion = "invalid-slug", "1.8.22"
	SetRequestedVersion("")
	t.Setenv("AGENT_TARGET_VERSION", "")
	if err := CheckAndUpdate(); err == nil {
		t.Fatal("unpinned startup did not attempt release tracking")
	}
	for _, pin := range []string{"v1.8.22", "1.8.21", "1.8.23"} {
		t.Setenv("AGENT_TARGET_VERSION", pin)
		if err := CheckAndUpdate(); err != nil {
			t.Errorf("startup ignored %q: %v", pin, err)
		}
	}
	t.Setenv("AGENT_TARGET_VERSION", "")
	SetRequestedVersion("1.8.23")
	if err := CheckAndUpdate(); err != nil {
		t.Errorf("tracking ignored panel pin: %v", err)
	}
	SetRequestedVersion("")
	if err := CheckAndUpdate(); err == nil {
		t.Error("clearing the pin did not restore tracking")
	}
	if err := CheckAndUpdateTo(" v1.8.22 "); err != nil {
		t.Errorf("already installed version went through lookup: %v", err)
	}
}
