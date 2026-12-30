package public

import (
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/gin-gonic/gin"
)

// ServePluginFile serves a public iframe page declared in a plugin manifest
// (visibility=public) and the files in its folder. It is reachable without
// authentication; the plugin must be enabled.
func ServePluginFile(c *gin.Context) {
	plugin.ServePublicFile(c.Writer, c.Request, c.Param("short"), c.Param("filepath"))
}
