package router

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/migration"
	"github.com/Aone2233/nekomari/web/recovery"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// The panel and its two temporary guides each mount a login for the same accounts. Guesses
// that arrive together, on any of them, share the five tries of the account.
func TestLoginLimitHoldsAcrossListeners(t *testing.T) {
	p := newSessionPanel(t)
	guide := func(register func(*gin.Engine)) http.Handler {
		router := gin.New()
		router.Use(api.IdentityMiddleware())
		register(router)
		return router
	}
	listeners := []struct {
		name string
		http.Handler
	}{
		{"panel", p.router},
		{"migration guide", guide(migration.NewStructureController().Register)},
		{"recovery guide", guide(recovery.NewController(nil, 0).Register)},
	}
	// The limiter outlives a test, so this one needs an address that no other run had.
	address := net.JoinHostPort(netip.AddrFrom16(uuid.New()).String(), "34567")
	login := func(listener http.Handler, password string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"`+p.admin.Username+`","password":"`+password+`"}`))
		req.RemoteAddr = address
		w := httptest.NewRecorder()
		listener.ServeHTTP(w, req)
		return w.Code
	}
	for _, listener := range listeners {
		if status := login(listener, "test-only-password"); status != http.StatusOK {
			t.Fatalf("%s: a right login was answered with %d", listener.name, status)
		}
	}

	statuses := make([]int, 60)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Go(func() {
			<-start
			statuses[i] = login(listeners[i%len(listeners)], "wrong")
		})
	}
	close(start)
	wg.Wait()
	checked := map[string]int{}
	total := 0
	for i, status := range statuses {
		name := listeners[i%len(listeners)].name
		switch status {
		case http.StatusUnauthorized:
			checked[name]++
			total++
		case http.StatusTooManyRequests:
		default:
			t.Fatalf("%s: a wrong login was answered with %d", name, status)
		}
	}
	if total != 5 {
		t.Fatalf("%d of %d parallel guesses were checked, want 5: %v", total, len(statuses), checked)
	}
}
