package admin

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Aone2233/nekomari/internal/restorearchive"
)

// Only directory replacement and deletion need serialization. Slow downloads
// and decompression can proceed independently.
var themeMutationMu sync.Mutex

// A staging directory is created immediately before the extraction that fills
// it, so anything this old cannot belong to a live install: its process died.
// Nothing else removes it, and it is a full copy of a theme.
const (
	themeStagingPrefix = ".install-"
	themeStagingMaxAge = time.Hour
)

// sweepThemeStaging drops staging directories left behind by a crash. It runs
// before an install creates its own, and the age guard is what keeps it from
// deleting a concurrent extraction that is still filling its directory.
func sweepThemeStaging(root string, now time.Time) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), themeStagingPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < themeStagingMaxAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, entry.Name()))
	}
}

func saveThemeArchive(data []byte) (string, error) {
	file, err := os.CreateTemp("", "nekomari-theme-*.zip")
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func installThemeFiles(short string, files []*zip.File) error {
	if !isValidMarketShort(short) {
		return errors.New("无效的主题名称")
	}
	const root = "data/theme"
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	sweepThemeStaging(root, time.Now())
	// Same filesystem as the destination. ListThemes only sees the parent
	// directory, which has no manifest and cannot be a valid theme short.
	work, err := os.MkdirTemp(root, themeStagingPrefix)
	if err != nil {
		return err
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(work)
		}
	}()
	next := filepath.Join(work, "next")
	if err := os.Mkdir(next, 0o755); err != nil {
		return err
	}
	for _, file := range files {
		if err := extractThemeEntry(next, file); err != nil {
			return fmt.Errorf("解压主题文件 %q 失败: %w", file.Name, err)
		}
	}

	themeMutationMu.Lock()
	defer themeMutationMu.Unlock()
	dest := filepath.Join(root, short)
	previous := filepath.Join(work, "previous")
	info, err := os.Lstat(dest)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(next, dest)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("主题目标不是目录")
	}
	// One rename where the filesystem allows it, so a request for a theme file
	// during an update is served either the old or the new copy rather than a
	// missing directory.
	if swapped, err := exchangeThemeDirectories(dest, next); err != nil {
		return err
	} else if swapped {
		// next now holds the previous copy; the deferred cleanup removes it.
		return nil
	}
	// Two renames elsewhere. A reader can see the directory missing in between,
	// and a crash exactly there leaves the old copy at previous.
	if err := os.Rename(dest, previous); err != nil {
		return err
	}
	if err := os.Rename(next, dest); err != nil {
		if restoreErr := os.Rename(previous, dest); restoreErr != nil {
			keepBackup = true
			return fmt.Errorf("主题切换失败，旧版保留在 %s: %w", previous, errors.Join(err, restoreErr))
		}
		return err
	}
	return nil
}

func extractThemeEntry(root string, file *zip.File) error {
	if !filepath.IsLocal(file.Name) || strings.Contains(file.Name, "\\") {
		return errors.New("无效的主题文件路径")
	}
	// 恢复流程不接受的文件名会让之后的每个备份都无法使用。
	if name := filepath.ToSlash(filepath.Clean(file.Name)); name != "." && !restorearchive.ValidName(name) {
		return errors.New("无效的主题文件路径")
	}
	path := filepath.Join(root, file.Name)
	if file.FileInfo().IsDir() {
		return os.MkdirAll(path, 0o755)
	}
	if !file.Mode().IsRegular() {
		return errors.New("仅支持普通文件和目录")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	src, err := file.Open()
	if err != nil {
		return err
	}
	// Reject duplicate paths, including a second copy of the manifest.
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return errors.Join(err, src.Close())
	}
	_, copyErr := io.Copy(dst, src)
	return errors.Join(copyErr, dst.Close(), src.Close())
}
