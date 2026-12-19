package client

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/connection"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// These tests pin the G5 behaviour the design document relies on: the panel
// negotiates permessage-deflate only for the Agent v2 RPC route, and a report
// frame really is smaller on the TCP wire when it does. report_v2.go upgrades
// with api.UpgradeSafeConn(c, api.EnableWebSocketCompression); compressionRoute
// makes exactly that call so the option under test is the shipped one.

// countingListener counts bytes the server writes after the connection is
// hijacked for WebSocket, which is where frames leave the process. It keeps the
// size of every write as well as the total: the Windows CI job has counted
// 7,039 B and 4,086 B for the same 6,906 B report, so a failure has to say
// which writes it saw rather than only how many bytes they added up to.
type countingListener struct {
	net.Listener
	written *atomic.Int64
	sizes   *writeSizes
}

type writeSizes struct {
	mu   sync.Mutex
	list []int64
}

func (s *writeSizes) add(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.list) < 64 {
		s.list = append(s.list, n)
	}
}

func (s *writeSizes) snapshot() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.list...)
}

// reset starts a new window. It is called from the handler goroutine, after the
// upgrade and before the frame under test, so the HTTP 101 response cannot land
// inside the window: the counter is incremented after net.Conn.Write returns,
// and the client can read the response before that increment is visible, which
// is what made the baseline race the handshake.
func (s *writeSizes) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = s.list[:0]
}

func (l *countingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: conn, written: l.written, sizes: l.sizes}, nil
}

type countingConn struct {
	net.Conn
	written *atomic.Int64
	sizes   *writeSizes
}

func (c *countingConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.written.Add(int64(n))
	c.sizes.add(int64(n))
	return n, err
}

// compressionRoute serves one WebSocket. It writes the fixture frame only after
// the client says "go", zeroing the counter immediately before that write and
// closing wrote immediately after it, so the client's measurement covers exactly
// the frame: no handshake bytes, no close frame, and no read of the counter that
// can happen before the writer's own count is visible.
func compressionRoute(enable bool, payload []byte, written *atomic.Int64, sizes *writeSizes, wrote chan struct{}) gin.HandlerFunc {
	return func(c *gin.Context) {
		var (
			conn *connection.SafeConn
			err  error
		)
		if enable {
			conn, err = api.UpgradeSafeConn(c, api.EnableWebSocketCompression)
		} else {
			conn, err = api.UpgradeSafeConn(c)
		}
		if err != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		written.Store(0)
		sizes.reset()
		_ = conn.WriteMessage(websocket.TextMessage, payload)
		close(wrote)
		// Hold the connection open until the client goes away, so the close frame
		// this handler's deferred Close writes cannot land in the window either.
		_, _, _ = conn.ReadMessage()
	}
}

func startCompressionPanel(t *testing.T, enable bool, payload []byte) (wsURL, origin string, written *atomic.Int64, sizes *writeSizes, wrote <-chan struct{}) {
	t.Helper()
	// The fixture holds no token, so the upgrade's origin check has to pass on
	// that path; the env switch short-circuits it before the config store is read.
	t.Setenv("KOMARI_WS_DISABLE_ORIGIN", "true")
	gin.SetMode(gin.TestMode)
	counter := &atomic.Int64{}
	sizeLog := &writeSizes{}
	signal := make(chan struct{})
	router := gin.New()
	router.GET("/api/clients/v2/rpc", compressionRoute(enable, payload, counter, sizeLog, signal))
	server := httptest.NewUnstartedServer(router)
	server.Listener = &countingListener{Listener: server.Listener, written: counter, sizes: sizeLog}
	server.Start()
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/api/clients/v2/rpc", server.URL, counter, sizeLog, signal
}

// g5Report is one agent.report frame at the size measured for a 64-mount host
// (7,259 B on the wire), so the compression ratio under test is the documented
// shape rather than a synthetic string.
func g5Report(t *testing.T) []byte {
	t.Helper()
	mounts := make([]map[string]string, 0, 64)
	for i := 0; i < 64; i++ {
		mounts = append(mounts, map[string]string{
			"device":     fmt.Sprintf("/dev/nvme%dn1p%d", i/4, i%4+1),
			"mountpoint": fmt.Sprintf("/var/lib/docker/overlay2/%02d/merged", i),
			"fstype":     "ext4",
		})
	}
	quality := make(map[string]string, 14)
	for _, key := range []string{"cpu", "ram", "swap", "load", "disk", "network", "connections",
		"gpu", "uptime", "process", "boot_time", "timezone", "ip", "country"} {
		quality[key] = "ok"
	}
	report := map[string]any{
		"uuid":          "5f2b6c1e-3d4a-4c8b-9f0e-2a1b3c4d5e6f",
		"cpu":           map[string]any{"name": "AMD EPYC 7443P 24-Core Processor", "cores": 48, "arch": "amd64", "usage": 17.35},
		"ram":           map[string]any{"total": 67432136704, "used": 21474836480},
		"swap":          map[string]any{"total": 8589934592, "used": 0},
		"load":          map[string]any{"load1": 0.42, "load5": 0.51, "load15": 0.63},
		"disk":          map[string]any{"total": 536870912000, "used": 128849018880},
		"network":       map[string]any{"up": 1048576, "down": 4194304, "totalUp": 9007199254740993, "totalDown": 36028797018963968},
		"connections":   map[string]any{"tcp": 128, "udp": 12},
		"gpu":           map[string]any{"count": 1, "average_usage": 3.5},
		"uptime":        1234567,
		"process":       231,
		"message":       "",
		"updated_at":    "2026-09-22T10:00:00Z",
		"mounts":        mounts,
		"quality":       quality,
		"counter_epoch": strings.Repeat("a", 64),
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if size := len(payload); size < 6500 || size > 8000 {
		t.Fatalf("fixture report is %d B, want the ~7 KB shape measured on a 64-mount host", size)
	}
	return payload
}

func dialPanell(t *testing.T, wsURL, origin string) (*websocket.Conn, *http.Response) {
	t.Helper()
	dialer := websocket.Dialer{EnableCompression: true}
	// No token on this fixture, so the origin check must pass on Origin alone.
	conn, resp, err := dialer.Dial(wsURL, http.Header{"Origin": {origin}})
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, resp
}

func TestPanelNegotiatesPerMessageDeflateOnlyWhenEnabled(t *testing.T) {
	payload := g5Report(t)
	for _, tc := range []struct {
		name    string
		enable  bool
		wantExt bool
	}{
		{name: "option passed", enable: true, wantExt: true},
		{name: "default upgrader", enable: false, wantExt: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wsURL, origin, _, _, _ := startCompressionPanel(t, tc.enable, payload)
			conn, resp := dialPanell(t, wsURL, origin)
			if resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("status = %d, want 101", resp.StatusCode)
			}
			ext := resp.Header.Get("Sec-WebSocket-Extensions")
			if tc.wantExt {
				if !strings.Contains(ext, "permessage-deflate") {
					t.Fatalf("101 extensions = %q, want permessage-deflate", ext)
				}
			} else if ext != "" {
				t.Fatalf("101 extensions = %q, want none without the option", ext)
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte("go")); err != nil {
				t.Fatal(err)
			}
			_, frame, err := conn.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			if string(frame) != string(payload) {
				t.Fatalf("round trip changed the report: got %d B, want %d B", len(frame), len(payload))
			}
		})
	}
}

func TestReportFrameShrinksOnTheWireWhenNegotiated(t *testing.T) {
	payload := g5Report(t)
	for _, tc := range []struct {
		name   string
		enable bool
	}{
		{name: "negotiated", enable: true},
		{name: "not negotiated", enable: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wsURL, origin, written, sizes, wrote := startCompressionPanel(t, tc.enable, payload)
			conn, _ := dialPanell(t, wsURL, origin)
			if err := conn.WriteMessage(websocket.TextMessage, []byte("go")); err != nil {
				t.Fatal(err)
			}
			if _, _, err := conn.ReadMessage(); err != nil {
				t.Fatal(err)
			}
			// The handler zeroes the counter, writes the frame and only then closes
			// wrote, so this wait is what makes the delta the frame alone instead of
			// "whatever had been counted when the client happened to look".
			<-wrote
			delta := written.Load()
			t.Logf("report %d B, frame bytes on the wire %d (%.1f%%), writes %v",
				len(payload), delta, 100*float64(delta)/float64(len(payload)), sizes.snapshot())
			if tc.enable {
				if limit := int64(len(payload)) * 7 / 10; delta >= limit {
					t.Fatalf("negotiated frame wrote %d B for a %d B report, want < %d B (70%%) (writes %v)", delta, len(payload), limit, sizes.snapshot())
				}
				if delta <= 0 {
					t.Fatalf("negotiated frame counted %d B, want a positive frame size (writes %v)", delta, sizes.snapshot())
				}
			} else {
				// A server frame is unmasked and a 6,906 B payload needs the
				// two-byte extended length, so the wire size is exactly the payload
				// plus a four-byte header. Pinned exactly on purpose: a range that
				// tolerates a control frame or a miscount is what let the Windows
				// job read 7,039 B and 4,086 B for this same report without either
				// number meaning anything.
				want := int64(len(payload)) + 4
				if delta != want {
					t.Fatalf("unnegotiated frame wrote %d B for a %d B report, want exactly %d B (payload plus a four-byte header); writes %v",
						delta, len(payload), want, sizes.snapshot())
				}
			}
		})
	}
}
