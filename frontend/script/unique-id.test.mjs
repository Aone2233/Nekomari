import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';

const SRC = new URL('../src/', import.meta.url);

/** The real module on a page over plain HTTP, whose Web Crypto has getRandomValues and no randomUUID. */
function load(name, modules = {}) {
  const { outputText } = ts.transpileModule(readFileSync(new URL(name, SRC), 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  });
  const exports = {};
  vm.runInNewContext(outputText, {
    exports,
    crypto: { getRandomValues: (array) => array },
    require: (specifier) => modules[specifier] ?? assert.fail(`unexpected import: ${specifier}`),
  });
  return exports;
}

const helper = load('utils/uniqueId.ts');

test('no ID is given out twice, whatever it is for', () => {
  const ids = Array.from({ length: 1000 }, (_, i) => helper.uniqueId(i % 2 ? 'upload' : 'terminal-tab'));
  assert.equal(new Set(ids).size, ids.length);
  assert.ok(ids.every((id, i) => id.startsWith(i % 2 ? 'upload-' : 'terminal-tab-')));
});

test('tabs of the same server have IDs of their own over plain HTTP', () => {
  const { createTab, createTabId } = load('pages/terminal/terminalTypes.ts', { '@/utils/uniqueId': helper });
  const client = { uuid: 'node-a', name: 'Alpha', os: 'linux' };
  const tabs = [createTab(client), createTab(client)];
  assert.deepEqual(tabs.map(({ uuid, title }) => [uuid, title]), [['node-a', 'Alpha'], ['node-a', 'Alpha']]);
  assert.equal(new Set([...tabs.map((tab) => tab.id), createTabId()]).size, 3);
});

// Browsers offer crypto.randomUUID only over HTTPS and on localhost, where development and most
// tests happen, so a call that breaks a panel on plain HTTP looks fine. An ID for the page comes
// from uniqueId, a key or a token from randomKey.
test('nothing in the panel asks for crypto.randomUUID', () => {
  const found = readdirSync(SRC, { recursive: true })
    .map((name) => name.replaceAll('\\', '/'))
    .filter((name) => /\.[cm]?[jt]sx?$/.test(name))
    .filter((name) => name !== 'utils/uniqueId.ts' && readFileSync(new URL(name, SRC), 'utf8').includes('randomUUID'));
  assert.deepEqual(found, []);
});
