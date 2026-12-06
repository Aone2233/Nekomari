package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// /api/admin used to be gated by a single `RequireRole(RoleAdmin)` in front of
// the whole group. That was correct while admin was the only authenticated user,
// and became wrong when viewer/operator arrived: the read endpoints those tiers
// are meant to use answered 401.
//
// Widening the group to every staff tier is not the fix. Most routes under it are
// plain handlers — theme install, backup download, 2FA, GeoIP refresh, uploads —
// whose *only* gate is this middleware, because they do not go through the RPC
// dispatch that applies `admin.tiers.go`. So the group check is an allowlist, and
// these tests pin both halves: the two read routes open up, everything else does
// not.

func staffTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	// IdentityMiddleware is not run, so set the role the middleware would.
	engine.Use(func(c *gin.Context) {
		c.Set("role", "")
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set("role", role)
		}
		c.Next()
	})
	group := engine.Group("/api/admin", RequireStaffTier())
	handler := func(c *gin.Context) { c.Status(http.StatusOK) }
	group.GET("/client/list", handler)
	group.GET("/client/:uuid", handler)
	group.GET("/settings/", handler)
	for _, route := range []string{
		"/download/backup", "/upload/init", "/ip-info/v1/refresh", "/update/mmdb",
		"/update/user", "/theme/list", "/theme/update", "/theme/settings",
		"/2fa/generate", "/2fa/enable", "/database/size", "/client/add",
	} {
		group.GET(route, handler)
		group.POST(route, handler)
	}
	return engine
}

func staffProbe(t *testing.T, engine *gin.Engine, role, method, route string) int {
	t.Helper()
	request := httptest.NewRequest(method, route, nil)
	if role != "" {
		request.Header.Set("X-Test-Role", role)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder.Code
}

func TestStaffRoutesAllowReadOnlyNodeAccess(t *testing.T) {
	engine := staffTestEngine()
	for _, role := range []string{RoleViewer, RoleOperator, RoleAdmin} {
		if code := staffProbe(t, engine, role, "GET", "/api/admin/client/list"); code != http.StatusOK {
			t.Errorf("%s GET /api/admin/client/list = %d, want 200", role, code)
		}
		if code := staffProbe(t, engine, role, "GET", "/api/admin/client/abc"); code != http.StatusOK {
			t.Errorf("%s GET /api/admin/client/abc = %d, want 200", role, code)
		}
		if code := staffProbe(t, engine, role, "GET", "/api/admin/settings/"); code != http.StatusOK {
			t.Errorf("%s GET /api/admin/settings/ = %d, want 200", role, code)
		}
	}
}

func TestNonStaffRolesAreRejected(t *testing.T) {
	engine := staffTestEngine()
	for _, role := range []string{"", RoleClient, RoleGuest} {
		if code := staffProbe(t, engine, role, "GET", "/api/admin/client/list"); code != http.StatusUnauthorized {
			t.Errorf("role %q reached a staff route with %d, want 401", role, code)
		}
	}
}

// The half that matters: a viewer must not reach the routes whose only gate is
// this middleware. If a future change widens the group instead of the allowlist,
// these fail.
func TestStaffTiersCannotReachAdminOnlyRoutes(t *testing.T) {
	engine := staffTestEngine()
	adminOnly := []struct{ method, route string }{
		{"GET", "/api/admin/download/backup"},
		{"GET", "/api/admin/theme/list"},
		{"POST", "/api/admin/theme/update"},
		{"POST", "/api/admin/theme/settings"},
		{"GET", "/api/admin/2fa/generate"},
		{"POST", "/api/admin/2fa/enable"},
		{"POST", "/api/admin/ip-info/v1/refresh"},
		{"POST", "/api/admin/update/mmdb"},
		{"POST", "/api/admin/update/user"},
		{"GET", "/api/admin/database/size"},
		{"GET", "/api/admin/upload/init"},
	}
	for _, role := range []string{RoleViewer, RoleOperator} {
		for _, probe := range adminOnly {
			code := staffProbe(t, engine, role, probe.method, probe.route)
			if code == http.StatusOK || code == http.StatusCreated {
				t.Errorf("%s %s %s = %d; an admin-only route must not accept a staff tier",
					role, probe.method, probe.route, code)
			}
		}
	}
	// The admin still gets through, which is what makes the assertions above
	// meaningful rather than "everything is 403".
	if code := staffProbe(t, engine, RoleAdmin, "GET", "/api/admin/download/backup"); code != http.StatusOK {
		t.Errorf("admin GET /api/admin/download/backup = %d, want 200", code)
	}
}

// Every allowlisted route must name a tier this package knows; a typo would
// silently make the route unreachable for everyone, including admins, because the
// allowlist is consulted before the admin shortcut.
func TestStaffRouteAllowlistIsWellFormed(t *testing.T) {
	valid := map[string]bool{RoleViewer: true, RoleOperator: true, RoleAdmin: true}
	if len(staffRoutes) == 0 {
		t.Fatal("staffRoutes is empty, so nothing is actually allowed")
	}
	for route, tier := range staffRoutes {
		if !valid[tier] {
			t.Errorf("%s declares unknown tier %q", route, tier)
		}
		// Read-only routes the panel shell needs; anything that writes or reaches
		// a credential must not appear here.
		if !strings.HasPrefix(route, "GET /api/admin/client/") && route != "GET /api/admin/settings/" {
			t.Errorf("%s: this allowlist is for read-only node routes; adding another needs a look", route)
		}
	}
}
