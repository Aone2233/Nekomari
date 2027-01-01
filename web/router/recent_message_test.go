package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agentruntime "github.com/Aone2233/nekomari/web/agent"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// recentPanel serves the panel's routes, with one public node that has reported three times.
type recentPanel struct {
	router *gin.Engine
	node   models.Client
	// The list as an administrator and as everybody else should get it, in JSON.
	full, stripped string
}

func newRecentPanel(t *testing.T) *recentPanel {
	t.Helper()
	const backupTrouble = "cannot read backup status file /srv/backup/status.json"
	const nodeTrouble = "backup status: " + backupTrouble + "\n"

	id := uuid.NewString()
	p := &recentPanel{node: models.Client{UUID: id, Name: id, Token: "test-only-token-" + id}}
	db := dbcore.GetDBInstance()
	if err := db.Create(&p.node).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		agentruntime.DeleteLatestReport(id)
		db.Delete(&models.Client{}, "uuid = ?", id)
	})

	// Every report in the list counts, not only the last one. One has no backup to report.
	reports := func(node, backup string) []v2.Report {
		return []v2.Report{
			{UUID: id, Uptime: 41, Message: node, Backup: &v2.BackupReport{AgeSeconds: -1, Message: backup}},
			{UUID: id, Uptime: 42, Message: node},
			{UUID: id, Uptime: 43, Message: node, Backup: &v2.BackupReport{AgeSeconds: 7, Ok: 1, Message: backup}},
		}
	}
	first := time.Now().UTC().Add(-3 * time.Second)
	list := func(node, backup string) ([]v2.Report, string) {
		t.Helper()
		out := reports(node, backup)
		for i := range out {
			out[i].UpdatedAt = first.Add(time.Duration(i) * time.Second)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return out, string(raw)
	}
	stored, full := list(nodeTrouble, backupTrouble)
	p.full = full
	_, p.stripped = list("", "")
	for _, report := range stored {
		agentruntime.RecordReport(report)
	}

	gin.SetMode(gin.TestMode)
	p.router = gin.New()
	p.router.Use(api.IdentityMiddleware(), api.PrivateSiteMiddleware())
	Register(p.router)
	return p
}

// ask returns the list as the REST path and the JSON-RPC method give it to this caller.
func (p *recentPanel) ask(t *testing.T, header http.Header) map[string]string {
	t.Helper()
	call := func(verb, path, body string) string {
		request := httptest.NewRequest(verb, path, strings.NewReader(body))
		for name, values := range header {
			request.Header[name] = values
		}
		response := httptest.NewRecorder()
		p.router.ServeHTTP(response, request)
		var answer struct {
			Data   json.RawMessage `json:"data"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil || response.Code != http.StatusOK {
			t.Errorf("%s %s: status %d, %v: %s", verb, path, response.Code, err, response.Body)
		}
		return string(answer.Data) + string(answer.Result)
	}
	return map[string]string{
		"GET /api/recent/:uuid": call(http.MethodGet, "/api/recent/"+p.node.UUID, ""),
		"public:getClientRecentRecords": call(http.MethodPost, "/api/rpc2",
			`{"jsonrpc":"2.0","id":1,"method":"public:getClientRecentRecords","params":{"uuid":"`+p.node.UUID+`"}}`),
	}
}

// check compares whole answers, so it also sees a field that went missing with the messages.
func (p *recentPanel) check(t *testing.T, header http.Header, sees bool) {
	t.Helper()
	want := p.stripped
	if sees {
		want = p.full
	}
	for path, got := range p.ask(t, header) {
		if got != want {
			t.Errorf("%s, messages expected: %v\n got %s\nwant %s", path, sees, got, want)
		}
	}
}

func recentSession(t *testing.T, role string) http.Header {
	t.Helper()
	token, err := accounts.CreateSession(testAccount(t, role).UUID, 3600, "test", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	return http.Header{"Cookie": {"session_token=" + token}}
}

func TestRecentReportsShowMessagesOnlyToThoseWhoMayReadPrivateNodes(t *testing.T) {
	p := newRecentPanel(t)
	// The last administrator can be neither demoted nor deleted.
	administrator := recentSession(t, rpc.RoleAdmin)
	withKey := func(scope string) http.Header {
		t.Helper()
		db := dbcore.GetDBInstance()
		key, token, err := apikeys.Create(t.Context(), db, "test", []string{scope}, nil, 1, "test")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Delete(&models.APIKey{}, "id = ?", key.ID) })
		return http.Header{"Authorization": {"Bearer " + token}}
	}

	for name, tc := range map[string]struct {
		header http.Header
		sees   bool
	}{
		"visitor":                  {nil, false},
		"cookie without a session": {http.Header{"Cookie": {"session_token=no-such-session"}}, false},
		"viewer":                   {recentSession(t, rpc.RoleViewer), false},
		"operator":                 {recentSession(t, rpc.RoleOperator), false},
		"key without nodes:read":   {withKey(rpc.ScopeLogsRead), false},
		"agent":                    {http.Header{"Authorization": {"Bearer " + p.node.Token}}, false},
		"key with nodes:read":      {withKey(rpc.ScopeNodesRead), true},
		"administrator":            {administrator, true},
	} {
		t.Run(name, func(t *testing.T) { p.check(t, tc.header, tc.sees) })
	}
}

// Everybody reads the same stored reports. Removing the messages for a visitor must not take them
// from an administrator who asks at the same time; with -race this also finds a write to them.
func TestRecentReportsKeepMessagesForAdministratorsBesideVisitors(t *testing.T) {
	p := newRecentPanel(t)
	administrator := recentSession(t, rpc.RoleAdmin)

	var callers sync.WaitGroup
	for i := range 8 {
		sees, header := i%2 == 0, http.Header(nil)
		if sees {
			header = administrator
		}
		callers.Go(func() {
			for range 25 {
				if p.check(t, header, sees); t.Failed() {
					return
				}
			}
		})
	}
	callers.Wait()

	stored, err := json.Marshal(agentruntime.GetRecentReports(p.node.UUID))
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != p.full {
		t.Errorf("the stored reports changed: %s", stored)
	}
}
