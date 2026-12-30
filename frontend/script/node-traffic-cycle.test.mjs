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
 * The billing cycle on the node pages: who may ask for it, which dates an answer stands for, and what
 * each state says.
 *
 * Rendered through the real component with `renderToString`, which runs no effects, so the requests
 * themselves are not covered here: `node-traffic-cycle.browser.spec.py` counts and answers them. What
 * can be checked without a browser is that the part which owns them is not even reached for anybody
 * but an administrator.
 */

// Not UTC, so a time that forgot to convert or to name its zone cannot pass.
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
const cycles = load(path.join(srcRoot, 'utils/trafficCycle.ts'));
const { NodeTrafficCycle, NodeTrafficCycleView } = load(path.join(srcRoot, 'components/NodeTrafficCycle.tsx'));

const languages = ['en', 'zh_CN', 'zh_TW', 'ja_JP', 'id_ID'];
const i18n = i18next.createInstance();
await i18n.init({
  lng: 'en',
  showSupportNotice: false,
  interpolation: { escapeValue: false },
  resources: Object.fromEntries(languages.map((code) => [
    code,
    { translation: JSON.parse(readFileSync(path.join(srcRoot, `i18n/locales/${code}.json`), 'utf8')) },
  ])),
});

const render = (element, language = 'en') => {
  void i18n.changeLanguage(language);
  // React separates adjacent text nodes with comments; Intl puts narrow no-break spaces in times.
  return renderToString(React.createElement(I18nextProvider, { i18n }, element))
    .replaceAll('<!-- -->', '')
    .replaceAll('\u202f', ' ');
};
const item = (account, node = { uuid: 'node-a' }) => render(React.createElement(
  AccountContext.Provider,
  { value: { account, loading: false, error: null, refresh() {} } },
  React.createElement(NodeTrafficCycle, { node }),
));

const GB = 1024 ** 3;
const berlin = { cycle_mode: 'monthly', cycle_reset_day: 24, cycle_timezone: 'Europe/Berlin' };
const recorded = {
  defined: true, present: true, period: '2026-12-23', updated_at: '2026-12-29T09:30:00Z',
  in: 1.5 * GB, out: 6 * GB, agent_in: 1.5 * GB, agent_out: 6 * GB,
};
const published = { traffic_up: 1.5 * GB, traffic_down: 6 * GB, quality: { traffic_cycle: 'ok' } };
const withoutTotal = (traffic_cycle) => ({ traffic_up: null, traffic_down: null, quality: { traffic_cycle } });

/** What the item says, as text, when the panel answered with this cycle and this status. */
const view = ({ cycle = recorded, status = published, node = berlin, answer = { cycle, status }, error = null } = {}, language) =>
  render(React.createElement(NodeTrafficCycleView, { node, answer, error }), language);
const textOf = (html) => html.replace(/<h2.*?<\/h2>/, '').replaceAll(/<\/(p|span)>/g, '\n').replaceAll(/<[^>]*>/g, '')
  .split('\n').map((line) => line.trim()).filter(Boolean);

const signedIn = { logged_in: true, username: 'someone' };

test('only a signed-in administrator reaches the requests', () => {
  for (const [label, account] of [
    ['the account is not known yet', null],
    // What /api/me answers a visitor. It has no role, which on its own counts as `admin`.
    ['a guest', { logged_in: false, username: 'Guest' }],
    ['a viewer', { ...signedIn, role: 'viewer' }],
    ['an operator', { ...signedIn, role: 'operator' }],
  ]) {
    rpcHookUses = 0;
    assert.equal(cycles.canReadTrafficCycle(account), false, label);
    assert.equal(item(account), '', `${label}: nothing is rendered`);
    assert.equal(rpcHookUses, 0, `${label}: the part that owns the requests is not reached`);
  }
  for (const [label, account] of [
    ['an administrator', { ...signedIn, role: 'admin' }],
    ['an account on a panel older than roles', signedIn],
  ]) {
    rpcHookUses = 0;
    assert.equal(cycles.canReadTrafficCycle(account), true, label);
    assert.match(item(account), /Billing-cycle traffic/, label);
    assert.equal(rpcHookUses, 1, label);
  }
  // The list of nodes has not arrived, or holds no such node.
  rpcHookUses = 0;
  assert.equal(item({ ...signedIn, role: 'admin' }, null), '');
  assert.equal(rpcHookUses, 0);
});

test('the gate agrees with the server', () => {
  // A method missing from the tier table is administrator-only. Listing it there, as the forecast is,
  // would leave the item hidden from people the server lets in.
  const tiers = readFileSync(new URL('../../web/rpc/jsonrpc/admin.tiers.go', import.meta.url), 'utf8');
  assert.match(tiers, /"getTrafficForecast"/);
  assert.doesNotMatch(tiers, /"getTrafficCycle"/);
});

test('the dates are those the server resets on', () => {
  const monthly = (day, zone, time) => ({
    cycle_mode: 'monthly', cycle_reset_day: day, cycle_timezone: zone, ...(time && { cycle_reset_time: time }),
  });
  const counted = (mode, days) => ({
    cycle_mode: mode, cycle_interval_days: days, cycle_anchor_at: '2026-12-10T08:00:00+08:00', cycle_timezone: 'Asia/Shanghai',
  });
  // Start and end are what internal/cycle's BoundsFor gave as the start of this cycle and of the next.
  for (const [label, node, at, start, end] of [
    ["midnight in the node's zone", berlin, '2026-12-29T09:30:00Z', '2026-12-23T23:00:00.000Z', '2027-01-23T23:00:00.000Z'],
    ['a day before the reset day', berlin, '2027-01-10T09:30:00Z', '2026-12-23T23:00:00.000Z', '2027-01-23T23:00:00.000Z'],
    ['just before the reset time', monthly(5, 'Asia/Shanghai', '08:30:00'), '2026-12-05T00:29:59.999Z', '2026-11-05T00:30:00.000Z', '2026-12-05T00:30:00.000Z'],
    ['at the reset time', monthly(5, 'Asia/Shanghai', '08:30:00'), '2026-12-05T00:30:00Z', '2026-12-05T00:30:00.000Z', '2027-01-05T00:30:00.000Z'],
    ['a clock change in between', monthly(15, 'America/New_York'), '2027-03-01T00:00:00Z', '2027-02-15T05:00:00.000Z', '2027-03-15T04:00:00.000Z'],
    ['no 31st in February', monthly(31, 'UTC'), '2027-02-10T00:00:00Z', '2027-01-31T00:00:00.000Z', '2027-03-01T00:00:00.000Z'],
    // BoundsFor itself names 1 May as the end here, but on 31 March it starts the next cycle.
    ['after a reset that moved to the 1st', monthly(31, 'UTC'), '2027-03-10T00:00:00Z', '2027-03-01T00:00:00.000Z', '2027-03-31T00:00:00.000Z'],
    ['the 29th in a leap year', monthly(29, 'UTC'), '2028-03-10T00:00:00Z', '2028-02-29T00:00:00.000Z', '2028-03-29T00:00:00.000Z'],
    ['a midnight the clocks skip', monthly(6, 'America/Santiago'), '2026-09-10T00:00:00Z', '2026-09-06T03:00:00.000Z', '2026-10-06T03:00:00.000Z'],
    ['a midnight that comes twice', monthly(25, 'Atlantic/Azores'), '2026-11-01T00:00:00Z', '2026-10-25T00:00:00.000Z', '2026-11-25T01:00:00.000Z'],
    ['every 30 days', counted('fixed_days', 30), '2027-02-10T12:00:00Z', '2027-02-08T00:00:00.000Z', '2027-03-10T00:00:00.000Z'],
    ['every 30 days, at the reset', counted('fixed_days', 30), '2027-02-08T00:00:00Z', '2027-02-08T00:00:00.000Z', '2027-03-10T00:00:00.000Z'],
    ['declared by hand', counted('manual', 45), '2027-01-20T12:00:00Z', '2026-12-10T00:00:00.000Z', '2027-01-24T00:00:00.000Z'],
  ]) {
    assert.deepEqual(
      cycles.cycleDates({ ...recorded, period: start.slice(0, 10), updated_at: at }, node),
      { start, end, timeZone: node.cycle_timezone },
      label,
    );
  }
});

test('dates read in the zone the cycle is defined in, and name it', () => {
  const html = view();
  assert.match(html, /<time dateTime="2026-12-23T23:00:00\.000Z">12\/24\/2026, 12:00 AM GMT\+1<\/time>/);
  assert.match(html, /<time dateTime="2027-01-23T23:00:00\.000Z">01\/24\/2027, 12:00 AM GMT\+1<\/time>/);
  assert.deepEqual(textOf(html), [
    '↑ 1.50 GB ↓ 6.00 GB',
    '12/24/2026, 12:00 AM GMT+1 → 01/24/2027, 12:00 AM GMT+1 · Europe/Berlin',
  ]);

  // Equal lengths from a set moment need no zone, so these read in the reader's own.
  const node = { cycle_mode: 'fixed_days', cycle_interval_days: 30, cycle_anchor_at: '2026-12-23T23:00:00Z' };
  assert.equal(textOf(view({ node }))[1], '12/24/2026, 08:00 AM GMT+9 → 01/23/2027, 08:00 AM GMT+9');
});

test('only the day the server names is shown when the settings cannot explain it', () => {
  for (const [label, node] of [
    ['the settings changed after this page read them', { ...berlin, cycle_reset_day: 9 }],
    ['the mode changed after this page read it', { cycle_mode: 'agent' }],
    // The panel's own zone applies, and the panel does not say which that is.
    ['a monthly cycle without a zone', { ...berlin, cycle_timezone: undefined }],
    // Go resolves this name to the machine's zone.
    ['a zone the browser does not know', { ...berlin, cycle_timezone: 'Local' }],
    ['no reset day', { ...berlin, cycle_reset_day: undefined }],
    ['an illegible reset time', { ...berlin, cycle_reset_time: 'noon' }],
    ['an illegible start', { cycle_mode: 'manual', cycle_interval_days: 30, cycle_anchor_at: 'yesterday' }],
    ['no length', { cycle_mode: 'fixed_days', cycle_anchor_at: '2026-12-23T23:00:00Z' }],
    ['settings from a panel without them', {}],
  ]) {
    assert.equal(cycles.cycleDates(recorded, node), null, label);
    assert.deepEqual(textOf(view({ node })), ['↑ 1.50 GB ↓ 6.00 GB', 'Since 12/23/2026, UTC'], label);
  }
});

test('a total without known dates, and dates without a total, each say what is missing', () => {
  const states = [
    // Nobody told the panel when this node's cycle starts.
    [{ cycle: { defined: false } }, ['↑ 1.50 GB ↓ 6.00 GB', 'The cycle follows the node (agent), so the panel does not know its dates']],
    [{ cycle: { defined: false }, status: withoutTotal('disabled') }, ['No total from the node: --month-rotate is not set']],
    [{ cycle: { defined: false }, status: withoutTotal('unknown') }, ['No total from the node']],
    // The last report may be from an earlier cycle, so its total is not shown as this one's.
    [{ cycle: { defined: true, present: false } }, ['No report in the current cycle yet']],
  ];
  const dates = '12/24/2026, 12:00 AM GMT+1 → 01/24/2027, 12:00 AM GMT+1 · Europe/Berlin';
  const panelCount = 'The panel counted ↑ 1.50 GB ↓ 6.00 GB in this cycle';
  states.push([{ status: withoutTotal('disabled') }, ['No total from the node: --month-rotate is not set', dates, panelCount]]);
  for (const status of [
    withoutTotal('unknown'),
    // An agent that sends no marker, half a total, and a node that has not reported since the panel started.
    { traffic_up: null, traffic_down: null, quality: null },
    { ...published, traffic_down: null },
    undefined,
  ]) {
    states.push([{ answer: { cycle: recorded, status } }, ['No total from the node', dates, panelCount]]);
  }
  for (const [state, expected] of states) assert.deepEqual(textOf(view(state)), expected);
});

test('the total is what the panel publishes, and a measured zero is a zero', () => {
  // Stored without asking whether the node keeps a total, so a node that does not reads as zero there.
  const cycle = { ...recorded, agent_in: 0, agent_out: 0 };
  assert.match(textOf(view({ cycle, status: withoutTotal('disabled') }))[0], /^No total from the node/);
  assert.equal(textOf(view({ status: { ...published, traffic_up: 0, traffic_down: 0 } }))[0], '↑ 0 B ↓ 0 B');
});

test('two counts that differ by more than 5% are not passed off as one cycle', () => {
  const differs = (counts) => cycles.countsDiffer({ ...recorded, in: 100, out: 100, agent_in: 100, agent_out: 100, ...counts });
  assert.equal(differs({}), false);
  assert.equal(differs({ in: 95, out: 105 }), false);
  assert.equal(differs({ in: 94 }), true);
  assert.equal(differs({ out: 106 }), true);
  // Nothing to compare with.
  assert.equal(differs({ agent_in: 0, agent_out: 0 }), false);

  // `in` is what the node sent.
  const html = view({ cycle: { ...recorded, in: 0.25 * GB, out: 2 * GB } });
  assert.match(html, /amber/);
  assert.deepEqual(textOf(html).slice(2), [
    'The panel counted ↑ 256.0 MB ↓ 2.00 GB in this cycle. The node may reset on another day, or the panel started counting later.',
  ]);
});

test('loading and failed say so, and a failure keeps what was read before', () => {
  const loading = view({ answer: null });
  assert.match(loading, /role="status"[^>]*>Loading</);
  assert.doesNotMatch(loading, /role="alert"/);

  const error = 'RPC Error -32603: the manual period has ended; declare the next one';
  const failed = view({ answer: null, error });
  assert.match(failed, /role="alert"/);
  assert.deepEqual(textOf(failed), [`Unable to load the billing cycle: ${error}`]);

  const stale = textOf(view({ error }));
  assert.equal(stale[0], '↑ 1.50 GB ↓ 6.00 GB');
  assert.equal(stale.at(-1), `Unable to load the billing cycle: ${error}`);
});

test('an answer of another shape is an error, not a node without a cycle', () => {
  for (const response of [null, undefined, {}, [], 'no such node', { defined: 'false' }]) {
    assert.throws(() => cycles.parseTrafficCycle(response), /Unexpected admin:getTrafficCycle response/);
  }
  for (const response of [{ defined: false, reason: 'any' }, { defined: true, present: false }, recorded]) {
    assert.equal(cycles.parseTrafficCycle(response), response);
  }
});

test('every interface language has the strings and can format the dates', () => {
  // `zh_CN` is i18next's code; Intl throws a RangeError for it, which would take the page down.
  for (const language of languages) {
    const lines = textOf(view({ cycle: { ...recorded, in: 0 } }, language));
    assert.match(lines[1], /2026.*GMT\+1.* → .*2027.*GMT\+1.* · Europe\/Berlin$/, language);
    assert.match(lines[2], /↑ 0 B ↓ 6\.00 GB/, language);
    const since = textOf(view({ node: {} }, language))[1];
    assert.match(since, /2026.*UTC/, language);
    for (const line of [...lines, since]) assert.doesNotMatch(line, /trafficCycle|\{\{/, language);
  }
  assert.equal(textOf(view({}, 'zh_CN'))[1], '2026/12/24 GMT+1 00:00 → 2027/01/24 GMT+1 00:00 · Europe/Berlin');
});
