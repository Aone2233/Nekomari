package public

import (
	"net/http"
	"strings"
	"testing"
)

// The four retired standalone pages answer 301 to the route that replaced them.
//
// bulk, maintenance, config and forecast each had their own Vite build and their own URL
// under `/standalone/<page>/`. Each of those components is also an admin route
// (`/admin/bulk`, …), so the separate build was a second copy of a page that needed a
// session anyway. Their builds are gone — which is why this test exists.
//
// Without the redirect the request would fall through to noRoute, which answers the SPA
// shell: a 200 carrying the *panel's* document at a URL that used to be a different page.
// That is worse than a 404, because nothing looks wrong. So the assertion is on both the
// status and the destination, and on the query string surviving — `/standalone/sla/…?window=7d`
// was the shape of a shared report link.
func TestRetiredStandalonePagesRedirectToTheirAdminRoute(t *testing.T) {
	router := newRouter(t)

	for _, page := range []string{"bulk", "maintenance", "config", "forecast"} {
		for _, path := range []string{
			"/standalone/" + page,
			"/standalone/" + page + "/",
			"/standalone/" + page + "/" + page + ".html",
			"/standalone/" + page + "/" + page + ".js",
		} {
			recorder := get(t, router, path)
			if recorder.Code != http.StatusMovedPermanently {
				t.Errorf("GET %s = %d, want 301: the page is retired and its old URL has to say where "+
					"the feature went instead of falling through to the panel's document",
					path, recorder.Code)
				continue
			}
			if got, want := recorder.Header().Get("Location"), "/admin/"+page; got != want {
				t.Errorf("GET %s redirects to %q, want %q", path, got, want)
			}
		}
	}

	// The query string carries the report window, so it has to survive the hop.
	recorder := get(t, router, "/standalone/forecast/forecast.html?window=7d")
	if got, want := recorder.Header().Get("Location"), "/admin/forecast?window=7d"; got != want {
		t.Errorf("the redirect dropped or mangled the query: got %q, want %q", got, want)
	}
}

// The public status page is the counter-case, and it is the reason this retirement stopped
// at four: `/standalone/sla/sla.html` is served without a session, while `/admin/sla` is
// behind the panel's login. Redirecting it would turn the only shareable report link into a
// login prompt.
func TestThePublicStatusPageWasNotRetired(t *testing.T) {
	router := newRouter(t)

	recorder := get(t, router, "/standalone/sla/sla.html")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /standalone/sla/sla.html = %d, want 200: this page is the public report, "+
			"and a 301 here would send a shared link to the login page", recorder.Code)
	}
	if recorder.Header().Get("Location") != "" {
		t.Errorf("GET /standalone/sla/sla.html redirected to %q; it is not a retired page",
			recorder.Header().Get("Location"))
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "/standalone/sla/sla.js") {
		t.Errorf("the answer is not the standalone document (it does not reference /standalone/sla/sla.js):\n%s",
			firstLine(body))
	}
	// And it is not the panel's own shell, which is what a fall-through would have produced.
	if strings.Contains(body, `id="root"`) && !strings.Contains(body, "sla.js") {
		t.Error("the SLA URL answered with the panel's document instead of the standalone page")
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
