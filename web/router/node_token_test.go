package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/pquerna/otp/totp"
)

// nodeTokenPanel is the panel with one node, and everyone who may ask about it.
type nodeTokenPanel struct {
	*sessionPanel
	server  *httptest.Server
	node    models.Client
	factor  string // the secret of every account that has 2FA
	callers map[string]nodeCaller
}

// nodeCaller signs in with a session or an API key. The audit log knows them by id.
type nodeCaller struct{ cookie, bearer, id string }

func newNodeTokenPanel(t *testing.T) *nodeTokenPanel {
	t.Helper()
	p := &nodeTokenPanel{sessionPanel: newSessionPanel(t), node: models.Client{Name: "agent-token-fixture"}}
	var err error
	if p.node.UUID, p.node.Token, err = clients.CreateClientWithName(p.node.Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clients.DeleteClient(p.node.UUID) })

	staff := func(role string) nodeCaller {
		user, err := accounts.CreateAccountWithRole(role+"-"+uuid.NewString(), "test-only-password", role)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = accounts.DeleteAccountByUsername(user.Username) })
		session, err := accounts.CreateSession(user.UUID, 3600, "test", "127.0.0.1", "password")
		if err != nil {
			t.Fatal(err)
		}
		return nodeCaller{cookie: session, id: user.UUID}
	}
	key := func(scope string) nodeCaller {
		key, plain, err := apikeys.Create(context.Background(), p.db, scope, []string{scope}, nil, 1, p.admin.UUID)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.db.Delete(&models.APIKey{}, "id = ?", key.ID) })
		return nodeCaller{bearer: plain, id: key.ID}
	}
	p.callers = map[string]nodeCaller{
		"admin with 2FA":            {cookie: p.others, id: p.other.UUID},
		"admin without 2FA":         {cookie: p.token, id: p.admin.UUID},
		"operator with 2FA":         staff(rpc.RoleOperator),
		"viewer without 2FA":        staff(rpc.RoleViewer),
		"key for nodes:read":        key(rpc.ScopeNodesRead),
		"key for agents:token:read": key(rpc.ScopeAgentTokenRead),
	}
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "node-token"})
	if err != nil {
		t.Fatal(err)
	}
	p.factor = factor.Secret()
	for name, caller := range p.callers {
		if strings.HasSuffix(name, "with 2FA") {
			if err := accounts.Enable2Fa(caller.id, p.factor); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.server = httptest.NewServer(p.router)
	t.Cleanup(p.server.Close)
	return p
}

// post and socket call one RPC method and return the answer as it arrives.
func (p *nodeTokenPanel) post(who nodeCaller, method string, params map[string]any) string {
	p.t.Helper()
	status, body := p.request(http.MethodPost, "/api/rpc2", who.cookie, who.bearer, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if status != http.StatusOK {
		p.t.Fatalf("%s = %d %s", method, status, body)
	}
	return body
}

func (p *nodeTokenPanel) socket(who nodeCaller, method string, params map[string]any) string {
	p.t.Helper()
	header := http.Header{"Origin": {p.server.URL}}
	if who.cookie != "" {
		header.Set("Cookie", (&http.Cookie{Name: "session_token", Value: who.cookie}).String())
	} else {
		header.Set("Authorization", "Bearer "+who.bearer)
	}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(p.server.URL, "http")+"/api/rpc2", header)
	if err != nil {
		p.t.Fatal(err)
	}
	defer conn.Close()
	_ = response.Body.Close()
	if err := conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}); err != nil {
		p.t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, answer, err := conn.ReadMessage()
	if err != nil {
		p.t.Fatal(err)
	}
	return string(answer)
}

// Whoever holds an agent token can report as that node. Reading one asks for the second
// factor, so the answers that describe nodes, which a session gets without one, must not
// contain it.
func TestAnswersAboutNodesCarryNoAgentToken(t *testing.T) {
	p := newNodeTokenPanel(t)
	one := map[string]any{"uuid": p.node.UUID}
	for name, who := range p.callers {
		get := func(target string) string {
			_, body := p.request(http.MethodGet, target, who.cookie, who.bearer, nil)
			return body
		}
		for answered, answer := range map[string]string{
			"GET /api/admin/client/list":  get("/api/admin/client/list"),
			"GET /api/admin/client/:uuid": get("/api/admin/client/" + p.node.UUID),
			"GET /api/nodes":              get("/api/nodes"),
			"admin:listClients":           p.post(who, "admin:listClients", nil),
			"admin:getClient":             p.post(who, "admin:getClient", one),
			"common:getNodes":             p.post(who, "common:getNodes", nil),
			"common:getNodes, one node":   p.post(who, "common:getNodes", one),
			"common:getNodes, WebSocket":  p.socket(who, "common:getNodes", nil),
			"public:getNodesInformation":  p.post(who, "public:getNodesInformation", nil),
			"admin:exportConfig":          p.post(who, "admin:exportConfig", nil),
			"admin:exportConfigText":      p.post(who, "admin:exportConfigText", nil),
		} {
			if strings.Contains(answer, p.node.Token) {
				t.Errorf("%s gives the agent token to the %s", answered, name)
			}
			// An administrator is refused none of these.
			if strings.HasPrefix(name, "admin") && !strings.Contains(answer, p.node.Name) {
				t.Errorf("%s does not describe the node to the %s, so it was not checked: %.200s", answered, name, answer)
			}
		}
	}
}

func TestReadingAnAgentTokenAsksForASecondFactor(t *testing.T) {
	p := newNodeTokenPanel(t)
	valid, wrong := factorCodes(t, p.factor)
	const (
		required, invalid = "2FA code is required", "Invalid 2FA code"
		adminRoute        = "This route requires an administrator session"
		// Over RPC the reason is data as well, so a page need not match the text.
		requiredData = required + `","data":{"second_factor":"required"}`
		invalidData  = invalid + `","data":{"second_factor":"invalid"}`
	)
	audited := func(id string) (n int64) {
		t.Helper()
		if err := p.db.Model(&models.Log{}).Where("uuid = ? AND message = ?", id, "read client token:"+p.node.UUID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, read := range []struct {
		who, code string
		rpc, rest string // what refuses the read; empty where nothing does
	}{
		{"admin with 2FA", "", requiredData, required},
		{"admin with 2FA", wrong, invalidData, invalid},
		{"admin with 2FA", valid, "", ""},
		{"admin without 2FA", "", "", ""},
		{"operator with 2FA", "", requiredData, adminRoute},
		{"operator with 2FA", wrong, invalidData, adminRoute},
		{"operator with 2FA", valid, "", adminRoute},
		{"viewer without 2FA", "", "Permission denied", adminRoute},
		{"key for nodes:read", "", "API key lacks the scope", "API key scope does not allow this route"},
		{"key for agents:token:read", "", "", ""},
	} {
		who, params := p.callers[read.who], map[string]any{"uuid": p.node.UUID}
		target := "/api/admin/client/" + p.node.UUID + "/token"
		if read.code != "" {
			params["2fa_code"] = read.code
			target += "?2fa_code=" + read.code
		}
		before, reads := audited(who.id), int64(0)
		check := func(transport, answer, refusal string) {
			t.Helper()
			if strings.Contains(answer, p.node.Token) != (refusal == "") || !strings.Contains(answer, refusal) {
				t.Errorf("%s, code %q, %s: got %s, want refusal %q", read.who, read.code, transport, answer, refusal)
			}
			if refusal == "" {
				reads++
			}
		}
		check("RPC", p.post(who, "admin:getClientToken", params), read.rpc)
		check("WebSocket", p.socket(who, "admin:getClientToken", params), read.rpc)
		_, answer := p.request(http.MethodGet, target, who.cookie, who.bearer, nil)
		check("REST", answer, read.rest)
		if n := audited(who.id) - before; n != reads {
			t.Errorf("%s, code %q: %d audit rows for %d reads", read.who, read.code, n, reads)
		}
	}
}
