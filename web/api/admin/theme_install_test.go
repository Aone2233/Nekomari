package admin

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func themeInstallFixture(t *testing.T, content string, extra ...string) string {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	add := func(name, body string, mode os.FileMode) {
		header := &zip.FileHeader{Name: name}
		header.SetMode(mode)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if _, err = entry.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("komari-theme.json", `{"name":"Preview","short":"preview","version":"1.0.0"}`, 0o777)
	add("assets/", "", os.ModeDir|0o777)
	add("assets/main.js", content, 0o777)
	for _, name := range extra {
		add(name, "duplicate", 0o644)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "preview.zip")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestThemeStagingPreservesOld(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := extractAndValidateTheme(themeInstallFixture(t, "old")); err != nil {
		t.Fatal(err)
	}
	assertContent := func(want string) {
		t.Helper()
		data, err := os.ReadFile("data/theme/preview/assets/main.js")
		if err != nil || string(data) != want {
			t.Fatalf("installed %q, want %q: %v", data, want, err)
		}
		entries, err := os.ReadDir("data/theme")
		if err != nil || len(entries) != 1 || entries[0].Name() != "preview" {
			t.Fatalf("unexpected staging residue: %v %v", entries, err)
		}
	}
	for _, name := range []string{"assets/main.js/child", "assets/main.js", "komari-theme.json"} {
		if _, err := extractAndValidateTheme(themeInstallFixture(t, "bad", name)); err == nil {
			t.Errorf("accepted conflicting %s", name)
		}
		assertContent("old")
	}
	if _, err := installThemeArchive(themeInstallFixture(t, "wrong target"), "elsewhere"); err == nil {
		t.Fatal("accepted a mismatched update")
	}
	assertContent("old")
	if _, err := extractAndValidateTheme(themeInstallFixture(t, "new")); err != nil {
		t.Fatal(err)
	}
	assertContent("new")
}

func TestThemeDownloadsAreIndependent(t *testing.T) {
	t.Chdir(t.TempDir())
	first, err := saveThemeArchive([]byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(first)
	second, err := saveThemeArchive([]byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(second)
	if data, err := os.ReadFile(first); err != nil || string(data) != "first" || first == second {
		t.Fatalf("shared temporary archive: %q %v", data, err)
	}
	paths := []string{themeInstallFixture(t, "one"), themeInstallFixture(t, "two")}
	done := make(chan error, len(paths))
	for _, path := range paths {
		go func() { _, err := extractAndValidateTheme(path); done <- err }()
	}
	for range paths {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	data, err := os.ReadFile("data/theme/preview/assets/main.js")
	if err != nil || (string(data) != "one" && string(data) != "two") {
		t.Fatalf("invalid final tree: %q %v", data, err)
	}
}

func TestThemePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix mode bits")
	}
	t.Chdir(t.TempDir())
	if _, err := extractAndValidateTheme(themeInstallFixture(t, "ok")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"assets", "assets/main.js", "komari-theme.json"} {
		info, err := os.Stat(filepath.Join("data/theme/preview", name))
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o644)
		if info.IsDir() {
			want = 0o755
		}
		if got := info.Mode().Perm(); got & ^want != 0 || got&0o600 != 0o600 {
			t.Fatalf("%s inherited archive mode %o", name, got)
		}
	}
}
