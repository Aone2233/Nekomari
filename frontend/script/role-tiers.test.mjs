import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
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

// fileURLToPath, not `.pathname`: on Windows the latter is `/D:/a/...` and
// path.join turns it into `D:\D:\a\...` (this bit the licence test too).
const root = fileURLToPath(new URL('../', import.meta.url));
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
  // Methods that must never be reachable below admin.
  //
  // `getClientToken` used to be on this list and was deliberately moved to
  // operator on 2026-12-09: `addClient` is operator-tier and returns the new
  // node's token so its install command works, so refusing the deliberate read of
  // the same credential blocked the honest path only. `rotateClientToken` takes
  // its place here — reading a credential and invalidating it are different acts,
  // and rotation disconnects the running Agent.
  for (const name of ['dbQuery', 'dbExec', 'rotateClientToken', 'exportConfigSecrets']) {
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

/**
 * Control-level gating.
 *
 * A page can be reachable by a viewer while individual controls on it are not:
 * `/admin/servers` is viewer-visible, but its edit and delete buttons call
 * operator methods. The menu filter cannot express that, so those buttons are
 * wrapped in `<RequireRole minRole="...">`.
 *
 * Reading the rendered block is not enough — the button component it wraps calls
 * the server from a handler defined outside that block (`DeleteButton`'s
 * `handleDelete` is above its `<Dialog>`), so a text scan of the block finds
 * nothing and passes vacuously. Instead each gated control names itself, and this
 * table says which server method it ends up calling; the test checks that the
 * declared tier satisfies that method's tier on the server.
 *
 * Adding a gated control without a row here fails the test, which is the point:
 * the alternative is a table that silently stops covering new code.
 */
const GATED_CONTROLS = [
  // control, file that renders it, method the control calls
  // Rendered by NodeActions, defined in NodeDialogs/RotateTokenButton.
  ["EditButton", "src/pages/admin/nodeTable/NodeActions.tsx", "editClient"],
  ["BillingButton", "src/pages/admin/nodeTable/NodeActions.tsx", "editClient"],
  ["DeleteButton", "src/pages/admin/nodeTable/NodeActions.tsx", "removeClient"],
  ["RotateTokenButton", "src/pages/admin/nodeTable/NodeActions.tsx", "rotateClientToken"],
  ["AutoDiscoverySection", "src/pages/admin/autoDiscovery/Header.tsx", "addClient"],
  // Selection feeds the bulk editor, whose own methods are operator-level.
  ["RowSelectCheckbox", "src/pages/admin/nodeTable/NodeTable.tsx", "bulkEditClients"],
  ["SelectAllCheckbox", "src/pages/admin/nodeTable/NodeTable.tsx", "bulkEditClients"],
  // The dashboard's "I've renewed" writes client/edit.
  ["Button", "src/pages/admin/dashboard.tsx", "editClient"],
];

/** Radix/React primitives that appear inside any block and own no RPC call. */
//
// Radix/React primitives are the *inside* of a gated control, not a control with
// an identity of its own: `NodeSelection` is the thing that has a tier, and it
// wraps a `Checkbox`. So primitives are skipped here and the gated control around
// them is what must appear in GATED_CONTROLS.
//
// `Button` is deliberately absent: a bare `<Button>` inside a gate is a control
// with a real write behind it (the dashboard's "I've renewed" is exactly that),
// so it must be named in GATED_CONTROLS like any other.
const UI_PRIMITIVES = new Set([
  "Dialog", "Flex", "Text", "TextField", "Plus", "Suspense", "IconButton",
  "Badge", "Table", "Select", "Link", "TextArea", "Checkbox", "Tooltip", "TableHead",
  "TableCell", "TableRow", "TableHeader", "label",
]);

test('every control wrapped in RequireRole is listed in GATED_CONTROLS', () => {
  const wrapped = new Set();
  const walk = (dir) => {
    for (const entry of readdirSync(dir)) {
      const full = path.join(dir, entry);
      if (statSync(full).isDirectory()) {
        if (entry !== "node_modules") walk(full);
        continue;
      }
      if (!/\.tsx$/.test(entry)) continue;
      const text = readFileSync(full, "utf8");
      for (const block of text.matchAll(/<RequireRole\s+minRole="[^"]+"\s*>([\s\S]*?)<\/RequireRole>/g)) {
        for (const component of block[1].matchAll(/<([A-Z][A-Za-z0-9]+)/g)) {
          // Layout primitives are not controls; a gated control is a component
          // that ends up calling the server.
          if (!UI_PRIMITIVES.has(component[1])) wrapped.add(component[1]);
        }
      }
    }
  };
  walk(path.join(root, "src"));

  const declared = new Set(GATED_CONTROLS.map(([control]) => control));
  const undeclared = [...wrapped].filter((control) => !declared.has(control)).sort();
  assert.deepEqual(
    undeclared,
    [],
    "these controls are gated but missing from GATED_CONTROLS, so nothing checks their tier: " +
      undeclared.join(", "),
  );
});

test('a role-gated control is never weaker than the method behind it', () => {
  const problems = [];
  for (const [control, file, method] of GATED_CONTROLS) {
    const required = TIERS.admin.has(method)
      ? "admin"
      : TIERS.operator.has(method)
        ? "operator"
        : "viewer";
    const text = readFileSync(path.join(root, file), "utf8");
    // The tier the control is actually wrapped with, from any RequireRole block
    // that renders it.
    const blocks = [...text.matchAll(/<RequireRole\s+minRole="([^"]+)"\s*>([\s\S]*?)<\/RequireRole>/g)]
      .filter((block) => block[2].includes(control));
    assert.ok(blocks.length > 0, `${control} is in GATED_CONTROLS but not wrapped in ${file}`);
    for (const block of blocks) {
      if (RANK[block[1]] < RANK[required]) {
        problems.push(`${file}: ${control} is gated at ${block[1]} but calls ${method}, which needs ${required}`);
      }
    }
  }
  assert.ok(GATED_CONTROLS.length > 0, "GATED_CONTROLS is empty");
  assert.deepEqual(problems, [], problems.join("\n"));
});
