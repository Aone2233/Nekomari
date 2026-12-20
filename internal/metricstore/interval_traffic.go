package metricstore

import (
	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"math"
	"time"
)

// Missing boot identity is normal on some platforms. Only a positive
// change of identity breaks continuity independently of the counter epoch.
func (previous reportTrafficValues) bootChanged(current string) bool {
	return current != "" && previous.bootIDHash != "" && current != previous.bootIDHash
}

// Each interval is assigned to its ending sample. Never bridge restart,
// unknown epoch, collection failure, reset or a missing reporting window.
func appendIntervalPoints(points []metric.Point, report v2.Report, previous reportTrafficValues) []metric.Point {
	interval := report.SampleIntervalSeconds
	if math.IsNaN(interval) || math.IsInf(interval, 0) || interval < 1 || interval > 300 {
		interval = 5
	}
	gap := report.UpdatedAt.Sub(previous.timestamp)
	// The wire counters are signed. Requiring 0 <= previous <= current
	// rules out a bad baseline and makes both subtractions safe in int64.
	valid := report.CounterEpoch != "" && previous.epoch == report.CounterEpoch &&
		!previous.bootChanged(report.BootIDHash) && !previous.timestamp.IsZero() &&
		gap > 0 && gap <= time.Duration(3*interval*float64(time.Second)) &&
		report.Uptime >= previous.uptime &&
		previous.hasUp && previous.totalUp >= 0 && report.Network.TotalUp >= previous.totalUp &&
		previous.hasDown && previous.totalDown >= 0 && report.Network.TotalDown >= previous.totalDown
	if quality, exists := report.Quality["network"]; exists && quality != "ok" {
		valid = false
	}
	if quality, exists := report.Quality["uptime"]; exists && quality != "ok" {
		valid = false
	}
	flag := 0.0
	if valid {
		flag = 1
		points = append(points,
			metric.Point{MetricName: MetricTrafficIntervalUp, EntityID: report.UUID, Timestamp: report.UpdatedAt, Value: float64(report.Network.TotalUp - previous.totalUp)},
			metric.Point{MetricName: MetricTrafficIntervalDown, EntityID: report.UUID, Timestamp: report.UpdatedAt, Value: float64(report.Network.TotalDown - previous.totalDown)},
		)
	}
	points = append(points, metric.Point{MetricName: MetricTrafficIntervalValid, EntityID: report.UUID, Timestamp: report.UpdatedAt, Value: flag})
	return points
}
