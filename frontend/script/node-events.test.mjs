import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import vm from 'node:vm';
import test from 'node:test';
import React from 'react';
import { renderToString } from 'react-dom/server';
import i18next from 'i18next';
import ts from 'typescript';

/**
 * The node event timeline: who sees it, what it asks for, and what each state says.
 *
 * Rendered through the real component with `renderToString`, which runs no effects, so the request
 * itself is not covered here: `node-events.browser.spec.py` counts and answers the calls. What can
 * be checked without a browser is that the part which owns the request is not even reached for
 * anybody but an administrator.
 */

// Not UTC, so a timestamp that forgot to convert or to name its zone cannot pass.
process.env.TZ = 'Asia/Tokyo';

const requireHere = createRequire(import.meta.url);
// From the same registry as the components below: react-i18next ships separate ESM and CJS builds,
// and mixing them hands the component a different context (see sla-maintenance.test.mjs).
const { I18nextProvider } = requireHere('react-i18next');
const srcRoot = fileURLToPath(new URL('../src/', import.meta.url));
let rpcHookUses = 0;
const modules = new Map([[
  path.join(srcRoot, 'contexts/RPC2Context.ts'),
  { exports: { useRPC2Call: () => { rpcHookUses += 1; return { call: () => new Promise(() => {}) }; } } },
]]);

function load(file) {
  file = path.resolve(file);
  if (modules.has(file)) return modules.get(file).exports;
  const module = { exports: {} };
  modules.set(file, module);
  const code = ts.transpileModule(readFileSync(file, 'utf8'), {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      jsx: ts.JsxEmit.ReactJSX,
      esModuleInterop: true,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText;
  vm.runInThisContext(`(function (module, exports, require) {${code}\n})`, { filename: file })(
    module,
    module.exports,
    (spec) => {
      if (!spec.startsWith('.') && !spec.startsWith('@/')) return requireHere(spec);
      const target = spec.startsWith('@/')
        ? path.join(srcRoot, spec.slice(2))
        : path.resolve(path.dirname(file), spec);
      const resolved = ['.ts', '.tsx'].map((ext) => target + ext).find(existsSync);
      assert.ok(resolved, `cannot resolve ${spec} from ${file}`);
      return load(resolved);
    },
  );
  return module.exports;
}

const { AccountContext } = load(path.join(srcRoot, 'contexts/AccountContext.ts'));
const events = load(path.join(srcRoot, 'utils/nodeEvents.ts'));
const { NodeEventTimeline, NodeEventPanel } = load(path.join(srcRoot, 'components/NodeEventTimeline.tsx'));

const locale = (code) => JSON.parse(readFileSync(path.join(srcRoot, `i18n/locales/${code}.json`), 'utf8'));
const i18n = i18next.createInstance();
await i18n.init({
  lng: 'en',
  showSupportNotice: false,
  resources: { en: { translation: locale('en') }, zh_CN: { translation: locale('zh_CN') } },
});

const render = (element, language = 'en') => {
  void i18n.changeLanguage(language);
  // React separates adjacent text nodes with comments; Intl puts narrow no-break spaces in times.
  return renderToString(React.createElement(I18nextProvider, { i18n }, element))
    .replaceAll('<!-- -->', '')
    .replaceAll('\u202f', ' ');
};
const timeline = (account, uuid = 'node-a') => render(React.createElement(
  AccountContext.Provider,
  { value: { account, loading: false, error: null, refresh() {} } },
  React.createElement(NodeEventTimeline, { uuid }),
));
const panel = (props, language) => render(React.createElement(NodeEventPanel, {
  page: null, error: null, loading: false, onRefresh() {}, onShowMore() {}, ...props,
}), language);

const reboot = {
  id: 1,
  kind: 'reboot',
  started_at: '2026-12-29T00:14:05.123456789Z',
  detail: '{"boot_id_hash":"9f8e7d6c5b4a3928","previous_boot_id_hash":"1a2b3c4d5e6f7081"}',
};
const addressChange = {
  id: 2,
  kind: 'ip_change',
  started_at: '2026-12-20T18:30:00Z',
  detail: '{"ipv4":["203.0.113.7","203.0.113.9"],"ipv6":["2001:db8::7","2001:db8::9"]}',
};
const pageOf = (rows, total = rows.length) => ({ events: rows, total });
const rowsOf = (html) => html.match(/<li /g)?.length ?? 0;

const signedIn = { logged_in: true, username: 'someone' };

test('only a signed-in administrator reaches the request', () => {
  for (const [label, account] of [
    ['the account is not known yet', null],
    // What /api/me answers a visitor. It has no role, which on its own counts as `admin`.
    ['a guest', { logged_in: false, username: 'Guest' }],
    ['a viewer', { ...signedIn, role: 'viewer' }],
    ['an operator', { ...signedIn, role: 'operator' }],
  ]) {
    rpcHookUses = 0;
    assert.equal(events.canReadNodeEvents(account), false, label);
    assert.equal(timeline(account), '', `${label}: nothing is rendered`);
    assert.equal(rpcHookUses, 0, `${label}: the part that owns the request is not reached`);
  }
  for (const [label, account] of [
    ['an administrator', { ...signedIn, role: 'admin' }],
    ['an account on a panel older than roles', signedIn],
  ]) {
    rpcHookUses = 0;
    assert.equal(events.canReadNodeEvents(account), true, label);
    assert.match(timeline(account), /Reboots and IP changes/, label);
    assert.equal(rpcHookUses, 1, label);
  }
});

test('without a node there is no request, because an empty filter means every node', () => {
  rpcHookUses = 0;
  assert.equal(timeline({ ...signedIn, role: 'admin' }, ''), '');
  assert.equal(rpcHookUses, 0);
});

test('the request and the gate agree with the server', () => {
  // The method binds strings; a JSON number is refused as "Invalid params".
  assert.deepEqual(events.nodeEventParams('node-a', 10), { client_uuid: 'node-a', days: '90', limit: '10' });

  const go = (file) => readFileSync(new URL(`../../${file}`, import.meta.url), 'utf8');
  const method = go('web/rpc/jsonrpc/admin.events.go');
  assert.match(method, new RegExp(`maxAdminEventLimit = ${events.NODE_EVENT_MAX_LIMIT}\\b`));
  assert.match(method, new RegExp(`maxAdminEventDays  = ${events.NODE_EVENT_DAYS}\\b`));
  assert.match(go('internal/eventlog/eventlog.go'), new RegExp(`Retention = ${events.NODE_EVENT_DAYS} \\* 24 \\* time\\.Hour`));
  // A method missing from the tier table is administrator-only. Listing it there would leave the
  // section hidden from people the server lets in.
  assert.doesNotMatch(go('web/rpc/jsonrpc/admin.tiers.go'), /"getEvents"/);
});

test('showing more stops at what one answer can hold', () => {
  assert.equal(events.nextNodeEventLimit(10), 60);
  assert.equal(events.nextNodeEventLimit(480), 500);
  assert.equal(events.nextNodeEventLimit(500), 500);

  const rows = (count) => Array.from({ length: count }, (_, index) => ({ ...reboot, id: index + 1 }));
  const some = panel({ page: pageOf(rows(10), 72) });
  assert.equal(rowsOf(some), 10);
  assert.match(some, /Showing 10 of 72/);
  assert.match(some, /Show more/);
  // At the ceiling the count still says the list is cut short, but there is nothing left to press.
  const full = panel({ page: pageOf(rows(500), 812) });
  assert.match(full, /Showing 500 of 812/);
  assert.doesNotMatch(full, /Show more/);
  const all = panel({ page: pageOf(rows(3)) });
  assert.doesNotMatch(all, /Showing|Show more/);
});

test('loading, empty and failed say different things', () => {
  const empty = /No recorded events/;
  const loading = panel({ loading: true });
  assert.match(loading, /role="status"[^>]*>Loading</);
  assert.doesNotMatch(loading, empty);

  const nothing = panel({ page: pageOf([]) });
  assert.match(nothing, empty);
  assert.doesNotMatch(nothing, /role="(status|alert)"/);

  const failed = panel({ error: 'RPC Error -32603: database is locked' });
  assert.match(failed, /role="alert"/);
  assert.match(failed, /Unable to load events: RPC Error -32603: database is locked/);
  assert.match(failed, /Retry/);
  assert.doesNotMatch(failed, empty);

  // What was read before stays readable, and is not joined by a claim that there is nothing.
  assert.equal(rowsOf(panel({ page: pageOf([reboot]), error: 'timeout' })), 1);
  assert.doesNotMatch(panel({ page: pageOf([]), error: 'timeout' }), empty);
});

test('an answer without a list is an error, not an empty timeline', () => {
  for (const response of [null, undefined, {}, { events: null, total: 3 }]) {
    assert.throws(() => events.parseNodeEventPage(response), /Unexpected admin:getEvents response/);
  }
  assert.deepEqual(events.parseNodeEventPage({ events: [], total: 0 }), { events: [], total: 0 });
});

test('a row says what happened, what changed, and when in the reader\'s zone', () => {
  const html = panel({ page: pageOf([reboot, addressChange]) });
  assert.match(html, />Reboot</);
  assert.match(html, /title="1a2b3c4d5e6f7081 → 9f8e7d6c5b4a3928"[^>]*>Boot identity <span[^>]*>1a2b3c4d → 9f8e7d6c</);
  assert.match(html, /<time dateTime="2026-12-29T00:14:05\.123456789Z"[^>]*>12\/29\/2026, 09:14:05 AM GMT\+9</);
  assert.match(html, />Public IP change</);
  assert.match(html, /IPv4 <span[^>]*>203\.0\.113\.7 → 203\.0\.113\.9</);
  assert.match(html, /IPv6 <span[^>]*>2001:db8::7 → 2001:db8::9</);
  // 18:30 UTC is already the next day in Tokyo.
  assert.match(html, />12\/21\/2026, 03:30:00 AM GMT\+9</);
});

test('every interface language can format the time', () => {
  // `zh_CN` is i18next's code; Intl throws a RangeError for it, which would take the page down.
  const html = panel({ page: pageOf([reboot]) }, 'zh_CN');
  assert.match(html, />重启</);
  assert.match(html, /<time [^>]*>2026\/12\/29 GMT\+9 09:14:05</);
});

test('an unknown kind or an illegible detail still leaves a row', () => {
  const html = panel({ page: pageOf([
    { id: 1, kind: 'disk_swapped', started_at: reboot.started_at, detail: '{"slot":3}' },
    { ...reboot, id: 2, detail: '{broken' },
    { ...reboot, id: 3, detail: undefined },
  ]) });
  assert.equal(rowsOf(html), 3);
  assert.match(html, />disk_swapped</);
  assert.doesNotMatch(html, /undefined|Boot identity/);

  for (const detail of [undefined, '', 'null', '7', '[]', '"text"', '{broken', '{}', '{"ipv4":["203.0.113.7"]}',
    '{"ipv4":"203.0.113.7"}', '{"ipv4":["","203.0.113.9"]}', '{"boot_id_hash":"9f8e7d6c5b4a3928"}']) {
    assert.deepEqual(events.nodeEventChanges({ ...reboot, detail }), [], `detail ${detail}`);
  }
});

test('a detail is text whatever a node reported', () => {
  const html = panel({ page: pageOf([{ ...addressChange, detail: '{"ipv4":["203.0.113.7","<img src=x>"]}' }]) });
  assert.match(html, />203\.0\.113\.7 → &lt;img src=x&gt;</);
  assert.doesNotMatch(html, /<img/);
});
