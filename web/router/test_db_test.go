package router

import (
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/google/uuid"
)

// TestMain opens the in-memory database that all tests of the package share. A process opens its
// database only once, so without this the first test to need one would choose it for all. It also
// moves to a temporary directory: the panel keeps its files in ./data and unpacks its theme there.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "web-router-")
	if err == nil {
		err = os.Chdir(dir)
	}
	if err != nil {
		log.Fatal(err)
	}
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:web_router_test?mode=memory&cache=shared"
	dbcore.GetDBInstance()
	// A panel saves its settings when it starts. Otherwise the first test that signs in would save
	// one, and what a login writes would depend on the order of the tests.
	if _, err := config.GetManyAs[config.Settings](); err != nil {
		log.Fatal(err)
	}
	// Messages about a login or a node are sent in the background and would outlive their test.
	if err := config.SetMany(map[string]any{config.LoginNotificationKey: false, config.NotificationEnabledKey: false}); err != nil {
		log.Fatal(err)
	}

	code := m.Run()
	_ = dbcore.Close()
	_ = os.Chdir(filepath.Dir(dir)) // Windows keeps a directory that a process is in.
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// testAccount creates an account and removes it after the test, with its sessions and all audit
// lines since. Not every line names the account: some are about an API key or a visitor.
func testAccount(t *testing.T, role string) models.User {
	t.Helper()
	db := dbcore.GetDBInstance()
	var last uint
	if err := db.Model(&models.Log{}).Select("COALESCE(MAX(id), 0)").Scan(&last).Error; err != nil {
		t.Fatal(err)
	}
	user, err := accounts.CreateAccountWithRole(role+"-"+uuid.NewString(), "test-only-password", role)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, err := range []error{
			db.Delete(&models.User{}, "uuid = ?", user.UUID).Error,
			db.Delete(&models.Session{}, "uuid = ?", user.UUID).Error,
			db.Delete(&models.Log{}, "id > ?", last).Error,
		} {
			if err != nil {
				t.Errorf("remove what the test account left: %v", err)
			}
		}
	})
	return user
}
