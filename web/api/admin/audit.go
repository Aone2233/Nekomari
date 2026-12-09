package admin

import (
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/gin-gonic/gin"
)

// auditAdminAction records a privileged REST action against the signed-in account.
//
// The handlers under `/api/admin` share one middleware and do not go through the RPC
// dispatch that other admin work uses, so each of them either writes its own audit
// line or leaves no trace. The 2FA, user-update and favicon handlers already do; the
// ones that install or remove code (themes, the backup download) did not, which is
// the gap this exists to close.
//
// The actor is read with the two-value form on purpose: `c.Get("uuid")` is absent in
// a unit test that calls the handler directly, and a type assertion on the result
// would turn that into a panic inside a request path.
func auditAdminAction(c *gin.Context, message, msgType string) {
	value, _ := c.Get("uuid")
	actor, _ := value.(string)
	auditlog.Log(c.ClientIP(), actor, message, msgType)
}
