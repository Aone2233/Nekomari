package apikeys

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

func TestNormalizeCIDRs(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty means any", nil, nil},
		{"blank entries are ignored", []string{"", "  "}, nil},
		{"bare v4 becomes /32", []string{"1.2.3.4"}, []string{"1.2.3.4/32"}},
		{"bare v6 becomes /128", []string{"2001:db8::1"}, []string{"2001:db8::1/128"}},
		{"prefix is masked", []string{"10.1.2.3/8"}, []string{"10.0.0.0/8"}},
		{"v4-in-v6 is stored as v4", []string{"::ffff:1.2.3.0/120"}, []string{"1.2.3.0/24"}},
		{"duplicates collapse", []string{"1.2.3.4", "1.2.3.4/32"}, []string{"1.2.3.4/32"}},
		{"order is preserved", []string{"10.0.0.0/8", "1.2.3.4"}, []string{"10.0.0.0/8", "1.2.3.4/32"}},
	}
	for _, c := range cases {
		got, err := NormalizeCIDRs(c.in)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

func TestNormalizeCIDRsRejects(t *testing.T) {
	cases := [][]string{
		{"not-an-address"},
		{"1.2.3.4/33"},
		{"1.2.3.0/24/8"},
		{"1.2.3.4 " + "x"}, // nonsense after trimming
	}
	for _, in := range cases {
		if _, err := NormalizeCIDRs(in); !errors.Is(err, ErrCIDRInvalid) {
			t.Errorf("NormalizeCIDRs(%v) = %v, want ErrCIDRInvalid", in, err)
		}
	}
	// The ceiling exists so a key's list cannot become an unbounded puzzle.
	tooMany := make([]string, 0, maxAllowedCIDRs+1)
	for i := 0; i <= maxAllowedCIDRs; i++ {
		tooMany = append(tooMany, fmt.Sprintf("10.0.0.%d/32", i))
	}
	if _, err := NormalizeCIDRs(tooMany); !errors.Is(err, ErrCIDRInvalid) {
		t.Errorf("a list over the ceiling returned %v, want ErrCIDRInvalid", err)
	}
}

func TestAddressAllowed(t *testing.T) {
	list, err := NormalizeCIDRs([]string{"1.2.3.0/24", "2001:db8::/32", "9.9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		remote string
		want   bool
	}{
		{"1.2.3.4", true},
		{"1.2.4.4", false},
		{"1.2.3.4:5678", true},
		{"2001:db8::1", true},
		{"[2001:db8::1]:443", true},
		{"2001:db9::1", false},
		{"9.9.9.9", true},
		{"::ffff:1.2.3.4", true},
		{"", false},
		{"garbage", false},
	}
	for _, c := range cases {
		if got := AddressAllowed(list, c.remote); got != c.want {
			t.Errorf("AddressAllowed(%q) = %v, want %v", c.remote, got, c.want)
		}
	}
	if AddressAllowed(nil, "1.2.3.4") {
		t.Error("an empty list must not allow anything: callers check len() first, and defaulting to true here would silently disable the check")
	}
}

func resetLastUsed(t *testing.T) {
	t.Helper()
	lastUsedMu.Lock()
	lastUsedWritten = map[string]time.Time{}
	lastUsedMu.Unlock()
	t.Cleanup(func() {
		lastUsedMu.Lock()
		lastUsedWritten = map[string]time.Time{}
		lastUsedMu.Unlock()
	})
}

func TestAuthenticateEnforcesAllowedCIDRs(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	resetLastUsed(t)

	key, token, err := Create(ctx, db, "restricted", []string{rpc.ScopeNodesRead}, []string{"1.2.3.0/24"}, 2, "issuer")
	if err != nil {
		t.Fatal(err)
	}
	if len(key.AllowedCIDRs) != 1 || key.AllowedCIDRs[0] != "1.2.3.0/24" {
		t.Fatalf("allowlist was not stored normalized: %v", key.AllowedCIDRs)
	}

	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: "1.2.3.9"}); err != nil {
		t.Fatalf("an address inside the allowlist was refused: %v", err)
	}
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: "5.6.7.8"}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("an address outside the allowlist was accepted: %v", err)
	}
	// Unknown address is "cannot check", not "allowed".
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("an unparsable address was accepted: %v", err)
	}
	// The origin probe must still be able to answer "is this a live key".
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, SkipNetworkCheck: true}); err != nil {
		t.Fatalf("SkipNetworkCheck was ignored: %v", err)
	}
}

func TestAuthenticateWithoutAllowlistAcceptsAnyAddress(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	resetLastUsed(t)
	_, token, err := Create(ctx, db, "unrestricted", []string{rpc.ScopeNodesRead}, nil, 2, "issuer")
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"1.2.3.4", "2001:db8::5", ""} {
		if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: ip}); err != nil {
			t.Errorf("address %q was refused for a key with no allowlist: %v", ip, err)
		}
	}
}

func TestAuthenticateRecordsLastUse(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	resetLastUsed(t)

	previous := lastUsedWriteInterval
	lastUsedWriteInterval = 0
	t.Cleanup(func() { lastUsedWriteInterval = previous })

	key, token, err := Create(ctx, db, "used", []string{rpc.ScopeNodesRead}, nil, 2, "issuer")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: "1.2.3.4"}); err != nil {
		t.Fatal(err)
	}
	var stored models.APIKey
	if err := db.Where("id = ?", key.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.LastUsedAt == nil {
		t.Fatal("a successful authentication did not record last_used_at")
	}
}

func TestAuthenticateThrottlesLastUseWrites(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	resetLastUsed(t)

	previous := lastUsedWriteInterval
	lastUsedWriteInterval = time.Hour
	t.Cleanup(func() { lastUsedWriteInterval = previous })

	key, token, err := Create(ctx, db, "busy", []string{rpc.ScopeNodesRead}, nil, 2, "issuer")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: "1.2.3.4"}); err != nil {
		t.Fatal(err)
	}
	var first models.APIKey
	if err := db.Where("id = ?", key.ID).Take(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first.LastUsedAt == nil {
		t.Fatal("the first use was not recorded")
	}

	// Second call inside the interval must not touch the row again: the in-memory
	// throttle is what keeps a scraping key from writing on every request.
	if _, err := Authenticate(ctx, db, AuthRequest{Authorization: "Bearer " + token, RemoteIP: "1.2.3.4"}); err != nil {
		t.Fatal(err)
	}
	var second models.APIKey
	if err := db.Where("id = ?", key.ID).Take(&second).Error; err != nil {
		t.Fatal(err)
	}
	if !second.LastUsedAt.Equal(*first.LastUsedAt) {
		t.Errorf("last_used_at moved inside the throttle window: %v -> %v", first.LastUsedAt, second.LastUsedAt)
	}
}
