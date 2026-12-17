package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	v2 "github.com/Aone2233/nekomari/agent/protocol/v2"
	"github.com/Aone2233/nekomari/agent/ws"
	"github.com/gorilla/websocket"
)

// G9: the panel attaches a per-dispatch ticket so a delayed result cannot be
// mistaken for the next cycle. The Agent must echo it on every result path.
func pingTicketPair(t *testing.T) (*ws.SafeConn, *websocket.Conn) {
	t.Helper()
	upgraded := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			upgraded <- conn
		}
	}))
	t.Cleanup(srv.Close)
	raw, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	panel := <-upgraded
	if panel == nil {
		t.Fatal("the loopback websocket upgrade failed")
	}
	t.Cleanup(func() { _ = panel.Close() })
	return ws.NewSafeConn(raw), panel
}

type ticketWireResult struct {
	Method string `json:"method"`
	Params struct {
		TaskID uint   `json:"task_id"`
		Role   string `json:"role"`
		Ticket string `json:"ticket"`
	} `json:"params"`
}

func readTicketResult(t *testing.T, panel *websocket.Conn) ticketWireResult {
	t.Helper()
	if err := panel.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var wire ticketWireResult
	if err := panel.ReadJSON(&wire); err != nil {
		t.Fatalf("reading ping result: %v", err)
	}
	if wire.Method != v2.MethodAgentPingResult {
		t.Fatalf("method = %q, want %q", wire.Method, v2.MethodAgentPingResult)
	}
	return wire
}

func TestAgentEchoesFanoutTicketOnMainAndReferenceResults(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		for {
			conn, err := target.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	addr := target.Addr().String()

	for _, attempts := range []int{1, 2} {
		client, panel := pingTicketPair(t)
		params := v2.PingParams{
			TaskID: 42, Type: "tcp", Target: addr, Reference: addr,
			ProbeAttempts: attempts, ProbeTimeoutMS: 500, Ticket: "cycle-7",
		}
		NewPingTaskWithParams(client, params)
		roles := make(map[string]int, 2)
		for i := 0; i < 2; i++ {
			wire := readTicketResult(t, panel)
			if wire.Params.TaskID != 42 {
				t.Fatalf("attempts=%d task_id = %d, want 42", attempts, wire.Params.TaskID)
			}
			if wire.Params.Ticket != "cycle-7" {
				t.Fatalf("attempts=%d role=%q ticket = %q, want cycle-7", attempts, wire.Params.Role, wire.Params.Ticket)
			}
			roles[wire.Params.Role]++
		}
		if roles[""] != 1 || roles["reference"] != 1 {
			t.Fatalf("attempts=%d roles = %v, want one main and one reference result", attempts, roles)
		}
	}
}

func TestAgentEchoesFanoutTicketOnHTTPResult(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()
	_, port, err := net.SplitHostPort(target.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	client, panel := pingTicketPair(t)
	runPingTaskConfig(client, v2.PingParams{
		TaskID: 9, Type: "http", Target: "http://127.0.0.1:" + port,
		ProbeAttempts: 1, ProbeTimeoutMS: 2000, Ticket: "cycle-http",
	})
	wire := readTicketResult(t, panel)
	if wire.Params.TaskID != 9 || wire.Params.Ticket != "cycle-http" {
		t.Fatalf("http result = %+v, want task 9 with ticket cycle-http", wire.Params)
	}
}
