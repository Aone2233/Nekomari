package router

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/upload"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
)

// A package that replaces an enabled plugin starts running at once under the
// permissions approved for the old code, so both ways of installing one must ask
// for the second factor, and must leave the installed code alone when refusing.
// A new or disabled plugin is inert until it is enabled and needs no code.
func TestReplacingAnEnabledPluginNeedsASecondFactorAndIsAudited(t *testing.T) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:hardening?mode=memory&cache=shared"
	db := dbcore.GetDBInstance()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	username := "pluginreplace" + strings.ReplaceAll(uuid.NewString(), "-", "")
	user, err := accounts.CreateAccount(username, "test-only-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = accounts.DeleteAccountByUsername(username) })
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "plugin-replace"})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(user.UUID, factor.Secret()); err != nil {
		t.Fatal(err)
	}
	session, err := accounts.CreateSession(user.UUID, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}

	oldData, oldStorage, oldRoot := plugin.DataDir, plugin.StorageDir, upload.DefaultStore.Root
	plugin.DataDir, plugin.StorageDir, upload.DefaultStore.Root = t.TempDir(), t.TempDir(), t.TempDir()
	t.Cleanup(func() {
		_ = plugin.SetEnabled("replace-probe", false, false)
		plugin.DataDir, plugin.StorageDir, upload.DefaultStore.Root = oldData, oldStorage, oldRoot
	})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(api.ControlBodyLimit(), api.IdentityMiddleware(), api.PrivateSiteMiddleware())
	Register(r)

	type answer struct {
		code int
		body string
		data map[string]any
	}
	send := func(target, contentType string, body []byte, code string) answer {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.AddCookie(&http.Cookie{Name: "session_token", Value: session})
		if code != "" {
			req.Header.Set("X-2FA-Code", code)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var envelope struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &envelope)
		return answer{w.Code, w.Body.String(), envelope.Data}
	}
	post := func(target string, body any, code string) answer {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return send(target, "application/json", raw, code)
	}
	stage := func(archive []byte) string {
		t.Helper()
		got := post("/api/admin/upload/init", map[string]any{"purpose": "plugin", "size": len(archive), "filename": "p.zip"}, "")
		id, _ := got.data["upload_id"].(string)
		if got.code != http.StatusOK || id == "" {
			t.Fatalf("init = %d %s", got.code, got.body)
		}
		var form bytes.Buffer
		w := multipart.NewWriter(&form)
		_ = w.WriteField("upload_id", id)
		_ = w.WriteField("chunk_index", "0")
		part, err := w.CreateFormFile("chunk_data", "chunk-0")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(archive)
		_ = w.Close()
		if got := send("/api/admin/upload/chunk", w.FormDataContentType(), form.Bytes(), ""); got.code != http.StatusOK {
			t.Fatalf("chunk = %d %s", got.code, got.body)
		}
		return id
	}
	merge := func(id, code string) answer {
		return post("/api/admin/upload/merge", map[string]any{"upload_id": id}, code)
	}
	totpCode := func() string {
		t.Helper()
		code, err := totp.GenerateCode(factor.Secret(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	wrongCode := func() string {
		if totpCode() == "000000" {
			return "000001"
		}
		return "000000"
	}
	assertInstalled := func(version string) {
		t.Helper()
		script, err := os.ReadFile(filepath.Join(plugin.DataDir, "replace-probe", "script.js"))
		if err != nil || !strings.Contains(string(script), "v"+version+";") {
			t.Fatalf("installed script = %q, %v; want version %s", script, err, version)
		}
		for _, info := range plugin.List() {
			if info.Short == "replace-probe" && info.Enabled && !info.Running {
				t.Fatal("the enabled plugin is not running")
			}
		}
	}
	assertRefused := func(got answer, reason string) {
		t.Helper()
		if got.code != http.StatusForbidden || got.data["second_factor"] != reason {
			t.Fatalf("answer = %d %s; want 403 with second_factor %q", got.code, got.body, reason)
		}
	}
	auditLines := func() []string {
		t.Helper()
		var rows []models.Log
		if err := db.Where("uuid = ? AND message LIKE ?", user.UUID, "install plugin:%").Order("id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		lines := make([]string, len(rows))
		for i, row := range rows {
			lines[i] = row.Message
			if row.MsgType != "warn" {
				t.Errorf("audit line %q has type %q", row.Message, row.MsgType)
			}
		}
		return lines
	}
	assertAudit := func(want ...string) {
		t.Helper()
		if got := auditLines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("audit lines = %q, want %q", got, want)
		}
	}

	// A new plugin, then the same plugin while disabled: no code either time.
	want := []string{}
	for _, version := range []string{"1.0.0", "1.0.1"} {
		if got := merge(stage(pluginProbeZip(t, version, "")), ""); got.code != http.StatusOK {
			t.Fatalf("installing a plugin that is not enabled = %d %s", got.code, got.body)
		}
		want = append(want, fmt.Sprintf("install plugin:replace-probe version %q from upload", version))
	}
	assertInstalled("1.0.1")
	assertAudit(want...)

	if err := plugin.SetEnabled("replace-probe", true, true); err != nil {
		t.Fatal(err)
	}

	// Upload: refused without a code and with a wrong one, then the same staged
	// upload completes with a valid one.
	id := stage(pluginProbeZip(t, "2.0.0", ""))
	assertRefused(merge(id, ""), "required")
	assertRefused(merge(id, wrongCode()), "invalid")
	assertInstalled("1.0.1")
	assertAudit(want...)
	if got := merge(id, totpCode()); got.code != http.StatusOK {
		t.Fatalf("merge with a code = %d %s", got.code, got.body)
	}
	assertInstalled("2.0.0")
	want = append(want, `install plugin:replace-probe version "2.0.0" from upload (replaced an enabled plugin)`)
	assertAudit(want...)
	if got := merge(id, totpCode()); got.code != http.StatusNotFound {
		t.Fatalf("a completed upload is still staged: %d %s", got.code, got.body)
	}

	// Market: refused before the catalog is even fetched, then installed.
	archive := pluginProbeZip(t, "3.0.0", "")
	digest := sha256.Sum256(archive)
	fetches, listed := 0, "3.0.1"
	var market *httptest.Server
	market = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fetches++
		if req.URL.Path == "/p.zip" {
			_, _ = w.Write(archive)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"plugins": []map[string]any{{
			"name": "Probe", "short": "replace-probe", "version": listed, "author": "test",
			"url": market.URL, "download": market.URL + "/p.zip", "sha256": hex.EncodeToString(digest[:]),
		}}})
	}))
	t.Cleanup(market.Close)
	if err := config.Set(config.SSRFProtectionEnabledKey, false); err != nil {
		t.Fatal(err)
	}
	if err := config.Set(config.PluginMarketSourcesKey, []map[string]any{{"id": "probe", "name": "Probe", "url": market.URL + "/v1.json", "enabled": true}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM configs WHERE key IN ?", []string{config.SSRFProtectionEnabledKey, config.PluginMarketSourcesKey})
	})
	install := map[string]any{"source_id": "probe", "short": "replace-probe"}
	assertRefused(post("/api/admin/plugin/market/install", install, ""), "required")
	if fetches != 0 {
		t.Fatalf("a refused market install made %d requests", fetches)
	}
	assertInstalled("2.0.0")
	// A package that is not the one in the catalog is refused, not installed first.
	if got := post("/api/admin/plugin/market/install", install, totpCode()); got.code != http.StatusBadRequest {
		t.Fatalf("market install of another version = %d %s", got.code, got.body)
	}
	assertInstalled("2.0.0")
	assertAudit(want...)
	listed = "3.0.0"
	if got := post("/api/admin/plugin/market/install", install, totpCode()); got.code != http.StatusOK {
		t.Fatalf("market install with a code = %d %s", got.code, got.body)
	}
	assertInstalled("3.0.0")
	want = append(want, `install plugin:replace-probe version "3.0.0" from market source probe `+market.URL+`/p.zip (replaced an enabled plugin)`)
	assertAudit(want...)

	// The new code landed on disk even though it failed to start, so it is recorded.
	if got := merge(stage(pluginProbeZip(t, "4.0.0", "throw new Error('boom');")), totpCode()); got.code != http.StatusBadRequest {
		t.Fatalf("a package that fails to load = %d %s", got.code, got.body)
	}
	want = append(want, `install plugin:replace-probe version "4.0.0" from upload (replaced an enabled plugin) (failed after changes began)`)
	assertAudit(want...)

	// Who has no tries at a code left has to wait. The upload stays, as after any refusal, so
	// it can be completed then. (The package that failed has left the plugin disabled.)
	if got := merge(stage(pluginProbeZip(t, "5.0.0", "")), ""); got.code != http.StatusOK {
		t.Fatalf("installing over a disabled plugin = %d %s", got.code, got.body)
	}
	if err := plugin.SetEnabled("replace-probe", true, true); err != nil {
		t.Fatal(err)
	}
	id = stage(pluginProbeZip(t, "6.0.0", ""))
	for range 5 {
		merge(id, wrongCode())
	}
	if got := merge(id, totpCode()); got.code != http.StatusTooManyRequests || got.data["second_factor"] != "throttled" {
		t.Fatalf("merge without a try left = %d %s", got.code, got.body)
	}
	assertRefused(merge(id, ""), "required")
	assertInstalled("5.0.0")
}

func pluginProbeZip(t *testing.T, version, script string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"komari-plugin.json": `{"name":"Probe","short":"replace-probe","version":"` + version + `","author":"test"}`,
		"script.js":          "// v" + version + ";\n" + script,
	} {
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
	return buf.Bytes()
}
