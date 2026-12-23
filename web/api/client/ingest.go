package client

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/cycle"
	"github.com/Aone2233/nekomari/internal/eventlog"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/internal/trafficcycle"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	logger "github.com/Aone2233/nekomari/utils/log"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
	"gorm.io/gorm"
)

// ingest.go
// agent 上报数据的传输无关处理逻辑。v2 的 HTTP/WebSocket JSON-RPC 入口
// 经过协议解析后，统一调用这里的函数落库并更新运行时状态。

// ingestReport 保存一次负载上报并刷新运行时状态。
// markPresence 为 true 时按 POST 上报会话刷新在线状态（WS 连接自行管理在线状态，应传 false）。
func ingestReport(uuid string, report v2.Report, markPresence bool) error {
	return ingestReportContext(context.Background(), uuid, report, markPresence)
}

func ingestReportContext(ctx context.Context, uuid string, report v2.Report, markPresence bool) error {
	report.UUID = uuid
	if err := normalizeReportTimestamp(&report, time.Now()); err != nil {
		return err
	}
	normalizeReportFingerprints(&report)
	// Recorded here rather than in the metric store because this is the only place that both sees
	// the report and can read the identity the panel stored: the metric store compares boot ids
	// inside its in-memory batch, which a panel restart forgets.
	if err := recordBootEvent(ctx, uuid, report); err != nil {
		logger.Warnf("client-api", "Failed to record boot event for client %s: %v", uuid, err)
	}
	// A second, independent billing-period total that publishes nothing yet: it is compared against
	// what the node reports so a disagreement can be seen before anything is switched over. See
	// internal/trafficcycle.
	if err := recordCycleShadow(ctx, dbcore.GetDBInstance(), uuid, report); err != nil {
		logger.Warnf("client-api", "Failed to accumulate the cycle shadow for client %s: %v", uuid, err)
	}
	clamped, err := clients.NormalizeReportResources(&report)
	if err != nil {
		return err
	}
	savedReport, err := metricstore.WriteReport(ctx, report)
	if err != nil {
		return err
	}
	agent_runtime.RecordReport(savedReport)
	if fields := strings.Join(clamped, ","); agent_runtime.NoteReportClamp(uuid, fields) {
		logger.Warnf("client-api", "Clamped resource used to total for client %s: %s", uuid, fields)
	}
	agent_runtime.MarkV2Client(uuid)
	if markPresence {
		refreshPostPresence(uuid)
	}
	return nil
}

// fingerprintHexLength is how much of a hex fingerprint the panel keeps.
//
// Since the next Agent release the Agent sends 16 hex characters for
// boot_id_hash and counter_epoch instead of the full 64-character digest: both
// are only ever compared for equality (a changed boot id means the host
// rebooted; a changed epoch means the traffic counters were rebased), and the
// pair cost ~100 B of every report after compression because a hash never
// repeats and therefore cannot compress.
//
// Truncating here as well is what makes a rolling upgrade of the fleet boring:
// a node still sending 64 characters and the same node after the upgrade
// normalise to the same string, so the format change is not read as a reboot
// (system.restarts +1 per node) or allowed to invalidate one traffic bucket per
// node on the day it is upgraded.
const fingerprintHexLength = 16

func normalizeReportFingerprints(report *v2.Report) {
	report.BootIDHash = truncateFingerprint(report.BootIDHash)
	report.CounterEpoch = truncateFingerprint(report.CounterEpoch)
}

func truncateFingerprint(value string) string {
	if len(value) <= fingerprintHexLength {
		return value
	}
	return value[:fingerprintHexLength]
}

func normalizeReportTimestamp(report *v2.Report, receivedAt time.Time) error {
	report.ReceivedAt = receivedAt.UTC()
	if report.SampledAt.IsZero() {
		report.UpdatedAt = report.ReceivedAt
		if report.Quality == nil {
			report.Quality = make(map[string]string)
		}
		report.Quality["timestamp"] = "server_received_legacy"
	} else {
		// Reject implausible clocks rather than silently moving measured samples.
		if report.SampledAt.After(report.ReceivedAt.Add(30*time.Second)) || report.SampledAt.Before(report.ReceivedAt.Add(-5*time.Minute)) {
			return fmt.Errorf("sampled_at is outside the accepted clock window")
		}
		report.UpdatedAt = report.SampledAt.UTC()
	}
	return nil
}

// recordBootEvent persists the node's boot identity and records a reboot event when it changed.
//
// One primary-key read per report, and a write only when the value differs from the stored one.
// The read is deliberately not cached in memory: the point of the column is that the panel can
// still recognise a reboot after it restarts, which a cache would quietly undo.
//
// An empty boot_id_hash is *unknown*, not a value: agents that predate the field send none, and a
// transition from no evidence to evidence is not a reboot (same rule as eventlog.Rebooted).
func recordBootEvent(ctx context.Context, uuid string, report v2.Report) error {
	return recordBootEventOn(ctx, dbcore.GetDBInstance(), uuid, report)
}

// recordBootEventOn is the part that can be tested without the panel's global database handle.
func recordBootEventOn(ctx context.Context, db *gorm.DB, uuid string, report v2.Report) error {
	if report.BootIDHash == "" {
		return nil
	}
	db = db.WithContext(ctx)
	var previous string
	if err := db.Model(&models.Client{}).Where("uuid = ?", uuid).Pluck("last_boot_id_hash", &previous).Error; err != nil {
		return err
	}
	if eventlog.Rebooted(previous, report.BootIDHash) {
		if err := eventlog.Record(ctx, db, uuid, eventlog.KindReboot, report.UpdatedAt, map[string]string{
			"boot_id_hash":          report.BootIDHash,
			"previous_boot_id_hash": previous,
		}); err != nil {
			return err
		}
	}
	if previous == report.BootIDHash {
		return nil
	}
	return db.Model(&models.Client{}).Where("uuid = ?", uuid).Update("last_boot_id_hash", report.BootIDHash).Error
}

// recordCycleShadow folds this report into the panel's own period total and reports a drift
// against the node's number.
//
// One primary-key read for the node's cycle columns. Kept separate from recordBootEvent so neither
// can break the other: the boot event is a fact, the shadow is a measurement, and a bug in one must
// not take the other with it.
func recordCycleShadow(ctx context.Context, db *gorm.DB, uuid string, report v2.Report) error {
	var client models.Client
	err := db.WithContext(ctx).
		Select("cycle_mode", "cycle_reset_day", "cycle_reset_time", "cycle_interval_days", "cycle_anchor_at", "cycle_timezone").
		Where("uuid = ?", uuid).Take(&client).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	cfg := cycle.Config{
		Mode:         cycle.Mode(client.CycleMode),
		ResetDay:     client.CycleResetDay,
		ResetTime:    client.CycleResetTime,
		IntervalDays: client.CycleIntervalDays,
		Anchor:       client.CycleAnchorAt,
		Timezone:     client.CycleTimezone,
	}
	if cfg.Mode == "" || cfg.Mode == cycle.ModeAgent {
		// Nothing to compare: the panel does not define this node's period. The published total stays
		// exactly what the agent said, which is the behaviour every existing deployment has.
		return nil
	}
	res, err := trafficcycle.Apply(ctx, db, cfg, trafficcycle.Sample{
		ClientUUID:   uuid,
		At:           report.UpdatedAt,
		TotalUp:      report.Network.TotalUp,
		TotalDown:    report.Network.TotalDown,
		BootIDHash:   report.BootIDHash,
		CounterEpoch: report.CounterEpoch,
		AgentUp:      report.Network.CycleUp,
		AgentDown:    report.Network.CycleDown,
	})
	if err != nil {
		return err
	}
	if res.Drifted(cycleShadowDriftPercent) {
		logger.Warnf("client-api", "Cycle total disagrees for %s in period %s: panel in=%d agent in=%d (out %d vs %d)",
			uuid, res.Period, res.In, res.AgentIn, res.Out, res.AgentOut)
	}
	return nil
}

// cycleShadowDriftPercent is how far apart the two totals may be before it is worth a log line. Five
// percent is above the rounding of a sample interval and below any real disagreement.
const cycleShadowDriftPercent = 5.0

// ingestBasicInfo 保存客户端基础信息。fallbackIP 在上报未携带 IP 时用作兜底。
func ingestBasicInfo(uuid string, info map[string]interface{}, fallbackIP string) error {
	if info == nil {
		info = map[string]interface{}{}
	}
	return saveClientBasicInfo(info, uuid, fallbackIP)
}

// newPingRecord 把一条上报结果组装成 PingRecord。
//
// 单独成函数是为了可测：ValueUS 与 Value 的共存关系（微秒精度优先、0 表示旧 agent）
// 是这次改动的契约，而落库与聚合那一侧由 metricstore 的用例覆盖。
func newPingRecord(uuid string, taskID uint, pingType, role, family string, value int, valueUS int64, at time.Time) models.PingRecord {
	return newPingRecordWithStats(uuid, taskID, pingType, role, family, value, valueUS, nil, at)
}

// pingStatsFromParams returns nil for a legacy single-probe payload, so the
// metric writer can keep the exact old point set.
func pingStatsFromParams(params v2.PingResultParams) *v2.PingProbeStats {
	if params.Attempts == nil && params.Success == nil && params.LossPct == nil &&
		params.MinUS == nil && params.AvgUS == nil && params.MaxUS == nil &&
		params.JitterUS == nil && params.HTTP == nil &&
		params.ResolvedIP == "" && params.ResolvedFamily == "" && params.ProbeMode == "" && params.ProbeStatus == "" && params.ProbeReason == "" {
		return nil
	}
	return &v2.PingProbeStats{
		Attempts: params.Attempts, Success: params.Success, LossPct: params.LossPct,
		MinUS: params.MinUS, AvgUS: params.AvgUS, MaxUS: params.MaxUS,
		JitterUS: params.JitterUS, HTTP: params.HTTP,
		ResolvedIP: params.ResolvedIP, ResolvedFamily: params.ResolvedFamily,
		ProbeMode: params.ProbeMode, ProbeStatus: params.ProbeStatus, ProbeReason: params.ProbeReason,
	}
}

// newPingRecordWithStats carries the additive v1.8 probe summary. A nil stats
// pointer is the exact legacy record shape.
func newPingRecordWithStats(uuid string, taskID uint, pingType, role, family string, value int, valueUS int64, stats *v2.PingProbeStats, at time.Time) models.PingRecord {
	rec := models.PingRecord{
		Client:   uuid,
		TaskId:   taskID,
		PingType: pingType,
		Role:     role,
		Family:   family,
		Value:    value,
		ValueUS:  valueUS,
		Time:     at,
	}
	if stats == nil {
		return rec
	}
	rec.ProbeStatus, rec.ProbeReason = stats.ProbeStatus, stats.ProbeReason
	if stats.Attempts != nil {
		rec.Attempts = *stats.Attempts
	}
	if stats.Success != nil {
		rec.Success = *stats.Success
	}
	if stats.LossPct != nil {
		rec.LossPct = *stats.LossPct
	}
	if stats.MinUS != nil {
		rec.MinUS = *stats.MinUS
	}
	if stats.AvgUS != nil {
		rec.AvgUS = *stats.AvgUS
	}
	if stats.MaxUS != nil {
		rec.MaxUS = *stats.MaxUS
	}
	if stats.JitterUS != nil {
		rec.JitterUS = *stats.JitterUS
	}
	if http := stats.HTTP; http != nil {
		rec.HTTP = &models.PingHTTPObservation{
			DNSUS: http.DNSUS, TCPUS: http.TCPUS, TLSUS: http.TLSUS,
			TTFBUS: http.TTFBUS, TotalUS: http.TotalUS,
			StatusCode: http.StatusCode, Redirects: http.Redirects,
			TLSExpiryDays: http.TLSExpiryDays,
			Reachable:     http.Reachable, Available: http.Available,
		}
	}
	return rec
}
