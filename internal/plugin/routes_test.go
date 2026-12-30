package plugin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

// gin's routes have no lock, so this needs the race detector: a plugin must not add its
// own to an engine that is serving requests.
func TestRoutesChangeWhileRequestsAreServed(t *testing.T) {
	engine := newEngine(t)
	engine.GET("/panel/:id", func(c *gin.Context) { c.String(http.StatusOK, "panel "+c.Param("id")) })
	shorts := []string{"one", "two"}
	for _, short := range shorts {
		if _, err := InstallZip(pluginPackage(t, short, "1.0.0", allowRoutes, `function load() {
			const answer = (req, res) => res.end("`+short+`");
			server.route("GET", "/`+short+`/fixed", answer);
			server.route("GET", "/`+short+`/" + Math.random().toString(36).slice(2) + "/:id/*rest", answer);
		}`)); err != nil {
			t.Fatal(err)
		}
	}
	handler := WrapHandler(engine)
	done := make(chan struct{})
	var visitors, switches sync.WaitGroup
	for range 4 {
		visitors.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				if got := fetch(handler, "/panel/7"); got.Code != http.StatusOK || got.Body.String() != "panel 7" {
					t.Errorf("the panel's route: %d %q", got.Code, got.Body.String())
					return
				}
				for _, short := range shorts {
					switch got := fetch(handler, "/"+short+"/fixed"); got.Code {
					case http.StatusOK, http.StatusNotFound, http.StatusServiceUnavailable:
					default:
						t.Errorf("the route of %s: %d %q", short, got.Code, got.Body.String())
						return
					}
				}
			}
		})
	}
	for _, short := range shorts {
		switches.Go(func() {
			for range 15 {
				for _, enabled := range []bool{true, false} {
					if err := SetEnabled(short, enabled, true); err != nil {
						t.Error(err)
						return
					}
					if got := fetch(handler, "/"+short+"/fixed"); (got.Code == http.StatusOK && got.Body.String() == short) != enabled {
						t.Errorf("%s enabled %v: %d %q", short, enabled, got.Code, got.Body.String())
						return
					}
				}
			}
		})
	}
	switches.Wait()
	close(done)
	visitors.Wait()
}

// The routes of plugins and those of the panel are in two engines, which has to look like
// one from outside.
func TestRoutesBesideThePanels(t *testing.T) {
	engine := newEngine(t)
	for path, answer := range map[string]string{"/api/version": "version", "/files/:short/*path": "file"} {
		engine.GET(path, func(c *gin.Context) { c.String(http.StatusOK, answer) })
	}
	engine.GET("/empty", func(c *gin.Context) { c.Status(http.StatusNotFound) })
	startPlugin(t, "demo", allowRoutes, `function load() {
		for (const path of ["/api/:name", "/files/demo/status", "/own/"]) server.route("GET", path, (req, res) => res.end("plugin"));
	}`)
	check := func(when string) {
		t.Helper()
		for path, want := range map[string]string{
			"/api/version":        "200 version",
			"/api/other":          "200 plugin",
			"/api/version/":       "301 /api/version",
			"/files/demo/status":  "200 plugin",
			"/files/demo/icon":    "200 file",
			"/files/other/status": "200 file",
			"/own/":               "200 plugin",
			"/own":                "301 /own/",
			"/empty":              "404 ",
			"/nothing":            "404 404 page not found",
		} {
			got := fetch(WrapHandler(engine), path)
			answer := got.Body.String()
			if got.Code == http.StatusMovedPermanently {
				answer = got.Header().Get("Location")
			}
			if answer = fmt.Sprint(got.Code, " ", answer); answer != want {
				t.Errorf("%s, %s: %q, want %q", when, path, answer, want)
			}
		}
	}
	check("beside the panel")
	for path, reason := range map[string]string{
		"/api/version":            "already registered",
		"/api/version/*rest/more": "catch-all",
		"/api/:other":             "conflicts",
		"/api/other/:":            "non-empty name",
		"/own/":                   `already belongs to plugin "demo"`,
	} {
		if _, err := InstallZip(pluginPackage(t, "bad", "1.0.0", allowRoutes, `function load() { server.route("GET", "`+path+`", () => {}); }`)); err != nil {
			t.Fatal(err)
		}
		if err := SetEnabled("bad", true, true); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("route %s: %v, want %q", path, err, reason)
		}
		check("after " + path + " was refused")
	}
}

// Who is behind a proxy, and what the middleware does, must not depend on which of the
// two engines answers.
func TestRoutesUseThePanelsConfiguration(t *testing.T) {
	const visitor, proxy = "203.0.113.7", "192.0.2.1"
	trustProxy := func(engine *gin.Engine) { _ = engine.SetTrustedProxies([]string{proxy}) }
	for name, test := range map[string]struct {
		options []gin.OptionFunc
		client  string
	}{
		"with the panel's options": {[]gin.OptionFunc{trustProxy}, visitor},
		"without":                  {nil, proxy},
	} {
		withTempDataDir(t)
		gin.SetMode(gin.TestMode)
		engine := gin.New(test.options...)
		calls := 0
		engine.Use(func(c *gin.Context) {
			calls++
			c.Header("X-Route", c.FullPath())
		})
		engine.GET("/panel/:id", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		Init(engine, test.options...)
		startPlugin(t, "demo", allowRoutes, `function load() { server.route("GET", "/demo/:id", (req, res) => res.end(req.context.remote_ip)); }`)
		for path, want := range map[string]struct {
			route  string
			answer string
		}{
			"/panel/1": {"/panel/:id", "204 "},
			"/demo/1":  {"/demo/:id", "200 " + test.client},
			"/nothing": {"", "404 404 page not found"},
		} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = proxy + ":1234"
			req.Header.Set("X-Forwarded-For", visitor)
			rec := httptest.NewRecorder()
			calls = 0
			WrapHandler(engine).ServeHTTP(rec, req)
			answer := fmt.Sprintf("%d %s", rec.Code, rec.Body.String())
			if route := rec.Header().Get("X-Route"); route != want.route || answer != want.answer || calls != 1 {
				t.Errorf("%s, %s: route %q answered %q after %d runs of the middleware, want %q and %q", name, path, route, answer, calls, want.route, want.answer)
			}
		}
	}
}
