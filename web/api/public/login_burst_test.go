package public

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

// The limit of the login form has to hold for requests that arrive together, so these
// tests send them together.

const (
	burstSize       = 60
	burstPassword   = "correct horse battery staple" // what bindOAuthTestAccountWith2FA sets
	burstLookupHold = 50 * time.Millisecond
)

// together calls send once for each of n requests, all at the same moment.
func together(n int, send func(i int) *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
	answers := make([]*httptest.ResponseRecorder, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range answers {
		wg.Go(func() {
			<-start
			answers[i] = send(i)
		})
	}
	close(start)
	wg.Wait()
	return answers
}

// countPasswordChecks counts the passwords that are checked, whatever the caller is told:
// each check begins with a lookup of the account by its name. The lookups are held back for
// a moment. A limiter that counts after the check has let the whole burst in by then.
func countPasswordChecks(t *testing.T) *atomic.Int64 {
	t.Helper()
	const name = "test:password-checks"
	var checks atomic.Int64
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "users" && strings.Contains(tx.Statement.SQL.String(), "username = ") {
			checks.Add(1)
			time.Sleep(burstLookupHold)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Remove(name) })
	return &checks
}

func loginRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/login", Login)
	return router
}

func postLogin(router *gin.Engine, ip string, login LoginRequest) *httptest.ResponseRecorder {
	body, _ := json.Marshal(login)
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	req.RemoteAddr = ip + ":34567"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func answerMessage(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var answer struct{ Message string }
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%v in %q", err, w.Body.String())
	}
	return answer.Message
}

func TestLoginBurstChecksNoMoreThanTheLimit(t *testing.T) {
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "burst"})
	if err != nil {
		t.Fatal(err)
	}
	user := bindOAuthTestAccountWith2FA(t, "burst", "generic_burst", factor.Secret())
	f := &factorLogin{user: user, secret: factor.Secret()}
	codes := f.wrongCodes(t, burstSize)
	router := loginRouter()

	oneIP := func(int) string { return "203.0.113.20" }
	manyIPs := func(i int) string { return fmt.Sprintf("198.51.100.%d", i+1) }
	for _, tc := range []struct {
		name    string
		ip      func(i int) string
		login   func(i int) LoginRequest
		refusal string // of an attempt that was checked
		limit   int
	}{
		{"wrong passwords", oneIP, func(i int) LoginRequest {
			return LoginRequest{Username: user.Username, Password: "wrong-" + strconv.Itoa(i)}
		}, "Invalid credentials", int(loginAccountBurst)},
		{"right password and wrong codes", oneIP, func(i int) LoginRequest {
			return LoginRequest{Username: user.Username, Password: burstPassword, TwoFa: codes[i]}
		}, "Invalid 2FA code", int(loginAccountBurst)},
		{"right password without a code", oneIP, func(int) LoginRequest {
			return LoginRequest{Username: user.Username, Password: burstPassword}
		}, "2FA code is required", int(loginAccountBurst)},
		{"an account that does not exist", oneIP, func(i int) LoginRequest {
			return LoginRequest{Username: "nobody", Password: "wrong-" + strconv.Itoa(i)}
		}, "Invalid credentials", int(loginAccountBurst)},
		{"one account from many addresses", manyIPs, func(i int) LoginRequest {
			return LoginRequest{Username: user.Username, Password: burstPassword, TwoFa: codes[i]}
		}, "Invalid 2FA code", int(loginAccountBurst)},
		{"many accounts from one address", oneIP, func(i int) LoginRequest {
			return LoginRequest{Username: "nobody-" + strconv.Itoa(i), Password: "wrong"}
		}, "Invalid credentials", int(loginIPBurst)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateLoginLimiter(t)
			checks := countPasswordChecks(t)
			answers := together(burstSize, func(i int) *httptest.ResponseRecorder {
				return postLogin(router, tc.ip(i), tc.login(i))
			})

			judged := 0
			for _, w := range answers {
				if hasCookie(w, "session_token") {
					t.Fatal("a wrong login was given a session")
				}
				switch w.Code {
				case http.StatusUnauthorized:
					judged++
					if message := answerMessage(t, w); message != tc.refusal {
						t.Fatalf("a checked attempt was answered with %q, want %q", message, tc.refusal)
					}
				case http.StatusTooManyRequests:
					if seconds, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || seconds < 1 {
						t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
					}
				default:
					t.Fatalf("a wrong login was answered with %d %s", w.Code, w.Body.String())
				}
			}
			if judged != tc.limit || int(checks.Load()) != tc.limit {
				t.Fatalf("%d of %d parallel attempts got a verdict and %d passwords were checked, want %d", judged, burstSize, checks.Load(), tc.limit)
			}
		})
	}
}

// Right logins that arrive together are more than the limit allows at once, but none of
// them is a guess. All of them have to get in, and they must not use up the limit.
func TestLoginBurstOfRightLoginsSignsAllIn(t *testing.T) {
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "burst-right"})
	if err != nil {
		t.Fatal(err)
	}
	user := bindOAuthTestAccountWith2FA(t, "burst-right", "generic_burst-right", factor.Secret())
	f := &factorLogin{user: user, secret: factor.Secret()}
	router := loginRouter()
	isolateLoginLimiter(t)

	const logins = 12
	right := LoginRequest{Username: user.Username, Password: burstPassword, TwoFa: f.code(t)}
	refused := 0
	for _, w := range together(logins, func(int) *httptest.ResponseRecorder { return postLogin(router, factorTestIP, right) }) {
		if w.Code != http.StatusOK || !hasCookie(w, "session_token") {
			refused++
			t.Logf("a right login was answered with %d, Retry-After %q: %s", w.Code, w.Header().Get("Retry-After"), w.Body.String())
		}
	}
	if refused > 0 || f.sessions(t) != logins {
		t.Fatalf("%d of %d right logins were refused, and there are %d sessions", refused, logins, f.sessions(t))
	}

	// The whole limit is still there, for the account and for the address.
	wrong := LoginRequest{Username: user.Username, Password: "wrong"}
	for i := range int(loginIPBurst) {
		if i == int(loginAccountBurst) {
			if w := postLogin(router, factorTestIP, wrong); w.Code != http.StatusTooManyRequests {
				t.Fatalf("wrong login over the limit of the account: %d %s", w.Code, w.Body.String())
			}
			wrong.Username = "nobody"
		}
		if w := postLogin(router, factorTestIP, wrong); w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong login %d: %d %s", i+1, w.Code, w.Body.String())
		}
	}
	wrong.Username = "nobody-else"
	if w := postLogin(router, factorTestIP, wrong); w.Code != http.StatusTooManyRequests {
		t.Fatalf("wrong login over the limit of the address: %d %s", w.Code, w.Body.String())
	}
}

// failUserQuery makes the nth lookup of an account during do fail, as a database does that
// is locked or gone for a moment.
func failUserQuery(t *testing.T, nth int64, do func()) {
	t.Helper()
	const name = "test:failing-user-query"
	var lookups atomic.Int64
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if _, user := tx.Statement.Dest.(*models.User); user && lookups.Add(1) == nth {
			_ = tx.AddError(errors.New("database is locked"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	do()
	if err := queries.Remove(name); err != nil {
		t.Fatal(err)
	}
	if lookups.Load() < nth {
		t.Fatalf("lookup %d never came", nth)
	}
}

// Whether an account has a second factor is read after its password was right. A database
// that cannot tell must not be taken for a no, and what it could not judge is no attempt.
func TestLoginDatabaseFaultDoesNotSkipTheSecondFactor(t *testing.T) {
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "login-fault"})
	if err != nil {
		t.Fatal(err)
	}
	user := bindOAuthTestAccountWith2FA(t, "login-fault", "generic_login-fault", factor.Secret())
	f := &factorLogin{user: user, secret: factor.Secret()}
	router := loginRouter()
	isolateLoginLimiter(t)

	right := LoginRequest{Username: user.Username, Password: burstPassword, TwoFa: f.code(t)}
	withoutCode := right
	withoutCode.TwoFa = ""
	for name, tc := range map[string]struct {
		login  LoginRequest
		lookup int64
	}{
		"account, without a code": {withoutCode, 2},
		"account, with a code":    {right, 2},
		"factor":                  {right, 3},
	} {
		t.Run(name, func(t *testing.T) {
			var w *httptest.ResponseRecorder
			failUserQuery(t, tc.lookup, func() { w = postLogin(router, factorTestIP, tc.login) })
			if w.Code != http.StatusInternalServerError || hasCookie(w, "session_token") || f.sessions(t) != 0 {
				t.Fatalf("answer %d %s and %d sessions, want 500 and none", w.Code, w.Body.String(), f.sessions(t))
			}
			requireWholeLimit(t, factorTestIP, loginAccountKey(user.Username))
		})
	}
	if w := postLogin(router, factorTestIP, right); w.Code != http.StatusOK || f.sessions(t) != 1 {
		t.Fatalf("after the fault: %d %s", w.Code, w.Body.String())
	}
}
