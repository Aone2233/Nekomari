package public

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// newAddress returns an address that no test had before: the limit of share link keys outlives
// a test.
func newAddress() string { return "[" + netip.AddrFrom16(uuid.New()).String() + "]:34567" }

func openLink(router *gin.Engine, address, key string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/?temp_key="+key, nil)
	request.RemoteAddr = address
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// linkAnswer says how a link was answered: with the page and the cookie, with the page alone, or
// not at all because the address has to wait.
func linkAnswer(t *testing.T, w *httptest.ResponseRecorder, key string) string {
	t.Helper()
	var cookie *http.Cookie
	for _, set := range w.Result().Cookies() {
		if set.Name == "temp_key" {
			cookie = set
		}
	}
	page := w.Code == http.StatusOK && strings.HasPrefix(w.Header().Get("Content-Type"), "text/html")
	seconds, _ := strconv.Atoi(w.Header().Get("Retry-After"))
	switch {
	case page && cookie != nil && cookie.Value == key && cookie.MaxAge > 3500 && cookie.MaxAge <= 3600:
		return "opened"
	case page && cookie == nil && seconds == 0:
		return "page"
	case w.Code == http.StatusTooManyRequests && cookie == nil && seconds >= 1 && seconds <= 60 && w.Header().Get("Cache-Control") == "no-store":
		return "wait"
	}
	t.Errorf("a link was answered with %d %v", w.Code, w.Header())
	return ""
}

func TestShareLinkLimitsWrongKeys(t *testing.T) {
	const tries, burst, right = 10, 60, "test-share-key"
	// The audit log is in the main database. newRouter puts the settings into one of their own.
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:web_public_share_link?mode=memory&cache=shared"
	dbcore.GetDBInstance()
	router := newRouter(t)
	settings, err := config.Database().DB()
	if err != nil {
		t.Fatal(err)
	}
	settings.SetMaxOpenConns(1) // every connection would open an empty database of its own
	if err := config.SetMany(map[string]any{
		config.PrivateSiteKey: true, "tempory_share_token": right, "tempory_share_token_expire_at": time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	address := newAddress()
	// The settings are read again for a burst, and that is held back until all of it is here: a
	// limit that counts after the check has let everything in by then.
	const name = "test:held-settings"
	queries := config.Database().Callback().Query()
	together := func(key func(i int) string) map[string]int {
		if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
			if tx.Statement.Table == "configs" {
				time.Sleep(100 * time.Millisecond)
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = queries.Remove(name) }()
		dbcache.InvalidateAll()

		answers := make([]*httptest.ResponseRecorder, burst)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range answers {
			wg.Go(func() {
				<-start
				answers[i] = openLink(router, address, key(i))
			})
		}
		close(start)
		wg.Wait()
		counts := map[string]int{}
		for i, w := range answers {
			counts[linkAnswer(t, w, key(i))]++
		}
		return counts
	}

	if counts := together(func(int) string { return right }); counts["opened"] != burst {
		t.Fatalf("%d viewers who opened the link at once were answered with %v", burst, counts)
	}
	if counts := together(func(i int) string { return "wrong-key-" + strconv.Itoa(i) }); counts["page"] != tries || counts["wait"] != burst-tries {
		t.Fatalf("%d wrong keys at once were answered with %v, want %d checked", burst, counts, tries)
	}
	if got := linkAnswer(t, openLink(router, address, right), right); got != "wait" {
		t.Fatalf("the right key was answered with %q when the tries were used up", got)
	}
	if got := linkAnswer(t, openLink(router, newAddress(), right), right); got != "opened" {
		t.Fatalf("the right key from another address was answered with %q", got)
	}

	// Everybody may see the page of a public site, so nobody waits for it. The key is not
	// checked all the same.
	if err := config.Set(config.PrivateSiteKey, false); err != nil {
		t.Fatal(err)
	}
	if got := linkAnswer(t, openLink(router, address, right), right); got != "page" {
		t.Fatalf("the right key was answered with %q on a public site when the tries were used up", got)
	}
}
