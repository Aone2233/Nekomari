package metricstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/Aone2233/nekomari/pkg/metric"
)

const (
	// Panel-only history is cheap to rebuild and stays at one day.
	defaultBuiltinMetricRetentionDays = 1
	// New installs keep a useful personal history: 30 days of node metrics and
	// 7 days of ping/HTTP. Existing definitions keep their stored retention.
	defaultNodeMetricRetentionDays = 30
	defaultPingMetricRetentionDays = 7
)

// RetentionSummary is the compatibility view of node metric policies.
type RetentionSummary struct {
	AllPositive bool
	MaxDays     int
}

// GetRetentionSummary excludes panel-only definitions from node compatibility
// settings. An empty node definition set is not considered record-enabled.
func GetRetentionSummary(ctx context.Context) (RetentionSummary, error) {
	s := GetStore()
	if s == nil {
		return RetentionSummary{}, fmt.Errorf("metric store not initialized")
	}
	defs, err := s.ListMetrics(ctx)
	if err != nil {
		return RetentionSummary{}, err
	}
	return summarizeRetentionDefinitions(defs), nil
}

func summarizeRetentionDefinitions(defs []metric.Definition) RetentionSummary {
	summary := RetentionSummary{AllPositive: true}
	count := 0
	for _, def := range defs {
		// Panel history is independently optional and must not change the
		// compatibility status of node record retention.
		if IsPanelMetric(def.Name) {
			continue
		}
		count++
		if def.RetentionDays <= 0 {
			summary.AllPositive = false
		}
		if def.RetentionDays > summary.MaxDays {
			summary.MaxDays = def.RetentionDays
		}
	}
	if count == 0 {
		return RetentionSummary{}
	}
	return summary
}

// createMetricDefinitions creates built-in definitions with explicit policies.
func createMetricDefinitions(ctx context.Context, s *metric.Store) error {
	return createMetricDefinitionsWithDefaultRetention(ctx, s, defaultNodeMetricRetentionDays)
}

// EnsureBuiltinMetricDefinitions registers definitions for the server's
// built-in report and ping writers before a standalone Store receives points.
func EnsureBuiltinMetricDefinitions(ctx context.Context, s *metric.Store) error {
	return createMetricDefinitions(ctx, s)
}

func createMetricDefinitionsWithDefaultRetention(ctx context.Context, s *metric.Store, defaultRetentionDays int) error {
	definitions := builtinDefinitions(defaultRetentionDays)

	for _, def := range definitions {
		if IsPingMetric(def.Name) {
			def.RetentionDays = defaultPingMetricRetentionDays
		} else if IsPanelMetric(def.Name) {
			def.RetentionDays = defaultBuiltinMetricRetentionDays
		}
		companion := map[string]string{
			MetricTrafficIntervalUp: MetricTrafficUp, MetricTrafficIntervalDown: MetricTrafficDown,
			MetricTrafficIntervalValid: MetricTrafficUp,
			MetricPingSuccessLatency:   MetricPingLatency,
			MetricPingUnknown:          MetricPingLatency,
			MetricPingAttempts:         MetricPingLatency, MetricPingSuccess: MetricPingLatency,
			MetricPingLossPct: MetricPingLatency, MetricPingMin: MetricPingLatency,
			MetricPingAvg: MetricPingLatency, MetricPingMax: MetricPingLatency,
			MetricPingJitter:  MetricPingLatency,
			MetricCPUInterval: MetricCPU, MetricCPUCgroupUsage: MetricCPU,
			MetricCPUCgroupQuota: MetricCPU, MetricCPUCgroupThrottled: MetricCPU,
			MetricRAMAvailable: MetricRAM, MetricRAMCached: MetricRAM,
			MetricRAMBuffers: MetricRAM, MetricRAMZswap: MetricRAM,
			MetricDiskMountUsed: MetricDisk, MetricDiskMountTotal: MetricDisk,
			MetricTCPOutSegs: MetricNetIn, MetricTCPRetransSegs: MetricNetIn,
			MetricTCPRetransPct: MetricNetIn,
			MetricHTTPDNS:       MetricPingLatency, MetricHTTPTCP: MetricPingLatency,
			MetricHTTPTLS: MetricPingLatency, MetricHTTPTTFB: MetricPingLatency,
			MetricHTTPTotal: MetricPingLatency, MetricHTTPStatus: MetricPingLatency,
			MetricHTTPRedirects: MetricPingLatency, MetricHTTPTLSExpiryDays: MetricPingLatency,
			MetricHTTPReachable: MetricPingLatency, MetricHTTPAvailable: MetricPingLatency,
		}[def.Name]
		if companion != "" {
			base, err := s.GetMetric(ctx, companion)
			if err == nil {
				def.RetentionDays = base.RetentionDays
			} else if !errors.Is(err, metric.ErrNotFound) {
				return err
			}
		}
		existing, err := s.GetMetric(ctx, def.Name)
		if err != nil && !errors.Is(err, metric.ErrNotFound) {
			return fmt.Errorf("failed to get metric %s: %w", def.Name, err)
		}
		if err == nil {
			if existing.RetentionDays == 0 {
				continue
			}
			def.RetentionDays = existing.RetentionDays
		}
		if err := s.UpsertMetric(ctx, def); err != nil {
			return fmt.Errorf("failed to create metric %s: %w", def.Name, err)
		}
	}
	// The legacy monitoring import creates the definitions it does not have yet with the span of
	// the data it is copying, and that span floors at one day. Two node metrics were born that
	// way and nothing has revised them since, because an existing definition keeps its stored
	// retention on purpose. Correct that once; see repairLegacyImportRetention.
	if err := repairLegacyImportRetention(ctx, s); err != nil {
		return err
	}
	// Warm the immutable snapshot before a nonblocking admitted write can use
	// it. Later definition edits invalidate it as usual; ordinary reads/writes
	// repopulate it without making a fenced result wait on SQL.
	_, err := s.ListMetrics(ctx)
	return err
}

// legacyImportRetentionMarker records that repairLegacyImportRetention has run.
const legacyImportRetentionMarker = "definition_retention_repair_v1"

// legacyImportSpanDays is the span the legacy monitoring import floors its own span at
// (internal/migrations/legacy_monitoring.go), and therefore the retention a definition it created
// stored.
const legacyImportSpanDays = 1

// repairLegacyImportRetention gives system.uptime_seconds and system.restarts the node default
// retention, once per store.
//
// The problem it fixes is measured, not hypothetical: on 2026-12-25 a production store kept both
// at retention_days = 1 while every other node metric was 90 — the uptime series held 904 points
// spanning exactly 24 h against 1,846 cpu.usage points spanning 30 days. system.restarts is a
// counter, and a counter whose points live one day cannot be resumed after a panel restart: the
// restore reads the latest point before the report and finds nothing, so the count starts again
// from zero and a published counter goes backwards. system.uptime_seconds is what the node's
// uptime page reads, so all of its windows collapsed to one day.
//
// It is deliberately narrow. Only a definition whose stored retention is exactly the legacy span
// is moved: any other value is an operator's choice, and rewriting it here would make a preset
// unsettable. It runs once, guarded by a marker, because after the correction the condition is
// simply false and a second pass would do nothing anyway — the marker is what keeps an operator
// who sets one day on purpose from being overruled on every start.
func repairLegacyImportRetention(ctx context.Context, s *metric.Store) error {
	done, err := s.StateMarker(ctx, legacyImportRetentionMarker)
	if err != nil || done {
		return err
	}
	for _, name := range []string{MetricUptime, MetricRestarts} {
		def, err := s.GetMetric(ctx, name)
		if errors.Is(err, metric.ErrNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s before repairing its retention: %w", name, err)
		}
		if def.RetentionDays != legacyImportSpanDays {
			continue
		}
		if _, err := s.UpdateMetricRetention(ctx, name, defaultNodeMetricRetentionDays); err != nil {
			return fmt.Errorf("repair retention for %s: %w", name, err)
		}
	}
	return s.SetStateMarker(ctx, legacyImportRetentionMarker)
}

// BuiltinDefinitions returns this build's built-in metric definitions: the
// names, types and units the panel's own writers use. It exists so read paths
// (/metrics) and their tests can check a name or a type against the single
// table that creates the definitions, instead of restating it and drifting.
//
// Retention values in the returned slice are the new-install defaults for node
// metrics; a caller that only needs names, types or units should ignore them.
func BuiltinDefinitions() []metric.Definition {
	return builtinDefinitions(defaultNodeMetricRetentionDays)
}

func builtinDefinitions(defaultRetentionDays int) []metric.Definition {
	if defaultRetentionDays < defaultBuiltinMetricRetentionDays {
		defaultRetentionDays = defaultBuiltinMetricRetentionDays
	}
	return []metric.Definition{
		{Name: MetricCPU, Type: metric.TypeGauge, Unit: "%", Description: "CPU usage percentage", RetentionDays: defaultRetentionDays},
		{Name: MetricCPUInterval, Type: metric.TypeGauge, Unit: "s", Description: "Actual host CPU averaging interval", RetentionDays: defaultRetentionDays},
		{Name: MetricCPUCgroupUsage, Type: metric.TypeGauge, Unit: "%", Description: "cgroup CPU usage percentage", RetentionDays: defaultRetentionDays},
		{Name: MetricCPUCgroupQuota, Type: metric.TypeGauge, Unit: "cores", Description: "cgroup CPU quota in cores", RetentionDays: defaultRetentionDays},
		{Name: MetricCPUCgroupThrottled, Type: metric.TypeGauge, Unit: "s", Description: "cgroup cumulative throttled seconds", RetentionDays: defaultRetentionDays},
		{Name: MetricGPU, Type: metric.TypeGauge, Unit: "%", Description: "GPU usage percentage", RetentionDays: defaultRetentionDays},
		{Name: MetricGPUDeviceUsage, Type: metric.TypeGauge, Unit: "%", Description: "Per-device GPU utilization", RetentionDays: defaultRetentionDays},
		{Name: MetricGPUMem, Type: metric.TypeGauge, Unit: "bytes", Description: "GPU memory used", RetentionDays: defaultRetentionDays},
		{Name: MetricGPUMemTotal, Type: metric.TypeGauge, Unit: "bytes", Description: "GPU memory total", RetentionDays: defaultRetentionDays},
		{Name: MetricGPUTemp, Type: metric.TypeGauge, Unit: "°C", Description: "GPU temperature", RetentionDays: defaultRetentionDays},
		{Name: MetricRAM, Type: metric.TypeGauge, Unit: "bytes", Description: "RAM used", RetentionDays: defaultRetentionDays},
		{Name: MetricRAMAvailable, Type: metric.TypeGauge, Unit: "bytes", Description: "RAM available", RetentionDays: defaultRetentionDays},
		{Name: MetricRAMCached, Type: metric.TypeGauge, Unit: "bytes", Description: "RAM cached", RetentionDays: defaultRetentionDays},
		{Name: MetricRAMBuffers, Type: metric.TypeGauge, Unit: "bytes", Description: "RAM buffers", RetentionDays: defaultRetentionDays},
		{Name: MetricRAMZswap, Type: metric.TypeGauge, Unit: "bytes", Description: "zswap compressed pool", RetentionDays: defaultRetentionDays},
		{Name: MetricSwap, Type: metric.TypeGauge, Unit: "bytes", Description: "Swap used", RetentionDays: defaultRetentionDays},
		{Name: MetricLoad, Type: metric.TypeGauge, Unit: "", Description: "System load average", RetentionDays: defaultRetentionDays},
		{Name: MetricDisk, Type: metric.TypeGauge, Unit: "bytes", Description: "Disk used (physical-mount sum)", RetentionDays: defaultRetentionDays},
		{Name: MetricDiskMountUsed, Type: metric.TypeGauge, Unit: "bytes", Description: "Per-mount used bytes (top 20)", RetentionDays: defaultRetentionDays},
		{Name: MetricDiskMountTotal, Type: metric.TypeGauge, Unit: "bytes", Description: "Per-mount total bytes (top 20)", RetentionDays: defaultRetentionDays},
		{Name: MetricNetIn, Type: metric.TypeGauge, Unit: "bytes/s", Description: "Network in rate", RetentionDays: defaultRetentionDays},
		{Name: MetricNetOut, Type: metric.TypeGauge, Unit: "bytes/s", Description: "Network out rate", RetentionDays: defaultRetentionDays},
		{Name: MetricNetTotalUp, Type: metric.TypeCounter, Unit: "bytes", Description: "Network total upload", RetentionDays: defaultRetentionDays},
		{Name: MetricNetTotalDown, Type: metric.TypeCounter, Unit: "bytes", Description: "Network total download", RetentionDays: defaultRetentionDays},
		{Name: MetricTCPOutSegs, Type: metric.TypeCounter, Unit: "count", Description: "Kernel TCP outbound segments", RetentionDays: defaultRetentionDays},
		{Name: MetricTCPRetransSegs, Type: metric.TypeCounter, Unit: "count", Description: "Kernel TCP retransmitted segments", RetentionDays: defaultRetentionDays},
		{Name: MetricTCPRetransPct, Type: metric.TypeGauge, Unit: "%", Description: "Interval TCP retransmit percentage (host-wide)", RetentionDays: defaultRetentionDays},
		{Name: MetricTrafficUp, Type: metric.TypeGauge, Unit: "bytes", Description: "Billing-cycle cumulative upload (last only; legacy history may have mixed semantics)", RetentionDays: defaultRetentionDays},
		{Name: MetricTrafficDown, Type: metric.TypeGauge, Unit: "bytes", Description: "Billing-cycle cumulative download (last only; legacy history may have mixed semantics)", RetentionDays: defaultRetentionDays},
		{Name: MetricTrafficIntervalUp, Type: metric.TypeGauge, Unit: "bytes", Description: "v2 validated upload interval delta; sum is additive; missing intervals are unknown", RetentionDays: defaultRetentionDays},
		{Name: MetricTrafficIntervalDown, Type: metric.TypeGauge, Unit: "bytes", Description: "v2 validated download interval delta; sum is additive; missing intervals are unknown", RetentionDays: defaultRetentionDays},
		{Name: MetricTrafficIntervalValid, Type: metric.TypeGauge, Unit: "ratio", Description: "v2 counter continuity: 1 validated interval, 0 unknown interval", RetentionDays: defaultRetentionDays},
		{Name: MetricProcess, Type: metric.TypeGauge, Unit: "count", Description: "Process count", RetentionDays: defaultRetentionDays},
		{Name: MetricConnections, Type: metric.TypeGauge, Unit: "count", Description: "TCP connections", RetentionDays: defaultRetentionDays},
		{Name: MetricConnectionsUDP, Type: metric.TypeGauge, Unit: "count", Description: "UDP connections", RetentionDays: defaultRetentionDays},
		{Name: MetricUptime, Type: metric.TypeGauge, Unit: "s", Description: "Node uptime in seconds (last sample; not a reboot count)", RetentionDays: defaultRetentionDays},
		{Name: MetricRestarts, Type: metric.TypeCounter, Unit: "count", Description: "Detected node restarts (cumulative; conservative uptime-decrease inference)", RetentionDays: defaultRetentionDays},
		{Name: MetricPingLatency, Type: metric.TypeGauge, Unit: "ms", Description: "Ping latency", RetentionDays: defaultRetentionDays},
		{Name: MetricPingSuccessLatency, Type: metric.TypeGauge, Unit: "ms", Description: "v2 successful Ping latency only; negative failures excluded", RetentionDays: defaultRetentionDays},
		{Name: MetricPingLoss, Type: metric.TypeGauge, Unit: "ratio", Description: "Per-attempt ping failure indicator (legacy 0/1)", RetentionDays: defaultRetentionDays},
		{Name: MetricPingUnknown, Type: metric.TypeGauge, Unit: "bool", Description: "Probe could not start; reason tag identifies the local failure", RetentionDays: defaultRetentionDays},
		{Name: MetricPingAttempts, Type: metric.TypeGauge, Unit: "count", Description: "Probe attempts in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricPingSuccess, Type: metric.TypeGauge, Unit: "count", Description: "Successful probe attempts in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricPingLossPct, Type: metric.TypeGauge, Unit: "%", Description: "Cycle loss percentage (0-100); not a per-attempt 0/1", RetentionDays: defaultRetentionDays},
		{Name: MetricPingMin, Type: metric.TypeGauge, Unit: "ms", Description: "Minimum successful RTT in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricPingAvg, Type: metric.TypeGauge, Unit: "ms", Description: "Average successful RTT in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricPingMax, Type: metric.TypeGauge, Unit: "ms", Description: "Maximum successful RTT in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricPingJitter, Type: metric.TypeGauge, Unit: "ms", Description: "RFC3550 instantaneous jitter in this cycle", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPDNS, Type: metric.TypeGauge, Unit: "ms", Description: "HTTP DNS phase", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPTCP, Type: metric.TypeGauge, Unit: "ms", Description: "HTTP TCP connect phase", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPTLS, Type: metric.TypeGauge, Unit: "ms", Description: "HTTP TLS handshake phase", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPTTFB, Type: metric.TypeGauge, Unit: "ms", Description: "HTTP time to first byte", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPTotal, Type: metric.TypeGauge, Unit: "ms", Description: "HTTP total attempt time", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPStatus, Type: metric.TypeGauge, Unit: "code", Description: "HTTP final status code", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPRedirects, Type: metric.TypeGauge, Unit: "count", Description: "HTTP redirect hops", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPTLSExpiryDays, Type: metric.TypeGauge, Unit: "days", Description: "Remaining days of the final verified leaf certificate", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPReachable, Type: metric.TypeGauge, Unit: "bool", Description: "TCP/TLS completed regardless of HTTP status", RetentionDays: defaultRetentionDays},
		{Name: MetricHTTPAvailable, Type: metric.TypeGauge, Unit: "bool", Description: "HTTP status matched the expected set", RetentionDays: defaultRetentionDays},
		{Name: MetricBackupAge, Type: metric.TypeGauge, Unit: "s", Description: "Seconds since the last successful backup", RetentionDays: defaultRetentionDays},
		{Name: MetricBackupOK, Type: metric.TypeGauge, Unit: "bool", Description: "Last backup succeeded (1) or not (0)", RetentionDays: defaultRetentionDays},
		{Name: MetricPanelRSS, Type: metric.TypeGauge, Unit: "bytes", Description: "Panel process resident memory (unavailable readings omitted)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelHeap, Type: metric.TypeGauge, Unit: "bytes", Description: "Panel process allocated Go heap", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelGoroutines, Type: metric.TypeGauge, Unit: "count", Description: "Panel process goroutines", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelMainWaitCount, Type: metric.TypeGauge, Unit: "count", Description: "Main pool waits per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelMainWaitMS, Type: metric.TypeGauge, Unit: "ms", Description: "Main pool wait time per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelWriteWaitCount, Type: metric.TypeGauge, Unit: "count", Description: "Metric write pool waits per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelWriteWaitMS, Type: metric.TypeGauge, Unit: "ms", Description: "Metric write pool wait time per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelReadWaitCount, Type: metric.TypeGauge, Unit: "count", Description: "Metric read pool waits per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelReadWaitMS, Type: metric.TypeGauge, Unit: "ms", Description: "Metric read pool wait time per validated sample interval (-1 means unknown)", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelThemeDisk, Type: metric.TypeGauge, Unit: "state", Description: "Last observed default-theme disk cache state; not continuous disk verification", RetentionDays: defaultBuiltinMetricRetentionDays},
		{Name: MetricPanelThemeMemory, Type: metric.TypeGauge, Unit: "bool", Description: "Default-theme in-memory fallback loaded in this process (0 or 1)", RetentionDays: defaultBuiltinMetricRetentionDays},
	}
}
