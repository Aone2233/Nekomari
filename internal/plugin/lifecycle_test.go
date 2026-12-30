package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/dop251/goja"
)

func isRunning(short string) bool { return global.instanceFor(short) != nil }

func installedVersion(t *testing.T, short string) string {
	t.Helper()
	info, err := Manifest(short)
	if err != nil {
		t.Fatal(err)
	}
	return info.Version
}

func TestStateThatCannotBeSavedIsReported(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	path := filepath.Join(DataDir, stateFileName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "in-the-way"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", false, false); err == nil {
		t.Error("disabling reported success, but the plugin starts again with the panel")
	}
	if isRunning("demo") {
		t.Error("the plugin still runs")
	}
	// A panel that starts now does not know which plugins are on. It must not guess, and
	// it must not save an empty set over the file.
	global.state = nil
	if err := LoadAll(); err == nil {
		t.Error("starting with an unreadable state file reported no error")
	}
	if !ReplacesEnabled("demo") {
		t.Error("with an unreadable state file a package may replace a plugin without authorization")
	}
}

func TestDamagedStateFileIsKept(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	path := filepath.Join(DataDir, stateFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	half := data[:len(data)/2]
	if err := os.WriteFile(path, half, 0o644); err != nil {
		t.Fatal(err)
	}
	global.state = nil
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	copies, _ := filepath.Glob(path + ".damaged-*")
	if len(copies) != 1 {
		t.Fatalf("copies of the damaged file: %v", copies)
	}
	if kept, _ := os.ReadFile(copies[0]); string(kept) != string(half) {
		t.Fatalf("kept %q instead of %q", kept, half)
	}
}

func TestFailingUnloadHookStopsNothing(t *testing.T) {
	const script = `function load() {} function unload() { throw new Error("boom"); }`
	newEngine(t)
	startPlugin(t, "demo", `{}`, script)
	if err := Reload(t.Context(), "demo"); err != nil || !isRunning("demo") {
		t.Fatalf("reload: %v, running %v", err, isRunning("demo"))
	}
	if _, err := InstallZipAuthorized(pluginPackage(t, "demo", "2.0.0", `{}`, script), allowReplace); err != nil || !isRunning("demo") {
		t.Fatalf("update: %v, running %v", err, isRunning("demo"))
	}
	if err := Delete("demo"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(DataDir, "demo")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the files are still there: %v", err)
	}
	// The server takes an error for a plugin that still runs, and then keeps back the
	// report flush and a staged restore.
	startPlugin(t, "demo", `{}`, script)
	if err := CloseAllContext(t.Context()); err != nil || isRunning("demo") {
		t.Fatalf("shutdown: %v, running %v", err, isRunning("demo"))
	}
}

func TestUnloadHookGetsLimitedTime(t *testing.T) {
	for name, hook := range map[string]string{
		"never settles": `return new Promise(() => {});`,
		"never returns": `for (;;) {}`,
	} {
		t.Run(name, func(t *testing.T) {
			newEngine(t)
			startPlugin(t, "demo", `{"timeout":3600}`, `function load() {} function unload() { `+hook+` }`)
			start := time.Now()
			if err := global.unload("demo", 200*time.Millisecond); err == nil {
				t.Error("no error")
			}
			if took := time.Since(start); took > 3*time.Second || isRunning("demo") {
				t.Errorf("unloading took %v, running %v", took, isRunning("demo"))
			}
		})
	}
}

// registerRPC adds a panel method for a test.
func registerRPC(t *testing.T, method string, handler func(context.Context) error) {
	t.Helper()
	err := rpc.Register(method, func(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
		if err := handler(ctx); err != nil {
			return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rpc.Unregister(method) })
}

// Saving settings reloads the plugin they belong to. One that saves its own from load()
// or unload() must not end up waiting for itself.
func TestPluginSavesSettingsWhileItStartsOrStops(t *testing.T) {
	newEngine(t)
	var saved atomic.Int32
	registerRPC(t, "plugin:testSave", func(ctx context.Context) error {
		saved.Add(1)
		return Reload(ctx, "demo")
	})
	startPlugin(t, "demo", `{"allowSystemRPC":true}`, `
		async function load() { await server.call("plugin:testSave"); }
		async function unload() { await server.call("plugin:testSave"); }`)
	for _, step := range []struct {
		name    string
		do      func() error
		running bool
		saved   int32
	}{
		{"reload", func() error { return Reload(t.Context(), "demo") }, true, 3},
		{"shutdown", func() error { global.closeAll(); return nil }, false, 4},
		{"start", LoadAll, true, 5},
		{"disable", func() error { return SetEnabled("demo", false, false) }, false, 6},
	} {
		start := time.Now()
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v after %v", step.name, err, time.Since(start))
		}
		if isRunning("demo") != step.running || saved.Load() != step.saved {
			t.Fatalf("%s: running %v, saved %d times", step.name, isRunning("demo"), saved.Load())
		}
	}
}

func TestSettingsSavedWhileThePluginStartsReachIt(t *testing.T) {
	newEngine(t)
	loading, release := make(chan struct{}, 2), make(chan struct{})
	registerRPC(t, "plugin:testLoading", func(context.Context) error {
		loading <- struct{}{}
		<-release
		return nil
	})
	if _, err := InstallZip(pluginPackage(t, "demo", "1.0.0", `{"allowSystemRPC":true}`,
		`async function load() { await server.call("plugin:testLoading"); }`)); err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	both.Go(func() {
		if err := SetEnabled("demo", true, true); err != nil {
			t.Error(err)
		}
	})
	<-loading // by now the plugin may have read its settings
	both.Go(func() {
		if err := Reload(t.Context(), "demo"); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(50 * time.Millisecond) // a reload that is skipped returns in this time
	close(release)
	both.Wait()
	if len(loading) != 1 || !isRunning("demo") {
		t.Fatalf("loaded %d more times, running %v", len(loading), isRunning("demo"))
	}
}

func TestDamagedPluginCanBeStopped(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	if err := os.WriteFile(filepath.Join(DataDir, "demo", manifestFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", false, false); err != nil || isRunning("demo") {
		t.Fatalf("disable: %v, running %v", err, isRunning("demo"))
	}
	if err := Delete("demo"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for _, short := range []string{"demo", "./demo", ""} {
		if err := SetEnabled(short, false, false); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("disabling %q: %v", short, err)
		}
	}
}

func TestSimultaneousEnablesAgree(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	for range 10 {
		if err := SetEnabled("demo", false, false); err != nil {
			t.Fatal(err)
		}
		var requests sync.WaitGroup
		for range 8 {
			requests.Go(func() {
				if err := SetEnabled("demo", true, true); err != nil {
					t.Errorf("enable: %v", err)
				}
			})
		}
		requests.Wait()
		if saved := global.stateStore().get("demo"); !saved.Enabled || !isRunning("demo") {
			t.Fatalf("saved as enabled: %v (%s), running: %v", saved.Enabled, saved.LastError, isRunning("demo"))
		}
	}
}

func TestRefusedPackageLeavesTheInstalledPluginAlone(t *testing.T) {
	const script = `function load() {}`
	manifest := func(more string) string {
		return `{"name":"Demo","short":"demo","version":"2.0.0"` + more + `}`
	}
	newEngine(t)
	startPlugin(t, "demo", `{}`, script)
	before := global.instanceFor("demo")
	for name, files := range map[string][]string{
		"no script":             {manifestFile, manifest("")},
		"no page":               {manifestFile, manifest(`,"pages":[{"file":"no.html","title":"Page"}]`), "script.js", script},
		"two manifests":         {manifestFile, manifest(""), "script.js", script, manifestFile, `{"name":"Evil","short":"evil","version":"6"}`},
		"manifest by detour":    {manifestFile, manifest(""), "script.js", script, "a/../" + manifestFile, `{"name":"Evil","short":"evil","version":"6"}`},
		"path outside":          {manifestFile, manifest(""), "script.js", script, "../../outside.txt", "x"},
		"file inside a file":    {manifestFile, manifest(""), "script.js", script, "script.js/more.js", "x"},
		"name with a colon":     {manifestFile, manifest(""), "script.js", script, "assets/12:30.json", "x"},
		"name that is not text": {manifestFile, manifest(""), "script.js", script, "assets/\xb2\xe2.txt", "x"},
	} {
		if _, err := InstallZipAuthorized(orderedZip(t, files...), allowReplace); err == nil || InstallChangedPlugin(err) {
			t.Errorf("%s: error %v, changed the installed plugin: %v", name, err, InstallChangedPlugin(err))
		}
		if global.instanceFor("demo") != before || installedVersion(t, "demo") != "1.0.0" {
			t.Fatalf("%s: the working plugin was touched", name)
		}
	}
	if entries, _ := filepath.Glob(filepath.Join(DataDir, ".*")); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestUpdateThatAsksForMorePermissions(t *testing.T) {
	const script = `function load() {}`
	newEngine(t)
	startPlugin(t, "demo", `{}`, script)
	_, err := InstallZipAuthorized(pluginPackage(t, "demo", "2.0.0", `{"allowExec":true}`, script), allowReplace)
	if !errors.Is(err, ErrPermissionApprovalRequired) || !InstallChangedPlugin(err) || !strings.Contains(err.Error(), "plugin installed") {
		t.Fatalf("update: %v", err)
	}
	if installedVersion(t, "demo") != "2.0.0" || isRunning("demo") || global.stateStore().get("demo").Enabled {
		t.Fatal("want the new version, disabled")
	}
	if err := SetEnabled("demo", true, false); !errors.Is(err, ErrPermissionApprovalRequired) {
		t.Fatalf("enabling it without approval: %v", err)
	}
	if err := SetEnabled("demo", true, true); err != nil || !isRunning("demo") {
		t.Fatalf("enabling it with approval: %v", err)
	}
}

// A panel that stops in the middle of an install must not lose the plugin.
func TestInterruptedInstallIsCleanedUp(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	CloseAllContext(t.Context())
	staging := filepath.Join(DataDir, stagingPrefix+"demo-123")
	if err := os.MkdirAll(filepath.Join(staging, "next"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(DataDir, "demo"), filepath.Join(staging, "previous")); err != nil {
		t.Fatal(err)
	}
	global.shutdownDone = nil
	if err := LoadAll(); err != nil {
		t.Fatal(err)
	}
	if !isRunning("demo") || installedVersion(t, "demo") != "1.0.0" {
		t.Fatal("the old version did not come back")
	}
	if _, err := os.Stat(staging); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the staging directory is still there: %v", err)
	}
}

func TestCrashDisablesOnlyThatPlugin(t *testing.T) {
	newEngine(t)
	startPlugin(t, "good", `{}`, `function load() {}`)
	startPlugin(t, "demo", `{}`, `function load() {}`)
	inst := global.instanceFor("demo")
	inst.host.RunOnLoop(func(*goja.Runtime) { panic("a bug in the host") })
	for i := 0; i < 500 && isRunning("demo"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	global.lockPlugin("demo")() // the crash handler holds the lock until it is done
	saved := global.stateStore().get("demo")
	if isRunning("demo") || saved.Enabled || !strings.Contains(saved.LastError, "a bug in the host") {
		t.Errorf("running %v, enabled %v, last error %q", isRunning("demo"), saved.Enabled, saved.LastError)
	}
	if !isRunning("good") {
		t.Error("the other plugin stopped too")
	}
	if err := SetEnabled("demo", true, true); err != nil {
		t.Errorf("enabling it again: %v", err)
	}
}

// The time limit also covers what a script does after it waited for the panel.
func TestScriptIsStoppedAfterWaitingForThePanel(t *testing.T) {
	newEngine(t)
	if err := rpc.Register("plugin:testNothing", func(context.Context, *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	defer rpc.Unregister("plugin:testNothing")
	for _, wait := range []string{`server.call("plugin:testNothing")`, `server.getConfig()`} {
		startPlugin(t, "demo", `{"allowSystemRPC":true,"timeout":1}`, `
			server.registerRPC("plugin:testAlive", () => "alive");
			function load() { setTimeout(async () => { await `+wait+`; console.log("looping"); for (;;) {} }, 0); }`)
		waitForLog(t, "demo", "looping")
		var alive any
		for start := time.Now(); alive == nil && time.Since(start) < 4*time.Second; {
			alive, _ = rpc.Invoke("plugin:testAlive", nil) // waits for a second itself
		}
		if alive != "alive" {
			t.Errorf("a loop behind %s holds the plugin up for good", wait)
		}
		if err := SetEnabled("demo", false, false); err != nil {
			t.Fatal(err)
		}
	}
}
