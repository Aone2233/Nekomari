package eventlog

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := t.TempDir() + "/events.db"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Windows refuses to remove the database file while the driver still holds it open, so the
	// TempDir cleanup fails unless the pool is closed first. Same shape as dbcore's role test.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.Event{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func TestRebootedNeedsTwoKnownIdentities(t *testing.T) {
	cases := []struct {
		name     string
		previous string
		current  string
		want     bool
	}{
		{"changed", "aaa", "bbb", true},
		{"same", "aaa", "aaa", false},
		{"first report is not a reboot", "", "bbb", false},
		{"an agent that stopped sending one is not a reboot", "aaa", "", false},
		{"neither side known", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Rebooted(tc.previous, tc.current); got != tc.want {
				t.Fatalf("Rebooted(%q, %q) = %v, want %v", tc.previous, tc.current, got, tc.want)
			}
		})
	}
}

// TestRebootConfirmedRequiresAStableIdentity is the rule that stops a second reporter behind one
// node UUID from writing a reboot per report: an identity two seconds old cannot be a host's boot.
func TestRebootConfirmedRequiresAStableIdentity(t *testing.T) {
	const hold = 2 * time.Minute
	cases := []struct {
		name     string
		previous string
		current  string
		held     time.Duration
		want     bool
	}{
		{"replaced after hours", "aaa", "bbb", 6 * time.Hour, true},
		{"replaced after exactly the hold", "aaa", "bbb", hold, true},
		{"replaced three seconds in (a flap)", "aaa", "bbb", 3 * time.Second, false},
		{"replaced one second short of the hold", "aaa", "bbb", hold - time.Second, false},
		{"same identity", "aaa", "aaa", 6 * time.Hour, false},
		{"no previous identity", "", "bbb", 6 * time.Hour, false},
		{"no current identity", "aaa", "", 6 * time.Hour, false},
		{"unknown held, recorded before this column existed", "aaa", "bbb", -1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RebootConfirmed(tc.previous, tc.current, tc.held, hold); got != tc.want {
				t.Fatalf("RebootConfirmed(%q, %q, %s) = %v, want %v", tc.previous, tc.current, tc.held, got, tc.want)
			}
		})
	}
	// An unknown held is the one case that ignores the hold entirely, so it must not depend on it.
	if !RebootConfirmed("aaa", "bbb", -1, 0) {
		t.Fatal("an unknown duration with no hold must still be confirmed")
	}
}

func TestIPChangesIgnoresMissingFamilies(t *testing.T) {
	cases := []struct {
		name     string
		previous Link
		current  Link
		want     map[string][2]string
	}{
		{
			name:     "both families changed",
			previous: Link{IPv4: "1.1.1.1", IPv6: "::1"},
			current:  Link{IPv4: "2.2.2.2", IPv6: "::2"},
			want:     map[string][2]string{"ipv4": {"1.1.1.1", "2.2.2.2"}, "ipv6": {"::1", "::2"}},
		},
		{
			name:     "a failed probe is not a change",
			previous: Link{IPv4: "1.1.1.1", IPv6: "::1"},
			current:  Link{IPv4: "", IPv6: "::1"},
			want:     map[string][2]string{},
		},
		{
			name:     "no stored address means nothing to compare",
			previous: Link{},
			current:  Link{IPv4: "2.2.2.2"},
			want:     map[string][2]string{},
		},
		{
			name:     "unchanged address is not an event",
			previous: Link{IPv4: "1.1.1.1"},
			current:  Link{IPv4: "1.1.1.1"},
			want:     map[string][2]string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IPChanges(tc.previous, tc.current)
			if len(got) != len(tc.want) {
				t.Fatalf("IPChanges = %v, want %v", got, tc.want)
			}
			for family, pair := range tc.want {
				if got[family] != pair {
					t.Fatalf("IPChanges[%s] = %v, want %v", family, got[family], pair)
				}
			}
		})
	}
}

func TestRecordWritesAnInstantEventThatListReturns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 23, 4, 5, 6, 0, time.UTC)

	if err := Record(ctx, db, "node-a", KindReboot, at, map[string]string{"boot_id_hash": "0123456789abcdef"}); err != nil {
		t.Fatalf("Record: %v", err)
	}

	events, total, err := List(ctx, db, Filter{Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(events) != 1 {
		t.Fatalf("List returned total=%d events=%d, want 1 and 1", total, len(events))
	}
	event := events[0]
	if event.Kind != KindReboot || event.ClientUUID != "node-a" {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.EndedAt == nil || !event.EndedAt.Equal(at) {
		t.Fatalf("an instant event must end when it starts, got %v want %v", event.EndedAt, at)
	}
	if event.Detail != `{"boot_id_hash":"0123456789abcdef"}` {
		t.Fatalf("detail = %q", event.Detail)
	}
}

func TestRecordNeedsAnIdentityAndATimestamp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := Record(ctx, db, "", KindReboot, time.Now(), nil); err == nil {
		t.Fatal("expected an error for a missing client")
	}
	if err := Record(ctx, db, "node-a", "", time.Now(), nil); err == nil {
		t.Fatal("expected an error for a missing kind")
	}
	if err := Record(ctx, db, "node-a", KindReboot, time.Time{}, nil); err == nil {
		t.Fatal("expected an error for a missing timestamp")
	}
}

func TestPruneDropsAgedRowsAndKeepsOpenOnes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

	old := now.Add(-Retention - time.Hour)
	recent := now.Add(-time.Hour)
	if err := Record(ctx, db, "node-old", KindReboot, old, nil); err != nil {
		t.Fatalf("Record old: %v", err)
	}
	if err := Record(ctx, db, "node-new", KindReboot, recent, nil); err != nil {
		t.Fatalf("Record recent: %v", err)
	}
	// An interval that has not closed keeps its start even when the start is old: it has not
	// finished happening, so it cannot be aged out by started_at.
	open := models.Event{ClientUUID: "node-open", Kind: KindIPChange, StartedAt: old}
	if err := db.WithContext(ctx).Create(&open).Error; err != nil {
		t.Fatalf("create open event: %v", err)
	}

	deleted, err := Prune(ctx, db, now)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("Prune deleted %d rows, want 1", deleted)
	}

	events, total, err := List(ctx, db, Filter{Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 {
		t.Fatalf("after prune total = %d, want 2 (recent + open)", total)
	}
	kinds := map[string]bool{}
	for _, e := range events {
		kinds[e.ClientUUID] = true
	}
	if !kinds["node-new"] || !kinds["node-open"] || kinds["node-old"] {
		t.Fatalf("wrong survivors: %+v", kinds)
	}
}

func TestListFiltersByNodeAndKind(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	for _, e := range []struct{ uuid, kind string }{
		{"node-a", KindReboot},
		{"node-a", KindIPChange},
		{"node-b", KindReboot},
	} {
		if err := Record(ctx, db, e.uuid, e.kind, at, nil); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	_, total, err := List(ctx, db, Filter{ClientUUID: "node-a", Limit: 10})
	if err != nil || total != 2 {
		t.Fatalf("by node: total=%d err=%v", total, err)
	}
	_, total, err = List(ctx, db, Filter{Kind: KindReboot, Limit: 10})
	if err != nil || total != 2 {
		t.Fatalf("by kind: total=%d err=%v", total, err)
	}
	_, total, err = List(ctx, db, Filter{Kind: KindReboot, Since: at.Add(time.Hour), Limit: 10})
	if err != nil || total != 0 {
		t.Fatalf("since: total=%d err=%v", total, err)
	}
}
