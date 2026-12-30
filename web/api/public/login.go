package public

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/utils"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/web/api"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	TwoFa    string `json:"2fa_code"`
}

const sessionCookieMaxAge = 2592000

// loginFaultMessage answers a login that failed because of the panel and not because of what
// was entered.
const loginFaultMessage = "Failed to check the login. Try again."

func setSessionCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "session_token",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   utils.GetScheme(c) == "https",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func Login(c *gin.Context) {
	disabled, err := config.GetAs[bool](config.DisablePasswordLoginKey, false)
	if err != nil {
		// Whether passwords are allowed is not known, so they are not.
		logger.Errorf("login", "Failed to read whether password login is disabled: %v", err)
		api.RespondError(c, http.StatusInternalServerError, loginFaultMessage)
		return
	}
	if disabled {
		api.RespondError(c, http.StatusForbidden, "Password login is disabled")
		return
	}

	// 登录请求体只有几个字段；设上限，避免无界读取被用来打内存。
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	var data LoginRequest
	err = json.Unmarshal(bodyBytes, &data)
	if err != nil {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	if data.Username == "" || data.Password == "" {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: Username and password are required")
		return
	}

	attempt, retryAfter := defaultLoginLimiter.Reserve(c.ClientIP(), loginAccountKey(data.Username))
	if attempt == nil {
		api.SetRetryAfter(c, retryAfter)
		api.RespondError(c, http.StatusTooManyRequests, "Too many login attempts. Try again later.")
		return
	}
	defer attempt.Fail()

	uuid, success, err := accounts.CheckPassword(data.Username, data.Password)
	if err != nil {
		// Saturation is not a credential answer. Reporting it as one both lied to
		// the caller and consumed a login attempt, so a burst of concurrent logins
		// drove every account — the administrator's included — toward lockout with
		// a correct password.
		attempt.Refund()
		api.SetRetryAfter(c, accounts.PasswordRetryAfter())
		api.RespondError(c, http.StatusServiceUnavailable, "Password verification is temporarily busy. Try again.")
		return
	}
	if !success {
		api.RespondError(c, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	// 2FA
	user, err := accounts.GetUserByUUID(uuid)
	if err != nil {
		// An account that could not be read is not an account without 2FA.
		failLogin(c, attempt, err)
		return
	}
	if user.TwoFactor != "" { // 开启了2FA
		if data.TwoFa == "" {
			api.RespondError(c, http.StatusUnauthorized, "2FA code is required")
			return
		}
		ok, err := accounts.Verify2Fa(uuid, data.TwoFa)
		if err != nil {
			failLogin(c, attempt, err)
			return
		}
		if !ok {
			api.RespondError(c, http.StatusUnauthorized, "Invalid 2FA code")
			return
		}
	}
	attempt.Succeed()
	// Create session
	session, err := accounts.CreateSession(uuid, sessionCookieMaxAge, c.Request.UserAgent(), c.ClientIP(), "password")
	if err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to create session: "+err.Error())
		return
	}
	setSessionCookie(c, session, sessionCookieMaxAge)
	auditlog.Log(c.ClientIP(), uuid, "logged in (password)", "login")
	api.RespondSuccess(c, gin.H{"set-cookie": gin.H{"session_token": session}})
}

// failLogin reports a fault of the panel. Nothing was found wrong with the login, so the
// attempt does not count.
func failLogin(c *gin.Context, attempt *attempts.Attempt, err error) {
	attempt.Refund()
	logger.Errorf("login", "Failed to check the second factor of a login: %v", err)
	api.RespondError(c, http.StatusInternalServerError, loginFaultMessage)
}

func Logout(c *gin.Context) {
	session, _ := c.Cookie("session_token")
	uuid, err := accounts.EndSession(session)
	setSessionCookie(c, "", -1)
	if err != nil {
		// The session may still work for anyone who has its token.
		logger.Errorf("login", "Failed to end a session at logout: %v", err)
		api.RespondError(c, http.StatusInternalServerError, "This browser is signed out, but the panel failed to end the session.")
		return
	}
	// Anybody can open this address, so only a session that ended goes into the audit log.
	if uuid != "" {
		auditlog.Log(c.ClientIP(), uuid, "logged out", "logout")
	}
	c.Redirect(302, "/")
}
