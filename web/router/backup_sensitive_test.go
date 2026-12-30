package router

import (
	"archive/zip"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/pquerna/otp/totp"
)

// The archive holds every credential the panel stores, so downloading it asks for the
// second factor as restoring it does, and a refusal comes before anything is archived.
func TestBackupDownloadNeedsASecondFactor(t *testing.T) {
	p := newSessionPanel(t)
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "backup"})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(p.other.UUID, factor.Secret()); err != nil {
		t.Fatal(err)
	}
	previousDSN, _ := config.GetAs[string](metricstore.MetricDBDSNKey)
	if err := config.Set(metricstore.MetricDBDSNKey, filepath.Join(t.TempDir(), "metrics.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = metricstore.CloseStoreContext(context.Background())
		_ = config.Set(metricstore.MetricDBDSNKey, previousDSN)
	})
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}

	accepted := map[string]bool{}
	for _, offset := range []time.Duration{-time.Minute, -30 * time.Second, 0, 30 * time.Second, time.Minute} {
		code, err := totp.GenerateCode(factor.Secret(), time.Now().Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		accepted[code] = true
	}
	wrong := "000000"
	for _, other := range []string{"111111", "222222", "333333", "444444", "555555"} {
		if accepted[wrong] {
			wrong = other
		}
	}
	taken := func(uuid string) (archives int, audited int64) {
		t.Helper()
		files, _ := os.ReadDir(filepath.Join("data", "backup"))
		if err := p.db.Model(&models.Log{}).Where("uuid = ? AND message LIKE ?", uuid, "downloaded backup archive:%").Count(&audited).Error; err != nil {
			t.Fatal(err)
		}
		return len(files), audited
	}

	for query, message := range map[string]string{"": "2FA code is required", "?2fa_code=" + wrong: "Invalid 2FA code"} {
		status, body := p.request(http.MethodGet, "/api/admin/download/backup"+query, p.others, "", nil)
		if status != http.StatusUnauthorized || !strings.Contains(body, message) {
			t.Errorf("a download with %q = %d %.200s, want 401 %s", query, status, body, message)
		}
	}
	if archives, audited := taken(p.other.UUID); archives != 0 || audited != 0 {
		t.Errorf("refused downloads left %d archives and %d audit rows", archives, audited)
	}

	code, err := totp.GenerateCode(factor.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for name, request := range map[string]struct{ query, session, account string }{
		"with a code":           {"?2fa_code=" + code, p.others, p.other.UUID},
		"by an account without": {"", p.token, p.admin.UUID},
	} {
		status, body := p.request(http.MethodGet, "/api/admin/download/backup"+request.query, request.session, "", nil)
		if status != http.StatusOK {
			t.Errorf("a download %s = %d %.200s", name, status, body)
			continue
		}
		archive, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Open("komari.db"); err != nil {
			t.Errorf("a download %s has no database: %v", name, err)
		}
		if _, audited := taken(request.account); audited != 1 {
			t.Errorf("a download %s wrote %d audit rows", name, audited)
		}
	}
}
