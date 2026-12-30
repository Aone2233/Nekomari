package messageSender

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
)

func TestWithoutAddresses(t *testing.T) {
	for in, want := range map[string]string{
		`failed to send message: Post "https://api.example.com/botSECRET/sendMessage": dial tcp: lookup api.example.com: no such host`: `failed to send message: Post [address]: dial tcp: lookup api.example.com: no such host`,
		`failed to send message: parse "https://example.com123:SECRET/sendMessage": invalid port ":SECRET" after host`:                 `failed to send message: parse [address]: invalid port [address] after host`,
		`invalid URL: parse "https://example.com/SECRET?text=a\nb \"SECRET\"": net/url: invalid control character in URL`:              `invalid URL: parse [address]: net/url: invalid control character in URL`,
		`Post "example.com/SECRET": unsupported protocol scheme ""`:                                                                    `Post [address]: unsupported protocol scheme ""`,
		`webhook request failed with status 404: nothing at https://example.com/SECRET today`:                                          `webhook request failed with status 404: nothing at [address] today`,
	} {
		if got := withoutAddresses(errors.New(in)); got.Error() != want {
			t.Errorf("%s\nbecame %s\nwant   %s", in, got, want)
		}
	}
	// The QQ sender's success is recognised by the exact text of this one.
	for _, text := range []string{"telegram API error: Unauthorized", "short response: \x00\x00\x00\x1a\x00\x00\x00"} {
		if in := errors.New(text); withoutAddresses(in) != in {
			t.Errorf("%q has no address and was replaced", text)
		}
	}
	if withoutAddresses(nil) != nil {
		t.Error("no error became one")
	}
}

// testProviderErrors needs the open database of its caller. The senders are the real ones,
// with an address where nothing answers.
func testProviderErrors(t *testing.T) {
	db := dbcore.GetDBInstance()
	config.SetDb(db)
	server := httptest.NewServer(nil)
	address := server.URL
	server.Close()
	t.Cleanup(func() { _ = LoadProvider("empty", "{}") })

	for name, tt := range map[string]struct {
		provider string
		settings map[string]string
	}{
		"telegram":              {"telegram", map[string]string{"bot_token": "123456:SECRET", "chat_id": "1", "endpoint": address + "/bot"}},
		"telegram, no /bot":     {"telegram", map[string]string{"bot_token": "123456:SECRET", "chat_id": "1", "endpoint": "http://127.0.0.1"}},
		"webhook":               {"webhook", map[string]string{"url": address + "/hooks/SECRET", "method": "POST"}},
		"webhook, query string": {"webhook", map[string]string{"url": address + "/hooks?key=SECRET", "method": "GET"}},
		"serverchan":            {"Server酱³", map[string]string{"api_url": address + "/send/SECRET.send"}},
		"script":                {"Javascript", map[string]string{"script": "async function sendMessage() { await fetch('" + address + "/hooks/SECRET') }"}},
	} {
		t.Run(name, func(t *testing.T) {
			settings, err := json.Marshal(tt.settings)
			if err != nil {
				t.Fatal(err)
			}
			if err := LoadProvider(tt.provider, string(settings)); err != nil {
				t.Fatal(err)
			}
			if err := config.SetMany(map[string]any{config.NotificationEnabledKey: true, config.NotificationMethodKey: tt.provider}); err != nil {
				t.Fatal(err)
			}
			if err := db.Where("1 = 1").Delete(&models.Log{}).Error; err != nil {
				t.Fatal(err)
			}
			texts := map[string]string{}
			for call, err := range map[string]error{
				"SendTextMessage": SendTextMessage("body", "Title"),
				"SendEvent":       SendEvent(models.EventMessage{Event: "Offline"}),
			} {
				if err == nil {
					t.Fatalf("%s reached an address where nothing answers", call)
				}
				texts[call] = err.Error()
			}
			var rows []models.Log
			if err := db.Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 {
				t.Fatalf("%d audit rows for two failed messages", len(rows))
			}
			for _, row := range rows {
				texts["audit row "+row.Message[:20]] = row.Message
			}
			for where, text := range texts {
				if strings.Contains(text, "SECRET") || !strings.Contains(text, "[address]") {
					t.Errorf("%s reads %s", where, text)
				}
			}
		})
	}
}
