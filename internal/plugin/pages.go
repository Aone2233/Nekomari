package plugin

import (
	"fmt"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/managedconfig"
)

// Values of PluginState.Pages. A plugin that was installed before its pages needed an
// approval has neither, and nobody is asked about it.
const (
	pagesUnapproved = "unapproved"
	pagesApproved   = "approved"
)

// declaresPages reports whether the plugin brings HTML of its own into the panel: a page,
// or markup in the text of its settings. Its script runs with the session of whoever opens
// it, which for an admin is as much as any permission can give.
func declaresPages(info models.Plugin) bool {
	for _, item := range managedconfig.Items(info.Configuration) {
		// The text is one string or one per language.
		if item.Type == "textbox" && strings.Contains(fmt.Sprint(item.Name), "<") {
			return true
		}
	}
	return len(info.Pages) > 0
}

// approvalMissing reports whether the plugin declares something that nobody agreed to.
func approvalMissing(info models.Plugin, st PluginState) bool {
	return permissionsRequireApproval(info.Permissions) && st.ApprovedPermissionsHash != approvalPermissionsHash(info.Permissions) ||
		declaresPages(info) && st.Pages == pagesUnapproved
}

// approve records the agreement to everything the plugin declares.
func (st *PluginState) approve(info models.Plugin) {
	if permissionsRequireApproval(info.Permissions) {
		st.ApprovedPermissionsHash = approvalPermissionsHash(info.Permissions)
	}
	if declaresPages(info) && st.Pages == pagesUnapproved {
		st.Pages = pagesApproved
	}
}

// PagesMayRun reports whether HTML from an installed plugin may run script in the panel:
// its files and the text of its forms. It must be switched on, because installing a package
// over a plugin that is switched off asks for nothing. And somebody must have agreed to its
// pages, or to a permission that reaches the panel's pages anyway.
func PagesMayRun(short string) bool {
	// readInstalled refuses another spelling of the name, which has no state of its own but
	// finds the same files where the filesystem ignores case.
	info, err := readInstalled(short)
	if err != nil || global.stateStore().load() != nil {
		return false
	}
	st := global.stateStore().get(short)
	if st.Pages == "" {
		return true
	}
	reaching := info.Permissions
	reaching.AllowListen = false // a port of its own is another origin
	return st.Enabled && !approvalMissing(info, st) &&
		(declaresPages(info) || permissionsRequireApproval(reaching))
}
