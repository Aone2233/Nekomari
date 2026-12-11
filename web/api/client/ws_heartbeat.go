package client

import (
	"time"

	"github.com/Aone2233/nekomari/web/connection"
	"github.com/gorilla/websocket"
)

const (
	// wsPingInterval is the panel-to-Agent heartbeat. Reports travel from the
	// Agent to the panel; on an idle connection nothing used to travel the other
	// way, and a path that ages out one-way-idle flows then kills the socket. Two
	// CN-to-DE nodes saw "close 1006 (unexpected EOF)" every 26-30 seconds,
	// reconnected, and blinked offline in the panel. A ping every interval keeps
	// both directions alive and gives the read deadline a real signal.
	wsPingInterval = 15 * time.Second
	wsPingWait     = 5 * time.Second
)

// startWSHeartbeat pings the peer every interval until stop is called or a write
// fails, and extends the connection's read deadline on every pong. Call it once
// per connection: WriteControl may run concurrently with the reader, which is
// exactly what this needs.
func startWSHeartbeat(sc *connection.SafeConn, interval, readWait time.Duration) func() {
	raw := sc.GetConn()
	raw.SetPongHandler(func(string) error {
		return raw.SetReadDeadline(time.Now().Add(readWait))
	})

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := raw.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsPingWait)); err != nil {
					return
				}
			}
		}
	}()
	return func() { close(done) }
}
