package public

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/web/oauth"
	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
)

// P1-7: an SSO identity is a proof of *who* the caller is, never a second factor.
// These tests drive the whole sign-in of an account with 2FA over HTTP: the callback
// must end in a challenge and not in a session, and only one right code, given in time
// and to that challenge, may turn it into one. They also pin that nothing changes for
// accounts without 2FA and for binding.

const factorTestIP = "203.0.113.7"

// bindOAuthTestAccountWith2FA creates an account bound to ssoID and, when secret
// is non-empty, enables TOTP for it. The account is removed with the test.
func bindOAuthTestAccountWith2FA(t *testing.T, username, ssoID, secret string) models.User {
	t.Helper()
	user, err := accounts.CreateAccount(username, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.BindingExternalAccount(user.UUID, ssoID); err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		if err := accounts.Enable2Fa(user.UUID, secret); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = accounts.DeleteAccountByUsername(username)
		_ = accounts.DeleteAllSessions()
		dbcore.GetDBInstance().Where("uuid = ?", user.UUID).Delete(&models.Log{})
	})
	return user
}

// finishOAuthLogin runs a fresh start + callback pair, appending extra query to
// the callback. Every attempt needs its own start: the pending state is
// single-use, which is why a refused callback must be retried from /api/oauth.
func finishOAuthLogin(t *testing.T, router *gin.Engine, ip, extra string) *httptest.ResponseRecorder {
	t.Helper()
	state, _ := startOAuth(t, router, ip)
	query := "state=" + url.QueryEscape(state) + "&code=code"
	if extra != "" {
		query += "&" + extra
	}
	return oauthRequest(router, "/api/oauth_callback", query, ip, map[string]string{"oauth_state": state})
}

// factorLogin is an account with 2FA, bound to a provider that vouches for it.
type factorLogin struct {
	router   *gin.Engine
	upstream *fakeGenericUpstream
	user     models.User
	secret   string
}

func newFactorLogin(t *testing.T, name string) *factorLogin {
	t.Helper()
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: name})
	if err != nil {
		t.Fatal(err)
	}
	f := &factorLogin{upstream: newFakeGenericUpstream(t, name), secret: factor.Secret()}
	f.user = bindOAuthTestAccountWith2FA(t, name, "generic_"+name, f.secret)
	oauthTestInstance(t, "generic", f.upstream.config(t))
	isolateLoginLimiter(t)
	previous := pendingOAuthChallenges
	pendingOAuthChallenges = &oauthChallenges{}
	t.Cleanup(func() { pendingOAuthChallenges = previous })
	f.router = oauthRouter()
	return f
}

// signIn goes through the provider and returns the token of the challenge.
func (f *factorLogin) signIn(t *testing.T) string {
	t.Helper()
	w := finishOAuthLogin(t, f.router, factorTestIP, "")
	if w.Code != http.StatusFound || w.Header().Get("Location") != oauthChallengePage {
		t.Fatalf("callback answered %d to %q, want a redirect to the code page: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	return findCookie(t, w, oauthChallengeCookie).Value
}

func (f *factorLogin) code(t *testing.T) string {
	t.Helper()
	code, err := totp.GenerateCode(f.secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// wrongCodes returns n different codes that are not valid around now.
func (f *factorLogin) wrongCodes(t *testing.T, n int) []string {
	t.Helper()
	valid := map[string]bool{}
	for offset := -2 * time.Minute; offset <= 2*time.Minute; offset += 30 * time.Second {
		code, err := totp.GenerateCode(f.secret, time.Now().Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		valid[code] = true
	}
	var codes []string
	for i := 0; len(codes) < n; i++ {
		if code := fmt.Sprintf("%06d", i); !valid[code] {
			codes = append(codes, code)
		}
	}
	return codes
}

func (f *factorLogin) request(method, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://panel.test"+oauthChallengePath, strings.NewReader(body))
	req.RemoteAddr = factorTestIP + ":34567"
	if token != "" {
		req.AddCookie(&http.Cookie{Name: oauthChallengeCookie, Value: token})
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func (f *factorLogin) answer(token, code string) *httptest.ResponseRecorder {
	return f.request(http.MethodPost, token, `{"2fa_code":"`+code+`"}`)
}

// sessions counts the sessions of the account, so that a refusal is proven to have
// stopped before CreateSession and not only to have withheld the cookie.
func (f *factorLogin) sessions(t *testing.T) int {
	t.Helper()
	all, err := accounts.GetAllSessions()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, session := range all {
		if session.UUID == f.user.UUID {
			n++
		}
	}
	return n
}

// audit returns the audit entries of the account as "type: message", oldest first.
func (f *factorLogin) audit(t *testing.T) []string {
	t.Helper()
	var entries []models.Log
	if err := dbcore.GetDBInstance().Where("uuid = ?", f.user.UUID).Order("id").Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		if entry.IP != factorTestIP {
			t.Fatalf("audit entry %q came from %q", entry.Message, entry.IP)
		}
		out = append(out, entry.MsgType+": "+entry.Message)
	}
	return out
}

type challengeAnswer struct {
	Status  string
	Message string
	Data    struct {
		Pending   bool
		ErrorKey  string `json:"error_key"`
		ExpiresIn int    `json:"expires_in"`
		Next      string
	}
}

func readChallengeAnswer(t *testing.T, w *httptest.ResponseRecorder) challengeAnswer {
	t.Helper()
	var answer challengeAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%v in %q", err, w.Body.String())
	}
	return answer
}

// requireRefused checks a refusal and that it came without a session cookie.
func requireRefused(t *testing.T, w *httptest.ResponseRecorder, status int, errorKey string, pending bool) {
	t.Helper()
	answer := readChallengeAnswer(t, w)
	if w.Code != status || answer.Status != "error" || answer.Data.ErrorKey != errorKey || answer.Data.Pending != pending {
		t.Fatalf("answer %d %s, want %d with key %q and pending=%v", w.Code, w.Body.String(), status, errorKey, pending)
	}
	if hasCookie(w, "session_token") {
		t.Fatal("a refused code came with a session cookie")
	}
}

func findCookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("no %s cookie in the answer", name)
	return nil
}

func TestOAuthSecondFactorSignsIn(t *testing.T) {
	f := newFactorLogin(t, "factor-success")

	callback := finishOAuthLogin(t, f.router, factorTestIP, "")
	if callback.Code != http.StatusFound || callback.Header().Get("Location") != "/admin/oauth-2fa" {
		t.Fatalf("callback answered %d to %q: %s", callback.Code, callback.Header().Get("Location"), callback.Body.String())
	}
	cookie := findCookie(t, callback, oauthChallengeCookie)
	if len(cookie.Value) != 32 || cookie.Path != "/api/oauth/2fa" || cookie.MaxAge != 300 ||
		!cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure {
		t.Fatalf("challenge cookie = %+v", cookie)
	}
	if hasCookie(callback, "session_token") || f.sessions(t) != 0 {
		t.Fatal("the callback signed in an account with 2FA before its code")
	}
	if strings.Contains(callback.Body.String(), cookie.Value) {
		t.Fatal("the callback shows the token outside its cookie")
	}

	status := f.request(http.MethodGet, cookie.Value, "")
	if got := readChallengeAnswer(t, status); status.Code != http.StatusOK || !got.Data.Pending ||
		got.Data.ExpiresIn < 290 || got.Data.ExpiresIn > 300 || got.Data.Next != "/admin/dashboard" {
		t.Fatalf("status %d %s", status.Code, status.Body.String())
	}
	if strings.Contains(status.Body.String(), f.user.Username) || strings.Contains(status.Body.String(), f.user.UUID) {
		t.Fatal("the status names the account")
	}

	w := f.answer(cookie.Value, f.code(t))
	if w.Code != http.StatusOK || readChallengeAnswer(t, w).Data.Next != "/admin/dashboard" {
		t.Fatalf("a right code was answered with %d %s", w.Code, w.Body.String())
	}
	session := findCookie(t, w, "session_token")
	user, err := accounts.GetUserBySession(session.Value)
	if err != nil || user.UUID != f.user.UUID {
		t.Fatalf("the session belongs to %q (%v)", user.UUID, err)
	}
	if strings.Contains(w.Body.String(), session.Value) {
		t.Fatal("the answer shows the session token to scripts")
	}
	if cleared := findCookie(t, w, oauthChallengeCookie); cleared.MaxAge >= 0 || cleared.Value != "" || cleared.Path != cookie.Path {
		t.Fatalf("the challenge cookie was not cleared: %+v", cleared)
	}
	if got := f.audit(t); !slices.Equal(got, []string{"login: logged in (OAuth, 2FA)"}) {
		t.Fatalf("audit = %q", got)
	}
	if tokens := defaultLoginLimiter.ips[factorTestIP].tokens; tokens != loginIPBurst {
		t.Fatalf("a successful sign-in cost its address: %v tokens left", tokens)
	}
}

func TestOAuthChallengeCookieIsSecureBehindHTTPS(t *testing.T) {
	f := newFactorLogin(t, "factor-https")
	state, _ := startOAuth(t, f.router, factorTestIP)
	req := httptest.NewRequest(http.MethodGet, "http://panel.test/api/oauth_callback?code=code&state="+url.QueryEscape(state), nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.AddCookie(&http.Cookie{Name: "oauth_state", Value: state})
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if !findCookie(t, w, oauthChallengeCookie).Secure {
		t.Fatal("the challenge cookie of an HTTPS panel is not Secure")
	}
}

// A code in the callback's URL would be in the history and in access logs, and no
// provider passes one on. The callback used to read it there.
func TestOAuthCallbackTakesNoCode(t *testing.T) {
	f := newFactorLogin(t, "factor-query")
	for _, field := range []string{"2fa_code", "two_factor_code", "otp"} {
		w := finishOAuthLogin(t, f.router, factorTestIP, field+"="+f.code(t))
		if w.Code != http.StatusFound || w.Header().Get("Location") != oauthChallengePage || hasCookie(w, "session_token") {
			t.Fatalf("%s: callback answered %d to %q", field, w.Code, w.Header().Get("Location"))
		}
	}
	if f.sessions(t) != 0 {
		t.Fatal("a code in the callback's URL signed in")
	}
}

func TestOAuthSecondFactorWrongCodeCanBeCorrected(t *testing.T) {
	f := newFactorLogin(t, "factor-wrong")
	token := f.signIn(t)

	requireRefused(t, f.answer(token, f.wrongCodes(t, 1)[0]), http.StatusUnauthorized, "oauth_2fa_invalid", true)
	requireRefused(t, f.answer(token, "not-a-code"), http.StatusUnauthorized, "oauth_2fa_invalid", true)
	if f.sessions(t) != 0 {
		t.Fatal("a wrong code created a session")
	}
	if w := f.answer(token, f.code(t)); w.Code != http.StatusOK || f.sessions(t) != 1 {
		t.Fatalf("the right code after a wrong one was answered with %d %s", w.Code, w.Body.String())
	}
	if got, want := f.audit(t), []string{
		"warn: OAuth login refused: invalid 2FA code",
		"warn: OAuth login refused: invalid 2FA code",
		"login: logged in (OAuth, 2FA)",
	}; !slices.Equal(got, want) {
		t.Fatalf("audit = %q", got)
	}
}

func TestOAuthSecondFactorEndsAfterTooManyWrongCodes(t *testing.T) {
	f := newFactorLogin(t, "factor-cap")
	token := f.signIn(t)
	wrong := f.wrongCodes(t, oauthChallengeAttempts)
	for _, code := range wrong[:oauthChallengeAttempts-1] {
		requireRefused(t, f.answer(token, code), http.StatusUnauthorized, "oauth_2fa_invalid", true)
	}
	last := f.answer(token, wrong[oauthChallengeAttempts-1])
	requireRefused(t, last, http.StatusUnauthorized, "oauth_2fa_attempts", false)
	if findCookie(t, last, oauthChallengeCookie).MaxAge >= 0 {
		t.Fatal("the cookie of an ended challenge was kept")
	}
	if readChallengeAnswer(t, f.request(http.MethodGet, token, "")).Data.Pending {
		t.Fatal("a challenge without attempts is still pending")
	}

	// The limiter is out of the way, so what refuses the right code is the challenge.
	defaultLoginLimiter = newLoginLimiter()
	requireRefused(t, f.answer(token, f.code(t)), http.StatusUnauthorized, "oauth_2fa_expired", false)
	if f.sessions(t) != 0 {
		t.Fatal("a challenge outlived its attempts")
	}
	if got := f.audit(t); len(got) != oauthChallengeAttempts || got[len(got)-1] != "warn: OAuth login refused: too many invalid 2FA codes" {
		t.Fatalf("audit = %q", got)
	}
}

func TestOAuthSecondFactorExpires(t *testing.T) {
	f := newFactorLogin(t, "factor-expired")
	token := f.signIn(t)
	pendingOAuthChallenges.pending[0].expires = time.Now()

	if got := readChallengeAnswer(t, f.request(http.MethodGet, token, "")); got.Data.Pending || got.Data.ExpiresIn != 0 || got.Data.Next != "/admin/dashboard" {
		t.Fatalf("status of an expired challenge = %+v", got.Data)
	}
	w := f.answer(token, f.code(t))
	requireRefused(t, w, http.StatusUnauthorized, "oauth_2fa_expired", false)
	if findCookie(t, w, oauthChallengeCookie).MaxAge >= 0 {
		t.Fatal("the cookie of an expired challenge was kept")
	}
	if f.sessions(t) != 0 {
		t.Fatal("an expired challenge created a session")
	}
}

func TestOAuthSecondFactorCannotBeReplayed(t *testing.T) {
	f := newFactorLogin(t, "factor-replay")
	token, code := f.signIn(t), f.code(t)
	if w := f.answer(token, code); w.Code != http.StatusOK {
		t.Fatalf("first answer: %d %s", w.Code, w.Body.String())
	}
	requireRefused(t, f.answer(token, code), http.StatusUnauthorized, "oauth_2fa_expired", false)
	if got := f.sessions(t); got != 1 {
		t.Fatalf("%d sessions from one challenge", got)
	}
}

func TestOAuthSecondFactorConcurrentAnswersSignInOnce(t *testing.T) {
	f := newFactorLogin(t, "factor-race")
	token, code := f.signIn(t), f.code(t)

	answers := make([]*httptest.ResponseRecorder, 24)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range answers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			answers[i] = f.answer(token, code)
		}()
	}
	close(start)
	wg.Wait()

	signedIn := 0
	for _, w := range answers {
		switch w.Code {
		case http.StatusOK:
			signedIn++
		case http.StatusUnauthorized, http.StatusTooManyRequests:
			if hasCookie(w, "session_token") {
				t.Fatal("a refused answer came with a session cookie")
			}
		default:
			t.Fatalf("answer %d %s", w.Code, w.Body.String())
		}
	}
	if signedIn != 1 || f.sessions(t) != 1 {
		t.Fatalf("%d answers signed in and left %d sessions, want one", signedIn, f.sessions(t))
	}
	if got := f.audit(t); !slices.Equal(got, []string{"login: logged in (OAuth, 2FA)"}) {
		t.Fatalf("audit = %q", got)
	}
}

// Guesses sent at the same time, and through every challenge the account can have, get
// no more tries than the login form gives an account.
func TestOAuthSecondFactorParallelGuessesShareTheLoginBudget(t *testing.T) {
	f := newFactorLogin(t, "factor-guesses")
	tokens := make([]string, oauthChallengesPerUser)
	for i := range tokens {
		tokens[i] = f.signIn(t)
	}
	codes := f.wrongCodes(t, 24)
	statuses := make([]int, len(codes))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, code := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses[i] = f.answer(tokens[i%len(tokens)], code).Code
		}()
	}
	close(start)
	wg.Wait()

	judged := 0
	for _, status := range statuses {
		if status == http.StatusUnauthorized {
			judged++
		} else if status != http.StatusTooManyRequests {
			t.Fatalf("a wrong code was answered with %d", status)
		}
	}
	if judged != int(loginAccountBurst) || len(f.audit(t)) != judged {
		t.Fatalf("%d of %d parallel guesses were judged and %d audited, want %d", judged, len(codes), len(f.audit(t)), int(loginAccountBurst))
	}
}

func TestOAuthSecondFactorRefusesForgedAndMissingTokens(t *testing.T) {
	f := newFactorLogin(t, "factor-forged")
	token := f.signIn(t)
	var want string
	for name, forged := range map[string]string{
		"missing": "", "random": strings.Repeat("A", 32), "extended": token + "0", "shortened": token[:31], "case": swapCase(token),
	} {
		t.Run(name, func(t *testing.T) {
			if got := readChallengeAnswer(t, f.request(http.MethodGet, forged, "")); got.Data.Pending {
				t.Fatal("the status says there is a sign-in to finish")
			}
			w := f.answer(forged, f.code(t))
			requireRefused(t, w, http.StatusUnauthorized, "oauth_2fa_expired", false)
			if want == "" {
				want = w.Body.String()
			}
			if w.Body.String() != want {
				t.Fatalf("answers tell tokens apart: %s and %s", w.Body.String(), want)
			}
		})
	}
	if f.sessions(t) != 0 || len(f.audit(t)) != 0 || len(defaultLoginLimiter.ips) != 0 || len(defaultLoginLimiter.accounts) != 0 {
		t.Fatal("a token that names no sign-in left a trace on the account")
	}
	if w := f.answer(token, f.code(t)); w.Code != http.StatusOK {
		t.Fatalf("the real token stopped working: %d %s", w.Code, w.Body.String())
	}
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		if upper := []rune(strings.ToUpper(string(r)))[0]; upper != r {
			return upper
		}
		return []rune(strings.ToLower(string(r)))[0]
	}, s)
}

// What the provider said must still hold when the code arrives. Undoing the change
// afterwards must not bring the sign-in back.
func TestOAuthSecondFactorNeedsAStandingSignIn(t *testing.T) {
	for _, tc := range []struct {
		name         string
		change, undo func(t *testing.T, f *factorLogin) error
	}{
		{
			"OAuth turned off",
			func(*testing.T, *factorLogin) error { return config.Set(config.OAuthEnabledKey, false) },
			func(*testing.T, *factorLogin) error { return config.Set(config.OAuthEnabledKey, true) },
		},
		{
			"provider reloaded",
			func(t *testing.T, f *factorLogin) error {
				return oauth.LoadProvider("generic", f.upstream.config(t))
			}, nil,
		},
		{
			"account unbound",
			func(_ *testing.T, f *factorLogin) error { return accounts.UnbindExternalAccount(f.user.UUID) },
			func(_ *testing.T, f *factorLogin) error {
				return accounts.BindingExternalAccount(f.user.UUID, "generic_"+f.user.Username)
			},
		},
		{
			"another identity bound",
			func(_ *testing.T, f *factorLogin) error {
				return accounts.BindingExternalAccount(f.user.UUID, "generic_someone-else")
			}, nil,
		},
		{
			"factor removed",
			func(_ *testing.T, f *factorLogin) error { return accounts.Disable2Fa(f.user.UUID) },
			func(_ *testing.T, f *factorLogin) error { return accounts.Enable2Fa(f.user.UUID, f.secret) },
		},
		{
			"account deleted",
			func(_ *testing.T, f *factorLogin) error { return accounts.DeleteAccountByUsername(f.user.Username) }, nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFactorLogin(t, "factor-standing")
			token := f.signIn(t)
			if err := tc.change(t, f); err != nil {
				t.Fatal(err)
			}
			requireRefused(t, f.answer(token, f.code(t)), http.StatusUnauthorized, "oauth_2fa_expired", false)
			if tc.undo != nil {
				if err := tc.undo(t, f); err != nil {
					t.Fatal(err)
				}
				requireRefused(t, f.answer(token, f.code(t)), http.StatusUnauthorized, "oauth_2fa_expired", false)
			}
			if f.sessions(t) != 0 {
				t.Fatal("a sign-in that no longer stands created a session")
			}
		})
	}
}

func TestOAuthSecondFactorThrottleKeepsTheSignIn(t *testing.T) {
	f := newFactorLogin(t, "factor-throttled")
	token := f.signIn(t)
	for range int(loginAccountBurst) {
		defaultLoginLimiter.RecordFailure("198.51.100.1", f.user.Username, time.Now())
	}
	w := f.answer(token, f.code(t))
	requireRefused(t, w, http.StatusTooManyRequests, "login_throttled", true)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	defaultLoginLimiter.Reset(f.user.Username)
	if w := f.answer(token, f.code(t)); w.Code != http.StatusOK {
		t.Fatalf("after the wait: %d %s", w.Code, w.Body.String())
	}
}

// A request without a code is a mistake of the page, not a guess.
func TestOAuthSecondFactorWithoutACodeIsNoAttempt(t *testing.T) {
	f := newFactorLogin(t, "factor-empty")
	token := f.signIn(t)
	for _, body := range []string{"", "{", "[]", "{}", `{"2fa_code":"  "}`, `{"2fa_code":123456}`, `{"2fa_code":"` + strings.Repeat("1", 5<<10) + `"}`} {
		if w := f.request(http.MethodPost, token, body); w.Code != http.StatusBadRequest {
			t.Fatalf("%.20q was answered with %d %s", body, w.Code, w.Body.String())
		}
	}
	if pendingOAuthChallenges.pending[0].attempts != 0 || len(defaultLoginLimiter.accounts) != 0 {
		t.Fatal("a request without a code was counted as an attempt")
	}
	if w := f.answer(token, f.code(t)); w.Code != http.StatusOK {
		t.Fatalf("right code: %d %s", w.Code, w.Body.String())
	}
}

// A database that does not answer has not judged the code.
func TestOAuthSecondFactorDatabaseFaultIsNoAttempt(t *testing.T) {
	f := newFactorLogin(t, "factor-fault")
	token := f.signIn(t)
	migrator := dbcore.GetDBInstance().Migrator()
	if err := migrator.RenameTable("users", "users_away"); err != nil {
		t.Fatal(err)
	}
	w := f.answer(token, f.code(t))
	if err := migrator.RenameTable("users_away", "users"); err != nil {
		t.Fatal(err)
	}
	requireRefused(t, w, http.StatusInternalServerError, "", true)
	if len(defaultLoginLimiter.accounts) != 0 {
		t.Fatal("a database fault was charged to the account")
	}
	if w := f.answer(token, f.code(t)); w.Code != http.StatusOK {
		t.Fatalf("after the fault: %d %s", w.Code, w.Body.String())
	}
}

func TestOAuthChallengesPerAccount(t *testing.T) {
	store := &oauthChallenges{}
	now := time.Now()
	issue := func(user string, at time.Time) string {
		t.Helper()
		token, err := store.issue(models.User{UUID: user}, nil, at)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	other := issue("other", now)
	var tokens []string
	for i := range oauthChallengesPerUser + 1 {
		tokens = append(tokens, issue("user", now.Add(time.Duration(i)*time.Second)))
	}
	later := now.Add(10 * time.Second)
	if _, ok := store.find(tokens[0], later); ok {
		t.Fatal("the oldest sign-in was kept over the limit")
	}
	for _, token := range append(tokens[1:], other) {
		if _, ok := store.find(token, later); !ok {
			t.Fatal("a sign-in within the limit was dropped")
		}
	}

	if _, ok := store.find(other, now.Add(oauthChallengeTTL-time.Nanosecond)); !ok {
		t.Fatal("a challenge ended before its time")
	}
	if _, ok := store.find(other, now.Add(oauthChallengeTTL)); ok || store.take(other, now.Add(oauthChallengeTTL)) {
		t.Fatal("a challenge outlived its time")
	}
	issue("third", now.Add(time.Hour))
	if len(store.pending) != 1 {
		t.Fatalf("%d challenges kept after all but one expired", len(store.pending))
	}
}

// Answers sent at the same time are all under way before the last one is judged, so the
// store has to count them itself.
func TestOAuthChallengeCountsAttemptsUnderWay(t *testing.T) {
	store := &oauthChallenges{}
	now := time.Now()
	token, err := store.issue(models.User{UUID: "user"}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	for want := oauthChallengeAttempts - 1; want >= 0; want-- {
		if left, ok := store.attempt(token, now); !ok || left != want {
			t.Fatalf("attempt = %d, %v, want %d left", left, ok, want)
		}
	}
	if _, ok := store.attempt(token, now); ok {
		t.Fatal("an attempt over the limit was allowed")
	}
	if !store.take(token, now) {
		t.Fatal("the last attempt could not finish the sign-in")
	}
}

func TestLoginLimiterReserveIsOneStep(t *testing.T) {
	l := newLoginLimiter()
	now := time.Now()
	allowed := make([]bool, 64)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range allowed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			allowed[i], _ = l.Reserve(factorTestIP, "admin", now)
		}()
	}
	close(start)
	wg.Wait()
	n := 0
	for _, ok := range allowed {
		if ok {
			n++
		}
	}
	if n != int(loginAccountBurst) {
		t.Fatalf("%d reservations passed, want %d", n, int(loginAccountBurst))
	}

	l.Refund(factorTestIP, "admin")
	if ok, _ := l.Reserve(factorTestIP, "admin", now); !ok {
		t.Fatal("a refund did not give the attempt back")
	}
	if ok, _ := l.Reserve(factorTestIP, "admin", now); ok {
		t.Fatal("a refund gave back more than one attempt")
	}
	for range 100 {
		l.Refund(factorTestIP, "admin")
	}
	if l.accounts["admin"].tokens != loginAccountBurst || l.ips[factorTestIP].tokens != loginIPBurst {
		t.Fatal("refunds raised a bucket above its burst")
	}
	l.Refund("192.0.2.1", "nobody")
	if len(l.accounts) != 1 || len(l.ips) != 1 {
		t.Fatal("a refund created a bucket")
	}
}

// TestOAuthCallbackWithout2FAIsUnchanged is the control: an account without a
// factor keeps logging in through SSO exactly as before, throttling included.
func TestOAuthCallbackWithout2FAIsUnchanged(t *testing.T) {
	upstream := newFakeGenericUpstream(t, "no-factor-user")
	user := bindOAuthTestAccountWith2FA(t, "oauth-no-factor-user", "generic_no-factor-user", "")
	oauthTestInstance(t, "generic", upstream.config(t))
	isolateLoginLimiter(t)
	router := oauthRouter()

	w := finishOAuthLogin(t, router, factorTestIP, "")
	if w.Code != http.StatusFound {
		t.Fatalf("callback status %d, body %s", w.Code, w.Body.String())
	}
	if !hasCookie(w, "session_token") {
		t.Fatal("SSO login without a factor created no session")
	}
	if hasCookie(w, oauthChallengeCookie) {
		t.Fatal("SSO login without a factor was given a challenge")
	}
	if w.Header().Get("Location") != "/admin/dashboard" {
		t.Fatalf("location %q", w.Header().Get("Location"))
	}
	f := &factorLogin{user: user}
	if got := f.audit(t); !slices.Equal(got, []string{"login: logged in (OAuth)"}) {
		t.Fatalf("audit = %q", got)
	}

	for range int(loginAccountBurst) {
		defaultLoginLimiter.RecordFailure("198.51.100.1", user.Username, time.Now())
	}
	w = finishOAuthLogin(t, router, factorTestIP, "")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || hasCookie(w, "session_token") {
		t.Fatalf("a throttled account was answered with %d %s", w.Code, w.Body.String())
	}
}

// Binding is done by someone who is signed in already, and the bind endpoint has asked
// for the second factor. The callback must go on to bind, not start a challenge.
func TestOAuthBindingOfA2FAAccountIsUnchanged(t *testing.T) {
	f := newFactorLogin(t, "factor-binding")
	if err := accounts.UnbindExternalAccount(f.user.UUID); err != nil {
		t.Fatal(err)
	}
	session, err := accounts.CreateSession(f.user.UUID, 60, "test", factorTestIP, "password")
	if err != nil {
		t.Fatal(err)
	}
	state, _ := startOAuth(t, f.router, factorTestIP)
	w := oauthRequest(f.router, "/api/oauth_callback", "code=code&state="+url.QueryEscape(state), factorTestIP, map[string]string{
		"oauth_state": state, "binding_external_account": f.user.UUID, "session_token": session,
	})
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/admin/dashboard" {
		t.Fatalf("callback answered %d to %q: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if hasCookie(w, oauthChallengeCookie) || hasCookie(w, "session_token") || f.sessions(t) != 1 {
		t.Fatal("binding an account started a sign-in")
	}
	if user, err := accounts.GetUserByUUID(f.user.UUID); err != nil || user.SSOID != "generic_factor-binding" {
		t.Fatalf("bound to %q (%v)", user.SSOID, err)
	}
}

// A temporary guide has no dashboard, so its sign-ins end on its own page.
func TestOAuthSignInEndsOnItsLandingPage(t *testing.T) {
	f := newFactorLogin(t, "factor-landing")
	f.router = gin.New()
	RegisterOAuth(f.router, "/guide")
	w := f.answer(f.signIn(t), f.code(t))
	if w.Code != http.StatusOK || readChallengeAnswer(t, w).Data.Next != "/guide" {
		t.Fatalf("with 2FA: %d %s", w.Code, w.Body.String())
	}
	if err := accounts.Disable2Fa(f.user.UUID); err != nil {
		t.Fatal(err)
	}
	if w := finishOAuthLogin(t, f.router, factorTestIP, ""); w.Header().Get("Location") != "/guide" || !hasCookie(w, "session_token") {
		t.Fatalf("without 2FA: %d to %q", w.Code, w.Header().Get("Location"))
	}
}
