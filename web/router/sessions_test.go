package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

// sessionPanel is the panel's real router with two administrators. The first is signed in
// twice and has no second factor, so nothing it calls is held back by one.
type sessionPanel struct {
	t                     *testing.T
	db                    *gorm.DB
	router                *gin.Engine
	admin, other          models.User
	token, second, others string
}

func newSessionPanel(t *testing.T) *sessionPanel {
	t.Helper()
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:hardening?mode=memory&cache=shared"
	t.Chdir(t.TempDir())
	p := &sessionPanel{t: t, db: dbcore.GetDBInstance()}
	config.SetDb(p.db)
	account := func(name string) models.User {
		user, err := accounts.CreateAccount(name+"-"+uuid.NewString(), "test-only-password")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = accounts.DeleteAccountByUsername(user.Username) })
		return user
	}
	signIn := func(user models.User) string {
		token, err := accounts.CreateSession(user.UUID, 3600, "test", "127.0.0.1", "password")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	p.admin, p.other = account("sessions-admin"), account("sessions-other")
	p.token, p.second, p.others = signIn(p.admin), signIn(p.admin), signIn(p.other)

	gin.SetMode(gin.TestMode)
	p.router = gin.New()
	p.router.Use(api.ControlBodyLimit(), api.IdentityMiddleware(), api.PrivateSiteMiddleware())
	Register(p.router)
	return p
}

// request sends body as JSON, signed in with a cookie, a bearer token or neither.
func (p *sessionPanel) request(method, target, cookie, bearer string, body any) (int, string) {
	p.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		p.t.Fatal(err)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "session_token", Value: cookie})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func (p *sessionPanel) call(method string, params any) (json.RawMessage, *rpc.JsonRpcError) {
	p.t.Helper()
	status, body := p.request(http.MethodPost, "/api/rpc2", p.token, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	var answer struct {
		Result json.RawMessage   `json:"result"`
		Error  *rpc.JsonRpcError `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil || status != http.StatusOK {
		p.t.Fatalf("%s = %d %s", method, status, body)
	}
	return answer.Result, answer.Error
}

// factorCodes returns a code that a second factor accepts now, and one of six digits that it
// does not.
func factorCodes(t *testing.T, secret string) (valid, wrong string) {
	t.Helper()
	accepted := map[string]bool{}
	for _, offset := range []time.Duration{-time.Minute, -30 * time.Second, 30 * time.Second, time.Minute, 0} {
		code, err := totp.GenerateCode(secret, time.Now().Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		accepted[code], valid = true, code
	}
	wrong = "000000"
	for _, other := range []string{"111111", "222222", "333333", "444444", "555555"} {
		if accepted[wrong] {
			wrong = other
		}
	}
	return valid, wrong
}

func (p *sessionPanel) signsIn(cookie, bearer string) bool {
	p.t.Helper()
	status, _ := p.request(http.MethodGet, "/api/admin/session/get", cookie, bearer, nil)
	return status == http.StatusOK
}

// An administrator sees the sessions of every account. What the list says about them must
// not sign in as anyone, and has to be enough to end exactly the session it belongs to.
func TestSessionListNamesSessionsWithoutTheirTokens(t *testing.T) {
	p := newSessionPanel(t)
	_, flat := p.request(http.MethodGet, "/api/admin/session/get", p.token, "", nil)
	result, failure := p.call("admin:getSessions", nil)
	if failure != nil {
		t.Fatal(failure)
	}

	var rows map[string]string // identifier -> account
	for name, body := range map[string]string{"REST": flat, "RPC": string(result)} {
		var list struct {
			Current string `json:"current"`
			Data    []struct {
				UUID    string `json:"uuid"`
				Session string `json:"session"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatalf("%s: %v in %s", name, err, body)
		}
		rows = make(map[string]string)
		for _, row := range list.Data {
			rows[row.Session] = row.UUID
		}
		for _, token := range []string{p.token, p.second, p.others} {
			if strings.Contains(body, token) {
				t.Errorf("%s: the answer contains a session token", name)
			}
			if rows[accounts.SessionID(token)] == "" {
				t.Errorf("%s: a session is missing from %s", name, body)
			}
		}
		if len(rows) != len(list.Data) || rows[list.Current] != p.admin.UUID || list.Current != accounts.SessionID(p.token) {
			t.Errorf("%s: current is %q in %s", name, list.Current, body)
		}
	}

	if !p.signsIn(p.token, "") || !p.signsIn(p.others, "") {
		t.Fatal("the tokens themselves do not sign in, so the next check proves nothing")
	}
	for identifier := range rows {
		if p.signsIn(identifier, "") || p.signsIn("", identifier) {
			t.Error("a listed identifier signs in")
		}
	}
}

func TestSessionsAreRevokedByTheirListedIdentifier(t *testing.T) {
	p := newSessionPanel(t)
	revoke := func(identifier string) int {
		t.Helper()
		status, _ := p.request(http.MethodPost, "/api/admin/session/remove", p.token, "", map[string]any{"session": identifier})
		return status
	}
	audited := func() (n int64) {
		t.Helper()
		if err := p.db.Model(&models.Log{}).Where("message = ? AND uuid = ?", "delete session", p.admin.UUID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Both are in the session cache from here on.
	if !p.signsIn(p.second, "") || !p.signsIn(p.others, "") {
		t.Fatal("a new session does not sign in")
	}

	// A caller that still sends a token must hear that nothing was revoked.
	for name, value := range map[string]string{"a token": p.others, "an unknown value": strings.Repeat("0", 32)} {
		if status := revoke(value); status != http.StatusNotFound {
			t.Errorf("revoking %s = %d, want 404", name, status)
		}
		if _, failure := p.call("admin:deleteSession", map[string]any{"session": value}); failure == nil || failure.Code != rpc.NotFound {
			t.Errorf("admin:deleteSession with %s = %v, want NotFound", name, failure)
		}
	}
	if !p.signsIn(p.others, "") || audited() != 0 {
		t.Error("a refused value ended a session or was logged as if it had")
	}

	if status := revoke(accounts.SessionID(p.others)); status != http.StatusOK {
		t.Fatalf("revoking a listed session = %d", status)
	}
	if p.signsIn(p.others, "") {
		t.Error("a revoked session still signs in")
	}
	if !p.signsIn(p.second, "") || !p.signsIn(p.token, "") {
		t.Error("revoking one session ended another")
	}
	if status := revoke(accounts.SessionID(p.others)); status != http.StatusNotFound {
		t.Errorf("revoking it again = %d, want 404", status)
	}
	if _, failure := p.call("admin:deleteSession", map[string]any{"session": accounts.SessionID(p.second)}); failure != nil {
		t.Fatal(failure)
	}
	if p.signsIn(p.second, "") || !p.signsIn(p.token, "") {
		t.Error("admin:deleteSession ended the wrong session")
	}
	if n := audited(); n != 2 {
		t.Errorf("%d audit rows for two revoked sessions", n)
	}
}

// The audit log keeps its lines for 30 days, and anybody can open /api/logout as often as they
// like. Only the logout of someone who was signed in belongs there.
func TestOnlyALogoutThatEndsASessionIsAudited(t *testing.T) {
	p := newSessionPanel(t)
	audited := func() (lines []models.Log) {
		t.Helper()
		if err := p.db.Where("msg_type = ?", "logout").Find(&lines).Error; err != nil {
			t.Fatal(err)
		}
		return lines
	}
	t.Cleanup(func() { p.db.Where("msg_type = ?", "logout").Delete(&models.Log{}) })
	logout := func(cookie string) {
		t.Helper()
		if status, body := p.request(http.MethodGet, "/api/logout", cookie, "", nil); status != http.StatusFound {
			t.Fatalf("logout = %d %s", status, body)
		}
	}

	expired, err := accounts.CreateSession(p.admin.UUID, -1, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	for name, cookie := range map[string]string{
		"nobody": "", "a made-up session": uuid.NewString(), "an expired session": expired,
		"the listed name of a session": accounts.SessionID(p.token),
	} {
		for range 20 {
			logout(cookie)
		}
		if lines := audited(); len(lines) != 0 {
			t.Fatalf("%s left %d lines", name, len(lines))
		}
	}
	for _, token := range []string{p.token, p.second, p.others} {
		if !p.signsIn(token, "") {
			t.Fatal("a session ended without its own logout")
		}
	}

	for range 2 {
		logout(p.token)
	}
	if lines := audited(); len(lines) != 1 || lines[0].UUID != p.admin.UUID || lines[0].Message != "logged out" {
		t.Fatalf("the lines after a logout and its repetition: %+v", lines)
	}
	if p.signsIn(p.token, "") {
		t.Error("the session still signs in after its logout")
	}
	if !p.signsIn(p.second, "") || !p.signsIn(p.others, "") {
		t.Error("the logout ended another session")
	}
}

// Every method that reads, called by an administrator who has no second factor and is
// refused nothing. None may answer with something that signs in as an account or a node,
// apart from the one whose purpose that is.
func TestReadMethodsAnswerWithoutLoginSecrets(t *testing.T) {
	p := newSessionPanel(t)
	const factor = "TESTONLYFACTORSECRET"
	if err := p.db.Model(&models.User{}).Where("uuid = ?", p.other.UUID).Update("two_factor", factor).Error; err != nil {
		t.Fatal(err)
	}
	stored, err := accounts.GetUserByUUID(p.other.UUID)
	if err != nil {
		t.Fatal(err)
	}
	key, plain, err := apikeys.Create(context.Background(), p.db, "sweep", []string{rpc.ScopeNodesRead}, nil, 1, p.admin.UUID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&models.APIKey{}, "id = ?", key.ID) })
	node, agentToken, err := clients.CreateClientWithName("sweep")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clients.DeleteClient(node) })
	secrets := map[string]string{
		"a session token": p.others, "the caller's session token": p.token, "a password hash": stored.Passwd,
		"a 2FA secret": factor, "an API key": plain, "an API key digest": key.TokenDigest, "an agent token": agentToken,
	}

	answered := map[string]bool{}
	for _, method := range rpc.ListMethods() {
		_, verb, _ := strings.Cut(method, ":")
		if !strings.HasPrefix(verb, "get") && !strings.HasPrefix(verb, "list") {
			continue
		}
		for _, params := range []any{nil, map[string]any{"uuid": node}} {
			result, failure := p.call(method, params)
			answered[method] = answered[method] || failure == nil
			for name, secret := range secrets {
				if strings.Contains(string(result), secret) && (method != "admin:getClientToken" || secret != agentToken) {
					t.Errorf("%s answers with %s", method, name)
				}
			}
		}
	}
	for _, method := range []string{"admin:getSessions", "admin:listUsers", "admin:listAPIKeys", "admin:getSettings", "admin:getLogs", "admin:listClients", "admin:getClient", "admin:getClientToken", "common:getNodes", "public:getMe"} {
		if !answered[method] {
			t.Errorf("%s did not answer, so it was not checked", method)
		}
	}
}
