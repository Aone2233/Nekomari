//go:build !linux

package admin

// exchangeThemeDirectories is Linux-only. Every other target replaces an
// installed theme with two renames and accepts the window between them.
func exchangeThemeDirectories(dir, stage string) (bool, error) {
	return false, nil
}
