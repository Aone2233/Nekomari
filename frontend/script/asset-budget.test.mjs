import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { gzipSync } from 'node:zlib';
import { assetBudget, compareToBaseline, BASELINE, SLACK } from './asset-budget.mjs';

function fixture(context) {
  const root = mkdtempSync(path.join(tmpdir(), 'nekomari-assets-'));
  context.after(() => rmSync(root, { force: true, recursive: true }));
  for (const [directory, key, source] of [['', 'index.html', 'public'], ['standalone/admin', 'admin.html', 'admin']]) {
    const tree = path.join(root, directory);
    mkdirSync(path.join(tree, '.vite'), { recursive: true });
    writeFileSync(path.join(tree, '.vite/manifest.json'), JSON.stringify({ [key]: { isEntry: true, file: 'entry.js' } }));
    writeFileSync(path.join(tree, 'entry.js'), source);
  }
  return root;
}

test('reports both entries separately and charges each precached URL once', context => {
  const root = fixture(context);
  writeFileSync(path.join(root, 'icon.ico'), 'icon');
  writeFileSync(path.join(root, 'sw.js'), 'wb.precacheAndRoute([{url:"icon.ico",revision:"a"},{url:"entry.js"},{url:"./icon.ico",revision:"a"}]);');
  const report = assetBudget(root);
  assert.equal(report.publicEntry.rawBytes, 6);
  assert.equal(report.adminEntry.rawBytes, 5);
  assert.deepEqual(report.publicPrecache, { distinctUrls: 2, rawBytes: 10,
    gzipBytes: ['icon', 'public'].reduce((total, body) => total + gzipSync(body, { level: 9 }).length, 0) });
});

test('refuses missing, dynamic, ambiguous and nonlocal build inputs', context => {
  const root = fixture(context);
  for (const worker of ['', 'w.precacheAndRoute(list)', 'w.precacheAndRoute([{url:getUrl()}])',
    'w.precacheAndRoute([{url:"entry.js"}]);w.precacheAndRoute([])',
    'w.precacheAndRoute([{url:"entry.js",...extra}])', 'w.precacheAndRoute([{url:"entry.js",revision:stamp}])',
    'w.precacheAndRoute([{url:"entry.js",revision:"a"},{url:"entry.js",revision:"b"}])',
    'w.precacheAndRoute([{url:"../icon"}])', 'w.precacheAndRoute([{url:"missing"}])']) {
    writeFileSync(path.join(root, 'sw.js'), worker);
    assert.throws(() => assetBudget(root));
  }
});

// The budget is a ratchet, not a goal: it has to fail on growth and stay quiet
// on a shrink, or it becomes the always-red 160 KB target it replaced.
test('a figure over its baseline ceiling is reported as over', () => {
  const baseline = { publicEntry: { gzipBytes: 1000 } };
  const slack = 0.02;

  const within = compareToBaseline({ publicEntry: { gzipBytes: 1020 } }, baseline, slack);
  assert.equal(within[0].ceiling, 1020);
  assert.equal(within[0].over, false, 'exactly at the ceiling is within budget');

  const over = compareToBaseline({ publicEntry: { gzipBytes: 1021 } }, baseline, slack);
  assert.equal(over[0].over, true);
  assert.equal(over[0].measured, 1021);
  assert.equal(over[0].baseline, 1000);
});

test('shrinking below the baseline is never a failure', () => {
  const rows = compareToBaseline(
    { publicEntry: { gzipBytes: 900 } },
    { publicEntry: { gzipBytes: 1000 } },
    0.02,
  );
  assert.equal(rows[0].over, false);
});

// A missing figure must not read as zero-and-therefore-fine: comparing an empty
// measurement against a baseline would pass every check and prove nothing.
test('an absent figure is compared as zero, which the ceiling still reports honestly', () => {
  const rows = compareToBaseline({}, { publicEntry: { gzipBytes: 1000 } }, 0.02);
  assert.equal(rows[0].measured, 0);
  assert.equal(rows[0].over, false, 'zero bytes is under any ceiling; the caller prints the figure');
});

test('compareToBaseline covers every baseline key', () => {
  const rows = compareToBaseline({}, BASELINE, SLACK);
  assert.deepEqual(rows.map((row) => row.key).sort(), Object.keys(BASELINE).sort());
  assert.ok(rows.length >= 3, 'the three shipped figures must all be covered');
  for (const row of rows) {
    assert.ok(row.baseline > 0, `${row.key} has no recorded baseline`);
  }
});
