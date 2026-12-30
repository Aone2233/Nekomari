package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func servedPublic(short, name string) string {
	status, body := served(ServePublicFile, short, name)
	return fmt.Sprintf("%d %s", status, body)
}

// Whatever a public page's folder leads to is handed to anyone who asks.
func TestLinksLeadNowhereElse(t *testing.T) {
	engine := newEngine(t)
	secret := filepath.Join(filepath.Dir(DataDir), "panel.db")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"Demo","short":"demo","version":"1.0.0","permissions":{"allowRoutes":true},"pages":[{"file":"web/index.html","title":"Page","visibility":"public"}]}`
	if _, err := InstallZip(writePluginZip(t, map[string]string{
		manifestFile:     manifest,
		"script.js":      `function load() { require("server").static("/demo", "web"); }`,
		"web/index.html": "page",
	})); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", true, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StorageDir, "demo", "report.txt"), []byte("report"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"file":   secret,
		"folder": filepath.Dir(secret),
		"stored": filepath.Join(StorageDir, "demo"),
	} {
		absolute, err := filepath.Abs(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(absolute, filepath.Join(DataDir, "demo", "web", link)); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	}
	for name, want := range map[string]string{
		"web/index.html":        "200 page",
		"web/file":              "404 ",
		"web/folder/panel.db":   "404 ",
		"web/stored/report.txt": "200 report",
	} {
		if got := servedPublic("demo", name); got != want {
			t.Errorf("public page, %s: %q, want %q", name, got, want)
		}
		status, body := served(ServeFile, "demo", name)
		if got := fmt.Sprintf("%d %s", status, body); got != want {
			t.Errorf("admin page, %s: %q, want %q", name, got, want)
		}
		static := fetch(WrapHandler(engine), "/demo/"+name[len("web/"):])
		if got := fmt.Sprintf("%d %s", static.Code, static.Body.String()); got != want {
			t.Errorf("server.static, %s: %q, want %q", name, got, want)
		}
	}
}

// The plugin's top folder also holds its script and whatever it writes there.
func TestPublicPagesShareOnlyTheirOwnFolder(t *testing.T) {
	newEngine(t)
	page := func(file, visibility string) string {
		return fmt.Sprintf(`{"file":%q,"title":"Page","visibility":%q}`, file, visibility)
	}
	manifest := `{"name":"Demo","short":"demo","version":"1.0.0","pages":[` +
		page("status.html", "public") + `,` + page("web/index.html", "public") + `,` + page("web/admin/index.html", "admin") + `,` + page("web/settings.html", "admin") + `]}`
	if _, err := InstallZip(writePluginZip(t, map[string]string{
		manifestFile:           manifest,
		"script.js":            `function load() {}`,
		"status.html":          "status",
		"notes.json":           "private",
		"web/index.html":       "page",
		"web/style.css":        "style",
		"web/settings.html":    "settings",
		"web/admin/index.html": "admin",
	})); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled("demo", true, true); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"status.html":          "200 status",
		"web/index.html":       "200 page",
		"web/style.css":        "200 style",
		"script.js":            "404 ",
		manifestFile:           "404 ",
		"notes.json":           "404 ",
		"":                     "404 ",
		"web/settings.html":    "404 ",
		"web/admin/index.html": "404 ",
		"web/admin/":           "404 ",
		"web/../notes.json":    "404 ",
	} {
		if got := servedPublic("demo", name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
