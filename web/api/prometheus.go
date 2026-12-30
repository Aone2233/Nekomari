package api

// prometheus.go
//
// /metrics exports the panel's own metric store in the Prometheus text
// exposition format, so an existing Prometheus, VictoriaMetrics or Grafana
// Agent can scrape it. It is an export path, not a second query engine: the
// store keeps owning writes, rollups and retention, and nothing here computes a
// value the store did not already store.
//
// 设计约束（改之前先读）：
//
//   - 一次 scrape 是一次批量 rollup 查询，不是每个序列一次查询。按序列查会
//     在 200 节点时把 scrape 变成数千次 SQL，而 scrape 是每分钟都要发生的。
//   - 名字、类型必须对得上 `internal/metricstore` 的定义表。测试对照
//     `metricstore.BuiltinDefinitions()`，不另抄一份表，否则两边会各自漂移。
//   - 标签只有两个来源：节点身份（uuid / 名字 / 分组 / 隐藏）和存储里已有的
//     tags（挂载点、GPU 设备、ping 任务）。这个端点不新增语义，只搬运。
//   - 只导出"最新值"。Prometheus 自己负责时间维度；在这里补历史等于把面板的
//     保留策略重新实现一遍，而且会和它的降采样结论打架。

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/utils"
	"github.com/gin-gonic/gin"
)

const (
	prometheusContentType = "text/plain; version=0.0.4; charset=utf-8"

	// prometheusLookback is the window a scrape reads. It has to be longer than
	// both the default report interval (10s) and the shortest ping cycle (60s),
	// otherwise a healthy node whose sample did not land in this exact second
	// would drop out of the export and read as missing instrumentation.
	prometheusLookback = 5 * time.Minute

	// prometheusSeriesInterval is the output bucket width. One minute is the
	// store's finest rollup unit: narrower would claim precision the rollup does
	// not have, wider could merge a restart into one bucket.
	prometheusSeriesInterval = time.Minute
)

// prometheusMetricSpec maps one stored metric to one exported name. The names
// follow Prometheus convention (base unit, `_total` for counters) rather than
// carrying the storage key through: storage keys are dotted and include units
// such as `_ms`, which is not what a Grafana user expects to type.
type prometheusMetricSpec struct {
	// Name is the exported metric name.
	Name string
	// Key is the stored metric name.
	Key string
	// Counter decides the `# TYPE` line. A counter name must end in `_total`.
	Counter bool
}

// prometheusNodeMetricSpecs are per-node series: every sample carries the node
// labels. Multi-series metrics keep their storage tags as labels (mountpoint,
// device, task).
var prometheusNodeMetricSpecs = []prometheusMetricSpec{
	{Name: "nekomari_cpu_usage_percent", Key: metricstore.MetricCPU},
	{Name: "nekomari_cpu_cgroup_usage_percent", Key: metricstore.MetricCPUCgroupUsage},
	{Name: "nekomari_cpu_cgroup_quota_cores", Key: metricstore.MetricCPUCgroupQuota},
	// Gauges, not counters: the store types both of these as gauges, and the
	// type table — not this list — owns that decision. A scrape that disagreed
	// with the store would make `rate()` wrong in a way nobody could see.
	{Name: "nekomari_cpu_cgroup_throttled_seconds", Key: metricstore.MetricCPUCgroupThrottled},
	{Name: "nekomari_memory_used_bytes", Key: metricstore.MetricRAM},
	{Name: "nekomari_memory_available_bytes", Key: metricstore.MetricRAMAvailable},
	{Name: "nekomari_memory_cached_bytes", Key: metricstore.MetricRAMCached},
	{Name: "nekomari_swap_used_bytes", Key: metricstore.MetricSwap},
	{Name: "nekomari_disk_used_bytes", Key: metricstore.MetricDisk},
	{Name: "nekomari_disk_mount_used_bytes", Key: metricstore.MetricDiskMountUsed},
	{Name: "nekomari_disk_mount_total_bytes", Key: metricstore.MetricDiskMountTotal},
	{Name: "nekomari_load_average", Key: metricstore.MetricLoad},
	// Receive is what the node downloads, transmit what it uploads. The store says in/out for
	// the rates and down/up for the totals.
	{Name: "nekomari_network_receive_bytes_per_second", Key: metricstore.MetricNetIn},
	{Name: "nekomari_network_transmit_bytes_per_second", Key: metricstore.MetricNetOut},
	{Name: "nekomari_network_receive_bytes_total", Key: metricstore.MetricNetTotalDown, Counter: true},
	{Name: "nekomari_network_transmit_bytes_total", Key: metricstore.MetricNetTotalUp, Counter: true},
	// Billing-cycle totals, not monotonic: they reset on the configured cycle
	// day, so they stay gauges and keep "cycle" in the name. `rate()` on them
	// would be wrong by construction.
	{Name: "nekomari_traffic_cycle_receive_bytes", Key: metricstore.MetricTrafficDown},
	{Name: "nekomari_traffic_cycle_transmit_bytes", Key: metricstore.MetricTrafficUp},
	{Name: "nekomari_tcp_out_segments_total", Key: metricstore.MetricTCPOutSegs, Counter: true},
	{Name: "nekomari_tcp_retransmit_segments_total", Key: metricstore.MetricTCPRetransSegs, Counter: true},
	{Name: "nekomari_tcp_retransmit_percent", Key: metricstore.MetricTCPRetransPct},
	{Name: "nekomari_processes", Key: metricstore.MetricProcess},
	{Name: "nekomari_connections_tcp", Key: metricstore.MetricConnections},
	{Name: "nekomari_connections_udp", Key: metricstore.MetricConnectionsUDP},
	{Name: "nekomari_uptime_seconds", Key: metricstore.MetricUptime},
	{Name: "nekomari_restarts_total", Key: metricstore.MetricRestarts, Counter: true},
	{Name: "nekomari_gpu_usage_percent", Key: metricstore.MetricGPU},
	{Name: "nekomari_gpu_device_usage_percent", Key: metricstore.MetricGPUDeviceUsage},
	{Name: "nekomari_gpu_memory_used_bytes", Key: metricstore.MetricGPUMem},
	{Name: "nekomari_gpu_memory_total_bytes", Key: metricstore.MetricGPUMemTotal},
	{Name: "nekomari_gpu_temperature_celsius", Key: metricstore.MetricGPUTemp},
	{Name: "nekomari_ping_latency_milliseconds", Key: metricstore.MetricPingLatency},
	{Name: "nekomari_ping_jitter_milliseconds", Key: metricstore.MetricPingJitter},
	{Name: "nekomari_ping_loss_percent", Key: metricstore.MetricPingLossPct},
	{Name: "nekomari_ping_attempts", Key: metricstore.MetricPingAttempts},
	{Name: "nekomari_ping_successes", Key: metricstore.MetricPingSuccess},
	{Name: "nekomari_ping_unknown", Key: metricstore.MetricPingUnknown},
	{Name: "nekomari_http_status_code", Key: metricstore.MetricHTTPStatus},
	{Name: "nekomari_http_duration_milliseconds", Key: metricstore.MetricHTTPTotal},
	{Name: "nekomari_http_ttfb_milliseconds", Key: metricstore.MetricHTTPTTFB},
	{Name: "nekomari_http_dns_milliseconds", Key: metricstore.MetricHTTPDNS},
	{Name: "nekomari_http_tcp_milliseconds", Key: metricstore.MetricHTTPTCP},
	{Name: "nekomari_http_tls_milliseconds", Key: metricstore.MetricHTTPTLS},
	{Name: "nekomari_http_redirects", Key: metricstore.MetricHTTPRedirects},
	{Name: "nekomari_http_tls_expiry_days", Key: metricstore.MetricHTTPTLSExpiryDays},
	{Name: "nekomari_http_reachable", Key: metricstore.MetricHTTPReachable},
	{Name: "nekomari_http_available", Key: metricstore.MetricHTTPAvailable},
	{Name: "nekomari_backup_age_seconds", Key: metricstore.MetricBackupAge},
	{Name: "nekomari_backup_ok", Key: metricstore.MetricBackupOK},
}

// prometheusPanelMetricSpecs describe the panel process itself, so a scrape has
// something to say before any node reports. They carry no node label: the panel
// is not one of the nodes it monitors.
var prometheusPanelMetricSpecs = []prometheusMetricSpec{
	{Name: "nekomari_panel_rss_bytes", Key: metricstore.MetricPanelRSS},
	{Name: "nekomari_panel_heap_alloc_bytes", Key: metricstore.MetricPanelHeap},
	{Name: "nekomari_panel_goroutines", Key: metricstore.MetricPanelGoroutines},
}

// PrometheusMetrics serves GET /metrics.
//
// Auth is deliberate: the payload names every node and every monitored target,
// so an anonymous scrape is refused. Prometheus sends `Authorization: Bearer`,
// which IdentifyPrincipal already reads, so a scoped API key needs no new
// configuration; a signed-in session works for a browser or curl check.
func PrometheusMetrics(c *gin.Context) {
	principal := GetPrincipal(c)
	if principal == nil {
		principal = IdentifyPrincipal(c)
	}
	if status, message := authorizePrometheusScrape(principal); status != 0 {
		c.Header("WWW-Authenticate", `Bearer realm="nekomari metrics"`)
		c.Header("Cache-Control", "no-store")
		c.String(status, message+"\n")
		return
	}

	store := metricstore.GetStore()
	if store == nil {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusServiceUnavailable, "metric store is not initialized\n")
		return
	}

	nodes, err := clients.GetAllClientBasicInfo()
	if err != nil {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusInternalServerError, "failed to list nodes\n")
		return
	}

	now := time.Now().UTC()
	samples, err := collectPrometheusSamples(c.Request.Context(), store, nodes, now)
	if err != nil {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusInternalServerError, "failed to query the metric store\n")
		return
	}

	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", prometheusContentType)
	c.String(http.StatusOK, renderPrometheus(samples, utils.CurrentVersion))
}

// authorizePrometheusScrape returns (0, "") for an allowed caller, or the HTTP
// status and message to answer with.
//
// A viewer session is allowed on purpose: every staff tier can already read the
// node list, and panel self-metrics are less sensitive than that. An API key is
// not role-based, so it needs the explicit scope — the same reasoning as the
// tier audit that moved credential reads to an allowlist rather than a role
// label.
func authorizePrometheusScrape(p *rpc.Principal) (int, string) {
	switch {
	case p == nil || p.Type == rpc.PrincipalAnonymous:
		return http.StatusUnauthorized, "metrics require an API key with the diagnostics:read scope, or a signed-in session"
	case p.Type == rpc.PrincipalAPIKey:
		if !p.HasScope(rpc.ScopeDiagnostics) {
			return http.StatusForbidden, "this API key lacks the diagnostics:read scope"
		}
		return 0, ""
	case p.Type == rpc.PrincipalUser:
		return 0, ""
	default:
		// An agent token must never read the panel's view of the fleet: it is a
		// per-node credential, and this endpoint is fleet-wide.
		return http.StatusForbidden, "agent credentials cannot read panel metrics"
	}
}

// prometheusLabel is one rendered label pair.
type prometheusLabel struct {
	Name  string
	Value string
}

// prometheusSample is one rendered series value.
type prometheusSample struct {
	Name   string
	Help   string
	Type   string
	Labels []prometheusLabel
	Value  float64
}

// collectPrometheusSamples runs at most two rollup queries (nodes, panel) and
// returns one sample per stored series with its newest point in the window.
func collectPrometheusSamples(ctx context.Context, store *metric.Store, nodes []models.Client, now time.Time) ([]prometheusSample, error) {
	byUUID := make(map[string]models.Client, len(nodes))
	entityIDs := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node.UUID == "" {
			continue
		}
		byUUID[node.UUID] = node
		entityIDs = append(entityIDs, node.UUID)
	}

	samples := make([]prometheusSample, 0, len(prometheusNodeMetricSpecs)*len(entityIDs)+len(prometheusPanelMetricSpecs))

	nodePoints, err := latestPrometheusPoints(ctx, store, prometheusNodeMetricSpecs, entityIDs, now)
	if err != nil {
		return nil, err
	}
	for _, spec := range prometheusNodeMetricSpecs {
		for _, point := range nodePoints[spec.Key] {
			labels := make([]prometheusLabel, 0, 4+len(point.Tags))
			labels = append(labels, prometheusLabel{Name: "node", Value: point.EntityID})
			if node, ok := byUUID[point.EntityID]; ok {
				labels = append(labels,
					prometheusLabel{Name: "node_name", Value: node.Name},
					prometheusLabel{Name: "group", Value: node.Group},
				)
				if node.Hidden {
					labels = append(labels, prometheusLabel{Name: "hidden", Value: "true"})
				}
			}
			labels = appendPrometheusTagLabels(labels, point.Tags)
			samples = append(samples, prometheusSample{
				Name: spec.Name, Help: "", Type: prometheusTypeOf(spec),
				Labels: labels, Value: point.Value,
			})
		}
	}

	panelPoints, err := latestPrometheusPoints(ctx, store, prometheusPanelMetricSpecs, []string{metricstore.PanelEntityID}, now)
	if err != nil {
		return nil, err
	}
	for _, spec := range prometheusPanelMetricSpecs {
		for _, point := range panelPoints[spec.Key] {
			samples = append(samples, prometheusSample{
				Name: spec.Name, Type: prometheusTypeOf(spec),
				Value: point.Value,
			})
		}
	}

	attachPrometheusHelp(samples)
	return samples, nil
}

// latestPrometheusPoints turns a metric spec list into newest-point-per-series.
//
// Ordering is decided by comparing buckets rather than by trusting the query
// order: the rollup path may return several backing tiers, and "the first row
// wins" is only true for one of them.
func latestPrometheusPoints(ctx context.Context, store *metric.Store, specs []prometheusMetricSpec, entityIDs []string, now time.Time) (map[string][]metric.AggregatePoint, error) {
	out := make(map[string][]metric.AggregatePoint, len(specs))
	if len(specs) == 0 || len(entityIDs) == 0 {
		return out, nil
	}

	batchSpecs := make([]metric.BatchSeriesSpec, 0, len(specs))
	for _, spec := range specs {
		batchSpecs = append(batchSpecs, metric.BatchSeriesSpec{
			MetricName:     spec.Key,
			Aggregations:   []metric.Aggregation{metric.AggLast},
			Interval:       prometheusSeriesInterval,
			PreserveSeries: true,
		})
	}

	loaded, err := store.SeriesBatch(ctx, metric.BatchSeriesQuery{
		Specs:     batchSpecs,
		EntityIDs: entityIDs,
		Start:     now.Add(-prometheusLookback),
		End:       now,
		Order:     metric.OrderAsc,
	}, now)
	if err != nil {
		return nil, err
	}

	for _, spec := range specs {
		bySeries := make(map[string]metric.AggregatePoint)
		for _, point := range loaded.Values[spec.Key][metric.AggLast] {
			key := prometheusSeriesKey(point)
			if previous, ok := bySeries[key]; ok && !point.Bucket.After(previous.Bucket) {
				continue
			}
			bySeries[key] = point
		}
		if len(bySeries) == 0 {
			continue
		}
		points := make([]metric.AggregatePoint, 0, len(bySeries))
		for _, point := range bySeries {
			points = append(points, point)
		}
		sort.Slice(points, func(i, j int) bool {
			return prometheusSeriesKey(points[i]) < prometheusSeriesKey(points[j])
		})
		out[spec.Key] = points
	}
	return out, nil
}

// prometheusSeriesKey identifies one stored series: entity plus its tags.
func prometheusSeriesKey(point metric.AggregatePoint) string {
	if len(point.Tags) == 0 {
		return point.EntityID + "\x00"
	}
	keys := make([]string, 0, len(point.Tags))
	for key := range point.Tags {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(point.EntityID)
	for _, key := range keys {
		b.WriteString("\x00")
		b.WriteString(key)
		b.WriteString("=")
		b.WriteString(point.Tags[key])
	}
	return b.String()
}

// appendPrometheusTagLabels maps storage tags to labels. `task_id` becomes
// `task` because that is the name a query writer types; every other key is
// sanitized in place so a future tag cannot produce an invalid exposition line.
func appendPrometheusTagLabels(labels []prometheusLabel, tags map[string]string) []prometheusLabel {
	if len(tags) == 0 {
		return labels
	}
	keys := make([]string, 0, len(tags))
	for key := range tags {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		name := prometheusLabelName(key)
		if name == "" {
			continue
		}
		switch name {
		case "node", "node_name", "group", "hidden":
			// A tag must never overwrite node identity.
			name = "tag_" + name
		case "task_id":
			name = "task"
		}
		labels = append(labels, prometheusLabel{Name: name, Value: tags[key]})
	}
	return labels
}

// prometheusLabelName sanitizes one tag key into a valid label name.
func prometheusLabelName(key string) string {
	var b strings.Builder
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			if b.Len() == 0 {
				b.WriteString("tag_")
			}
			b.WriteRune(r)
		default:
			b.WriteString("_")
		}
	}
	return b.String()
}

func prometheusTypeOf(spec prometheusMetricSpec) string {
	if spec.Counter {
		return "counter"
	}
	return "gauge"
}

// attachPrometheusHelp fills each sample's HELP text from the metric store's own
// definition, so the export describes the same metric the panel draws. A metric
// with no definition keeps an empty HELP; renderPrometheus then omits the line
// rather than inventing a description.
func attachPrometheusHelp(samples []prometheusSample) {
	descriptions := make(map[string]string, len(prometheusNodeMetricSpecs)+len(prometheusPanelMetricSpecs))
	for _, definition := range metricstore.BuiltinDefinitions() {
		descriptions[definition.Name] = definition.Description
	}
	help := make(map[string]string, len(descriptions))
	for _, spec := range prometheusAllMetricSpecs() {
		if text, ok := descriptions[spec.Key]; ok {
			help[spec.Name] = text
		}
	}
	for i := range samples {
		samples[i].Help = help[samples[i].Name]
	}
}

// prometheusAllMetricSpecs is the node list followed by the panel list, in the
// order they are declared: the export's families follow declaration order for
// reading, and rendering sorts by name.
func prometheusAllMetricSpecs() []prometheusMetricSpec {
	specs := make([]prometheusMetricSpec, 0, len(prometheusNodeMetricSpecs)+len(prometheusPanelMetricSpecs))
	specs = append(specs, prometheusNodeMetricSpecs...)
	specs = append(specs, prometheusPanelMetricSpecs...)
	return specs
}

// renderPrometheus writes the text exposition format. Families are emitted in
// name order with one HELP/TYPE pair each, and samples inside a family in label
// order, so two scrapes of the same data are byte-identical — a test can then
// pin the whole document instead of a subset.
func renderPrometheus(samples []prometheusSample, version string) string {
	var b strings.Builder
	b.WriteString("# HELP nekomari_build_info Version of the running Nekomari panel.\n")
	b.WriteString("# TYPE nekomari_build_info gauge\n")
	b.WriteString("nekomari_build_info{version=")
	b.WriteString(quotePrometheusLabelValue(version))
	b.WriteString("} 1\n")

	sorted := append([]prometheusSample(nil), samples...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		return prometheusLabelKey(sorted[i].Labels) < prometheusLabelKey(sorted[j].Labels)
	})

	current := ""
	for _, sample := range sorted {
		if sample.Name != current {
			current = sample.Name
			if sample.Help != "" {
				fmt.Fprintf(&b, "# HELP %s %s\n", sample.Name, escapePrometheusHelp(sample.Help))
			}
			fmt.Fprintf(&b, "# TYPE %s %s\n", sample.Name, sample.Type)
		}
		b.WriteString(sample.Name)
		if len(sample.Labels) > 0 {
			b.WriteString("{")
			for i, label := range sample.Labels {
				if i > 0 {
					b.WriteString(",")
				}
				b.WriteString(label.Name)
				b.WriteString("=")
				b.WriteString(quotePrometheusLabelValue(label.Value))
			}
			b.WriteString("}")
		}
		b.WriteString(" ")
		b.WriteString(formatPrometheusValue(sample.Value))
		b.WriteString("\n")
	}
	return b.String()
}

func prometheusLabelKey(labels []prometheusLabel) string {
	var b strings.Builder
	for _, label := range labels {
		b.WriteString(label.Name)
		b.WriteString("=")
		b.WriteString(label.Value)
		b.WriteString("\x00")
	}
	return b.String()
}

// quotePrometheusLabelValue escapes a label value per the exposition format.
func quotePrometheusLabelValue(value string) string {
	var b strings.Builder
	b.WriteString("\"")
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString("\\\\")
		case '"':
			b.WriteString("\\\"")
		case '\n':
			b.WriteString("\\n")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("\"")
	return b.String()
}

// escapePrometheusHelp escapes HELP text: only backslash and newline are
// special there, a quote is not.
func escapePrometheusHelp(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// formatPrometheusValue renders a float. NaN and the infinities have names in
// the exposition format, and `%g` would print them as `NaN`/`+Inf` anyway, but
// being explicit keeps a negative zero and an exponent from surprising a reader.
func formatPrometheusValue(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "+Inf"
	case math.IsInf(value, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}
