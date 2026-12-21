package admin

import (
	"os"
	"path/filepath"
	"testing"
)

func writeThemeDir(t *testing.T, root, dir, manifest string) {
	t.Helper()
	path := filepath.Join(root, dir)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "komari-theme.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 旧安装器把上一个版本留在 <short>.bak-<时间戳>，manifest 里的 short 仍是原 short。
// 这些目录删不得也切不得：DeleteTheme 与 SetTheme 都按 short 定位，于是「删掉 v2.0.1
// 那张卡片」删掉的是正在使用的 SAO 目录。它们不该出现在列表里。
func TestListThemeDirectoriesSkipsCopiesThatDoNotMatchTheirShort(t *testing.T) {
	t.Chdir(t.TempDir())
	root := "./data/theme"
	writeThemeDir(t, root, "SAO", `{"name":"Komari-Theme-SAO","short":"SAO","version":"2.5.1"}`)
	writeThemeDir(t, root, "SAO.bak-20261126-0027", `{"name":"Komari-Theme-SAO","short":"SAO","version":"2.0.2"}`)
	writeThemeDir(t, root, "SAO.bak-20261119-0303", `{"name":"Komari-Theme-SAO","short":"SAO","version":"2.0.1"}`)
	writeThemeDir(t, root, "bento", `{"name":"Bento","short":"bento","version":"1.0.0"}`)
	// A directory without a manifest is not a theme at all and stays out silently.
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	themes, skipped, err := listThemeDirectories(root)
	if err != nil {
		t.Fatal(err)
	}

	// Default theme + SAO + bento.
	var installed []string
	for _, theme := range themes {
		if theme.Short != "default" {
			installed = append(installed, theme.Short)
		}
	}
	if len(installed) != 2 || installed[0] != "SAO" || installed[1] != "bento" {
		t.Fatalf("installed themes = %v, want [SAO bento]", installed)
	}
	if len(skipped) != 2 || skipped[0] != "SAO.bak-20261119-0303" || skipped[1] != "SAO.bak-20261126-0027" {
		t.Fatalf("skipped = %v, want the two stale copies in name order", skipped)
	}
	for _, theme := range themes {
		if theme.Short == "SAO" && theme.Version != "2.5.1" {
			t.Fatalf("the listed SAO is version %q: a copy was listed under the live short", theme.Version)
		}
	}
}

func TestListThemeDirectoriesReportsUnreadableRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, _, err := listThemeDirectories("./does-not-exist"); err == nil {
		t.Fatal("a missing theme directory must be an error here; the caller maps it to a 500")
	}
}
