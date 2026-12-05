import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

/**
 * The admin "about" page prints a licence list. That list had drifted from the
 * packages the app actually imports, in a way that cost a build:
 *
 *   - it named `react-toastify` and `i18next-browser-languagedetector`, which
 *     nothing in `src/` imports;
 *   - `framer-motion` was reachable only through the `motion` metapackage, so
 *     deleting `motion` as "unused" removed the real import and broke `tsc`.
 *
 * A licence list is a legal claim, so it needs a guard rather than care. This
 * checks the direction that failed: every package **imported by `src/`** must be
 * declared in `package.json` directly — never only through a metapackage — and
 * must appear in the about page. It does not assert the reverse (that every
 * declared dependency is imported), because dev-only packages legitimately are
 * not, and tree-shaking is the bundle budget's job.
 */

// fileURLToPath, not `.pathname`: on Windows the latter yields
// `/D:/a/...`, and joining it produces `D:\D:\a\...`.
const root = fileURLToPath(new URL('..', import.meta.url));
const read = (relative) => readFileSync(path.join(root, relative), 'utf8');

const pkg = JSON.parse(read('package.json'));
const about = read('src/pages/admin/about.tsx');
const declared = new Set(Object.keys(pkg.dependencies ?? {}));

/** Package names the about page lists inside its licence arrays. */
const listed = new Set(
  // Licences appear both as one-per-line entries and as single-line arrays
  // (`"ISC License": ["a", "b"]`), so match every double-quoted string that
  // looks like a package or Go module name inside the licence block rather than
  // assuming one entry per line.
  [...about.matchAll(/"([@A-Za-z][\w.@/-]*)"/g)].map((match) => match[1]),
);

/** Map an import specifier to the package name that owns it. */
function packageOf(specifier) {
  const parts = specifier.split('/');
  return specifier.startsWith('@') ? parts.slice(0, 2).join('/') : parts[0];
}

/**
 * Import specifiers in one source file.
 *
 * Deliberately line-anchored rather than a free-floating regex: an eager
 * multi-line pattern matched a JSX string in `metricCsv.ts` and produced
 * fragments like `");` as "package names". Every import form this codebase uses
 * starts its own line.
 */
function specifiersIn(source) {
  const found = [];
  for (const line of source.split('\n')) {
    const trimmed = line.trim();
    const match =
      // import x from "y" | import {a, b} from "y" | import * as x from "y"
      trimmed.match(/^import\s+(?:[^'"]*?\s+from\s+)?["']([^"']+)["']/) ||
      // export {a} from "y"
      trimmed.match(/^export\s+[^'"]*?\s+from\s+["']([^"']+)["']/) ||
      // const x = import("y") / lazy(() => import("y"))
      trimmed.match(/\bimport\(\s*["']([^"']+)["']\s*\)/);
    if (!match) continue;
    const target = match[1];
    if (target.startsWith('.') || target.startsWith('/')) continue;
    if (target.endsWith('.css')) continue;
    // The `@/` prefix is this project's tsconfig path alias, not a package, and
    // `virtual:` specifiers are injected by vite plugins.
    if (target.startsWith('@/') || target.startsWith('virtual:')) continue;
    found.push(packageOf(target));
  }
  return found;
}

/** Every bare package specifier imported anywhere under `src/`. */
function importsUnderSrc() {
  const found = new Set();
  const walk = (dir) => {
    for (const entry of readdirSync(dir)) {
      const full = path.join(dir, entry);
      if (statSync(full).isDirectory()) {
        if (entry !== 'node_modules') walk(full);
        continue;
      }
      if (!/\.(ts|tsx)$/.test(entry)) continue;
      for (const name of specifiersIn(readFileSync(full, 'utf8'))) found.add(name);
    }
  };
  walk(path.join(root, 'src'));
  return found;
}

const IMPORTS = importsUnderSrc();

test('src imports resolve to packages declared in package.json', () => {
  const undeclared = [...IMPORTS].filter((name) => !declared.has(name)).sort();
  assert.deepEqual(
    undeclared,
    [],
    'src imports these packages without declaring them directly in package.json ' +
      '(a metapackage in between is how `motion` hid `framer-motion`): ' +
      undeclared.join(', '),
  );
});

test('every package src imports is named in the about page licence list', () => {
  const missing = [...IMPORTS].filter((name) => !listed.has(name)).sort();
  assert.deepEqual(
    missing,
    [],
    'these imported packages have no entry in src/pages/admin/about.tsx: ' + missing.join(', '),
  );
});
