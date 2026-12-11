package cmd

import "testing"

func TestApplyMemoryCeiling(t *testing.T) {
	var got []int64
	original := setMemoryLimit
	setMemoryLimit = func(limit int64) int64 {
		got = append(got, limit)
		return 0
	}
	defer func() { setMemoryLimit = original }()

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
	if len(got) != 3 {
		t.Fatalf("expected three calls (off must not call), got %d: %v", len(got), got)
	}
	want := []int64{64 << 20, 8 << 20, 24 << 20}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d: got %d, want %d", i, got[i], want[i])
		}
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
