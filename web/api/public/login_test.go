package public

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestLogin(t *testing.T) {
	isolateLoginLimiter(t)
	// 设置测试模式
	gin.SetMode(gin.TestMode)
	user, err := accounts.CreateAccount("testuser", "correctpassword")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		assert.NoError(t, accounts.DeleteAllSessions())
		assert.NoError(t, accounts.DeleteAccountByUsername("testuser"))
		assert.NoError(t, dbcore.GetDBInstance().Where("uuid = ?", user.UUID).Delete(&models.Log{}).Error)
	})
	tests := []struct {
		name           string
		requestBody    LoginRequest
		expectedStatus int
		expectedBody   map[string]interface{}
	}{
		{
			name: "成功登录",
			requestBody: LoginRequest{
				Username: "testuser",
				Password: "correctpassword",
			},
			expectedStatus: http.StatusOK,
		},
		{
			name: "无效的请求体",
			requestBody: LoginRequest{
				Username: "",
				Password: "",
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody: map[string]interface{}{
				"status":  "error",
				"message": "Invalid request body: Username and password are required",
			},
		},
		{
			name: "错误的凭据",
			requestBody: LoginRequest{
				Username: "wronguser",
				Password: "wrongpassword",
			},
			expectedStatus: http.StatusUnauthorized,
			expectedBody: map[string]interface{}{
				"status":  "error",
				"message": "Invalid credentials",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 创建测试路由
			router := gin.New()
			router.POST("/login", Login)

			// 创建测试请求
			jsonBody, _ := json.Marshal(tt.requestBody)
			req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonBody))
			req.Header.Set("Content-Type", "application/json")

			// 创建响应记录器
			w := httptest.NewRecorder()

			// 执行请求
			router.ServeHTTP(w, req)

			// 断言状态码
			assert.Equal(t, tt.expectedStatus, w.Code)

			// 解析响应体
			var response map[string]interface{}
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			// 断言响应体
			if tt.expectedStatus == http.StatusOK {
				// 对于成功的情况，我们只检查响应结构，不检查具体的 session token
				assert.Equal(t, "success", response["status"])
				assert.Equal(t, "", response["message"])
				data, ok := response["data"].(map[string]interface{})
				assert.True(t, ok)
				setCookie, ok := data["set-cookie"].(map[string]interface{})
				assert.True(t, ok)
				assert.NotEmpty(t, setCookie["session_token"])
				assert.Contains(t, strings.Join(w.Header().Values("Set-Cookie"), "\n"), "session_token=")
			} else {
				assert.Equal(t, tt.expectedBody, response)
			}
		})
	}
}

// A right login forgives the account its earlier mistakes, but not the address: that would
// let anyone with a login of their own go on guessing at others.
func TestLoginForgivesTheAccountOnly(t *testing.T) {
	isolateLoginLimiter(t)
	user := bindOAuthTestAccountWith2FA(t, "login-forgiven", "generic_login-forgiven", "")
	router := loginRouter()
	login := func(username, password string, want int) {
		t.Helper()
		if w := postLogin(router, factorTestIP, LoginRequest{Username: username, Password: password}); w.Code != want {
			t.Fatalf("%s with password %q: %d %s, want %d", username, password, w.Code, w.Body.String(), want)
		}
	}
	for range int(loginAccountBurst) - 1 {
		login(user.Username, "wrong", http.StatusUnauthorized)
	}
	login(user.Username, burstPassword, http.StatusOK)
	for range int(loginAccountBurst) {
		login(user.Username, "wrong", http.StatusUnauthorized)
	}
	login(user.Username, burstPassword, http.StatusTooManyRequests)

	login("nobody", "wrong", http.StatusUnauthorized)
	login("nobody-else", "wrong", http.StatusTooManyRequests)
}

// failSettingsReads makes every read of a setting fail during do.
func failSettingsReads(t *testing.T, do func()) {
	t.Helper()
	const name = "test:failing-settings"
	reads := 0
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "configs" {
			reads++
			_ = tx.AddError(errors.New("database is locked"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	// Deferred, because do may end the test, and the fault must not reach the next one.
	defer func() {
		if err := queries.Remove(name); err != nil {
			t.Error(err)
		}
	}()
	dbcache.InvalidateAll()
	do()
	if reads == 0 {
		t.Fatal("no setting was read, so this proves nothing")
	}
}

// An administrator can turn passwords off. As long as the panel cannot read whether they did, a
// right password must not sign in, and trying it must not use up the limit.
func TestLoginIsRefusedWhileTheSettingForItCannotBeRead(t *testing.T) {
	isolateLoginLimiter(t)
	user := bindOAuthTestAccountWith2FA(t, "login-setting", "generic_login-setting", "")
	f := &factorLogin{user: user}
	router := loginRouter()
	right := LoginRequest{Username: user.Username, Password: burstPassword}
	db := dbcore.GetDBInstance()
	store := func(value string) {
		t.Helper()
		if err := db.Save(&config.ConfigItem{Key: config.DisablePasswordLoginKey, Value: value}).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { store("false") })
	refused := func(t *testing.T) {
		t.Helper()
		for range int(loginIPBurst) + 1 {
			w := postLogin(router, factorTestIP, right)
			if w.Code != http.StatusInternalServerError || answerMessage(t, w) != loginFaultMessage || hasCookie(w, "session_token") {
				t.Fatalf("answer %d %s, want 500 and no session", w.Code, w.Body.String())
			}
		}
		if sessions, lines := f.sessions(t), f.audit(t); sessions != 0 || len(lines) != 0 {
			t.Fatalf("%d sessions and the audit lines %q", sessions, lines)
		}
		requireWholeLimit(t, factorTestIP, loginAccountKey(user.Username))
	}

	// The setting has to come out of the fault as it went in.
	for _, tc := range []struct {
		name, stored string
		afterwards   int
	}{
		{"passwords are turned off", "true", http.StatusForbidden},
		{"passwords are allowed", "false", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store(tc.stored)
			failSettingsReads(t, func() { refused(t) })
			if w := postLogin(router, factorTestIP, right); w.Code != tc.afterwards {
				t.Fatalf("after the fault: %d %s, want %d", w.Code, w.Body.String(), tc.afterwards)
			}
			if err := accounts.DeleteAllSessions(); err != nil {
				t.Fatal(err)
			}
			db.Where("uuid = ?", user.UUID).Delete(&models.Log{})
		})
	}
	t.Run("a value that is neither", func(t *testing.T) {
		store(`"maybe"`)
		refused(t)
	})
}

func TestSessionCookieSecureFollowsRequestScheme(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		requestURL string
		wantSecure bool
	}{
		{
			name:       "http",
			requestURL: "http://example.test/login",
		},
		{
			name:       "https",
			requestURL: "https://example.test/login",
			wantSecure: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, tt.requestURL, nil)

			setSessionCookie(c, "test-session", sessionCookieMaxAge)

			setCookie := strings.Join(w.Header().Values("Set-Cookie"), "\n")
			if tt.wantSecure {
				assert.Contains(t, setCookie, "Secure")
			} else {
				assert.NotContains(t, setCookie, "Secure")
			}
		})
	}
}
