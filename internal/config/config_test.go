package config

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// openSettings gives the package an empty database. While *fault is set, its reads fail.
func openSettings(t *testing.T) (fault *error) {
	t.Helper()
	settings, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	previous := db
	SetDb(settings)
	t.Cleanup(func() { db = previous })
	fault = new(error)
	if err := settings.Callback().Query().Before("gorm:query").Register("test:fault", func(tx *gorm.DB) {
		if *fault != nil {
			_ = tx.AddError(*fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return fault
}

// One read that fails says nothing about the setting. It used to be taken for a setting that
// does not exist, and the default was saved over the value.
func TestGetAsKeepsASettingItCannotRead(t *testing.T) {
	fault := openSettings(t)
	const key = "an-auto-discovery-key"
	if err := SetMany(map[string]any{PrivateSiteKey: true, AutoDiscoveryKeyKey: key}); err != nil {
		t.Fatal(err)
	}

	*fault = errors.New("database is locked")
	if _, err := GetAs[bool](PrivateSiteKey, false); !errors.Is(err, *fault) {
		t.Errorf("private_site: error %v, want %v", err, *fault)
	}
	if _, err := GetAs[string](AutoDiscoveryKeyKey, ""); !errors.Is(err, *fault) {
		t.Errorf("auto_discovery_key: error %v, want %v", err, *fault)
	}
	// A caller that ignores the error goes on with the default, whatever type that has.
	if days, err := GetAs[int64]("test_days", 30); days != 30 || !errors.Is(err, *fault) {
		t.Errorf("test_days = %d, %v, want the default and %v", days, err, *fault)
	}

	*fault = nil
	if private, err := GetAs[bool](PrivateSiteKey, false); !private || err != nil {
		t.Errorf("private_site = %v, %v after a read that failed, want true", private, err)
	}
	if got, err := GetAs[string](AutoDiscoveryKeyKey, ""); got != key || err != nil {
		t.Errorf("auto_discovery_key = %q, %v after a read that failed, want %q", got, err, key)
	}
}

func TestGetAsSavesTheDefaultOfANewSetting(t *testing.T) {
	openSettings(t)
	if _, err := GetAs[int64]("test_days"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("without a default: %v, want %v", err, gorm.ErrRecordNotFound)
	}
	if days, err := GetAs[int64]("test_days", 30); days != 30 || err != nil {
		t.Fatalf("test_days = %d, %v, want the default", days, err)
	}
	if days, err := GetAs[int64]("test_days"); days != 30 || err != nil {
		t.Fatalf("test_days = %d, %v, want the default that was saved", days, err)
	}
	if _, err := GetAs[int64]("test_other", "thirty"); err == nil {
		t.Fatal("a default of another type was accepted")
	}
}
