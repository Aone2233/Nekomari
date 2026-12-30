package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/migrations"
	installweb "github.com/Aone2233/nekomari/web/install"
	migrationweb "github.com/Aone2233/nekomari/web/migration"
	recoveryweb "github.com/Aone2233/nekomari/web/recovery"
	"github.com/gin-gonic/gin"
)

var documentScript = regexp.MustCompile(`<script[^>]* src="(/[^"]+)"`)

// Any other page that opens under a guide is a dead end, because the guide has no API for it.
// The panel itself must keep every page.
//
// Run in a child process: the first page a process serves settles where its theme cache is,
// and building the panel's router starts things that only end with the process.
func TestGuidesLeadEveryOtherPageToThemselves(t *testing.T) {
	const childKey = "NEKOMARI_TEST_GUIDE_PAGES"
	if os.Getenv(childKey) == "" {
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestGuidesLeadEveryOtherPageToThemselves$")
		child.Env = append(os.Environ(), childKey+"=1", "KOMARI_THEME_CACHE=0")
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		return
	}

	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())
	flags.DatabaseType, flags.DatabaseFile = flags.DatabaseTypeSQLite, "file:guides?mode=memory&cache=shared"
	db := dbcore.GetDBInstance()
	config.SetDb(db)
	request := func(router http.Handler, method, target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader("{}")))
		return w
	}
	// opens fails unless the page is a document whose script loads, and returns that script.
	opens := func(t *testing.T, router http.Handler, page string) string {
		t.Helper()
		w := request(router, http.MethodGet, page)
		script := documentScript.FindStringSubmatch(w.Body.String())
		if w.Code != http.StatusOK || script == nil {
			t.Fatalf("GET %s = %d to %q, want a page", page, w.Code, w.Header().Get("Location"))
		}
		// Without a policy a browser may open its copy unasked, and no redirect reaches it.
		if w.Header().Get("Cache-Control") == "" {
			t.Errorf("GET %s does not say how long a browser may keep the page", page)
		}
		if w := request(router, http.MethodGet, script[1]); w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("GET %s = %d %s", script[1], w.Code, w.Header().Get("Content-Type"))
		}
		return script[1]
	}

	pages := []string{
		"/", "/instance/node", "/terminal", "/terminal/", "/standalone/bulk",
		"/admin", "/admin/", "/admin/settings", "/admin/settings/site", "/admin/servers/node/charts", "/admin/oauth-2fa",
		"/install", "/database-recovery", "/admin/database-migration", "/admin/database-migration/",
	}
	for name, guide := range map[string]struct {
		controller guideController
		config     guideServerConfig
		serves     []string
	}{
		"installation":     {installweb.NewController(db), installGuide, []string{"/install"}},
		"recovery":         {recoveryweb.NewController(errors.New("down"), 3), recoveryGuide, []string{"/database-recovery", "/admin/oauth-2fa"}},
		"legacy migration": {migrationweb.NewLegacyController(db, migrations.LegacyMonitoringSummary{}), migrationGuide, []string{"/admin/database-migration", "/admin/oauth-2fa"}},
		"store upgrade":    {migrationweb.NewStructureController(), migrationGuide, []string{"/admin/database-migration", "/admin/oauth-2fa"}},
	} {
		t.Run(name, func(t *testing.T) {
			app := New(Options{})
			app.settings = &config.Settings{}
			guide.controller.Activate()
			router := app.guideRouter(guide.controller, guide.config)

			for _, page := range pages {
				if slices.Contains(guide.serves, page) {
					opens(t, router, page)
					continue
				}
				w := request(router, http.MethodGet, page)
				if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != guide.serves[0] {
					t.Errorf("GET %s = %d to %q, want the guide", page, w.Code, w.Header().Get("Location"))
				}
				if got := w.Header().Get("Cache-Control"); got != "no-store" {
					t.Errorf("GET %s: a browser may keep the redirect: Cache-Control %q", page, got)
				}
			}

			// The guide has none of the panel's API, and says so to what calls it.
			w := request(router, http.MethodGet, "/api/nodes")
			if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), guide.config.missingAPI) || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("GET /api/nodes = %d %s", w.Code, w.Body.String())
			}
			if !guide.config.requireIdentity {
				return
			}
			if w := request(router, http.MethodGet, "/api/me"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"logged_in":false`) {
				t.Errorf("GET /api/me = %d %s", w.Code, w.Body.String())
			}
			if w := request(router, http.MethodGet, "/api/oauth/2fa"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"next":"`+guide.serves[0]+`"`) {
				t.Errorf("GET /api/oauth/2fa = %d %s", w.Code, w.Body.String())
			}
			if w := request(router, http.MethodPost, "/api/login"); w.Code != http.StatusBadRequest {
				t.Errorf("POST /api/login = %d %s", w.Code, w.Body.String())
			}
		})
	}

	t.Run("panel", func(t *testing.T) {
		app := New(Options{})
		app.settings = &config.Settings{}
		if err := app.BuildRouter(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.runCleanups(context.Background()) })
		for _, page := range pages {
			switch page {
			case "/standalone/bulk", "/database-recovery":
				continue // redirects of the panel's own
			}
			script := opens(t, app.engine, page)
			admin := strings.HasPrefix(page, "/admin") || strings.HasPrefix(page, "/terminal")
			if strings.HasPrefix(script, "/admin/") != admin {
				t.Errorf("GET %s opens the page of %s", page, script)
			}
		}
	})
}
