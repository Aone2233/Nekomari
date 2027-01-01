package plugin

import (
	"bytes"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aone2233/nekomari/pkg/jsruntime"
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/gin-gonic/gin"
)

const (
	// streamBufferBytes is how far a streaming client may fall behind before
	// res.write() waits for it.
	streamBufferBytes = 1 << 20
	// responsePieceBytes is how much output goes to the client at a time, so that a
	// slow client still shows progress on a large response.
	responsePieceBytes = 32 << 10
	// clientWriteTimeout is how long a streaming client may take for one piece, and how
	// long a script waits for one that is slow.
	clientWriteTimeout = 30 * time.Second
	// maxClientStall caps how long a script waits for a client that takes nothing.
	maxClientStall = 5 * time.Second
)

// routeResponse is the Go side of one JS response object. The script fills it on the
// plugin's event loop while the request's own goroutine sends it.
type routeResponse struct {
	stopping <-chan struct{} // closed when the plugin is being unloaded
	stall    time.Duration   // how long write waits for a client that takes nothing
	refused  atomic.Bool     // answered by the host because the script was too late

	wake     chan struct{} // there may be something to send
	room     chan struct{} // the client took a piece
	gone     chan struct{} // closed when nothing more can reach the client
	goneOnce sync.Once

	mu         sync.Mutex
	statusCode int
	headers    http.Header
	body       bytes.Buffer // written by the script and not sent yet
	streaming  bool         // send output as it comes
	ready      bool         // streamed output waits to be sent
	ended      bool
}

// newRouteResponse returns an empty response. timeout is the plugin's own: its hooks
// wait that long for their turn, so one stalled client must cost the event loop less.
func newRouteResponse(timeout time.Duration, stopping <-chan struct{}) *routeResponse {
	return &routeResponse{
		stopping:   stopping,
		stall:      min(timeout/3, maxClientStall),
		wake:       make(chan struct{}, 1),
		room:       make(chan struct{}, 1),
		gone:       make(chan struct{}),
		statusCode: http.StatusOK,
		headers:    make(http.Header),
	}
}

func signal(channel chan struct{}) {
	select {
	case channel <- struct{}{}:
	default: // already signalled
	}
}

// abort gives up on the client. The script sees it through res.isAborted(), and send
// does not let the response end as if it were complete.
func (res *routeResponse) abort() {
	res.goneOnce.Do(func() { close(res.gone) })
}

func (res *routeResponse) isAborted() bool {
	select {
	case <-res.gone:
		return true
	case <-res.stopping:
		return true
	default:
		return false
	}
}

func (res *routeResponse) isStreaming() bool {
	res.mu.Lock()
	defer res.mu.Unlock()
	return res.streaming
}

// write adds output and reports whether it can still reach the client. The first
// streaming write also sends the status and headers set so far.
func (res *routeResponse) write(data []byte, streaming bool, status int) bool {
	if !res.waitForRoom() {
		return false
	}
	res.mu.Lock()
	defer res.mu.Unlock()
	if res.ended {
		return false
	}
	if streaming && !res.streaming {
		res.streaming = true
		res.statusCode = status
	}
	_, _ = res.body.Write(data)
	if res.streaming {
		res.ready = true
		signal(res.wake)
	}
	return true
}

// waitForRoom paces a script that streams faster than the client reads. The wait holds
// up everything else the plugin does, so a client that takes nothing, or hardly
// anything, is dropped. What a script writes after the end is ignored and waits for nobody.
func (res *routeResponse) waitForRoom() bool {
	deadline := time.Now().Add(clientWriteTimeout)
	for {
		select {
		case <-res.gone:
			return false
		default:
		}
		res.mu.Lock()
		behind := res.streaming && !res.ended && res.body.Len() > streamBufferBytes
		res.mu.Unlock()
		if !behind {
			return true
		}
		select {
		case <-res.room:
		case <-res.gone:
		case <-res.stopping:
			res.abort() // this output is lost
			return false
		case <-time.After(min(res.stall, time.Until(deadline))):
			res.abort()
		}
	}
}

// end completes the response. Only the first call counts.
func (res *routeResponse) end(data []byte, status int) {
	res.mu.Lock()
	defer res.mu.Unlock()
	if res.ended {
		return
	}
	if !res.streaming {
		res.statusCode = status
	}
	_, _ = res.body.Write(data)
	res.ended = true
	signal(res.wake)
}

// fail completes the response of a handler that threw or rejected. What was not sent
// yet is dropped, because half an answer under an error status helps nobody.
func (res *routeResponse) fail() {
	res.mu.Lock()
	defer res.mu.Unlock()
	if res.ended {
		return
	}
	if !res.streaming {
		res.statusCode = http.StatusInternalServerError
		clear(res.headers)
		res.body.Reset()
		_, _ = res.body.WriteString("plugin route handler failed")
	}
	res.ended = true
	signal(res.wake)
}

// take returns the next piece to send, or ok=false while there is none: output is held
// back until the script ends the response or streams.
func (res *routeResponse) take() (piece []byte, ended, ok bool) {
	res.mu.Lock()
	defer res.mu.Unlock()
	if !res.ended && !res.ready {
		return nil, false, false
	}
	piece = append(piece, res.body.Next(responsePieceBytes)...)
	res.ready = res.body.Len() > 0
	return piece, res.ended, true
}

// start sends the status and headers.
func (res *routeResponse) start(c *gin.Context) {
	res.mu.Lock()
	defer res.mu.Unlock()
	header := c.Writer.Header()
	for name, values := range res.headers {
		if len(values) == 1 && values[0] == "" {
			header.Del(name) // what gin's c.Header does with an empty value
			continue
		}
		header[name] = values
	}
	c.Status(res.statusCode)
}

// send passes the script's output to the client until the response is complete or
// cannot be any more. It runs on the request's goroutine. streamsEnd is closed when the
// server shuts down, which would otherwise wait for a stream that never ends.
//
// If output was refused because the client is too slow, send panics with
// http.ErrAbortHandler: the status is long sent, so only a broken connection (HTTP/1.1) or
// a reset stream (HTTP/2) can tell the client that something is missing.
func (res *routeResponse) send(c *gin.Context, host *jsruntime.Host, streamsEnd <-chan struct{}) {
	client := http.NewResponseController(c.Writer)
	limited := false
	defer func() {
		if limited { // the connection may serve another request
			_ = client.SetWriteDeadline(time.Time{})
		}
	}()
	idle := time.NewTimer(host.Timeout())
	defer idle.Stop()
	started, unflushed := false, false
	refusal, reason := 0, "" // the host's answer if the script has none
	for {
		piece, ended, ok := res.take()
		select {
		case <-res.gone: // looked at after take, so that an end after a refused write is no end
			// The write deadline stays: net/http still flushes before it closes the
			// connection, and the client may have stopped reading again.
			limited = false
			panic(http.ErrAbortHandler)
		default:
		}
		if ok {
			if !started {
				res.start(c)
				started = true
			}
			if !ended {
				limited = client.SetWriteDeadline(time.Now().Add(clientWriteTimeout)) == nil
			} else if limited {
				limited = client.SetWriteDeadline(time.Time{}) != nil
			}
			_, err := c.Writer.Write(piece)
			signal(res.room)
			if ended && len(piece) < responsePieceBytes {
				return
			}
			if err != nil {
				res.abort()
				return
			}
			unflushed = true
			idle.Reset(host.Timeout())
			continue
		}
		if refusal != 0 {
			res.abort()
			if !started {
				res.refused.Store(true)
				c.String(refusal, "plugin route handler %s", reason)
			}
			return
		}
		if unflushed {
			c.Writer.Flush()
			unflushed = false
		}
		select {
		case <-res.wake:
		case <-res.gone:
		case <-c.Request.Context().Done():
			res.abort()
			return
		case <-streamsEnd:
			streamsEnd = nil // an ordinary answer may still finish
			if res.isStreaming() {
				refusal, reason = http.StatusServiceUnavailable, "was stopped"
			}
		case <-host.Closed():
			refusal, reason = http.StatusServiceUnavailable, "was stopped"
		case <-idle.C:
			refusal, reason = http.StatusGatewayTimeout, "timed out"
		}
	}
}

// object builds the response object handed to the script.
func (res *routeResponse) object(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("statusCode", http.StatusOK)
	_ = obj.Set("statusMessage", "")
	_ = obj.Set("streaming", false)
	status := func() int { return statusProperty(obj, http.StatusOK) }
	_ = obj.Set("isAborted", func(goja.FunctionCall) goja.Value { return vm.ToValue(res.isAborted()) })
	_ = obj.Set("setHeader", func(call goja.FunctionCall) goja.Value {
		name, value := http.CanonicalHeaderKey(call.Argument(0).String()), call.Argument(1)
		var values []string
		if err := vm.ExportTo(value, &values); err != nil {
			values = []string{value.String()}
		}
		res.mu.Lock()
		defer res.mu.Unlock()
		if len(values) == 0 {
			delete(res.headers, name)
		} else {
			res.headers[name] = values
		}
		return obj
	})
	_ = obj.Set("getHeader", func(call goja.FunctionCall) goja.Value {
		res.mu.Lock()
		values := append([]string(nil), res.headers.Values(call.Argument(0).String())...)
		res.mu.Unlock()
		switch len(values) {
		case 0:
			return goja.Undefined()
		case 1:
			return vm.ToValue(values[0])
		default:
			return vm.ToValue(values)
		}
	})
	_ = obj.Set("removeHeader", func(call goja.FunctionCall) goja.Value {
		res.mu.Lock()
		defer res.mu.Unlock()
		res.headers.Del(call.Argument(0).String())
		return goja.Undefined()
	})
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		streaming := obj.Get("streaming")
		return vm.ToValue(res.write(contentBytes(vm, call.Argument(0)), streaming != nil && streaming.ToBoolean(), status()))
	})
	_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
		var data []byte
		if value := call.Argument(0); !goja.IsUndefined(value) && !goja.IsNull(value) {
			data = contentBytes(vm, value)
		}
		res.end(data, status())
		return obj
	})
	return obj
}

// contentBytes returns what a script passed as content: the bytes of an ArrayBuffer or a
// typed array such as a Buffer, and any other value as text. The result may share the
// script's memory.
func contentBytes(vm *goja.Runtime, value goja.Value) []byte {
	kind := value.ExportType()
	binary := kind == reflect.TypeFor[goja.ArrayBuffer]()
	if kind != nil && kind.Kind() == reflect.Slice {
		switch kind.Elem().Kind() {
		case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Float32,
			reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float64:
			binary = true
		}
	}
	if binary {
		return buffer.Bytes(vm, value)
	}
	return []byte(value.String())
}

// statusProperty reads statusCode from a script's response object. A value that is no
// final HTTP status would make net/http panic, so it counts as not set.
func statusProperty(obj *goja.Object, fallback int) int {
	if value := obj.Get("statusCode"); value != nil {
		if code := value.ToInteger(); code >= 200 && code <= 999 {
			return int(code)
		}
	}
	return fallback
}

func routeRequest(vm *goja.Runtime, c *gin.Context, body []byte) *goja.Object {
	return requestObject(vm, c.Request, body, routeRequestContext(vm, c))
}
