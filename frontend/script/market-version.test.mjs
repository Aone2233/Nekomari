import assert from "node:assert/strict";
import { readFileSync, existsSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";
import ts from "typescript";

function load(file, base = "/", imports = {}, siteBase) {
  const path = new URL("../src/" + file, import.meta.url);
  const source = readFileSync(path, "utf8")
    .replaceAll("import.meta.env.VITE_SITE_BASE_URL", siteBase === undefined ? "undefined" : JSON.stringify(siteBase))
    .replaceAll("import.meta.env.BASE_URL", JSON.stringify(base));
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  });
  const exports = {};
  vm.runInNewContext(outputText, { exports, require: name => imports[name] }, { filename: file });
  return exports;
}

const { isVersionNewer, isKomariCompatible } = load("lib/version.ts");

test("both markets compare numeric prefixes and fall back to labels", () => {
  for (const [next, current, expected] of [
    [" V1.10-beta ", "1.9.11", true], ["1.8.2", "v1.8.22", false],
    ["1", "1.0.0", false], ["1.08.2-rc", "1.8.2", false],
    ["preview", "stable", true], ["preview", "preview", false],
    ["9007199254740993", "9007199254740992", true],
  ]) assert.equal(isVersionNewer(next, current), expected, next);
});

test("a declared plugin constraint requires comparable releases", () => {
  for (const [spec, current, expected] of [
    [undefined, "dev", true], [" ", "1-rc", true], ["v1.2", "1.02.0", true],
    [">= v1.8.22", "v1.8.22", true], [">1.8.22", "1.8.22", false],
    ["< 1.10", "1.9.9", true], ["<=2", "2.0.1", false], ["= 1", "1.0", true],
    [">=1", "2.0.0-rc", false], ["1.0.0.1", "1", false], ["<=", "1", false],
    ["V1", "1", false], ["1..2", "1.0.2", false], ["==1", "1", false],
    [">=1", "2.9223372036854775808", false], ["<9223372036854775807", "1", true],
  ]) assert.equal(isKomariCompatible(spec, current), expected, spec + " vs " + current);
});

test("the admin bundle addresses the site's assets, not its own", () => {
  // The admin build's own base is /admin/', and it copies no public files; the
  // flags and OS logos belong to the site base. Panel smoke caught this as a
  // 404 on /admin/assets/flags/UN.svg after the assets moved onto publicAsset.
  for (const siteBase of ["/", "/panel/"]) {
    const lib = load("lib/publicAsset.ts", "/admin/", {}, siteBase);
    assert.equal(lib.publicAsset("flags/UN.svg"), siteBase + "assets/flags/UN.svg");
    assert.equal(lib.publicAsset("pwa-icon.webp"), siteBase + "assets/pwa-icon.webp");
  }
});

test("public assets follow the Vite base and point at shipped files", () => {
  for (const base of ["/", "/panel/", "./", "https://cdn.example/panel/"]) {
    const lib = load("lib/publicAsset.ts", base);
    const { getOSImage, getAllOSImages } = load("utils/osImageHelper.ts", base, { "@/lib/publicAsset": lib });
    const images = getAllOSImages();
    assert.equal(getOSImage("Debian 12"), base + "assets/logo/os-debian.svg");
    assert.equal(getOSImage(""), images.unknown);
    for (const src of [...Object.values(images), ...["flags/SG.svg", "flags/UN.svg", "pwa-icon.webp"].map(lib.publicAsset)]) {
      assert.ok(src.startsWith(base + "assets/"), src);
      assert.ok(existsSync(new URL("../public/" + src.slice(base.length), import.meta.url)), src);
    }
  }
});
