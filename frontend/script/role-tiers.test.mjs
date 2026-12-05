import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

/**
 * The panel hides controls by role, and two ways of getting that wrong are both
 * invisible in a build:
 *
 *   - hiding something the server allows, which makes a working action look
 *     broken, and
 *   - showing something the server refuses, which is a page of
 *     `Permission denied`.
 *
 * The tier table lives on the server (web/rpc/jsonrpc/admin.tiers.go) and the
 * menu declares its own expectations (frontend/src/config/menuConfig.json). This
 * file checks the second against the first, so the two cannot drift apart
 * silently. It reads the Go source rather than importing it because the two
 * languages cannot share a value.
 */

const source = (relative) => readFileSync(new URL('../' + relative, import.meta.url), 'utf8');

/** Method names the server pins at a given tier, from admin.tiers.go. */
async function serverTiers() {
  const go = readFileSync(new URL('../../web/rpc/jsonrpc/admin.tiers.go', import.meta.url), 'utf8');
  const tiers = { viewer: new Set(), operator: new Set(), admin: new Set() };
  for (const match of go.matchAll(/rpc\.Role(Viewer|Operator)\s*:\s*nameSet\(([^)]*)\)/g)) {
    const tier = match[1].toLowerCase();
    for (const name of match[2].matchAll(/"([^"]+)"/g)) tiers[tier].add(name[1]);
  }
  // Everything registered in the admin namespace that is not listed stays admin,
  // so the authoritative list of names is the registration sites, not this file.
  const { readdirSync } = await import("node:fs");
  const dir = new URL("../../web/rpc/jsonrpc/", import.meta.url);
  for (const file of readdirSync(dir)) {
    if (!file.endsWith(".go") || file.endsWith("_test.go")) continue;
    const text = readFileSync(new URL(file, dir), "utf8");
    for (const match of text.matchAll(/RegisterWithGroupAndMeta\("([A-Za-z]+)",\s*rpc\.RoleAdmin/g)) {
      const name = match[1];
      if (!tiers.viewer.has(name) && !tiers.operator.has(name)) tiers.admin.add(name);
    }
  }
  return tiers;
}

/** The menu's declared minimum role per entry, keyed by path. */
function menuTiers() {
  const menu = JSON.parse(source('src/config/menuConfig.json')).menu;
  const out = [];
  const walk = (items, parentRole) => {
    for (const item of items) {
      const role = item.minRole ?? parentRole;
      if (item.path.startsWith('/admin/')) out.push({ path: item.path, role });
      if (item.children) walk(item.children, role);
    }
  };
  walk(menu, undefined);
  return out;
}

/**
 * Which server methods each page actually calls.
 *
 * A hardcoded list would rot; this reads the page component. Only the page's own
 * file is inspected, so a method reached through a shared context is not counted
 * — that is why the assertions below are one-directional (the page's tier must be
 * at least as strong as the methods it calls directly).
 */
function callsIn(relative) {
  let text;
  try {
    text = source(relative);
  } catch {
    return null;
  }
  return new Set([...text.matchAll(/["'`]admin:([A-Za-z]+)["'`]/g)].map((m) => m[1]));
}

/**
 * Page component file for an admin route path.
 *
 * `path: "<seg>"` is followed by the lazy import that renders it, but several
 * menu entries share a page (`/admin/servers` and `/admin/dashboard` are both
 * chunks under `pages/admin`), and the settings subtree nests. Matching is
 * therefore segment-based with the same 400-character window the router uses,
 * rather than assuming one file per menu entry.
 */
function pageFor(pathname) {
  const routes = source('src/routes.ts');
  const segment = pathname.replace('/admin', '').replace(/^\//, '').replace(/\/$/, '');
  if (!segment) return null;
  const pattern = new RegExp(`path:\\s*"${segment}"`, "g");
  const match = pattern.exec(routes);
  if (!match) return null;
  const tail = routes.slice(match.index + match[0].length, match.index + match[0].length + 400);
  const importMatch = /import\("(\.\/pages\/[^"]+)"\)/.exec(tail);
  if (!importMatch) return null;
  // The router writes "./pages/...", which would otherwise yield "src/./pages/...".
  return 'src/' + importMatch[1].replace(/^\.\//, '').replace(/\.tsx$/, '') + '.tsx';
}

const TIERS = await serverTiers();
const RANK = { viewer: 1, operator: 2, admin: 3 };

test('the server tier table is the one this test expects', () => {
  // If the Go source stops matching the shape above, every check below becomes
  // vacuous — so assert what was parsed before trusting it.
  assert.ok(TIERS.viewer.size >= 10, `parsed only ${TIERS.viewer.size} viewer methods`);
  assert.ok(TIERS.operator.size >= 10, `parsed only ${TIERS.operator.size} operator methods`);
  assert.ok(TIERS.admin.size >= 10, `parsed only ${TIERS.admin.size} admin methods`);
  // The two that must never be reachable below admin.
  for (const name of ['dbQuery', 'getClientToken']) {
    assert.ok(TIERS.admin.has(name), `${name} must be admin-only`);
  }
});

test('every menu entry declares a role the server can enforce', () => {
  for (const entry of menuTiers()) {
    assert.ok(
      entry.role === 'viewer' || entry.role === 'operator' || entry.role === 'admin',
      `${entry.path} has no valid minRole (got ${entry.role})`,
    );
  }
});

test('a menu entry is never weaker than the methods its page calls', () => {
  // Two menu entries can share a path (`/admin/account` is both a parent and its
  // own first child), so the check is per-page rather than per-entry: a page
  // must be reachable only by tiers that satisfy everything it calls.
  const byPage = new Map();
  for (const entry of menuTiers()) {
    const page = pageFor(entry.path);
    if (!page) continue;
    const calls = callsIn(page);
    if (!calls || calls.size === 0) continue;
    const strongest = [...calls]
      .map((method) =>
        TIERS.admin.has(method) ? 'admin' : TIERS.operator.has(method) ? 'operator' : 'viewer',
      )
      .reduce((a, b) => (RANK[b] > RANK[a] ? b : a), 'viewer');
    const previous = byPage.get(page);
    if (!previous || RANK[strongest] > RANK[previous.required]) {
      byPage.set(page, { path: entry.path, required: strongest, declared: entry.role, calls: [...calls] });
    } else if (RANK[entry.role] < RANK[previous.declared]) {
      previous.declared = entry.role;
      previous.path = entry.path;
    }
  }
  // If this list is empty the check proves nothing, so say which pages were
  // inspected instead of passing silently.
  assert.ok(
    byPage.size > 0,
    'no admin menu page with a direct RPC call was found; inspected: ' +
      [...new Set(menuTiers().map((entry) => pageFor(entry.path)).filter(Boolean))].join(', '),
  );

  const problems = [];
  for (const [page, info] of byPage) {
    if (RANK[info.declared] < RANK[info.required]) {
      problems.push(
        `${info.path} is declared ${info.declared} but ${page} calls ` +
          `${info.calls.map((m) => 'admin:' + m).join(', ')}, which needs ${info.required}`,
      );
    }
  }
  assert.deepEqual(problems, [], problems.join('\n'));
});

test('the account-management page is admin-only in the menu', () => {
  const entry = menuTiers().find((candidate) => candidate.path === '/admin/users');
  assert.ok(entry, '/admin/users is missing from the menu');
  assert.equal(entry.role, 'admin');
});
