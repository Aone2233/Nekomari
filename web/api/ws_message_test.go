package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
)

const (
	backupTrouble = "cannot read backup status file /srv/backup/status.json"
	nodeTrouble   = "backup status: " + backupTrouble + "\n"
)

// reportTrouble replaces the node's report with one that says what is wrong.
func reportTrouble(t *testing.T, id string) {
	t.Helper()
	agent_runtime.DeleteLatestReport(id)
	agent_runtime.RecordReport(v2.Report{
		UUID: id, Uptime: 42, Message: nodeTrouble,
		Backup: &v2.BackupReport{AgeSeconds: -1, Message: backupTrouble},
	})
}

// messageFault says how the public node's record differs from what the caller should get.
func (s *clientsServer) messageFault(nodes map[string]json.RawMessage, sees bool) string {
	var record struct {
		Message *string `json:"message"`
		Uptime  int64   `json:"uptime"`
		Backup  *struct {
			AgeSeconds int64  `json:"age_seconds"`
			Message    string `json:"message"`
		} `json:"backup"`
	}
	raw := nodes[s.public]
	if err := json.Unmarshal(raw, &record); err != nil {
		return err.Error()
	}
	message, backup := "", ""
	if sees {
		message, backup = nodeTrouble, backupTrouble
	}
	// Everything else stays, and message stays a string for the themes that read it.
	if record.Message == nil || *record.Message != message || record.Backup == nil ||
		record.Backup.Message != backup || record.Backup.AgeSeconds != -1 || record.Uptime != 42 {
		return "got " + string(raw)
	}
	return ""
}

func TestClientsSocketShowsMessagesOnlyToThoseWhoMayReadPrivateNodes(t *testing.T) {
	s := newClientsServer(t)
	reportTrouble(t, s.public)
	signedIn := func(role string) http.Header {
		_, token := s.signIn(t, role)
		return cookie(token)
	}
	withKey := func(scope string) http.Header {
		_, token := s.addKey(t, scope)
		return bearer(token)
	}
	for name, tc := range map[string]struct {
		header http.Header
		sees   bool
	}{
		"visitor":                  {nil, false},
		"cookie without a session": {cookie("no-such-session"), false},
		"viewer":                   {signedIn(models.UserRoleViewer), false},
		"operator":                 {signedIn(models.UserRoleOperator), false},
		"key without nodes:read":   {withKey(rpc.ScopeLogsRead), false},
		"agent":                    {bearer("agent-token-" + s.public), false},
		"key with nodes:read":      {withKey(rpc.ScopeNodesRead), true},
		"administrator":            {signedIn(models.UserRoleAdmin), true},
	} {
		t.Run(name, func(t *testing.T) {
			socket := s.dial(t, tc.header)
			for _, request := range []string{"get", "get " + s.public} {
				nodes, err := socket.ask(request)
				if err != nil {
					t.Fatal(err)
				}
				if fault := s.messageFault(nodes, tc.sees); fault != "" {
					t.Errorf("%q, message expected: %v: %s", request, tc.sees, fault)
				}
			}
		})
	}
}

// The role is read again while the connection is open, and the message goes with it.
func TestClientsSocketMessagesFollowTheRole(t *testing.T) {
	s := newClientsServer(t)
	reportTrouble(t, s.public)
	account, token := s.signIn(t, models.UserRoleAdmin)
	socket := s.dial(t, cookie(token))
	for _, role := range []string{models.UserRoleAdmin, models.UserRoleViewer, models.UserRoleAdmin} {
		if err := s.db.Model(&models.User{}).Where("uuid = ?", account).Update("role", role).Error; err != nil {
			t.Fatal(err)
		}
		nodes, err := socket.get()
		if err != nil {
			t.Fatal(err)
		}
		if fault := s.messageFault(nodes, role == models.UserRoleAdmin); fault != "" {
			t.Errorf("%s: %s", role, fault)
		}
	}
}

// All connections read the same stored report. Removing the message for a visitor must not take
// it from an administrator who asks at the same time; with -race this also finds a write to it.
func TestClientsSocketKeepsMessagesForAdministratorsBesideVisitors(t *testing.T) {
	s := newClientsServer(t)
	reportTrouble(t, s.public)
	_, token := s.signIn(t, models.UserRoleAdmin)

	var sockets sync.WaitGroup
	for i := range 8 {
		sees, header := i%2 == 0, http.Header(nil)
		if sees {
			header = cookie(token)
		}
		socket := s.dial(t, header)
		sockets.Go(func() {
			for range 50 {
				nodes, err := socket.get()
				if err != nil {
					t.Error(err)
					return
				}
				if fault := s.messageFault(nodes, sees); fault != "" {
					t.Errorf("message expected: %v: %s", sees, fault)
					return
				}
			}
		})
	}
	sockets.Wait()

	stored := agent_runtime.GetLatestReport(s.public)[s.public]
	if stored.Message != nodeTrouble || stored.Backup.Message != backupTrouble {
		t.Errorf("the stored report changed: %q, %q", stored.Message, stored.Backup.Message)
	}
}
