package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

const (
	secretTries      = 10 // that every address has at a shared secret
	secretBurst      = 60
	testShareKey     = "test-only-share-key"
	testDiscoveryKey = "test-only-discovery-key"
)

// newVisitorAddress returns an address that no other test had. The limits outlive a test.
func newVisitorAddress() string { return netip.AddrFrom16(uuid.New()).String() }

// newSharedPanel is a private panel with a share link and an auto-discovery key.
func newSharedPanel(t *testing.T) *nodeTokenPanel {
	t.Helper()
	t.Setenv("NEKOMARI_MCP", "1")
	p := newNodeTokenPanel(t)
	set := func(private bool, share string, expires int64, discovery string) {
		if err := config.SetMany(map[string]any{
			config.PrivateSiteKey: private, config.AutoDiscoveryKeyKey: discovery,
			"tempory_share_token": share, "tempory_share_token_expire_at": expires,
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(true, testShareKey, time.Now().Add(time.Hour).Unix(), testDiscoveryKey)
	previousDSN, _ := config.GetAs[string](metricstore.MetricDBDSNKey)
	if err := config.Set(metricstore.MetricDBDSNKey, filepath.Join(t.TempDir(), "metrics.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = metricstore.CloseStoreContext(context.Background())
		_ = config.Set(metricstore.MetricDBDSNKey, previousDSN)
		set(false, "", 0, "")
		var nodes []models.Client
		p.db.Where("name LIKE ?", "Auto-shared-panel-%").Find(&nodes)
		for _, node := range nodes {
			_ = clients.DeleteClient(node.UUID)
		}
	})
	// The public settings and the CSV download need it.
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *nodeTokenPanel) from(address, method, target string, header http.Header, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	req.RemoteAddr = net.JoinHostPort(address, "34567")
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

// secretAnswer says how a request with a shared secret was answered: "passed", "refused", or
// "throttled" if it says for how long. Any other answer comes back as it is.
func secretAnswer(status int, header http.Header, body string) string {
	seconds, _ := strconv.Atoi(header.Get("Retry-After"))
	switch {
	case status == http.StatusOK:
		return "passed"
	case (status == http.StatusUnauthorized || status == http.StatusForbidden) && seconds == 0:
		return "refused"
	case status == http.StatusTooManyRequests && seconds >= 1 && seconds <= 90:
		return "throttled"
	}
	return fmt.Sprintf("%d %v %s", status, header, body)
}

// secretWay is one way to send a shared secret.
type secretWay struct {
	name string
	send func(secret string) string
}

// shareWays are the ways to the nodes of a private panel with the key of the share link.
func (p *nodeTokenPanel) shareWays(address string) []secretWay {
	withKey := func(key string) http.Header { return http.Header{"Cookie": {"temp_key=" + key}} }
	nodes := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "public:getNodesInformation"}
	rest := func(method, target string, body any) secretWay {
		return secretWay{method + " " + target, func(key string) string {
			w := p.from(address, method, target, withKey(key), body)
			return secretAnswer(w.Code, w.Header(), w.Body.String())
		}}
	}
	socket := func(target string, ask any) secretWay {
		return secretWay{"WebSocket " + target, func(key string) string {
			conn, answer := p.dialFrom(address, target, withKey(key))
			if conn == nil {
				return answer
			}
			defer conn.Close()
			return askSocket(conn, ask)
		}}
	}
	return []secretWay{
		rest(http.MethodGet, "/api/nodes", nil),
		// The middleware leaves this one to the dispatcher.
		rest(http.MethodGet, "/api/recent/"+p.node.UUID, nil),
		rest(http.MethodPost, "/api/rpc2", nodes),
		rest(http.MethodGet, "/api/records/load.csv?uuid="+p.node.UUID+"&load_type=cpu&hours=1", nil),
		socket("/api/rpc2", nodes),
		socket("/api/clients", "get"),
		{"MCP", func(key string) string {
			w := p.from(address, http.MethodPost, "/mcp", withKey(key), map[string]any{
				"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "rpc_call", "arguments": nodes},
			})
			switch answer := mcpAnswer(w.Body.Bytes()); answer {
			case "Private site enabled, please login first":
				return "refused"
			case "Too many invalid share link keys. Try again later.":
				return "throttled"
			default:
				return answer
			}
		}},
	}
}

// dialFrom opens a WebSocket for a visitor at address, or says how that was refused.
func (p *nodeTokenPanel) dialFrom(address, target string, header http.Header) (*websocket.Conn, string) {
	header.Set("Origin", p.server.URL)
	header.Set("X-Forwarded-For", address)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(p.server.URL, "http")+target, header)
	switch {
	case err == nil:
		return conn, ""
	case response == nil:
		return nil, err.Error()
	}
	return nil, secretAnswer(response.StatusCode, response.Header, err.Error())
}

// askSocket sends one message, a string as it is, and says how it was answered.
func askSocket(conn *websocket.Conn, message any) string {
	raw, _ := json.Marshal(message)
	if text, ok := message.(string); ok {
		raw = []byte(text)
	}
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
		return err.Error()
	}
	var answer struct {
		Error *struct {
			Code int
			Data struct {
				RetryAfter int `json:"retry_after"`
			}
		}
	}
	if err := conn.ReadJSON(&answer); err != nil {
		return err.Error()
	}
	switch {
	case answer.Error == nil:
		return "passed"
	case answer.Error.Code == rpc.PermissionDenied && answer.Error.Data.RetryAfter == 0:
		return "refused"
	case answer.Error.Code == rpc.ResourceExhausted && answer.Error.Data.RetryAfter >= 1:
		return "throttled"
	}
	return fmt.Sprintf("%+v", *answer.Error)
}

// secretsTogether sends the secrets at the same moment, over all ways in turn, and counts the
// answers. The settings are read again for them, and that is held back until all of them are
// here: a limit that counts after the check has let everything in by then.
func (p *nodeTokenPanel) secretsTogether(ways []secretWay, secrets []string) map[string]int {
	p.t.Helper()
	const name = "test:held-settings"
	queries := p.db.Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "configs" {
			time.Sleep(100 * time.Millisecond)
		}
	}); err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = queries.Remove(name) }()
	dbcache.InvalidateAll()

	answers := make([]string, len(secrets))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, secret := range secrets {
		wg.Go(func() {
			<-start
			answers[i] = ways[i%len(ways)].send(secret)
		})
	}
	close(start)
	wg.Wait()
	counts := map[string]int{}
	for i, answer := range answers {
		counts[answer]++
		if answer != "passed" && answer != "refused" && answer != "throttled" {
			p.t.Errorf("%s answered %s", ways[i%len(ways)].name, answer)
		}
	}
	return counts
}

func repeated(secret string, n int) (secrets []string) {
	for range n {
		secrets = append(secrets, secret)
	}
	return secrets
}

func differentSecrets(n int) (secrets []string) {
	for i := range n {
		secrets = append(secrets, "wrong-secret-"+strconv.Itoa(i))
	}
	return secrets
}

// Whichever way a wrong share link key comes in, it takes one of the same ten tries.
func TestShareKeyLimitHoldsForEveryWayIn(t *testing.T) {
	p := newSharedPanel(t)
	var address string
	var ways []secretWay
	// All settings are read under one lock. Now and then the first request has read its own before
	// the others get to the limit, and then one that counts after the check would hold as well.
	for range 3 {
		address = newVisitorAddress()
		ways = p.shareWays(address)
		if counts := p.secretsTogether(ways, differentSecrets(secretBurst)); counts["refused"] != secretTries || counts["throttled"] != secretBurst-secretTries {
			t.Fatalf("%d wrong keys at once were answered with %v, want %d checked", secretBurst, counts, secretTries)
		}
	}

	// Now the right key has to wait as well, whichever way it comes in.
	for _, way := range ways {
		if got := way.send(testShareKey); got != "throttled" {
			t.Errorf("%s answered the right key with %s when the tries were used up", way.name, got)
		}
	}
	if w := p.from(address, http.MethodGet, "/?temp_key="+testShareKey, nil, nil); secretAnswer(w.Code, w.Header(), "") != "throttled" || w.Header().Get("Set-Cookie") != "" {
		t.Errorf("the link itself was answered with %d %v when the tries were used up", w.Code, w.Header())
	}
	// The login page has to work all the same, but learns nothing about the key.
	looksPublic := func(address string) bool {
		t.Helper()
		w := p.from(address, http.MethodGet, "/api/public", http.Header{"Cookie": {"temp_key=" + testShareKey}}, nil)
		var answer struct {
			Data struct {
				PrivateSite *bool `json:"private_site"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != http.StatusOK || answer.Data.PrivateSite == nil {
			t.Fatalf("/api/public = %d %s", w.Code, w.Body)
		}
		return !*answer.Data.PrivateSite
	}
	if looksPublic(address) {
		t.Error("the public settings tell that the key is right when the tries are used up")
	}

	elsewhere := newVisitorAddress()
	for _, way := range p.shareWays(elsewhere) {
		if got := way.send(testShareKey); got != "passed" {
			t.Errorf("%s answered the right key from another address with %s", way.name, got)
		}
	}
	if !looksPublic(elsewhere) {
		t.Error("the public settings do not tell a viewer that the site is open")
	}
}

// Everybody in an office opens the link, while a browser there still sends the key of the last
// one with every request.
func TestShareViewersAreNotKeptOut(t *testing.T) {
	p := newSharedPanel(t)
	ways := p.shareWays(newVisitorAddress())
	counts := p.secretsTogether(ways, append(repeated("the-key-of-last-week", secretBurst), repeated(testShareKey, secretBurst)...))
	// The old one gets some more plain refusals if this takes long.
	if counts["passed"] != secretBurst || counts["refused"] < secretTries || counts["refused"] > 2*secretTries {
		t.Fatalf("%d requests with the right key and %d with an old one were answered with %v", secretBurst, secretBurst, counts)
	}
	for _, way := range ways {
		if got := way.send(testShareKey); got != "passed" {
			t.Errorf("%s answered the right key with %s", way.name, got)
		}
	}
}

// Whoever has signed in needs no share link, so an old key in that browser is not looked at.
func TestSignedInCallersSpendNoShareTries(t *testing.T) {
	p := newSharedPanel(t)
	address := newVisitorAddress()
	for _, key := range differentSecrets(2 * secretTries) {
		header := http.Header{"Cookie": {"session_token=" + p.token + "; temp_key=" + key}}
		for _, target := range []string{"/api/nodes", "/api/public"} {
			if w := p.from(address, http.MethodGet, target, header, nil); w.Code != http.StatusOK {
				t.Fatalf("%s = %d %s", target, w.Code, w.Body)
			}
		}
	}
	visitor := p.shareWays(address)[0]
	for i, key := range differentSecrets(secretTries) {
		if got := visitor.send(key); got != "refused" {
			t.Fatalf("guess %d of a visitor at the same address was answered with %s", i+1, got)
		}
	}
	if got := visitor.send(testShareKey); got != "throttled" {
		t.Fatalf("the right key was answered with %s when the tries were used up", got)
	}
}

// A connection that is older than the setting asks for the key with its next message.
func TestOpenSocketNeedsAShareKeyOnceTheSiteIsPrivate(t *testing.T) {
	p := newSharedPanel(t)
	if err := config.Set(config.PrivateSiteKey, false); err != nil {
		t.Fatal(err)
	}
	address := newVisitorAddress()
	nodes := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "public:getNodesInformation"}
	dial := func(key string) *websocket.Conn {
		conn, refusal := p.dialFrom(address, "/api/rpc2", http.Header{"Cookie": {"temp_key=" + key}})
		if conn == nil {
			t.Fatal(refusal)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	guest, stranger := dial(testShareKey), dial("wrong-secret")
	want := func(conn *websocket.Conn, want string, messages int) {
		t.Helper()
		for i := range messages {
			if got := askSocket(conn, nodes); got != want {
				t.Fatalf("message %d: %s, want %s", i+1, got, want)
			}
		}
	}
	want(guest, "passed", 2)
	want(stranger, "passed", 2*secretTries)

	if err := config.Set(config.PrivateSiteKey, true); err != nil {
		t.Fatal(err)
	}
	want(guest, "passed", 2)
	want(stranger, "refused", secretTries)
	want(stranger, "throttled", 1)
	// Others at the address use up its tries. The guest was let in before.
	for i := range secretTries - 1 {
		if got := p.shareWays(address)[0].send("another-wrong-secret-" + strconv.Itoa(i)); got != "refused" {
			t.Fatalf("guess %d: %s", i+1, got)
		}
	}
	if got := p.shareWays(address)[0].send(testShareKey); got != "throttled" {
		t.Fatalf("the tries are not used up: %s", got)
	}
	want(guest, "passed", 2*secretTries)
	if err := config.Set("tempory_share_token", "the-next-key"); err != nil {
		t.Fatal(err)
	}
	want(guest, "refused", 2*secretTries)
}

func (p *nodeTokenPanel) registerWay(address string) secretWay {
	return secretWay{"auto-discovery", func(key string) string {
		w := p.from(address, http.MethodPost, "/api/clients/register?name=shared-panel-"+uuid.NewString(), http.Header{"Authorization": {"Bearer " + key}}, nil)
		return secretAnswer(w.Code, w.Header(), w.Body.String())
	}}
}

func TestAutoDiscoveryLimitOnThePanel(t *testing.T) {
	p := newSharedPanel(t)
	guesser, fleet := []secretWay{p.registerWay(newVisitorAddress())}, []secretWay{p.registerWay(newVisitorAddress())}
	if counts := p.secretsTogether(guesser, differentSecrets(secretBurst)); counts["refused"] != secretTries || counts["throttled"] != secretBurst-secretTries {
		t.Fatalf("%d wrong keys at once were answered with %v, want %d checked", secretBurst, counts, secretTries)
	}
	if got := guesser[0].send(testDiscoveryKey); got != "throttled" {
		t.Fatalf("the right key was answered with %s when the tries were used up", got)
	}
	if counts := p.secretsTogether(fleet, repeated(testDiscoveryKey, secretBurst)); counts["passed"] != secretBurst {
		t.Fatalf("%d agents that registered at once were answered with %v", secretBurst, counts)
	}
}

// Whoever has used up the tries at one secret can still use the others: a node with an old key
// keeps nobody from signing in, and a mistyped password ends no share link.
func TestLimitsDoNotShareTheirTries(t *testing.T) {
	p := newSharedPanel(t)
	valid, wrong := factorCodes(t, p.factor)
	who := p.callers["admin with 2FA"]
	type limited struct {
		name  string
		tries int
		wrong func(i int) string
		right func() string
	}
	limits := func(address string) []limited {
		secret := func(way secretWay, right string) limited {
			return limited{way.name, secretTries, func(i int) string { return way.send("wrong-secret-" + strconv.Itoa(i)) }, func() string { return way.send(right) }}
		}
		login := func(username, password string) string {
			w := p.from(address, http.MethodPost, "/api/login", nil, map[string]string{"username": username, "password": password})
			return secretAnswer(w.Code, w.Header(), w.Body.String())
		}
		operation := func(code string) string {
			w := p.from(address, http.MethodGet, "/api/admin/client/"+p.node.UUID+"/token", http.Header{"Cookie": {"session_token=" + who.cookie}, "X-2fa-Code": {code}}, nil)
			switch answer := restAnswer(w.Code, w.Header(), w.Body.Bytes()); answer {
			case "invalid":
				return "refused"
			default:
				return answer
			}
		}
		return []limited{
			secret(p.shareWays(address)[0], testShareKey),
			secret(p.registerWay(address), testDiscoveryKey),
			// An account has fewer tries than an address, so every guess is for another one.
			{"login", 10, func(i int) string { return login("nobody-"+strconv.Itoa(i)+"-"+address, "wrong") }, func() string { return login(p.admin.Username, "test-only-password") }},
			// This one counts by account. It is the last, because the account outlives the address.
			{"sensitive operation", sensitiveTries, func(int) string { return operation(wrong) }, func() string { return operation(valid) }},
		}
	}
	for used := range limits("") {
		all := limits(newVisitorAddress())
		for i := range all[used].tries {
			if got := all[used].wrong(i); got != "refused" {
				t.Fatalf("%s: guess %d was answered with %s", all[used].name, i+1, got)
			}
		}
		for i, other := range all {
			want := "passed"
			if i == used {
				want = "throttled"
			}
			if got := other.right(); got != want {
				t.Errorf("the tries at the %s are used up: %s answered %s, want %s", all[used].name, other.name, got, want)
			}
		}
	}
}
