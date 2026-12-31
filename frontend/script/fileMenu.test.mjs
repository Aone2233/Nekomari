import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import test from 'node:test';
import ts from 'typescript';

// Exercise the real module: its only import is a type, so the transpiled CommonJS runs in
// a bare vm context.
const source = readFileSync(new URL('../src/pages/terminal/fileMenu.ts', import.meta.url), 'utf8');
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;

const context = { module: { exports: {} }, exports: {}, console };
context.exports = context.module.exports;
vm.runInNewContext(compiled, context);
const { fileMenuLabel, isMenuKey, nextMenuEntry, selectWithSpace } = context.module.exports;

const press = (key, modifiers = {}) => ({ key, ctrlKey: false, altKey: false, metaKey: false, shiftKey: false, ...modifiers });

test('the menu key and Shift+F10 open a menu, and nothing close to them does', () => {
  assert.equal(isMenuKey(press('ContextMenu')), true);
  assert.equal(isMenuKey(press('F10', { shiftKey: true })), true);

  assert.equal(isMenuKey(press('F10')), false, 'F10 alone belongs to the browser');
  assert.equal(isMenuKey(press('ContextMenu', { shiftKey: true })), false);
  for (const modifier of ['ctrlKey', 'altKey', 'metaKey']) {
    assert.equal(isMenuKey(press('ContextMenu', { [modifier]: true })), false, modifier);
    assert.equal(isMenuKey(press('F10', { shiftKey: true, [modifier]: true })), false, modifier);
  }
  for (const key of ['F2', 'F9', 'Enter', ' ', 'm']) assert.equal(isMenuKey(press(key, { shiftKey: true })), false, key);
});

const labels = ['Open', 'Refresh', 'Copy', 'Copy path', 'Cut', 'Delete'];

test('the arrow keys go through a menu and around its ends', () => {
  assert.equal(nextMenuEntry(press('ArrowDown'), 0, labels), 1);
  assert.equal(nextMenuEntry(press('ArrowDown'), 5, labels), 0);
  assert.equal(nextMenuEntry(press('ArrowUp'), 1, labels), 0);
  assert.equal(nextMenuEntry(press('ArrowUp'), 0, labels), 5);
  assert.equal(nextMenuEntry(press('Home'), 4, labels), 0);
  assert.equal(nextMenuEntry(press('End'), 1, labels), 5);
});

test('a menu that a mouse opened has no entry yet, so the arrow keys start at its ends', () => {
  assert.equal(nextMenuEntry(press('ArrowDown'), -1, labels), 0);
  assert.equal(nextMenuEntry(press('ArrowUp'), -1, labels), 5);
});

test('a letter goes to the next entry that starts with it', () => {
  assert.equal(nextMenuEntry(press('c'), 0, labels), 2);
  assert.equal(nextMenuEntry(press('c'), 2, labels), 3);
  assert.equal(nextMenuEntry(press('c'), 4, labels), 2, 'around the end');
  assert.equal(nextMenuEntry(press('D', { shiftKey: true }), 0, labels), 5);
  assert.equal(nextMenuEntry(press('o'), -1, labels), 0);
  assert.equal(nextMenuEntry(press('o'), 0, labels), 0, 'the only one stays');
  assert.equal(nextMenuEntry(press('复'), 0, ['打开', '复制']), 1);
});

test('every other key is left alone', () => {
  // A space and Enter choose the entry that has the focus: the browser does that for a button.
  for (const key of [' ', 'Enter', 'Escape', 'Tab', 'ArrowLeft', 'ArrowRight', 'F2', 'x']) {
    assert.equal(nextMenuEntry(press(key), 1, labels), -1, key);
  }
  for (const modifier of ['ctrlKey', 'altKey', 'metaKey']) {
    assert.equal(nextMenuEntry(press('c', { [modifier]: true }), 0, labels), -1, modifier);
  }
  for (const key of ['ArrowDown', 'ArrowUp', 'Home', 'End', 'c']) {
    assert.equal(nextMenuEntry(press(key), -1, []), -1, `${key} without entries`);
  }
});

test('the space bar clicks with the keys that select, once for each press', () => {
  context.MouseEvent = class { constructor(type, init) { Object.assign(this, init, { type }); } };
  const send = (stroke) => {
    const seen = { clicks: [], prevented: false };
    const event = { ...stroke, preventDefault: () => { seen.prevented = true; }, currentTarget: { dispatchEvent: (click) => seen.clicks.push(click) } };
    seen.handled = selectWithSpace(event);
    return seen;
  };
  for (const modifier of ['ctrlKey', 'metaKey', 'shiftKey']) {
    const { handled, prevented, clicks: [click, ...more] } = send(press(' ', { [modifier]: true }));
    assert.deepEqual([handled, prevented, click.type, click.bubbles, more.length], [true, true, 'click', true, 0], modifier);
    assert.deepEqual(['ctrlKey', 'metaKey', 'shiftKey'].filter((name) => click[name]), [modifier]);
  }
  const held = send({ ...press(' ', { ctrlKey: true }), repeat: true });
  assert.deepEqual([held.handled, held.prevented, held.clicks.length], [true, true, 0], 'held');
  // The browser clicks for the rest: a space alone opens the menu of a button.
  for (const stroke of [press(' '), press('Enter', { ctrlKey: true }), press('a', { ctrlKey: true })]) {
    const { handled, prevented, clicks } = send(stroke);
    assert.deepEqual([handled, prevented, clicks.length], [false, false, 0], stroke.key);
  }
});

const languages = ['en', 'zh_CN', 'zh_TW', 'ja_JP', 'id_ID'];

test('a menu is named after what it acts on, in every language', () => {
  for (const language of languages) {
    const texts = JSON.parse(readFileSync(new URL(`../src/i18n/locales/${language}.json`, import.meta.url), 'utf8')).file_manager;
    const t = (key, options) => {
      const text = texts[key.replace('file_manager.', '')];
      assert.equal(typeof text, 'string', `${language}: ${key}`);
      return text.replace(/\{\{(\w+)\}\}/g, (_, name) => String(options[name]));
    };
    const folder = fileMenuLabel(t, []);
    const one = fileMenuLabel(t, [{ name: 'notes.md' }]);
    const several = fileMenuLabel(t, [{ name: 'notes.md' }, { name: 'src' }, { name: 'main.go' }]);
    assert.match(one, /notes\.md/, language);
    assert.match(several, /3/, language);
    assert.doesNotMatch(several, /notes\.md/, language);
    assert.equal(new Set([folder, one, several]).size, 3, language);
    if (language !== 'en') {
      assert.notEqual(folder, fileMenuLabel((_key, fallback) => fallback, []), `${language} is translated`);
    }
  }
});

test('the names still make sense where a text is missing', () => {
  const t = (_key, fallback) => (typeof fallback === 'string' ? fallback : fallback.defaultValue);
  assert.equal(fileMenuLabel(t, []), 'Folder actions');
  assert.equal(fileMenuLabel(t, [{ name: 'a.txt' }]), 'Actions for a.txt');
  assert.equal(fileMenuLabel(t, [{ name: 'a.txt' }, { name: 'b.txt' }]), 'Actions for 2 selected items');
});
