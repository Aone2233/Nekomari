package plugin

import (
	"archive/zip"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:komari_plugin_test?mode=memory&cache=shared"
	db := dbcore.GetDBInstance()
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	os.Exit(m.Run())
}

// withTempDataDir redirects DataDir and StorageDir and resets the global
// manager for the duration of a test. It also removes the settings that plugins
// saved: they are in the database, which all tests share.
func withTempDataDir(t *testing.T) {
	t.Helper()
	oldDir := DataDir
	oldStorage := StorageDir
	oldGlobal := global
	DataDir = t.TempDir()
	StorageDir = t.TempDir()
	mgr := &Manager{
		instances: make(map[string]*Instance),
		logs:      make(map[string]*LogBuffer),
	}
	global = mgr
	t.Cleanup(func() {
		if err := dbcore.GetDBInstance().Delete(&models.PluginConfiguration{}, "1 = 1").Error; err != nil {
			t.Errorf("remove plugin settings: %v", err)
		}
	})
	t.Cleanup(mgr.closeAll) // release runtimes before TempDir removal
	t.Cleanup(func() {
		DataDir = oldDir
		StorageDir = oldStorage
		global = oldGlobal
	})
}

// writePluginZip creates a plugin ZIP from a name -> content map.
func writePluginZip(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plugin.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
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
	return path
}

// newEngine returns an HTTP engine with a fresh plugin manager behind it.
func newEngine(t *testing.T) *gin.Engine {
	t.Helper()
	withTempDataDir(t)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Init(engine)
	return engine
}

// pluginPackage writes a package whose script has the server module in scope. More
// files follow as pairs of name and content.
func pluginPackage(t *testing.T, short, version, permissions, script string, files ...string) string {
	t.Helper()
	content := map[string]string{
		"komari-plugin.json": fmt.Sprintf(`{"name":%q,"short":%q,"version":%q,"permissions":%s}`, short, short, version, permissions),
		"script.js":          "const server = require(\"server\");\n" + script,
	}
	for i := 0; i < len(files); i += 2 {
		content[files[i]] = files[i+1]
	}
	return writePluginZip(t, content)
}

// startPlugin installs a plugin and enables it with the permissions it declares.
func startPlugin(t *testing.T, short, permissions, script string, files ...string) {
	t.Helper()
	if _, err := InstallZip(pluginPackage(t, short, "1.0.0", permissions, script, files...)); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(short, true, true); err != nil {
		t.Fatal(err)
	}
}

func allowReplace(models.Plugin) error { return nil }

func fetch(handler http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func waitForLog(t *testing.T, short, want string) {
	t.Helper()
	for range 500 {
		if strings.Contains(GetLogs(short), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the log of %s never contained %q:\n%s", short, want, GetLogs(short))
}

// orderedZip writes entries in the given order, and may repeat a name.
func orderedZip(t *testing.T, files ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plugin.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for i := 0; i < len(files); i += 2 {
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: files[i], Method: zip.Deflate, NonUTF8: !utf8.ValidString(files[i])})
		if err == nil {
			_, err = entry.Write([]byte(files[i+1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}
