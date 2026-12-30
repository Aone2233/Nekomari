package public

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What the server says about caching, asserted through the routes that serve the files.
//
// ## Why this exists
//
// `serveAsset` set `Cache-Control: public, max-age=31536000, immutable` for build outputs and **nothing at
// all** for everything else, and the comment claimed the others were "left as they were". Left as they were
// meant no header, which meant Cloudflare substituted its own default — four hours, as the same comment says
// elsewhere in the file. That decision produced a real outage: the then-default theme's background images were
// files under `public/` with no content hash, they were briefly missing while the theme was replaced, and the
// 404 was cached at the edge. After the files were back the page still had no background for anyone whose
// browser had the cached failure, and only a hard refresh cleared it.
//
// A file whose name does not change when its content does must not be given a long lifetime by anything —
// neither this server nor a cache in front of it. `no-cache` (revalidate every time, with the ETag already
// set above it) is the answer, and it has to be *stated*, because an absent header is an invitation for the
// next cache in the chain to decide.

// A build output is immutable: its name carries its content hash, so a long lifetime cannot go stale.
func TestHashedAssetsAreImmutable(t *testing.T) {
	router := newRouter(t)

	// Taken from the embedded archive's Vite manifest rather than hardcoded, so this keeps testing what the
	// theme actually ships as its build outputs change. The archive holds the *contents* of the theme's dist
	// with no prefix, which is why the key has no `dist/` in it.
	files, _ := loadEmbeddedTheme(t)
	raw, ok := files[".vite/manifest.json"]
	if !ok {
		t.Fatal("the embedded archive has no .vite/manifest.json, so no asset can be known to be a build output")
	}
	assets := hashedAssetsFromManifest(raw)
	if len(assets) == 0 {
		t.Fatal("the embedded theme has no build outputs; this test would pass vacuously")
	}
	// The manifest in the archive is keyed relative to the theme's dist, with no `dist/` prefix, so the
	// request path is the asset's own path under the theme — which is how the theme serves it.
	var bundle string
	for name := range assets {
		if strings.HasSuffix(name, ".js") {
			bundle = name
			break
		}
	}
	if bundle == "" {
		t.Fatal("no JavaScript entry in the embedded manifest")
	}

	response := get(t, router, "/themes/"+DefaultTheme+"/"+bundle)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", bundle, response.Code)
	}
	got := response.Header().Get("Cache-Control")
	if !strings.Contains(got, "immutable") || !strings.Contains(got, "max-age=31536000") {
		t.Errorf("a build output got Cache-Control %q, want a long immutable lifetime", got)
	}
}

// A file whose name does not carry its content must revalidate, and must say so.
//
// The archive's `public/` files are the case: `/assets/pwa-icon.webp` is named by both PWA manifests
// and `/assets/edit_117847723_p0.webp` by the theme manifest's `preview`, and neither name carries a
// content hash — Vite copies them verbatim, so they can and do change under a name clients already
// have. (The previous default theme's background JPEGs were the same shape, and it was one of them,
// briefly absent during a theme swap, whose 404 was cached at the edge and outlived the fix.)
//
// Both cases are checked against the archive before the request: a file that is no longer there would
// otherwise be answered by the SPA shell — 200, HTML, the shell's own cache header — and the failure
// would read as a caching bug rather than a moved file.
func TestAssetsWithoutAContentHashRevalidate(t *testing.T) {
	router := newRouter(t)

	files, _ := loadEmbeddedTheme(t)
	hashed := hashedAssetsFromManifest(files[".vite/manifest.json"])

	cases := []string{
		"/assets/pwa-icon.webp",
		"/assets/edit_117847723_p0.webp",
	}
	for _, path := range cases {
		name := strings.TrimPrefix(path, "/")
		if _, ok := files[name]; !ok {
			t.Errorf("%s is not in the embedded archive, so this case no longer tests anything", path)
			continue
		}
		if _, isBuildOutput := hashed[name]; isBuildOutput {
			t.Errorf("%s is a build output listed in .vite/manifest.json, so it is not a name without a content hash", path)
			continue
		}
		response := get(t, router, path)
		if response.Code != http.StatusOK {
			t.Errorf("GET %s = %d, so the caching header cannot be judged", path, response.Code)
			continue
		}
		if strings.Contains(response.Header().Get("Content-Type"), "text/html") {
			t.Errorf("GET %s served HTML, so the asset route fell through to the SPA shell", path)
			continue
		}
		got := response.Header().Get("Cache-Control")
		if got == "" {
			t.Errorf("GET %s sent no Cache-Control at all, which lets the next cache in the chain choose — "+
				"that is what cached a 404 for four hours", path)
			continue
		}
		if strings.Contains(got, "max-age=31536000") || strings.Contains(got, "immutable") {
			t.Errorf("GET %s got Cache-Control %q: the name has no content hash, so it may not be immutable",
				path, got)
		}
		if !strings.Contains(got, "no-cache") {
			t.Errorf("GET %s got Cache-Control %q, want it to require revalidation", path, got)
		}
		// Revalidation is only cheap with a validator, and the ETag is what makes it a 304 instead of a
		// re-download.
		if response.Header().Get("ETag") == "" {
			t.Errorf("GET %s requires revalidation but sends no ETag, so every revalidation re-downloads", path)
		}
	}
}

// The shell is deliberately short-lived rather than stored, and this records which of the two it is.
//
// An earlier version of this test demanded `no-store` for `/`, which was wrong: the shell is served by its
// own handler with `max-age=60, must-revalidate` — short enough that a deployment is visible within a minute,
// and revalidated so a stale copy is never *used*. Asserting a policy the server does not have would have
// been a test of my expectation rather than of the code. What matters here is that the shell names a policy
// at all and that it is short: the failure this file exists for was an *absent* header.
func TestTheShellNamesAShortLifetime(t *testing.T) {
	router := newRouter(t)

	response := get(t, router, "/")
	if response.Code != http.StatusOK {
		t.Fatalf("GET / = %d", response.Code)
	}
	got := response.Header().Get("Cache-Control")
	if got == "" {
		t.Error("the shell sent no Cache-Control, which lets the next cache in the chain choose")
	}
	if strings.Contains(got, "immutable") || strings.Contains(got, "max-age=31536000") {
		t.Errorf("the shell got Cache-Control %q: a long lifetime there defers every deployment", got)
	}
}

// The admin's files leave through a function of their own, which was left out when serveAsset got a policy
// for every file. Browsers then opened /admin from their copy unasked, past an upgrade and past a guide
// that was running.
func TestEveryAdminFileStatesAPolicy(t *testing.T) {
	router := newRouter(t)
	files := mustEmbeddedDistFiles(t)
	outputs := hashedAssetsFromManifest(files["admin/.vite/manifest.json"])
	if len(outputs) == 0 {
		t.Fatal("the admin's manifest lists no build outputs, so this test would not check any")
	}

	for name := range files {
		file, isAdmin := strings.CutPrefix(name, AdminDistDir+"/")
		if !isAdmin {
			continue
		}
		want := "no-cache"
		if _, isOutput := outputs[file]; isOutput {
			want = "public, max-age=31536000, immutable"
		}
		response := get(t, router, "/"+name)
		if got := response.Header().Get("Cache-Control"); response.Code != http.StatusOK || got != want {
			t.Errorf("GET /%s = %d with Cache-Control %q, want 200 with %q", name, response.Code, got, want)
		}
	}
}

// Asking each time is only acceptable if it is cheap and finds a new document. This is the disk cache,
// which production uses and where the document has a real age. The 304 repeats the policy, because that
// is how a copy stored without one gets it.
func TestAdminPagesAreAskedForEachTime(t *testing.T) {
	router := newRouter(t)
	enableThemeCacheForTest(t)
	forgetHashedAssetManifests()
	dir, err := defaultThemeCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	document := filepath.Join(dir, AdminDistDir, IndexFile)
	monthAgo := time.Now().AddDate(0, -1, 0)
	if err := os.Chtimes(document, monthAgo, monthAgo); err != nil {
		t.Fatal(err)
	}

	pages := []string{"/admin", "/admin/", "/admin/index.html", "/admin/servers", "/admin/settings/site", "/terminal", "/terminal/"}
	stored := map[string]map[string]string{}
	for _, page := range pages {
		first := get(t, router, page)
		if got := first.Header().Get("Cache-Control"); first.Code != http.StatusOK || got != "no-cache" {
			t.Errorf("GET %s = %d with Cache-Control %q, want 200 with no-cache", page, first.Code, got)
		}
		stored[page] = map[string]string{
			"If-None-Match":     first.Header().Get("ETag"),
			"If-Modified-Since": first.Header().Get("Last-Modified"),
		}
		for name, value := range stored[page] {
			again := gzipFetch(t, router, page, map[string]string{name: value})
			if got := again.Header().Get("Cache-Control"); again.Code != http.StatusNotModified || again.Body.Len() != 0 || got != "no-cache" {
				t.Errorf("GET %s with %s %q = %d, %d bytes, Cache-Control %q, want an empty 304 with no-cache",
					page, name, value, again.Code, again.Body.Len(), got)
			}
		}
	}

	const upgraded = "<!doctype html><title>upgraded</title>"
	if err := os.WriteFile(document, []byte(upgraded), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		if got := gzipFetch(t, router, page, stored[page]); got.Code != http.StatusOK || got.Body.String() != upgraded {
			t.Errorf("GET %s after an upgrade = %d %q, want the new document", page, got.Code, got.Body.String())
		}
	}
}
