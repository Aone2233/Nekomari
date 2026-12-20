package metricstore

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

// appendReportMetricPoints 把一次上报的指标点直接追加到批次缓冲区。
//
// 流量有两个量，语义不同，各自按正确的方式映射：
//
//   - `net.total.*` 是内核自开机累计（单调）。原样存入，是唯一适合取差值的对象。
//   - `traffic.*` 是自计费周期重置日以来的累计（跨周期归零，**不是**计数器）。原样存入，
//     读取方取最后值；对它求和会得到"累计值 × 采样次数"，取差会把整个累计当成一次增量 ——
//     后者正是 41 GB 单点幻影的成因。
//
// 新探针未配置 `--month-rotate` 时将周期质量标记为未知，不写入伪零值。
// 缺少质量标志的旧上报保持兼容，其历史语义不可据此确认为有效周期统计。
func appendReportMetricPoints(points []metric.Point, report v2.Report) []metric.Point {
	entityID := report.UUID
	ts := report.UpdatedAt
	qualityOK := func(key string) bool {
		q, exists := report.Quality[key]
		return !exists || q == "ok"
	}
	add := func(name, quality string, value float64) {
		if qualityOK(quality) {
			points = append(points, metric.Point{MetricName: name, EntityID: entityID, Timestamp: ts, Value: value})
		}
	}
	add(MetricCPU, "cpu", report.CPU.Usage)
	add(MetricRAM, "ram", float64(report.Ram.Used))
	add(MetricSwap, "swap", float64(report.Swap.Used))
	add(MetricLoad, "load", report.Load.Load1)
	add(MetricDisk, "disk", float64(report.Disk.Used))
	add(MetricNetIn, "net_rate", float64(report.Network.Down))
	add(MetricNetOut, "net_rate", float64(report.Network.Up))
	add(MetricNetTotalUp, "network", float64(report.Network.TotalUp))
	add(MetricNetTotalDown, "network", float64(report.Network.TotalDown))
	add(MetricTrafficUp, "traffic_cycle", float64(report.Network.CycleUp))
	add(MetricTrafficDown, "traffic_cycle", float64(report.Network.CycleDown))
	add(MetricProcess, "process", float64(report.Process))
	add(MetricConnections, "connections", float64(report.Connections.TCP))
	add(MetricConnectionsUDP, "connections", float64(report.Connections.UDP))
	if report.CPU.IntervalSeconds > 0 && qualityOK("cpu") {
		points = append(points, metric.Point{MetricName: MetricCPUInterval, EntityID: entityID, Timestamp: ts, Value: report.CPU.IntervalSeconds})
	}
	if report.CPU.Cgroup != nil && qualityOK("cgroup") {
		cg := report.CPU.Cgroup
		if cg.UsagePercent != nil {
			points = append(points, metric.Point{MetricName: MetricCPUCgroupUsage, EntityID: entityID, Timestamp: ts, Value: *cg.UsagePercent})
		}
		if cg.QuotaCores != nil {
			points = append(points, metric.Point{MetricName: MetricCPUCgroupQuota, EntityID: entityID, Timestamp: ts, Value: *cg.QuotaCores})
		}
		if cg.ThrottledSecondsTotal != nil {
			points = append(points, metric.Point{MetricName: MetricCPUCgroupThrottled, EntityID: entityID, Timestamp: ts, Value: *cg.ThrottledSecondsTotal})
		}
	}
	if qualityOK("ram") {
		for name, value := range map[string]*int64{
			MetricRAMAvailable: report.Ram.Available, MetricRAMCached: report.Ram.Cached,
			MetricRAMBuffers: report.Ram.Buffers, MetricRAMZswap: report.Ram.Zswap,
		} {
			if value != nil {
				points = append(points, metric.Point{MetricName: name, EntityID: entityID, Timestamp: ts, Value: float64(*value)})
			}
		}
	}
	if qualityOK("disk") {
		for _, mount := range report.Disk.Mounts {
			tags := map[string]string{
				"mountpoint": mount.Mountpoint, "device": mount.Device, "fstype": mount.FSType,
			}
			points = append(points,
				metric.Point{MetricName: MetricDiskMountUsed, EntityID: entityID, Timestamp: ts, Value: float64(mount.Used), Tags: tags},
				metric.Point{MetricName: MetricDiskMountTotal, EntityID: entityID, Timestamp: ts, Value: float64(mount.Total), Tags: tags},
			)
		}
	}
	if report.Network.TCPOutSegs != nil && qualityOK("network") {
		points = append(points, metric.Point{MetricName: MetricTCPOutSegs, EntityID: entityID, Timestamp: ts, Value: float64(*report.Network.TCPOutSegs)})
	}
	if report.Network.TCPRetransSegs != nil && qualityOK("network") {
		points = append(points, metric.Point{MetricName: MetricTCPRetransSegs, EntityID: entityID, Timestamp: ts, Value: float64(*report.Network.TCPRetransSegs)})
	}
	if report.Network.TCPRetransPercent != nil && qualityOK("net_rate") {
		points = append(points, metric.Point{MetricName: MetricTCPRetransPct, EntityID: entityID, Timestamp: ts, Value: *report.Network.TCPRetransPercent})
	}
	// The wire decoder cannot distinguish an omitted uptime field from zero,
	// even if a malformed report claims quality=ok. Treat both as unknown.
	quality, hasQuality := report.Quality["uptime"]
	if report.Uptime > 0 && (!hasQuality || quality == "ok") {
		points = append(points, metric.Point{MetricName: MetricUptime, EntityID: entityID, Timestamp: ts, Value: float64(report.Uptime)})
	}
	// 备份新鲜度：仅在 agent 配置了状态文件时上报，避免给未使用该功能的
	// 部署凭空写入零值序列（那样会让图表显示成「备份一直是 0 秒前」）。
	if report.Backup != nil {
		points = append(points,
			metric.Point{MetricName: MetricBackupAge, EntityID: entityID, Timestamp: ts, Value: float64(report.Backup.AgeSeconds)},
			metric.Point{MetricName: MetricBackupOK, EntityID: entityID, Timestamp: ts, Value: float64(report.Backup.Ok)},
		)
	}
	if quality, exists := report.Quality["gpu"]; report.GPU == nil || (exists && quality != "ok") {
		return points
	}
	points = append(points, metric.Point{MetricName: MetricGPU, EntityID: entityID, Timestamp: ts, Value: report.GPU.AverageUsage})
	for deviceIndex, gpu := range report.GPU.DetailedInfo {
		tags := map[string]string{
			"device_index": strconv.Itoa(deviceIndex),
			"device_name":  gpu.Name,
		}
		points = append(points,
			metric.Point{MetricName: MetricGPUMem, EntityID: entityID, Timestamp: ts, Value: float64(gpu.MemoryUsed), Tags: tags},
			metric.Point{MetricName: MetricGPUMemTotal, EntityID: entityID, Timestamp: ts, Value: float64(gpu.MemoryTotal), Tags: tags},
			metric.Point{MetricName: MetricGPUDeviceUsage, EntityID: entityID, Timestamp: ts, Value: gpu.Utilization, Tags: tags},
			metric.Point{MetricName: MetricGPUTemp, EntityID: entityID, Timestamp: ts, Value: float64(gpu.Temperature), Tags: tags},
		)
	}
	return points
}

func latestReportCounter(ctx context.Context, s *metric.Store, metricName, entityID string, before time.Time) (int64, bool, error) {
	point, ok, err := s.LatestBefore(ctx, metricName, entityID, before)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, nil
	}
	return int64(point.Value), true, nil
}

// latestReportValue reads the latest retained value of a per-node metric
// before a boundary, without a counter cast. It is how the restart detector
// restores its baseline after a panel restart.
func latestReportValue(ctx context.Context, s *metric.Store, metricName, entityID string, before time.Time) (float64, bool, error) {
	point, ok, err := s.LatestBefore(ctx, metricName, entityID, before)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, nil
	}
	return point.Value, true, nil
}

// validReportUptime mirrors the uptime acceptance rule in appendReportMetricPoints so
// the restart detector never counts a sample the writer itself rejected.
func validReportUptime(report v2.Report) bool {
	quality, hasQuality := report.Quality["uptime"]
	return report.Uptime > 0 && (!hasQuality || quality == "ok")
}

// GetLatestTrafficBefore returns the latest retained upload/download counters
// before a boundary, transparently reading raw points or rollup summaries.
func GetLatestTrafficBefore(ctx context.Context, entityIDs []string, before time.Time) (map[string]models.Record, error) {
	s := GetStore()
	if s == nil {
		return nil, fmt.Errorf("metric store not enabled")
	}
	result := make(map[string]models.Record, len(entityIDs))
	for _, entityID := range entityIDs {
		if entityID == "" {
			continue
		}
		up, hasUp, err := latestReportCounter(ctx, s, MetricNetTotalUp, entityID, before)
		if err != nil {
			return nil, err
		}
		down, hasDown, err := latestReportCounter(ctx, s, MetricNetTotalDown, entityID, before)
		if err != nil {
			return nil, err
		}
		if !hasUp && !hasDown {
			continue
		}
		result[entityID] = models.Record{
			Client:       entityID,
			Time:         before.UTC().Add(-time.Nanosecond),
			NetTotalUp:   up,
			NetTotalDown: down,
		}
	}
	return result, nil
}

// maxResetAwareDelta is the largest per-sample increase accepted when a
// counter appears to reset. A "reset" whose current value is larger than this
// is treated as jitter of a still-huge counter, not a wrap or reboot leftover.
const maxResetAwareDelta int64 = 64 << 30

// TrafficCounterDelta returns a reset-aware increase between two cumulative
// traffic counters. After a wrap or reboot, the current counter is the new
// increase. A tiny dip of a TB-scale counter is not a reset: counting the
// still-huge current value would inject a multi-terabyte spike.
func TrafficCounterDelta(current, previous int64) int64 {
	if current < 0 || previous < 0 {
		return 0
	}
	if current >= previous {
		return current - previous
	}
	if current > maxResetAwareDelta {
		return 0
	}
	return current
}

func deleteReportTrafficState(entityID string) {
	reportTrafficStates.Delete(entityID)
}

func clearReportTrafficStates() {
	reportTrafficStates.Range(func(key, _ any) bool {
		reportTrafficStates.Delete(key)
		return true
	})
}
