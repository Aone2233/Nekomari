package client

import (
	"context"
	"sync"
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
	if err := db.AutoMigrate(&models.Client{}, &models.Event{}, &models.TrafficCycle{}); err != nil {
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

func applyTestReport(ctx context.Context, db *gorm.DB, uuid string, report v2.Report) (int64, error) {
	report.UUID = uuid
	var total int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		decision, err := advanceReport(ctx, tx, report)
		if report.BootIDHash != "" {
			total = decision.client.RestartCount
		}
		if err != nil {
			return err
		}
		shadow, err := recordCycleShadow(ctx, tx, decision, report)
		if shadow.Stale {
			return errStaleReport
		}
		return err
	})
	if err == errStaleReport {
		return total, nil
	}
	return total, err
}

// The first report of a node is not a reboot: there is nothing to compare against. Only the
// transition between two known, different identities is one.
func TestRecordBootEventCountsOnlyRealTransitions(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)
	// A reboot needs the identity it replaces to have been stable first, so the change below is
	// ten minutes after the identity it replaces was first seen.
	rebootAt := at.Add(10 * time.Minute)
	report := func(hash string, when time.Time) v2.Report {
		return v2.Report{UUID: "node-a", BootIDHash: hash, UpdatedAt: when}
	}

	total, err := applyTestReport(ctx, db, "node-a", report("aaaaaaaaaaaaaaaa", at))
	if err != nil {
		t.Fatalf("first report: %v", err)
	}
	if total != 0 {
		t.Fatalf("a first identity must report no restarts, got %d", total)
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
	total, err = applyTestReport(ctx, db, "node-a", report("aaaaaaaaaaaaaaaa", at.Add(time.Minute)))
	if err != nil {
		t.Fatalf("repeat report: %v", err)
	}
	if total != 0 {
		t.Fatalf("a repeated identity must report no restarts, got %d", total)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 0 {
		t.Fatalf("a repeated identity is not a reboot, got %d events", got)
	}

	total, err = applyTestReport(ctx, db, "node-a", report("bbbbbbbbbbbbbbbb", rebootAt))
	if err != nil {
		t.Fatalf("changed identity: %v", err)
	}
	if total != 1 {
		t.Fatalf("a changed identity must report one restart, got %d", total)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 1 {
		t.Fatalf("a changed identity must record exactly one reboot, got %d", got)
	}
	var event models.Event
	if err := db.Where("kind = ?", eventlog.KindReboot).Take(&event).Error; err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.ClientUUID != "node-a" || !event.StartedAt.Equal(rebootAt) {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.Detail != `{"boot_id_hash":"bbbbbbbbbbbbbbbb","previous_boot_id_hash":"aaaaaaaaaaaaaaaa"}` {
		t.Fatalf("detail = %q", event.Detail)
	}

	// An agent that stops sending an identity is not a reboot, and must not erase what was stored:
	// the next report that carries one has to compare against this node's real previous boot.
	total, err = applyTestReport(ctx, db, "node-a", report("", rebootAt.Add(time.Minute)))
	if err != nil {
		t.Fatalf("report without identity: %v", err)
	}
	if total != 0 {
		t.Fatalf("a report without an identity reports no total, got %d", total)
	}
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if stored.LastBootIDHash != "bbbbbbbbbbbbbbbb" {
		t.Fatalf("an empty identity overwrote the stored one: %q", stored.LastBootIDHash)
	}
	// The row and the number are one fact: the count is what the metric publishes, so a row without
	// a count (or the reverse) is the divergence this replaced.
	if stored.RestartCount != 1 {
		t.Fatalf("client restart_count = %d, want the 1 event this test recorded", stored.RestartCount)
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 1 {
		t.Fatalf("an empty identity must not record a reboot, got %d events", got)
	}
}

// TestRecordBootEventIgnoresAnIdentityThatKeepsChanging reproduces the production measurement of
// 2026-12-24: one node reported two boot identities alternately, three seconds apart, and the
// unbounded rule wrote 32 reboot rows in eleven minutes. Those identities were seconds old, which
// is not a host reboot, and nothing may be counted for them.
func TestRecordBootEventIgnoresAnIdentityThatKeepsChanging(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 24, 3, 54, 19, 0, time.UTC)
	// The identity in the row is three seconds old: it arrived with the previous report, which is
	// exactly the shape of a second reporter behind one UUID.
	if err := db.Model(&models.Client{}).Where("uuid = ?", "node-a").
		Updates(map[string]any{"last_boot_id_hash": "416a57557a8f30ae", "last_boot_id_since": at.Add(-3 * time.Second)}).Error; err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	for i, hash := range []string{"4343e90ec88d2cac", "416a57557a8f30ae", "4343e90ec88d2cac", "416a57557a8f30ae"} {
		total, err := applyTestReport(ctx, db, "node-a", v2.Report{
			UUID: "node-a", BootIDHash: hash, UpdatedAt: at.Add(time.Duration(i) * 3 * time.Second),
			SampleIntervalSeconds: 60,
		})
		if err != nil {
			t.Fatalf("report %d: %v", i, err)
		}
		if total != 0 {
			t.Fatalf("report %d counted a restart: total = %d", i, total)
		}
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 0 {
		t.Fatalf("a flapping identity wrote %d reboot rows, want 0", got)
	}
	var stored models.Client
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	// The newest identity is adopted, so the comparison moves on instead of re-evaluating the same
	// flap on every report. That is what makes the sequence converge: each rejected change restarts
	// the clock, so the next comparison is measured from the previous report and not from the
	// original identity.
	if stored.LastBootIDHash != "416a57557a8f30ae" || stored.LastBootIDSince == nil {
		t.Fatalf("identity not adopted: hash=%q since=%v", stored.LastBootIDHash, stored.LastBootIDSince)
	}
}

// TestRecordBootEventCountsOneRebootUnderConcurrentReports pins the atomicity the counter needs.
// Two reports for one node can arrive at once -- a retry, or the two reporters behind one UUID that
// produced the 2026-12-24 flap -- and a read-then-write would have both of them see the old identity
// and write two rows with a count of 2 for one reboot.
func TestRecordBootEventCountsOneRebootUnderConcurrentReports(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/panel.db?_busy_timeout=5000"), &gorm.Config{})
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
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	settled := at.Add(-time.Hour)
	if err := db.Create(&models.Client{
		UUID: "node-a", Token: "token-a", LastBootIDHash: "aaaaaaaaaaaaaaaa",
		LastBootIDSince: &settled,
	}).Error; err != nil {
		t.Fatalf("seed client: %v", err)
	}
	ctx := context.Background()
	const reports = 8
	var wg sync.WaitGroup
	totals := make([]int64, reports)
	errs := make([]error, reports)
	for i := 0; i < reports; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			totals[i], errs[i] = applyTestReport(ctx, db, "node-a", v2.Report{
				UUID: "node-a", BootIDHash: "bbbbbbbbbbbbbbbb", UpdatedAt: at, SampleIntervalSeconds: 60,
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("report %d: %v", i, err)
		}
	}
	if got := countEvents(t, db, eventlog.KindReboot); got != 1 {
		t.Fatalf("%d concurrent reports of one transition wrote %d reboot rows, want 1", reports, got)
	}
	var stored models.Client
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if stored.RestartCount != 1 {
		t.Fatalf("restart_count = %d after one transition, want 1", stored.RestartCount)
	}
	for i, total := range totals {
		// A loser must hand back the row's committed total, never the value it read before the race.
		if total != 1 {
			t.Fatalf("report %d returned total %d, want the committed 1", i, total)
		}
	}
}

// TestRecordBootEventStampsTheClockOnFirstObservation closes the upgrade-shaped hole. Every row
// written before last_boot_id_since existed has no start time, and treating that as "unknown, so
// satisfied" would confirm the next change whatever its duration -- one false row per node. The
// first report that matches the stored identity starts the clock instead, so a replacement three
// seconds later is still judged a flap.
func TestRecordBootEventStampsTheClockOnFirstObservation(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 25, 8, 30, 0, 0, time.UTC)
	if err := db.Model(&models.Client{}).Where("uuid = ?", "node-a").
		Updates(map[string]any{"last_boot_id_hash": "aaaaaaaaaaaaaaaa", "last_boot_id_since": nil}).Error; err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	report := func(hash string, when time.Time) v2.Report {
		return v2.Report{UUID: "node-a", BootIDHash: hash, UpdatedAt: when, SampleIntervalSeconds: 60}
	}
	if _, err := applyTestReport(ctx, db, "node-a", report("aaaaaaaaaaaaaaaa", at)); err != nil {
		t.Fatalf("first observation: %v", err)
	}
	var stored models.Client
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	if stored.LastBootIDSince == nil || !stored.LastBootIDSince.Equal(at) {
		t.Fatalf("the clock was not stamped on first observation: %v", stored.LastBootIDSince)
	}
	total, err := applyTestReport(ctx, db, "node-a", report("bbbbbbbbbbbbbbbb", at.Add(3*time.Second)))
	if err != nil {
		t.Fatalf("flap: %v", err)
	}
	if total != 0 || countEvents(t, db, eventlog.KindReboot) != 0 {
		t.Fatalf("a three-second-old identity was counted: total=%d events=%d", total, countEvents(t, db, eventlog.KindReboot))
	}
	if err := db.Where("uuid = ?", "node-a").Take(&stored).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	total, err = applyTestReport(ctx, db, "node-a", report("cccccccccccccccc", at.Add(3*time.Second).Add(10*time.Minute)))
	if err != nil {
		t.Fatalf("settled change: %v", err)
	}
	if total != 1 || countEvents(t, db, eventlog.KindReboot) != 1 {
		t.Fatalf("a settled identity change was not counted: total=%d events=%d", total, countEvents(t, db, eventlog.KindReboot))
	}
}

// The shadow accumulates only where the panel defines the period. Every existing deployment is in
// "agent" mode, and there the function must do nothing at all rather than invent a window.
func TestRecordCycleShadowNeedsAPanelDefinedPeriod(t *testing.T) {
	db := openEventTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	report := v2.Report{
		UUID: "node-a", UpdatedAt: at, BootIDHash: "aaaaaaaaaaaaaaaa", CounterEpoch: "eeee",
		Network: v2.NetworkReport{TotalUp: 1000, TotalDown: 2000, CycleUp: 900, CycleDown: 1900},
	}

	if _, err := applyTestReport(ctx, db, "node-a", report); err != nil {
		t.Fatalf("agent mode: %v", err)
	}
	var count int64
	if err := db.Model(&models.TrafficCycle{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("agent mode wrote %d rows; the panel must not define a period it was not given", count)
	}

	if err := db.Model(&models.Client{}).Where("uuid = ?", "node-a").Updates(map[string]any{
		"cycle_mode": "monthly", "cycle_reset_day": 11, "cycle_timezone": "UTC",
	}).Error; err != nil {
		t.Fatalf("configure: %v", err)
	}

	report.UpdatedAt = at.Add(time.Second)
	if _, err := applyTestReport(ctx, db, "node-a", report); err != nil {
		t.Fatalf("first report: %v", err)
	}
	var row models.TrafficCycle
	if err := db.Where("client_uuid = ?", "node-a").Take(&row).Error; err != nil {
		t.Fatalf("load row: %v", err)
	}
	if row.Period != "2026-12-11" || row.In != 0 {
		t.Fatalf("first row = %+v, want period 2026-12-11 with a baseline only", row)
	}

	next := report
	next.UpdatedAt = at.Add(time.Minute)
	next.Network.TotalUp, next.Network.TotalDown = 1600, 2600
	next.Network.CycleUp, next.Network.CycleDown = 1500, 2500
	if _, err := applyTestReport(ctx, db, "node-a", next); err != nil {
		t.Fatalf("second report: %v", err)
	}
	if err := db.Where("client_uuid = ?", "node-a").Take(&row).Error; err != nil {
		t.Fatalf("reload row: %v", err)
	}
	if row.In != 600 || row.Out != 600 || row.AgentIn != 1500 || row.AgentOut != 2500 {
		t.Fatalf("row = %+v, want panel 600/600 beside agent 1500/2500", row)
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

func TestReportOrderSurvivesUpgradeAndReopen(t *testing.T) {
	file := t.TempDir() + "/panel.db"
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(file+"?_busy_timeout=5000"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return db
	}
	db := open()
	if err := db.AutoMigrate(&models.Client{}, &models.Event{}, &models.TrafficCycle{}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	node := models.Client{UUID: "node", Token: "fixture", LastBootIDHash: "A", LastBootIDSince: &at, CycleMode: "monthly", CycleResetDay: 11, CycleTimezone: "UTC"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE clients DROP COLUMN last_report_at_ns").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE traffic_cycles DROP COLUMN last_scope").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Client{}, &models.TrafficCycle{}); err != nil {
		t.Fatal(err)
	}
	submit := func(offset time.Duration, boot string, n int64) {
		t.Helper()
		_, err := applyTestReport(t.Context(), db, "node", v2.Report{
			UpdatedAt: at.Add(offset), BootIDHash: boot, SampleIntervalSeconds: 5,
			Network: v2.NetworkReport{TotalUp: n, TotalDown: n},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	submit(-time.Second, "old", 500)
	var initial models.Client
	if err := db.First(&initial, "uuid = ?", "node").Error; err != nil {
		t.Fatal(err)
	}
	if initial.LastReportAtNS != 0 || initial.LastBootIDHash != "A" {
		t.Fatal("an old report advanced the admission timestamp on upgrade")
	}
	submit(time.Minute, "A", 1000)
	submit(2*time.Minute, "A", 1300)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	// 迟到报告在当前启动之后，按启动时间过滤无法拦住。
	submit(90*time.Second, "old", 9999)
	submit(2*time.Minute, "B", 4000)
	submit(3*time.Minute, "", 1900)
	submit(150*time.Second, "old", 9999)
	var got models.Client
	if err := db.First(&got, "uuid = ?", "node").Error; err != nil {
		t.Fatal(err)
	}
	var row models.TrafficCycle
	if err := db.Where("client_uuid = ?", "node").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if got.LastReportAtNS != at.Add(3*time.Minute).UnixNano() || got.LastBootIDHash != "A" || got.RestartCount != 0 || countEvents(t, db, eventlog.KindReboot) != 0 || row.In != 900 || row.Out != 900 || !got.UpdatedAt.Equal(node.UpdatedAt) {
		t.Fatalf("unexpected state: boot=%s count=%d sample=%d traffic=%d/%d", got.LastBootIDHash, got.RestartCount, got.LastReportAtNS, row.In, row.Out)
	}
}

func TestReportOrderConcurrentCounters(t *testing.T) {
	db := openEventTestDB(t)
	if err := db.Model(&models.Client{}).Where("uuid = ?", "node-a").Updates(map[string]any{"cycle_mode": "monthly", "cycle_reset_day": 11, "cycle_timezone": "UTC"}).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	submit := func(i int) error {
		_, err := applyTestReport(t.Context(), db, "node-a", v2.Report{
			UpdatedAt: base.Add(time.Duration(i) * time.Second), BootIDHash: "A",
			Network: v2.NetworkReport{TotalUp: int64(i) * 100, TotalDown: int64(i) * 200},
		})
		return err
	}
	if err := submit(0); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 1; i <= 12; i++ {
		wg.Go(func() {
			if err := submit(i); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var row models.TrafficCycle
	if err := db.Where("client_uuid = ?", "node-a").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.In != 1200 || row.Out != 2400 || !row.UpdatedAt.Equal(base.Add(12*time.Second)) {
		t.Fatalf("out of order counters: %+v", row)
	}
}
