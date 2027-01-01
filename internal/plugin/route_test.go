package plugin

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/gin-gonic/gin"
)

const allowRoutes = `{"allowRoutes":true,"node":true,"timeout":2}`

// gin hands a context to the next request as soon as the handler returns. A guest's
// request that waited for its turn must not run with the identity of whoever came after.
func TestRouteKeepsItsOwnRequest(t *testing.T) {
	engine := newEngine(t)
	engine.Use(func(c *gin.Context) { c.Set("role", c.GetHeader("X-Role")) })
	startPlugin(t, "demo", allowRoutes, `function load() {
		server.static("/files", "web"); // answers without the event loop
		server.route("GET", "/slow", (req, res) => { console.log("busy"); const end = Date.now() + 400; while (Date.now() < end) {} res.end(); });
		server.route("POST", "/act", (req, res) => {
			console.log("ran as " + req.context.role + " at " + req.url + " with " + req.headers["cookie"] + " and " + req.body);
			res.end();
		});
	}`, "web/a.txt", "file")
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1)) // so that the context is reused at once
	slow := make(chan struct{})
	go func() { defer close(slow); fetch(WrapHandler(engine), "/slow") }()
	waitForLog(t, "demo", "busy")

	ctx, hangUp := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer hangUp()
	guest := httptest.NewRequest(http.MethodPost, "/act", strings.NewReader("a wish")).WithContext(ctx)
	guest.Header.Set("X-Role", "guest")
	WrapHandler(engine).ServeHTTP(httptest.NewRecorder(), guest)
	admin := httptest.NewRequest(http.MethodGet, "/files/a.txt", nil)
	admin.Header.Set("X-Role", "admin")
	admin.Header.Set("Cookie", "session_token=secret")
	WrapHandler(engine).ServeHTTP(httptest.NewRecorder(), admin)

	<-slow
	waitForLog(t, "demo", "ran as")
	if logs := GetLogs("demo"); !strings.Contains(logs, "ran as guest at /act with undefined and a wish") {
		t.Fatalf("the guest's request ran with another one's data:\n%s", logs)
	}
}

func TestRouteResponses(t *testing.T) {
	engine := newEngine(t)
	engine.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store") })
	raw := "\x89P\xff\x00"
	startPlugin(t, "demo", allowRoutes, `
		const bytes = [0x89, 0x50, 0xff, 0];
		const route = (path, handler) => server.route("GET", path, handler);
		function load() {
			route("/bytes", (req, res) => res.end(new Uint8Array(bytes)));
			route("/buffer", (req, res) => { res.write(Buffer.from(bytes)); res.end(); });
			route("/array-buffer", (req, res) => res.end(new Uint8Array(bytes).buffer));
			route("/file", (req, res) => res.end(require("fs").readFileSync("image.png")));
			route("/text", (req, res) => { res.write("héllo "); res.end(42); });
			route("/params", (req, res) => { res.write(new URLSearchParams({ a: "1" })); res.end(new URLSearchParams({ b: "2" })); });
			route("/cookies", (req, res) => { res.setHeader("set-cookie", ["a=1", "b=2"]); res.end(JSON.stringify(res.getHeader("Set-Cookie"))); });
			route("/headers", (req, res) => { res.setHeader("X-A", "1"); res.removeHeader("x-a"); res.setHeader("Cache-Control", ""); res.end(); });
			route("/odd-status", (req, res) => { res.statusCode = null; res.end("ok"); });
			route("/no-status", (req, res) => { res.statusCode = 99999; res.end("ok"); });
			route("/throws", (req, res) => { res.setHeader("X-A", "1"); res.write("half"); throw new Error("thrown"); });
			route("/rejects", async (req, res) => { await null; throw new Error("rejected"); });
			route("/stream", (req, res) => { res.streaming = true; for (const part of "abc") res.write(part); res.end("d"); });
			route("/stream-status", (req, res) => { res.statusCode = 206; res.setHeader("X-A", "1"); res.write("early "); res.streaming = true; res.write("late"); setTimeout(() => res.end(), 20); });
			route("/stream-buffer", (req, res) => { res.streaming = true; const b = Buffer.alloc(2); for (const c of "xyz") { b.fill(c.charCodeAt(0)); res.write(b); } setTimeout(() => res.end(), 20); });
			route("/large", (req, res) => { res.streaming = true; for (let i = 0; i < 40; i++) res.write(String(i % 10).repeat(65536)); res.end("!"); });
		}`, "image.png", raw)
	var large strings.Builder
	for i := range 40 {
		large.WriteString(strings.Repeat(fmt.Sprint(i%10), 65536))
	}
	for path, want := range map[string]struct {
		status  int
		body    string
		headers http.Header
	}{
		"/bytes":         {200, raw, nil},
		"/buffer":        {200, raw, nil},
		"/array-buffer":  {200, raw, nil},
		"/file":          {200, raw, nil},
		"/text":          {200, "héllo 42", nil},
		"/params":        {200, "a=1b=2", nil},
		"/cookies":       {200, `["a=1","b=2"]`, http.Header{"Set-Cookie": {"a=1", "b=2"}}},
		"/headers":       {200, "", http.Header{"X-A": nil, "Cache-Control": nil}},
		"/odd-status":    {200, "ok", nil},
		"/no-status":     {200, "ok", nil},
		"/throws":        {500, "plugin route handler failed", http.Header{"X-A": nil}},
		"/rejects":       {500, "plugin route handler failed", nil},
		"/stream":        {200, "abcd", nil},
		"/stream-status": {206, "early late", http.Header{"X-A": {"1"}}},
		"/stream-buffer": {200, "xxyyzz", nil},
		"/large":         {200, large.String() + "!", nil},
	} {
		start := time.Now()
		got := fetch(WrapHandler(engine), path)
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s took %v", path, took)
		}
		if got.Code != want.status || got.Body.String() != want.body {
			t.Errorf("%s: %d %.80q, want %d %.80q", path, got.Code, got.Body.String(), want.status, want.body)
		}
		for name, values := range want.headers {
			if sent := got.Header().Values(name); !reflect.DeepEqual(append([]string(nil), sent...), append([]string(nil), values...)) {
				t.Errorf("%s: %s = %q, want %q", path, name, sent, values)
			}
		}
	}
	for _, failure := range []string{"thrown", "rejected"} {
		waitForLog(t, "demo", failure)
	}
}

// pipeListener hands out connections that hold no data: a write waits until the other end reads.
type pipeListener chan net.Conn

func (l pipeListener) Accept() (net.Conn, error) {
	if connection, open := <-l; open {
		return connection, nil
	}
	return nil, net.ErrClosed
}
func (l pipeListener) Close() error   { close(l); return nil }
func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// A viewer who stops reading must not hold up everything else the plugin does. The clock of a
// synctest bubble only moves while everything in it waits, so a busy machine, on which the script
// itself takes long, makes no difference to what is measured here. The files stay outside: on
// Windows it can take some tries in real time to remove them.
func TestStalledStreamDoesNotHoldUpThePlugin(t *testing.T) {
	engine := newEngine(t)
	if _, err := InstallZip(pluginPackage(t, "demo", "1.0.0", allowRoutes, `function load() {
		server.route("GET", "/stream", (req, res) => { res.streaming = true; for (let i = 0; i < 64; i++) res.write("x".repeat(65536)); res.end(); });
		server.route("GET", "/other", (req, res) => res.end("ok"));
	}`)); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		if err := SetEnabled("demo", true, true); err != nil {
			t.Fatal(err)
		}
		listener := make(pipeListener)
		server := &http.Server{Handler: WrapHandler(engine)}
		go server.Serve(listener)
		defer server.Close()
		stall := func() {
			viewer, connection := net.Pipe()
			t.Cleanup(func() { viewer.Close() })
			listener <- connection
			if _, err := io.WriteString(viewer, "GET /stream HTTP/1.1\r\nHost: panel\r\n\r\n"); err != nil {
				t.Error(err)
			}
			synctest.Wait() // until the script waits for the viewer
		}

		stall()
		start := time.Now()
		if got := fetch(WrapHandler(engine), "/other"); got.Code != http.StatusOK || got.Body.String() != "ok" {
			t.Errorf("another request: %d %q", got.Code, got.Body.String())
		}
		// Not held up at all would mean that the viewer did not stall the script.
		if held := time.Since(start); held <= 0 || held >= 2*time.Second {
			t.Errorf("another request was held up for %v", held)
		}

		stall()
		start = time.Now()
		if err := SetEnabled("demo", false, false); err != nil || time.Since(start) > 0 {
			t.Errorf("disabling: %v after waiting %v for the viewer", err, time.Since(start))
		}
	})
}

// A viewer who was dropped and reads on must notice that the rest is missing, whatever the
// script does about it. One who was not dropped gets everything, however late.
func TestDroppedStreamDoesNotLookComplete(t *testing.T) {
	engine := newEngine(t)
	if _, err := InstallZip(pluginPackage(t, "demo", "1.0.0", allowRoutes, `function load() {
		const piece = "x".repeat(65536);
		const stream = (res) => { res.streaming = true; for (let i = 0; i < 64; i++) if (!res.write(piece)) return; };
		server.route("GET", "/ends", (req, res) => { stream(res); res.end("the end"); });
		server.route("GET", "/open", (req, res) => stream(res));
		server.route("GET", "/throws", (req, res) => { stream(res); throw new Error("dropped"); });
		server.route("GET", "/sized", (req, res) => { res.setHeader("Content-Length", String(64 * 65536)); stream(res); res.end(); });
		server.route("GET", "/complete", (req, res) => { res.streaming = true; res.write("a"); res.end("x".repeat(2 << 20)); res.write("late"); });
	}`)); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		if err := SetEnabled("demo", true, true); err != nil {
			t.Fatal(err)
		}
		defer SetEnabled("demo", false, false)
		listener := make(pipeListener)
		server := &http.Server{Handler: WrapHandler(engine)}
		go server.Serve(listener)
		defer server.Close()
		for _, path := range []string{"/ends", "/open", "/throws", "/sized", "/complete"} {
			viewer, connection := net.Pipe()
			listener <- connection
			if _, err := io.WriteString(viewer, "GET "+path+" HTTP/1.1\r\nHost: panel\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Second) // longer than the script waits, shorter than one write may take
			response, err := http.ReadResponse(bufio.NewReader(viewer), nil)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			size, err := io.Copy(io.Discard, response.Body)
			if path == "/complete" {
				if size != 1+2<<20 || err != nil {
					t.Errorf("%s: %d bytes, %v", path, size, err)
				}
			} else if size == 0 || size >= 64*65536 || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%s: %d bytes, %v", path, size, err)
			}
			viewer.Close()
		}
	})
}

// The same over real connections, behind the panel's own middleware.
func TestDroppedStreamBreaksTheConnection(t *testing.T) {
	engine := newEngine(t)
	engine.Use(logger.GinLogger(), logger.GinRecovery())
	const pieces = 256
	startPlugin(t, "demo", allowRoutes, fmt.Sprintf(`function load() {
		server.route("GET", "/stream/:protocol", (req, res) => {
			res.streaming = true;
			const piece = "x".repeat(65536);
			for (let i = 0; i < %d; i++) if (!res.write(piece)) { console.log("dropped " + req.url); break; }
			res.end();
		});
	}`, pieces))
	for major, path := range map[int]string{1: "/stream/http1", 2: "/stream/http2"} {
		server := httptest.NewUnstartedServer(HTMLInjectHandler(WrapHandler(engine)))
		// The system would otherwise take much of the response for a viewer who reads nothing.
		server.Config.ConnContext = func(ctx context.Context, connection net.Conn) context.Context {
			if wrapped, ok := connection.(interface{ NetConn() net.Conn }); ok {
				connection = wrapped.NetConn()
			}
			_ = connection.(*net.TCPConn).SetWriteBuffer(64 << 10)
			return ctx
		}
		if major == 2 {
			server.EnableHTTP2 = true
			server.StartTLS()
		} else {
			server.Start()
		}
		defer server.Close()
		client := server.Client()
		client.Timeout = 30 * time.Second
		response, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		waitForLog(t, "demo", "dropped "+path)
		size, err := io.Copy(io.Discard, response.Body)
		if response.ProtoMajor != major || response.StatusCode != http.StatusOK {
			t.Errorf("%s: %s %s", path, response.Proto, response.Status)
		}
		var timeout net.Error
		if err == nil || errors.As(err, &timeout) && timeout.Timeout() || size >= pieces*65536 {
			t.Errorf("%s: %d bytes, %v", path, size, err)
		}
		if major == 1 && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", path, err)
		}
		t.Logf("%s: %d bytes, %v", path, size, err)
	}
}

func TestRequestsEndWithThePlugin(t *testing.T) {
	engine := newEngine(t)
	startPlugin(t, "demo", `{"allowRoutes":true,"timeout":30}`, `function load() {
		server.route("GET", "/waiting", () => console.log("waiting"));
		server.route("GET", "/streaming", (req, res) => { res.streaming = true; res.write("a"); console.log("streaming"); });
	}`)
	answers := make(chan string, 2)
	for _, path := range []string{"/waiting", "/streaming"} {
		go func() {
			got := fetch(WrapHandler(engine), path)
			answers <- fmt.Sprintf("%s: %d %s", path, got.Code, got.Body.String())
		}()
		waitForLog(t, "demo", path[1:])
	}
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case got := <-answers:
			if got != "/waiting: 503 plugin route handler was stopped" && got != "/streaming: 200 a" {
				t.Error(got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a request goes on although its plugin is gone")
		}
	}
}

// The server waits for open requests before it stops, and a stream may never end.
func TestEndStreamsEndsOnlyStreams(t *testing.T) {
	engine := newEngine(t)
	startPlugin(t, "demo", `{"allowRoutes":true,"timeout":30}`, `function load() {
		server.route("GET", "/forever", (req, res) => { res.streaming = true; res.write("a"); console.log("streaming"); });
		server.route("GET", "/soon", (req, res) => { console.log("working"); setTimeout(() => res.end("done"), 300); });
	}`)
	forever, soon := make(chan string, 1), make(chan string, 1)
	go func() { forever <- fetch(WrapHandler(engine), "/forever").Body.String() }()
	go func() { soon <- fetch(WrapHandler(engine), "/soon").Body.String() }()
	waitForLog(t, "demo", "streaming")
	waitForLog(t, "demo", "working")
	EndStreams()
	EndStreams() // once is enough, twice does no harm
	for name, answer := range map[string]chan string{"a": forever, "done": soon} {
		select {
		case got := <-answer:
			if got != name {
				t.Errorf("got %q, want %q", got, name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the response %q goes on", name)
		}
	}
}

// Without its plugin an address is what it was before, for the panel and for others.
func TestPathsOfAGonePlugin(t *testing.T) {
	engine := newEngine(t)
	engine.NoRoute(func(c *gin.Context) { c.String(http.StatusOK, "home") })
	expect := func(when string, answers map[string]string) {
		t.Helper()
		for path, want := range answers {
			got := fetch(WrapHandler(engine), path)
			if answer := fmt.Sprintf("%d %s", got.Code, got.Body.String()); answer != want {
				t.Errorf("%s, %s: %q, want %q", when, path, answer, want)
			}
		}
	}
	landing := func(text string) string {
		return `function load() { for (const path of ["/", "/demo/:` + text + `"]) server.route("GET", path, (req, res) => res.end("` + text + `")); }`
	}
	startPlugin(t, "first", allowRoutes, landing("first"))
	expect("enabled", map[string]string{"/": "200 first", "/demo/1": "200 first"})
	if _, err := InstallZip(pluginPackage(t, "second", "1.0.0", allowRoutes, landing("second"))); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("second", true, true); err == nil || !strings.Contains(err.Error(), "first") {
		t.Errorf("taking a path that another running plugin holds: %v", err)
	}
	expect("after a conflict", map[string]string{"/": "200 first", "/demo/1": "200 first"})
	if err := SetEnabled("first", false, false); err != nil {
		t.Fatal(err)
	}
	expect("disabled", map[string]string{"/": "200 home", "/demo/1": "200 home"})
	if err := SetEnabled("second", true, true); err != nil {
		t.Errorf("taking a path whose plugin is gone: %v", err)
	}
	expect("taken over", map[string]string{"/": "200 second", "/demo/1": "200 second"})

	// An update may turn a route into a folder.
	startPlugin(t, "app", allowRoutes, `function load() { server.route("GET", "/app", (req, res) => res.end("route")); }`)
	expect("route", map[string]string{"/app": "200 route"})
	update := pluginPackage(t, "app", "2.0.0", allowRoutes, `function load() { server.static("/app", "web"); }`, "web/index.html", "folder", "web/a.txt", "file")
	if _, err := InstallZipAuthorized(update, allowReplace); err != nil {
		t.Fatal(err)
	}
	expect("folder", map[string]string{"/app": "200 folder", "/app/": "200 folder", "/app/a.txt": "200 file", "/app/no": "404 "})
}

// A handler of the panel may set deadlines on the connection, also behind a plugin.
func TestWriteDeadlineReachesTheConnection(t *testing.T) {
	engine := newEngine(t)
	engine.GET("/deadline", func(c *gin.Context) {
		c.String(http.StatusOK, fmt.Sprint(http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(time.Second))))
	})
	startPlugin(t, "demo", `{"allowHTMLInject":true,"allowHooks":true,"allowRoutes":true}`, `function load() {
		server.injectHTML("<!-- head -->", "");
		server.route("GET", "/own", () => {});
		server.hook("response", "/deadline", () => {});
	}`)
	server := httptest.NewServer(HTMLInjectHandler(WrapHandler(engine)))
	defer server.Close()
	response, err := http.Get(server.URL + "/deadline")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, _ := io.ReadAll(response.Body); string(body) != "<nil>" {
		t.Errorf("SetWriteDeadline: %s", body)
	}
}
