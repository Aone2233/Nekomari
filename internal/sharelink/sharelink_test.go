package sharelink

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"gorm.io/gorm"
)

const (
	tries   = 10 // that every address has
	burst   = 60
	current = "current-key"
	visitor = "203.0.113.50"
)

func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:sharelink_test?mode=memory&cache=shared"
	if sqlDB, err := dbcore.GetDBInstance().DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	code := m.Run()
	_ = dbcore.Close()
	os.Exit(code)
}

// startLink starts a link with the current key that is valid for an hour, and a limit of its
// own.
func startLink(t *testing.T) {
	t.Helper()
	previous := limit
	limit = attempts.NewSharedSecret()
	t.Cleanup(func() {
		limit = previous
		dbcore.GetDBInstance().Where("ip = ?", visitor).Delete(&models.Log{})
	})
	setLink(t, current, time.Now().Add(time.Hour))
}

func setLink(t *testing.T, key string, expires time.Time) {
	t.Helper()
	if err := config.SetMany(map[string]any{keySetting: key, expirySetting: expires.Unix()}); err != nil {
		t.Fatal(err)
	}
}

// answer says what became of a key.
func answer(expires time.Time, err error) string {
	var refused *RefusedError
	switch {
	case err == nil && !expires.IsZero():
		return "opened"
	case !expires.IsZero():
		return fmt.Sprintf("refused with an expiry: %v", err)
	case !errors.As(err, &refused):
		return fmt.Sprintf("error: %v", err)
	case refused.RetryAfter > 0:
		return "throttled"
	}
	return "refused"
}

func want(t *testing.T, want, key string) {
	t.Helper()
	if got := answer(Check(visitor, key)); got != want {
		t.Fatalf("key %q: %s, want %s", key, got, want)
	}
}

// wantTries uses up the tries that are left and fails unless there are n.
func wantTries(t *testing.T, n int) {
	t.Helper()
	for i := range n + 1 {
		want := "refused"
		if i == n {
			want = "throttled"
		}
		if got := answer(Check(visitor, fmt.Sprintf("another-guess-%d", i))); got != want {
			t.Fatalf("guess %d: %s, want %s: there must be %d tries left", i+1, got, want, n)
		}
	}
}

func auditLines(t *testing.T) (lines []string) {
	t.Helper()
	var rows []models.Log
	if err := dbcore.GetDBInstance().Where("ip = ?", visitor).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		lines = append(lines, row.MsgType+": "+row.Message)
	}
	return lines
}

// together checks keys that arrive at the same moment. The settings are read again for them,
// and that is held back until all of them are here: a limit that counts after the check has let
// everything in by then.
func together(t *testing.T, keys []string) map[string]int {
	t.Helper()
	const name = "test:held-settings"
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "configs" {
			time.Sleep(100 * time.Millisecond)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = queries.Remove(name) }()
	dbcache.InvalidateAll()

	answers := make([]string, len(keys))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, key := range keys {
		wg.Go(func() {
			<-start
			answers[i] = answer(Check(visitor, key))
		})
	}
	close(start)
	wg.Wait()
	counts := map[string]int{}
	for _, answer := range answers {
		counts[answer]++
	}
	return counts
}

func guesses(n int) (keys []string) {
	for i := range n {
		keys = append(keys, fmt.Sprintf("guess-%d", i))
	}
	return keys
}

// The caller is told no more than that the key does not open the site, and it costs a try in
// every case. Otherwise the limit would tell whether there is a link.
func TestCheckOpensOnlyTheCurrentLink(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	for name, tc := range map[string]struct {
		key     string
		expires time.Time
		send    string
	}{
		"wrong key":    {current, soon, "wrong-key"},
		"longer key":   {current, soon, current + "x"},
		"shorter key":  {current, soon, current[:4]},
		"expired link": {current, time.Now().Add(-2 * time.Second), current},
		"no expiry":    {current, time.Unix(0, 0), current},
		"no link":      {"", soon, current},
	} {
		t.Run(name, func(t *testing.T) {
			startLink(t)
			if expires, err := Check(visitor, current); err != nil || expires.Unix() != soon.Unix() && time.Until(expires) > time.Hour {
				t.Fatalf("the right key: %v, %v", expires, err)
			}
			setLink(t, tc.key, tc.expires)
			want(t, "refused", tc.send)
			want(t, "refused", "")
			wantTries(t, tries-1)
			want(t, "throttled", tc.send)
			// Without a key there is nothing to check, and nothing to wait for.
			want(t, "refused", "")
		})
	}
}

func TestCheckBurstComparesNoMoreThanTheLimit(t *testing.T) {
	startLink(t)
	if counts := together(t, guesses(burst)); counts["refused"] != tries || counts["throttled"] != burst-tries {
		t.Fatalf("%d wrong keys at once were answered with %v, want %d refused and the others throttled", burst, counts, tries)
	}
	want(t, "throttled", current)
	if lines := auditLines(t); len(lines) != 1 || lines[0] != "warn: share link refused: too many invalid keys" {
		t.Fatalf("audit lines = %q, want one about the last try", lines)
	}
}

// Everybody who was given the link may open it at the same moment, from one office.
func TestCheckLetsAllViewersInTogether(t *testing.T) {
	startLink(t)
	const wrongOnes = tries - 1
	keys := guesses(wrongOnes)
	for range burst {
		keys = append(keys, current)
	}
	if counts := together(t, keys); counts["opened"] != burst || counts["refused"] != wrongOnes {
		t.Fatalf("%d right and %d wrong keys at once were answered with %v", burst, wrongOnes, counts)
	}
	wantTries(t, 1)
}

// A browser keeps the key of a link that has ended, and sends it with every request.
func TestCheckOldKeyInABrowserHarmsNobody(t *testing.T) {
	startLink(t)
	old := make([]string, burst)
	for i := range old {
		old[i] = "the-key-of-last-week"
	}
	for range 3 {
		together(t, old)
		want(t, "opened", current)
	}
	if lines := auditLines(t); len(lines) != 0 {
		t.Fatalf("audit lines = %q for an old key", lines)
	}
	wantTries(t, tries-1)
}

// failSettings makes every read of a setting fail until the test is over.
func failSettings(t *testing.T, key string) error {
	t.Helper()
	fault := errors.New("database is locked")
	name := "test:settings-fault-" + key
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if where, ok := tx.Statement.Clauses["WHERE"]; ok && fmt.Sprint(where.Expression) == fmt.Sprintf("{[{key = ? [%s] false}]}", key) {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	dbcache.InvalidateAll()
	t.Cleanup(func() {
		_ = queries.Remove(name)
		dbcache.InvalidateAll()
	})
	return fault
}

func TestSettingsFaultRefusesWithoutATry(t *testing.T) {
	for _, setting := range []string{keySetting, expirySetting} {
		t.Run(setting, func(t *testing.T) {
			startLink(t)
			t.Run("fault", func(t *testing.T) {
				fault := failSettings(t, setting)
				for _, key := range append(guesses(2*tries), current) {
					if expires, err := Check(visitor, key); !errors.Is(err, fault) || !expires.IsZero() {
						t.Fatalf("key %q: %v, %v, want %v", key, expires, err, fault)
					}
				}
				if err := Recheck(current); !errors.Is(err, fault) {
					t.Fatalf("recheck: %v, want %v", err, fault)
				}
			})
			// The link is still there afterwards, and so are all tries.
			want(t, "opened", current)
			wantTries(t, tries)
		})
	}
}

// A connection asks again before every message. That is no guess: it takes no try, and goes on
// when others at its address have used them up. But it ends with the link.
func TestRecheckFollowsTheLink(t *testing.T) {
	startLink(t)
	wantTries(t, tries)
	if err := Recheck(current); err != nil {
		t.Fatalf("the current key: %v", err)
	}
	for name, change := range map[string]func(){
		"new key": func() { setLink(t, "next-key", time.Now().Add(time.Hour)) },
		"expired": func() { setLink(t, current, time.Now().Add(-2*time.Second)) },
		"removed": func() { setLink(t, "", time.Now().Add(time.Hour)) },
	} {
		change()
		var refused *RefusedError
		if err := Recheck(current); !errors.As(err, &refused) || refused.RetryAfter != 0 {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}
