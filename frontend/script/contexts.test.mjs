import assert from 'node:assert/strict';
import { readFileSync, existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import vm from 'node:vm';
import test from 'node:test';
import React from 'react';
import { renderToString } from 'react-dom/server';
import ts from 'typescript';

const require = createRequire(import.meta.url);
const root = fileURLToPath(new URL('../src/contexts/', import.meta.url));
const modules = new Map();
function load(file) {
  file = path.resolve(file);
  if (modules.has(file)) return modules.get(file).exports;
  const module = { exports: {} };
  modules.set(file, module);
  const code = ts.transpileModule(readFileSync(file, 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX, esModuleInterop: true },
  }).outputText;
  vm.runInNewContext(code, {
    module, exports: module.exports, console,
    require(spec) {
      if (spec.endsWith('/i18n/config')) return { default: { t: key => key }, __esModule: true };
      if (spec.endsWith('/lib/rpc2')) return { RPC2Client: class { state = 'disconnected'; } };
      if (spec.startsWith('@/')) spec = path.join(root, '..', spec.slice(2));
      if (!spec.startsWith('.') && !path.isAbsolute(spec)) return require(spec);
      const target = path.resolve(path.dirname(file), spec);
      if (target.endsWith('.json')) return JSON.parse(readFileSync(target, 'utf8'));
      const resolved = ['.ts', '.tsx'].map(ext => target + ext).find(existsSync);
      assert.ok(resolved, spec);
      return load(resolved);
    },
  }, { filename: file });
  return module.exports;
}

test('live measurements keep unknown distinct from zero and retain TCP dimensions', () => {
  const { mergeLiveData, usagePercent, compareNullable } = load(path.join(root, '../utils/liveData.ts'));
  const input = { node: { client: 'node', online: true, cpu: 0, ram: 0, ram_total: 100,
    net_in: 0, net_out: 0, connections: 25, connections_udp: 4, quality: { ram: 'unknown' },
    sampled_at: '2026-09-30T00:00:00Z', received_at: '2026-09-30T00:00:01Z', counter_epoch: 'a' } };
  const first = mergeLiveData(input, null);
  assert.equal(first.data.data.node.cpu.usage, 0);
  assert.equal(first.data.data.node.ram.used, null);
  assert.equal(first.data.data.node.disk.used, null);
  assert.equal(first.data.data.node.connections.tcp, 21);
  assert.equal(first.data.data.node.network.up, 0);
  assert.equal(first.data.data.node.counter_epoch, 'a');
  assert.equal(mergeLiveData(input, first), first);
  input.node.connections_tcp = 12;
  assert.equal(mergeLiveData(input, first).data.data.node.connections.tcp, 12);
  input.node.cpu = null;
  assert.equal(mergeLiveData(input, first).data.data.node.cpu.usage, null);
  assert.equal(usagePercent(null, 100), null);
  assert.equal(usagePercent(0, 100), 0);
  assert.equal(usagePercent(0, 0), null);
  assert.equal(compareNullable(null, 0, false), 1);
  assert.equal(compareNullable(null, 0, true), 1);
});

test('kernel totals remain independent of billing-cycle availability', () => {
  const { mergeLiveData } = load(path.join(root, '../utils/liveData.ts'));
  const input = { node: { client: 'node', online: true, net_total_up: 100, net_total_down: 200,
    quality: { network: 'ok', traffic_cycle: 'unknown' } } };
  let network = mergeLiveData(input, null).data.data.node.network;
  assert.equal(network.totalUp, 100);
  assert.equal(network.totalDown, 200);
  input.node.quality = { network: 'unknown', traffic_cycle: 'ok' };
  network = mergeLiveData(input, null).data.data.node.network;
  assert.equal(network.totalUp, null);
  assert.equal(network.totalDown, null);
});

test('a maintenance window rides along with the status and disappears with it', () => {
  const { mergeLiveData } = load(path.join(root, '../utils/liveData.ts'));
  const input = { node: { client: 'node', online: true, cpu: 5,
    maintenance: { name: 'Disk swap', reason: 'chassis work', until: '2026-10-20T03:00:00Z' } } };

  const inside = mergeLiveData(input, null);
  const window = inside.data.data.node.maintenance;
  // Field by field rather than deepEqual: the module is evaluated in a separate vm context, so
  // its objects carry another realm's Object.prototype and deepStrictEqual would compare prototypes.
  assert.equal(window.name, 'Disk swap');
  assert.equal(window.reason, 'chassis work');
  assert.equal(window.until, '2026-10-20T03:00:00Z');
  // Display data must not cost the cards a render: the same payload twice is the same object,
  // and Node is memoised on it.
  assert.equal(mergeLiveData(input, inside), inside);
  assert.equal(inside.data.data.node.cpu.usage, 5);

  // The window closed: the server stops sending the field, and the badge has to go with it
  // rather than keep asserting a window that ended.
  delete input.node.maintenance;
  const outside = mergeLiveData(input, inside);
  assert.notEqual(outside, inside);
  assert.equal(outside.data.data.node.maintenance, undefined);
  assert.equal(outside.data.data.node.cpu.usage, 5);
});

test('an empty maintenance object still means the node is inside a window', () => {
  const { mergeLiveData } = load(path.join(root, '../utils/liveData.ts'));
  // A window may carry no name and no reason; "in maintenance" is the presence of the object,
  // so normalising must not turn it into "no window".
  const live = mergeLiveData({ node: { client: 'node', online: true, maintenance: {} } }, null);
  // Spread into this realm for the same reason as above: the assertion is about the keys, not
  // about which context constructed the object.
  assert.deepEqual({ ...live.data.data.node.maintenance }, {});
});

test('what a node says is wrong with itself reaches its card, and leaves with the problem', () => {
  const { mergeLiveData } = load(path.join(root, '../utils/liveData.ts'));
  // As the agent writes it: one line per problem, each with its line break.
  const message = 'failed to get uptime: permission denied\nbackup status: disk full\n';
  const input = { node: { client: 'node', online: true, cpu: 5, message } };

  const troubled = mergeLiveData(input, null);
  assert.equal(troubled.data.data.node.message, message);
  // The same problem again must not cost the card a render.
  assert.equal(mergeLiveData(input, troubled), troubled);

  // Another problem replaces it, although no measured value has changed.
  input.node.message = 'backup status: disk full';
  const other = mergeLiveData(input, troubled);
  assert.equal(other.data.data.node.message, 'backup status: disk full');

  // The node has recovered: its next report has no message, so the server leaves the key out.
  delete input.node.message;
  const recovered = mergeLiveData(input, other);
  assert.notEqual(recovered, other);
  assert.equal(recovered.data.data.node.message, '');
  assert.equal(recovered.data.data.node.cpu.usage, 5);
});

test('only text counts as a message, or a card would warn about nothing', () => {
  const { mergeLiveData } = load(path.join(root, '../utils/liveData.ts'));
  for (const message of ['', ' ', '\n', null, undefined, 0, 1, true, {}, ['text']]) {
    const live = mergeLiveData({ node: { client: 'node', online: true, message } }, null);
    assert.equal(live.data.data.node.message, '', JSON.stringify(message));
  }
});

// Exercise real React context identity across the new module boundaries. Effects
// intentionally do not run in SSR; HTTP/connection lifecycles are separate tests.
for (const [name, provider, hook, field] of [
  ['Account', 'AccountProvider', 'useAccount', 'account'],
  ['AdminNavigation', 'AdminNavigationProvider', 'useAdminNavigation', 'refreshVersion'],
  ['CommandClipboard', 'CommandClipboardProvider', 'useCommandClipboard', 'commands'],
  ['LiveData', 'LiveDataProvider', 'useLiveData', 'live_data'],
  ['LoadAlert', 'LoadAlertProvider', 'useLoadAlert', 'loadAlerts'],
  ['NodeDetails', 'NodeDetailsProvider', 'useNodeDetails', 'nodeDetail'],
  ['NodeList', 'NodeListProvider', 'useNodeList', 'nodeList'],
  ['Notification', 'OfflineNotificationProvider', 'useOfflineNotification', 'offlineNotification'],
  ['PingTask', 'PingTaskProvider', 'usePingTask', 'pingTasks'],
  ['PublicInfo', 'PublicInfoProvider', 'usePublicInfo', 'publicInfo'],
  ['RPC2', 'RPC2Provider', 'useRPC2', 'client'],
]) {
  test(name + ' consumer resolves its split provider', () => {
    const Provider = load(path.join(root, name + 'Provider.tsx'))[provider];
    const useValue = load(path.join(root, name + 'Context.ts'))[hook];
    let value;
    const Consumer = () => { value = useValue(); return React.createElement('span', null, 'connected'); };
    let tree = React.createElement(Provider, null, React.createElement(Consumer));
    if (name === 'LiveData' || name === 'NodeList') {
      const RPC2Provider = load(path.join(root, 'RPC2Provider.tsx')).RPC2Provider;
      tree = React.createElement(RPC2Provider, null, tree);
    }
    assert.match(renderToString(tree), /connected/);
    assert.ok(Object.hasOwn(value, field));
    if (name === 'LiveData') assert.equal(value.showCallout, false); // default context is true
  });
}
