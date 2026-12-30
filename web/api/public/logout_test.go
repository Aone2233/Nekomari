package public

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Nobody has to be signed in to open /api/logout. What a request leaves behind must depend on
// the session it ends.

type logoutPanel struct {
	*testing.T
	db     *gorm.DB
	router *gin.Engine
	user   models.User
}

func newLogoutPanel(t *testing.T) *logoutPanel {
	t.Helper()
	gin.SetMode(gin.TestMode)
	p := &logoutPanel{T: t, db: dbcore.GetDBInstance(), router: gin.New()}
	p.router.GET("/api/logout", Logout)
	p.user = bindOAuthTestAccountWith2FA(t, "logout", "generic_logout", "")
	t.Cleanup(func() { p.db.Where("msg_type = ?", "logout").Delete(&models.Log{}) })
	return p
}

func (p *logoutPanel) signIn(expires int) string {
	p.Helper()
	token, err := accounts.CreateSession(p.user.UUID, expires, "test", factorTestIP, "password")
	if err != nil {
		p.Fatal(err)
	}
	return token
}

func (p *logoutPanel) logout(token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/logout", nil)
	req.RemoteAddr = factorTestIP + ":34567"
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "session_token", Value: token})
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

// wantAnswer checks the status, and that the browser is told to forget its cookie.
func (p *logoutPanel) wantAnswer(w *httptest.ResponseRecorder, status int) {
	p.Helper()
	if w.Code != status || (status == http.StatusFound && w.Header().Get("Location") != "/") {
		p.Fatalf("answer %d to %q: %s, want %d", w.Code, w.Header().Get("Location"), w.Body, status)
	}
	if cookie := findCookie(p.T, w, "session_token"); cookie.Value != "" || cookie.MaxAge >= 0 {
		p.Fatalf("the browser keeps its cookie: %v", cookie)
	}
}

func (p *logoutPanel) lines() (lines []models.Log) {
	p.Helper()
	if err := p.db.Where("msg_type = ?", "logout").Find(&lines).Error; err != nil {
		p.Fatal(err)
	}
	return lines
}

// wantLines checks how many lines about a logout there are, and that each names the account.
func (p *logoutPanel) wantLines(n int) {
	p.Helper()
	lines := p.lines()
	if len(lines) != n {
		p.Fatalf("%d lines about a logout, want %d: %+v", len(lines), n, lines)
	}
	for _, line := range lines {
		if line.UUID != p.user.UUID || line.IP != factorTestIP || line.Message != "logged out" {
			p.Fatalf("line %+v", line)
		}
	}
}

func (p *logoutPanel) stored(token string) bool {
	p.Helper()
	var n int64
	if err := p.db.Model(&models.Session{}).Where("session = ?", token).Count(&n).Error; err != nil {
		p.Fatal(err)
	}
	return n > 0
}

func TestLogoutEndsTheSessionAndLogsIt(t *testing.T) {
	p := newLogoutPanel(t)
	token, other := p.signIn(3600), p.signIn(3600)
	p.wantAnswer(p.logout(token), http.StatusFound)
	p.wantLines(1)
	if p.stored(token) {
		t.Fatal("the session is still there")
	}
	if _, err := accounts.GetSession(token); err == nil {
		t.Fatal("the session still signs in")
	}
	if id, err := accounts.GetSession(other); err != nil || id != p.user.UUID {
		t.Fatalf("the account's other session: %q, %v", id, err)
	}
}

func TestLogoutWithoutASessionIsNotLogged(t *testing.T) {
	const requests = 50
	for name, token := range map[string]func(p *logoutPanel) string{
		"no cookie":      func(*logoutPanel) string { return "" },
		"made-up cookie": func(*logoutPanel) string { return uuid.NewString() },
		"expired session": func(p *logoutPanel) string {
			return p.signIn(-1)
		},
		"session that was ended before": func(p *logoutPanel) string {
			token := p.signIn(3600)
			if err := accounts.DeleteSession(token); err != nil {
				p.Fatal(err)
			}
			return token
		},
		"session of an account that is gone": func(p *logoutPanel) string {
			token := uuid.NewString()
			if err := p.db.Create(&models.Session{UUID: uuid.NewString(), Session: token, Expires: time.Now().Add(time.Hour)}).Error; err != nil {
				p.Fatal(err)
			}
			return token
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newLogoutPanel(t)
			kept, sent := p.signIn(3600), token(p)
			for range requests {
				p.wantAnswer(p.logout(sent), http.StatusFound)
			}
			p.wantLines(0)
			if _, err := accounts.GetSession(kept); err != nil {
				t.Fatalf("a session that nobody ended: %v", err)
			}
			if name == "expired session" && p.stored(sent) {
				t.Fatal("the expired session is still stored")
			}
		})
	}
}

// The log is not all that a flood of requests could fill or hold up: every write takes the one
// write lock of the database.
func TestLogoutWithoutASessionWritesNothing(t *testing.T) {
	p := newLogoutPanel(t)
	const name = "test:writes"
	var mu sync.Mutex
	var writes []string
	record := func(kind string) func(*gorm.DB) {
		return func(tx *gorm.DB) {
			mu.Lock()
			defer mu.Unlock()
			// Raw SQL names no table here, and the other statements are not built yet.
			writes = append(writes, kind+" "+tx.Statement.Table+tx.Statement.SQL.String())
		}
	}
	goroutines := runtime.NumGoroutine()
	wantWrites := func(what string, want ...string) {
		t.Helper()
		// A write in the background counts as well, so wait for whatever the requests have started.
		for end := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > goroutines && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(writes, want) {
			t.Fatalf("%s wrote %q, want %q", what, writes, want)
		}
	}
	callbacks := p.db.Callback()
	for _, err := range []error{
		callbacks.Create().Before("gorm:create").Register(name, record("create")),
		callbacks.Update().Before("gorm:update").Register(name, record("update")),
		callbacks.Delete().Before("gorm:delete").Register(name, record("delete")),
		callbacks.Raw().Before("gorm:raw").Register(name, record("exec")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = callbacks.Create().Remove(name)
		_ = callbacks.Update().Remove(name)
		_ = callbacks.Delete().Remove(name)
		_ = callbacks.Raw().Remove(name)
	})

	for range 20 {
		p.wantAnswer(p.logout(""), http.StatusFound)
		p.wantAnswer(p.logout(uuid.NewString()), http.StatusFound)
	}
	wantWrites("40 requests without a session")
	// The check above would also pass if nothing were recorded, so these writes have to show up.
	p.wantAnswer(p.logout(p.signIn(3600)), http.StatusFound)
	wantWrites("a login and a logout", "create sessions", "delete sessions", "create logs")
}

// A double click, or two tabs. All of them carry a session that works when they arrive, and it
// ends once.
func TestLogoutsThatArriveTogetherLeaveOneLine(t *testing.T) {
	p := newLogoutPanel(t)
	token := p.signIn(3600)
	// The first delete is held back until all others have looked the session up. They find it in
	// the cache and need no connection for that.
	if _, err := accounts.GetSession(token); err != nil {
		t.Fatal(err)
	}
	const name = "test:held-delete"
	deletes := p.db.Callback().Delete()
	if err := deletes.Before("gorm:delete").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "sessions" {
			time.Sleep(burstLookupHold)
		}
	}); err != nil {
		t.Fatal(err)
	}
	answers := together(10, func(int) *httptest.ResponseRecorder { return p.logout(token) })
	if err := deletes.Remove(name); err != nil {
		t.Fatal(err)
	}
	for _, w := range answers {
		p.wantAnswer(w, http.StatusFound)
	}
	p.wantLines(1)
}

// While the database cannot tell or cannot delete, the session goes on. Neither the answer nor
// the log may say otherwise.
func TestLogoutThatFailsIsNotLoggedAsOne(t *testing.T) {
	fault := errors.New("database is locked")
	for _, step := range []string{"lookup", "delete"} {
		t.Run(step, func(t *testing.T) {
			p := newLogoutPanel(t)
			token := p.signIn(3600)
			const name = "test:session-fault"
			fail := func(tx *gorm.DB) {
				if tx.Statement.Table == "sessions" {
					_ = tx.AddError(fault)
				}
			}
			callbacks := p.db.Callback()
			var err error
			if step == "lookup" {
				err = callbacks.Query().Before("gorm:query").Register(name, fail)
			} else {
				err = callbacks.Delete().Before("gorm:delete").Register(name, fail)
			}
			if err != nil {
				t.Fatal(err)
			}
			w := p.logout(token)
			if step == "lookup" {
				err = callbacks.Query().Remove(name)
			} else {
				err = callbacks.Delete().Remove(name)
			}
			if err != nil {
				t.Fatal(err)
			}

			p.wantAnswer(w, http.StatusInternalServerError)
			p.wantLines(0)
			if id, err := accounts.GetSession(token); err != nil || id != p.user.UUID {
				t.Fatalf("the session after a logout that failed: %q, %v", id, err)
			}
			p.wantAnswer(p.logout(token), http.StatusFound)
			p.wantLines(1)
		})
	}
}
