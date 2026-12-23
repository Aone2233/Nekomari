// Package trafficcycle accumulates a node's billing-period traffic on the panel side.
//
// Why the panel accumulates at all: today the only source of a cycle total is the agent's on-disk
// ledger, reported as report.network.cycleUp. That number is trustworthy but it is not checkable --
// nothing in the panel can tell whether the total covers the window it is being displayed for, and a
// node whose agent was reinstalled with a different --month-rotate reports a total for a different
// period under the same field name.
//
// So this package keeps a second, independent total and publishes nothing. It is a shadow: written on
// every report, comparable to the agent's number, and silent until the two agree on a real fleet.
//
// The rules below are the ones measured on a live node (2026-12-23, host rebooted inside its cycle:
// kernel counter read 12.61 GB while the cycle total was 39.59 GB). A naive "current counter minus the
// counter at period start" would have under-reported by 27 GB, and the start-of-period counter does
// not exist at all -- which is why the baseline lives in the row and every report adds a delta.
package trafficcycle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/cycle"
	"gorm.io/gorm"
)

// periodLayout is the row key for a period: its start instant, in UTC, to the day.
const periodLayout = "2006-01-02"

// Sample is the part of a report this package needs. The counters are the kernel totals, not the
// cycle totals: the cycle total is what we are computing, and using the agent's number as an input
// would make the comparison a tautology.
type Sample struct {
	ClientUUID   string
	At           time.Time
	TotalUp      int64
	TotalDown    int64
	BootIDHash   string
	CounterEpoch string
	AgentUp      int64
	AgentDown    int64
}

// Result reports what one Apply produced, so a caller can log or surface it without re-reading.
type Result struct {
	Period   string
	In       int64
	Out      int64
	AgentIn  int64
	AgentOut int64
	// Rebased means this report only established a baseline: the previous one is not comparable, so
	// nothing was added. The loss is bounded by one sample interval.
	Rebased bool
	// Skipped means the panel does not define this node's period (cycle.ErrNoPanelCycle), so there is
	// nothing to compare and nothing was written.
	Skipped bool
}

// Drifted reports whether the panel and the agent disagree by more than tolerancePercent of the
// agent's number. Used to keep the shadow quiet on a healthy fleet and loud on a wrong one.
func (r Result) Drifted(tolerancePercent float64) bool {
	reference := r.AgentIn
	if reference <= 0 {
		return false
	}
	diff := r.In - r.AgentIn
	if diff < 0 {
		diff = -diff
	}
	return float64(diff)*100 > tolerancePercent*float64(reference)
}

// Apply folds one report into the node's current period and returns the accumulated result.
//
// Rules, in the order they are decided, each one a case measured or reported on a real node:
//
//  1. A changed counter epoch means the agent rebased its own counters: rebuild the baseline, add
//     nothing. Differencing across it would add a whole cycle as if it were one sample.
//  2. A changed boot identity means the kernel counter restarted with the host. What is visible now
//     is the amount since boot, which is a real increment, so it is added -- this is the 27 GB case.
//  3. Any other regression means the number moved backwards without a reboot or a declared rebase
//     (a virtual NIC disappeared, an agent upgrade changed its exclusion list). Rebuild the
//     baseline, add nothing: adding would double-count, differencing would publish a negative.
//  4. Otherwise the delta is the difference.
func Apply(ctx context.Context, db *gorm.DB, cfg cycle.Config, s Sample) (Result, error) {
	if db == nil {
		return Result{}, errors.New("no database")
	}
	if s.ClientUUID == "" {
		return Result{}, errors.New("no client")
	}
	if s.At.IsZero() {
		return Result{}, errors.New("no timestamp")
	}
	window, err := cycle.BoundsFor(cfg, s.At)
	if errors.Is(err, cycle.ErrNoPanelCycle) {
		return Result{Skipped: true}, nil
	}
	if err != nil {
		return Result{}, err
	}

	period := window.Start.UTC().Format(periodLayout)
	db = db.WithContext(ctx)

	var row models.TrafficCycle
	err = db.Where("client_uuid = ? AND period = ?", s.ClientUUID, period).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// First report of the period: this one establishes the baseline and adds nothing. The delta
		// between the period boundary and this report is unknown, and inventing it would be worse than
		// losing one sample interval.
		fresh := models.TrafficCycle{
			ClientUUID: s.ClientUUID, Period: period,
			AgentIn: s.AgentUp, AgentOut: s.AgentDown,
			LastIn: s.TotalUp, LastOut: s.TotalDown,
			LastBootID: s.BootIDHash, LastEpoch: s.CounterEpoch,
			UpdatedAt: s.At.UTC(),
		}
		if createErr := db.Create(&fresh).Error; createErr != nil {
			return Result{}, fmt.Errorf("create cycle row: %w", createErr)
		}
		return Result{Period: period, In: 0, Out: 0, AgentIn: s.AgentUp, AgentOut: s.AgentDown, Rebased: true}, nil
	}
	if err != nil {
		return Result{}, err
	}

	var deltaIn, deltaOut int64
	rebased := false
	switch {
	case row.LastEpoch != "" && s.CounterEpoch != "" && row.LastEpoch != s.CounterEpoch:
		rebased = true
	case row.LastBootID != "" && s.BootIDHash != "" && row.LastBootID != s.BootIDHash:
		deltaIn, deltaOut = s.TotalUp, s.TotalDown
	case s.TotalUp < row.LastIn || s.TotalDown < row.LastOut:
		rebased = true
	default:
		deltaIn, deltaOut = s.TotalUp-row.LastIn, s.TotalDown-row.LastOut
	}
	if deltaIn < 0 {
		deltaIn = 0
	}
	if deltaOut < 0 {
		deltaOut = 0
	}

	row.In += deltaIn
	row.Out += deltaOut
	row.AgentIn, row.AgentOut = s.AgentUp, s.AgentDown
	row.LastIn, row.LastOut = s.TotalUp, s.TotalDown
	if s.BootIDHash != "" {
		row.LastBootID = s.BootIDHash
	}
	if s.CounterEpoch != "" {
		row.LastEpoch = s.CounterEpoch
	}
	row.UpdatedAt = s.At.UTC()

	updates := map[string]any{
		"in": row.In, "out": row.Out,
		"agent_in": row.AgentIn, "agent_out": row.AgentOut,
		"last_in": row.LastIn, "last_out": row.LastOut,
		"last_boot_id": row.LastBootID, "last_epoch": row.LastEpoch,
		"updated_at": row.UpdatedAt,
	}
	if updateErr := db.Model(&models.TrafficCycle{}).
		Where("client_uuid = ? AND period = ?", s.ClientUUID, period).
		Updates(updates).Error; updateErr != nil {
		return Result{}, fmt.Errorf("update cycle row: %w", updateErr)
	}
	return Result{Period: period, In: row.In, Out: row.Out, AgentIn: row.AgentIn, AgentOut: row.AgentOut, Rebased: rebased}, nil
}

// Current reads the row for the period containing at, or reports that there is none.
func Current(ctx context.Context, db *gorm.DB, cfg cycle.Config, clientUUID string, at time.Time) (models.TrafficCycle, error) {
	window, err := cycle.BoundsFor(cfg, at)
	if err != nil {
		return models.TrafficCycle{}, err
	}
	period := window.Start.UTC().Format(periodLayout)
	var row models.TrafficCycle
	err = db.WithContext(ctx).Where("client_uuid = ? AND period = ?", clientUUID, period).Take(&row).Error
	return row, err
}

// ConfigOf reads a node's billing-period definition out of its row.
//
// The default matters: a row that predates these columns, or one an operator never configured, has
// mode "agent", which means the panel defines nothing and callers must fall back to whatever they did
// before. That is the only value an upgrade can land on, and it keeps every existing node's forecast
// pointing at the same window it always did.
func ConfigOf(client models.Client) cycle.Config {
	return cycle.Config{
		Mode:         cycle.Mode(client.CycleMode),
		ResetDay:     client.CycleResetDay,
		ResetTime:    client.CycleResetTime,
		IntervalDays: client.CycleIntervalDays,
		Anchor:       client.CycleAnchorAt,
		Timezone:     client.CycleTimezone,
	}
}
