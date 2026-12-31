package clients

import (
	"os"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
)

// TestMain opens the in-memory database that all tests of the package share. A process opens its
// database only once, so without this the first test to need one would choose it for all.
func TestMain(m *testing.M) {
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:database_clients_test?mode=memory&cache=shared"
	dbcore.GetDBInstance()

	code := m.Run()
	_ = dbcore.Close()
	os.Exit(code)
}
