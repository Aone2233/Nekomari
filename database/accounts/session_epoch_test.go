package accounts

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// seedSession creates an account at the given tier and signs it in.
func seedSession(t *testing.T, role string) (account, token string) {
	t.Helper()
	db := dbcore.GetDBInstance()
	account = uuid.NewString()
	if err := db.Create(&models.User{UUID: account, Username: account, Passwd: "x", Role: role}).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	t.Cleanup(func() {
		db.Where("uuid = ?", account).Delete(&models.Session{})
		db.Where("uuid = ?", account).Delete(&models.User{})
	})
	token, err := CreateSession(account, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return account, token
}

// onceAfter runs fn after the next statement of one kind on the sessions table.
func onceAfter(t *testing.T, statement string, fn func()) {
	t.Helper()
	db := dbcore.GetDBInstance()
	name, ran := "accounts:once-after-"+statement, false
	hook := func(tx *gorm.DB) {
		if tx.Statement.Table == "sessions" && !ran {
			ran = true
			fn()
		}
	}
	var err error
	switch statement {
	case "query":
		err = db.Callback().Query().After("gorm:query").Register(name, hook)
		t.Cleanup(func() { _ = db.Callback().Query().Remove(name) })
	case "delete":
		err = db.Callback().Delete().After("gorm:delete").Register(name, hook)
		t.Cleanup(func() { _ = db.Callback().Delete().Remove(name) })
	}
	if err != nil {
		t.Fatalf("register hook: %v", err)
	}
	t.Cleanup(func() {
		if !ran {
			t.Errorf("no %s on the sessions table, so this test proves nothing", statement)
		}
	})
}

// A lookup runs its SELECT without the lock, so a revocation can finish before the
// row reaches the cache. Storing the row then brought the session back for 30
// seconds, after the panel had said that it was gone.
func TestLookupDoesNotBringBackWhatWasTakenAwayMeanwhile(t *testing.T) {
	for name, revoke := range map[string]func(account, token string) error{
		"one session":     func(_, token string) error { return DeleteSession(token) },
		"all sessions":    func(_, _ string) error { return DeleteAllSessions() },
		"other sessions":  func(account, _ string) error { return DeleteOtherSessions(account, "kept") },
		"account deleted": func(account, _ string) error { return DeleteAccountByUUID(account) },
		"demotion": func(account, _ string) error {
			_, err := SetUserRole(account, models.UserRoleViewer)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			restoreSessionCaches(t)
			seedSession(t, models.UserRoleAdmin) // the last admin cannot be demoted or deleted
			account, token := seedSession(t, models.UserRoleAdmin)
			onceAfter(t, "query", func() {
				if err := revoke(account, token); err != nil {
					t.Errorf("revoke: %v", err)
				}
			})

			// This lookup started before the revocation, so either answer is right for it.
			_, _ = GetSessionPrincipal(token)
			if principal, err := GetSessionPrincipal(token); err == nil {
				t.Fatalf("the session still resolves afterwards, as %q", principal.Role)
			}
		})
	}

	// A role can also change while the session stays, through the SQL console.
	t.Run("role changed", func(t *testing.T) {
		restoreSessionCaches(t)
		account, token := seedSession(t, models.UserRoleAdmin)
		onceAfter(t, "query", func() {
			if err := dbcore.GetDBInstance().Model(&models.User{}).Where("uuid = ?", account).
				Update("role", models.UserRoleViewer).Error; err != nil {
				t.Errorf("change role: %v", err)
			}
		})

		_, _ = GetSessionPrincipal(token)
		principal, err := GetSessionPrincipal(token)
		if err != nil || principal.Role != models.UserRoleViewer {
			t.Fatalf("resolves as %q (err %v) after the change, want viewer", principal.Role, err)
		}
	})
}

// Rows written in a transaction are visible to others only after the commit, so an
// invalidation before it can be undone by a lookup that reads the old state.
func TestDeletingAnAccountInvalidatesAfterTheCommit(t *testing.T) {
	restoreSessionCaches(t)
	seedSession(t, models.UserRoleAdmin)
	account, _ := seedSession(t, models.UserRoleAdmin)

	var beforeCommit sessionEpoch
	onceAfter(t, "delete", func() { beforeCommit = currentSessionEpoch() })
	if err := DeleteAccountByUUID(account); err != nil {
		t.Fatal(err)
	}
	if currentSessionEpoch() == beforeCommit {
		t.Fatal("nothing was invalidated after the commit")
	}
}

// Anyone can call the logout, with any cookie or none.
func TestLogoutThatRevokesNothingKeepsTheEpoch(t *testing.T) {
	restoreSessionCaches(t)
	before := currentSessionEpoch()
	for _, token := range []string{"", "no-such-session"} {
		// The identity middleware looks the cookie up first, which caches the miss.
		_, _ = GetSessionPrincipal(token)
		if err := DeleteSession(token); err != nil {
			t.Fatal(err)
		}
	}
	if currentSessionEpoch() != before {
		t.Fatal("a logout without a session invalidated everyone else's lookups")
	}
}

// The row may be gone already when the cache still knows the session: another
// process deleted it. Forgetting it is a revocation all the same.
func TestLogoutOfASessionKnownOnlyToTheCacheCounts(t *testing.T) {
	restoreSessionCaches(t)
	_, token := seedSession(t, models.UserRoleViewer)
	if _, err := GetSessionPrincipal(token); err != nil {
		t.Fatal(err)
	}
	pool, err := dbcore.GetDBInstance().DB()
	if err != nil {
		t.Fatal(err)
	}
	// Past GORM, so that nothing in this process notices.
	if _, err := pool.Exec("DELETE FROM sessions WHERE session = ?", token); err != nil {
		t.Fatal(err)
	}

	before := currentSessionEpoch()
	if err := DeleteSession(token); err != nil {
		t.Fatal(err)
	}
	if currentSessionEpoch() == before {
		t.Fatal("the cached session was dropped without moving the epoch")
	}
	if _, err := GetSessionPrincipal(token); err == nil {
		t.Fatal("the session still resolves")
	}
}

// Lookups never stop while a panel is in use. Once a revocation has returned, none
// that starts afterwards may succeed.
func TestRevocationHoldsAgainstConcurrentLookups(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()
	bystander, _ := seedSession(t, models.UserRoleViewer)
	account, _ := seedSession(t, models.UserRoleAdmin)

	for round := 0; round < 100; round++ {
		token, err := CreateSession(account, 3600, "test", "127.0.0.1", "password")
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{}, 4)
		for i := 0; i < cap(done); i++ {
			go func() {
				defer func() { done <- struct{}{} }()
				for {
					select {
					case <-stop:
						return
					default:
						_, _ = GetSessionPrincipal(token)
					}
				}
			}()
		}
		// Every account write empties the cache, which keeps the lookups querying.
		for i := 0; i < 5; i++ {
			if err := db.Model(&models.User{}).Where("uuid = ?", bystander).Update("updated_at", time.Now().UTC()).Error; err != nil {
				t.Error(err)
			}
		}
		if err := DeleteSession(token); err != nil {
			t.Error(err)
		}
		for i := 0; i < 20; i++ {
			if _, err := GetSessionPrincipal(token); err == nil {
				t.Errorf("round %d: the session resolves after it was revoked", round)
				break
			}
		}
		close(stop)
		for i := 0; i < cap(done); i++ {
			<-done
		}
		if t.Failed() {
			return
		}
	}
}
