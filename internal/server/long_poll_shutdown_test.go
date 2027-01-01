package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/lifecycle"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/metric"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agentruntime "github.com/Aone2233/nekomari/web/agent"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/api/client"
	"github.com/gin-gonic/gin"
)

// An agent's long poll waits longer than a stopping server does, and a server that does not
// drain skips every cleanup. Run in a child process because stopping the app is final.
func TestShutdownEndsLongPolls(t *testing.T) {
	const childDir = "NEKOMARI_TEST_LONG_POLL_SHUTDOWN"
	dir := os.Getenv(childDir)
	if dir == "" {
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestShutdownEndsLongPolls$")
		child.Env = append(os.Environ(), childDir+"="+t.TempDir())
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("shutdown with an open long poll: %v\n%s", err, output)
		}
		return
	}

	t.Chdir(dir)
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = filepath.Join(dir, "main.db")
	db := dbcore.GetDBInstance()
	metrics := filepath.Join(dir, "metrics.db")
	if err := config.SetMany(map[string]any{metricstore.MetricDBDriverKey: "sqlite", metricstore.MetricDBDSNKey: metrics}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"polling", "reporting"} {
		if err := db.Create(&models.Client{UUID: id, Token: "fixture-token-" + id}).Error; err != nil {
			t.Fatal(err)
		}
	}

	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	app := New(Options{ListenAddr: address})
	var cleaned []string
	app.addCleanup("database", func(context.Context) error {
		cleaned = append(cleaned, "database")
		return dbcore.Close()
	})
	if err := app.InitStores(); err != nil {
		t.Fatal(err)
	}
	app.addCleanup("first", func(context.Context) error { cleaned = append(cleaned, "first"); return nil })

	// A report that has arrived but is not handled before the server stops.
	held, release := make(chan struct{}), make(chan struct{})
	app.engine = gin.New()
	app.engine.Use(api.IdentityMiddleware(), func(c *gin.Context) {
		if c.GetHeader("X-Test-Hold") != "" {
			close(held)
			<-release
		}
	})
	app.engine.POST("/api/clients/v2/rpc", api.RequireRole(api.RoleClient), client.UploadV2RPC)
	stopped := make(chan error, 1)
	go func() { stopped <- app.Run() }()
	for attempt := 0; ; attempt++ {
		conn, err := net.Dial("tcp", address)
		if err == nil {
			_ = conn.Close()
			break
		}
		if attempt > 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	type answer struct {
		status int
		events []v2.Event
		err    error
	}
	post := func(id, method string, params any, hold string) <-chan answer {
		done := make(chan answer, 1)
		go func() {
			var got answer
			defer func() { done <- got }()
			body, err := json.Marshal(v2.Request{JSONRPC: v2.Version, Method: method, Params: params, ID: 1})
			if err != nil {
				got.err = err
				return
			}
			request, err := http.NewRequest(http.MethodPost, "http://"+address+"/api/clients/v2/rpc", bytes.NewReader(body))
			if err != nil {
				got.err = err
				return
			}
			request.Header.Set("Authorization", "Bearer fixture-token-"+id)
			request.Header.Set("X-Test-Hold", hold)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				got.err = err
				return
			}
			defer response.Body.Close()
			var result struct {
				Result struct{ Events []v2.Event }
				Error  *v2.RPCError
			}
			got.status, got.err = response.StatusCode, json.NewDecoder(response.Body).Decode(&result)
			got.events = result.Result.Events
			if result.Error != nil {
				got.err = errors.New(result.Error.Message)
			}
		}()
		return done
	}
	receive := func(what string, done <-chan answer) answer {
		t.Helper()
		select {
		case got := <-done:
			if got.err != nil || got.status != http.StatusOK || got.events == nil {
				t.Fatalf("%s: %+v", what, got)
			}
			return got
		case <-time.After(httpShutdownTimeout / 2):
			t.Fatalf("%s: no answer", what)
			return answer{}
		}
	}

	// While the server runs, a poll waits for an event, and an acknowledged one is gone.
	poll := post("polling", v2.MethodAgentPull, v2.PullParams{}, "")
	select {
	case got := <-poll:
		t.Fatalf("a poll without events did not wait: %+v", got)
	case <-time.After(200 * time.Millisecond):
	}
	event := agentruntime.EnqueueV2Event("polling", v2.MethodAgentExec, "command")
	if got := receive("delivery", poll); len(got.events) != 1 || got.events[0].ID != event.ID {
		t.Fatalf("delivered %+v, want %s", got.events, event.ID)
	}
	poll = post("polling", v2.MethodAgentPull, v2.PullParams{AckEventIDs: []string{event.ID}}, "")
	select {
	case got := <-poll:
		t.Fatalf("a poll that acknowledged its event did not wait: %+v", got)
	case <-time.After(200 * time.Millisecond):
	}
	report := post("reporting", v2.MethodAgentReport, v2.ReportParams{Report: v2.Report{CPU: v2.CPUReport{Usage: 42}}}, "1")
	<-held

	start := time.Now()
	lifecycle.RequestRestart(lifecycle.RestartForBackupRestore)
	if got := receive("the poll of a stopping server", poll); len(got.events) != 0 {
		t.Fatalf("the ended poll got %+v", got.events)
	}
	t.Logf("the poll ended after %v", time.Since(start))
	// The report is handled only now, while the server stops, and is saved all the same.
	close(release)
	receive("a report during the shutdown", report)
	if err := <-stopped; !errors.Is(err, ErrRestartRequested) || time.Since(start) > httpShutdownTimeout/2 {
		t.Fatalf("stopped after %v: %v", time.Since(start), err)
	}
	t.Logf("stopped after %v", time.Since(start))
	if len(cleaned) != 2 || cleaned[0] != "first" || cleaned[1] != "database" {
		t.Fatalf("cleanups that ran: %v", cleaned)
	}

	reopened, err := metric.Open(t.Context(), metric.SQLite(metrics))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	saved := 0
	if _, err := reopened.ExportRollups(t.Context(), metricstore.MetricCPU, 10, func(rows []metric.PersistedRollup) error {
		for _, row := range rows {
			if row.EntityID == "reporting" {
				saved += int(row.Count)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if saved != 1 {
		t.Fatalf("the metric flush saved the report %d times, want once", saved)
	}
}
