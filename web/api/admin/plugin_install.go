package admin

import (
	"fmt"
	"net/http"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/gin-gonic/gin"
)

// installPluginPackage is the one way a request installs a plugin package.
//
// Replacing an enabled plugin runs the new code immediately under the permissions
// approved for the old one, so it needs the same second factor as enabling a
// plugin. Every install is recorded with where the package came from, including
// one that failed after it had started changing the installed plugin.
func installPluginPackage(c *gin.Context, zipPath, origin string) (models.Plugin, error) {
	replaced := false
	info, err := plugin.InstallZipAuthorized(zipPath, func(models.Plugin) error {
		if err := authorizePluginReplace(c); err != nil {
			return err
		}
		replaced = true
		return nil
	})
	if err != nil && !plugin.InstallChangedPlugin(err) {
		return info, err
	}
	// The version is free text from the package: quoted and cut, so it can neither
	// forge a second line nor fill the log.
	message := fmt.Sprintf("install plugin:%s version %.64q from %.300s", info.Short, info.Version, origin)
	if replaced {
		message += " (replaced an enabled plugin)"
	}
	if err != nil {
		message += " (failed after changes began)"
	}
	auditAdminAction(c, message, "warn")
	return info, err
}

// authorizePluginReplace checks the second factor once per request, so a code that
// expires while a market package downloads is not refused by the second check.
func authorizePluginReplace(c *gin.Context) error {
	const verified = "plugin_replace_verified"
	if c.GetBool(verified) {
		return nil
	}
	if err := api.VerifySensitive2FA(c); err != nil {
		return err
	}
	c.Set(verified, true)
	return nil
}

func respondPluginInstallError(c *gin.Context, err error) {
	if api.RespondSensitive2FARefusal(c, err) {
		return
	}
	api.RespondError(c, http.StatusBadRequest, err.Error())
}
