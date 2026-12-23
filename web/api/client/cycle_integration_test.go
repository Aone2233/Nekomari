package client

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/cycle"
	"github.com/Aone2233/nekomari/internal/metricstore"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// The wiring, not the arithmetic: two reports through the real ingest path, landing in the shadow row
// with the panel's total beside the node's. internal/trafficcycle's own tests prove the rules; this
// proves the report actually reaches them, carrying the same counters the panel stores.
//
// This is the rehearsal for the fleet experiment: the panel side of "does our accounting agree with the
// node's" is only worth measuring if this path works, and it is cheaper to find out here than on a node
// whose cycle total an operator is looking at.
func TestIngestFeedsTheCycleShadow(t *testing.T) {
	// In-memory databases rather than files, following the rest of this package
	// (pinned_real_agent_e2e_test.go, uploadBasicInfo_test.go). Both the main database and the metric
	// store hold a file handle for the life of the test, and on Windows a handle that outlives the test
	// makes the cleanup fail with "The process cannot access the file because it is being used by
	// another process" -- a red result that says nothing about the code under test. Named shared-cache
	// databases keep the same isolation with nothing to unlink.
	oldType, oldFile := flags.DatabaseType, flags.DatabaseFile
	t.Cleanup(func() { flags.DatabaseType, flags.DatabaseFile = oldType, oldFile })
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:cycle_shadow?mode=memory&cache=shared"

	// The metric store reads its DSN from the config store, so the main database has to exist first.
	db := dbcore.GetDBInstance()
	if err := config.Set(metricstore.MetricDBDSNKey, "file:cycle_shadow_metrics?mode=memory&cache=shared"); err != nil {
		t.Fatalf("point the metric store at memory: %v", err)
	}
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatalf("initialise the test metric store: %v", err)
	}
	// A fresh context for the close: t.Context() is cancelled by the time cleanups run, and a close
	// that gives up leaves the store open for whatever runs next in this package.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := metricstore.CloseStoreContext(ctx); err != nil {
			t.Errorf("close the test metric store: %v", err)
		}
	})

	const uuid = "node-cycle-shadow"
	if err := db.Create(&models.Client{
		UUID: uuid, Token: "token-cycle-shadow", Name: "shadow",
		CycleMode: "monthly", CycleResetDay: 11, CycleTimezone: "UTC",
	}).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	reportAt := func(at time.Time, up, down, cycleUp, cycleDown int64) v2.Report {
		return v2.Report{
			SampledAt:             at,
			SampleIntervalSeconds: 5,
			Uptime:                1000,
			BootIDHash:            "aaaaaaaaaaaaaaaa",
			CounterEpoch:          "eeeeeeeeeeeeeeee",
			CPU:                   v2.CPUReport{Name: "test", Cores: 1, Arch: "amd64", Usage: 1},
			Ram:                   v2.RamReport{Total: 1000, Used: 100},
			Disk:                  v2.DiskReport{Total: 1000, Used: 100},
			Network: v2.NetworkReport{
				TotalUp: up, TotalDown: down,
				CycleUp: cycleUp, CycleDown: cycleDown,
			},
		}
	}

	// Relative to now, because the ingest path rejects a sampled_at outside a five-minute window.
	first := time.Now().UTC().Add(-30 * time.Second)
	if err := ingestReportContext(context.Background(), uuid, reportAt(first, 1000, 2000, 500, 1000), false); err != nil {
		t.Fatalf("first report: %v", err)
	}
	if err := ingestReportContext(context.Background(), uuid, reportAt(first.Add(5*time.Second), 1600, 2600, 800, 1300), false); err != nil {
		t.Fatalf("second report: %v", err)
	}

	window, err := cycle.BoundsFor(cycle.Config{Mode: cycle.ModeMonthly, ResetDay: 11, Timezone: "UTC"}, first)
	if err != nil {
		t.Fatalf("resolve the period: %v", err)
	}
	period := window.Start.UTC().Format("2006-01-02")

	var row models.TrafficCycle
	if err := db.Where("client_uuid = ? AND period = ?", uuid, period).Take(&row).Error; err != nil {
		t.Fatalf("no shadow row for period %s: %v", period, err)
	}
	if row.In != 600 || row.Out != 600 {
		t.Fatalf("panel total = in %d out %d, want 600/600 from the two reports", row.In, row.Out)
	}
	if row.AgentIn != 800 || row.AgentOut != 1300 {
		t.Fatalf("agent total = in %d out %d, want the last report's 800/1300", row.AgentIn, row.AgentOut)
	}
	if row.LastBootID != "aaaaaaaaaaaaaaaa" || row.LastEpoch != "eeeeeeeeeeeeeeee" {
		t.Fatalf("identities were not stored: boot %q epoch %q", row.LastBootID, row.LastEpoch)
	}

	// Phase two replays the scenario measured on this deployment: a host that rebooted inside its
	// cycle. The kernel counter restarted with the host, so the panel must add what it now sees rather
	// than publishing a negative or a zero -- and it necessarily reads LOWER than the node's own ledger,
	// which carries the traffic from before the panel started counting. That is expected, and it is the
	// reason the fleet experiment is only readable after one full period boundary: a node configured
	// mid-cycle has no way to know what it missed.
	const rebooted = "node-cycle-rebooted"
	if err := db.Create(&models.Client{
		UUID: rebooted, Token: "token-cycle-rebooted", Name: "rebooted",
		CycleMode: "monthly", CycleResetDay: 11, CycleTimezone: "UTC",
	}).Error; err != nil {
		t.Fatalf("create rebooted node: %v", err)
	}
	before := reportAt(first, 39_000_000_000, 8_900_000_000, 0, 0)
	before.BootIDHash = "before00before00"
	if err := ingestReportContext(context.Background(), rebooted, before, false); err != nil {
		t.Fatalf("pre-reboot report: %v", err)
	}
	after := reportAt(first.Add(10*time.Second), 12_605_060_423, 2_973_687_622, 39_600_000_000, 9_000_000_000)
	after.BootIDHash = "after000after000"
	if err := ingestReportContext(context.Background(), rebooted, after, false); err != nil {
		t.Fatalf("post-reboot report: %v", err)
	}

	var rebootedRow models.TrafficCycle
	if err := db.Where("client_uuid = ? AND period = ?", rebooted, period).Take(&rebootedRow).Error; err != nil {
		t.Fatalf("no shadow row for the rebooted node: %v", err)
	}
	if rebootedRow.In != 12_605_060_423 {
		t.Fatalf("post-reboot panel total = %d, want the counters as they now stand (12605060423)", rebootedRow.In)
	}
	if rebootedRow.AgentIn != 39_600_000_000 {
		t.Fatalf("agent total = %d, want the node's own 39600000000", rebootedRow.AgentIn)
	}
	if rebootedRow.In >= rebootedRow.AgentIn {
		t.Fatal("a node configured mid-cycle must read lower than its own ledger: the panel cannot count what it never saw")
	}
}
