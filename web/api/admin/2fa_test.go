package admin

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/web/api/public"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
)

func TestFactorEnrollmentIsServerIssuedBoundAndSingleUse(t *testing.T) {
	user := testAccount(t)
	contextFor := func(w *httptest.ResponseRecorder, req *http.Request) *gin.Context {
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		c.Set("uuid", user.UUID)
		return c
	}
	w := httptest.NewRecorder()
	Generate2FA(contextFor(w, httptest.NewRequest("GET", "/generate", nil)))
	if w.Code != 200 {
		t.Fatalf("generate: %d %s", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatal("missing opaque enrollment cookie")
	}
	token := cookies[0].Value
	pendingFactors.Lock()
	pending := pendingFactors.entries[token]
	pendingFactors.Unlock()
	if pending.secret == "" || pending.secret == token {
		t.Fatal("cookie must not hold the factor secret")
	}
	code, err := totp.GenerateCode(pending.secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	attempt := func(uuid string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/enable?code="+code, nil)
		req.AddCookie(cookies[0])
		c := contextFor(w, req)
		c.Set("uuid", uuid)
		Enable2FA(c)
		return w
	}
	if attempt("other-user").Code == 200 {
		t.Fatal("cross-user token accepted")
	}
	if w := attempt(user.UUID); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body.String())
	}
	if attempt(user.UUID).Code == 200 {
		t.Fatal("enrollment replay accepted")
	}
	enabled, err := accounts.GetUserByUUID(user.UUID)
	if err != nil || enabled.TwoFactor != pending.secret {
		t.Fatal("factor not persisted")
	}
}

// TestRebindReplacesFactorOnlyAfterPasswordAndCode is the recovery path for a lost
// authenticator: /disable needs a code the account cannot produce any more, so
// without this the only way back in was the disable2FA command on the server.
func TestRebindReplacesFactorOnlyAfterPasswordAndCode(t *testing.T) {
	user := testAccount(t)
	address := newAddress()
	old, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(user.UUID, old.Secret()); err != nil {
		t.Fatal(err)
	}
	session, err := accounts.CreateSession(user.UUID, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := accounts.CreateSession(user.UUID, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	rebind := func(password string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/rebind", strings.NewReader(`{"password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "session_token", Value: session})
		req.RemoteAddr = address
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		c.Set("uuid", user.UUID)
		Rebind2FA(c)
		return w
	}

	if w := rebind("wrong-password"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d %s", w.Code, w.Body.String())
	}
	if current, err := accounts.GetUserByUUID(user.UUID); err != nil || current.TwoFactor != old.Secret() {
		t.Fatal("a wrong password replaced the factor")
	}

	w := rebind("test-only-password")
	if w.Code != http.StatusOK {
		t.Fatalf("rebind: %d %s", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("rebind issued %d cookies, want 1 enrollment token", len(cookies))
	}
	pendingFactors.Lock()
	pending, ok := pendingFactors.entries[cookies[0].Value]
	pendingFactors.Unlock()
	if !ok || !pending.replace {
		t.Fatal("re-enrollment was not recorded as a replacement")
	}
	if pending.secret == old.Secret() {
		t.Fatal("re-enrollment reused the stored factor")
	}
	// The account still has only its old factor: replacement happens on the code.
	if current, err := accounts.GetUserByUUID(user.UUID); err != nil || current.TwoFactor != old.Secret() {
		t.Fatal("rebind changed the factor before the new code was verified")
	}
	oldCode, err := totp.GenerateCode(old.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := accounts.Verify2Fa(user.UUID, oldCode); err != nil || !valid {
		t.Fatal("the existing factor stopped working before the replacement completed")
	}

	code, err := totp.GenerateCode(pending.secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/enable?code="+code, nil)
	req.AddCookie(cookies[0])
	req.AddCookie(&http.Cookie{Name: "session_token", Value: session})
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	c.Set("uuid", user.UUID)
	Enable2FA(c)
	if w.Code != http.StatusOK {
		t.Fatalf("enable after rebind: %d %s", w.Code, w.Body.String())
	}
	current, err := accounts.GetUserByUUID(user.UUID)
	if err != nil || current.TwoFactor != pending.secret {
		t.Fatal("factor not replaced")
	}
	db := dbcore.GetDBInstance()
	if err := db.Where("session = ?", other).First(&models.Session{}).Error; err == nil {
		t.Fatal("another session survived the factor replacement")
	}
	if err := db.Where("session = ?", session).First(&models.Session{}).Error; err != nil {
		t.Fatal("the operator's own session was revoked")
	}
}

// newAddress is one that no other test has used. A wrong password costs its address a try, and
// that limit outlives the test.
func newAddress() string {
	return net.JoinHostPort(netip.AddrFrom16(uuid.New()).String(), "34567")
}

// burst sends 60 requests to a handler at the same moment, signed in as one account and
// from an address that no other test has used.
func burst(user models.User, handler gin.HandlerFunc, request func(i int) *http.Request) []*httptest.ResponseRecorder {
	address := newAddress()
	answers := make([]*httptest.ResponseRecorder, 60)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range answers {
		answers[i] = httptest.NewRecorder()
		c, _ := gin.CreateTestContext(answers[i])
		c.Request = request(i)
		c.Request.RemoteAddr = address
		c.Set("uuid", user.UUID)
		wg.Go(func() {
			<-start
			handler(c)
		})
	}
	close(start)
	wg.Wait()
	return answers
}

// testAccount creates an account and removes it after the test, with its sessions and audit
// lines. The name is always a new one, because the login limit of a name outlives the test.
func testAccount(t *testing.T) models.User {
	t.Helper()
	user, err := accounts.CreateAccount("factor-"+uuid.NewString(), "test-only-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, rows := range []any{&models.User{}, &models.Session{}, &models.Log{}} {
			if err := dbcore.GetDBInstance().Where("uuid = ?", user.UUID).Delete(rows).Error; err != nil {
				t.Errorf("remove what the test account left: %v", err)
			}
		}
	})
	return user
}

// Passwords that arrive together get no more tries here than at the login form, and use up
// the tries there.
func TestRebindBurstSpendsTheLoginLimit(t *testing.T) {
	user := testAccount(t)
	request := func(password string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/rebind", strings.NewReader(`{"password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	// The right password forgives earlier mistakes, so the burst finds the whole limit. It is
	// answered with 409 because this account has no factor to replace.
	const mistakes = 4
	address := newAddress()
	for i := range mistakes + 1 {
		password, want := "wrong", http.StatusUnauthorized
		if i == mistakes {
			password, want = "test-only-password", http.StatusConflict
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = request(password)
		c.Request.RemoteAddr = address
		c.Set("uuid", user.UUID)
		Rebind2FA(c)
		if w.Code != want {
			t.Fatalf("password %d: %d %s, want %d", i+1, w.Code, w.Body.String(), want)
		}
	}

	checked := 0
	for _, w := range burst(user, Rebind2FA, func(i int) *http.Request { return request("wrong-" + strconv.Itoa(i)) }) {
		switch w.Code {
		case http.StatusUnauthorized:
			checked++
		case http.StatusTooManyRequests:
			if seconds, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || seconds < 1 {
				t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
			}
		default:
			t.Fatalf("a wrong password was answered with %d %s", w.Code, w.Body.String())
		}
	}
	var audited int64
	if err := dbcore.GetDBInstance().Model(&models.Log{}).
		Where("uuid = ? AND message = ?", user.UUID, "2FA re-enrollment rejected: invalid password").Count(&audited).Error; err != nil {
		t.Fatal(err)
	}
	if checked != 5 || audited != mistakes+5 {
		t.Fatalf("%d of 60 parallel passwords were checked, want 5, and %d audited, want %d", checked, audited, mistakes+5)
	}
	if attempt, _ := public.ReserveSensitivePasswordCheck("192.0.2.77", user.Username); attempt != nil {
		t.Fatal("the account has tries left for its password")
	}
}

// Codes that arrive together share the five tries of an enrollment. Two codes would have to
// meet within a moment to share one, hence the many bursts.
func TestEnrollmentBurstsCheckFiveCodes(t *testing.T) {
	const token = "enrollment-bursts"
	user := models.User{UUID: uuid.NewString()}
	t.Cleanup(func() {
		pendingFactors.Lock()
		defer pendingFactors.Unlock()
		delete(pendingFactors.entries, token)
	})
	for range 100 {
		pendingFactors.Lock()
		pendingFactors.entries[token] = pendingFactor{secret: "JBSWY3DPEHPK3PXP", user: user.UUID, expires: time.Now().Add(time.Minute)}
		pendingFactors.Unlock()
		checked := 0
		for _, w := range burst(user, Enable2FA, func(i int) *http.Request {
			req := httptest.NewRequest(http.MethodPost, "/enable?code=wrong-"+strconv.Itoa(i), nil)
			req.AddCookie(&http.Cookie{Name: "2fa_secret", Value: token})
			return req
		}) {
			if w.Code != http.StatusBadRequest {
				t.Fatalf("a wrong code was answered with %d %s", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "Invalid 2FA code") {
				checked++
			}
		}
		if checked != 5 {
			t.Fatalf("%d of 60 parallel codes were checked, want 5", checked)
		}
	}
}
