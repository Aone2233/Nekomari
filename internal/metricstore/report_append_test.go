package metricstore

import (
	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"testing"
	"time"
)

// Standalone fixtures use a fresh slice. Production appends to the shared batch.
func reportMetricPoints(r v2.Report) []metric.Point { return appendReportMetricPoints(nil, r) }
func reportIntervalPoints(r v2.Report, p reportTrafficValues) []metric.Point {
	return appendIntervalPoints(nil, r, p)
}

func BenchmarkReportBatchMapping(b *testing.B) {
	base := time.Unix(1700000000, 0)
	p := reportTrafficValues{timestamp: base, totalUp: 100, totalDown: 200, hasUp: true, hasDown: true, epoch: "a", uptime: 100}
	r := v2.Report{UUID: "synthetic", UpdatedAt: base.Add(5 * time.Second), CounterEpoch: "a", SampleIntervalSeconds: 5, Uptime: 105, Network: v2.NetworkReport{TotalUp: 250, TotalDown: 300}, Quality: map[string]string{"network": "ok", "uptime": "ok", "cpu": "ok", "ram": "ok", "traffic_cycle": "unknown", "net_rate": "ok", "disk": "ok"}}
	const batch = 128
	b.ReportAllocs()
	for b.Loop() {
		points := make([]metric.Point, 0, batch*20)
		for range batch {
			points = appendReportMetricPoints(points, r)
			points = appendIntervalPoints(points, r, p)
		}
		if len(points) != batch*16 || points[len(points)-1].Value != 1 {
			b.Fatal(len(points))
		}
	}
}
