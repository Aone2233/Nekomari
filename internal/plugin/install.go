package plugin

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
)

// ErrReplaceUnauthorized is returned by InstallZip when the package would
// replace an enabled plugin and nobody authorized that.
var ErrReplaceUnauthorized = errors.New("replacing an enabled plugin requires authorization")

// ReplaceAuthorizer decides whether an enabled plugin may be replaced by the
// package whose validated manifest it receives. An error refuses the install
// before anything is unloaded or removed.
type ReplaceAuthorizer func(models.Plugin) error

// partialInstallError marks a failure that happened once the installer had
// started changing the installed plugin. The text is the cause's own.
type partialInstallError struct{ cause error }

func (e *partialInstallError) Error() string { return e.cause.Error() }
func (e *partialInstallError) Unwrap() error { return e.cause }

// InstallChangedPlugin reports whether a failed install had already started
// changing the installed plugin, so callers can record it.
func InstallChangedPlugin(err error) bool {
	var partial *partialInstallError
	return errors.As(err, &partial)
}

// InstallZip installs a package but refuses to replace an enabled plugin. It
// fails closed so a new caller cannot swap running code by forgetting the
// check; request handlers use InstallZipAuthorized.
func InstallZip(zipPath string) (models.Plugin, error) {
	return InstallZipAuthorized(zipPath, nil)
}

// InstallZipAuthorized validates a plugin ZIP and extracts it into DataDir/<short>.
// The archive must contain komari-plugin.json at its root. Archive limits
// mirror the theme package format; path-traversal entries reject the whole
// package instead of being skipped. Reinstalling over a running plugin
// unloads it first and restores it to its persisted enabled state when the
// extraction succeeds.
//
// That restore is why replacing an enabled plugin needs authorization: the
// approval hash covers the declared permissions and not the code, so a package
// with the same short and permissions runs at once under the old grant. A
// package for a disabled or unknown plugin stays inert until SetEnabled, which
// has its own gate.
func InstallZipAuthorized(zipPath string, authorize ReplaceAuthorizer) (models.Plugin, error) {
	var info models.Plugin
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return info, fmt.Errorf("failed to open ZIP file: %v", err)
	}
	defer r.Close()

	if err := validatePluginArchive(r.File); err != nil {
		return info, err
	}

	var manifest *zip.File
	for _, f := range r.File {
		if f.Name == manifestFile {
			manifest = f
			break
		}
	}
	if manifest == nil {
		return info, fmt.Errorf("plugin manifest %s not found, not a valid plugin package", manifestFile)
	}

	rc, err := manifest.Open()
	if err != nil {
		return info, fmt.Errorf("failed to read plugin manifest: %v", err)
	}
	configData, readErr := io.ReadAll(io.LimitReader(rc, maxPluginManifestSize+1))
	_ = rc.Close()
	if readErr != nil {
		return info, fmt.Errorf("failed to read plugin manifest: %v", readErr)
	}
	if len(configData) > maxPluginManifestSize {
		return info, fmt.Errorf("plugin manifest exceeds the %d byte limit", maxPluginManifestSize)
	}
	if err := json.Unmarshal(configData, &info); err != nil {
		return info, fmt.Errorf("invalid plugin manifest: %v", err)
	}
	if err := validateManifest(&info); err != nil {
		return info, err
	}
	if err := CheckKomariVersion(info.Komari); err != nil {
		return info, err
	}

	// Read once: the same answer decides the authorization and the restart, so a
	// plugin that was disabled at the check is never started by this install.
	restart := global.stateStore().get(info.Short).Enabled
	if global.stateStore().anyEnabled(info.Short) {
		if authorize == nil {
			return info, ErrReplaceUnauthorized
		}
		if err := authorize(info); err != nil {
			return info, err
		}
	}

	if err := replacePlugin(info, r.File, restart); err != nil {
		return info, &partialInstallError{cause: err}
	}
	return info, nil
}

// replacePlugin swaps the installed files for the validated archive and brings
// the plugin back up when it was enabled.
func replacePlugin(info models.Plugin, files []*zip.File, restart bool) error {
	if err := global.unload(info.Short); err != nil && !errors.Is(err, errNotLoaded) {
		return fmt.Errorf("failed to unload running plugin %q before reinstall: %w", info.Short, err)
	}

	dir := filepath.Join(DataDir, info.Short)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("failed to remove existing plugin directory: %v", err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create plugin directory: %v", err)
	}
	if err := extractPluginArchive(files, dir); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, info.Entry)); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("plugin entry %s does not exist", info.Entry)
	}
	for _, page := range info.Pages {
		if _, err := os.Stat(filepath.Join(dir, page.File)); err != nil {
			_ = os.RemoveAll(dir)
			return fmt.Errorf("plugin page %s does not exist", page.File)
		}
	}
	if restart {
		if err := global.restartPlugin(info.Short); err != nil {
			return fmt.Errorf("plugin reinstalled but reload failed: %w", err)
		}
	}
	return nil
}

func validatePluginArchive(files []*zip.File) error {
	if len(files) > maxPluginArchiveFiles {
		return fmt.Errorf("plugin archive has more than %d files", maxPluginArchiveFiles)
	}
	var total uint64
	for _, file := range files {
		if file.FileInfo().IsDir() {
			continue
		}
		if file.UncompressedSize64 > maxPluginFileSize {
			return fmt.Errorf("plugin file %s exceeds the %d byte limit", file.Name, maxPluginFileSize)
		}
		total += file.UncompressedSize64
		if total > maxPluginExtractedSize {
			return fmt.Errorf("plugin archive exceeds the %d byte extraction limit", maxPluginExtractedSize)
		}
	}
	return nil
}

func extractPluginArchive(files []*zip.File, dir string) error {
	for _, f := range files {
		path := filepath.Join(dir, f.Name)
		if !withinDir(path, dir) {
			return fmt.Errorf("plugin archive contains an invalid path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0755); err != nil {
				return fmt.Errorf("failed to create directory: %v", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return fmt.Errorf("failed to create directory: %v", err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("failed to open archive file: %v", err)
		}
		outFile, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("failed to create file: %v", err)
		}
		_, copyErr := io.Copy(outFile, rc)
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return fmt.Errorf("failed to extract file: %v", copyErr)
		}
	}
	return nil
}

// withinDir reports whether path stays inside dir after cleaning.
func withinDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}
