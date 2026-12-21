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
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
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
