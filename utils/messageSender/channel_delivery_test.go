package messageSender

import (
	"context"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
)

type recordingChannel struct {
	got chan Notification
}

func (r *recordingChannel) Send(_ context.Context, notification Notification, _ map[string]any) error {
	r.got <- notification
	return nil
}

func TestCallNotificationChannelDispatchesAndUnregisters(t *testing.T) {
	recorder := &recordingChannel{got: make(chan Notification, 1)}
	if err := RegisterNotificationChannel("fake", "plugin:test:fake", models.Configuration{Type: models.ThemeConfigurationManaged}, recorder); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UnregisterNotificationChannel("fake", recorder) })

	found, err := CallNotificationChannel(context.Background(), "plugin:test:fake", Notification{Title: "title", Message: "body"})
	if err != nil || !found {
		t.Fatalf("call found=%v err=%v", found, err)
	}
	select {
	case got := <-recorder.got:
		if got.Title != "title" || got.Message != "body" {
			t.Fatalf("notification = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("handler was not invoked")
	}
	t.Run("AttemptsAndAudit", testPluginDelivery)
	t.Run("ProviderErrors", testProviderErrors)

	UnregisterNotificationChannel("fake", recorder)
	found, err = CallNotificationChannel(context.Background(), "plugin:test:fake", Notification{})
	if found || err != nil {
		t.Fatalf("unregistered channel found=%v err=%v", found, err)
	}
}
