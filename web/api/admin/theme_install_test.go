package admin

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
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
	// The last two are names that a restore refuses, and with them the whole backup.
	for _, name := range []string{"assets/main.js/child", "assets/main.js", "komari-theme.json", "assets/12:30.svg", "assets/\xb2\xe2.svg"} {
		if _, err := extractAndValidateTheme(themeInstallFixture(t, "bad", name)); err == nil {
			t.Errorf("accepted %q", name)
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

// The panel serves files out of the installed directory while an update runs.
// Two renames answer ENOENT between them, and this loop is what would have
// caught that: the atomic exchange cannot.
func TestThemeUpdateNeverLeavesTheThemeMissing(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the atomic swap is Linux-only")
	}
	t.Chdir(t.TempDir())
	if _, err := extractAndValidateTheme(themeInstallFixture(t, "old")); err != nil {
		t.Fatal(err)
	}
	var missing int32
	stop := make(chan struct{})
	reader := make(chan struct{})
	go func() {
		defer close(reader)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := os.Stat("data/theme/preview/komari-theme.json"); errors.Is(err, os.ErrNotExist) {
				atomic.AddInt32(&missing, 1)
			}
		}
	}()
	for i := 0; i < 40; i++ {
		if _, err := extractAndValidateTheme(themeInstallFixture(t, "new")); err != nil {
			close(stop)
			<-reader
			t.Fatalf("update %d: %v", i, err)
		}
	}
	close(stop)
	<-reader
	if missing != 0 {
		t.Errorf("theme was missing %d times across 40 updates", missing)
	}
}

// Pins that the one-rename path is the one actually taken, rather than a
// silent fallback that would reintroduce the window.
func TestThemeExchangeReplacesDirectoryInOneStep(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("no directory exchange on this target")
	}
	root := t.TempDir()
	installed := filepath.Join(root, "preview")
	staged := filepath.Join(root, ".install-x", "next")
	for _, dir := range []string{installed, staged} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(installed, "marker"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "marker"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	swapped, err := exchangeThemeDirectories(installed, staged)
	if err != nil {
		t.Fatal(err)
	}
	if !swapped {
		t.Skip("this filesystem cannot exchange directories; the two-rename path applies")
	}
	for dir, want := range map[string]string{installed: "new", staged: "old"} {
		data, err := os.ReadFile(filepath.Join(dir, "marker"))
		if err != nil || string(data) != want {
			t.Fatalf("%s holds %q, want %q: %v", dir, data, want, err)
		}
	}
}

func TestThemeStagingSweepRemovesOnlyAbandonedDirectories(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, themeStagingPrefix+"stale")
	fresh := filepath.Join(root, themeStagingPrefix+"fresh")
	installed := filepath.Join(root, "preview")
	for _, dir := range []string{stale, fresh, installed} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * themeStagingMaxAge)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	sweepThemeStaging(root, time.Now())
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("abandoned staging directory survived: %v", err)
	}
	for _, dir := range []string{fresh, installed} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("%s was removed: %v", filepath.Base(dir), err)
		}
	}
}
