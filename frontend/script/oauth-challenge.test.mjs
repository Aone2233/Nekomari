import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';
import i18next from 'i18next';

/**
 * What the code page of a provider sign-in makes of the panel's answers. The page itself is
 * exercised against a real panel by `oauth-2fa.spec.py`; the answers here are the ones a real
 * panel cannot be made to give on demand.
 */
const i18n = i18next.createInstance();
await i18n.init({ lng: 'zh_CN', resources: Object.fromEntries(['en', 'zh_CN'].map((language) =>
  [language, { translation: JSON.parse(readFileSync(new URL(`../src/i18n/locales/${language}.json`, import.meta.url), 'utf8')) }])) });

let answer;
let requests = [];
const context = vm.createContext({
  Error, String, JSON,
  fetch: async (url, init) => {
    requests.push({ url, ...init });
    if (answer instanceof Error) throw answer;
    return answer;
  },
});
function load(name) {
  const exports = {};
  const { outputText } = ts.transpileModule(readFileSync(new URL(`../src/lib/${name}.ts`, import.meta.url), 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  });
  vm.runInContext(`(function(exports, require) { ${outputText}\n})`, context)(exports, (dependency) =>
    dependency === 'i18next' ? { __esModule: true, default: i18n } : load(dependency.replace('./', '')));
  return exports;
}
const { readOAuthChallenge, answerOAuthChallenge } = load('oauthChallenge');
const plain = (value) => JSON.parse(JSON.stringify(value));
const read = async (response) => { answer = response; requests = []; return plain(await readOAuthChallenge()); };
const send = async (response) => { answer = response; requests = []; return plain(await answerOAuthChallenge('123456')); };
const json = (body, status = 200) => new Response(JSON.stringify(body), { status });
const refusal = (status, message, data) => json({ status: 'error', message, data }, status);
const page = (status) => new Response('<html>proxy</html>', { status });

test('the status of the sign-in is taken from the panel', async () => {
  for (const data of [{ pending: true, expires_in: 42, next: '/database-recovery' }, { pending: false, expires_in: 0, next: '/admin/dashboard' }]) {
    assert.deepEqual(await read(json({ status: 'success', data })), data);
  }
  assert.deepEqual(requests, [{ url: '/api/oauth/2fa' }]);
});

test('without a usable status the code can still be sent', async () => {
  for (const broken of [new Error('offline'), page(200), page(502), refusal(500, 'broken'), json({ status: 'success' })]) {
    assert.deepEqual(await read(broken), { pending: true, expires_in: 300, next: '/admin/dashboard' });
  }
});

test('the code goes in the body, and only a session the panel confirms counts', async () => {
  assert.deepEqual(await send(json({ status: 'success', data: { next: '/admin/dashboard' } })), { signedIn: true, next: '/admin/dashboard' });
  assert.deepEqual(plain(requests), [{
    url: '/api/oauth/2fa', method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"2fa_code":"123456"}',
  }]);
  for (const odd of [page(200), json({ status: 'success' }), json({ status: 'success', data: {} }), refusal(200, 'no', { next: '/admin/dashboard' })]) {
    assert.equal((await send(odd)).signedIn, false);
  }
});

test('a refusal is shown in the reader\'s language, and the panel decides whether it is final', async () => {
  for (const [status, key, pending] of [
    [401, 'oauth_2fa_invalid', true], [429, 'login_throttled', true], [401, 'oauth_2fa_attempts', false], [401, 'oauth_2fa_expired', false],
  ]) {
    const got = await send(refusal(status, 'English', { pending, error_key: key }));
    assert.deepEqual(got, { signedIn: false, pending, message: i18n.t(`server_errors.${key}`) });
    assert.match(got.message, /[一-鿿]/);
  }
});

test('a failure that is not the panel\'s refusal does not end the sign-in', async () => {
  for (const [broken, message] of [
    [new Error('Failed to fetch'), 'Failed to fetch'], [page(502), 'HTTP 502'], [json(null, 500), 'HTTP 500'],
    [refusal(500, 'Failed to check the 2FA code. Try again.', { pending: true }), 'Failed to check the 2FA code. Try again.'],
    [refusal(400, 'Invalid request body'), 'Invalid request body'],
  ]) {
    assert.deepEqual(await send(broken), { signedIn: false, pending: true, message });
  }
});
