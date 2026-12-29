package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
)

func RequireSensitive2FA() gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := VerifySensitive2FA(c); err != nil {
			RespondError(c, http.StatusUnauthorized, err.Error())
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
func VerifySensitive2FACore(userUUID, code string) error {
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
		return err2FARequired()
	}
	valid, err := accounts.Verify2Fa(userUUID, code)
	if err != nil {
		return err
	}
	if !valid {
		return err2FAInvalid()
	}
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
	return VerifySensitive2FACore(uuid, get2FACode(c))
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
	return &sensitive2FAError{"2FA code is required"}
}

func err2FAInvalid() error {
	return &sensitive2FAError{"Invalid 2FA code"}
}

type sensitive2FAError struct {
	message string
}

// Sensitive2FARefusal says why a sensitive-operation check refused the caller:
// "required" when no code was given, "invalid" when it was wrong or expired. ok
// is false for any other error, such as a failed account lookup.
func Sensitive2FARefusal(err error) (reason string, ok bool) {
	var refusal *sensitive2FAError
	if !errors.As(err, &refusal) {
		return "", false
	}
	if *refusal == *err2FARequired().(*sensitive2FAError) {
		return "required", true
	}
	return "invalid", true
}

// RespondSensitive2FARefusal answers a refusal the page can recover from by
// asking for a code and repeating the request. The reason travels as data so the
// page does not have to match the message text. It reports whether it responded.
func RespondSensitive2FARefusal(c *gin.Context, err error) bool {
	reason, ok := Sensitive2FARefusal(err)
	if !ok {
		return false
	}
	Respond(c, http.StatusForbidden, "error", err.Error(), gin.H{"second_factor": reason})
	return true
}

func (e *sensitive2FAError) Error() string {
	return e.message
}
