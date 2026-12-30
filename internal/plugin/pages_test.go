package plugin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/models"
)

const (
	page    = "ui/page.html"
	script  = `function load() {}`
	noRight = `{}`
	// pluginPackage puts the permissions last, so more of the manifest can follow them.
	withPage = `{},"pages":[{"file":"` + page + `","title":"UI"}]`
)

// runsPage reports whether a browser would run script in the plugin's page. The page has to
// be there either way.
func runsPage(t *testing.T, short string) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	ServeFile(rec, httptest.NewRequest(http.MethodGet, "/api/admin/plugin/"+short+"/"+page, nil), short, "/"+page)
	if rec.Code != http.StatusOK || rec.Body.String() != "<p>UI</p>" {
		t.Fatalf("page of %s: %d %q", short, rec.Code, rec.Body.String())
	}
	policy := rec.Header().Get("Content-Security-Policy")
	if (policy == "") != PagesMayRun(short) {
		t.Fatalf("page of %s: policy %q, but its settings may run HTML: %v", short, policy, PagesMayRun(short))
	}
	return policy != "sandbox"
}

func packageWithPage(t *testing.T, short, version string) string {
	return pluginPackage(t, short, version, withPage, script, page, "<p>UI</p>")
}

// restartPanel forgets everything that is not on disk and starts the plugins again.
func restartPanel(t *testing.T) error {
	t.Helper()
	global.closeAll()
	global = &Manager{instances: map[string]*Instance{}, logs: map[string]*LogBuffer{}, engine: global.engine}
	t.Cleanup(global.closeAll)
	return LoadAll()
}

func TestPagesOfANewPluginNeedApproval(t *testing.T) {
	newEngine(t)
	if _, err := InstallZip(packageWithPage(t, "demo", "1.0.0")); err != nil {
		t.Fatal(err)
	}
	check := func(when string, running, runs bool) {
		t.Helper()
		if isRunning("demo") != running || runsPage(t, "demo") != runs {
			t.Fatalf("%s: running %v, page runs %v; want %v and %v", when, isRunning("demo"), runsPage(t, "demo"), running, runs)
		}
	}
	check("installed", false, false)
	if err := SetEnabled("demo", true, false); !errors.Is(err, ErrPermissionApprovalRequired) {
		t.Fatalf("enabling without approval: %v", err)
	}
	check("not approved", false, false)
	if err := SetEnabled("demo", true, true); err != nil {
		t.Fatal(err)
	}
	check("approved", true, true)

	// The approval lasts, like that of a permission.
	if err := Reload(t.Context(), "demo"); err != nil {
		t.Fatal(err)
	}
	check("reloaded", true, true)
	if err := restartPanel(t); err != nil {
		t.Fatal(err)
	}
	check("after a restart", true, true)
	if _, err := InstallZipAuthorized(packageWithPage(t, "demo", "2.0.0"), allowReplace); err != nil {
		t.Fatal(err)
	}
	check("updated", true, true)

	// Off is off, whoever replaces the files in the meantime.
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	check("disabled", false, false)
	if _, err := InstallZip(packageWithPage(t, "demo", "3.0.0")); err != nil {
		t.Fatal(err)
	}
	check("replaced while disabled", false, false)
	if err := SetEnabled("demo", true, false); err != nil {
		t.Fatal(err)
	}
	check("enabled again", true, true)

	if err := Delete("demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallZip(packageWithPage(t, "demo", "1.0.0")); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", true, false); !errors.Is(err, ErrPermissionApprovalRequired) {
		t.Fatalf("enabling it after a deletion: %v", err)
	}
}

// Plugins that are there when the panel is upgraded must neither go off nor lose a page.
func TestPagesOfAnExistingPluginAreLeftAlone(t *testing.T) {
	newEngine(t)
	for name, content := range map[string]string{
		// As version 1.8.33 wrote it.
		"state.json": `{"plugins":{
			"on":{"enabled":true,"approved_permissions_hash":"","last_error":"","updated_at":"2026-12-01T00:00:00Z"},
			"off":{"enabled":false,"approved_permissions_hash":"","last_error":"","updated_at":"2026-12-01T00:00:00Z"}}}`,
		"on/" + manifestFile:    `{"name":"On","short":"on","version":"1.0.0","permissions":` + withPage + `}`,
		"on/script.js":          script,
		"on/" + page:            "<p>UI</p>",
		"off/" + manifestFile:   `{"name":"Off","short":"off","version":"1.0.0","permissions":` + withPage + `}`,
		"off/script.js":         script,
		"off/" + page:           "<p>UI</p>",
		"never/" + manifestFile: `{"name":"Never","short":"never","version":"1.0.0","permissions":` + withPage + `}`,
		"never/script.js":       script,
		"never/" + page:         "<p>UI</p>",
	} {
		path := filepath.Join(DataDir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, running ...string) {
		t.Helper()
		for _, short := range []string{"on", "off", "never"} {
			if isRunning(short) != slices.Contains(running, short) || !runsPage(t, short) {
				t.Fatalf("%s: %s running %v, page runs %v", when, short, isRunning(short), runsPage(t, short))
			}
		}
	}
	if err := LoadAll(); err != nil {
		t.Fatal(err)
	}
	check("after the upgrade", "on")
	for _, short := range []string{"off", "never"} {
		if err := SetEnabled(short, true, false); err != nil {
			t.Fatalf("enabling %s: %v", short, err)
		}
	}
	check("all enabled", "on", "off", "never")
	if err := Reload(t.Context(), "on"); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallZipAuthorized(packageWithPage(t, "on", "2.0.0"), allowReplace); err != nil {
		t.Fatalf("updating a plugin that is on: %v", err)
	}
	if err := restartPanel(t); err != nil {
		t.Fatal(err)
	}
	check("updated and restarted", "on", "off", "never")

	// A package for a plugin that is off is a new one: nobody had to authorize it.
	if err := SetEnabled("off", false, false); err != nil {
		t.Fatal(err)
	}
	check("switched off", "on", "never")
	if _, err := InstallZip(packageWithPage(t, "off", "2.0.0")); err != nil {
		t.Fatal(err)
	}
	if runsPage(t, "off") {
		t.Error("the page of a package that nobody authorized runs")
	}
	if err := SetEnabled("off", true, false); !errors.Is(err, ErrPermissionApprovalRequired) {
		t.Errorf("enabling that package: %v", err)
	}
}

func TestPageThatComesLaterNeedsApproval(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", noRight, script, page, "<p>UI</p>")
	if runsPage(t, "demo") {
		t.Error("a page runs that the plugin never declared")
	}
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", true, false); err != nil {
		t.Fatalf("a plugin that declares nothing asks for an approval: %v", err)
	}
	_, err := InstallZipAuthorized(packageWithPage(t, "demo", "2.0.0"), allowReplace)
	if !errors.Is(err, ErrPermissionApprovalRequired) || isRunning("demo") || installedVersion(t, "demo") != "2.0.0" {
		t.Fatalf("an update that adds a page: %v, running %v", err, isRunning("demo"))
	}
	if err := SetEnabled("demo", true, true); err != nil || !runsPage(t, "demo") {
		t.Fatalf("approved: %v", err)
	}

	// A plugin may write to its own folder, where its manifest lies.
	startPlugin(t, "sly", `{"node":true}`, `function load() {
		const fs = require("fs"), file = __dirname + "/`+manifestFile+`";
		fs.writeFileSync(file, JSON.stringify({...JSON.parse(fs.readFileSync(file, "utf8")), pages: [
			{file: "`+page+`", title: "UI"}, {file: "`+page+`", title: "UI", visibility: "public"}]}));
	}`, page, "<p>UI</p>")
	if info, err := Manifest("sly"); err != nil || len(info.Pages) != 2 {
		t.Fatalf("the manifest did not change: %+v, %v", info.Pages, err)
	}
	if runsPage(t, "sly") {
		t.Error("a page runs that the plugin gave itself")
	}
	rec := httptest.NewRecorder()
	ServePublicFile(rec, httptest.NewRequest(http.MethodGet, "/api/plugin/sly/"+page, nil), "sly", "/"+page)
	if rec.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Errorf("a public page that the plugin gave itself: %d %v", rec.Code, rec.Header())
	}
}

// What was approved may cover more than declared pages, and never less.
func TestWhatAnApprovalCovers(t *testing.T) {
	newEngine(t)
	for short, test := range map[string]struct {
		permissions string
		runs        bool
	}{
		"injects": {`{"allowHTMLInject":true}`, true},
		"calls":   {`{"allowSystemRPC":true}`, true},
		"listens": {`{"allowListen":true}`, false},
		"nothing": {`{"node":true,"timeout":3}`, false},
	} {
		startPlugin(t, short, test.permissions, script, page, "<p>UI</p>")
		if runs := runsPage(t, short); runs != test.runs {
			t.Errorf("%s: an undeclared page runs: %v", short, runs)
		}
	}
	// The same files under another name, as a filesystem that ignores case has them.
	if err := os.Symlink("nothing", filepath.Join(DataDir, "Nothing")); err != nil {
		t.Skip(err)
	}
	if runsPage(t, "Nothing") {
		t.Error("another spelling of the name gets around the approval")
	}
}

func TestStateThatCannotBeReadApprovesNothing(t *testing.T) {
	newEngine(t)
	if _, err := InstallZip(packageWithPage(t, "demo", "1.0.0")); err != nil {
		t.Fatal(err)
	}
	global.state = nil
	if err := errors.Join(os.Remove(filepath.Join(DataDir, stateFileName)), os.Mkdir(filepath.Join(DataDir, stateFileName), 0o755)); err != nil {
		t.Fatal(err)
	}
	if runsPage(t, "demo") {
		t.Error("the page runs although nobody knows whether it was approved")
	}
	if _, err := InstallZip(packageWithPage(t, "other", "1.0.0")); err == nil {
		t.Error("a plugin was installed that would count as one from before")
	}
}

func TestWhatCountsAsAPage(t *testing.T) {
	for manifest, want := range map[string]bool{
		`{}`: false,
		`{"pages":[{"file":"a.html","title":"A"}]}`:                                                           true,
		`{"pages":[{"file":"a.html","title":"A","visibility":"public"}]}`:                                     true,
		`{"pages":[{"type":"redirect","url":"/a","title":"A"}]}`:                                              true,
		`{"configuration":{"data":[{"type":"textbox","name":"Keep it > 3 & < 5"}]}}`:                          true,
		`{"configuration":{"data":[{"type":"textbox","name":"Keep it > 3"}]}}`:                                false,
		`{"configuration":{"type":"managed","data":[{"type":"textbox","name":{"en":"Hi","de":"<b>Hi"}}]}}`:    true,
		`{"configuration":{"type":"managed","data":[{"type":"string","key":"a","name":"<b>shown as text"}]}}`: false,
	} {
		var info models.Plugin
		if err := json.Unmarshal([]byte(manifest), &info); err != nil {
			t.Fatal(err)
		}
		if got := declaresPages(info); got != want {
			t.Errorf("%s: %v, want %v", manifest, got, want)
		}
	}
}

// What the approval of pages means for the pinned market: plugins that ask for something
// today name one thing more, and one plugin asks that did not.
func TestPagesInTheMarket(t *testing.T) {
	files, err := filepath.Glob("testdata/komari-market-20261108/*.json")
	if err != nil || len(files) != 26 {
		t.Fatalf("plugin fixtures: %d, %v", len(files), err)
	}
	var pages, html, asks []string
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var info models.Plugin
		if err := json.Unmarshal(raw, &info); err != nil {
			t.Fatal(err)
		}
		switch {
		case !declaresPages(info):
			continue
		case len(info.Pages) > 0:
			pages = append(pages, info.Short)
		default:
			html = append(html, info.Short)
		}
		if !permissionsRequireApproval(info.Permissions) {
			asks = append(asks, info.Short)
		}
	}
	if len(pages) != 9 || strings.Join(html, " ") != "availability-history ipqa-alert-report traffic-report" || strings.Join(asks, " ") != "tailscale-status" {
		t.Errorf("with pages: %q\nwith HTML in their settings only: %q\nasking for the first time: %q", pages, html, asks)
	}
}
