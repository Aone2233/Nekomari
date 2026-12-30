package client

import (
	"net/http"

	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/secretcmp"
	"github.com/Aone2233/nekomari/utils"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/gin-gonic/gin"
)

// minAutoDiscoveryKey is how long the auto-discovery key has to be. A shorter one in the
// settings lets nobody in, as if there were none.
const minAutoDiscoveryKey = 12

var autoDiscoveryLimit = attempts.NewSharedSecret()

// RegisterClient creates a node for an agent that has the auto-discovery key.
func RegisterClient(c *gin.Context) {
	if !checkAutoDiscoveryKey(c) {
		return
	}
	name := c.Query("name")
	if name == "" {
		name = utils.GenerateRandomString(8)
	}
	name = "Auto-" + name
	uuid, token, err := clients.CreateClientWithName(name)
	if err != nil {
		api.RespondError(c, 500, "Failed to create client: "+err.Error())
		return
	}
	api.RespondSuccess(c, gin.H{"uuid": uuid, "token": token})
}

// checkAutoDiscoveryKey reports whether the request has the auto-discovery key, and answers it
// if not. The answer to a wrong key does not tell whether auto-discovery is in use.
func checkAutoDiscoveryKey(c *gin.Context) bool {
	auth := c.GetHeader("Authorization")
	if auth == "" {
		api.RespondError(c, http.StatusForbidden, "Invalid AutoDiscovery Key")
		return false
	}
	verdict, err := autoDiscoveryLimit.Check(c.ClientIP(), auth, func() (bool, error) {
		key, err := config.GetAs[string](config.AutoDiscoveryKeyKey, "")
		return len(key) >= minAutoDiscoveryKey && secretcmp.Equal("Bearer "+key, auth), err
	})
	switch {
	case err != nil:
		api.RespondError(c, http.StatusInternalServerError, "Failed to get AutoDiscovery Key: "+err.Error())
	case verdict.RetryAfter > 0:
		api.SetRetryAfter(c, verdict.RetryAfter)
		api.RespondError(c, http.StatusTooManyRequests, "Too many invalid AutoDiscovery Keys. Try again later.")
	case !verdict.Right:
		if verdict.Counted && autoDiscoveryLimit.MayLog() {
			reason := "invalid key"
			if verdict.Last {
				reason = "too many invalid keys"
			}
			auditlog.Log(c.ClientIP(), "", "auto-discovery refused: "+reason, "warn")
		}
		api.RespondError(c, http.StatusForbidden, "Invalid AutoDiscovery Key")
	}
	return verdict.Right
}
