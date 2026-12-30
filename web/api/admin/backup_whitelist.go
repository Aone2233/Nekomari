package admin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Aone2233/nekomari/internal/restorearchive"
)

// backupWhitelist 定义需要备份的 ./data/ 下文件/目录（相对路径）。
// 目录项会递归包含其下所有文件。新增需持久化数据时在此追加。
//
// 注意：komari.db 与 metrics.db 都不在白名单中——它们通过 DownloadBackup 中的
// SQLite VACUUM INTO 单独备份，确保一致性快照。
//
// metrics.db 尤其不能按普通文件复制：它跑在 WAL 模式下，主文件里没有仍在 -wal
// 的 rollup，而 -wal/-shm 又不在白名单里（恢复时 dbcore 还会主动删除它们），
// 于是归档看起来完整、恢复后却静默丢掉最近的数据。
var backupWhitelist = []string{
	"favicon.ico",
	"font.ttf",
	"theme/",
	"plugin/",
	// 插件的长期数据。这个字面量曾经是 "plguin-data/"，而运行时写的是
	// plugin.StorageDir = "./data/plugin-data"（见 internal/plugin/plugin.go）——
	// 于是备份报告成功，却静默丢掉了每个插件的持久状态。拼写错误能溜过去，是因为
	// 不存在的白名单项被设计成静默跳过，而且没有任何测试把这份名单和运行时自己的
	// 目录常量对起来。backup_whitelist_test.go 现在会做这个对照。
	"plugin-data/",
}

// copyWhitelistedFiles 将白名单中存在的文件/目录复制到临时目录。
// 不存在的项静默跳过，确保白名单扩展的向前兼容。
func copyWhitelistedFiles(tempDir string) error {
	return copyWhitelistedFilesFrom(filepath.Join(".", "data"), tempDir)
}

func copyWhitelistedFilesFrom(dataDir, tempDir string) error {
	for _, relPath := range backupWhitelist {
		src := filepath.Join(dataDir, relPath)
		info, err := os.Stat(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("stat whitelist entry %s: %v", relPath, err)
		}
		if info.IsDir() {
			if err := copyDir(src, filepath.Join(tempDir, relPath)); err != nil {
				return fmt.Errorf("copy whitelist dir %s: %v", relPath, err)
			}
		} else {
			if err := copyFile(src, filepath.Join(tempDir, relPath)); err != nil {
				return fmt.Errorf("copy whitelist file %s: %v", relPath, err)
			}
		}
	}
	return nil
}

// copyDir 递归复制目录到目标路径。
//
// 恢复流程不接受的文件名在这里就报错并指明是哪个文件：否则备份会显示成功，直到需要
// 恢复的那一刻才发现整个归档被拒绝。遍历期间消失的文件（插件的临时文件）和悬空的符号
// 链接没有内容可备份，直接跳过。
func copyDir(srcDir, dstDir string) error {
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if !restorearchive.ValidName(filepath.ToSlash(rel)) {
			return fmt.Errorf("a backup with the file name %q could not be restored; rename or delete it first", path)
		}
		dst := filepath.Join(dstDir, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0755)
		}
		if err := copyFile(path, dst); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}
