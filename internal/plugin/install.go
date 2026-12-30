package plugin

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/restorearchive"
)

// stagingPrefix starts the name of the directory an install works in, followed by the
// plugin's short name and a random number. It sits next to the plugins so the final
// rename stays on one filesystem, and cannot be mistaken for one because a short name
// has no dot.
const stagingPrefix = ".install-"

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

// PackageManifest returns the validated manifest of a plugin ZIP without installing
// it, so a caller can refuse a package that is not the one it asked for.
func PackageManifest(zipPath string) (models.Plugin, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return models.Plugin{}, fmt.Errorf("failed to open ZIP file: %v", err)
	}
	defer r.Close()
	return readPackageManifest(r.File)
}

func readPackageManifest(files []*zip.File) (models.Plugin, error) {
	var info models.Plugin
	if err := validatePluginArchive(files); err != nil {
		return info, err
	}

	var manifest *zip.File
	for _, f := range files {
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
	return info, CheckKomariVersion(info.Komari)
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
// package instead of being skipped. The package is extracted and checked on the
// side first, so one that is refused leaves the installed plugin running. Only then
// is a running plugin unloaded, replaced and restored to its persisted enabled state.
//
// That restore is why replacing an enabled plugin needs authorization: the
// approval hash covers the declared permissions and not the code, so a package
// with the same short and permissions runs at once under the old grant. A
// package for a disabled or unknown plugin stays inert until SetEnabled, which
// has its own gate.
func InstallZipAuthorized(zipPath string, authorize ReplaceAuthorizer) (models.Plugin, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return models.Plugin{}, fmt.Errorf("failed to open ZIP file: %v", err)
	}
	defer r.Close()
	info, err := readPackageManifest(r.File)
	if err != nil {
		return info, err
	}

	defer global.lockPlugin(info.Short)()
	if global.stateStore().anyEnabled(info.Short) {
		if authorize == nil {
			return info, ErrReplaceUnauthorized
		}
		if err := authorize(info); err != nil {
			return info, err
		}
	}
	return info, global.replacePlugin(info, r.File)
}

// replacePlugin swaps the installed files for the validated archive and brings
// the plugin back up when it was enabled. The caller holds the plugin's lock.
func (m *Manager) replacePlugin(info models.Plugin, files []*zip.File) error {
	if err := os.MkdirAll(DataDir, 0755); err != nil {
		return fmt.Errorf("failed to create plugin directory: %v", err)
	}
	staging, err := os.MkdirTemp(DataDir, stagingPrefix+info.Short+"-")
	if err != nil {
		return fmt.Errorf("failed to create plugin directory: %v", err)
	}
	dir := filepath.Join(DataDir, info.Short)
	defer finishInstall(staging, dir)
	next := filepath.Join(staging, "next")
	if err := extractPluginArchive(files, next); err != nil {
		return err
	}
	if err := checkExtracted(next, info); err != nil {
		return err
	}

	st := m.stateStore().get(info.Short)
	if st.Pages == "" && !st.Enabled {
		// Files that nobody has agreed to yet, unlike the update of a plugin that is on:
		// that one had to be authorized, and it must not go off because of a page it had
		// all along. This is saved first, so that no new page can run unasked.
		st.Pages = pagesUnapproved
		if err := m.stateStore().set(info.Short, st); err != nil {
			return err
		}
	}
	m.stop(info.Short)
	err = swapPluginDirectory(staging, dir)
	if st.Enabled {
		restartErr := m.restartPlugin(info.Short)
		switch {
		case restartErr == nil || err != nil:
		case errors.Is(restartErr, ErrPermissionApprovalRequired):
			err = fmt.Errorf("plugin installed but left disabled, enable it to review its new permissions: %w", restartErr)
		default:
			err = fmt.Errorf("plugin reinstalled but reload failed: %w", restartErr)
		}
	}
	if err != nil {
		return &partialInstallError{cause: err}
	}
	return nil
}

// checkExtracted verifies the extracted files instead of the archive's listing: two
// entries can name the same file, and then the one read above is not the one that
// ended up on disk.
func checkExtracted(dir string, info models.Plugin) error {
	extracted, err := readManifest(dir)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(extracted, info) {
		return fmt.Errorf("plugin archive contains more than one %s", manifestFile)
	}
	if _, err := os.Stat(filepath.Join(dir, info.Entry)); err != nil {
		return fmt.Errorf("plugin entry %s does not exist", info.Entry)
	}
	for _, page := range info.Pages {
		if _, err := os.Stat(filepath.Join(dir, page.File)); err != nil {
			return fmt.Errorf("plugin page %s does not exist", page.File)
		}
	}
	return nil
}

// swapPluginDirectory puts the extracted files in place of dir. The old files wait in
// the staging directory until the new ones are there.
func swapPluginDirectory(staging, dir string) error {
	err := os.Rename(dir, filepath.Join(staging, "previous"))
	if err == nil || errors.Is(err, os.ErrNotExist) {
		err = os.Rename(filepath.Join(staging, "next"), dir)
	}
	if err != nil {
		return fmt.Errorf("failed to replace the plugin directory: %w", errors.Join(err, putBack(staging, dir)))
	}
	return nil
}

// putBack returns the old files when a swap stopped between its two renames. In every
// other case dir exists, or there were no old files, and it does nothing.
func putBack(staging, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err := os.Rename(filepath.Join(staging, "previous"), dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// finishInstall removes a staging directory, unless it still holds the only copy of
// the plugin.
func finishInstall(staging, dir string) {
	if putBack(staging, dir) == nil {
		_ = os.RemoveAll(staging)
	}
}

// finishInterruptedInstalls cleans up after a panel that stopped during an install.
// It runs at startup, before any plugin is loaded.
func finishInterruptedInstalls() {
	leftovers, _ := filepath.Glob(filepath.Join(DataDir, stagingPrefix+"*"))
	for _, staging := range leftovers {
		short := strings.TrimPrefix(filepath.Base(staging), stagingPrefix)
		if at := strings.LastIndexByte(short, '-'); at > 0 {
			finishInstall(staging, filepath.Join(DataDir, short[:at]))
		}
	}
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
		// A name that a restore refuses would make every later backup useless.
		name, err := filepath.Rel(dir, path)
		if err != nil || name != "." && !restorearchive.ValidName(filepath.ToSlash(name)) {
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
		_ = rc.Close()
		// A full disk may only show up when the file is closed.
		if err := errors.Join(copyErr, outFile.Close()); err != nil {
			return fmt.Errorf("failed to extract file: %v", err)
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
