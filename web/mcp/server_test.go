package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
)

var configOnce sync.Once

// Configure config once for the package: jsonrpc.Dispatch reads the private-site setting before it
// checks anything else, so a dispatcher without a config store is a nil dereference rather than a
// "not configured" answer. A throwaway SQLite database is enough, and the accounts live in it too.
//
// In memory rather than a file under t.TempDir(): the handle is held for the whole package by
// configOnce, because every test shares one store, so on Windows the first test's TempDir cleanup
// failed with "The process cannot access the file because it is being used by another process" -- a
// failure that says nothing about the code under test. A named shared-cache database has the same
// lifetime and no file to remove.
func ensureConfig(t *testing.T) {
	t.Helper()
	configOnce.Do(func() {
		flags.DatabaseType = flags.DatabaseTypeSQLite
		flags.DatabaseFile = "file:mcp_config?mode=memory&cache=shared"
		config.SetDb(dbcore.GetDBInstance())
	})
}

func newRouter(p *rpc.Principal) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if p != nil {
			api.SetPrincipal(c, p)
		}
		c.Next()
	})
	r.POST("/mcp", Handle)
	return r
}

func post(t *testing.T, r *gin.Engine, body string) *httptest.ResponseRecorder {
	t.Helper()
	ensureConfig(t)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, rec.Body.String())
	}
	return out
}

// toolResult reads the MCP content envelope back into its text and isError flag.
func toolResult(t *testing.T, out map[string]any) (string, bool) {
	t.Helper()
	result, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", out)
	}
	isError, _ := result["isError"].(bool)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("no content in %v", result)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	return text, isError
}

func callToolBody(id int, name, arguments string) string {
	return fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%d,\"method\":\"tools/call\",\"params\":{\"name\":%q,\"arguments\":%s}}", id, name, arguments)
}

// A new network surface must not answer on a panel that was upgraded into it.
func TestHandleIsOffUnlessEnabled(t *testing.T) {
	for _, value := range []string{"", "0", "off"} {
		t.Setenv(enabledEnv, value)
		if rec := post(t, newRouter(rpc.NewAnonymousPrincipal()), `{"jsonrpc":"2.0","id":1,"method":"initialize"}`); rec.Code != http.StatusNotFound {
			t.Fatalf("with %s=%q the server answered %d, want 404", enabledEnv, value, rec.Code)
		}
	}
}

func TestInitializeStatesTheProtocolAndServer(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	out := decode(t, post(t, newRouter(rpc.PrincipalFromRole(rpc.RoleAdmin)), `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`))
	result, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", out)
	}
	if result["protocolVersion"] != protocolVersion {
		t.Fatalf("protocolVersion = %v, want %s", result["protocolVersion"], protocolVersion)
	}
	server, _ := result["serverInfo"].(map[string]any)
	if server["name"] != "Nekomari" {
		t.Fatalf("serverInfo.name = %v", server["name"])
	}
	if _, ok := result["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("capabilities must announce tools: %v", result["capabilities"])
	}
}

func TestNotificationsAreAcceptedWithoutABody(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	rec := post(t, newRouter(rpc.NewAnonymousPrincipal()), `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notification answered %d, want 202", rec.Code)
	}
	if body := rec.Body.String(); body != "" {
		t.Fatalf("notification answered with a body: %s", body)
	}
}

// The list a client discovers must already be filtered by its own permissions: a tool list that
// advertises admin methods to a guest teaches the client to attempt what it cannot do.
func TestSearchNeverOffersAMethodTheCallerCannotRun(t *testing.T) {
	t.Setenv(enabledEnv, "1")

	text, isError := toolResult(t, decode(t, post(t, newRouter(rpc.NewAnonymousPrincipal()),
		callToolBody(2, "rpc_search", "{}"))))
	if isError {
		t.Fatalf("search failed: %s", text)
	}
	if strings.Contains(text, "admin:") {
		t.Fatalf("a guest was offered admin methods: %s", text)
	}
	if !strings.Contains(text, "public:") && !strings.Contains(text, "rpc.") {
		t.Fatalf("a guest was offered nothing at all: %s", text)
	}

	adminText, _ := toolResult(t, decode(t, post(t, newRouter(rpc.PrincipalFromRole(rpc.RoleAdmin)),
		callToolBody(2, "rpc_search", `{"query":"getSettings"}`))))
	if !strings.Contains(adminText, "admin:getSettings") {
		t.Fatalf("an administrator could not find admin:getSettings: %s", adminText)
	}
}

func TestRpcCallRefusesAMethodOutsideThePrincipal(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	text, isError := toolResult(t, decode(t, post(t, newRouter(rpc.NewAnonymousPrincipal()),
		callToolBody(3, "rpc_call", `{"method":"admin:getSettings"}`))))
	if !isError {
		t.Fatalf("a guest call to admin:getSettings succeeded: %s", text)
	}
	if !strings.Contains(text, "permission denied") {
		t.Fatalf("unexpected refusal: %s", text)
	}
}

// The success path goes through the same dispatcher as /api/rpc2, so a permitted method answers
// with its own result rather than a wrapper invented here.
func TestRpcCallRunsAPermittedMethod(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	text, isError := toolResult(t, decode(t, post(t, newRouter(rpc.NewAnonymousPrincipal()),
		callToolBody(4, "rpc_call", `{"method":"rpc.version"}`))))
	if isError {
		t.Fatalf("rpc.version failed: %s", text)
	}
	if !strings.Contains(text, rpc.RPC_VERSION) {
		t.Fatalf("rpc.version answered %q, expected %q", text, rpc.RPC_VERSION)
	}
}

func TestUnknownProtocolMethodIsAnError(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	out := decode(t, post(t, newRouter(rpc.NewAnonymousPrincipal()), `{"jsonrpc":"2.0","id":5,"method":"resources/list"}`))
	errBody, ok := out["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected an error: %v", out)
	}
	if int(errBody["code"].(float64)) != codeMethodNotFound {
		t.Fatalf("code = %v, want %d", errBody["code"], codeMethodNotFound)
	}
}

func TestDescribeReportsAnUnknownMethodInsteadOfAnEmptySchema(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	out := decode(t, post(t, newRouter(rpc.PrincipalFromRole(rpc.RoleAdmin)),
		callToolBody(6, "rpc_describe", `{"method":"admin:doesNotExist"}`)))
	errBody, ok := out["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected an error: %v", out)
	}
	if int(errBody["code"].(float64)) != codeInvalidParams {
		t.Fatalf("code = %v, want %d", errBody["code"], codeInvalidParams)
	}
}

// An alternative type ("string|number") must not be guessed into one branch: a schema that picks a
// branch rejects the other, which is worse than accepting a string.
func TestBuildInputSchemaKeepsAlternativesAndRequired(t *testing.T) {
	schema := buildInputSchema(&rpc.MethodMeta{Params: []rpc.ParamMeta{
		{Name: "uuid", Type: "string", Required: true, Description: "Node uuid"},
		{Name: "hours", Type: "number|string", Description: "Window"},
	}})
	properties, _ := schema["properties"].(map[string]any)
	uuid, _ := properties["uuid"].(map[string]any)
	if uuid["type"] != "string" || uuid["description"] != "Node uuid" {
		t.Fatalf("uuid schema = %v", uuid)
	}
	hours, _ := properties["hours"].(map[string]any)
	description, _ := hours["description"].(string)
	if hours["type"] != "string" || !strings.Contains(description, "number|string") {
		t.Fatalf("alternative type was flattened away: %v", hours)
	}
	required, _ := schema["required"].([]string)
	if len(required) != 1 || required[0] != "uuid" {
		t.Fatalf("required = %v", required)
	}
}

// Until 2026-12-29 this endpoint called the dispatcher behind the check that /api/rpc2 has, so an
// account with 2FA was asked for no code here, whatever the method, and the audit log did not say
// who had called.
func TestSensitiveMethodsNeedASecondFactorHereToo(t *testing.T) {
	t.Setenv(enabledEnv, "1")
	ensureConfig(t)
	caller, err := accounts.CreateAccount("mcp-caller", "Mcp-caller-Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db := dbcore.GetDBInstance()
		db.Delete(&models.User{}, "username LIKE ?", "mcp-%")
		db.Delete(&models.Log{}, "uuid = ?", caller.UUID)
	})
	router := newRouter(rpc.NewUserPrincipal(caller.UUID))
	call := func(method string, params map[string]any) (string, bool) {
		arguments, err := json.Marshal(map[string]any{"method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		return toolResult(t, decode(t, post(t, router, callToolBody(7, "rpc_call", string(arguments)))))
	}
	create := func(name, code string) (string, bool) {
		return call("admin:createUser", map[string]any{"username": name, "password": "Made-by-mcp-Passw0rd", "role": "admin", "2fa_code": code})
	}
	if text, isError := create("mcp-before-2fa", ""); isError {
		t.Fatalf("an account without 2FA was refused: %s", text)
	}

	secret, _, err := accounts.Generate2Fa()
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(caller.UUID, secret); err != nil {
		t.Fatal(err)
	}
	methods := rpc.SensitiveMethods()
	if len(methods) == 0 {
		t.Fatal("no method is marked sensitive")
	}
	for _, method := range methods {
		if text, isError := call(method, nil); !isError || text != "2FA code is required" {
			t.Errorf("%s without a code answered %q", method, text)
		}
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	if text, isError := create("mcp-wrong-code", wrong); !isError || text != "Invalid 2FA code" {
		t.Errorf("a wrong code answered %q", text)
	}
	if text, isError := create("mcp-right-code", code); isError {
		t.Errorf("a valid code was refused: %s", text)
	}
	if text, isError := call("admin:listUsers", nil); isError || !strings.Contains(text, "mcp-right-code") || strings.Contains(text, "mcp-wrong-code") {
		t.Errorf("a method that needs no code answered %q", text)
	}

	var line models.Log
	if err := dbcore.GetDBInstance().Where("message LIKE ?", "user: create account%mcp-right-code%").First(&line).Error; err != nil {
		t.Fatal(err)
	}
	if line.UUID != caller.UUID || line.IP == "" {
		t.Errorf("the audit log names %q at %q, want %q and an address", line.UUID, line.IP, caller.UUID)
	}
}
