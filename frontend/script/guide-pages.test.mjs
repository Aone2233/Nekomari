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
 * The pages that run without the panel around them: installation, the two database guides and the
 * code page of a provider sign-in.
 *
 * A panel shows a guide only while it cannot start, so walking the routes of a working one never
 * renders them. The recovery guide rendered without end (React error #301) from v0.1.24 on, and
 * nothing here opened it. React has the same limit on the server, so such a loop throws below.
 *
 * `renderToString` runs no effects: this is each page before its first answer from the server.
 * `database-recovery.spec.py` takes the recovery guide further, on a real panel.
 */

const requireHere = createRequire(import.meta.url);
// From the same registry as the pages below: react-i18next ships separate ESM and CJS builds,
// and mixing them hands the page a different context (see sla-maintenance.test.mjs).
const { I18nextProvider } = requireHere('react-i18next');
const { Theme } = requireHere('@radix-ui/themes');
const srcRoot = fileURLToPath(new URL('../src/', import.meta.url));
// The two modules that only Vite can load.
const modules = new Map([
  ['lib/publicAsset.ts', { publicAsset: (file) => `/${file}` }],
  ['i18n/config.ts', { SUPPORTED_LANGUAGES: [], ensureLanguage: async () => {} }],
].map(([file, exports]) => [path.join(srcRoot, file), { exports }]));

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
      if (spec.endsWith('.css')) return {};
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

const languages = ['en', 'zh_CN', 'zh_TW', 'ja_JP', 'id_ID'];
const i18n = i18next.createInstance();
await i18n.init({
  lng: 'en',
  showSupportNotice: false,
  resources: Object.fromEntries(languages.map((code) => [code, {
    translation: JSON.parse(readFileSync(path.join(srcRoot, `i18n/locales/${code}.json`), 'utf8')),
  }])),
});

for (const [page, text] of [
  ['install', 'install.welcome_title'],
  ['database_migration', 'metric_store_restructure.title'],
  ['database_recovery', 'database_recovery.title'],
  ['oauth_2fa', 'loading'],
]) {
  test(`${page} renders before the server has answered, in every language`, () => {
    const { default: Page } = load(path.join(srcRoot, `pages/${page}.tsx`));
    for (const language of languages) {
      void i18n.changeLanguage(language);
      const html = renderToString(
        React.createElement(I18nextProvider, { i18n }, React.createElement(Theme, null, React.createElement(Page))),
      );
      const expected = i18n.getResource(language, 'translation', text);
      assert.ok(expected && html.includes(expected), `${language}: no "${expected}" in ${html.slice(0, 400)}`);
    }
  });
}
