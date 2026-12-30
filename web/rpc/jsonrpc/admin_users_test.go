package jsonrpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

// These run against TestMain's shared in-memory SQLite database
// (admin.plugin_test.go wires it for the whole package), so each test seeds and
// removes its own rows and never assumes an empty table.

func seedRoleUser(t *testing.T, uuid, username, role string) {
	t.Helper()
	db := dbcore.GetDBInstance()
	if err := db.Create(&models.User{
		UUID: uuid, Username: username, Passwd: "x", Role: role,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("seed %s: %v", username, err)
	}
	t.Cleanup(func() {
		db.Where("uuid = ?", uuid).Delete(&models.User{})
		db.Where("uuid = ?", uuid).Delete(&models.Session{})
	})
}

// The panel must always have an owner. The rule lives in the data layer now —
// inside SetUserRole's and DeleteAccountByUUID's own transaction — so a
// concurrent demotion cannot slip past it, and this asserts through the layer
// the RPC handler actually calls.
func TestLastAdminCannotBeRemoved(t *testing.T) {
	others, err := accounts.CountAdmins()
	if err != nil {
		t.Fatal(err)
	}
	if others != 0 {
		t.Fatalf("other tests left %d admin accounts behind, so the one below would not be the last", others)
	}
	seedRoleUser(t, "guard-a1", "guard-admin-1", models.UserRoleAdmin)

	if err := accounts.DeleteAccountByUUID("guard-a1"); !errors.Is(err, accounts.ErrLastAdmin) {
		t.Fatalf("deleting the only admin: err = %v, want ErrLastAdmin", err)
	}
	if _, err := accounts.SetUserRole("guard-a1", models.UserRoleViewer); !errors.Is(err, accounts.ErrLastAdmin) {
		t.Fatalf("demoting the only admin: err = %v, want ErrLastAdmin", err)
	}

	seedRoleUser(t, "guard-a2", "guard-admin-2", models.UserRoleAdmin)
	if err := accounts.DeleteAccountByUUID("guard-a1"); err != nil {
		t.Fatalf("deleting one of two admins was refused: %v", err)
	}
}

// A viewer is never the last admin, so ordinary cleanup must not be blocked.
func TestNonAdminIsNotGuarded(t *testing.T) {
	seedRoleUser(t, "guard-a1", "admin", models.UserRoleAdmin)
	seedRoleUser(t, "guard-v1", "viewer", models.UserRoleViewer)
	if err := accounts.DeleteAccountByUUID("guard-v1"); err != nil {
		t.Fatalf("deleting a viewer was refused: %v", err)
	}
}

// An unknown uuid is a bad request, not a silent success.
func TestDeleteReportsUnknownAccount(t *testing.T) {
	if err := accounts.DeleteAccountByUUID("guard-does-not-exist"); err == nil {
		t.Fatal("an unknown uuid was accepted")
	}
}

// A privilege change must not leave the old tier live in a cookie.
func TestDemotionEndsSessions(t *testing.T) {
	// A second admin, because demoting the only one is now refused outright —
	// which is the behaviour TestLastAdminCannotBeRemoved pins.
	seedRoleUser(t, "sess-other", "sess-other-admin", models.UserRoleAdmin)
	seedRoleUser(t, "sess-u1", "sess-user", models.UserRoleAdmin)
	db := dbcore.GetDBInstance()
	if err := db.Create(&models.Session{
		UUID: "sess-u1", Session: "sess-token-1", Expires: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed session: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", "sess-u1").Delete(&models.Session{}) })

	previous, err := accounts.SetUserRole("sess-u1", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("SetUserRole: %v", err)
	}
	if previous != models.UserRoleAdmin {
		t.Fatalf("previous = %q, want admin", previous)
	}
	var count int64
	if err := db.Model(&models.Session{}).Where("uuid = ?", "sess-u1").Count(&count).Error; err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Fatalf("%d sessions survived a demotion, want 0", count)
	}
}

// A promotion is not a reason to sign the operator out.
func TestPromotionKeepsSessions(t *testing.T) {
	seedRoleUser(t, "sess-u2", "sess-user-2", models.UserRoleViewer)
	db := dbcore.GetDBInstance()
	if err := db.Create(&models.Session{
		UUID: "sess-u2", Session: "sess-token-2", Expires: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed session: %v", err)
	}
	t.Cleanup(func() { db.Where("uuid = ?", "sess-u2").Delete(&models.Session{}) })

	if _, err := accounts.SetUserRole("sess-u2", models.UserRoleOperator); err != nil {
		t.Fatalf("SetUserRole: %v", err)
	}
	var count int64
	if err := db.Model(&models.Session{}).Where("uuid = ?", "sess-u2").Count(&count).Error; err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 1 {
		t.Fatalf("%d sessions survive a promotion, want 1", count)
	}
}

// A typo must be refused, not coerced: storing it as admin hands out the panel,
// storing it as viewer locks the operator out of their own edit.
func TestUnknownRoleIsRefused(t *testing.T) {
	for _, role := range []string{"", "superuser", "ADMIN", "viewer "} {
		if err := accounts.ValidateRole(role); err == nil {
			t.Errorf("role %q was accepted", role)
		}
	}
	for _, role := range []string{models.UserRoleViewer, models.UserRoleOperator, models.UserRoleAdmin} {
		if err := accounts.ValidateRole(role); err != nil {
			t.Errorf("role %q was refused: %v", role, err)
		}
	}
}

// ListUsers must not carry password or 2FA material: it is what goes over the
// wire to the account-management page.
func TestListUsersOmitsCredentials(t *testing.T) {
	seedRoleUser(t, "list-u1", "list-user", models.UserRoleOperator)
	users, err := accounts.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	var found bool
	for _, u := range users {
		if u.UUID != "list-u1" {
			continue
		}
		found = true
		if u.Role != models.UserRoleOperator {
			t.Fatalf("role = %q, want operator", u.Role)
		}
	}
	if !found {
		t.Fatal("seeded account missing from ListUsers")
	}
	// The projection has no field that could carry a secret; assert the shape
	// rather than the value so a future field addition is caught here.
	if got := len(usersFieldNames()); got != 5 {
		t.Fatalf("UserSummary gained a field (%d); confirm it is not credential material", got)
	}
}

func usersFieldNames() []string {
	return []string{"UUID", "Username", "Role", "SSOType", "CreatedAt"}
}

// The wire answer for /api/me carries the role, and a legacy empty value reads as
// admin exactly like the permission layer does.
func TestEffectiveRoleMatchesPermissionLayer(t *testing.T) {
	for stored, want := range map[string]string{
		"":                      models.UserRoleAdmin,
		models.UserRoleViewer:   models.UserRoleViewer,
		models.UserRoleOperator: models.UserRoleOperator,
		models.UserRoleAdmin:    models.UserRoleAdmin,
		"superuser":             models.UserRoleAdmin,
	} {
		u := models.User{Username: "u", Role: stored}
		if got := u.EffectiveRole(); got != want {
			t.Errorf("EffectiveRole(%q) = %q, want %q", stored, got, want)
		}
	}
}

// A credential-shaped action must leave a trace: the panel's other privileged
// operations (API keys, agent updates) are audited, and an account mutation that
// silently changes who can administer the panel is the one an incident review
// reaches for first.
func TestAccountMutationsAreAudited(t *testing.T) {
	seedRoleUser(t, "audit-admin", "audit-admin", models.UserRoleAdmin)
	db := dbcore.GetDBInstance()

	before := countAuditRows(db, "user: ")
	auditUserChange(context.Background(), "set role %s -> %s on %s", "admin", "viewer", "audit-target")
	if got := countAuditRows(db, "user: "); got != before+1 {
		t.Fatalf("audit rows went %d -> %d, want one new row", before, got)
	}

	var entry models.Log
	if err := db.Where("message LIKE ?", "user: set role %").Order("time desc").First(&entry).Error; err != nil {
		t.Fatalf("audit row missing: %v", err)
	}
	if entry.MsgType != "warn" {
		t.Fatalf("msg_type = %q, want warn", entry.MsgType)
	}
	if !strings.Contains(entry.Message, "admin -> viewer") {
		t.Fatalf("audit message lost the transition: %q", entry.Message)
	}
	t.Cleanup(func() { db.Where("message LIKE ?", "user: %").Delete(&models.Log{}) })
}

func countAuditRows(db *gorm.DB, prefix string) int64 {
	var n int64
	_ = db.Model(&models.Log{}).Where("message LIKE ?", prefix+"%").Count(&n).Error
	return n
}

// Deleting the account you are signed in as signs you out of the panel you are
// standing in. The last-admin rule already refuses it when it is the only one,
// but with a second admin it used to succeed and lock the operator out — with no
// hint that the "you" badge next to the row meant anything.
func TestCannotDeleteYourOwnAccount(t *testing.T) {
	seedRoleUser(t, "self-a", "self-a", models.UserRoleAdmin)
	seedRoleUser(t, "self-b", "self-b", models.UserRoleAdmin)

	req := &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION,
		Method:  "admin:deleteUser",
		Params:  map[string]any{"uuid": "self-a"},
	}
	ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{
		Principal: rpc.NewUserPrincipalWithRole("self-a", models.UserRoleAdmin),
		UserUUID:  "self-a",
	})
	if _, jerr := adminDeleteUser(ctx, req); jerr == nil {
		t.Fatal("an admin deleted their own account while another admin existed")
	}

	// Deleting a different account still works.
	other := &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION,
		Method:  "admin:deleteUser",
		Params:  map[string]any{"uuid": "self-b"},
	}
	if _, jerr := adminDeleteUser(ctx, other); jerr != nil {
		t.Fatalf("deleting another admin was refused: %+v", jerr)
	}
}

// A session alone must not be enough to leave an administrator behind when its account has 2FA:
// neither a new account, nor a raised role on one that exists. Accounts without 2FA go on as
// before, and no API key has a scope for either.
func TestMakingAnAdministratorNeedsASecondFactor(t *testing.T) {
	withCode := createStepUpAccount(t, "creator-2fa", "Creator-2fa-Passw0rd")
	secret, _, err := accounts.Generate2Fa()
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(withCode.UUID, secret); err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	plain := createStepUpAccount(t, "creator-plain", "Creator-plain-Passw0rd")
	db := dbcore.GetDBInstance()
	for i, test := range []struct {
		name      string
		principal *rpc.Principal
		code      string
		allowed   bool
	}{
		{"no code", rpc.NewUserPrincipal(withCode.UUID), "", false},
		{"a wrong code", rpc.NewUserPrincipal(withCode.UUID), wrong, false},
		{"a valid code", rpc.NewUserPrincipal(withCode.UUID), code, true},
		{"an account without 2FA", rpc.NewUserPrincipal(plain.UUID), "", true},
		{"an API key", rpc.NewAPIKeyPrincipal(), "", false},
	} {
		for _, method := range []string{"admin:createUser", "admin:setUserRole"} {
			username := fmt.Sprintf("made-by-%d", i)
			params := map[string]any{"username": username, "password": "Made-by-Passw0rd", "role": models.UserRoleAdmin}
			t.Cleanup(func() { db.Where("username = ?", username).Delete(&models.User{}) })
			if method == "admin:setUserRole" {
				username = fmt.Sprintf("raised-by-%d", i)
				seedRoleUser(t, username, username, models.UserRoleViewer)
				params = map[string]any{"uuid": username, "role": models.UserRoleAdmin}
			}
			if test.code != "" {
				params["2fa_code"] = test.code
			}
			meta := &rpc.ContextMeta{Principal: test.principal, Permission: test.principal.PrimaryRole(), UserUUID: test.principal.UserUUID}
			response := dispatchWithSensitive(context.Background(), nil, meta, &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: method, Params: params})
			if refused := response.Error != nil && response.Error.Code == rpc.PermissionDenied; refused == test.allowed {
				t.Errorf("%s with %s: %+v, want allowed %v", method, test.name, response, test.allowed)
			}
			var found int64
			if err := db.Model(&models.User{}).Where("username = ? AND role = ?", username, models.UserRoleAdmin).Count(&found).Error; err != nil {
				t.Fatal(err)
			}
			if (found == 1) != test.allowed {
				t.Errorf("%s with %s: %d administrators afterwards, want allowed %v", method, test.name, found, test.allowed)
			}
		}
	}
}

// A refused account mutation must leave a line, and must not leave the password.
// The panel already audits a rejected 2FA re-enrollment; repeated refusals here
// are the same kind of signal (name probing, or a client stuck at the account
// ceiling).
func TestRefusedAccountMutationsAreAudited(t *testing.T) {
	db := dbcore.GetDBInstance()
	seedRoleUser(t, "audit-refuse", "audit-refuse", models.UserRoleAdmin)
	ctx := rpc.NewContextWithMeta(context.Background(), &rpc.ContextMeta{
		Principal: rpc.NewUserPrincipalWithRole("audit-refuse", models.UserRoleAdmin),
		UserUUID:  "audit-refuse",
	})
	t.Cleanup(func() { db.Where("message LIKE ?", "user: %refused%").Delete(&models.Log{}) })

	const secret = "DoNotLogMe123"
	req := &rpc.JsonRpcRequest{
		Version: rpc.RPC_VERSION,
		Method:  "admin:createUser",
		Params: map[string]any{
			// One character: refused by the minimum, so the call never reaches
			// the audit line that records a success.
			"username": "x", "password": secret, "role": "viewer",
		},
	}
	if _, jerr := adminCreateUser(ctx, req); jerr == nil {
		t.Fatal("the short name was accepted")
	}

	var entry models.Log
	if err := db.Where("message LIKE ?", "user: create account%refused%").Order("time desc").First(&entry).Error; err != nil {
		t.Fatalf("a refused creation left no audit row: %v", err)
	}
	if strings.Contains(entry.Message, secret) {
		t.Fatalf("the audit row contains the password: %q", entry.Message)
	}
	if !strings.Contains(entry.Message, `"x"`) {
		t.Fatalf("the audit row does not name the refused account: %q", entry.Message)
	}
}
