#!/usr/bin/env node
/**
 * The committed payload budget, and the assertion that enforces it.
 *
 * `docs/LONG-TERM-PLAN.md` carried "frontend entry < 160 KB gzip" from 2026-10-20
 * until 2026-12. It was never met — the earliest recorded figure in
 * `docs/PERFORMANCE.md` is 238 KB — and it never could be: the entry is 81 %
 * third-party and `react-dom` alone is 111 KB. A target that has always failed
 * and cannot be reached is not a budget, it is a line nobody reads.
 *
 * Three fixes were measured and closed (see `docs/REJECTED.md`): lazy `en.json`
 * does reach 147 KB but breaks the no-flash first frame and its contract test;
 * `sonner` is bound to the RPC layer; the `react-router` dev-vs-production switch
 * is worth 6 bytes.
 *
 * So the budget is a ratchet against a measured baseline instead of a goal:
 *
 *   - each figure may not exceed its baseline by more than `SLACK`;
 *   - dropping below the baseline is fine and should be recorded by lowering
 *     `BASELINE` in the same commit, so the next regression is caught sooner.
 *
 * `SLACK` is 2 %: enough that a compiler or dependency patch bump does not fail a
 * build, small enough that an accidental eager import (tens of KB) does.
 *
 * Usage:
 *   node script/asset-budget.mjs            # print the figures
 *   node script/asset-budget.mjs --check    # fail if over budget
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { gzipSync } from "node:zlib";
import ts from "typescript";

/**
 * Measured on `main` at 567e8b6b with `node script/asset-budget.mjs dist` after a
 * clean `npm run build`. Lower these when the build shrinks.
 *
 * `publicPrecache` is 1953 bytes above that measurement: about 1600 for the page that
 * asks for the 2FA code of a provider sign-in, and the rest as a margin. The build time
 * is in the bundle, so every commit has new content hashes, and they alone move this sum
 * by up to 450 bytes either way.
 */
export const BASELINE = {
  publicEntry: { gzipBytes: 180492 },
  adminEntry: { gzipBytes: 176870 },
  publicPrecache: { gzipBytes: 1315800 },
};

/** How far above the baseline a figure may drift before the check fails. */
export const SLACK = 0.02;

function localAsset(root, name) {
  if (typeof name !== "string" || !name || /[?#:%\\]/.test(name) ||
      name.split("/").some(part => ["", ".", ".."].includes(part))) {
    throw new Error(`Expected a relative build asset: ${name}`);
  }
  return readFileSync(path.join(root, name));
}

function sizes(buffer) {
  return { rawBytes: buffer.length, gzipBytes: gzipSync(buffer, { level: 9 }).length };
}

function entry(root, document) {
  const manifest = JSON.parse(localAsset(root, ".vite/manifest.json"));
  const asset = manifest[document];
  if (asset?.isEntry !== true || !asset.file?.endsWith(".js")) throw new Error(`Missing JS entry: ${document}`);
  return { file: asset.file, ...sizes(localAsset(root, asset.file)) };
}

function precache(root) {
  const worker = ts.createSourceFile('sw.js', localAsset(root, 'sw.js').toString(), ts.ScriptTarget.Latest, false, ts.ScriptKind.JS);
  const calls = [];
  function visit(node) {
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) &&
        node.expression.name.text === 'precacheAndRoute') calls.push(node);
    ts.forEachChild(node, visit);
  }
  visit(worker);
  const entries = calls[0]?.arguments[0];
  if (worker.parseDiagnostics.length || calls.length !== 1 || !entries || !ts.isArrayLiteralExpression(entries) || !entries.elements.length) {
    throw new Error('Expected one precacheAndRoute call with a nonempty literal array');
  }
  const urls = new Map();
  for (const item of entries.elements) {
    if (!ts.isObjectLiteralExpression(item)) throw new Error('Expected a literal precache entry');
    const fields = new Map();
    for (const field of item.properties) {
      if (!ts.isPropertyAssignment(field) || !(ts.isIdentifier(field.name) || ts.isStringLiteral(field.name)) || fields.has(field.name.text)) {
        throw new Error('Expected unambiguous literal precache properties');
      }
      fields.set(field.name.text, field.initializer);
    }
    const url = fields.get('url'), revision = fields.get('revision');
    if (!url || !ts.isStringLiteral(url)) throw new Error('Expected a literal precache URL');
    if (revision && revision.kind !== ts.SyntaxKind.NullKeyword && !ts.isStringLiteral(revision)) throw new Error('Expected a literal precache revision');
    const name = url.text.replace(/^(?:\.\/)+/, '');
    const value = revision && ts.isStringLiteral(revision) ? revision.text : null;
    if (urls.has(name) && urls.get(name) !== value) throw new Error(`Conflicting revisions: ${name}`);
    urls.set(name, value);
  }
  let rawBytes = 0, gzipBytes = 0;
  for (const url of urls.keys()) {
    const size = sizes(localAsset(root, url));
    rawBytes += size.rawBytes;
    gzipBytes += size.gzipBytes;
  }
  return { distinctUrls: urls.size, rawBytes, gzipBytes };
}

export function assetBudget(root) {
  return {
    publicEntry: entry(root, "index.html"),
    adminEntry: entry(path.join(root, "standalone/admin"), "admin.html"),
    publicPrecache: precache(root),
  };
}

/**
 * Compare a measurement against the baseline.
 *
 * Returns one row per figure rather than a boolean so the caller can print what
 * was measured — a check that only says "over budget" hides by how much.
 */
export function compareToBaseline(budget, baseline = BASELINE, slack = SLACK) {
  return Object.entries(baseline).map(([key, limit]) => {
    const measured = budget[key]?.gzipBytes ?? 0;
    const ceiling = Math.floor(limit.gzipBytes * (1 + slack));
    return {
      key,
      measured,
      baseline: limit.gzipBytes,
      ceiling,
      over: measured > ceiling,
    };
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const root = process.argv[2] && !process.argv[2].startsWith("--") ? process.argv[2] : "dist";
  const budget = assetBudget(root);

  if (!process.argv.includes("--check")) {
    console.log(JSON.stringify(budget, null, 2));
  } else {
    const rows = compareToBaseline(budget);
    let failed = false;
    for (const row of rows) {
      const pct = ((row.measured / row.baseline - 1) * 100).toFixed(1);
      const status = row.over ? "OVER" : "ok";
      console.log(
        `${row.key.padEnd(14)} ${String(row.measured).padStart(8)} B  ` +
          `baseline ${String(row.baseline).padStart(8)}  ceiling ${String(row.ceiling).padStart(8)}  ` +
          `${pct > 0 ? "+" : ""}${pct}%  ${status}`,
      );
      if (row.over) failed = true;
    }
    if (failed) {
      console.error(
        "\nPayload exceeds the recorded budget. If the growth is intended, raise BASELINE " +
          "in frontend/script/asset-budget.mjs in the same commit; if it is not, find what " +
          "pulled the extra bytes into the entry.",
      );
      process.exit(1);
    }
    console.log("\npayload within budget");
  }
}
