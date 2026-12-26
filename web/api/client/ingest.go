package client

import (
	"context"
	"errors"
	"fmt"
	"math"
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
	clamped, err := clients.NormalizeReportResources(&report)
	if err != nil {
		return err
	}
	normalizeReportFingerprints(&report)

	// 先按节点和采样时间判定顺序。主库在指标队列拒收时回滚，重试仍可进入。
	// 两个库不共享事务，队列接收成功不代表指标已经刷盘。
	var savedReport v2.Report
	var shadow trafficcycle.Result
	var shadowErr error
	err = dbcore.GetDBInstance().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		decision, err := advanceReport(ctx, tx, report)
		if err != nil {
			return err
		}
		in := metricstore.IngestReport{Report: report}
		if report.BootIDHash != "" {
			total := float64(decision.client.RestartCount)
			in.Restarts = &total
		}
		// 对账独立于发布值。周期配置错误不应阻断有效的指标上报。
		shadow, shadowErr = recordCycleShadow(ctx, tx, decision, report)
		if shadow.Stale {
			return errStaleReport
		}
		savedReport, err = metricstore.WriteIngestReport(ctx, in)
		return err
	})
	if errors.Is(err, errStaleReport) {
		return nil
	}
	if err != nil {
		return err
	}
	if shadowErr != nil {
		logger.Warnf("client-api", "Failed to accumulate the cycle shadow for client %s: %v", uuid, shadowErr)
	} else if shadow.Drifted(cycleShadowDriftPercent) {
		if agent_runtime.NoteCycleShadowDrift(uuid, shadow.Period) {
			logger.Warnf("client-api", "Cycle total disagrees for %s in period %s: panel in=%d agent in=%d (out %d vs %d)",
				uuid, shadow.Period, shadow.In, shadow.AgentIn, shadow.Out, shadow.AgentOut)
		}
	} else {
		agent_runtime.NoteCycleShadowDrift(uuid, "")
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

// bootHoldRequirement is how long a boot identity must have been held before its replacement
// counts as a reboot: two sample intervals, which is the shortest gap in which the reports on
// either side of a real reboot can still be adjacent. The interval is clamped the same way an
// interval point is, so an agent that omits or garbles it falls back to the fleet's one minute.
func bootHoldRequirement(report v2.Report) time.Duration {
	interval := report.SampleIntervalSeconds
	if math.IsNaN(interval) || math.IsInf(interval, 0) || interval < 1 || interval > 300 {
		interval = 60
	}
	return time.Duration(2 * interval * float64(time.Second))
}

// heldFor is how long an identity has been the stored one; negative when the panel never recorded
// a start, which eventlog.RebootConfirmed treats as satisfied.
func heldFor(since *time.Time, at time.Time) time.Duration {
	if since == nil {
		return -1
	}
	return at.Sub(*since)
}

var errStaleReport = errors.New("non-advancing report timestamp")

type reportDecision struct {
	client   models.Client
	rebooted bool
}

// advanceReport 在主库事务中先执行条件写入，串行化同一节点的状态迁移。
// 不使用 UpdatedAt 作为采样时间，更新节点配置也会改变该字段。
func advanceReport(ctx context.Context, tx *gorm.DB, report v2.Report) (reportDecision, error) {
	var decision reportDecision
	stored := &decision.client
	at := report.UpdatedAt.UnixNano()
	claim := tx.Model(&models.Client{}).
		Where("uuid = ? AND last_report_at_ns < ?", report.UUID, at).
		UpdateColumn("last_report_at_ns", at)
	if claim.Error != nil {
		return decision, claim.Error
	}
	err := tx.Select("uuid", "last_boot_id_hash", "restart_count", "last_boot_id_since",
		"cycle_mode", "cycle_reset_day", "cycle_reset_time", "cycle_interval_days", "cycle_anchor_at", "cycle_timezone").
		Where("uuid = ?", report.UUID).Take(stored).Error
	if err != nil {
		return decision, err
	}
	// 升级前的启动时间是已知下界，迟到样本需回滚本次占用的时间戳。
	if claim.RowsAffected == 0 || (stored.LastBootIDSince != nil && !report.UpdatedAt.After(*stored.LastBootIDSince)) {
		return decision, errStaleReport
	}
	if report.BootIDHash == "" || (stored.LastBootIDHash == report.BootIDHash && stored.LastBootIDSince != nil) {
		return decision, nil
	}
	decision.rebooted = eventlog.RebootConfirmed(stored.LastBootIDHash, report.BootIDHash,
		heldFor(stored.LastBootIDSince, report.UpdatedAt), bootHoldRequirement(report))
	fields := map[string]any{"last_boot_id_hash": report.BootIDHash, "last_boot_id_since": report.UpdatedAt}
	if decision.rebooted {
		stored.RestartCount++
		fields["restart_count"] = stored.RestartCount
	}
	if err := tx.Model(&models.Client{}).Where("uuid = ?", report.UUID).UpdateColumns(fields).Error; err != nil {
		return decision, err
	}
	if decision.rebooted {
		err = eventlog.Record(ctx, tx, report.UUID, eventlog.KindReboot, report.UpdatedAt, map[string]string{
			"boot_id_hash":          report.BootIDHash,
			"previous_boot_id_hash": stored.LastBootIDHash,
		})
	}
	return decision, err
}

func recordCycleShadow(ctx context.Context, tx *gorm.DB, decision reportDecision, report v2.Report) (trafficcycle.Result, error) {
	cfg := trafficcycle.ConfigOf(decision.client)
	if cfg.Mode == "" || cfg.Mode == cycle.ModeAgent {
		return trafficcycle.Result{Skipped: true}, nil
	}
	if quality, ok := report.Quality["network"]; ok && quality != "ok" {
		return trafficcycle.Result{Skipped: true}, nil
	}
	return trafficcycle.Apply(ctx, tx, cfg, trafficcycle.Sample{
		ClientUUID:      report.UUID,
		At:              report.UpdatedAt,
		TotalUp:         report.Network.TotalUp,
		TotalDown:       report.Network.TotalDown,
		BootIDHash:      report.BootIDHash,
		CounterEpoch:    report.CounterEpoch,
		CounterScope:    report.CounterScope,
		RebootConfirmed: decision.rebooted,
		AgentUp:         report.Network.CycleUp,
		AgentDown:       report.Network.CycleDown,
	})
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
