//go:build linux

package admin

import (
	"errors"

	"golang.org/x/sys/unix"
)

// exchangeThemeDirectories swaps two directories with one rename, so no reader
// observes the theme path missing. It reports false when the platform or the
// filesystem cannot exchange them, leaving both paths untouched so the caller
// can fall back to two renames.
func exchangeThemeDirectories(dir, stage string) (bool, error) {
	err := unix.Renameat2(unix.AT_FDCWD, dir, unix.AT_FDCWD, stage, unix.RENAME_EXCHANGE)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EINVAL),
		errors.Is(err, unix.EOPNOTSUPP), errors.Is(err, unix.EXDEV):
		// ENOSYS: an old kernel or a seccomp filter. EINVAL/EOPNOTSUPP: a
		// filesystem without exchange support, such as some network mounts.
		return false, nil
	default:
		return false, err
	}
}
