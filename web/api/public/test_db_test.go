package public

import (
	"log"
	"os"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
)

func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:web_api_public_test?mode=memory&cache=shared"

	db := dbcore.GetDBInstance()
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	// A panel saves its settings when it starts. Otherwise the first test that signs in would save
	// one, and what a login writes would depend on the order of the tests.
	if _, err := config.GetManyAs[config.Settings](); err != nil {
		log.Fatal(err)
	}
	// The message about a login is sent in the background and would outlive its test.
	if err := config.Set(config.LoginNotificationKey, false); err != nil {
		log.Fatal(err)
	}

	code := m.Run()
	_ = dbcore.Close()
	os.Exit(code)
}

// Tests using the production entry points must not inherit other tests' buckets.
// These tests are deliberately serial because the entry points share this state.
//
// An attempt that a handler forgets to end would keep its token forever, so there must be
// none left when the test is over.
func isolateLoginLimiter(t *testing.T) {
	t.Helper()
	previous := defaultLoginLimiter
	defaultLoginLimiter = newLoginLimiter()
	t.Cleanup(func() {
		if _, held := defaultLoginLimiter.Stats(); held != 0 {
			t.Errorf("attempts under way still hold %d tokens", held)
		}
		defaultLoginLimiter = previous
	})
}
