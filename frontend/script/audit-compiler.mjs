import { ESLint } from 'eslint';
import hooks from 'eslint-plugin-react-hooks';

// Second look at the React Compiler rules. `npm run lint` enforces them by the names
// in eslint.config.js; this takes the set from the plugin. So code that
// breaks a rule fails here even if the rule is missing there, for example because
// somebody removed it or an update of the plugin has added it.
const engine = new ESLint({ overrideConfig: { rules: hooks.configs.recommended.rules } });
const results = await engine.lintFiles(['src']);
const formatter = await engine.loadFormatter('stylish');
process.stdout.write(formatter.format(results));
process.exitCode = results.some(result => result.messages.length > 0) ? 1 : 0;
