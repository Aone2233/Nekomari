package accounts

import (
	"log"
	"os"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
)

func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:accounts_test?mode=memory&cache=shared"
	db := dbcore.GetDBInstance()
	dbcache.Watch(db)
	// Otherwise the first test that signs in would save this setting, and what a login writes would
	// depend on the order of the tests.
	if err := config.Set(config.LoginNotificationKey, false); err != nil {
		log.Fatal(err)
	}
	code := m.Run()
	_ = dbcore.Close()
	os.Exit(code)
}

func createTestAccount(t *testing.T, username string) string {
	t.Helper()
	user, err := CreateAccount(username, "test-only-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := DeleteAccountByUsername(username); err != nil {
			t.Error(err)
		}
	})
	return user.UUID
}
