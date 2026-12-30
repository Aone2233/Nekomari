import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import test from 'node:test';
import ts from 'typescript';

// Exercise the real client without a browser or a live server.
const exports = {};
const source = readFileSync(new URL('../src/lib/rpc2.ts', import.meta.url), 'utf8');
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;
const states = { DISCONNECTED: 'disconnected', CONNECTED: 'connected' };
let httpResponse;
vm.runInNewContext(compiled, {
  exports, AbortSignal, AbortController, setTimeout, clearTimeout,
  fetch: async () => httpResponse,
  require(name) {
    if (name === '../types/rpc2') return { RPC2ConnectionState: states };
    if (name === '../i18n/config') return { default: { t: value => value } };
    throw new Error(`Unexpected import: ${name}`);
  },
});

for (const reason of ['invalid params', 'request timed out', 'connection closed']) {
  test(`does not replay a sent operation after ${reason}`, async () => {
    const client = new exports.RPC2Client('/api/rpc2', { autoConnect: false });
    client.connectionState = states.CONNECTED;
    let wsCalls = 0;
    let httpCalls = 0;
    client.callViaWebSocket = async () => { wsCalls++; throw new Error(reason); };
    client.callViaHTTP = async () => { httpCalls++; };
    await assert.rejects(client.call('admin:exec', {}), { message: reason });
    assert.equal(wsCalls, 1);
    assert.equal(httpCalls, 0);
  });
}

test('uses HTTP when no WebSocket request has been sent', async () => {
  const client = new exports.RPC2Client('/api/rpc2', { autoConnect: false });
  client.callViaHTTP = async () => 'ok';
  assert.equal(await client.call('public:getVersion'), 'ok');
});

test('preserves an explicit committed outcome over HTTP and WebSocket', async () => {
  const payload = { code: -32051, message: 'saved but reload failed', data: {
    committed: true, error_key: 'config_import_schedule_pending',
  } };
  const check = error => {
    assert.equal(error.name, 'RPC2Error');
    assert.equal(error.code, -32051);
    assert.equal(error.committed, true);
    assert.equal(error.errorKey, 'config_import_schedule_pending');
    assert.equal(error.data, payload.data);
    return true;
  };
  const client = new exports.RPC2Client('/api/rpc2', { autoConnect: false });
  httpResponse = { ok: true, json: async () => ({ jsonrpc: '2.0', id: 1, error: payload }) };
  await assert.rejects(client.callViaHTTP('admin:importConfig', {}), check);
  const wsError = await new Promise(resolve => {
    client.pendingRequests.set(2, { resolve: () => assert.fail('unexpected success'), reject: resolve });
    client.handleMessage({ jsonrpc: '2.0', id: 2, error: payload });
  });
  check(wsError);
  const uncertain = new exports.RPC2Error({ code: -32603, message: 'error', data: { committed: 'true', error_key: '../bad' } });
  assert.equal(uncertain.committed, false);
  assert.equal(uncertain.errorKey, undefined);
});

// transport.go puts the reason in `data`; the page asks for a code only when it is there.
test('a refused second factor is read from the error either transport throws', async () => {
  const secondFactor = {};
  vm.runInNewContext(ts.transpileModule(
    readFileSync(new URL('../src/lib/secondFactor.ts', import.meta.url), 'utf8'),
    { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } },
  ).outputText, { exports: secondFactor });
  const client = new exports.RPC2Client('/api/rpc2', { autoConnect: false });
  let id = 100;
  for (const [data, expected] of [
    [{ second_factor: 'required' }, 'required'],
    [{ second_factor: 'invalid' }, 'invalid'],
    [{ second_factor: 'throttled', retry_after: 300 }, null],
    [{ second_factor: 'locked' }, null],
    [{}, null],
    ['required', null],
    [null, null],
    [undefined, null],
  ]) {
    const error = { code: -32041, message: 'refused', data };
    httpResponse = { ok: true, json: async () => ({ jsonrpc: '2.0', id: 1, error }) };
    const overHTTP = await client.callViaHTTP('admin:getClientToken', {}).catch(cause => cause);
    const overWS = await new Promise(resolve => {
      client.pendingRequests.set(++id, { resolve: () => assert.fail('unexpected success'), reject: resolve });
      client.handleMessage({ jsonrpc: '2.0', id, error });
    });
    for (const thrown of [overHTTP, overWS]) {
      assert.equal(thrown.name, 'RPC2Error');
      assert.equal(secondFactor.rpcSecondFactorRefusal(thrown), expected, JSON.stringify(data));
    }
  }
  for (const other of [new TypeError('Failed to fetch'), 'text', null, undefined]) {
    assert.equal(secondFactor.rpcSecondFactorRefusal(other), null);
  }
});

// The old client stopped after 5 attempts at a fixed 3 s interval, so a panel restart longer
// than 15 s left every call on the HTTP fallback until the page was reloaded. The default is now
// unlimited attempts with exponential backoff, capped and jittered.
test('reconnect is unbounded by default and backs off to a cap', () => {
  assert.equal(exports.shouldAttemptReconnect(0, 0), true);
  assert.equal(exports.shouldAttemptReconnect(999, 0), true);
  assert.equal(exports.shouldAttemptReconnect(4, 5), true);
  assert.equal(exports.shouldAttemptReconnect(5, 5), false);

  const base = 3000;
  const cap = 30000;
  const noJitter = () => 0.5;
  const delays = [1, 2, 3, 4, 5, 6].map((attempt) =>
    exports.nextReconnectDelay(attempt, base, cap, noJitter),
  );
  assert.deepEqual(delays, [3000, 6000, 12000, 24000, 30000, 30000]);
  for (let i = 1; i < delays.length; i++) {
    assert.ok(delays[i] >= delays[i - 1], `delay shrank: ${delays}`);
  }

  assert.equal(exports.nextReconnectDelay(3, base, cap, () => 0), 9600);
  assert.equal(exports.nextReconnectDelay(3, base, cap, () => 1), 14400);
});
