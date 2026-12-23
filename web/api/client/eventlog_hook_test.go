package client

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/eventlog"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openEventTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/panel.db"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.Client{}, &models.Event{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := db.Create(&models.Client{UUID: "node-a", Token: "token-a", IPv4: "1.1.1.1"}).Error; err != nil {
		t.Fatalf("seed client: %v", err)
	}
	return db
}

func countEvents(t *testing.T, db *gorm.DB, kind string) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&models.Event{}).Where("kind = ?", kind).Count(&n).Error; err != nil {
		t.Fatalf("count events: %v", err)
	}
	return n
}

// The first report of a node is not a reboot: there is nothing to compare against. Only the
// transition between two known, different identities is one.
func TestRecordBootEventCountsOnlyRealTransitions(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)
	report := func(hash string) v2.Report {
		return v2.Report{UUID: "node-a", BootIDHash: hash, UpdatedAt: at}
	}

	if err := recordBootEventOn(ctx, db, "node-a", report("aaaaaaaaaaaaaaaa")); err != nil {
		t.Fatalf("first report: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 0 {
		t.Fatalf("the first boot identity is not a reboot, got %d events", got)
	}
	var stored models.Client
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if stored.LastBootIDHash != "aaaaaaaaaaaaaaaa" {
		t.Fatalf("boot identity was not persisted: %q", stored.LastBootIDHash)
	}

	// The same identity again is not an event either, and must not write the column twice.
	if err := recordBootEventOn(ctx, db, "node-a", report("aaaaaaaaaaaaaaaa")); err != nil {
		t.Fatalf("repeat report: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 0 {
		t.Fatalf("a repeated identity is not a reboot, got %d events", got)
	}

	if err := recordBootEventOn(ctx, db, "node-a", report("bbbbbbbbbbbbbbbb")); err != nil {
		t.Fatalf("changed identity: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 1 {
		t.Fatalf("a changed identity must record exactly one reboot, got %d", got)
	}
	var event models.Event
	if err := db.Where("kind = ?", eventlog.KindReboot).Take(&event).Error; err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.ClientUUID != "node-a" || !event.StartedAt.Equal(at) {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.Detail != `{"boot_id_hash":"bbbbbbbbbbbbbbbb","previous_boot_id_hash":"aaaaaaaaaaaaaaaa"}` {
		t.Fatalf("detail = %q", event.Detail)
	}

	// An agent that stops sending an identity is not a reboot, and must not erase what was stored:
	// the next report that carries one has to compare against this node's real previous boot.
	if err := recordBootEventOn(ctx, db, "node-a", report("")); err != nil {
		t.Fatalf("report without identity: %v", err)
	}
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if stored.LastBootIDHash != "bbbbbbbbbbbbbbbb" {
		t.Fatalf("an empty identity overwrote the stored one: %q", stored.LastBootIDHash)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 1 {
		t.Fatalf("an empty identity must not record a reboot, got %d events", got)
	}
}

func TestRecordAddressEventIgnoresFailedProbes(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()

	// A round where the v6 probe failed reports an empty family; only v4 is compared.
	if err := recordAddressEventOn(ctx, db, "node-a", map[string]interface{}{"ipv4": "1.1.1.1"}); err != nil {
		t.Fatalf("same address: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindIPChange); got != 0 {
		t.Fatalf("an unchanged address is not an event, got %d", got)
	}

	if err := recordAddressEventOn(ctx, db, "node-a", map[string]interface{}{"ipv4": "2.2.2.2"}); err != nil {
		t.Fatalf("changed address: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindIPChange); got != 1 {
		t.Fatalf("a changed address must record one event, got %d", got)
	}
	var event models.Event
	if err := db.Where("kind = ?", eventlog.KindIPChange).Take(&event).Error; err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.Detail != `{"ipv4":["1.1.1.1","2.2.2.2"]}` {
		t.Fatalf("detail = %q", event.Detail)
	}

	// An unknown node registers before it reports: nothing to compare, and no row invented.
	if err := recordAddressEventOn(ctx, db, "node-unknown", map[string]interface{}{"ipv4": "9.9.9.9"}); err != nil {
		t.Fatalf("unknown node: %v", err)
	}
	if got := countEvents(t, db, eventlog.KindIPChange); got != 1 {
		t.Fatalf("an unknown node must not record an event, got %d", got)
	}
}
