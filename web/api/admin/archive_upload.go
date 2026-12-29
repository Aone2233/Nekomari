package admin

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Aone2233/nekomari/internal/lifecycle"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/web/backup"
	"github.com/Aone2233/nekomari/web/upload"
	"github.com/gin-gonic/gin"
)

func NewArchiveUploadHandler() *upload.Handler {
	handler := upload.NewHandler(upload.DefaultStore, map[upload.Purpose]upload.Finalizer{
		upload.PurposeBackup: finalizeBackupUpload,
		upload.PurposePlugin: finalizePluginUpload,
		upload.PurposeTheme:  finalizeThemeUpload,
	})
	// Restoring a backup replaces the whole database — users, sessions, API keys,
	// settings — and restarts into it. That is more than `admin:dbExec` does, and
	// `dbExec` needs a second factor; so did this not, and the pair was reachable
	// with one session cookie: download the backup, edit it, stage it, restart into
	// an account of your own. The theme purpose stays open. So does starting a
	// plugin upload, because the package is not known yet: a new or disabled plugin
	// is inert until it is enabled, which is gated, and finalizePluginUpload asks for
	// the code when the package would replace an enabled one.
	handler.SensitivePurposes = map[upload.Purpose]bool{upload.PurposeBackup: true}
	return handler
}

func finalizeBackupUpload(_ *gin.Context, session upload.Session) (upload.Result, error) {
	archive, err := os.Open(session.ArchivePath)
	if err != nil {
		return upload.Result{}, fmt.Errorf("open merged backup: %w", err)
	}
	if err := backup.StageUploadedBackup(archive, session.Metadata.Filename); err != nil {
		_ = archive.Close()
		return upload.Result{}, err
	}
	if err := archive.Close(); err != nil {
		// The staged file owns its own complete copy; a read-only source close
		// cannot invalidate it or safely turn this into a retryable failure.
		logger.Warnf("admin-api", "Could not close the merged backup source: %v", err)
	}

	go func() {
		logger.InfoArgs("admin-api", "Backup uploaded, requesting a clean restart in 2 seconds...")
		time.Sleep(2 * time.Second)
		lifecycle.RequestRestart(lifecycle.RestartForBackupRestore)
	}()

	return upload.Result{
		Message: "Backup uploaded successfully. The service will apply it after a clean shutdown.",
		Data:    map[string]string{"path": filepath.Join(".", "data", "backup.zip")},
	}, nil
}

func finalizePluginUpload(c *gin.Context, session upload.Session) (upload.Result, error) {
	info, err := installPluginPackage(c, session.ArchivePath, "upload")
	if err != nil {
		return upload.Result{}, err
	}
	return upload.Result{Message: "插件上传成功", Data: info}, nil
}

func finalizeThemeUpload(c *gin.Context, session upload.Session) (upload.Result, error) {
	info, err := extractAndValidateTheme(session.ArchivePath)
	if err != nil {
		return upload.Result{}, err
	}
	// A failed install puts the previous theme back, so only a success changed
	// anything. The version is free text from the package: quoted and cut.
	auditAdminAction(c, fmt.Sprintf("install theme:%s version %.64q from upload", info.Short, info.Version), "warn")
	return upload.Result{Message: "主题上传成功", Data: info}, nil
}
