package api

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var prometheusNamePattern = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

// The spec table is the export's contract; the store's definition table is the
// metrics' contract. This test is the seam between them: a renamed metric, a
// retyped metric or a typo in a storage key must fail here rather than surface
// as a silently empty Grafana panel.
func TestPrometheusMetricSpecsMatchBuiltinDefinitions(t *testing.T) {
	definitions := make(map[string]metric.Definition)
	for _, definition := range metricstore.BuiltinDefinitions() {
		definitions[definition.Name] = definition
	}

	seen := make(map[string]string)
	for _, spec := range prometheusAllMetricSpecs() {
		if !prometheusNamePattern.MatchString(spec.Name) {
			t.Errorf("metric name %q is not a valid Prometheus name", spec.Name)
		}
		if !strings.HasPrefix(spec.Name, "nekomari_") {
			t.Errorf("metric name %q is outside the nekomari_ namespace", spec.Name)
		}
		if previous, duplicate := seen[spec.Name]; duplicate {
			t.Errorf("metric name %q is declared twice (keys %q and %q)", spec.Name, previous, spec.Key)
		}
		seen[spec.Name] = spec.Key

		definition, ok := definitions[spec.Key]
		if !ok {
			t.Errorf("spec %q names a storage metric %q that the definition table does not create", spec.Name, spec.Key)
			continue
		}
		wantCounter := definition.Type == metric.TypeCounter
		if wantCounter != spec.Counter {
			t.Errorf("spec %q says counter=%v, the definition table types %q as %v", spec.Name, spec.Counter, spec.Key, definition.Type)
		}
		if spec.Counter && !strings.HasSuffix(spec.Name, "_total") {
			t.Errorf("counter %q must end in _total", spec.Name)
		}
		if !spec.Counter && strings.HasSuffix(spec.Name, "_total") {
			t.Errorf("gauge %q must not end in _total", spec.Name)
		}
	}
}

// The table above accepts a wrong key that exists and has the right type. That is how receive came
// to export the uploaded bytes and transmit the downloaded ones.
//
// So this goes by the values. One report, one probe and one sample of the panel pass through the
// panel's own writers with a different number in every field, and each has to come out under the
// name that says what it is.
func TestPrometheusExportsEachFieldUnderItsOwnName(t *testing.T) {
	initWSOriginTestConfig(t)
	previousDSN, _ := config.GetAs[string](metricstore.MetricDBDSNKey)
	if err := config.Set(metricstore.MetricDBDSNKey, "file:prometheus_fields?mode=memory&cache=shared"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := metricstore.CloseStoreContext(context.Background()); err != nil {
			t.Error(err)
		}
		_ = config.Set(metricstore.MetricDBDSNKey, previousDSN)
	})
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}

	node, now := uuid.NewString(), time.Now().UTC()
	restarts := 40.0
	report := v2.Report{
		UUID: node, UpdatedAt: now, BootIDHash: "boot", Uptime: 37, Process: 38,
		CPU: v2.CPUReport{Usage: 1.5, IntervalSeconds: 2.5, Cgroup: &v2.CgroupCPUReport{
			UsagePercent: new(3.5), QuotaCores: new(4.5), ThrottledSecondsTotal: new(5.5),
		}},
		Ram: v2.RamReport{
			Total: 6, Used: 7, Available: new(int64(8)), Cached: new(int64(9)), Buffers: new(int64(10)), Zswap: new(int64(11)),
		},
		Swap: v2.RamReport{Total: 12, Used: 13},
		Load: v2.LoadReport{Load1: 14.5, Load5: 15.5, Load15: 16.5},
		Disk: v2.DiskReport{Total: 17, Used: 18, Mounts: []v2.DiskMountReport{{Mountpoint: "/", Total: 19, Used: 20}}},
		Network: v2.NetworkReport{
			Up: 21, Down: 22, TotalUp: 23, TotalDown: 24, CycleUp: 25, CycleDown: 26,
			TCPOutSegs: new(uint64(27)), TCPRetransSegs: new(uint64(28)), TCPRetransPercent: new(29.5),
		},
		Connections: v2.ConnectionsReport{TCP: 30, UDP: 31},
		GPU: &v2.GPUDetailReport{Count: 1, AverageUsage: 32.5, DetailedInfo: []v2.GPUDeviceInfo{
			{Name: "gpu", MemoryTotal: 33, MemoryUsed: 34, Utilization: 35.5, Temperature: 36},
		}},
		Backup: &v2.BackupReport{AgeSeconds: 39, Ok: 1},
	}
	probe := models.PingRecord{
		Client: node, TaskId: 1, Time: now, Value: 41, ValueUS: 41500,
		Attempts: 42, Success: 43, LossPct: 44.5, MinUS: 45500, AvgUS: 46500, MaxUS: 47500, JitterUS: 48500,
		HTTP: &models.PingHTTPObservation{
			DNSUS: new(int64(49500)), TCPUS: new(int64(50500)), TLSUS: new(int64(51500)), TTFBUS: new(int64(52500)),
			TotalUS: new(int64(53500)), StatusCode: new(204), Redirects: new(54), TLSExpiryDays: new(55.5),
			Reachable: new(true), Available: new(false),
		},
	}
	unknown := models.PingRecord{Client: node, TaskId: 2, Time: now, ProbeStatus: "unknown"}
	panel := metricstore.PanelSample{At: now, RSSBytes: 56, HeapBytes: 57, Goroutines: 58}

	ctx := t.Context()
	if _, err := metricstore.WriteIngestReport(ctx, metricstore.IngestReport{Report: report, Restarts: &restarts}); err != nil {
		t.Fatal(err)
	}
	for _, record := range []models.PingRecord{probe, unknown} {
		if err := metricstore.WritePingRecord(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if err := metricstore.WritePanelSample(ctx, panel); err != nil {
		t.Fatal(err)
	}

	milliseconds := func(us int64) float64 { return float64(us) / 1000 }
	network, gpu, mount, http := report.Network, report.GPU.DetailedInfo[0], report.Disk.Mounts[0], probe.HTTP
	want := map[string]float64{
		"nekomari_cpu_usage_percent":                 report.CPU.Usage,
		"nekomari_cpu_cgroup_usage_percent":          *report.CPU.Cgroup.UsagePercent,
		"nekomari_cpu_cgroup_quota_cores":            *report.CPU.Cgroup.QuotaCores,
		"nekomari_cpu_cgroup_throttled_seconds":      *report.CPU.Cgroup.ThrottledSecondsTotal,
		"nekomari_memory_used_bytes":                 float64(report.Ram.Used),
		"nekomari_memory_available_bytes":            float64(*report.Ram.Available),
		"nekomari_memory_cached_bytes":               float64(*report.Ram.Cached),
		"nekomari_swap_used_bytes":                   float64(report.Swap.Used),
		"nekomari_disk_used_bytes":                   float64(report.Disk.Used),
		"nekomari_disk_mount_used_bytes":             float64(mount.Used),
		"nekomari_disk_mount_total_bytes":            float64(mount.Total),
		"nekomari_load_average":                      report.Load.Load1,
		"nekomari_network_receive_bytes_per_second":  float64(network.Down),
		"nekomari_network_transmit_bytes_per_second": float64(network.Up),
		"nekomari_network_receive_bytes_total":       float64(network.TotalDown),
		"nekomari_network_transmit_bytes_total":      float64(network.TotalUp),
		"nekomari_traffic_cycle_receive_bytes":       float64(network.CycleDown),
		"nekomari_traffic_cycle_transmit_bytes":      float64(network.CycleUp),
		"nekomari_tcp_out_segments_total":            float64(*network.TCPOutSegs),
		"nekomari_tcp_retransmit_segments_total":     float64(*network.TCPRetransSegs),
		"nekomari_tcp_retransmit_percent":            *network.TCPRetransPercent,
		"nekomari_processes":                         float64(report.Process),
		"nekomari_connections_tcp":                   float64(report.Connections.TCP),
		"nekomari_connections_udp":                   float64(report.Connections.UDP),
		"nekomari_uptime_seconds":                    float64(report.Uptime),
		"nekomari_restarts_total":                    restarts,
		"nekomari_gpu_usage_percent":                 report.GPU.AverageUsage,
		"nekomari_gpu_device_usage_percent":          gpu.Utilization,
		"nekomari_gpu_memory_used_bytes":             float64(gpu.MemoryUsed),
		"nekomari_gpu_memory_total_bytes":            float64(gpu.MemoryTotal),
		"nekomari_gpu_temperature_celsius":           float64(gpu.Temperature),
		"nekomari_ping_latency_milliseconds":         milliseconds(probe.ValueUS),
		"nekomari_ping_jitter_milliseconds":          milliseconds(probe.JitterUS),
		"nekomari_ping_loss_percent":                 probe.LossPct,
		"nekomari_ping_attempts":                     float64(probe.Attempts),
		"nekomari_ping_successes":                    float64(probe.Success),
		"nekomari_ping_unknown":                      1,
		"nekomari_http_status_code":                  float64(*http.StatusCode),
		"nekomari_http_duration_milliseconds":        milliseconds(*http.TotalUS),
		"nekomari_http_ttfb_milliseconds":            milliseconds(*http.TTFBUS),
		"nekomari_http_dns_milliseconds":             milliseconds(*http.DNSUS),
		"nekomari_http_tcp_milliseconds":             milliseconds(*http.TCPUS),
		"nekomari_http_tls_milliseconds":             milliseconds(*http.TLSUS),
		"nekomari_http_redirects":                    float64(*http.Redirects),
		"nekomari_http_tls_expiry_days":              *http.TLSExpiryDays,
		"nekomari_http_reachable":                    1,
		"nekomari_http_available":                    0,
		"nekomari_backup_age_seconds":                float64(report.Backup.AgeSeconds),
		"nekomari_backup_ok":                         float64(report.Backup.Ok),
		"nekomari_panel_rss_bytes":                   float64(panel.RSSBytes),
		"nekomari_panel_heap_alloc_bytes":            float64(panel.HeapBytes),
		"nekomari_panel_goroutines":                  float64(panel.Goroutines),
	}
	// Two names with the same value could be swapped without this test noticing. Only those that
	// answer yes or no may share theirs.
	names := make(map[float64]string, len(want))
	for name, value := range want {
		if other, taken := names[value]; taken && value > 1 {
			t.Errorf("%s and %s both expect %v", name, other, value)
		}
		names[value] = name
	}

	samples, err := collectPrometheusSamples(ctx, metricstore.GetStore(), []models.Client{{UUID: node}}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]float64, len(samples))
	for _, sample := range samples {
		if _, twice := got[sample.Name]; twice {
			t.Errorf("%s has more than one series", sample.Name)
		}
		got[sample.Name] = sample.Value
	}
	for _, spec := range prometheusAllMetricSpecs() {
		expected, known := want[spec.Name]
		if !known {
			t.Errorf("%s: this test does not say what it has to be", spec.Name)
		} else if value, exported := got[spec.Name]; !exported || value != expected {
			t.Errorf("%s = %v (exported: %v), want %v", spec.Name, value, exported, expected)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d metrics were exported, want %d", len(got), len(want))
	}
}

func TestRenderPrometheusPinsDocument(t *testing.T) {
	samples := []prometheusSample{
		{
			Name: "nekomari_cpu_usage_percent", Help: "CPU usage percentage", Type: "gauge",
			Labels: []prometheusLabel{{Name: "node", Value: "node-a"}, {Name: "node_name", Value: "alpha"}},
			Value:  12.5,
		},
	}
	got := renderPrometheus(samples, "1.8.25")

	want := `# HELP nekomari_build_info Version of the running Nekomari panel.
# TYPE nekomari_build_info gauge
nekomari_build_info{version="1.8.25"} 1
# HELP nekomari_cpu_usage_percent CPU usage percentage
# TYPE nekomari_cpu_usage_percent gauge
nekomari_cpu_usage_percent{node="node-a",node_name="alpha"} 12.5
`
	if got != want {
		t.Fatalf("unexpected document:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// A scrape with no samples still answers, and it still answers with the build
// metric: "the store is empty" and "the endpoint is broken" must not look the
// same to an operator reading a scrape error panel.
func TestRenderPrometheusWithNoSamples(t *testing.T) {
	got := renderPrometheus(nil, "1.8.25")
	if !strings.Contains(got, `nekomari_build_info{version="1.8.25"} 1`) {
		t.Fatalf("build metric missing from %q", got)
	}
	if strings.Count(got, "\n") != 3 {
		t.Fatalf("expected exactly the three build_info lines, got %q", got)
	}
}

func TestRenderPrometheusEscapesLabelValuesAndSorts(t *testing.T) {
	samples := []prometheusSample{
		{
			Name: "nekomari_disk_mount_used_bytes", Type: "gauge",
			Labels: []prometheusLabel{
				{Name: "node", Value: "b"},
				{Name: "mountpoint", Value: "/data \"quoted\"\\path\nline"},
			},
			Value: 2,
		},
		{
			Name: "nekomari_disk_mount_used_bytes", Type: "gauge",
			Labels: []prometheusLabel{
				{Name: "node", Value: "a"},
				{Name: "mountpoint", Value: "/"},
			},
			Value: 1,
		},
	}
	got := renderPrometheus(samples, "x")

	first := strings.Index(got, `node="a"`)
	second := strings.Index(got, `node="b"`)
	if first < 0 || second < 0 || first > second {
		t.Fatalf("samples are not sorted by label values:\n%s", got)
	}
	if !strings.Contains(got, `mountpoint="/data \"quoted\"\\path\nline"`) {
		t.Fatalf("label value was not escaped as the exposition format requires:\n%s", got)
	}
	// One TYPE line per family, and the family appears before its samples.
	if strings.Count(got, "# TYPE nekomari_disk_mount_used_bytes gauge") != 1 {
		t.Fatalf("expected one TYPE line per family:\n%s", got)
	}
	if strings.Count(got, "# HELP nekomari_disk_mount_used_bytes") != 0 {
		t.Fatalf("a sample without HELP text must not emit a HELP line:\n%s", got)
	}
}

func TestFormatPrometheusValue(t *testing.T) {
	cases := []struct {
		value float64
		want  string
	}{
		{12.5, "12.5"},
		{0, "0"},
		{-0.25, "-0.25"},
		{1e9, "1e+09"},
	}
	for _, c := range cases {
		if got := formatPrometheusValue(c.value); got != c.want {
			t.Errorf("formatPrometheusValue(%v) = %q, want %q", c.value, got, c.want)
		}
	}
	// NaN and the infinities have names in the exposition format; Go's %g would
	// also print NaN, but an explicit branch keeps the intent readable.
	if got := formatPrometheusValue(math.NaN()); got != "NaN" {
		t.Errorf("NaN rendered as %q", got)
	}
	if got := formatPrometheusValue(math.Inf(1)); got != "+Inf" {
		t.Errorf("+Inf rendered as %q", got)
	}
	if got := formatPrometheusValue(math.Inf(-1)); got != "-Inf" {
		t.Errorf("-Inf rendered as %q", got)
	}
}

func TestAuthorizePrometheusScrape(t *testing.T) {
	cases := []struct {
		name       string
		principal  *rpc.Principal
		wantStatus int
	}{
		{"anonymous", rpc.NewAnonymousPrincipal(), 401},
		{"nil", nil, 401},
		{"api key with the scope", rpc.NewScopedAPIKeyPrincipal("k1", []string{rpc.ScopeDiagnostics}), 0},
		{"api key without the scope", rpc.NewScopedAPIKeyPrincipal("k2", []string{rpc.ScopeNodesRead}), 403},
		{"ungranted api key", rpc.NewAPIKeyPrincipal(), 403},
		{"viewer session", rpc.NewUserPrincipalWithRole("u1", rpc.RoleViewer), 0},
		{"admin session", rpc.NewUserPrincipalWithRole("u2", rpc.RoleAdmin), 0},
		{"agent token", rpc.NewAgentPrincipal("node-a"), 403},
	}
	for _, c := range cases {
		status, _ := authorizePrometheusScrape(c.principal)
		if status != c.wantStatus {
			t.Errorf("%s: status = %d, want %d", c.name, status, c.wantStatus)
		}
	}
}

// Tags become labels, and a tag must never overwrite node identity: a stored
// tag called "node" would otherwise let a metric rewrite which node it belongs
// to, which is the one claim a scrape makes about provenance.
func TestAppendPrometheusTagLabels(t *testing.T) {
	labels := appendPrometheusTagLabels(
		[]prometheusLabel{{Name: "node", Value: "node-a"}},
		map[string]string{
			"task_id":    "7",
			"node":       "spoofed",
			"device-ix":  "0",
			"1st":        "x",
			"mountpoint": "/var/lib",
		},
	)

	got := make(map[string]string, len(labels))
	for _, label := range labels {
		got[label.Name] = label.Value
	}
	want := map[string]string{
		"node":       "node-a",
		"task":       "7",
		"tag_node":   "spoofed",
		"device_ix":  "0",
		"tag_1st":    "x",
		"mountpoint": "/var/lib",
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("label %q = %q, want %q (all: %v)", name, got[name], value, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected labels: %v", got)
	}
}

func TestPrometheusSeriesKeySeparatesTags(t *testing.T) {
	base := metric.AggregatePoint{MetricName: "disk.mount.used", EntityID: "node-a", Tags: map[string]string{"mountpoint": "/"}}
	other := metric.AggregatePoint{MetricName: "disk.mount.used", EntityID: "node-a", Tags: map[string]string{"mountpoint": "/data"}}
	if prometheusSeriesKey(base) == prometheusSeriesKey(other) {
		t.Fatal("two mounts of one node collapsed into one series")
	}
	if prometheusSeriesKey(base) != prometheusSeriesKey(metric.AggregatePoint{
		MetricName: "disk.mount.used", EntityID: "node-a", Tags: map[string]string{"mountpoint": "/"},
	}) {
		t.Fatal("the same series produced two keys")
	}
}

// Integration: the newest point in the window wins, a series older than the
// lookback is absent, tags become labels, and the panel's own metrics carry no
// node label.
//
// Fixtures are imported as rollup buckets rather than appended as live samples:
// the live path only admits points in the current minute and refuses a
// timestamp older than the series baseline, which cannot express "two buckets,
// the newer one wins" or "this node reported twenty minutes ago".
func TestCollectPrometheusSamplesReadsNewestPointPerSeries(t *testing.T) {
	ctx := context.Background()
	store, err := metric.Open(ctx, metric.SQLite(":memory:", metric.WithMaxOpenConns(1)))
	if err != nil {
		t.Fatalf("open metric store: %v", err)
	}
	defer store.Close()
	if err := metricstore.EnsureBuiltinMetricDefinitions(ctx, store); err != nil {
		t.Fatalf("create metric definitions: %v", err)
	}

	now := time.Now().UTC()
	minute := now.Truncate(time.Minute)

	bucket := func(key, entityID string, tags map[string]string, at time.Time, value float64) metric.PersistedRollup {
		return metric.PersistedRollup{
			MetricName: key, EntityID: entityID, Tags: tags,
			Resolution: time.Minute, Bucket: at,
			Count: 1, Sum: value, SumSq: value * value, Min: value, Max: value,
			FirstValue: value, FirstTime: at, LastValue: value, LastTime: at, CreatedAt: at,
		}
	}
	rollups := []metric.PersistedRollup{
		bucket(metricstore.MetricCPU, "node-a", nil, minute.Add(-2*time.Minute), 12.5),
		bucket(metricstore.MetricCPU, "node-a", nil, minute.Add(-time.Minute), 13.5),
		bucket(metricstore.MetricDiskMountUsed, "node-a", map[string]string{"mountpoint": "/", "device": "/dev/sda1", "fstype": "ext4"}, minute.Add(-time.Minute), 100),
		bucket(metricstore.MetricDiskMountUsed, "node-a", map[string]string{"mountpoint": "/data", "device": "/dev/sda2", "fstype": "ext4"}, minute.Add(-time.Minute), 200),
		bucket(metricstore.MetricPanelGoroutines, metricstore.PanelEntityID, nil, minute.Add(-time.Minute), 42),
		// Outside the lookback: node-b reported, but twenty minutes ago. Exporting
		// it would make a dead node look alive.
		bucket(metricstore.MetricCPU, "node-b", nil, minute.Add(-20*time.Minute), 99),
	}
	if err := store.ImportRollups(ctx, rollups); err != nil {
		t.Fatalf("import rollups: %v", err)
	}

	nodes := []models.Client{
		{UUID: "node-a", Name: "alpha", Group: "edge"},
		{UUID: "node-b", Name: "beta"},
	}
	samples, err := collectPrometheusSamples(ctx, store, nodes, now)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}

	document := renderPrometheus(samples, "test")
	t.Log(document)

	if !strings.Contains(document, `nekomari_cpu_usage_percent{node="node-a",node_name="alpha",group="edge"} 13.5`) {
		t.Errorf("newest CPU sample for node-a missing:\n%s", document)
	}
	if strings.Contains(document, `node="node-b"`) {
		t.Errorf("a sample older than the lookback was exported:\n%s", document)
	}
	if !strings.Contains(document, `mountpoint="/data"`) || !strings.Contains(document, `mountpoint="/"`) {
		t.Errorf("both mounts should be separate series:\n%s", document)
	}
	if !strings.Contains(document, "nekomari_panel_goroutines 42") {
		t.Errorf("panel self metric missing or carrying a node label:\n%s", document)
	}
	for _, line := range strings.Split(document, "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		name := strings.Fields(line)[0]
		name = strings.SplitN(name, "{", 2)[0]
		if !prometheusNamePattern.MatchString(name) {
			t.Errorf("invalid exposure line: %q", line)
		}
	}
}

// The handler's gate is the part a scraped deployment actually depends on: an
// anonymous scrape must be refused before any store work happens, and an
// authorised caller must never be refused. The store path itself is covered by
// the integration test above; this one runs the real wiring.
func TestPrometheusMetricsRefusesAnonymousScrape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	SetPrincipal(c, rpc.NewAnonymousPrincipal())

	PrometheusMetrics(c)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous scrape returned %d, want 401", recorder.Code)
	}
	if got := recorder.Header().Get("WWW-Authenticate"); got == "" {
		t.Fatal("a 401 must carry a WWW-Authenticate challenge")
	}
	if body := recorder.Body.String(); strings.Contains(body, "nekomari_cpu_usage") {
		t.Fatalf("refused scrape leaked metrics: %q", body)
	}
}

func TestPrometheusMetricsAdmitsScopedKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	SetPrincipal(c, rpc.NewScopedAPIKeyPrincipal("k1", []string{rpc.ScopeDiagnostics}))

	PrometheusMetrics(c)

	switch recorder.Code {
	case http.StatusUnauthorized, http.StatusForbidden:
		t.Fatalf("a key with diagnostics:read was refused: %d %s", recorder.Code, recorder.Body.String())
	case http.StatusOK:
		if got := recorder.Header().Get("Content-Type"); got != prometheusContentType {
			t.Fatalf("Content-Type = %q, want %q", got, prometheusContentType)
		}
		if !strings.Contains(recorder.Body.String(), "nekomari_build_info") {
			t.Fatalf("a 200 scrape must carry the build metric: %q", recorder.Body.String())
		}
	default:
		// 503 without an initialised metric store is the correct answer here;
		// the point of this test is that authorization did not stop the request.
		if !strings.Contains(recorder.Body.String(), "metric store") {
			t.Fatalf("unexpected status %d: %q", recorder.Code, recorder.Body.String())
		}
	}
}
