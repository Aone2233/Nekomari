package cmd

import (
	"testing"

	pkg_flags "github.com/Aone2233/nekomari/agent/cmd/flags"
)

func TestApplyMemoryCeiling(t *testing.T) {
	t.Setenv(goGCEnvKey, "")
	var got []int64
	original := setMemoryLimit
	setMemoryLimit = func(limit int64) int64 {
		got = append(got, limit)
		return 0
	}
	defer func() { setMemoryLimit = original }()
	var percents []int
	originalPercent := setGCPercent
	setGCPercent = func(percent int) int {
		percents = append(percents, percent)
		return 100
	}
	defer func() { setGCPercent = originalPercent }()

	if err := applyMemoryCeiling("lean", 0); err != nil {
		t.Fatalf("lean: %v", err)
	}
	if err := applyMemoryCeiling("guard", 0); err != nil {
		t.Fatalf("guard: %v", err)
	}
	if err := applyMemoryCeiling("small", 0); err != nil {
		t.Fatalf("small: %v", err)
	}
	if err := applyMemoryCeiling("off", 0); err != nil {
		t.Fatalf("off: %v", err)
	}
	if err := applyMemoryCeiling("small", 24); err != nil {
		t.Fatalf("explicit: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("expected four calls (off must not call), got %d: %v", len(got), got)
	}
	want := []int64{32 << 20, 64 << 20, 8 << 20, 24 << 20}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d: got %d, want %d", i, got[i], want[i])
		}
	}
	// Only lean narrows the GC target; the profiles that leave it alone must not
	// touch it, or "guard" would silently stop meaning what it documents.
	wantPercent := pkg_flags.MemoryGCPercent("lean")
	if len(percents) != 1 || percents[0] != wantPercent {
		t.Fatalf("SetGCPercent calls = %v, want just [%d] from lean", percents, wantPercent)
	}
}

// TestApplyMemoryCeilingRespectsAnExplicitGOGC: the operator's GOGC wins.
func TestApplyMemoryCeilingRespectsAnExplicitGOGC(t *testing.T) {
	t.Setenv(goGCEnvKey, "80")
	original := setMemoryLimit
	setMemoryLimit = func(limit int64) int64 { return 0 }
	defer func() { setMemoryLimit = original }()
	called := false
	originalPercent := setGCPercent
	setGCPercent = func(percent int) int {
		called = true
		return 100
	}
	defer func() { setGCPercent = originalPercent }()

	if err := applyMemoryCeiling("lean", 0); err != nil {
		t.Fatalf("lean: %v", err)
	}
	if called {
		t.Fatal("SetGCPercent was called even though GOGC is set")
	}
}

func TestApplyMemoryCeilingRejectsUnknownProfile(t *testing.T) {
	called := false
	original := setMemoryLimit
	setMemoryLimit = func(limit int64) int64 { called = true; return 0 }
	defer func() { setMemoryLimit = original }()
	if err := applyMemoryCeiling("tiny", 0); err == nil {
		t.Fatal("expected an error for an unknown profile")
	}
	if called {
		t.Fatal("limit must not be applied when the profile is invalid")
	}
}
