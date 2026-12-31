package router

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/rpc"
	agentruntime "github.com/Aone2233/nekomari/web/agent"
	"github.com/Aone2233/nekomari/web/api/client"
)

// An agent says up and down, the store in and out for the rates and up and down for the totals,
// a scrape transmit and receive. This follows the traffic of one node from its report to a scrape.
func TestScrapeKeepsTheDirectionOfTraffic(t *testing.T) {
	p := newNodeTokenPanel(t)
	previousDSN, _ := config.GetAs[string](metricstore.MetricDBDSNKey)
	if err := config.Set(metricstore.MetricDBDSNKey, "file:scrape_direction?mode=memory&cache=shared"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.ResetClientState(p.node.UUID)
		agentruntime.DeleteLatestReport(p.node.UUID)
		_ = metricstore.CloseStoreContext(context.Background())
		_ = config.Set(metricstore.MetricDBDSNKey, previousDSN)
	})
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}

	report := json.RawMessage(`{"jsonrpc": "2.0", "id": 1, "method": "agent.report", "params": {"report": {"network": {
		"up": 7000, "down": 300, "totalUp": 900000, "totalDown": 40000, "cycleUp": 60000, "cycleDown": 5000
	}}}}`)
	sent := p.from(newVisitorAddress(), http.MethodPost, "/api/clients/v2/rpc", http.Header{"Authorization": {"Bearer " + p.node.Token}}, report)
	if sent.Code != http.StatusOK || strings.Contains(sent.Body.String(), `"error"`) {
		t.Fatalf("report: %d %s", sent.Code, sent.Body)
	}

	key, plain, err := apikeys.Create(t.Context(), p.db, "scrape", []string{rpc.ScopeDiagnostics}, nil, 1, p.admin.UUID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(key) })
	status, document := p.request(http.MethodGet, "/metrics", "", plain, nil)
	if status != http.StatusOK {
		t.Fatalf("scrape: %d %s", status, document)
	}
	line := func(prefix string) string {
		t.Helper()
		var found []string
		for line := range strings.Lines(document) {
			if strings.HasPrefix(line, prefix) {
				found = append(found, strings.TrimSpace(line))
			}
		}
		if len(found) != 1 {
			t.Fatalf("%d lines start with %q in\n%s", len(found), prefix, document)
		}
		return found[0]
	}
	for _, want := range []struct {
		name  string
		value float64
		help  string
	}{
		{"nekomari_network_receive_bytes_per_second", 300, "in rate"},
		{"nekomari_network_transmit_bytes_per_second", 7000, "out rate"},
		{"nekomari_network_receive_bytes_total", 40000, "download"},
		{"nekomari_network_transmit_bytes_total", 900000, "upload"},
		{"nekomari_traffic_cycle_receive_bytes", 5000, "download"},
		{"nekomari_traffic_cycle_transmit_bytes", 60000, "upload"},
	} {
		sample := line(want.name + `{node="` + p.node.UUID + `"`)
		value, err := strconv.ParseFloat(sample[strings.LastIndex(sample, " ")+1:], 64)
		if err != nil || value != want.value {
			t.Errorf("%s, want %v", sample, want.value)
		}
		if help := line("# HELP " + want.name + " "); !strings.Contains(help, want.help) {
			t.Errorf("%q does not say %q", help, want.help)
		}
	}
}
