package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/gin-gonic/gin"
)

// pluginEngine returns the panel's routes with one plugin enabled on top of them.
func pluginEngine(t *testing.T, permissions, script string) *gin.Engine {
	t.Helper()
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:hardening?mode=memory&cache=shared"
	if db, err := dbcore.GetDBInstance().DB(); err != nil {
		t.Fatal(err)
	} else {
		db.SetMaxOpenConns(1)
	}
	oldData, oldStorage := plugin.DataDir, plugin.StorageDir
	plugin.DataDir, plugin.StorageDir = t.TempDir(), t.TempDir()
	t.Cleanup(func() {
		_ = plugin.SetEnabled("paths-probe", false, false)
		plugin.DataDir, plugin.StorageDir = oldData, oldStorage
	})
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Register(engine)
	plugin.Init(engine)
	dir := filepath.Join(plugin.DataDir, "paths-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"komari-plugin.json": `{"name":"Probe","short":"paths-probe","version":"1.0.0","permissions":` + permissions + `}`,
		"script.js":          `const server = require("server"); function load() { ` + script + ` }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return engine
}

func enablePathsProbe(t *testing.T) {
	t.Helper()
	if err := plugin.SetEnabled("paths-probe", true, true); err != nil {
		t.Fatal(err)
	}
}

// The plugin manager knows the panel's WebSocket endpoints by their path, so a route
// that moves has to move there too: a failing request hook must not cut off the agents.
func TestRequestHooksLeaveThePanelSocketsAlone(t *testing.T) {
	engine := pluginEngine(t, `{"allowHooks":true}`, `server.hook("request", () => { throw new Error("no"); });`)
	enablePathsProbe(t)
	registered := make(map[string]bool)
	for _, route := range engine.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for route, path := range map[string]string{
		"/api/clients":                     "/api/clients",
		"/api/clients/terminal":            "/api/clients/terminal",
		"/api/clients/v2/rpc":              "/api/clients/v2/rpc",
		"/api/rpc2":                        "/api/rpc2",
		"/api/admin/client/:uuid/terminal": "/api/admin/client/node/terminal",
	} {
		if !registered["GET "+route] {
			t.Errorf("the panel has no GET %s", route)
		}
		for _, handshake := range []bool{true, false} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if handshake {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
			}
			rec := httptest.NewRecorder()
			plugin.WrapHandler(engine).ServeHTTP(rec, req)
			if hooked := strings.Contains(rec.Body.String(), "plugin request hook failed"); hooked == handshake {
				t.Errorf("GET %s, handshake %v: %d %.100s", path, handshake, rec.Code, rec.Body.String())
			}
		}
	}
}

// gin cannot drop a route, so a plugin that served the home page leaves a slot behind.
func TestHomePageComesBackAfterAPlugin(t *testing.T) {
	engine := pluginEngine(t, `{"allowRoutes":true}`, `for (const path of ["/", "/api/probe"]) server.route("GET", path, (req, res) => res.end("plugin"));`)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String()
	}
	homeStatus, home := get("/")
	if homeStatus != http.StatusOK || !strings.Contains(home, "<html") {
		t.Fatalf("home page without the plugin: %d %.100s", homeStatus, home)
	}
	enablePathsProbe(t)
	for _, path := range []string{"/", "/api/probe"} {
		if status, body := get(path); status != http.StatusOK || body != "plugin" {
			t.Errorf("GET %s with the plugin: %d %.100s", path, status, body)
		}
	}
	if err := plugin.SetEnabled("paths-probe", false, false); err != nil {
		t.Fatal(err)
	}
	if status, body := get("/"); status != homeStatus || body != home {
		t.Errorf("home page after the plugin: %d %.100s", status, body)
	}
	if status, _ := get("/api/probe"); status != http.StatusNotFound {
		t.Errorf("API path after the plugin: %d", status)
	}
}
