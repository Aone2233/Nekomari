package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/web/oauth"
	"github.com/pquerna/otp/totp"
)

// Whoever answers a challenge is not signed in yet, so its endpoint has to let guests in
// on a private panel as well. What they carry until then must open nothing else.
func TestOAuthSecondFactorOnAPrivatePanel(t *testing.T) {
	p := newSessionPanel(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"private-panel"}`))
	}))
	t.Cleanup(provider.Close)
	for _, key := range []string{config.OAuthEnabledKey, config.PrivateSiteKey} {
		previous, _ := config.GetAs[bool](key, false)
		t.Cleanup(func() { _ = config.Set(key, previous) })
		if err := config.Set(key, true); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = oauth.Shutdown() })
	if err := oauth.LoadProvider("generic", strings.ReplaceAll(`{"client_id":"client","client_secret":"secret","scope":"openid","user_id_field":"id",
		"auth_url":"URL/authorize","token_url":"URL/token","user_info_url":"URL/user"}`, "URL", provider.URL)); err != nil {
		t.Fatal(err)
	}
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "private-panel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.BindingExternalAccount(p.admin.UUID, "generic_private-panel"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(p.admin.UUID, factor.Secret()); err != nil {
		t.Fatal(err)
	}

	send := func(method, target, body string, cookies ...*http.Cookie) (*http.Response, string) {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		p.router.ServeHTTP(w, req)
		return w.Result(), w.Body.String()
	}
	cookieOf := func(response *http.Response, name string) *http.Cookie {
		t.Helper()
		for _, cookie := range response.Cookies() {
			if cookie.Name == name && cookie.Value != "" {
				return cookie
			}
		}
		t.Fatalf("no %s cookie in a %d answer", name, response.StatusCode)
		return nil
	}

	if response, _ := send(http.MethodGet, "/api/nodes", ""); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the panel is not private: %d", response.StatusCode)
	}
	start, _ := send(http.MethodGet, "/api/oauth", "")
	state := cookieOf(start, "oauth_state")
	callback, _ := send(http.MethodGet, "/api/oauth_callback?code=code&state="+state.Value, "", state)
	if callback.StatusCode != http.StatusFound || callback.Header.Get("Location") != "/admin/oauth-2fa" {
		t.Fatalf("callback answered %d to %q", callback.StatusCode, callback.Header.Get("Location"))
	}
	challenge := cookieOf(callback, "oauth_2fa")
	if p.signsIn(challenge.Value, "") || p.signsIn("", challenge.Value) {
		t.Fatal("the token of a challenge signs in")
	}
	if response, body := send(http.MethodGet, "/api/nodes", "", challenge); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a pending challenge opened the private panel: %d %s", response.StatusCode, body)
	}
	if response, body := send(http.MethodGet, "/api/oauth/2fa", "", challenge); response.StatusCode != http.StatusOK || !strings.Contains(body, `"pending":true`) {
		t.Fatalf("status %d %s", response.StatusCode, body)
	}

	code, err := totp.GenerateCode(factor.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	response, body := send(http.MethodPost, "/api/oauth/2fa", `{"2fa_code":"`+code+`"}`, challenge)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"next":"/admin/dashboard"`) {
		t.Fatalf("right code: %d %s", response.StatusCode, body)
	}
	if !p.signsIn(cookieOf(response, "session_token").Value, "") {
		t.Fatal("the session of a finished sign-in does not sign in")
	}
}
