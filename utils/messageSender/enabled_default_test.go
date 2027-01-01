package messageSender

import (
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/config/configtest"
)

func TestMessagesAreOnByDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		send func() error
		// A notice that is not sent is an error, so that the alert is not taken for delivered.
		offIsAnError bool
	}{
		"text":   {send: func() error { return SendTextMessage("test", "test") }},
		"event":  {send: func() error { return SendEvent(models.EventMessage{Event: "test"}) }},
		"notice": {send: func() error { return SendOperationalNotice("test", "test") }, offIsAnError: true},
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Without(t, config.NotificationMethodKey, config.NotificationTemplateKey)
			sender := &operationalTestSender{name: "test"}
			mu.Lock()
			previous := currentProvider
			currentProvider = sender
			mu.Unlock()
			t.Cleanup(func() {
				mu.Lock()
				defer mu.Unlock()
				currentProvider = previous
			})
			configtest.OnByDefault(t, config.NotificationEnabledKey, func(t *testing.T, readable bool) bool {
				before := sender.calls
				err := tc.send()
				sent := sender.calls > before
				if wantErr := !readable || (tc.offIsAnError && !sent); (err != nil) != wantErr {
					t.Errorf("error = %v, want one: %v", err, wantErr)
				}
				return sent
			})
		})
	}
}
