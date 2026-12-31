package jsonrpc

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

// TestMain wires a shared in-memory SQLite database for tests that read and
// write plugin configuration through dbcore.
func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:komari_jsonrpc_test?mode=memory&cache=shared"
	db := dbcore.GetDBInstance()
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	os.Exit(m.Run())
}

// seedClients adds nodes for the duration of one test.
func seedClients(t *testing.T, nodes ...models.Client) {
	t.Helper()
	for _, node := range nodes {
		if err := dbcore.GetDBInstance().Create(&node).Error; err != nil {
			t.Fatalf("create client %s: %v", node.UUID, err)
		}
		removeClientAfterTest(t, node.UUID)
	}
	// 可见性缓存按 dbcache 的 revision 失效，测试里没有注册 revision watcher。
	dbcache.InvalidateAll()
}

// removeClientAfterTest deletes a node when the test ends. The whole package
// shares TestMain's database: what a test leaves in it is found by every test
// that happens to run later, and by the same test when it is repeated.
func removeClientAfterTest(t *testing.T, uuid string) {
	t.Helper()
	t.Cleanup(func() {
		if err := dbcore.GetDBInstance().Where("uuid = ?", uuid).Delete(&models.Client{}).Error; err != nil {
			t.Errorf("remove client %s: %v", uuid, err)
		}
		dbcache.InvalidateAll()
	})
}

func TestAdminSetPluginEnabledPermissionGate(t *testing.T) {
	withTempPluginDir(t)
	installTestPlugin(t, `{"name":"Demo","short":"demo","version":"1.0.0","permissions":{"allowRoutes":true}}`, "function load() {}")

	request := func(params map[string]any) (any, *rpc.JsonRpcError) {
		return adminSetPluginEnabled(nil, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION,
			Method:  "admin:setPluginEnabled",
			Params:  params,
		})
	}

	// Enabling without approval must return requires_approval instead of an error.
	result, jerr := request(map[string]any{"short": "demo", "enabled": true})
	if jerr != nil {
		t.Fatalf("expected requires_approval result, got error: %v", jerr)
	}
	if result == nil || result.(map[string]any)["requires_approval"] != true {
		t.Fatalf("result = %v, want {requires_approval: true}", result)
	}

	// Approving and enabling must succeed, then disabling must unload.
	if _, jerr := request(map[string]any{"short": "demo", "enabled": true, "approved": true}); jerr != nil {
		t.Fatalf("approved enable failed: %v", jerr)
	}
	if _, jerr := request(map[string]any{"short": "demo", "enabled": false}); jerr != nil {
		t.Fatalf("disable failed: %v", jerr)
	}
}

// Pages need an approval like a permission, and until then the panel is told not to run the
// HTML in a plugin's forms. A plugin that declares neither has nothing to approve, so what
// it says once it is running stays without script.
func TestAdminPluginHTMLNeedsApproval(t *testing.T) {
	withTempPluginDir(t)
	call := func(handler rpc.Handler, params map[string]any) map[string]any {
		t.Helper()
		result, jerr := handler(t.Context(), &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Params: params})
		if jerr != nil {
			t.Fatal(jerr)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var answer map[string]any
		if err := json.Unmarshal(raw, &answer); err != nil {
			t.Fatal(err)
		}
		return answer
	}
	for short, more := range map[string]string{"paged": `,"pages":[{"type":"redirect","url":"/a","title":"A"}]`, "plain": ""} {
		installTestPlugin(t, `{"name":"Demo","short":"`+short+`","version":"1.0.0"`+more+`}`, `function load() {
			require("server").registerNotificationChannel("`+short+`", {name: "Pager", data: [{type: "textbox", name: "<b>Hi"}]}, () => {});
		}`)
		t.Cleanup(func() { _ = plugin.Delete(short) })
		asks := call(adminSetPluginEnabled, map[string]any{"short": short, "enabled": true})["requires_approval"] == true
		if asks != (more != "") {
			t.Errorf("%s asks for an approval: %v", short, asks)
		}
		if call(adminGetPluginConfiguration, map[string]any{"short": short})["run_html"] != false {
			t.Errorf("the settings text of %s may run script before anyone agreed", short)
		}
		call(adminSetPluginEnabled, map[string]any{"short": short, "enabled": true, "approved": true})
		if runs := call(adminGetPluginConfiguration, map[string]any{"short": short})["run_html"]; runs != asks {
			t.Errorf("the settings text of %s may run script: %v", short, runs)
		}
		choice, _ := call(adminListPluginNotificationChoices, nil)["plugin:"+short+":"+short].(map[string]any)
		if choice["name"] != "Pager" || choice["run_html"] != asks {
			t.Errorf("the channel of %s: %v", short, choice)
		}
	}
	plugins, _ := adminListPlugins(t.Context(), nil)
	for _, info := range plugins.([]plugin.Info) {
		if info.OwnHTML != (info.Short == "paged") {
			t.Errorf("%s is listed with HTML of its own: %v", info.Short, info.OwnHTML)
		}
	}
}

func TestAdminPluginConfigurationRoundTrip(t *testing.T) {
	withTempPluginDir(t)
	installTestPlugin(t, `{"name":"Cfg","short":"cfg","version":"1.0.0","configuration":{"type":"managed","data":[{"key":"greeting","name":"Greeting","type":"string","default":"hi"}]}}`, "function load() {}")

	request := func(params map[string]any) (any, *rpc.JsonRpcError) {
		return adminGetPluginConfiguration(nil, &rpc.JsonRpcRequest{
			Version: rpc.RPC_VERSION,
			Method:  "admin:getPluginConfiguration",
			Params:  params,
		})
	}
	result, jerr := request(map[string]any{"short": "cfg"})
	if jerr != nil {
		t.Fatalf("get failed: %v", jerr)
	}
	cfg, ok := result.(map[string]any)["configuration"].(models.Configuration)
	if !ok || cfg.Type != "managed" {
		t.Fatalf("configuration = %v", result)
	}

	// 保存后读取
	if _, jerr := adminSetPluginConfiguration(t.Context(), &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION,
		Method:  "admin:setPluginConfiguration",
		Params:  map[string]any{"short": "cfg", "data": map[string]any{"greeting": "saved"}},
	}); jerr != nil {
		t.Fatalf("set failed: %v", jerr)
	}
	result, jerr = request(map[string]any{"short": "cfg"})
	if jerr != nil {
		t.Fatalf("get after set failed: %v", jerr)
	}
	data, ok := result.(map[string]any)["data"].(map[string]any)
	if !ok || data["greeting"] != "saved" {
		t.Fatalf("data = %v", result)
	}
}

func TestAdminPluginConfigurationKeepsSavedDataWhenReloadFails(t *testing.T) {
	withTempPluginDir(t)
	installTestPlugin(t, `{"name":"Cfg","short":"cfg","version":"1.0.0","configuration":{"type":"managed","data":[{"key":"greeting","name":"Greeting","type":"string","default":"hi"}]}}`, "function load() {}")

	if err := plugin.SetEnabled("cfg", true, false); err != nil {
		t.Fatalf("enable failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(plugin.DataDir, "cfg", "script.js"), []byte(`function load() { throw new Error("reload-boom"); }`), 0644); err != nil {
		t.Fatal(err)
	}

	_, jerr := adminSetPluginConfiguration(t.Context(), &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION,
		Method:  "admin:setPluginConfiguration",
		Params:  map[string]any{"short": "cfg", "data": map[string]any{"greeting": "saved-before-reload-error"}},
	})
	if jerr == nil || !strings.Contains(jerr.Message, "plugin configuration saved but reload failed") {
		t.Fatalf("expected reload error after saving, got %v", jerr)
	}

	values, err := plugin.GetConfiguration("cfg")
	if err != nil {
		t.Fatal(err)
	}
	if values["greeting"] != "saved-before-reload-error" {
		t.Fatalf("saved configuration was rolled back: %#v", values)
	}
}

// A plugin's code has run by the time enabling it fails, and a saved configuration stays
// saved, so both are recorded. A plugin that is not there leaves no trace.
func TestAdminPluginAuditCoversFailures(t *testing.T) {
	withTempPluginDir(t)
	installTestPlugin(t, `{"name":"Demo","short":"demo","version":"1.0.0"}`, "function load() {}")
	db := dbcore.GetDBInstance()
	call := func(handler rpc.Handler, params map[string]any, wantCode int, wantAudit string) {
		t.Helper()
		if err := db.Where("1 = 1").Delete(&models.Log{}).Error; err != nil {
			t.Fatal(err)
		}
		code := 0
		if _, err := handler(t.Context(), &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Params: params}); err != nil {
			code = err.Code
		}
		var rows []models.Log
		if err := db.Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		audit := ""
		for _, row := range rows {
			audit += row.Message
		}
		if code != wantCode || audit != wantAudit {
			t.Errorf("%v: code %d and audit %q, want %d and %q", params, code, audit, wantCode, wantAudit)
		}
	}
	call(adminSetPluginEnabled, map[string]any{"short": "demo", "enabled": true}, 0, "enable plugin:demo")
	if err := os.WriteFile(filepath.Join(plugin.DataDir, "demo", "script.js"), []byte(`function load() { throw new Error("boom"); }`), 0o644); err != nil {
		t.Fatal(err)
	}
	call(adminSetPluginConfiguration, map[string]any{"short": "demo", "data": map[string]any{"a": 1}}, rpc.InternalError, "set plugin configuration:demo")
	call(adminSetPluginEnabled, map[string]any{"short": "demo", "enabled": true}, rpc.InternalError, "enable plugin:demo (failed)")
	call(adminDeletePlugin, map[string]any{"short": "demo"}, 0, "delete plugin:demo")

	for _, short := range []string{"demo", "missing", "../missing"} {
		call(adminSetPluginEnabled, map[string]any{"short": short, "enabled": true}, rpc.NotFound, "")
		call(adminSetPluginEnabled, map[string]any{"short": short, "enabled": false}, rpc.NotFound, "")
		call(adminDeletePlugin, map[string]any{"short": short}, rpc.NotFound, "")
		call(adminSetPluginConfiguration, map[string]any{"short": short, "data": map[string]any{"a": 1}}, rpc.NotFound, "")
		var stored int64
		if err := db.Model(&models.PluginConfiguration{}).Where("short = ?", short).Count(&stored).Error; err != nil || stored != 0 {
			t.Errorf("%d stored configurations for %q, which is not installed (%v)", stored, short, err)
		}
	}
}

// withTempPluginDir redirects the directories of plugins and of their data for the duration of a test.
func withTempPluginDir(t *testing.T) {
	t.Helper()
	old, oldStorage := plugin.DataDir, plugin.StorageDir
	plugin.DataDir, plugin.StorageDir = t.TempDir(), t.TempDir()
	t.Cleanup(func() { plugin.DataDir, plugin.StorageDir = old, oldStorage })
}

// installTestPlugin writes a one-file plugin ZIP and installs it.
func installTestPlugin(t *testing.T, manifest, script string) {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "plugin.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	files := map[string]string{"komari-plugin.json": manifest}
	if script != "" {
		files["script.js"] = script
	}
	for name, content := range files {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.InstallZip(zipPath); err != nil {
		t.Fatal(err)
	}
}
