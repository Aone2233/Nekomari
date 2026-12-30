package plugin

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
)

// ServeFile answers a request for a file in an installed plugin's directory, for its
// pages in the admin panel.
func ServeFile(w http.ResponseWriter, r *http.Request, short, name string) {
	servePage(w, r, short, name)
}

// ServePublicFile answers a request, without a login, for a file that belongs to a
// public iframe page of an enabled plugin: the page itself and what lies in its folder,
// except for admin pages. The plugin's own top folder also holds its script, its
// manifest and whatever it writes there, so of a public page in that folder only the
// page is public.
func ServePublicFile(w http.ResponseWriter, r *http.Request, short, name string) {
	if !isPublicFile(short, name) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	servePage(w, r, short, name)
}

func isPublicFile(short, name string) bool {
	if !validShort(short) || !global.stateStore().get(short).Enabled {
		return false
	}
	info, err := readInstalled(short)
	if err != nil {
		return false
	}
	name = filepath.Clean(strings.TrimPrefix(name, "/"))
	nearby, adminPage := false, false
	for _, page := range info.Pages {
		if page.Type != models.PageTypeIframe {
			continue
		}
		file := filepath.Clean(page.File)
		if page.Visibility != models.PageVisibilityPublic {
			adminPage = adminPage || name == file || filepath.Join(name, "index.html") == file
			continue
		}
		if name == file {
			return true
		}
		folder := filepath.Dir(file)
		nearby = nearby || folder != "." && (name == folder || strings.HasPrefix(name, folder+string(os.PathSeparator)))
	}
	return nearby && !adminPage
}

func servePage(w http.ResponseWriter, r *http.Request, short, name string) {
	if !validShort(short) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	file, isIndex, err := openInside(short, "", strings.TrimPrefix(name, "/"))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer file.Close()
	if isIndex && !strings.HasSuffix(r.URL.Path, "/") {
		// Without the slash the page's relative links would lead one folder too high.
		target := path.Base(r.URL.Path) + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusMovedPermanently)
		return
	}
	if !PagesMayRun(short) {
		// The plugin list shows icons from here before anything is approved, so the file is
		// still sent, but a page gets no script and no access to the panel.
		w.Header().Add("Content-Security-Policy", "sandbox")
	}
	serveOpened(w, r, file)
}

// serveOpened sends a file from openInside with the usual content type, range and
// cache handling.
func serveOpened(w http.ResponseWriter, r *http.Request, file *os.File) {
	info, err := file.Stat()
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// openInside opens name below a folder of an installed plugin ("" is the plugin's
// directory itself). For a directory it opens the index.html in it and sets isIndex.
//
// A symlink may lead to the plugin's directory or its storage, the two places its
// script can use, and nowhere else: whatever is opened here is handed to visitors. The
// final open is confined by the operating system, so a link that changes in between
// does not get around that.
func openInside(short, folder, name string) (file *os.File, isIndex bool, err error) {
	if name == "" {
		name = "."
	}
	if !filepath.IsLocal(name) {
		return nil, false, fmt.Errorf("invalid plugin file path %q", name)
	}
	plugin, err := filepath.Abs(filepath.Join(DataDir, short))
	if err != nil {
		return nil, false, err
	}
	storage, err := filepath.Abs(filepath.Join(StorageDir, short))
	if err != nil {
		return nil, false, err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(plugin, folder, name))
	if err != nil {
		return nil, false, err
	}
	for _, base := range []string{plugin, storage} {
		base, err := filepath.EvalSymlinks(base)
		if err != nil {
			continue // a plugin without storage
		}
		if inside, err := filepath.Rel(base, target); err == nil && filepath.IsLocal(inside) {
			return openRegular(base, inside)
		}
	}
	return nil, false, fmt.Errorf("plugin file %q lies outside the plugin", name)
}

func openRegular(base, name string) (file *os.File, isIndex bool, err error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err == nil && info.IsDir() {
		name, isIndex = filepath.Join(name, "index.html"), true
		info, err = root.Stat(name)
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, errors.New("not a regular file") // opening a pipe would block
	}
	file, err = root.Open(name)
	return file, isIndex, err
}
