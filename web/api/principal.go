package api

// principal.go
// 统一身份识别。IdentifyPrincipal 是全局唯一的主体识别入口,替代此前散落在
// IdentityMiddleware / transport.detectPermissionGroup / transport.buildContextMeta
// 三处的重复逻辑。识别优先级:API Key > Session(用户) > Client Token(agent) > 匿名。

import (
	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/internal/apikeys"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
	"strings"
)

// principalContextKey 是 principal 在 gin.Context 中的存储键。
const principalContextKey = "principal"

// getSessionPrincipal is a variable so that a test can count the lookups.
var getSessionPrincipal = accounts.GetSessionPrincipal

// IdentifyPrincipal 识别当前请求的调用主体。不写入任何状态,可安全多次调用。
// 识别优先级与历史 IdentityMiddleware 一致:API Key > Session > Client Token > 匿名。
func IdentifyPrincipal(c *gin.Context) *rpc.Principal {
	principal, _ := identifyPrincipal(c)
	return principal
}

// identifyPrincipal is IdentifyPrincipal for a connection that stays open. It also
// returns the session lookup that decided the answer; while that is Current, asking
// again would name the same principal.
//
// Only a session can be kept this way, or the fact that the cookie names none. API
// keys and agent tokens are read from the database on every call, so that a change
// to one counts from the next message; docs/API-KEYS.md promises that for keys. For
// those the lookup is the zero value, which is never Current.
func identifyPrincipal(c *gin.Context) (*rpc.Principal, accounts.SessionPrincipal) {
	var session accounts.SessionPrincipal

	// 1. API Key(Authorization: Bearer <key>)
	authorization := c.GetHeader("Authorization")
	if authorization != "" {
		// c.ClientIP() is the same value the audit log records, so an allowlist and
		// the log agree about where a request came from.
		if p, err := apikeys.Authenticate(c.Request.Context(), config.Database(), apikeys.AuthRequest{
			Authorization: authorization,
			RemoteIP:      c.ClientIP(),
		}); err == nil {
			return p, session
		}
		// New API keys have a reserved prefix. Never reinterpret a revoked key
		// as an agent credential (or put its plaintext in a client-token query).
		if strings.HasPrefix(authorization, "Bearer nk_") {
			return rpc.NewAnonymousPrincipal(), session
		}
	}

	// An explicit bearer must not fall back to a stronger browser cookie when
	// invalid, revoked or less privileged. Agent bearer compatibility stays below.
	// 2. Session(登录用户)
	//
	// 角色来自会话查找已经做过的那个 JOIN(`users.role`),所以这条比原来不多查一次库:
	// 早先的版本先 GetSession 再 GetUserByUUID,是每个已认证请求两次 SELECT。
	if token, err := c.Cookie("session_token"); authorization == "" && err == nil && token != "" {
		session, err = getSessionPrincipal(token)
		if err == nil && session.UUID != "" {
			return rpc.NewUserPrincipalWithRole(session.UUID, session.Role), session
		}
	}

	// 3. Client Token(agent 客户端)
	if token := extractClientToken(c); token != "" {
		// From here on this token decides, not the cookie.
		session = accounts.SessionPrincipal{}
		if uuid, err := checkTokenAndGetUUID(token); err == nil && uuid != "" {
			c.Set("authenticated_agent_token", token)
			return rpc.NewAgentPrincipal(uuid), session
		}
	}

	// 4. 匿名访客
	return rpc.NewAnonymousPrincipal(), session
}

// SetPrincipal 将已识别的主体写入 gin.Context,供下游(RPC 边界等)复用。
func SetPrincipal(c *gin.Context, p *rpc.Principal) {
	c.Set(principalContextKey, p)
}

// GetPrincipal 读取已识别的主体;若中间件未运行则返回 nil。
func GetPrincipal(c *gin.Context) *rpc.Principal {
	if v, ok := c.Get(principalContextKey); ok {
		if p, ok := v.(*rpc.Principal); ok {
			return p
		}
	}
	return nil
}
