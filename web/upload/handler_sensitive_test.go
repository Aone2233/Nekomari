package upload

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// A purpose marked sensitive must not begin without the second factor.
//
// Restoring a backup is the strongest action the panel offers: it replaces users,
// sessions, API keys and settings, then restarts into the replacement. It needs a
// second factor now, and this pins where that is enforced — at Init, because the
// purpose is fixed for the session, so nothing is staged before the refusal.
//
// The test runs without a database on purpose: `VerifySensitive2FA` needs no account
// row to answer "is there a code for this session", and an unauthenticated request
// must be refused. That keeps the assertion about the gate rather than about 2FA
// enrolment, and it is why no credentials appear here.
func TestSensitivePurposeRequiresASecondFactorAtInit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &Store{Root: t.TempDir(), MaxSize: ChunkSize * 2, FreeSpace: unlimitedFreeSpace}
	handler := NewHandler(store, map[Purpose]Finalizer{
		PurposeBackup: func(*gin.Context, Session) (Result, error) { return Result{Message: "ok"}, nil },
		PurposeTheme:  func(*gin.Context, Session) (Result, error) { return Result{Message: "ok"}, nil },
	})
	handler.SensitivePurposes = map[Purpose]bool{PurposeBackup: true}

	engine := gin.New()
	engine.POST("/init", handler.Init)

	initUpload := func(purpose string) int {
		t.Helper()
		body := `{"purpose":"` + purpose + `","size":1024,"filename":"x.zip"}`
		request := httptest.NewRequest(http.MethodPost, "/init", bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder.Code
	}

	if status := initUpload("backup"); status != http.StatusForbidden {
		t.Errorf("starting a backup upload without a second factor returned %d, want 403.\n"+
			"An installed theme or plugin is inert until it is enabled; a staged backup is "+
			"not — it replaces the database on the next restart.", status)
	}
	// The control: the same handler, a purpose that is not marked sensitive. Without
	// it "refuse everything" would also pass the assertion above.
	if status := initUpload("theme"); status != http.StatusOK {
		t.Errorf("starting a theme upload returned %d, want 200; the gate must apply to the "+
			"purposes that are marked, not to the handler", status)
	}
}
