package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/gin-gonic/gin"
)

// Downloading the backup was the one admin action that left no trace.
//
// `GET /api/admin/download/backup` hands out a zip containing `users` (password
// hashes, session tokens) and every node's Agent token. Its RPC neighbours that
// touch the same data — `admin:exportConfigSecrets`, `admin:clearRecords`,
// `admin:vacuumDatabase` — all write an audit line; the 2FA and user-update
// handlers beside it in `web/api/admin` do too. This handler wrote nothing, so a
// stolen admin session could take a full copy of the database and the log would
// show the login and nothing else.
//
// The assertion is on the log row, not on the file having been produced: the point
// of the change is the record, and a test for the zip would pass without it.
func TestDownloadBackupWritesAnAuditLine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("data", "backup"), 0o755); err != nil {
		t.Fatalf("create data directory: %v", err)
	}

	oldType, oldFile := flags.DatabaseType, flags.DatabaseFile
	t.Cleanup(func() { flags.DatabaseType, flags.DatabaseFile = oldType, oldFile })
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:" + filepath.ToSlash(filepath.Join("data", "komari.db"))
	if err := dbcore.Initialize(); err != nil {
		t.Fatalf("initialise the test database: %v", err)
	}
	// The handler refuses to label a backup it cannot take from an active SQLite
	// metric store, so one has to exist before the download can reach the audit
	// line. The default config already points at ./data/metrics.db.
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatalf("initialise the test metric store: %v", err)
	}
	// `t.Context()` is already cancelled when cleanups run, so passing it here would
	// make the close give up and leave metrics.db open — which on Windows makes the
	// TempDir removal fail and the test report an error that has nothing to do with
	// what it checks. A fresh context is what the close needs.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := metricstore.CloseStoreContext(ctx); err != nil {
			t.Errorf("close the test metric store: %v", err)
		}
	})

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/admin/download/backup", nil)
	context.Set("uuid", "audit-actor-uuid")

	DownloadBackup(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("DownloadBackup returned %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	var entries []models.Log
	if err := dbcore.GetDBInstance().
		Where("message LIKE ?", "downloaded backup archive:%").
		Find(&entries).Error; err != nil {
		t.Fatalf("read the audit log: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("found %d audit entries for the backup download, want exactly 1:\n"+
			"A backup download is the only record of the database leaving the machine.",
			len(entries))
	}
	entry := entries[0]
	if entry.UUID != "audit-actor-uuid" {
		t.Errorf("audit entry names actor %q, want the downloading account: without it the "+
			"line says a backup was taken but not by whom", entry.UUID)
	}
	if entry.MsgType != "warn" {
		t.Errorf("audit entry type is %q, want \"warn\": it is the same class as reading "+
			"a client token, not routine page traffic", entry.MsgType)
	}
	if !strings.Contains(entry.Message, "backup-") {
		t.Errorf("audit entry %q does not name the archive, so the file on disk cannot be "+
			"matched to the event", entry.Message)
	}
}
