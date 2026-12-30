package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/clientguard"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/sharelink"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
	RoleClient   = "client"
	RoleGuest    = "guest"
)

// IdentityMiddleware 统一身份识别中间件，在路由栈最外层运行。
// 负责识别当前请求者身份（Admin / Client / Guest），并写入 Context。
// 身份识别统一委托给 IdentifyPrincipal;同时保留旧的 c.Set 键(role/uuid/
// api_key/session/client_uuid)以兼容现有 handler 与中间件。
func IdentityMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := IdentifyPrincipal(c)
		SetPrincipal(c, p)

		// 写入兼容字段。
		c.Set("role", p.PrimaryRole())
		switch p.Type {
		case rpc.PrincipalAPIKey:
			// Compatibility marker only; never retain the credential in context.
			c.Set("api_key", p.APIKeyID)
			c.Set("uuid", p.APIKeyID)
		case rpc.PrincipalUser:
			if session, err := c.Cookie("session_token"); err == nil && session != "" {
				c.Set("session", session)
				accounts.UpdateLatest(session, c.Request.UserAgent(), c.ClientIP())
			}
			c.Set("uuid", p.UserUUID)
		case rpc.PrincipalAgent:
			c.Set("client_uuid", p.ClientUUID)
		}
		if p.Type == rpc.PrincipalAPIKey && !rpc.APIKeyHTTPAllowed(p, c.Request.Method, c.FullPath()) {
			RespondError(c, http.StatusForbidden, "API key scope does not allow this route; use an administrator session")
			c.Abort()
			return
		}

		c.Next()
	}
}

// RequireRole 声明式权限校验中间件，仅允许指定角色通过。
// RequireStaffTier lets any staff role enter a route group, leaving the decision
// to each endpoint's own method-level rule.
//
// A group-level check can only see the role, not which method the route binds
// to, so widening `/api/admin` to the staff tiers must not happen on its own: the
// routes under it include plain handlers (theme install, backup download, 2FA,
// GeoIP refresh) whose only gate is this middleware. `staffRoutes` is therefore
// an allowlist of the routes that a non-admin staff tier may reach, keyed by verb
// and Gin's route pattern; anything unlisted keeps the old admin-only answer.
func RequireStaffTier() gin.HandlerFunc {
	return func(c *gin.Context) {
		role := GetRole(c)
		if role == RoleAdmin {
			c.Next()
			return
		}
		if role != RoleOperator && role != RoleViewer {
			RespondError(c, http.StatusUnauthorized, "Unauthorized.")
			c.Abort()
			return
		}
		if !staffRouteAllowed(role, c.Request.Method, c.FullPath()) {
			RespondError(c, http.StatusForbidden, "This route requires an administrator session.")
			c.Abort()
			return
		}
		c.Next()
	}
}

// staffRoutes maps a route to the lowest tier that may use it. It exists for the
// REST routes that a viewer or operator legitimately needs — the node list and a
// node's detail are what the panel shows them — and every entry mirrors the
// method tier in `web/rpc/jsonrpc/admin.tiers.go`.
var staffRoutes = map[string]string{
	"GET /api/admin/client/list":  "viewer",
	"GET /api/admin/client/:uuid": "viewer",
	// The panel shell reads settings on every page. `admin:getSettings` omits the
	// API key and is viewer-tier in admin.tiers.go, so this endpoint has to agree
	// with it or a viewer's first page load is a 403.
	"GET /api/admin/settings/": "viewer",
}

func staffRouteAllowed(role, verb, route string) bool {
	min, ok := staffRoutes[verb+" "+route]
	if !ok {
		return false
	}
	rank := map[string]int{RoleViewer: 1, RoleOperator: 2, RoleAdmin: 3}
	return rank[role] >= rank[min]
}

func RequireRole(allowedRoles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		current := GetRole(c)
		for _, role := range allowedRoles {
			if current == role {
				if p := GetPrincipal(c); p != nil && p.Type == rpc.PrincipalAPIKey {
					method := rpc.APIKeyRouteMethod(c.Request.Method, c.FullPath())
					if method == "" || !rpc.CheckPrincipal(p, method) {
						RespondError(c, http.StatusForbidden, "API key scope does not allow this route; use an administrator session")
						c.Abort()
						return
					}
				}
				c.Next()
				return
			}
		}
		RespondError(c, http.StatusUnauthorized, "Unauthorized.")
		c.Abort()
	}
}

// GetRole 获取当前请求的角色
func GetRole(c *gin.Context) string {
	role, exists := c.Get("role")
	if !exists {
		return RoleGuest
	}
	if s, ok := role.(string); ok {
		return s
	}
	return RoleGuest
}

// --- 私有站点访问控制 ---

var publicPaths = []string{
	"/ping",
	"/api/public",
	"/api/login",
	"/api/me",
	"/api/oauth",
	"/api/oauth_callback",
	"/api/version",
	"/api/recent",
	"/api/admin",    // 由 RequireRole 处理
	"/api/clients/", // 由 RequireRole 处理
	"/api/preview/", // 预览令牌校验后放行
	// 状态徽章：uuid 就是能力凭证，渲染结果只有 up/down/maintenance/n/a，**不含节点名**
	// （标签来自 ?label=，默认 "status"），隐藏节点对匿名调用只回 n/a（见 api.Badge）。
	// 私有站点下它仍然必须公开：徽章唯一的存在理由就是贴在一个不需要登录的地方；而
	// /metrics 这类内容导出不在此列，它们仍然要求认证。
	"/api/badge/",
}

// PrivateSiteMiddleware 私有站点访问控制。
// 依赖 IdentityMiddleware 已设置的 role，对未认证的访客在私有站点模式下进行拦截。
func PrivateSiteMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 已认证用户直接放行
		if GetRole(c) != RoleGuest {
			c.Next()
			return
		}

		path := c.Request.URL.Path
		// Authentication bootstrap only; credential management stays private.
		if (c.Request.Method == http.MethodGet && path == "/api/komari-passkey/status") ||
			(c.Request.Method == http.MethodPost && (path == "/api/komari-passkey/authentication/options" || path == "/api/komari-passkey/authentication/verify")) {
			c.Next()
			return
		}

		// 公开路径直接放行
		for _, p := range publicPaths {
			if strings.HasPrefix(path, p) && !strings.HasPrefix(path, "/api/public/ip-info/") {
				c.Next()
				return
			}
		}

		// 非 API 路径直接放行（静态资源等）
		if !strings.HasPrefix(path, "/api") {
			c.Next()
			return
		}

		// 非私有站点直接放行
		privateSite, err := config.GetAs[bool](config.PrivateSiteKey, false)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "Failed to get configuration.")
			c.Abort()
			return
		}
		if !privateSite {
			c.Next()
			return
		}

		// 临时访问许可
		err = CheckShareKey(c)
		if err == nil {
			c.Next()
			return
		}
		var refused *sharelink.RefusedError
		switch {
		case !errors.As(err, &refused):
			RespondError(c, http.StatusInternalServerError, "Failed to get configuration.")
		case refused.RetryAfter > 0:
			SetRetryAfter(c, time.Duration(refused.RetryAfter)*time.Second)
			RespondError(c, http.StatusTooManyRequests, refused.Error())
		default:
			RespondError(c, http.StatusUnauthorized, "Private site is enabled, please login first.")
		}
		c.Abort()
	}
}

// shareKeyAccepted marks a request whose share link key was right.
const shareKeyAccepted = "share_key_accepted"

// CheckShareKey checks the share link key in the cookie of a request. The error is that of
// sharelink.Check.
//
// A wrong key costs its address a try, and browsers keep old ones, so ask only if the answer
// depends on it. A connection asks again for every message. Once its key was right, that needs
// no try.
func CheckShareKey(c *gin.Context) error {
	key, _ := c.Cookie(sharelink.KeyName)
	if c.GetBool(shareKeyAccepted) {
		return sharelink.Recheck(key)
	}
	_, err := sharelink.Check(c.ClientIP(), key)
	if err == nil {
		c.Set(shareKeyAccepted, true)
	}
	return err
}

func extractClientToken(c *gin.Context) string {
	if token, ok := c.Get("authenticated_agent_token"); ok {
		value, _ := token.(string)
		return value
	}
	token := c.Query("token")
	if token != "" {
		return token
	}
	// rpc2 约定:agent 经 ?Authorization=<token> 传入 client token。
	if token := c.Query("Authorization"); token != "" {
		return token
	}
	// agent 也可以经 Authorization: Bearer <token> 头传入，这是推荐路径：
	// 查询串会被 nginx / Cloudflare 的访问日志完整记录（现场实测：14 天日志里
	// 留下过 47 个不同的 agent token，其中 9 个仍是当天有效的凭据），头部不会。
	// 上面两个查询参数分支保留，新旧 agent 因此可以混跑。
	if auth := c.GetHeader("Authorization"); strings.HasPrefix(auth, "Bearer ") && len(auth) > len("Bearer ") {
		return auth[len("Bearer "):]
	}

	// Only legacy agent JSON reports carry body tokens. Never buffer uploads
	// or anonymous requests to unrelated routes during identity detection.
	//
	// This stays at the control-body limit even though the Agent channel itself
	// allows more (see MaxAgentControlBody): the sniff runs before authentication, so
	// widening it would let an unauthenticated body grow the panel's memory by the
	// same amount. It does not need the room — the only messages that carry a body
	// token are reports, and every filesystem result authenticates with ?token=.
	if c.Request.Method == http.MethodPost && c.Request.URL.Path == "/api/clients/v2/rpc" && c.GetHeader("Content-Encoding") == "" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxControlBody)
		bodyBytes, err := io.ReadAll(c.Request.Body)
		if err != nil {
			return ""
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		var bodyMap map[string]interface{}
		if len(bodyBytes) > 0 {
			if err := json.Unmarshal(bodyBytes, &bodyMap); err == nil {
				if tokenVal, exists := bodyMap["token"]; exists {
					if str, ok := tokenVal.(string); ok && str != "" {
						return str
					}
				}
			}
		}
	}

	return ""
}

func checkTokenAndGetUUID(token string) (string, error) {
	// Identity checks must not initialize or rebind the database during recovery.
	db := config.Database()
	if db == nil || token == "" || len(token) > 512 {
		return "", nil
	}
	var client models.Client
	err := db.Session(&gorm.Session{Logger: logger.Discard}).Select("uuid").Where("token = ?", token).Take(&client).Error

	if err == sql.ErrNoRows {
		return "", nil
	}
	if err == gorm.ErrRecordNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return client.UUID, nil
}

var ErrClientCredentialRetired = errors.New("client credential is no longer valid")

// ClientOperation captures body credentials before consumption. Its short side
// effects share the retirement gate, so validation cannot race commit + reset.
func ClientOperation(c *gin.Context, clientUUID string) func(context.Context, func() error) error {
	p := GetPrincipal(c)
	allowed := p != nil && ((p.Type == rpc.PrincipalUser && p.UserUUID != "") ||
		(p.Type == rpc.PrincipalAgent && p.ClientUUID == clientUUID && clientUUID != ""))
	isAgent := p != nil && p.Type == rpc.PrincipalAgent
	token := ""
	if isAgent {
		token = extractClientToken(c)
	}
	return func(ctx context.Context, fn func() error) error {
		if !allowed {
			return ErrClientCredentialRetired
		}
		return clientguard.With(ctx, clientUUID, func() error {
			if isAgent {
				current, err := clients.GetClientUUIDByTokenContext(ctx, token)
				if err != nil || current == "" || current != clientUUID {
					return ErrClientCredentialRetired
				}
			}
			return fn()
		})
	}
}
