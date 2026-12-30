package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	discoveryKey   = "test-only-discovery-key"
	discoveryTries = 10 // that every address has
	discoveryBurst = 60
	fleetAddress   = "203.0.113.60"
)

// discoveryPanel is a panel with an auto-discovery key and a limit of its own.
type discoveryPanel struct {
	*testing.T
	db      *gorm.DB
	router  *gin.Engine
	guesses int
}

func newDiscoveryPanel(t *testing.T) *discoveryPanel {
	t.Helper()
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:auto_discovery?mode=memory&cache=shared"
	p := &discoveryPanel{T: t, db: dbcore.GetDBInstance()}
	if config.Database() != p.db {
		config.SetDb(p.db)
	}
	previous := autoDiscoveryLimit
	autoDiscoveryLimit = attempts.NewSharedSecret()
	t.Cleanup(func() {
		autoDiscoveryLimit = previous
		_ = config.Set(config.AutoDiscoveryKeyKey, "")
		p.db.Where("ip = ?", fleetAddress).Delete(&models.Log{})
		var nodes []models.Client
		p.db.Where("name LIKE ?", "Auto-discovery-test-%").Find(&nodes)
		for _, node := range nodes {
			_ = clients.DeleteClient(node.UUID)
		}
	})
	p.setKey(discoveryKey)
	gin.SetMode(gin.TestMode)
	p.router = gin.New()
	p.router.POST("/api/clients/register", RegisterClient)
	return p
}

func (p *discoveryPanel) setKey(key string) {
	p.Helper()
	if err := config.Set(config.AutoDiscoveryKeyKey, key); err != nil {
		p.Fatal(err)
	}
}

func (p *discoveryPanel) send(address, authorization, name string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/clients/register?name=discovery-test-"+name, nil)
	req.RemoteAddr = address + ":34567"
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

func (p *discoveryPanel) want(status int, key string) *httptest.ResponseRecorder {
	p.Helper()
	w := p.send(fleetAddress, "Bearer "+key, "one")
	if w.Code != status {
		p.Fatalf("key %q was answered with %d %s, want %d", key, w.Code, w.Body, status)
	}
	return w
}

// wantTries uses up the tries that are left and fails unless there are n. Every guess is a new
// one, because repeating one costs nothing.
func (p *discoveryPanel) wantTries(n int) {
	p.Helper()
	for range n {
		p.guesses++
		p.want(http.StatusForbidden, "another-wrong-key-"+strconv.Itoa(p.guesses))
	}
	p.want(http.StatusTooManyRequests, discoveryKey)
}

// together registers an agent with each of the keys at the same moment. The key in the
// settings is read again for them, and that is held back until all of them are here: a limit
// that counts after the check has let everybody in by then.
func (p *discoveryPanel) together(keys []string) (statuses map[int]int, answers []*httptest.ResponseRecorder) {
	p.Helper()
	const name = "test:held-settings"
	queries := p.db.Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "configs" {
			time.Sleep(100 * time.Millisecond)
		}
	}); err != nil {
		p.Fatal(err)
	}
	defer func() { _ = queries.Remove(name) }()
	dbcache.InvalidateAll()

	answers = make([]*httptest.ResponseRecorder, len(keys))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, key := range keys {
		wg.Go(func() {
			<-start
			answers[i] = p.send(fleetAddress, "Bearer "+key, strconv.Itoa(i))
		})
	}
	close(start)
	wg.Wait()
	statuses = map[int]int{}
	for _, w := range answers {
		statuses[w.Code]++
	}
	return statuses, answers
}

// nodes counts the nodes that this test has created.
func (p *discoveryPanel) nodes() (n int64) {
	p.Helper()
	if err := p.db.Model(&models.Client{}).Where("name LIKE ?", "Auto-discovery-test-%").Count(&n).Error; err != nil {
		p.Fatal(err)
	}
	return n
}

func (p *discoveryPanel) auditLines() map[string]int {
	p.Helper()
	var rows []models.Log
	if err := p.db.Where("ip = ?", fleetAddress).Find(&rows).Error; err != nil {
		p.Fatal(err)
	}
	lines := map[string]int{}
	for _, row := range rows {
		lines[row.MsgType+": "+row.Message]++
	}
	return lines
}

func wrongKeys(n int) (keys []string) {
	for i := range n {
		keys = append(keys, fmt.Sprintf("test-only-wrong-key-%d", i))
	}
	return keys
}

func TestAutoDiscoveryBurstComparesNoMoreThanTheLimit(t *testing.T) {
	p := newDiscoveryPanel(t)
	statuses, answers := p.together(wrongKeys(discoveryBurst))
	if statuses[http.StatusForbidden] != discoveryTries || statuses[http.StatusTooManyRequests] != discoveryBurst-discoveryTries {
		t.Fatalf("%d wrong keys at once were answered with %v, want %d of them checked", discoveryBurst, statuses, discoveryTries)
	}
	for _, w := range answers {
		seconds, _ := strconv.Atoi(w.Header().Get("Retry-After"))
		if waits := w.Code == http.StatusTooManyRequests; waits != (seconds >= 1 && seconds <= 60) {
			t.Fatalf("%d with Retry-After %q", w.Code, w.Header().Get("Retry-After"))
		}
	}

	// The right key has to wait as well, but only at this address.
	p.want(http.StatusTooManyRequests, discoveryKey)
	if n := p.nodes(); n != 0 {
		t.Fatalf("%d nodes were created without the key", n)
	}
	if w := p.send("203.0.113.61", "Bearer "+discoveryKey, "elsewhere"); w.Code != http.StatusOK {
		t.Fatalf("the right key from another address was answered with %d %s", w.Code, w.Body)
	}

	lines := p.auditLines()
	if len(lines) != 2 || lines["warn: auto-discovery refused: invalid key"] != discoveryTries-1 || lines["warn: auto-discovery refused: too many invalid keys"] != 1 {
		t.Fatalf("audit lines = %v, want one for each key that was checked", lines)
	}
}

// A fleet that is installed at once comes from one address, and one of its agents may have been
// given a wrong key.
func TestAutoDiscoveryRegistersAFleetTogether(t *testing.T) {
	p := newDiscoveryPanel(t)
	const wrongOnes = discoveryTries - 1
	keys := wrongKeys(wrongOnes)
	for range discoveryBurst {
		keys = append(keys, discoveryKey)
	}
	statuses, answers := p.together(keys)
	if statuses[http.StatusOK] != discoveryBurst || statuses[http.StatusForbidden] != wrongOnes {
		t.Fatalf("%d agents with the key and %d without were answered with %v", discoveryBurst, wrongOnes, statuses)
	}
	tokens := map[string]bool{}
	for _, w := range answers[wrongOnes:] {
		var answer struct {
			Data struct{ UUID, Token string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || answer.Data.UUID == "" || answer.Data.Token == "" {
			t.Fatalf("answer %s: %v", w.Body, err)
		}
		tokens[answer.Data.UUID+" "+answer.Data.Token] = true
	}
	if n := p.nodes(); len(tokens) != discoveryBurst || n != discoveryBurst {
		t.Fatalf("%d agents got %d different nodes, and there are %d", discoveryBurst, len(tokens), n)
	}
	p.wantTries(1)
}

// An agent that was installed with an old key exits, and its service starts it again. That must
// not keep the others at its address out, nor fill the log.
func TestAutoDiscoveryAgentWithAnOldKeyHarmsNobody(t *testing.T) {
	p := newDiscoveryPanel(t)
	old := make([]string, discoveryBurst)
	for i := range old {
		old[i] = "test-only-old-key"
	}
	for range 3 {
		if statuses, _ := p.together(old); statuses[http.StatusOK] != 0 || statuses[http.StatusForbidden] > discoveryTries+1 {
			t.Fatalf("the same wrong key %d times was answered with %v", discoveryBurst, statuses)
		}
		p.want(http.StatusOK, discoveryKey)
	}
	if lines := p.auditLines(); len(lines) != 1 || lines["warn: auto-discovery refused: invalid key"] != 1 {
		t.Fatalf("audit lines = %v, want one", lines)
	}
	p.wantTries(discoveryTries - 1)
}

// Without a usable key in the settings nobody registers. The answers, and what they cost, are
// those for a wrong key.
func TestAutoDiscoveryIsClosedWithoutAKey(t *testing.T) {
	for name, tc := range map[string]struct{ setting, sent string }{
		"no key":        {"", "Bearer "},
		"key too short": {"elevenchars", "Bearer elevenchars"},
		"other scheme":  {discoveryKey, discoveryKey},
	} {
		t.Run(name, func(t *testing.T) {
			p := newDiscoveryPanel(t)
			p.setKey(tc.setting)
			for range 2 {
				if w := p.send(fleetAddress, tc.sent, "closed"); w.Code != http.StatusForbidden {
					t.Fatalf("%q was answered with %d %s", tc.sent, w.Code, w.Body)
				}
			}
			for range 2 * discoveryTries {
				if w := p.send(fleetAddress, "", "closed"); w.Code != http.StatusForbidden {
					t.Fatalf("a request without a key was answered with %d %s", w.Code, w.Body)
				}
			}
			p.wantTries(discoveryTries - 1)
			if n := p.nodes(); n != 0 {
				t.Fatalf("%d nodes were created", n)
			}
		})
	}
}

// One read of the settings that fails must neither let anybody in nor cost a try, and the key
// must still be there afterwards.
func TestAutoDiscoverySettingsFaultIsNoTry(t *testing.T) {
	p := newDiscoveryPanel(t)
	func() {
		const name = "test:settings-fault"
		queries := p.db.Callback().Query()
		if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
			if tx.Statement.Table == "configs" {
				_ = tx.AddError(errors.New("database is locked"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = queries.Remove(name) }()
		dbcache.InvalidateAll()
		for _, key := range append(wrongKeys(2*discoveryTries), discoveryKey, "") {
			p.want(http.StatusInternalServerError, key)
		}
	}()
	if n := p.nodes(); n != 0 {
		t.Fatalf("%d nodes were created", n)
	}
	p.want(http.StatusOK, discoveryKey)
	p.wantTries(discoveryTries)
}

// The clock is a fake one, so this is the limit as it is configured.
func TestAutoDiscoveryTriesComeBack(t *testing.T) {
	outside := newDiscoveryPanel(t)
	synctest.Test(t, func(t *testing.T) {
		p := &discoveryPanel{T: t, db: outside.db, router: outside.router}
		p.wantTries(discoveryTries)
		if got := p.want(http.StatusTooManyRequests, discoveryKey).Header().Get("Retry-After"); got != "60" {
			t.Fatalf("Retry-After = %q, want 60", got)
		}
		time.Sleep(59*time.Second + 500*time.Millisecond)
		if got := p.want(http.StatusTooManyRequests, discoveryKey).Header().Get("Retry-After"); got != "1" {
			t.Fatalf("half a second early Retry-After = %q, want 1", got)
		}
		time.Sleep(time.Second)
		p.want(http.StatusOK, discoveryKey)
		p.wantTries(1)
	})
}
