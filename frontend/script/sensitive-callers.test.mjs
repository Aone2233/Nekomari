/**
 * The panel has to send a second factor wherever the server now asks for one.
 *
 * `pkg/rpc/sensitive.go` is the registry: `MarkSensitive` puts a method behind the
 * sensitive-operation 2FA gate, and `web/rpc/jsonrpc/transport.go` is the single
 * place that consults it. Nothing in the frontend derives that list, so adding a
 * method to it — or moving a page onto one — silently turns a working control into
 * `Permission denied` for every account with 2FA enabled. That is exactly what
 * happened on 2026-12-09 when `admin:setPluginEnabled` became sensitive: the plugin
 * switch had no way to ask for a code.
 *
 * This is a source-level check, like `role-tiers.test.mjs`, and says so: it reads the
 * `MarkSensitive` calls and the page sources rather than running either. It cannot
 * tell whether the code reaches the request — it can only fail when a page that names
 * a sensitive method stops mentioning one. The behavioural half lives in Go:
 * `TestEverySensitiveMethodRefusesASessionWithoutASecondFactor` walks the same list
 * and proves the gate refuses a session that has 2FA and no code.
 *
 * Not covered on purpose: the REST routes (`/api/admin/task/exec`,
 * `/api/admin/client/:uuid/token/rotate`) call `fetch` directly rather than naming an
 * `admin:` method, and their second factor requirement is a gin middleware pinned by
 * the router tests.
 */

import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

const root = fileURLToPath(new URL('../', import.meta.url));
const rpcDir = new URL('../../web/rpc/jsonrpc/', import.meta.url);

/** Methods the server puts behind the sensitive-operation second factor. */
function sensitiveMethods() {
  const found = new Set();
  for (const file of readdirSync(rpcDir)) {
    if (!file.endsWith('.go') || file.endsWith('_test.go')) continue;
    const text = readFileSync(new URL(file, rpcDir), 'utf8');
    for (const match of text.matchAll(/MarkSensitive\("([^"]+)"\)/g)) {
      found.add(match[1]);
    }
  }
  return found;
}

/** Every hand-written frontend source file, with its text. */
function frontendSources(dir = new URL('../src/', import.meta.url)) {
  const out = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const url = new URL(entry.name + (entry.isDirectory() ? '/' : ''), dir);
    if (entry.isDirectory()) {
      out.push(...frontendSources(url));
      continue;
    }
    if (!/\.(ts|tsx)$/.test(entry.name)) continue;
    out.push({ name: path.relative(root, fileURLToPath(url)), text: readFileSync(url, 'utf8') });
  }
  return out;
}

test('the sensitive-method registry is readable and not empty', () => {
  const methods = sensitiveMethods();
  // The register sites are the source of truth, so a parser that stopped matching
  // would turn this whole file into a green no-op.
  assert.ok(
    methods.size >= 8,
    `parsed only ${methods.size} sensitive methods; the MarkSensitive call shape changed`,
  );
  assert.ok(methods.has('admin:dbExec'), 'admin:dbExec is missing from the parsed registry');
});

test('a page that names a sensitive method also sends a second factor', () => {
  const methods = sensitiveMethods();
  const offenders = [];
  let checked = 0;
  for (const file of frontendSources()) {
    const named = [...methods].filter((method) => file.text.includes(`"${method}"`));
    if (named.length === 0) continue;
    checked += 1;
    if (!file.text.includes('2fa_code')) {
      offenders.push(`${file.name} calls ${named.join(', ')} but never sets "2fa_code"`);
    }
  }
  assert.deepEqual(offenders, [], offenders.join('\n'));
  // A silent zero here would mean the loop above never ran, which is the failure
  // mode this file exists to prevent rather than repeat.
  assert.ok(checked > 0, 'no frontend file names a sensitive method; the matcher is broken');
});
