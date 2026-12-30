package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/gin-gonic/gin"
)

// A market source is a distribution channel. Its URL decides whose catalog the
// panel reads, and the package URLs and sha256 sums the panel will accept come
// from that catalog, so creating or repointing a source chooses where code is
// fetched from. Installing from a source was already audited; the six writes
// that add, redirect or remove one were not, which meant an admin session could
// point the panel at a private catalog and the log would show only the installs
// that followed, not the change that made them possible.
//
// The assertions are on the log rows, not on the config write: the record is the
// point. The rejected branches are checked too. A URL that fails validation and
// an id that does not exist must leave no success line behind, or the log would
// claim a channel appeared or disappeared when nothing did.
func TestMarketSourceMutationsWriteAuditLines(t *testing.T) {
	gin.SetMode(gin.TestMode)
	readyAuditDB(t)

	for _, tc := range marketSourceAuditCases() {
		t.Run(tc.label, func(t *testing.T) {
			t.Cleanup(func() {
				tc.restore()
				dbcore.GetDBInstance().Where("uuid LIKE ?", "audit-market-"+tc.label+"%").Delete(&models.Log{})
			})

			actor := "audit-market-" + tc.label
			rejectedActor := actor + "-rejected"
			original := "https://example.invalid/" + tc.label + "-market-probe"
			moved := original + "-moved"

			recorder := callMarketSource(t, tc.create, http.MethodPost, entryBody(original), "", actor)
			if recorder.Code != http.StatusOK {
				t.Fatalf("creating a source returned %d, want 200: %s", recorder.Code, recorder.Body.String())
			}
			id := createdSourceID(t, recorder)
			createLine := "create " + tc.noun + ":" + id + " " + original
			assertMarketAuditLines(t, actor, createLine)

			recorder = callMarketSource(t, tc.update, http.MethodPut, entryBody(moved), id, actor)
			if recorder.Code != http.StatusOK {
				t.Fatalf("repointing a source returned %d, want 200: %s", recorder.Code, recorder.Body.String())
			}
			updateLine := "update " + tc.noun + ":" + id + " " + moved + " (was " + original + ")"
			assertMarketAuditLines(t, actor, createLine, updateLine)

			recorder = callMarketSource(t, tc.remove, http.MethodDelete, "", id, actor)
			if recorder.Code != http.StatusOK {
				t.Fatalf("deleting a source returned %d, want 200: %s", recorder.Code, recorder.Body.String())
			}
			deleteLine := "delete " + tc.noun + ":" + id + " " + moved
			assertMarketAuditLines(t, actor, createLine, updateLine, deleteLine)

			if code := callMarketSource(t, tc.create, http.MethodPost, entryBody("ftp://example.invalid/probe"), "", rejectedActor).Code; code != http.StatusBadRequest {
				t.Fatalf("a source with a non-HTTP URL returned %d, want 400", code)
			}
			if code := callMarketSource(t, tc.update, http.MethodPut, entryBody("https://example.invalid/"+tc.label+"-missing"), "no-such-source", rejectedActor).Code; code != http.StatusNotFound {
				t.Fatalf("updating an unknown source returned %d, want 404", code)
			}
			if code := callMarketSource(t, tc.remove, http.MethodDelete, "", "no-such-source", rejectedActor).Code; code != http.StatusNotFound {
				t.Fatalf("deleting an unknown source returned %d, want 404", code)
			}
			assertMarketAuditLines(t, rejectedActor)
		})
	}
}

type marketSourceAuditCase struct {
	label   string
	noun    string
	create  gin.HandlerFunc
	update  gin.HandlerFunc
	remove  gin.HandlerFunc
	restore func()
}

func marketSourceAuditCases() []marketSourceAuditCase {
	return []marketSourceAuditCase{
		{
			label:   "theme",
			noun:    "theme market source",
			create:  CreateThemeMarketSource,
			update:  UpdateThemeMarketSource,
			remove:  DeleteThemeMarketSource,
			restore: func() { _ = config.Set(config.ThemeMarketSourcesKey, defaultThemeMarketSources()) },
		},
		{
			label:   "plugin",
			noun:    "plugin market source",
			create:  CreatePluginMarketSource,
			update:  UpdatePluginMarketSource,
			remove:  DeletePluginMarketSource,
			restore: func() { _ = config.Set(config.PluginMarketSourcesKey, defaultPluginMarketSources()) },
		},
	}
}

func entryBody(sourceURL string) string {
	return `{"name":"audit probe","url":"` + sourceURL + `"}`
}

func callMarketSource(t *testing.T, handler gin.HandlerFunc, method, body, id, actor string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(method, "/api/admin/market/sources", strings.NewReader(body))
	context.Request.Header.Set("Content-Type", "application/json")
	context.Set("uuid", actor)
	if id != "" {
		context.Params = gin.Params{{Key: "id", Value: id}}
	}
	handler(context)
	return recorder
}

func createdSourceID(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode the created source from %q: %v", recorder.Body.String(), err)
	}
	if body.Data.ID == "" {
		t.Fatalf("the create response named no source id, so the update and delete cannot be matched to it: %s", recorder.Body.String())
	}
	return body.Data.ID
}

// assertMarketAuditLines compares the actor's whole audit history with the lines
// the test expects, so a test cannot pass by finding one right line while a
// misleading second one sits beside it.
// readyAuditDB opens a temporary database unless an earlier test already did.
func readyAuditDB(t *testing.T) {
	t.Helper()
	if dbcore.ReadyDBInstance() == nil {
		t.Chdir(t.TempDir())
		if err := os.MkdirAll("data", 0o755); err != nil {
			t.Fatalf("create data directory: %v", err)
		}
		oldType, oldFile := flags.DatabaseType, flags.DatabaseFile
		t.Cleanup(func() { flags.DatabaseType, flags.DatabaseFile = oldType, oldFile })
		flags.DatabaseType = flags.DatabaseTypeSQLite
		flags.DatabaseFile = "file:" + filepath.ToSlash(filepath.Join("data", "komari.db"))
		if err := dbcore.Initialize(); err != nil {
			t.Fatalf("initialise the test database: %v", err)
		}
	}
}

func assertMarketAuditLines(t *testing.T, actor string, want ...string) {
	t.Helper()
	var entries []models.Log
	if err := dbcore.GetDBInstance().Where("uuid = ?", actor).Find(&entries).Error; err != nil {
		t.Fatalf("read the audit log: %v", err)
	}
	missing := make(map[string]bool, len(want))
	for _, message := range want {
		missing[message] = true
	}
	for _, entry := range entries {
		if entry.MsgType != "warn" {
			t.Errorf("audit line %q has type %q, want \"warn\"", entry.Message, entry.MsgType)
		}
		if !missing[entry.Message] {
			t.Errorf("%s has audit line %q, which this branch should not write; expected only %q", actor, entry.Message, want)
		}
		delete(missing, entry.Message)
	}
	for message := range missing {
		t.Errorf("%s performed an action with no audit line for %q", actor, message)
	}
}
