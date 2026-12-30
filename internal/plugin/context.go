package plugin

import (
	"net"
	"net/http"

	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/dop251/goja"
	"github.com/gin-gonic/gin"
)

// principalContextKey stays in sync with web/api/principal.go:
// IdentityMiddleware stores the resolved principal under this gin key.
const principalContextKey = "principal"

// routeRequestContext builds the JS request context with the caller identity
// resolved by IdentityMiddleware. Raw credentials (session/client tokens) are
// intentionally not exposed.
func routeRequestContext(vm *goja.Runtime, c *gin.Context) *goja.Object {
	ctx := vm.NewObject()
	principal := rpcPrincipalFromGin(c)
	p := vm.NewObject()
	if principal != nil {
		_ = p.Set("type", principalTypeString(principal.Type))
		_ = p.Set("roles", principal.Roles)
		_ = p.Set("user_uuid", principal.UserUUID)
		_ = p.Set("client_uuid", principal.ClientUUID)
		_ = p.Set("is_api_key", principal.IsAPIKey)
	}
	_ = ctx.Set("principal", p)
	if role, ok := c.Get("role"); ok {
		if s, ok := role.(string); ok {
			_ = ctx.Set("role", s)
		}
	}
	if uuid, ok := c.Get("uuid"); ok {
		_ = ctx.Set("user_uuid", uuid)
	}
	if clientUUID, ok := c.Get("client_uuid"); ok {
		_ = ctx.Set("client_uuid", clientUUID)
	}
	_ = ctx.Set("remote_ip", c.ClientIP())
	_ = ctx.Set("user_agent", c.GetHeader("User-Agent"))
	return ctx
}

// hookContext is what the JS request context holds at the raw HTTP layer (before the gin
// identity middleware runs): only network metadata is available there.
type hookContext struct {
	remoteIP  string
	userAgent string
}

func (h hookContext) object(vm *goja.Runtime) *goja.Object {
	ctx := vm.NewObject()
	_ = ctx.Set("remote_ip", h.remoteIP)
	_ = ctx.Set("user_agent", h.userAgent)
	return ctx
}

func rpcPrincipalFromGin(c *gin.Context) *rpc.Principal {
	value, ok := c.Get(principalContextKey)
	if !ok {
		return nil
	}
	principal, _ := value.(*rpc.Principal)
	return principal
}

func principalTypeString(t rpc.PrincipalType) string {
	switch t {
	case rpc.PrincipalAgent:
		return "agent"
	case rpc.PrincipalUser:
		return "user"
	case rpc.PrincipalAPIKey:
		return "api_key"
	default:
		return "anonymous"
	}
}

// clientIP resolves the client address of a request that did not reach the router yet,
// by the router's own rules: a forwarding header counts only when it comes from a
// trusted proxy, because anyone can send one.
func (m *Manager) clientIP(r *http.Request) string {
	m.mu.RLock()
	engine := m.engine
	m.mu.RUnlock()
	if engine != nil {
		c := gin.CreateTestContextOnly(nil, engine)
		c.Request = r
		return c.ClientIP()
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
