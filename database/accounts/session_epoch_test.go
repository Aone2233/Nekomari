package accounts

import (
	"errors"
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

// A connection keeps a principal for as long as it is Current, so everything that
// takes access away has to end that.
func TestPrincipalIsCurrentUntilAccessIsTakenAway(t *testing.T) {
	password := "another-test-password"
	for name, change := range map[string]func(account, token string) error{
		"logout":                   func(_, token string) error { _, err := EndSession(token); return err },
		"session revoked":          func(_, token string) error { return DeleteSession(token) },
		"all sessions revoked":     func(_, _ string) error { return DeleteAllSessions() },
		"other sessions revoked":   func(account, _ string) error { return DeleteOtherSessions(account, "kept") },
		"expired sessions removed": func(_, _ string) error { return RemoveExpiredSessions() },
		"password reset":           func(account, _ string) error { return ForceResetPassword(account, password) },
		"password changed":         func(account, _ string) error { return UpdateUser(account, nil, &password, nil) },
		"account deleted":          func(account, _ string) error { return DeleteAccountByUUID(account) },
		"account deleted by name":  func(account, _ string) error { return DeleteAccountByUsername(account) },
		"demoted": func(account, _ string) error {
			_, err := SetUserRole(account, models.UserRoleViewer)
			return err
		},
		"raw SQL": func(_, token string) error {
			return dbcore.GetDBInstance().Exec("DELETE FROM sessions WHERE session = ?", token).Error
		},
	} {
		t.Run(name, func(t *testing.T) {
			restoreSessionCaches(t)
			seedSession(t, models.UserRoleAdmin)
			account, token := seedSession(t, models.UserRoleAdmin)
			principal, err := GetSessionPrincipal(token)
			if err != nil || !principal.Current() {
				t.Fatalf("not current right after the lookup (err %v)", err)
			}
			if err := change(account, token); err != nil {
				t.Fatal(err)
			}
			if principal.Current() {
				t.Fatal("still current")
			}
		})
	}
}

func TestPrincipalStaysCurrentThroughOrdinaryUse(t *testing.T) {
	restoreSessionCaches(t)
	account, token := seedSession(t, models.UserRoleViewer)
	principal, err := GetSessionPrincipal(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateLatest(token, "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSession(account, 3600, "another device", "127.0.0.1", "password"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteSession("no-such-session"); err != nil {
		t.Fatal(err)
	}

	// The point of keeping it: no query, and no waiting for the lock that every
	// signed-in request takes.
	queries := countQueriesFrom(t, "sessions", "users")
	sessionCache.Lock()
	defer sessionCache.Unlock()
	answer := make(chan bool, 1)
	go func() { answer <- principal.Current() }()
	select {
	case current := <-answer:
		if !current {
			t.Fatal("no longer current although nothing was taken away")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("waits for the session cache's lock")
	}
	if got := queries(); got != 0 {
		t.Fatalf("ran %d queries", got)
	}
}

// Another process can change the database without this one noticing. The cache
// bounds that to 30 seconds, and keeping its answer must not start a new 30.
func TestPrincipalEndsWithTheCachedRowAndTheSession(t *testing.T) {
	restoreSessionCaches(t)
	account, token := seedSession(t, models.UserRoleViewer)
	soon, expires := uuid.NewString(), time.Now().Add(5*time.Second).UTC().Truncate(time.Millisecond)
	if err := dbcore.GetDBInstance().Create(&models.Session{UUID: account, Session: soon, Expires: expires}).Error; err != nil {
		t.Fatal(err)
	}

	for name, token := range map[string]string{"session": token, "no session": "no-such-session", "ends soon": soon} {
		if _, err := GetSessionPrincipal(token); (err != nil) != (name == "no session") {
			t.Fatalf("%s: %v", name, err)
		}
		sessionCache.Lock()
		want := sessionCache.entries[token].until
		sessionCache.Unlock()
		if name == "ends soon" {
			want = expires
		}
		time.Sleep(time.Millisecond)
		principal, _ := GetSessionPrincipal(token)
		if !principal.until.Equal(want) {
			t.Errorf("%s: holds until %v, want %v", name, principal.until, want)
		}
		principal.until = time.Now()
		if principal.Current() {
			t.Errorf("%s: still current when its time is up", name)
		}
	}
	if (SessionPrincipal{}).Current() {
		t.Error("the zero value is current")
	}
}

// A query that failed says nothing about the session.
func TestFailedLookupIsNotAnAnswer(t *testing.T) {
	restoreSessionCaches(t)
	_, token := seedSession(t, models.UserRoleViewer)
	db := dbcore.GetDBInstance()
	const name = "accounts:failing-query"
	if err := db.Callback().Query().Before("gorm:query").Register(name, func(tx *gorm.DB) {
		_ = tx.AddError(errors.New("disk I/O error"))
	}); err != nil {
		t.Fatal(err)
	}
	principal, err := GetSessionPrincipal(token)
	_ = db.Callback().Query().Remove(name)
	if err == nil || principal.Current() {
		t.Fatalf("a failed query counts as an answer (err %v)", err)
	}
	if _, err := GetSessionPrincipal(token); err != nil {
		t.Fatalf("the failure was remembered: %v", err)
	}
}
