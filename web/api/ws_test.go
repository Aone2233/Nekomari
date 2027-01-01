package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// clientsServer serves /api/clients the way the router does, with one public and
// one hidden node that have both reported.
type clientsServer struct {
	url            string
	db             *gorm.DB
	public, hidden string
	lookups        atomic.Int64 // sessions looked up, by the handshake or a message
}

func newClientsServer(t testing.TB) *clientsServer {
	t.Helper()
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:web_api_ws_origin_test?mode=memory&cache=shared"
	s := &clientsServer{db: dbcore.GetDBInstance()}

	lookUp := getSessionPrincipal
	getSessionPrincipal = func(token string) (accounts.SessionPrincipal, error) {
		s.lookups.Add(1)
		return lookUp(token)
	}
	t.Cleanup(func() { getSessionPrincipal = lookUp })

	s.public, s.hidden = s.addNode(t, false), s.addNode(t, true)
	// The last administrator can be neither demoted nor deleted.
	s.signIn(t, models.UserRoleAdmin)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	var handlers sync.WaitGroup
	router.Use(func(c *gin.Context) {
		handlers.Add(1)
		defer handlers.Done()
		c.Next()
	}, IdentityMiddleware(), PrivateSiteMiddleware())
	router.GET("/api/clients", GetClients)
	server := httptest.NewServer(router)
	t.Cleanup(func() {
		server.Close()
		handlers.Wait() // Close does not wait for hijacked connections.
	})
	s.url = server.URL
	return s
}

func (s *clientsServer) addNode(t testing.TB, hidden bool) string {
	t.Helper()
	id := uuid.NewString()
	if err := s.db.Create(&models.Client{UUID: id, Name: id, Token: "agent-token-" + id, Hidden: hidden}).Error; err != nil {
		t.Fatal(err)
	}
	agent_runtime.RecordReport(v2.Report{UUID: id})
	t.Cleanup(func() {
		agent_runtime.DeleteLatestReport(id)
		s.db.Where("uuid = ?", id).Delete(&models.Client{})
	})
	return id
}

func (s *clientsServer) signIn(t testing.TB, role string) (account, token string) {
	t.Helper()
	account = uuid.NewString()
	if err := s.db.Create(&models.User{UUID: account, Username: account, Passwd: "x", Role: role}).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.db.Where("uuid = ?", account).Delete(&models.Session{})
		s.db.Where("uuid = ?", account).Delete(&models.User{})
	})
	token, err := accounts.CreateSession(account, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	return account, token
}

func (s *clientsServer) addKey(t testing.TB, scope string) (models.APIKey, string) {
	t.Helper()
	key, token, err := apikeys.Create(t.Context(), s.db, "test", []string{scope}, nil, 1, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Delete(&models.APIKey{}, "id = ?", key.ID) })
	return key, token
}

type clientsSocket struct{ *websocket.Conn }

func cookie(token string) http.Header { return http.Header{"Cookie": {"session_token=" + token}} }
func bearer(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

func (s *clientsServer) open(query string, header http.Header) (clientsSocket, error) {
	withOrigin := http.Header{"Origin": {s.url}}
	for name, values := range header {
		withOrigin[name] = values
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.url, "http")+"/api/clients"+query, withOrigin)
	return clientsSocket{conn}, err
}

func (s *clientsServer) dial(t testing.TB, header http.Header) clientsSocket {
	t.Helper()
	return s.dialQuery(t, "", header)
}

func (s *clientsServer) dialQuery(t testing.TB, query string, header http.Header) clientsSocket {
	t.Helper()
	socket, err := s.open(query, header)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	return socket
}

var errNoAnswer = errors.New("neither an answer nor the end of the connection")

// get asks for all nodes. The error means that the server ended the connection.
func (s clientsSocket) get() (map[string]json.RawMessage, error) { return s.ask("get") }

func (s clientsSocket) ask(request string) (map[string]json.RawMessage, error) {
	_ = s.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := s.WriteMessage(websocket.TextMessage, []byte(request)); err != nil {
		return nil, err
	}
	var answer struct {
		Data struct {
			Data map[string]json.RawMessage `json:"data"`
		} `json:"data"`
	}
	if err := s.ReadJSON(&answer); err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return nil, errNoAnswer
		}
		return nil, err
	}
	return answer.Data.Data, nil
}

// expect asks once and checks which of the two nodes the caller gets to see.
func (s *clientsServer) expect(t *testing.T, socket clientsSocket, wantHidden bool) {
	t.Helper()
	nodes, err := socket.get()
	if err != nil {
		t.Fatalf("the connection ended: %v", err)
	}
	if nodes[s.public] == nil {
		t.Fatal("the public node is missing")
	}
	if got := nodes[s.hidden] != nil; got != wantHidden {
		t.Fatalf("hidden node in the answer: %v, want %v", got, wantHidden)
	}
}

func expectEnd(t *testing.T, socket clientsSocket) {
	t.Helper()
	if nodes, err := socket.get(); err == nil {
		t.Fatalf("answered with %d nodes, want the connection to end", len(nodes))
	} else if errors.Is(err, errNoAnswer) {
		t.Fatal(err)
	}
}

// Each message used to look the session up, behind the lock that every signed-in
// request shares.
func TestClientsSocketLooksTheSessionUpOnce(t *testing.T) {
	s := newClientsServer(t)
	_, admin := s.signIn(t, models.UserRoleAdmin)
	const messages = 200

	for _, tc := range []struct {
		name       string
		header     http.Header
		wantHidden bool
		want       int64
	}{
		{"administrator", cookie(admin), true, 1},
		{"cookie without a session", cookie("no-such-session"), false, 1},
		{"visitor", nil, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := s.dial(t, tc.header)
			atHandshake := s.lookups.Load()
			for i := 0; i < messages; i++ {
				s.expect(t, socket, tc.wantHidden)
			}
			if got := s.lookups.Load() - atHandshake; got != tc.want {
				t.Fatalf("%d messages looked the session up %d times, want %d", messages, got, tc.want)
			}
		})
	}
}

func TestClientsSocketEndsWithTheAccess(t *testing.T) {
	s := newClientsServer(t)
	for name, end := range map[string]func(account, token string) error{
		"logout":                 func(_, token string) error { _, err := accounts.EndSession(token); return err },
		"all sessions revoked":   func(_, _ string) error { return accounts.DeleteAllSessions() },
		"second factor replaced": func(account, _ string) error { return accounts.DeleteOtherSessions(account, "kept") },
		"account deleted":        func(account, _ string) error { return accounts.DeleteAccountByUUID(account) },
		"password changed": func(account, _ string) error {
			password := "another-test-password"
			return accounts.UpdateUser(account, nil, &password, nil)
		},
		"demoted": func(account, _ string) error {
			_, err := accounts.SetUserRole(account, models.UserRoleViewer)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			account, token := s.signIn(t, models.UserRoleAdmin)
			socket := s.dial(t, cookie(token))
			s.expect(t, socket, true)
			s.expect(t, socket, true)
			if err := end(account, token); err != nil {
				t.Fatal(err)
			}
			expectEnd(t, socket)
		})
	}

	t.Run("session expired", func(t *testing.T) {
		account, _ := s.signIn(t, models.UserRoleAdmin)
		token, expires := uuid.NewString(), time.Now().Add(2*time.Second)
		if err := s.db.Create(&models.Session{UUID: account, Session: token, Expires: expires}).Error; err != nil {
			t.Fatal(err)
		}
		socket := s.dial(t, cookie(token))
		s.expect(t, socket, true)
		time.Sleep(time.Until(expires) + 50*time.Millisecond)
		expectEnd(t, socket)
	})
}

// A role can change without ending the session: a promotion does, and so does a
// write through the SQL console.
func TestClientsSocketFollowsTheRole(t *testing.T) {
	s := newClientsServer(t)
	account, token := s.signIn(t, models.UserRoleAdmin)
	socket := s.dial(t, cookie(token))
	for _, role := range []string{models.UserRoleAdmin, models.UserRoleViewer, models.UserRoleAdmin, models.UserRoleOperator} {
		if err := s.db.Model(&models.User{}).Where("uuid = ?", account).Update("role", role).Error; err != nil {
			t.Fatal(err)
		}
		s.expect(t, socket, role == models.UserRoleAdmin)
	}
}

func TestClientsSocketShowsHiddenNodesOnlyToThoseWhoMayReadThem(t *testing.T) {
	s := newClientsServer(t)
	signedIn := func(role string) http.Header {
		_, token := s.signIn(t, role)
		return cookie(token)
	}
	withKey := func(scope string) http.Header {
		_, token := s.addKey(t, scope)
		return bearer(token)
	}
	for name, tc := range map[string]struct {
		header     http.Header
		wantHidden bool
	}{
		"visitor":                  {nil, false},
		"cookie without a session": {cookie("no-such-session"), false},
		"viewer":                   {signedIn(models.UserRoleViewer), false},
		"operator":                 {signedIn(models.UserRoleOperator), false},
		"administrator":            {signedIn(models.UserRoleAdmin), true},
		"key with nodes:read":      {withKey(rpc.ScopeNodesRead), true},
		"key without nodes:read":   {withKey(rpc.ScopeLogsRead), false},
		"agent":                    {bearer("agent-token-" + s.hidden), false},
	} {
		t.Run(name, func(t *testing.T) {
			socket := s.dial(t, tc.header)
			s.expect(t, socket, tc.wantHidden) // identified
			s.expect(t, socket, tc.wantHidden) // remembered, where that is allowed
		})
	}
}

// These do not come from the session cache and are read for every message.
func TestClientsSocketChecksKeysAndAgentTokensEveryTime(t *testing.T) {
	s := newClientsServer(t)

	t.Run("key", func(t *testing.T) {
		key, token := s.addKey(t, rpc.ScopeNodesRead)
		socket := s.dial(t, bearer(token))
		s.expect(t, socket, true)
		key.Scopes = []string{rpc.ScopeLogsRead}
		if err := s.db.Save(&key).Error; err != nil {
			t.Fatal(err)
		}
		s.expect(t, socket, false)
		if err := apikeys.Revoke(t.Context(), s.db, key.ID); err != nil {
			t.Fatal(err)
		}
		expectEnd(t, socket)
	})

	t.Run("agent", func(t *testing.T) {
		node := s.addNode(t, false)
		sockets := []clientsSocket{
			s.dial(t, bearer("agent-token-"+node)),
			// A cookie that names no session is looked up first and must not hide the token.
			s.dialQuery(t, "?token=agent-token-"+node, cookie("no-such-session")),
		}
		for _, socket := range sockets {
			s.expect(t, socket, false)
		}
		if err := s.db.Model(&models.Client{}).Where("uuid = ?", node).Update("token", "rotated-"+node).Error; err != nil {
			t.Fatal(err)
		}
		for _, socket := range sockets {
			expectEnd(t, socket)
		}
	})
}

// Neither the setting nor a share link is part of who is asking, so remembering that
// must not skip them.
func TestClientsSocketEndsForVisitorsOnceTheSiteIsPrivate(t *testing.T) {
	const shareToken, shareExpiry = "tempory_share_token", "tempory_share_token_expire_at"
	s := newClientsServer(t)
	set := func(key string, value any) {
		t.Helper()
		if err := config.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		set(config.PrivateSiteKey, false)
		set(shareToken, "")
		set(shareExpiry, 0)
	})
	set(shareToken, "test-share")
	set(shareExpiry, time.Now().Add(time.Hour).Unix())

	_, token := s.signIn(t, models.UserRoleAdmin)
	admin, visitor, stale := s.dial(t, cookie(token)), s.dial(t, nil), s.dial(t, cookie("no-such-session"))
	guest := s.dial(t, cookie("no-such-session; temp_key=test-share"))
	s.expect(t, admin, true)
	for _, socket := range []clientsSocket{visitor, stale, guest} {
		s.expect(t, socket, false)
	}

	set(config.PrivateSiteKey, true)
	s.expect(t, admin, true)
	s.expect(t, guest, false)
	expectEnd(t, visitor)
	expectEnd(t, stale)

	set(shareToken, "")
	s.expect(t, admin, true)
	expectEnd(t, guest)
}

// Many connections of one session, some of them hanging up and coming back, while
// another account keeps changing and the session loses its access. A message sent
// after the loss was final must not be answered as before.
func TestClientsSocketsLoseAccessTogether(t *testing.T) {
	s := newClientsServer(t)
	bystander, _ := s.signIn(t, models.UserRoleViewer)

	for name, tc := range map[string]struct {
		end   func(account, token string) error
		stays bool // the connection goes on without the hidden node
	}{
		"logout": {end: func(_, token string) error { _, err := accounts.EndSession(token); return err }},
		"demoted": {end: func(account, _ string) error {
			_, err := accounts.SetUserRole(account, models.UserRoleViewer)
			return err
		}},
		"role written": {stays: true, end: func(account, _ string) error {
			return s.db.Model(&models.User{}).Where("uuid = ?", account).Update("role", models.UserRoleViewer).Error
		}},
	} {
		t.Run(name, func(t *testing.T) {
			account, token := s.signIn(t, models.UserRoleAdmin)
			var ending, lost atomic.Bool
			var answered atomic.Int64

			var sockets sync.WaitGroup
			for i := 0; i < 8; i++ {
				socket, hangsUp := s.dial(t, cookie(token)), i%2 == 1
				sockets.Add(1)
				go func() {
					defer sockets.Done()
					defer func() { _ = socket.Close() }()
					for asked, afterwards := 1, 0; afterwards < 5; asked++ {
						wasLost := lost.Load()
						nodes, err := socket.get()
						if err != nil {
							if errors.Is(err, errNoAnswer) || !ending.Load() || tc.stays {
								t.Errorf("the connection ended: %v", err)
							}
							return
						}
						if wasLost {
							if nodes[s.hidden] != nil {
								t.Error("the hidden node was sent after the access was gone")
								return
							}
							// One that came back too late is an ordinary visitor.
							if !tc.stays && !hangsUp {
								t.Error("answered after the session was gone")
								return
							}
							afterwards++
							continue
						}
						answered.Add(1)
						if hangsUp && asked%10 == 0 {
							_ = socket.Close()
							if socket, err = s.open("", cookie(token)); err != nil {
								t.Errorf("reconnect: %v", err)
								return
							}
						}
					}
				}()
			}

			stop := make(chan struct{})
			var others sync.WaitGroup
			others.Add(2)
			visitor := s.dial(t, nil)
			go func() {
				defer others.Done()
				for {
					select {
					case <-stop:
						return
					default:
						if nodes, err := visitor.get(); err != nil || nodes[s.hidden] != nil {
							t.Errorf("visitor: hidden node %v, error %v", nodes[s.hidden] != nil, err)
							return
						}
					}
				}
			}()
			go func() {
				defer others.Done()
				for {
					select {
					case <-stop:
						return
					case <-time.After(time.Millisecond):
						// This empties the session cache, so that lookups query again.
						if err := s.db.Model(&models.User{}).Where("uuid = ?", bystander).
							Update("updated_at", time.Now().UTC()).Error; err != nil {
							t.Error(err)
							return
						}
					}
				}
			}()

			const enough = 200 // some of the connections have come back by then
			for deadline := time.Now().Add(20 * time.Second); answered.Load() < enough && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
			ending.Store(true)
			if err := tc.end(account, token); err != nil {
				t.Error(err)
			}
			lost.Store(true)
			sockets.Wait()
			close(stop)
			others.Wait()
			if got := answered.Load(); got < enough {
				t.Errorf("only %d messages were answered before the change, so this test proves little", got)
			}
		})
	}
}

// What one message pays to know who is asking: identify is what it did each time
// before, current is what it does now while nothing has changed.
func BenchmarkClientsSocketIdentity(b *testing.B) {
	s := newClientsServer(b)
	_, token := s.signIn(b, models.UserRoleAdmin)
	newContext := func() *gin.Context {
		return newAuthTestContext(http.MethodGet, "/api/clients", map[string]string{"Cookie": "session_token=" + token})
	}
	b.Run("identify", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			c := newContext()
			for pb.Next() {
				if principal, _ := identifyPrincipal(c); !principal.CanReadPrivateNodes() {
					b.Error("not an administrator")
					return
				}
			}
		})
	})
	b.Run("current", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			c := newContext()
			_, session := identifyPrincipal(c)
			for pb.Next() {
				if !session.Current() {
					_, session = identifyPrincipal(c)
				}
			}
		})
	})
}
