package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	flagsPkg "github.com/Aone2233/nekomari/agent/cmd/flags"
	v2 "github.com/Aone2233/nekomari/agent/protocol/v2"
	"github.com/gorilla/websocket"
)

func TestReportDelay(t *testing.T) {
	for _, tc := range []struct {
		seconds float64
		want    time.Duration
	}{
		{0, time.Second}, {math.NaN(), time.Second}, {1.5, 1500 * time.Millisecond}, {5, 5 * time.Second}, {301, 300 * time.Second},
	} {
		cfg := flagsPkg.Config{Interval: tc.seconds}
		if got := cfg.ReportInterval(); got != tc.want {
			t.Errorf("interval(%v)=%v, want %v", tc.seconds, got, tc.want)
		}
	}
	const interval = 1500 * time.Millisecond
	for _, tc := range []struct{ elapsed, want time.Duration }{
		{0, interval}, {25 * time.Millisecond, 1475 * time.Millisecond}, {interval, interval}, {4 * time.Second, interval},
	} {
		if got := nextReportDelay(interval, tc.elapsed); got != tc.want {
			t.Errorf("elapsed=%v delay=%v want %v", tc.elapsed, got, tc.want)
		}
	}
}

// 在子进程运行真实连接循环，避免测试进程泄漏长连接、全局采样状态或后台任务。
func TestConnectionCadence(t *testing.T) {
	const childEndpoint = "NEKOMARI_TIMING_LOOPBACK"
	mode := os.Getenv("NEKOMARI_TIMING_CASE")
	if endpoint := os.Getenv(childEndpoint); endpoint != "" {
		addr, err := netip.ParseAddrPort(strings.TrimPrefix(endpoint, "http://"))
		if err != nil || !addr.Addr().IsLoopback() || !strings.HasPrefix(endpoint, "http://") {
			t.Fatal("loopback required")
		}
		flags.Endpoint = endpoint
		flags.Token = "fixture"
		flags.DisableWebSsh = true
		flags.DisableAutoUpdate = true
		flags.DisableCompression = true
		flags.MonthRotate = 0
		flags.MaxRetries = 0
		flags.ReconnectInterval = 2
		flags.Interval = 60
		switch mode {
		case "fractional":
			flags.Interval = 1.5
		case "normal":
			flags.Interval = 5
		case "fallback":
			flags.Interval = 1
		}
		EstablishWebSocketConnection()
		return
	}
	if mode != "" {
		measureConnection(t, mode)
		return
	}
	for _, name := range []string{"reconnect", "fallback"} {
		t.Run(name, func(t *testing.T) { measureConnection(t, name) })
	}
}

func measureConnection(t *testing.T, mode string) {
	t.Helper()
	timeout, n := 12*time.Second, 2
	if mode == "normal" || mode == "fractional" {
		timeout, n = 145*time.Second, 21
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	reports := make(chan time.Time, 32)
	var connects, posts, heartbeats atomic.Int32
	upgrader := websocket.Upgrader{EnableCompression: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var req struct {
				ID     string
				Method string
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			if req.Method == v2.MethodAgentPull {
				<-r.Context().Done()
				return
			}
			if req.Method == v2.MethodAgentReport {
				posts.Add(1)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%q,"result":{"events":[]}}`, req.ID)
			return
		}
		attempt := connects.Add(1)
		if mode == "fallback" && attempt == 1 {
			http.Error(w, "temporary outage", http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		ping := conn.PingHandler()
		conn.SetPingHandler(func(data string) error { heartbeats.Add(1); return ping(data) })
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg struct{ Method string }
			if json.Unmarshal(data, &msg) == nil && msg.Method == v2.MethodAgentReport {
				select {
				case reports <- time.Now():
				case <-ctx.Done():
					return
				}
				if mode == "reconnect" && attempt == 1 {
					return
				}
			}
		}
	}))
	defer srv.Close()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConnectionCadence$")
	cmd.Env = append(os.Environ(), "NEKOMARI_TIMING_CASE="+mode, "NEKOMARI_TIMING_LOOPBACK="+srv.URL)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	var first, last time.Time
	for i := 0; i < n; i++ {
		select {
		case ts := <-reports:
			if i == 0 {
				first = ts
			}
			last = ts
		case <-ctx.Done():
			t.Fatalf("%s: got %d reports, %d connections and %d POSTs", mode, i, connects.Load(), posts.Load())
		}
	}
	mean := last.Sub(first).Seconds() / float64(n-1)
	t.Logf("%s: intervals=%d mean=%.4fs connections=%d POSTs=%d heartbeats=%d", mode, n-1, mean, connects.Load(), posts.Load(), heartbeats.Load())
	switch mode {
	case "fallback":
		if posts.Load() == 0 || connects.Load() < 2 {
			t.Fatal("must report over POST and return to WebSocket")
		}
	case "reconnect":
		if connects.Load() < 2 || mean > 8 {
			t.Fatal("reconnect waited for the 60-second report interval")
		}
	case "normal", "fractional":
		target := 5.0
		if mode == "fractional" {
			target = 1.5
		}
		if math.Abs(mean-target) > 0.2 || connects.Load() != 1 || (mode == "normal" && heartbeats.Load() < 3) {
			t.Fatal("unexpected cadence or heartbeat")
		}
	default:
		t.Fatalf("unknown test mode %q", mode)
	}
}
