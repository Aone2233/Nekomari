package plugin

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const allowHooks = `{"allowHooks":true,"timeout":5}`

func TestHooksKeepBinaryBodies(t *testing.T) {
	engine := newEngine(t)
	engine.NoRoute(func(c *gin.Context) {
		body, _ := io.ReadAll(c.Request.Body)
		c.Data(http.StatusOK, "image/png", body)
	})
	startPlugin(t, "demo", allowHooks, `
		const bytes = [0x89, 0x50, 0xff, 0];
		function load() {
			server.hook("request", "/untouched", () => {});
			server.hook("response", "/untouched", () => {});
			server.hook("request", "/request", (req) => { req.body = new Uint8Array(bytes); });
			server.hook("response", "/response", (req, res) => { res.body = new Uint8Array(bytes).buffer; });
			server.hook("response", "/text", (req, res) => { res.body += "é"; });
			server.hook("response", "/null", (req, res) => { res.body = null; });
		}`)
	raw, replaced := "\x89PNG\xff\x00\xfe", "\x89P\xff\x00"
	for path, body := range map[string]struct{ sent, want string }{
		"/untouched": {raw, raw}, "/request": {raw, replaced}, "/response": {raw, replaced}, "/text": {"ü", "üé"}, "/null": {raw, ""},
	} {
		rec := httptest.NewRecorder()
		WrapHandler(engine).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body.sent)))
		if rec.Code != http.StatusOK || rec.Body.String() != body.want {
			t.Errorf("%s: %d %q, want %q", path, rec.Code, rec.Body.String(), body.want)
		}
	}
}

// Whoever filters by path in a request hook relies on the panel seeing the same path.
func TestRequestHookLeavesTheURLAlone(t *testing.T) {
	engine := newEngine(t)
	engine.NoRoute(func(c *gin.Context) { c.String(http.StatusOK, c.Request.URL.Path+" "+c.Request.URL.RawQuery) })
	startPlugin(t, "demo", allowHooks, `function load() { server.hook("request", (req) => { if (req.query.to) req.url = req.query.to; }); }`)
	for target, want := range map[string]string{
		"//a/secret/x":      "//a/secret/x ",
		"/a%2Fb?c=1":        "/a/b c=1",
		"/a?to=/b%3Fc%3D1":  "/b c=1",
		"/a?to=//b/c":       "//b/c ",
		"/a?to=not+a+path%": "/a to=not+a+path%",
	} {
		if got := fetch(WrapHandler(engine), target).Body.String(); got != want {
			t.Errorf("%s: the panel saw %q, want %q", target, got, want)
		}
	}
}

func TestResponseHookStatus(t *testing.T) {
	engine := newEngine(t)
	engine.NoRoute(func(c *gin.Context) { c.String(http.StatusAccepted, "ok") })
	startPlugin(t, "demo", allowHooks, `function load() { server.hook("response", (req, res) => { res.statusCode = eval(req.query.status); }); }`)
	for status, want := range map[string]int{
		"404": 404, `"404"`: 404, "undefined": 202, "null": 202, `"abc"`: 202, "-1": 202, "100": 202, "99999": 202,
	} {
		if got := fetch(WrapHandler(engine), "/?status="+url.QueryEscape(status)).Code; got != want {
			t.Errorf("res.statusCode = %s: %d, want %d", status, got, want)
		}
	}
}

// Nothing waits for an async hook, so its log is the only place that can tell.
func TestAsyncFailuresAreLogged(t *testing.T) {
	engine := newEngine(t)
	startPlugin(t, "demo", allowHooks, `function load() {
		server.hook("request", "/fails", async () => { await null; throw new Error("late hook failure"); });
		server.hook("response", "/waits", async (req, res) => { await new Promise((resolve) => setTimeout(resolve, 1)); });
		server.cron("@every 100ms", async () => { await null; throw new Error("late cron failure"); });
	}`)
	for _, path := range []string{"/fails", "/waits", "/waits", "/waits"} {
		fetch(WrapHandler(engine), path)
	}
	waitForLog(t, "demo", "late hook failure")
	waitForLog(t, "demo", "late cron failure")
	if logs := GetLogs("demo"); strings.Count(logs, "response hook is async") != 1 {
		t.Errorf("want one note about the async response hook:\n%s", logs)
	}
}

// Anyone can send a forwarding header; the router knows which proxies may.
func TestHookSeesTheAddressTheRouterSees(t *testing.T) {
	engine := newEngine(t)
	if err := engine.SetTrustedProxies([]string{"10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	startPlugin(t, "demo", allowHooks, `function load() { server.hook("response", (req, res) => { res.headers["X-Seen"] = req.context.remote_ip; }); }`)
	for from, want := range map[string]string{"10.0.0.1": "1.2.3.4", "9.9.9.9": "9.9.9.9"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = from + ":1234"
		req.Header.Set("X-Forwarded-For", "1.2.3.4")
		rec := httptest.NewRecorder()
		WrapHandler(engine).ServeHTTP(rec, req)
		if got := rec.Header().Get("X-Seen"); got != want {
			t.Errorf("request from %s: remote_ip = %q, want %q", from, got, want)
		}
	}
}

// A body after the answer to a HEAD request would be read as the next answer.
func TestRequestHookCannotAddABodyToHEAD(t *testing.T) {
	engine := newEngine(t)
	engine.GET("/page", func(c *gin.Context) { c.String(http.StatusOK, "body") })
	startPlugin(t, "demo", allowHooks, `function load() { server.hook("request", (req) => { req.method = "GET"; }); }`)
	server := httptest.NewServer(WrapHandler(engine))
	defer server.Close()
	client, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	fmt.Fprint(client, "HEAD /page HTTP/1.1\r\nHost: panel\r\nConnection: close\r\n\r\n")
	answer, err := io.ReadAll(client)
	if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 200") || !strings.HasSuffix(string(answer), "\r\n\r\n") {
		t.Fatalf("%v, %q", err, answer)
	}
}

func TestFrameHooksOfSeveralPlugins(t *testing.T) {
	newEngine(t)
	startPlugin(t, "closed", allowHooks, `function load() { for (const kind of ["wsConnect", "wsMessage", "wsClose"]) server.hook(kind, () => {}); }`)
	startPlugin(t, "slow", allowHooks, `function load() {
		server.hook("wsMessage", (ctx, msg) => { const end = Date.now() + 1100; while (Date.now() < end) {} msg.data = "too late"; return { type: 2, data: "too late" }; });
	}`)
	startPlugin(t, "last", allowHooks, `function load() {
		server.hook("wsMessage", (ctx, msg) => ({ data: msg.data + " to all" }));
		server.hook("wsClose", () => console.log("closed"));
	}`)
	global.instanceFor("closed").runtime.Close()
	kind, data, drop := global.OnMessage(wsInfo("/api/rpc2"), 1, []byte("hello"))
	if kind != 1 || string(data) != "hello to all" || drop {
		t.Errorf("the panel got type %d, %q, dropped %v", kind, data, drop)
	}
	global.OnClose(wsInfo("/api/rpc2"))
	waitForLog(t, "last", "closed")
}
