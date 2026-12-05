package rpc

import "testing"

// The roles slice adds a staff chain (viewer < operator < admin) to a model that
// used to have exactly one kind of authenticated user. Two properties decide
// whether that worked, and both are easy to get backwards:
//
//  1. upward containment — a higher staff tier must be able to call everything
//     a lower one can, or every read-only method needs three registrations;
//  2. no lateral upgrade — an admin must NOT become able to call client/agent
//     methods, which is a privilege path the previous exact-match rule closed.
func TestStaffRolesAreContainedUpwards(t *testing.T) {
	viewer := NewUserPrincipalWithRole("u1", RoleViewer)
	operator := NewUserPrincipalWithRole("u2", RoleOperator)
	admin := NewUserPrincipalWithRole("u3", RoleAdmin)

	// A hypothetical read-only method pinned at viewer.
	Allow("roletest:read", RoleViewer)
	// A hypothetical operational method pinned at operator.
	Allow("roletest:operate", RoleOperator)

	cases := []struct {
		name   string
		p      *Principal
		method string
		want   bool
	}{
		{"viewer reads", viewer, "roletest:read", true},
		{"viewer cannot operate", viewer, "roletest:operate", false},
		{"operator reads", operator, "roletest:read", true},
		{"operator operates", operator, "roletest:operate", true},
		{"admin reads", admin, "roletest:read", true},
		{"admin operates", admin, "roletest:operate", true},
		// The previous model's exact match must not survive as an admin-only hole.
		{"admin cannot be narrowed out of a viewer method", admin, "roletest:read", true},
	}
	for _, tc := range cases {
		if got := CheckPrincipal(tc.p, tc.method); got != tc.want {
			t.Errorf("%s: CheckPrincipal(%v, %q) = %v, want %v",
				tc.name, tc.p.Roles, tc.method, got, tc.want)
		}
	}
}

func TestAdminStillCannotImpersonateAgent(t *testing.T) {
	// The existing rule: an admin session must not be able to call a method that
	// exists for agents, or it can report on behalf of a node.
	admin := NewUserPrincipalWithRole("u", RoleAdmin)
	if CheckPrincipal(admin, "client:report") {
		t.Fatal("admin must not satisfy a client-only method; that is a lateral upgrade")
	}
	// And the containment rule must not have accidentally opened it.
	operator := NewUserPrincipalWithRole("u", RoleOperator)
	if CheckPrincipal(operator, "client:report") {
		t.Fatal("operator must not satisfy a client-only method either")
	}
}

func TestUnknownRoleFallsBackToAdmin(t *testing.T) {
	// Every account written before roles existed carries '' and really could do
	// everything; widening the guess would be a privilege change, so the only
	// safe reading of an unknown value is the one that keeps the panel working.
	for _, role := range []string{"", "superuser", "ADMIN", "viewer "} {
		p := NewUserPrincipalWithRole("u", role)
		if len(p.Roles) != 1 || p.Roles[0] != RoleAdmin {
			t.Errorf("role %q resolved to %v, want [admin]", role, p.Roles)
		}
	}
}

func TestUserPrincipalWithoutRoleKeepsAdmin(t *testing.T) {
	// NewUserPrincipal is the compat constructor used by internal callers that
	// only have a UUID. It must stay admin, and must equal the explicit form.
	implicit := NewUserPrincipal("u")
	explicit := NewUserPrincipalWithRole("u", RoleAdmin)
	if implicit.PrimaryRole() != RoleAdmin || explicit.PrimaryRole() != RoleAdmin {
		t.Fatalf("implicit=%v explicit=%v, want both admin", implicit.PrimaryRole(), explicit.PrimaryRole())
	}
}

// `PrimaryRole` is what `IdentityMiddleware` writes into the legacy
// `c.Set("role")` key, and several REST middlewares compare that string
// directly (`/api/admin` among them). If it ever disagreed with the principal's
// single role, a staff tier would silently lose its own routes.
func TestPrimaryRoleMatchesTheSingleRole(t *testing.T) {
	for _, role := range []string{RoleViewer, RoleOperator, RoleAdmin} {
		p := NewUserPrincipalWithRole("u", role)
		if got := p.PrimaryRole(); got != role {
			t.Errorf("PrimaryRole() = %q for a %q principal", got, role)
		}
	}
	// And the rank ordering the middleware and the tier table both rely on.
	if !(levelOf(RoleViewer) < levelOf(RoleOperator) && levelOf(RoleOperator) < levelOf(RoleAdmin)) {
		t.Fatalf("staff ranks are not ordered: viewer=%d operator=%d admin=%d",
			levelOf(RoleViewer), levelOf(RoleOperator), levelOf(RoleAdmin))
	}
}
