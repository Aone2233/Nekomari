package messageSender

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
)

type scriptedChannel struct {
	answers []error // for the first calls; later ones succeed
	got     []Notification
}

func (c *scriptedChannel) Send(_ context.Context, notification Notification, _ map[string]any) error {
	c.got = append(c.got, notification)
	if len(c.got) > len(c.answers) {
		return nil
	}
	return c.answers[len(c.got)-1]
}

func testPluginDelivery(t *testing.T) {
	db := dbcore.GetDBInstance()
	if err := config.SetMany(map[string]any{config.NotificationEnabledKey: true, config.NotificationMethodKey: "plugin:test:scripted"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Client{UUID: "delivery-node", Name: "Node", Token: "agent-credential"}).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Delete(&models.Client{}, "uuid = ?", "delivery-node") })
	failure, late := errors.New("401 for key=secret"), fmt.Errorf("plugin %w", ErrChannelTimeout)
	for name, tt := range map[string]struct {
		answers  []error
		missing  bool
		attempts int
		audit    string
	}{
		"works":              {attempts: 1, audit: "info: Event message sent: Offline"},
		"works the 3rd time": {answers: []error{failure, failure}, attempts: 3, audit: "info: Event message sent: Offline"},
		"never works":        {answers: []error{failure, failure, failure, failure}, attempts: 3, audit: "error: Failed to send event message through plugin:test:scripted (attempt 3): plugin notification delivery failed,Offline"},
		// The message may have arrived, and a second one would be worse than none.
		"times out": {answers: []error{late}, attempts: 1, audit: "error: Failed to send event message through plugin:test:scripted (attempt 1): plugin notification delivery timed out,Offline"},
		"is gone":   {missing: true, audit: "error: Failed to send event message through plugin:test:scripted (attempt 1): configured plugin notification channel is unavailable,Offline"},
	} {
		if err := db.Where("1 = 1").Delete(&models.Log{}).Error; err != nil {
			t.Fatal(err)
		}
		channel := &scriptedChannel{answers: tt.answers}
		if !tt.missing {
			if err := RegisterNotificationChannel("scripted", "plugin:test:scripted", models.Configuration{Type: models.ThemeConfigurationManaged}, channel); err != nil {
				t.Fatal(err)
			}
		}
		err := SendNotification(models.EventMessage{Event: "Offline", Clients: []models.Client{{UUID: "delivery-node"}}})
		UnregisterNotificationChannel("scripted", channel)
		if (err == nil) != strings.HasPrefix(tt.audit, "info: ") {
			t.Errorf("%s: error %v", name, err)
		}
		if len(channel.got) != tt.attempts {
			t.Errorf("%s: %d attempts, want %d", name, len(channel.got), tt.attempts)
		}
		var rows []models.Log
		if err := db.Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].MsgType+": "+rows[0].Message != tt.audit {
			t.Errorf("%s: audit rows %+v, want %q", name, rows, tt.audit)
		}
		for _, notification := range channel.got {
			clients := notification.Event.Clients
			if len(clients) != 1 || clients[0].Name != "Node" || clients[0].Token != "" {
				t.Errorf("%s: the plugin got the clients %+v", name, clients)
			}
		}
	}
}
