import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';
import i18next from 'i18next';
import ts from 'typescript';

const SRC = new URL('../src/', import.meta.url);
const LOCALES = new URL('i18n/locales/', SRC);

const exports = {};
vm.runInNewContext(
  ts.transpileModule(readFileSync(new URL('lib/reorder.ts', SRC), 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText,
  { exports },
);

const ids = ['7c9e6679-7425', '9b2d1f00-11aa', 'e4eaaaf2-d142'];
const items = ids.map((id, index) => ({ id, name: ['Tokyo', 'Osaka <1>', 'Kyoto'][index] }));
const languages = readdirSync(LOCALES).map((name) => name.replace('.json', ''));

/** Every sentence of one move, from the real texts of a language and without a fallback. */
async function sentences(language, enabled = true) {
  const i18n = i18next.createInstance();
  const translation = JSON.parse(readFileSync(new URL(`${language}.json`, LOCALES), 'utf8'));
  await i18n.init({
    lng: language, fallbackLng: false, interpolation: { escapeValue: false },
    resources: { [language]: { translation } },
  });
  const { announcements, screenReaderInstructions } = exports.reorderAccessibility(i18n.t, items, enabled);
  const active = { id: ids[1] };
  return {
    start: announcements.onDragStart({ active }),
    over: announcements.onDragOver({ active, over: { id: ids[2] } }),
    outside: announcements.onDragOver({ active, over: null }),
    dropped: announcements.onDragEnd({ active, over: { id: ids[2] } }),
    cancelled: announcements.onDragCancel({ active, over: { id: ids[2] } }),
    unknown: announcements.onDragEnd({ active: { id: 'gone' }, over: { id: ids[2] } }),
    instructions: screenReaderInstructions.draggable,
  };
}

test('a move is announced by name and position in every language, never by ID', async () => {
  assert.equal(languages.length, 5);
  const seen = new Set();
  for (const language of languages) {
    const said = await sentences(language);
    assert.equal(said.start, undefined, 'the first onDragOver says it');
    assert.equal(said.unknown, undefined, 'a row that is gone is not announced');
    for (const key of ['over', 'outside', 'dropped', 'cancelled']) {
      assert.ok(said[key].includes('Osaka <1>'), `${language}: ${said[key]}`);
      assert.ok(!ids.some((id) => said[key].includes(id)), `${language}: ${said[key]}`);
    }
    for (const [key, position] of [['over', 3], ['outside', 2], ['dropped', 3]]) {
      const numbers = said[key].replace('Osaka <1>', '').match(/\d+/g).map(Number).sort();
      assert.deepEqual(numbers, [position, 3].sort(), `${language}: ${said[key]}`);
    }
    assert.ok(!said.instructions.startsWith('reorder.'), language);
    seen.add(said.instructions);
  }
  assert.equal(seen.size, languages.length, 'no language repeats the text of another');
});

test('a row dropped after reordering was blocked is announced as not moved', async () => {
  for (const language of languages) {
    const said = await sentences(language, false);
    assert.equal(said.dropped, said.cancelled);
  }
});
