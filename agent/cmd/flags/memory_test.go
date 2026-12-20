package flags_pkg

import "testing"

func TestMemoryCeilingBytes(t *testing.T) {
	cases := []struct {
		profile  string
		explicit int
		wantMiB  int64
		wantRule string
	}{
		{"", 0, 32, "lean"},
		{"lean", 0, 32, "lean"},
		{"guard", 0, 64, "guard"},
		{"small", 0, 8, "small"},
		{"off", 0, 0, "off"},
		{"small", 24, 24, "explicit"},
		{"off", 16, 16, "explicit"},
	}
	for _, c := range cases {
		got, rule, err := MemoryCeilingBytes(c.profile, c.explicit)
		if err != nil {
			t.Fatalf("profile %q explicit %d: unexpected error: %v", c.profile, c.explicit, err)
		}
		if got != c.wantMiB<<20 {
			t.Fatalf("profile %q explicit %d: got %d bytes, want %d MiB", c.profile, c.explicit, got, c.wantMiB)
		}
		if rule != c.wantRule {
			t.Fatalf("profile %q explicit %d: got rule %q, want %q", c.profile, c.explicit, rule, c.wantRule)
		}
	}
}

// TestMemoryGCPercent pins which profiles narrow the GC target: only lean does,
// and an unset profile has to follow lean because that is the shipped default.
func TestMemoryGCPercent(t *testing.T) {
	cases := map[string]int{"": leanGCPercent, "lean": leanGCPercent, "guard": 0, "small": 0, "off": 0}
	for profile, want := range cases {
		if got := MemoryGCPercent(profile); got != want {
			t.Fatalf("profile %q: got %d, want %d", profile, got, want)
		}
	}
}

func TestMemoryCeilingBytesRejectsInvalid(t *testing.T) {
	if _, _, err := MemoryCeilingBytes("tiny", 0); err == nil {
		t.Fatal("expected an error for an unknown profile")
	}
	if _, _, err := MemoryCeilingBytes("guard", -1); err == nil {
		t.Fatal("expected an error for a negative ceiling")
	}
}
