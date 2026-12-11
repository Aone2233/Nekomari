package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/web/connection"
	"github.com/gorilla/websocket"
)

// The panel must ping the Agent: on an idle connection nothing else travels the
// panel-to-Agent direction, which is what a one-way-idle path kills.
func TestStartWSHeartbeatPingsThePeer(t *testing.T) {
	pinged := make(chan struct{}, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer raw.Close()
		stop := startWSHeartbeat(connection.NewSafeConn(raw), 20*time.Millisecond, time.Second)
		defer stop()
		_ = raw.SetReadDeadline(time.Now().Add(2 * time.Second))
		for {
			if _, _, err := raw.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer server.Close()

	url := "ws" + strings.TrimPrefix(server.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	client.SetPingHandler(func(string) error {
		select {
		case pinged <- struct{}{}:
		default:
		}
		return nil
	})
	go func() {
		for {
			if _, _, err := client.ReadMessage(); err != nil {
				return
			}
		}
	}()

	select {
	case <-pinged:
	case <-time.After(3 * time.Second):
		t.Fatal("no ping arrived from the panel side")
	}
}
