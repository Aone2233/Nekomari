package admin

import (
	"net/http/httptest"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/web/upload"
	"github.com/gin-gonic/gin"
)

// The chunked upload is how the panel installs a theme file, and it was the one
// theme install that left no record. A rejected package must leave none, because
// the previous theme is still in place.
func TestThemeUploadWritesAnAuditLine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	readyAuditDB(t)
	t.Chdir(t.TempDir())
	const actor = "audit-theme-upload"
	t.Cleanup(func() { dbcore.GetDBInstance().Where("uuid = ?", actor).Delete(&models.Log{}) })

	finalize := func(archive string) error {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/api/admin/upload/merge", nil)
		c.Set("uuid", actor)
		_, err := finalizeThemeUpload(c, upload.Session{ArchivePath: archive})
		return err
	}

	if err := finalize(themeInstallFixture(t, "bad", "../escape")); err == nil {
		t.Fatal("a package with a path outside the theme was accepted")
	}
	assertMarketAuditLines(t, actor)

	if err := finalize(themeInstallFixture(t, "ok")); err != nil {
		t.Fatal(err)
	}
	assertMarketAuditLines(t, actor, `install theme:preview version "1.0.0" from upload`)
}
