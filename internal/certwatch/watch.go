package certwatch

// certwatch turns "the panel already runs HTTP probes" into "these certificates
// expire in N days".
//
// 数据来源是既有的 http.tls_expiry_days 指标，不新增任何 agent 能力：任何在跑
// HTTP 探测的节点本来就在上报最终叶子证书的剩余天数。缺的从来不是采集，而是
// 把它按「证书」这个维度聚起来看 —— 一个任务一行曲线能看出掉下来，看不出
// "全舰队还有几张证书进了一周"。
//
// 放在 internal/ 而不是 web/rpc/jsonrpc，是因为面板页面和定时告警都要读它，
// 而 jsonrpc 已经导入了 utils/notifier（维护窗口），反过来的导入会成环。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
)

const (
	// Lookback is how far back a reading may be and still describe "now".
	// Certificates change on the scale of days, so an hourly task's newest
	// reading is still current; a day is generous enough that a task scheduled
	// every few hours does not blink out of the table between runs, and short
	// enough that a task removed from a node stops claiming a certificate
	// existed "just now".
	Lookback = 24 * time.Hour
)

// AlertTiers are the remaining-day thresholds an operator is warned at, in days.
// Three tiers rather than one, because "three days left" and "one day left" need
// different reactions, and a single threshold makes both arrive too late.
var AlertTiers = []int{7, 3, 1}

// Row is one certificate observation: which task, on which node, how many days
// are left.
type Row struct {
	TaskID     uint   `json:"task_id"`
	TaskName   string `json:"task_name"`
	Target     string `json:"target"`
	Client     string `json:"client"`
	ClientName string `json:"client_name"`
	// DaysLeft is the agent's own reading of the leaf certificate, not a
	// recomputation: the probe already verified the chain it is reporting on.
	DaysLeft   float64   `json:"days_left"`
	ObservedAt time.Time `json:"observed_at"`
	Tier       string    `json:"tier"`
}

// Tier classifies one reading. "expired" is separate from the numeric tiers
// because "already invalid" is an incident, not a warning.
func Tier(daysLeft float64) string {
	switch {
	case daysLeft <= 0:
		return "expired"
	case daysLeft <= 1:
		return "1"
	case daysLeft <= 3:
		return "3"
	case daysLeft <= 7:
		return "7"
	default:
		return "ok"
	}
}

// TierDays bucketises a reading for alert de-duplication: the narrowest declared
// tier it falls in, with an expired certificate counted as the narrowest one.
func TierDays(daysLeft float64) (int, bool) {
	if daysLeft > float64(AlertTiers[0]) {
		return 0, false
	}
	for i := len(AlertTiers) - 1; i >= 0; i-- {
		if daysLeft <= float64(AlertTiers[i]) {
			return AlertTiers[i], true
		}
	}
	return AlertTiers[len(AlertTiers)-1], true
}

// Rows reads the newest certificate reading per (node, task) from the metric
// store. One query for the whole fleet: a per-task read would make the admin
// page open an HTTP request per certificate.
func Rows(ctx context.Context, store *metric.Store, tasks []models.PingTask, nodes []models.Client, now time.Time) ([]Row, error) {
	if store == nil {
		return nil, fmt.Errorf("metric store is not initialized")
	}

	taskByID := make(map[string]models.PingTask, len(tasks))
	for _, task := range tasks {
		taskByID[strconv.FormatUint(uint64(task.Id), 10)] = task
	}
	nodeByUUID := make(map[string]models.Client, len(nodes))
	entityIDs := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node.UUID == "" {
			continue
		}
		nodeByUUID[node.UUID] = node
		entityIDs = append(entityIDs, node.UUID)
	}
	if len(entityIDs) == 0 {
		return nil, nil
	}

	start := now.Add(-Lookback)
	// The store decides which tier can answer this window: asking for our own
	// bucket width picks a resolution that may not exist and reads back nothing.
	// The coarsest tier that spans a day is also the right shape here — the answer
	// wanted is "the newest value per series", not a curve.
	interval := store.CompatibleSeriesInterval(start, now, time.Minute)
	loaded, err := store.SeriesBatch(ctx, metric.BatchSeriesQuery{
		Specs: []metric.BatchSeriesSpec{{
			MetricName:     metricstore.MetricHTTPTLSExpiryDays,
			Aggregations:   []metric.Aggregation{metric.AggLast},
			Interval:       interval,
			PreserveSeries: true,
		}},
		EntityIDs: entityIDs,
		Start:     start,
		End:       now,
		Order:     metric.OrderAsc,
	}, now)
	if err != nil {
		return nil, err
	}

	newest := make(map[string]metric.AggregatePoint)
	for _, point := range loaded.Values[metricstore.MetricHTTPTLSExpiryDays][metric.AggLast] {
		key := point.EntityID + "\x00" + point.Tags["task_id"]
		if previous, ok := newest[key]; ok && !point.Bucket.After(previous.Bucket) {
			continue
		}
		newest[key] = point
	}

	rows := make([]Row, 0, len(newest))
	for _, point := range newest {
		task, ok := taskByID[point.Tags["task_id"]]
		if !ok {
			// The task was deleted while its samples are still inside the
			// lookback window. A certificate row with no task to act on would be
			// a row nobody can fix, so it is dropped rather than shown.
			continue
		}
		row := Row{
			TaskID:     task.Id,
			TaskName:   task.Name,
			Target:     task.Target,
			Client:     point.EntityID,
			DaysLeft:   point.Value,
			ObservedAt: point.Bucket,
			Tier:       Tier(point.Value),
		}
		if node, ok := nodeByUUID[point.EntityID]; ok {
			row.ClientName = node.Name
		}
		rows = append(rows, row)
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].DaysLeft != rows[j].DaysLeft {
			return rows[i].DaysLeft < rows[j].DaysLeft
		}
		if rows[i].ClientName != rows[j].ClientName {
			return rows[i].ClientName < rows[j].ClientName
		}
		return rows[i].TaskID < rows[j].TaskID
	})
	return rows, nil
}
