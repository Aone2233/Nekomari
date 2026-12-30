import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';

const SRC = new URL('../src/', import.meta.url);
const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
const compiled = ts.transpileModule(readFileSync(new URL('utils/randomKey.ts', SRC), 'utf8'), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;

/** The real module in a browser whose random sources are the given ones. Math.random is a trap. */
function load(crypto) {
  const context = vm.createContext({ exports: {}, ...(crypto === undefined ? {} : { crypto }) });
  vm.runInContext('Math.random = () => { throw new Error("Math.random was asked for a key"); };', context);
  vm.runInContext(compiled, context);
  return context.exports.randomKey;
}

/** Web Crypto that hands out the given bytes in turn, over and over. */
function cryptoWith(bytes) {
  let next = 0;
  return {
    getRandomValues(array) {
      assert.equal(array.constructor.name, 'Uint8Array');
      for (let i = 0; i < array.length; i++) array[i] = bytes[next++ % bytes.length];
      return array;
    },
  };
}

const count = (text) => {
  const counts = new Map();
  for (const character of text) counts.set(character, (counts.get(character) ?? 0) + 1);
  return counts;
};

test('a key has the length that was asked for and only letters and digits', () => {
  const randomKey = load(globalThis.crypto);
  const seen = new Set();
  for (const length of [0, 1, 8, 24]) {
    for (let i = 0; i < 500; i++) {
      const key = randomKey(length);
      assert.match(key, new RegExp(`^[A-Za-z0-9]{${length}}$`));
      if (length === 24) seen.add(key);
    }
  }
  assert.equal(seen.size, 500, 'a key was made twice');
  assert.equal(count([...seen].join('')).size, ALPHABET.length, 'some characters never appear');
});

// A byte modulo 62 favours the first eight characters: 256 = 4 * 62 + 8. Every value of a byte is
// handed out equally often here, so every character has to be as well, and exactly so.
test('no character is more likely than another', () => {
  const bytes = Array.from({ length: 256 }, (_, value) => value);
  const rounds = 5;
  for (const order of [bytes, bytes.toReversed()]) {
    const counts = count(load(cryptoWith(order))(rounds * 4 * ALPHABET.length));
    assert.deepEqual([...counts.keys()].sort(), [...ALPHABET].sort());
    assert.deepEqual([...new Set(counts.values())], [rounds * 4]);
  }
});

test('the values that would favour some characters are skipped, not used', () => {
  assert.equal(load(cryptoWith([248, 255, 0, 250, 61, 247]))(6), 'A99A99');
});

// Browsers offer getRandomValues on plain HTTP too, so no panel needs a fallback. Math.random
// would make a key that looks as good as any other.
test('without Web Crypto there is an error and no key', () => {
  for (const crypto of [undefined, null, {}, { getRandomValues: null }]) {
    assert.throws(() => load(crypto)(24), /Web Crypto is not available/);
  }
  const refusing = { getRandomValues() { throw new Error('no entropy'); } };
  assert.throws(() => load(refusing)(24), /no entropy/);
});

// Math.random stays where nothing depends on nobody guessing the value. Before adding a file:
// a key, a token or a password belongs to randomKey.
test('nothing else in the panel draws on Math.random', () => {
  const allowed = {
    'lib/rpc2.ts': 'spreads reconnects over time',
    'pages/terminal/CommandClipboard.tsx': 'suggests a name for a saved command',
    'pages/terminal/useRemoteFileUpload.ts': 'tells the rows of a list on this page apart',
  };
  const found = readdirSync(SRC, { recursive: true })
    .map((name) => name.replaceAll('\\', '/'))
    .filter((name) => /\.[cm]?[jt]sx?$/.test(name))
    .filter((name) => name !== 'utils/randomKey.ts' && /Math\s*\.\s*random/.test(readFileSync(new URL(name, SRC), 'utf8')));
  assert.deepEqual(found.sort(), Object.keys(allowed).sort());
});
