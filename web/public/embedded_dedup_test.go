package public

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 归档里只存一份后台界面。
//
// 装配脚本曾经把 frontend/dist/standalone/admin 复制到归档根的 admin/（/admin 的字面路径），
// 同时把 standalone/admin/ 那一份原样留在归档里（那是「/standalone/admin/...」的字面路径）。
// 两棵子树来自同一个源目录、逐字节相同：283 个文件、8.94 MiB，在二进制的内嵌载荷里存了两遍，
// 压缩后占 1.77 MiB（当时载荷的 31.7%），在每份磁盘缓存里又占 8.94 MiB。
//
// 现在只有 admin/ 一份，`/themes/default/dist/standalone/admin/...` 由 standaloneAdminAlias
// 映射过去。两条用例分工：第一条钉住「归档里确实只有一份」，第二条钉住「那条 URL 仍然返回同一
// 份字节」—— 只做第一条会让那条 URL 变成 404，只做第二条会让副本悄悄回来。
//
// dedupeAdminCopies 仍然保留，但它现在只对**手工打的旧归档**生效（那种归档里两份还在，
// 内存里没必要留第二份）。它只在逐字节相同时删，所以真分叉时失效方式是「没有优化」。

// TestTheEmbeddedArchiveStoresTheAdminOnlyOnce 检查真实归档：装配脚本不该再放第二份进去，
// 也就是解压后的原始条目里 standalone/admin/ 一个都不该有。
func TestTheEmbeddedArchiveStoresTheAdminOnlyOnce(t *testing.T) {
	raw, err := decodeEmbeddedDistEntries(embeddedDistArchive)
	if err != nil {
		t.Fatalf("the embedded archive does not decode: %v", err)
	}
	files, err := decodeEmbeddedDist(embeddedDistArchive)
	if err != nil {
		t.Fatalf("the embedded archive does not load: %v", err)
	}

	// 先在**未去重**的条目里数重复：如果从去重后的结果里推，归档哪天不再包含两份副本时，
	// 这个用例会静默地什么都不检查。
	duplicates := 0
	duplicateBytes := 0
	for name, content := range raw {
		relative, ok := strings.CutPrefix(name, standaloneAdminPrefix)
		if !ok {
			continue
		}
		canonical, exists := raw[AdminDistDir+"/"+relative]
		if !exists || !bytes.Equal(content, canonical) {
			continue
		}
		duplicates++
		duplicateBytes += len(content)
	}
	t.Logf("the archive carries %d byte-identical admin copies (%d bytes); the loaded archive holds %d entries instead of %d",
		duplicates, duplicateBytes, len(files), len(raw))

	if duplicates != 0 {
		t.Errorf("the archive still carries %d byte-identical admin copies (%d bytes, 1.77 MiB of the "+
			"compressed payload): script/embed-theme.mjs must not stage standalone/admin/ at all",
			duplicates, duplicateBytes)
	}
	if got, want := len(raw)-len(files), duplicates; got != want {
		t.Errorf("dedupe removed %d entries, want exactly the %d byte-identical copies", got, want)
	}

	// 去重之后：任何与 admin/ 逐字节相同的 standalone/admin/ 条目都必须不在了。
	for name, content := range files {
		relative, ok := strings.CutPrefix(name, standaloneAdminPrefix)
		if !ok {
			continue
		}
		canonical, exists := files[AdminDistDir+"/"+relative]
		if exists && bytes.Equal(content, canonical) {
			t.Errorf("%q is still stored a second time: /standalone/admin/... and /admin/... hold the same bytes in memory",
				name)
		}
	}

	// 而 admin/ 那一份一个都不能少：它才是 /admin 与 /admin/* 的字面路径。
	for name := range raw {
		if !strings.HasPrefix(name, AdminDistDir+"/") {
			continue
		}
		if _, ok := files[name]; !ok {
			t.Errorf("%q was dropped from the archive, but /admin serves from that subtree", name)
		}
	}
}

// TestDedupeAdminCopiesOnlyDropsIdenticalCopies 钉住去重的判据本身，包括它必须**拒绝**删的两种情形。
func TestDedupeAdminCopiesOnlyDropsIdenticalCopies(t *testing.T) {
	files := map[string][]byte{
		"index.html": []byte("root document"),

		// 逐字节相同：删掉 standalone 那一份。
		"admin/index.html":                          []byte("admin document"),
		"standalone/admin/index.html":               []byte("admin document"),
		"admin/assets/entry-0badc0de.js":            []byte("console.log(1);"),
		"standalone/admin/assets/entry-0badc0de.js": []byte("console.log(1);"),

		// 内容不同（未来某次构建分叉）：两份都留，错误的那个宁可不服务也不能服务错内容。
		"admin/assets/diverged-0badc0de.js":            []byte("older build"),
		"standalone/admin/assets/diverged-0badc0de.js": []byte("newer build"),

		// 只有 standalone 一份（admin/ 下没有）：没有可回退的对象，必须留下。
		"standalone/admin/assets/only-standalone.js": []byte("only here"),

		// 别的目录不受影响。
		"standalone/sla/sla.js": []byte("sla"),
	}

	dedupeAdminCopies(files)

	for _, dropped := range []string{
		"standalone/admin/index.html",
		"standalone/admin/assets/entry-0badc0de.js",
	} {
		if _, ok := files[dropped]; ok {
			t.Errorf("%q was not deduped although its admin/ twin is byte-identical", dropped)
		}
	}
	for _, kept := range []string{
		"admin/index.html",
		"admin/assets/entry-0badc0de.js",
		"standalone/admin/assets/diverged-0badc0de.js",
		"admin/assets/diverged-0badc0de.js",
		"standalone/admin/assets/only-standalone.js",
		"standalone/sla/sla.js",
		"index.html",
	} {
		if _, ok := files[kept]; !ok {
			t.Errorf("%q was dropped, but it is not an identical copy of admin/%s", kept, strings.TrimPrefix(kept, standaloneAdminPrefix))
		}
	}
	// 分叉的那一对：内容各自还在，谁都没被另一半顶替。
	if got := string(files["standalone/admin/assets/diverged-0badc0de.js"]); got != "newer build" {
		t.Errorf("the diverged standalone copy reads %q, want its own content", got)
	}
	if got := string(files["admin/assets/diverged-0badc0de.js"]); got != "older build" {
		t.Errorf("the diverged admin copy reads %q, want its own content", got)
	}
}

// TestTheStandaloneAdminPathServesTheSharedCopy 检查另一半：/standalone/admin/... 这条 URL
// 在归档只存一份之后仍然可达，且返回与 /admin/... 相同的字节。
//
// 必须走真实路由：归档里少了那些键，让这条 URL 还能工作的唯一原因是 openAsset 的别名回退；
// 只测 map 会得到「条目确实少了」却漏掉「那条 URL 变成了 404」。
func TestTheStandaloneAdminPathServesTheSharedCopy(t *testing.T) {
	router := newRouter(t)

	files := mustEmbeddedDistFiles(t)
	raw, err := decodeEmbeddedDistEntries(embeddedDistArchive)
	if err != nil {
		t.Fatalf("the embedded archive does not decode: %v", err)
	}

	// 挑一个真实存在的 admin 资源，并先确认归档里**没有**它的 standalone 副本 ——
	// 否则这条用例会退化成「测一个恰好存在的键」，删掉副本后仍然通过却什么也没验证。
	names := make([]string, 0, 64)
	for name := range files {
		if strings.HasPrefix(name, AdminDistDir+"/assets/") && strings.HasSuffix(name, ".js") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("the archive has no admin assets, so there is nothing to alias")
	}
	relative := strings.TrimPrefix(names[0], AdminDistDir+"/")
	if _, present := raw[standaloneAdminPrefix+relative]; present {
		t.Fatalf("the archive still stores %q separately; the payload regression is back",
			standaloneAdminPrefix+relative)
	}

	standalone := get(t, router, "/"+standaloneAdminPrefix+relative)
	canonical := get(t, router, "/"+AdminDistDir+"/"+relative)

	if standalone.Code != http.StatusOK {
		t.Fatalf("GET /%s = %d, want 200: dropping the duplicate copy must not turn the URL into a 404",
			standaloneAdminPrefix+relative, standalone.Code)
	}
	if canonical.Code != http.StatusOK {
		t.Fatalf("GET /%s = %d, want 200", AdminDistDir+"/"+relative, canonical.Code)
	}
	if !bytes.Equal(standalone.Body.Bytes(), canonical.Body.Bytes()) {
		t.Fatalf("/standalone/admin/ and /admin/ serve different bytes for %q (%d vs %d): the alias is not reading the shared copy",
			relative, standalone.Body.Len(), canonical.Body.Len())
	}
	if want := files[AdminDistDir+"/"+relative]; !bytes.Equal(standalone.Body.Bytes(), want) {
		t.Errorf("GET /%s served %d bytes that are not the archive's %d",
			standaloneAdminPrefix+relative, standalone.Body.Len(), len(want))
	}
	if got := standalone.Header().Get("Content-Type"); got == "" || strings.Contains(strings.ToLower(got), "html") {
		t.Errorf("GET /%s got Content-Type %q: the alias must still serve the asset as itself, not as a document",
			standaloneAdminPrefix+relative, got)
	}

	// 只对真正存在的文件生效：同一个前缀下不存在的路径仍然是 404，而不是退回一份文档。
	missing := get(t, router, "/"+standaloneAdminPrefix+"assets/does-not-exist-0badc0de.js")
	if missing.Code != http.StatusNotFound {
		t.Errorf("GET a missing /standalone/admin/ asset = %d, want 404", missing.Code)
	}
}

// TestTheStandaloneAdminAliasWorksThroughTheDiskCache 检查别名在**磁盘缓存**那条路径上也成立。
//
// 这是这次改动最容易漏的一半：缓存物化之后，lookupDefaultThemeCachedAsset 的未命中被当作
// 「归档里确实没有」（第三个返回值 true），调用方不会再去内存副本里找。所以删掉归档副本而
// 只在内存侧做别名，会让这条 URL 在生产默认路径上 404，而所有不启用缓存的测试仍然通过。
func TestTheStandaloneAdminAliasWorksThroughTheDiskCache(t *testing.T) {
	t.Chdir(t.TempDir())
	cacheDir := enableThemeCacheForTest(t)
	router := newRouter(t)

	// 第一次请求物化缓存；之后 standalone 那条必须从缓存里的 admin/ 取。
	canonical := get(t, router, "/"+AdminDistDir+"/index.html")
	if canonical.Code != http.StatusOK {
		t.Fatalf("GET /%s = %d, want 200", AdminDistDir+"/index.html", canonical.Code)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("the disk cache was not materialised at %s: %v", cacheDir, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "standalone", "admin")); err == nil {
		t.Fatalf("the cache still contains standalone/admin/: the archive it was materialised from still has the duplicate")
	}

	standalone := get(t, router, "/"+standaloneAdminPrefix+"index.html")
	if standalone.Code != http.StatusOK {
		t.Fatalf("GET /%s through the disk cache = %d, want 200: the cache reports a definitive miss "+
			"for a path it does not hold, so the alias has to be tried before that answer",
			standaloneAdminPrefix+"index.html", standalone.Code)
	}
	if !bytes.Equal(standalone.Body.Bytes(), canonical.Body.Bytes()) {
		t.Fatalf("the disk cache served %d bytes for /%s and %d for /%s; they are the same document",
			standalone.Body.Len(), standaloneAdminPrefix+"index.html", canonical.Body.Len(), AdminDistDir+"/index.html")
	}
}
