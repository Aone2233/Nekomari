package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	shareTestKey = "test-share-key"
	shareTries   = 10 // that every address has
)

// setShareLink makes the site private, with a share link that is valid for an hour.
func setShareLink(t *testing.T) {
	t.Helper()
	initWSOriginTestConfig(t)
	set := func(private bool, key string, expires int64) {
		if err := config.SetMany(map[string]any{
			config.PrivateSiteKey: private, "tempory_share_token": key, "tempory_share_token_expire_at": expires,
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(true, shareTestKey, time.Now().Add(time.Hour).Unix())
	t.Cleanup(func() { set(false, "", 0) })
}

// newVisitorAddress returns an address that no test had before: the limit outlives a test.
func newVisitorAddress() string { return netip.AddrFrom16(uuid.New()).String() }

// siteVisitor asks a private site for its nodes.
type siteVisitor struct {
	*testing.T
	router  *gin.Engine
	address string
	guesses int
}

func newSiteVisitor(t *testing.T) *siteVisitor {
	t.Helper()
	setShareLink(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(PrivateSiteMiddleware())
	router.GET("/api/nodes", func(c *gin.Context) { c.Status(http.StatusOK) })
	return &siteVisitor{T: t, router: router, address: newVisitorAddress()}
}

func (v *siteVisitor) want(status int, key string) *httptest.ResponseRecorder {
	v.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/nodes", nil)
	req.RemoteAddr = "[" + v.address + "]:34567"
	if key != "" {
		req.AddCookie(&http.Cookie{Name: "temp_key", Value: key})
	}
	w := httptest.NewRecorder()
	v.router.ServeHTTP(w, req)
	if w.Code != status {
		v.Fatalf("key %q was answered with %d %s, want %d", key, w.Code, w.Body, status)
	}
	if waits := w.Header().Get("Retry-After") != ""; waits != (status == http.StatusTooManyRequests) {
		v.Fatalf("%d with Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	return w
}

// useUpTries sends as many wrong keys as the address may try.
func (v *siteVisitor) useUpTries() {
	v.Helper()
	for range shareTries {
		v.guesses++
		v.want(http.StatusUnauthorized, "wrong-share-key-"+strconv.Itoa(v.guesses))
	}
}

func TestPrivateSiteLimitsWrongShareKeys(t *testing.T) {
	v := newSiteVisitor(t)
	v.want(http.StatusOK, shareTestKey)
	v.useUpTries()
	for _, key := range []string{shareTestKey, "one-more-wrong-key"} {
		w := v.want(http.StatusTooManyRequests, key)
		if seconds, _ := strconv.Atoi(w.Header().Get("Retry-After")); seconds < 1 || seconds > 60 {
			t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
		}
	}
	// Whoever has no key is asked to sign in, as before.
	v.want(http.StatusUnauthorized, "")
	v.address = newVisitorAddress()
	v.want(http.StatusOK, shareTestKey)
}

// An old key in a cookie comes with every request, also when everybody may see the site.
func TestPublicSiteDoesNotLookAtShareKeys(t *testing.T) {
	v := newSiteVisitor(t)
	if err := config.Set(config.PrivateSiteKey, false); err != nil {
		t.Fatal(err)
	}
	for i := range 2 * shareTries {
		v.want(http.StatusOK, "old-share-key-"+strconv.Itoa(i))
	}
	if err := config.Set(config.PrivateSiteKey, true); err != nil {
		t.Fatal(err)
	}
	v.useUpTries()
	v.want(http.StatusTooManyRequests, shareTestKey)
}

// While the settings cannot be read, nobody is let in, and nobody's try is used up. Above all
// the site must still be private afterwards.
func TestPrivateSiteStaysPrivateThroughASettingsFault(t *testing.T) {
	v := newSiteVisitor(t)
	const name = "test:share-settings-fault"
	queries := dbcore.GetDBInstance().Callback().Query()
	reads, failing := 0, 0 // the read that fails, counted from 1
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != "configs" {
			return
		}
		if reads++; reads == failing {
			_ = tx.AddError(errors.New("database is locked"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Remove(name) })
	for read := 1; read <= 3; read++ {
		for _, key := range []string{shareTestKey, "wrong-share-key"} {
			reads, failing = 0, read
			dbcache.InvalidateAll()
			v.want(http.StatusInternalServerError, key)
		}
		failing = 0
		dbcache.InvalidateAll()
		v.want(http.StatusUnauthorized, "")
		v.want(http.StatusOK, shareTestKey)
	}
	v.useUpTries()
	v.want(http.StatusTooManyRequests, shareTestKey)
}

// shareVisitors are visitors at one address who open /api/clients with a share link key.
type shareVisitors struct {
	*clientsServer
	address string
}

func (v shareVisitors) header(key string) http.Header {
	header := cookie("no-such-session; temp_key=" + key)
	header.Set("X-Forwarded-For", v.address)
	return header
}

// enter opens a connection and checks that it shows the public node.
func (v shareVisitors) enter(t *testing.T, key string) clientsSocket {
	t.Helper()
	socket := v.dial(t, v.header(key))
	v.expect(t, socket, false)
	return socket
}

func (v shareVisitors) wantRefusal(t *testing.T, key string) {
	t.Helper()
	if socket, err := v.open("", v.header(key)); err == nil {
		_ = socket.Close() // The server waits for it.
		t.Fatalf("key %q opened a connection", key)
	}
}

// A visitor who came in with the link stays, whatever others at the same address send, until
// the link ends.
func TestClientsSocketOutlivesTheGuessesOfOthers(t *testing.T) {
	v := shareVisitors{newClientsServer(t), newVisitorAddress()}
	setShareLink(t)
	guest := v.enter(t, shareTestKey)
	for i := range shareTries {
		v.wantRefusal(t, "wrong-share-key-"+strconv.Itoa(i))
	}
	v.wantRefusal(t, shareTestKey) // The tries of the address are used up.
	for range 2 * shareTries {
		v.expect(t, guest, false)
	}
	if err := config.Set("tempory_share_token", "another-share-key"); err != nil {
		t.Fatal(err)
	}
	expectEnd(t, guest)
}

// Connections that are older than the setting need the key with their next message, and a wrong
// one costs a try there too.
func TestClientsSocketNeedsAShareKeyOnceTheSiteIsPrivate(t *testing.T) {
	v := shareVisitors{newClientsServer(t), newVisitorAddress()}
	setShareLink(t)
	if err := config.Set(config.PrivateSiteKey, false); err != nil {
		t.Fatal(err)
	}
	guest := v.enter(t, shareTestKey)
	var strangers []clientsSocket
	for i := range shareTries {
		strangers = append(strangers, v.enter(t, "wrong-share-key-"+strconv.Itoa(i)))
	}
	if err := config.Set(config.PrivateSiteKey, true); err != nil {
		t.Fatal(err)
	}
	v.expect(t, guest, false)
	for _, stranger := range strangers {
		expectEnd(t, stranger)
	}
	v.wantRefusal(t, shareTestKey) // The tries of the address are used up.
	v.expect(t, guest, false)
}
