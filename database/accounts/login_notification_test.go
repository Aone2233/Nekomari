package accounts

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/utils/geoip"
	"github.com/Aone2233/nekomari/utils/messageSender"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const operatorChannel = "plugin:test:operator"

// operator is a notification method that keeps what it is told. Addresses are looked up with it as
// well, so that it knows how often that happens.
type operator struct {
	geoip.EmptyProvider
	told    []models.EventMessage
	lookups int
}

func (o *operator) Send(_ context.Context, notification messageSender.Notification, _ map[string]any) error {
	o.told = append(o.told, notification.Event)
	return nil
}

func (o *operator) GetGeoInfo(ip net.IP) (*geoip.GeoInfo, error) {
	o.lookups++
	return o.EmptyProvider.GetGeoInfo(ip)
}

// emptySettings gives a test a panel without any settings, and puts the old ones back after it.
func emptySettings(t *testing.T) {
	t.Helper()
	db := dbcore.GetDBInstance()
	var previous []config.ConfigItem
	if err := db.Find(&previous).Error; err != nil {
		t.Fatal(err)
	}
	empty := func() {
		if err := db.Where("1 = 1").Delete(&config.ConfigItem{}).Error; err != nil {
			t.Fatal(err)
		}
	}
	empty()
	t.Cleanup(func() {
		empty()
		if len(previous) > 0 {
			if err := db.Create(&previous).Error; err != nil {
				t.Error(err)
			}
		}
	})
}

// failSettingsReads makes the next reads of settings fail, as a locked database does.
func failSettingsReads(t *testing.T, left int) {
	t.Helper()
	const name = "accounts:settings-fault"
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "configs" && left > 0 {
			left--
			_ = tx.AddError(errors.New("database is locked"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = queries.Remove(name)
		if left > 0 {
			t.Errorf("%d settings fewer were read than expected, so this test proves nothing", left)
		}
	})
}

// A panel saves the default of every setting when it starts. A login that finds no setting has to go
// by the same default, because it saves what it falls back to: that used to be the opposite, which
// turned the messages about logins off for good.
func TestLoginGoesByThePanelsDefaultForItsMessage(t *testing.T) {
	emptySettings(t)
	panel, err := config.GetManyAs[config.Settings]()
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		settings   map[string]any
		unreadable bool
		reported   bool
		saved      bool // what the setting is after the login
	}{
		"on":             {settings: map[string]any{config.LoginNotificationKey: true}, reported: true, saved: true},
		"off":            {settings: map[string]any{config.LoginNotificationKey: false}},
		"missing":        {reported: panel.LoginNotification, saved: panel.LoginNotification},
		"cannot be read": {settings: map[string]any{config.LoginNotificationKey: false}, unreadable: true, reported: panel.LoginNotification},
		"no method":      {settings: map[string]any{config.LoginNotificationKey: true, config.NotificationMethodKey: "none"}, saved: true},
	} {
		t.Run(name, func(t *testing.T) {
			emptySettings(t)
			settings := map[string]any{config.NotificationEnabledKey: true, config.NotificationMethodKey: operatorChannel}
			for key, value := range tc.settings {
				settings[key] = value
			}
			if err := config.SetMany(settings); err != nil {
				t.Fatal(err)
			}
			account, listener, provider := uuid.NewString(), new(operator), geoip.CurrentProvider
			if err := messageSender.RegisterNotificationChannel("operator", operatorChannel, models.Configuration{}, listener); err != nil {
				t.Fatal(err)
			}
			geoip.CurrentProvider = listener
			t.Cleanup(func() {
				geoip.CurrentProvider = provider
				messageSender.UnregisterNotificationChannel("operator", listener)
				db := dbcore.GetDBInstance()
				db.Where("uuid = ?", account).Delete(&models.Session{})
				db.Where("message LIKE ?", "%Login").Delete(&models.Log{})
			})
			if tc.unreadable {
				failSettingsReads(t, 2) // whether to send a message, and through what
			}

			synctest.Test(t, func(t *testing.T) {
				if _, err := CreateSession(account, 3600, "test", "203.0.113.5", "password"); err != nil {
					t.Fatal(err)
				}
				synctest.Wait() // The message is sent in the background.
			})
			want := 0
			if tc.reported {
				want = 1
			}
			// The address is only looked up for the message.
			if len(listener.told) != want || listener.lookups != want {
				t.Errorf("%d messages and %d address lookups, want %d of each", len(listener.told), listener.lookups, want)
			}
			if saved, err := config.GetAs[bool](config.LoginNotificationKey); err != nil || saved != tc.saved {
				t.Errorf("the setting is %v (%v) after the login, want %v", saved, err, tc.saved)
			}
		})
	}
}
