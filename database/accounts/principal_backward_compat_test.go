package accounts

import (
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"gorm.io/gorm"
)

// The roles slice changed the authenticated-request path. These tests pin the
// two properties that could regress silently: a request must not cost an extra
// query, and an account written before roles existed must still authenticate as
// an admin.

// countSessionQueries registers a counter for SELECTs that touch the sessions
// table and returns a func to read and deregister it.
func countQueriesFrom(t *testing.T, tables ...string) func() int {
	t.Helper()
	db := dbcore.GetDBInstance()
	watched := make(map[string]bool, len(tables))
	for _, table := range tables {
		watched[table] = true
	}
	var count int
	const name = "accounts:query-count"
	if err := db.Callback().Query().After("gorm:query").Register(name, func(tx *gorm.DB) {
		if watched[tx.Statement.Table] {
			count++
		}
	}); err != nil {
		t.Fatalf("register counter: %v", err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(name) })
	return func() int { return count }
}

// One session resolution must be one query. The previous commit added a second
// SELECT (GetUserByUUID) to every authenticated request to read the role; the
// role now rides on the JOIN the lookup already did.
func TestSessionPrincipalCostsOneQuery(t *testing.T) {
	restoreSessionCaches(t)
	uuid := createTestAccount(t, "principal-cost")
	token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() { _ = DeleteSession(token) })

	// Prime the cache so the measurement is the cold cost, not a cache hit that
	// would make any assertion pass.
	if _, err := GetSessionPrincipal(token); err != nil {
		t.Fatalf("warm-up: %v", err)
	}
	// The cache entry lives 30 seconds; force a miss without waiting by writing a
	// new session token.
	_ = DeleteSession(token)
	token2, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() { _ = DeleteSession(token2) })

	// Both tables: the regression this guards against was a second SELECT against
	// `users` to read the role, so counting only `sessions` would miss it.
	queries := countQueriesFrom(t, "sessions", "users")
	if _, err := GetSessionPrincipal(token2); err != nil {
		t.Fatalf("GetSessionPrincipal: %v", err)
	}
	if got := queries(); got != 1 {
		t.Fatalf("resolving a session principal ran %d queries, want 1", got)
	}
}

// An account created before the roles slice carries role=” and must resolve as
// admin: that is the whole safety argument for upgrading an existing panel.
func TestLegacyAccountResolvesAsAdmin(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	// Written the way the pre-roles code wrote it: no role column value at all.
	uuid := "legacy-account-principal"
	if err := db.Create(&models.User{
		UUID: uuid, Username: "legacy-principal", Passwd: "x",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("create legacy account: %v", err)
	}
	t.Cleanup(func() {
		db.Where("uuid = ?", uuid).Delete(&models.User{})
		db.Where("uuid = ?", uuid).Delete(&models.Session{})
	})

	token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() { _ = DeleteSession(token) })

	principal, err := GetSessionPrincipal(token)
	if err != nil {
		t.Fatalf("GetSessionPrincipal: %v", err)
	}
	if principal.Role != models.UserRoleAdmin {
		t.Fatalf("a legacy account resolved as %q, want admin", principal.Role)
	}
	if principal.UUID != uuid {
		t.Fatalf("uuid = %q, want %q", principal.UUID, uuid)
	}
}

// A role change must be visible on the very next request, not after the cache
// expires: the session cache is keyed on the users revision for this reason.
func TestRoleChangeIsVisibleImmediately(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	uuid := "role-change-principal"
	if err := db.Create(&models.User{
		UUID: uuid, Username: "role-change", Passwd: "x", Role: models.UserRoleViewer,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	t.Cleanup(func() {
		db.Where("uuid = ?", uuid).Delete(&models.User{})
		db.Where("uuid = ?", uuid).Delete(&models.Session{})
	})

	token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() { _ = DeleteSession(token) })

	// Warm the cache at viewer.
	if principal, err := GetSessionPrincipal(token); err != nil || principal.Role != models.UserRoleViewer {
		t.Fatalf("initial role = %q (err %v), want viewer", principal.Role, err)
	}

	// Promote. A cached answer must not survive this.
	if err := db.Model(&models.User{}).Where("uuid = ?", uuid).
		Update("role", models.UserRoleAdmin).Error; err != nil {
		t.Fatalf("promote: %v", err)
	}
	principal, err := GetSessionPrincipal(token)
	if err != nil {
		t.Fatalf("GetSessionPrincipal after promotion: %v", err)
	}
	if principal.Role != models.UserRoleAdmin {
		t.Fatalf("role after promotion = %q, want admin (a stale cache entry would explain this)", principal.Role)
	}
}

// Deleting the account must stop the session resolving at all — that JOIN is why
// the role can ride along for free.
func TestDeletedAccountStopsResolving(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	uuid := "deleted-account-principal"
	if err := db.Create(&models.User{
		UUID: uuid, Username: "deleted-principal", Passwd: "x",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	t.Cleanup(func() { _ = DeleteSession(token) })

	if _, err := GetSessionPrincipal(token); err != nil {
		t.Fatalf("warm-up: %v", err)
	}
	if err := db.Where("uuid = ?", uuid).Delete(&models.User{}).Error; err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if _, err := GetSessionPrincipal(token); err == nil {
		t.Fatal("a session of a deleted account still resolved")
	}
}

// Two admins demoting each other at the same moment must not leave the panel with
// none. The check and the write are in one transaction for exactly this reason;
// a read-then-write guard would let both see "2 admins" and both proceed.
func TestConcurrentDemotionsKeepOneAdmin(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	for _, uuid := range []string{"race-a", "race-b"} {
		if err := db.Create(&models.User{
			UUID: uuid, Username: uuid, Passwd: "x", Role: models.UserRoleAdmin,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}).Error; err != nil {
			t.Fatalf("create %s: %v", uuid, err)
		}
		t.Cleanup(func() { db.Where("uuid = ?", uuid).Delete(&models.User{}) })
	}

	// Both target the other admin, so both are demotions of an admin while the
	// count is what decides.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, target := range []string{"race-b", "race-a"} {
		wg.Add(1)
		go func(index int, uuid string) {
			defer wg.Done()
			_, errs[index] = SetUserRole(uuid, models.UserRoleViewer)
		}(i, target)
	}
	wg.Wait()

	var admins int64
	if err := db.Model(&models.User{}).
		Where("uuid IN ? AND role = ?", []string{"race-a", "race-b"}, models.UserRoleAdmin).
		Count(&admins).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if admins < 1 {
		t.Fatalf("both demotions succeeded and left %d admins; errors = %v", admins, errs)
	}
}

// A `users` write empties the session cache, by design, and this pins why.
//
// `loadSession` caches rows from a JOIN against `users`, so any change to that
// table has to invalidate the cache — a demoted account must not keep resolving
// with its old role. The cost is that demoting one account also costs every
// other logged-in user one query on their next request.
//
// I tried to narrow that to the affected account and the test below is what
// stopped me: the cache is keyed on the `users` revision, not on a per-account
// token list, so a targeted delete is dead code — the revision bump clears
// everything on the next read anyway. Narrowing it for real would mean keying
// the cache per account, which is a different change. Recording the trade-off so
// the next person does not "optimise" it into something that looks cheaper and
// is not.
func TestAUserWriteInvalidatesTheSessionCache(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	seed := func(uuid, name, role string) string {
		if err := db.Create(&models.User{
			UUID: uuid, Username: name, Passwd: "x", Role: role,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}).Error; err != nil {
			t.Fatalf("create %s: %v", uuid, err)
		}
		t.Cleanup(func() {
			db.Where("uuid = ?", uuid).Delete(&models.User{})
			db.Where("uuid = ?", uuid).Delete(&models.Session{})
		})
		token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
		if err != nil {
			t.Fatalf("session for %s: %v", uuid, err)
		}
		t.Cleanup(func() { _ = DeleteSession(token) })
		return token
	}

	victim := seed("cache-a", "cache-a", models.UserRoleAdmin)
	seed("cache-b", "cache-b", models.UserRoleAdmin)
	bystander := seed("cache-c", "cache-c", models.UserRoleViewer)

	if _, err := GetSessionPrincipal(victim); err != nil {
		t.Fatalf("warm victim: %v", err)
	}
	if _, err := GetSessionPrincipal(bystander); err != nil {
		t.Fatalf("warm bystander: %v", err)
	}

	if _, err := SetUserRole("cache-a", models.UserRoleViewer); err != nil {
		t.Fatalf("SetUserRole: %v", err)
	}

	// The demoted account's cookie must not resolve with its old role.
	if _, err := GetSessionPrincipal(victim); err == nil {
		t.Fatal("the demoted account's session still resolves")
	}

	// And the cache was cleared for everyone, which is the documented cost.
	queries := countQueriesFrom(t, "sessions", "users")
	if _, err := GetSessionPrincipal(bystander); err != nil {
		t.Fatalf("bystander session broke: %v", err)
	}
	if got := queries(); got == 0 {
		t.Fatal("the users revision did not invalidate the cache; a demoted account could keep its old role")
	}
}

// A demotion must revoke the account's sessions, not merely change its tier: the
// requirement is that the old cookie stops working, and the tier change alone
// would leave the holder signed in with fewer rights but a live session.
//
// This was checked by hand end to end and the answer was "already correct", but
// the handbook step that made me doubt it is worth removing: a JSON-RPC refusal
// is HTTP 200 with an error envelope (`transport.go:198`), so reading the status
// code of an RPC call tells you nothing. Assert on the session row and on
// `/api/me`, which are the things that actually answer the question.
func TestDemotionRevokesSessionsNotJustTheTier(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	seed := func(uuid, name, role string) string {
		if err := db.Create(&models.User{
			UUID: uuid, Username: name, Passwd: "x", Role: role,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}).Error; err != nil {
			t.Fatalf("create %s: %v", uuid, err)
		}
		t.Cleanup(func() {
			db.Where("uuid = ?", uuid).Delete(&models.User{})
			db.Where("uuid = ?", uuid).Delete(&models.Session{})
		})
		token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
		if err != nil {
			t.Fatalf("session for %s: %v", uuid, err)
		}
		return token
	}

	victim := seed("revoke-a", "revoke-a", models.UserRoleAdmin)
	seed("revoke-b", "revoke-b", models.UserRoleAdmin)

	if _, err := GetSessionPrincipal(victim); err != nil {
		t.Fatalf("warm victim: %v", err)
	}
	if _, err := SetUserRole("revoke-a", models.UserRoleViewer); err != nil {
		t.Fatalf("SetUserRole: %v", err)
	}

	// The row is gone...
	var sessions int64
	if err := db.Model(&models.Session{}).Where("uuid = ?", "revoke-a").Count(&sessions).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("%d session(s) survived the demotion, want 0", sessions)
	}
	// ...and the old cookie no longer identifies anyone.
	if _, err := GetSessionPrincipal(victim); err == nil {
		t.Fatal("the demoted account's old cookie still resolves")
	}
}
