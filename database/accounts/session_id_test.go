package accounts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"gorm.io/gorm"
)

// newCachedSession creates a session and resolves it once, so that the cache holds it.
func newCachedSession(t *testing.T, uuid string) string {
	t.Helper()
	token, err := CreateSession(uuid, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = DeleteSession(token) })
	if _, err := GetSession(token); err != nil {
		t.Fatal(err)
	}
	return token
}

func TestListedSessionsCarryNoToken(t *testing.T) {
	restoreSessionCaches(t)
	owner, other := createTestAccount(t, "list-owner"), createTestAccount(t, "list-other")
	accountOf := map[string]string{
		newCachedSession(t, owner): owner,
		newCachedSession(t, owner): owner,
		newCachedSession(t, other): other,
	}

	listed, err := ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]SessionSummary, len(listed))
	for _, s := range listed {
		byID[s.ID] = s
	}
	if len(byID) != len(listed) {
		t.Fatalf("%d sessions share %d IDs", len(listed), len(byID))
	}
	for token, uuid := range accountOf {
		if strings.Contains(string(raw), token) {
			t.Error("the list contains a session token")
		}
		if s, ok := byID[SessionID(token)]; !ok || s.UUID != uuid {
			t.Errorf("SessionID names %+v, want the session of %s", s, uuid)
		}
		if _, err := GetSession(SessionID(token)); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("looking a session up by its ID = %v, want ErrRecordNotFound", err)
		}
	}
}

func TestDeleteSessionByIDEndsOnlyThatSession(t *testing.T) {
	restoreSessionCaches(t)
	uuid := createTestAccount(t, "revoke-by-id")
	kept, ended := newCachedSession(t, uuid), newCachedSession(t, uuid)
	id := SessionID(ended)

	for name, value := range map[string]string{
		"the token":       ended,
		"part of the ID":  id[:8],
		"something else":  "unknown",
		"an empty string": "",
	} {
		if err := DeleteSessionByID(value); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("%s: %v, want ErrRecordNotFound", name, err)
		}
	}
	if _, err := GetSession(ended); err != nil {
		t.Fatalf("a refused value ended the session: %v", err)
	}

	if err := DeleteSessionByID(id); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSession(ended); err == nil {
		t.Error("the revoked session still resolves")
	}
	if _, err := GetSession(kept); err != nil {
		t.Errorf("the other session of the account ended too: %v", err)
	}
	if err := DeleteSessionByID(id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("revoking it again = %v, want ErrRecordNotFound", err)
	}
}

// The listing is a type of its own. This covers every other place that might answer
// with the model, or with an account that carries its sessions.
func TestSessionTokenIsNeverSerialized(t *testing.T) {
	raw, err := json.Marshal(models.User{Username: "someone", Sessions: []models.Session{{Session: "the-token", Ip: "192.0.2.1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "192.0.2.1") || strings.Contains(string(raw), "the-token") {
		t.Errorf("an account with its sessions reads %s", raw)
	}
}
