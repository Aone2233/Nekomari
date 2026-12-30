package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// The tries at a code of a sensitive operation, for each account.
const sensitiveTries = 5

// sensitiveWay is one way to ask for a sensitive operation. send does so with a code, and
// returns how each operation was answered: "passed", or why it was refused. A refusal that
// does not look like the others of its transport comes back as it is.
type sensitiveWay struct {
	name string
	send func(code string) []string
}

func refusalReason(refusal api.Sensitive2FAError, throttled, refused bool) string {
	waits := refusal.RetryAfter >= 1 && refusal.RetryAfter <= 300
	switch refusal.Reason {
	case "throttled":
		if throttled && waits {
			return refusal.Reason
		}
	case "required", "invalid":
		if refused && refusal.RetryAfter == 0 {
			return refusal.Reason
		}
	}
	return ""
}

func restAnswer(status int, header http.Header, body []byte) string {
	if status < http.StatusBadRequest {
		return "passed"
	}
	var answer struct{ Data api.Sensitive2FAError }
	_ = json.Unmarshal(body, &answer)
	reason := refusalReason(answer.Data,
		status == http.StatusTooManyRequests && header.Get("Retry-After") == strconv.Itoa(answer.Data.RetryAfter),
		(status == http.StatusUnauthorized || status == http.StatusForbidden) && header.Get("Retry-After") == "")
	if reason == "" {
		return fmt.Sprintf("%d %s", status, body)
	}
	return reason
}

func rpcAnswer(body []byte) string {
	var answer struct {
		Error *struct {
			Code int
			Data api.Sensitive2FAError
		}
	}
	if err := json.Unmarshal(body, &answer); err == nil && answer.Error == nil {
		return "passed"
	}
	if answer.Error != nil {
		if reason := refusalReason(answer.Error.Data, answer.Error.Code == rpc.ResourceExhausted, answer.Error.Code == rpc.PermissionDenied); reason != "" {
			return reason
		}
	}
	return string(body)
}

func mcpAnswer(body []byte) string {
	var answer struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal(body, &answer); err != nil || len(answer.Result.Content) != 1 {
		return string(body)
	}
	text := answer.Result.Content[0].Text
	switch {
	case !answer.Result.IsError:
		return "passed"
	case text == "2FA code is required":
		return "required"
	case text == "Invalid 2FA code":
		return "invalid"
	case strings.HasPrefix(text, "Too many 2FA attempts. Try again in "):
		return "throttled"
	}
	return text
}

func (p *nodeTokenPanel) sendJSON(who nodeCaller, method, target, code string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if code != "" {
		req.Header.Set("X-2FA-Code", code)
	}
	req.AddCookie(&http.Cookie{Name: "session_token", Value: who.cookie})
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

func (p *nodeTokenPanel) dial(who nodeCaller, target, code string) (*websocket.Conn, *http.Response, error) {
	header := http.Header{"Origin": {p.server.URL}, "X-2fa-Code": {code}}
	header.Set("Cookie", (&http.Cookie{Name: "session_token", Value: who.cookie}).String())
	return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(p.server.URL, "http")+target, header)
}

func (p *nodeTokenPanel) rest(who nodeCaller, method, target string, body any) sensitiveWay {
	return sensitiveWay{method + " " + target, func(code string) []string {
		w := p.sendJSON(who, method, target, code, body)
		return []string{restAnswer(w.Code, w.Header(), w.Body.Bytes())}
	}}
}

// tokenReads are the ways to read an agent token, which a right code may do without harm.
func (p *nodeTokenPanel) tokenReads(who nodeCaller) []sensitiveWay {
	call := func(code string) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": 1, "method": "admin:getClientToken", "params": map[string]any{"uuid": p.node.UUID, "2fa_code": code}}
	}
	return []sensitiveWay{
		p.rest(who, http.MethodGet, "/api/admin/client/"+p.node.UUID+"/token", nil),
		{"JSON-RPC", func(code string) []string {
			return []string{rpcAnswer(p.sendJSON(who, http.MethodPost, "/api/rpc2", "", call(code)).Body.Bytes())}
		}},
		{"JSON-RPC batch", func(code string) []string {
			w := p.sendJSON(who, http.MethodPost, "/api/rpc2", "", []any{call(code), call(code)})
			var answers []json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &answers); err != nil || len(answers) != 2 {
				return []string{w.Body.String()}
			}
			return []string{rpcAnswer(answers[0]), rpcAnswer(answers[1])}
		}},
		{"JSON-RPC WebSocket", func(code string) []string {
			conn, _, err := p.dial(who, "/api/rpc2", "")
			if err != nil {
				return []string{err.Error()}
			}
			defer conn.Close()
			_ = conn.WriteJSON(call(code))
			_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
			_, answer, err := conn.ReadMessage()
			if err != nil {
				return []string{err.Error()}
			}
			return []string{rpcAnswer(answer)}
		}},
		{"MCP", func(code string) []string {
			return []string{mcpAnswer(p.sendJSON(who, http.MethodPost, "/mcp", "", map[string]any{
				"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "rpc_call", "arguments": call(code)},
			}).Body.Bytes())}
		}},
	}
}

// sensitiveWays are the ways to every kind of check: the middleware, the handlers that ask
// for a code themselves, and the dispatcher behind the REST bridge, JSON-RPC and MCP.
func (p *nodeTokenPanel) sensitiveWays(who nodeCaller) []sensitiveWay {
	return append(p.tokenReads(who),
		p.rest(who, http.MethodGet, "/api/admin/download/backup", nil),
		p.rest(who, http.MethodPost, "/api/admin/2fa/disable", nil),
		p.rest(who, http.MethodGet, "/api/admin/oauth2/bind", nil),
		p.rest(who, http.MethodPost, "/api/admin/oauth2/unbind", nil),
		p.rest(who, http.MethodPost, "/api/admin/task/exec", map[string]any{"command": "true", "clients": []string{p.node.UUID}}),
		p.rest(who, http.MethodPost, "/api/admin/update/user", map[string]any{"uuid": who.id, "password": "another-test-only-password"}),
		p.rest(who, http.MethodPost, "/api/admin/upload/init", map[string]any{"purpose": "backup", "size": 1}),
		p.rest(who, http.MethodPost, "/api/admin/api-keys", map[string]any{"name": "test", "scopes": []string{rpc.ScopeNodesRead}}),
		sensitiveWay{"terminal", func(code string) []string {
			conn, response, err := p.dial(who, "/api/admin/client/"+p.node.UUID+"/terminal", code)
			if err == nil {
				_ = conn.Close()
				return []string{"passed"}
			}
			if response == nil {
				return []string{err.Error()}
			}
			body, _ := io.ReadAll(response.Body)
			return []string{restAnswer(response.StatusCode, response.Header, body)}
		}},
	)
}

// sentTogether sends code n times at the same moment, over all ways in turn, and counts the
// answers.
func sentTogether(t *testing.T, n int, ways []sensitiveWay, code string) map[string]int {
	t.Helper()
	answers := make([][]string, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range answers {
		wg.Go(func() {
			<-start
			answers[i] = ways[i%len(ways)].send(code)
		})
	}
	close(start)
	wg.Wait()
	counts := map[string]int{}
	for i, operations := range answers {
		for _, answer := range operations {
			counts[answer]++
			if !slices.Contains([]string{"passed", "required", "invalid", "throttled"}, answer) {
				t.Errorf("%s answered %s", ways[i%len(ways)].name, answer)
			}
		}
	}
	return counts
}

// holdUserLookups holds every lookup of an account back for a moment. The code is checked
// after one, so a limiter that counts after the check has let the whole burst in by then.
func holdUserLookups(t *testing.T, db *gorm.DB) {
	t.Helper()
	const name = "test:held-user-lookup"
	queries := db.Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			time.Sleep(50 * time.Millisecond)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Remove(name) })
}

func (p *nodeTokenPanel) refusedCodes(who nodeCaller) (n int64) {
	p.t.Helper()
	if err := p.db.Model(&models.Log{}).Where("uuid = ? AND message LIKE ?", who.id, "% refused: %").Count(&n).Error; err != nil {
		p.t.Fatal(err)
	}
	return n
}

// Whichever way a wrong code comes in, it takes one of the same five tries.
func TestSensitive2FALimitHoldsForEveryWayIn(t *testing.T) {
	t.Setenv("NEKOMARI_MCP", "1")
	p := newNodeTokenPanel(t)
	who := p.callers["admin with 2FA"]
	ways := p.sensitiveWays(who)
	valid, wrong := factorCodes(t, p.factor)

	// A page asks without a code first to see whether it needs one. That is no try, so the
	// guesses after it find all five.
	if counts := sentTogether(t, 3*len(ways), ways, ""); len(counts) != 1 || counts["required"] == 0 {
		t.Fatalf("requests without a code were answered with %v", counts)
	}
	holdUserLookups(t, p.db)
	counts := sentTogether(t, 60, ways, wrong)
	if counts["invalid"] != sensitiveTries || counts["passed"] != 0 || counts["required"] != 0 {
		t.Fatalf("60 parallel requests with a wrong code were answered with %v, want %d checked", counts, sensitiveTries)
	}
	if n := p.refusedCodes(who); n != sensitiveTries {
		t.Fatalf("%d audit lines for %d wrong codes", n, sensitiveTries)
	}

	// Now every way tells the caller to wait, even with a right code, and none of them does
	// anything. Asking whether a code is needed is still answered.
	for _, way := range ways {
		for code, want := range map[string]string{valid: "throttled", "": "required"} {
			for _, answer := range way.send(code) {
				if answer != want {
					t.Errorf("%s with the code %q answered %s, want %s", way.name, code, answer, want)
				}
			}
		}
	}
	if n := p.refusedCodes(who); n != sensitiveTries {
		t.Fatalf("%d audit lines for %d wrong codes", n, sensitiveTries)
	}
}

// A page may send several requests at once with the code it was given. That is no reason to
// lock its user out, however many there are, and leaves all tries for later.
func TestRightCodesTogetherAreNoGuesses(t *testing.T) {
	t.Setenv("NEKOMARI_MCP", "1")
	p := newNodeTokenPanel(t)
	who := p.callers["admin with 2FA"]
	reads := p.tokenReads(who)
	valid, wrong := factorCodes(t, p.factor)

	holdUserLookups(t, p.db)
	const requests = 40
	if counts := sentTogether(t, requests, reads, valid); len(counts) != 1 || counts["passed"] < requests {
		t.Fatalf("%d parallel requests with a right code were answered with %v", requests, counts)
	}
	for i := range sensitiveTries + 1 {
		want := "invalid"
		if i == sensitiveTries {
			want = "throttled"
		}
		if got := reads[0].send(wrong)[0]; got != want {
			t.Fatalf("wrong code %d after the right ones: %s, want %s", i+1, got, want)
		}
	}
}

// Anybody can send wrong logins, and they must not stop the owner's work. Mistyped codes
// during that work must not stop the owner from signing in.
func TestSensitive2FALimitIsNotTheLoginLimit(t *testing.T) {
	p := newNodeTokenPanel(t)
	if err := accounts.Enable2Fa(p.admin.UUID, p.factor); err != nil {
		t.Fatal(err)
	}
	valid, wrong := factorCodes(t, p.factor)
	// Both limiters outlive a test. The accounts are new, and so are the addresses.
	login := func(user models.User, password string) func() string {
		address := net.JoinHostPort(netip.AddrFrom16(uuid.New()).String(), "34567")
		return func() string {
			body, _ := json.Marshal(map[string]string{"username": user.Username, "password": password, "2fa_code": valid})
			req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
			req.RemoteAddr = address
			w := httptest.NewRecorder()
			p.router.ServeHTTP(w, req)
			return strconv.Itoa(w.Code)
		}
	}
	operation := func(user models.User, session, code string) func() string {
		read := p.tokenReads(nodeCaller{cookie: session, id: user.UUID})[0]
		return func() string { return read.send(code)[0] }
	}
	expect := func(what string, times int, do func() string, want string) {
		t.Helper()
		for i := range times {
			if got := do(); got != want {
				t.Fatalf("%s, number %d: %s, want %s", what, i+1, got, want)
			}
		}
	}

	expect("wrong code", sensitiveTries, operation(p.other, p.others, wrong), "invalid")
	expect("right code when the tries are used up", 1, operation(p.other, p.others, valid), "throttled")
	expect("right login then", 1, login(p.other, "test-only-password"), "200")
	expect("wrong login then", 5, login(p.other, "wrong"), "401")
	expect("login over its own limit", 1, login(p.other, "test-only-password"), "429")

	expect("wrong login", 5, login(p.admin, "wrong"), "401")
	expect("right login over the limit", 1, login(p.admin, "test-only-password"), "429")
	expect("right code then", 1, operation(p.admin, p.token, valid), "passed")
	expect("wrong code then", sensitiveTries, operation(p.admin, p.token, wrong), "invalid")
	expect("right code over its own limit", 1, operation(p.admin, p.token, valid), "throttled")
}
