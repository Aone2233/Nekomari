package admin

import (
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/gin-gonic/gin"
)

// ServePluginFile serves a static file from an installed plugin directory,
// used by injected plugin admin pages.
func ServePluginFile(c *gin.Context) {
	plugin.ServeFile(c.Writer, c.Request, c.Param("short"), c.Param("filepath"))
}
