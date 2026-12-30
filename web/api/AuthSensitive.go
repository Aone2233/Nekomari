package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
)

// The code of a sensitive operation has a limit of its own.
//
// An account has five tries, and a used one is back after five minutes. They are the same
// tries for every operation and every way to ask for it: REST, JSON-RPC and MCP. They are
// not those of the login form, so mistyped codes cannot keep the owner from signing in, and
// failed logins, which anybody can send, cannot keep the owner from working.
//
// The account is the only key. A code is always checked for the account of the session, so
// an address or a session of its own would only add tries. A right code gives back its own
// try and no others: somebody else may be guessing with a stolen session, and would get new
// tries whenever the owner used the panel.
const (
	sensitive2FABurst      = 5
	sensitive2FARefillSecs = 300
)

var sensitive2FALimiter = newSensitive2FALimiter()

func newSensitive2FALimiter() *attempts.Limiter {
	return attempts.New(attempts.Rule{Burst: sensitive2FABurst, Refill: sensitive2FARefillSecs * time.Second})
}

func RequireSensitive2FA() gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := VerifySensitive2FA(c); err != nil {
			RespondSensitive2FAError(c, http.StatusUnauthorized, err)
			c.Abort()
			return
		}
		// 标记本请求已通过敏感操作校验，避免下游（RPC 边界）重复校验。
		c.Set("sensitive_2fa_verified", true)
		c.Next()
	}
}

// VerifySensitive2FACore 传输无关的 2FA 校验核心。
// Session-only core. A key must instead hold the exact sensitive method's grant.
//
// ip and operation are for the audit log, which gets a line for every wrong code.
func VerifySensitive2FACore(userUUID, code, ip, operation string) error {
	if userUUID == "" {
		return err2FARequired()
	}
	user, err := accounts.GetUserByUUID(userUUID)
	if err != nil {
		return err
	}
	if user.TwoFactor == "" {
		return nil
	}
	if code == "" {
		// This is how a page finds out that it has to ask for a code. It is no try, and it
		// gets the same answer while there are none left.
		return err2FARequired()
	}
	attempt, retryAfter := sensitive2FALimiter.Reserve(userUUID)
	if attempt == nil {
		return err2FAThrottled(retryAfter)
	}
	defer attempt.Fail()
	valid, err := accounts.Verify2Fa(userUUID, code)
	if err != nil {
		attempt.Refund()
		return err
	}
	if !valid {
		reason := "invalid 2FA code"
		if last := attempt.Fail(); last {
			reason = "too many invalid 2FA codes"
		}
		auditlog.Log(ip, userUUID, operation+" refused: "+reason, "warn")
		return err2FAInvalid()
	}
	attempt.Refund()
	return nil
}

// VerifySensitive2FA gin 适配层:从 gin.Context 提取参数后委托核心校验。
func VerifySensitive2FA(c *gin.Context) error {
	if p := GetPrincipal(c); p != nil && p.Type == rpc.PrincipalAPIKey {
		if rpc.APIKeySensitiveGrant(p, rpc.APIKeyRouteMethod(c.Request.Method, c.FullPath())) {
			return nil
		}
		return err2FARequired()
	}
	uuidRaw, _ := c.Get("uuid")
	uuid, _ := uuidRaw.(string)
	return VerifySensitive2FACore(uuid, get2FACode(c), c.ClientIP(), c.Request.Method+" "+c.FullPath())
}

func get2FACode(c *gin.Context) string {
	if code, ok := c.Get("2fa_code"); ok {
		if codeString, ok := code.(string); ok && codeString != "" {
			return codeString
		}
	}
	if code := c.GetHeader("X-2FA-Code"); code != "" {
		return code
	}
	if code := c.GetHeader("X-Two-Factor-Code"); code != "" {
		return code
	}
	for _, key := range []string{"2fa_code", "two_factor_code", "otp"} {
		if code := c.Query(key); code != "" {
			return code
		}
	}
	if c.Request.Body == nil || c.Request.Method == http.MethodGet {
		return ""
	}
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return ""
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	if len(bodyBytes) == 0 {
		return ""
	}
	var body map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		return ""
	}
	for _, key := range []string{"2fa_code", "two_factor_code", "otp"} {
		if value, ok := body[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func err2FARequired() error {
	return &Sensitive2FAError{Reason: "required", message: "2FA code is required"}
}

func err2FAInvalid() error {
	return &Sensitive2FAError{Reason: "invalid", message: "Invalid 2FA code"}
}

func err2FAThrottled(retryAfter time.Duration) error {
	seconds := retryAfterSeconds(retryAfter)
	return &Sensitive2FAError{
		Reason:     "throttled",
		RetryAfter: seconds,
		message:    fmt.Sprintf("Too many 2FA attempts. Try again in %d seconds.", seconds),
	}
}

// Sensitive2FAError says why a sensitive-operation check refused the caller. It is also the
// data of the answer, over REST as over JSON-RPC, so a page does not have to match the
// message text.
type Sensitive2FAError struct {
	// Reason is "required" when no code was given, "invalid" when it was wrong or expired,
	// and "throttled" when it was not checked because the account has no tries left.
	Reason string `json:"second_factor"`
	// RetryAfter is how many seconds it takes until there is a try again. Only a throttled
	// caller has to wait.
	RetryAfter int `json:"retry_after,omitempty"`
	message    string
}

func (e *Sensitive2FAError) Error() string {
	return e.message
}

// Sensitive2FARefusal finds the refusal in err. ok is false for any other error, such as a
// failed account lookup.
func Sensitive2FARefusal(err error) (refusal *Sensitive2FAError, ok bool) {
	ok = errors.As(err, &refusal)
	return refusal, ok
}

// RespondSensitive2FAError answers for a VerifySensitive2FA that failed. status is what the
// endpoint says to a caller who can repeat the request with a code; one who has to wait gets
// 429 from all of them.
func RespondSensitive2FAError(c *gin.Context, status int, err error) {
	refusal, ok := Sensitive2FARefusal(err)
	if !ok {
		RespondError(c, status, err.Error())
		return
	}
	if refusal.RetryAfter > 0 {
		SetRetryAfter(c, time.Duration(refusal.RetryAfter)*time.Second)
		status = http.StatusTooManyRequests
	}
	Respond(c, status, "error", err.Error(), refusal)
}

// RespondSensitive2FARefusal answers a refusal that changed nothing, so the page can
// repeat the same request with a code. It reports whether err was one and it responded.
func RespondSensitive2FARefusal(c *gin.Context, err error) bool {
	if _, ok := Sensitive2FARefusal(err); !ok {
		return false
	}
	RespondSensitive2FAError(c, http.StatusForbidden, err)
	return true
}
