# Testing

## Running the suite

The Windows Agent rollback rehearsal runs on a disposable Windows runner with
no production credentials. It starts the two digest-pinned release binaries
against loopback under a SYSTEM scheduled task. With no acknowledgement the
native guard must restore the previous executable and restart it; the second
run must keep the new PID after a matching acknowledgement. Both runs check
the task definition and retained rollback digest. Only the guard executable
that passed both cases is uploaded. This fixture does not test production
telemetry or grant permission to change a host's execution policy.

```bash
# server + shared packages
go test ./...

# agent (nested module)
(cd agent && go test ./...)
```

CI runs the whole suite and excludes only the tests that genuinely need the
network, root or IPv6 — a denylist, not an allowlist:

```bash
go test ./... -count=1 -skip '^TestIpInfo$|^TestIpApi$|^TestGeojs$'
(cd agent && go test ./... -count=1 -skip 'TestICMPPing|TestTCPPing|TestHTTPPing')
```

These are CI's own two commands. The list used to be written here with only
`^TestIpInfo$`, so anyone following this file ran two tests that fail on a third-party
quota rather than on their change — see
[Why the three GeoIP ones are skipped](#why-the-three-geoip-ones-are-skipped-in-ci-and-how-they-fail).

The anchors matter: `^TestIpInfo$` skips only the upstream `utils/geoip` test that
requests ipinfo.io, while Nekomari's `TestIpInfo*` cases still run. This used to be
a `-run` allowlist, which silently excluded every test not named in it — 552 root
tests down to 79 — and it hid two `agent/unlock` tests that had been failing since
the commit that added them.

The theme prewarm tests check the disk after the worker signals completion.
They require a single `.complete` in the expected archive-hash directory; a
marker in a staging directory or a fallback to memory does not pass. They are
correctness tests, not a 30-second disk-speed benchmark: on a Windows runner
the marker was published after the old polling deadline.

Frontend checks run from `frontend` after `npm ci`: `npm test`, `npm run lint`
and `npm run build`. A separate CI job starts Vite on loopback and drives
Chromium against the mounted fixtures listed below. To run them locally:

```bash
cd frontend
python -m pip install -r script/requirements-browser.txt
python -m playwright install chromium
python script/chart-a11y.spec.py
python script/compiler-static.browser.spec.py
python script/admin-clock.browser.spec.py
python script/file-manager.browser.spec.py
python script/terminal-dialog.browser.spec.py
python script/terminal-page.browser.spec.py
python script/selector-state.browser.spec.py
python script/number-picker.browser.spec.py
python script/remote-file-tree.browser.spec.py
python script/account-sso-2fa.browser.spec.py
python script/client-token.browser.spec.py
python script/node-token.browser.spec.py
python script/node-events.browser.spec.py
python script/node-traffic-cycle.browser.spec.py
python script/generated-keys.browser.spec.py
python script/admin-node-table.browser.spec.py
python script/ping-family.browser.spec.py
```

| Spec | Fixture mounts | Covers |
|---|---|---|
| `accessible-names.spec.py` | real panel, five signed-in routes | every **visible** interactive element has a name from aria-label/labelledby/text/`<label>`/title. Reachability is "in the accessibility tree", not "has a box" — a zero-height control still announces. It is an accessible-name audit, not a screen-reader pass |
| `chart-a11y.spec.py` | `components/ui/chart` | the plot in Chromium's accessibility tree: a slider named after the chart and its series, with a hint and a range; the text of a point after each arrow key, also for a gap; no text without the focus, and the point that was left on return; nothing said for the pointer or for refreshed data; focus outline and tooltip, theme-resolved series and legend colors, a decorative legend icon, and an animated series update reaching new data |
| `compiler-static.browser.spec.py` | `components/PriceTags` | free-to-paid mount reads the clock; missing/invalid expiry stays neutral, renewal and minute ticks update urgency on desktop-light/mobile-dark |
| `admin-clock.browser.spec.py` | `pages/admin/sessions`, `pages/admin/dashboard` | time-dependent labels sharing one live clock without refetching, expiry boundaries and renewed exclusion, and a mounted dashboard moving its expiry window and urgency |
| `file-manager.browser.spec.py` | `pages/terminal/FileManagerPanel`, `pages/terminal/FileEditorDialog` | rename/delete refreshing the real directory, ctrl-deselect keeping only the remaining file selected, a stale directory response not replacing a newer node, a delayed read updating its own tab, and a post-reconnect refresh ignoring a prior connection's response; where the focus goes after a dialog that came from a menu, or whose opener is gone by then, why a dialog of the editor stays open, and a list that is announced only once it is there |
| `terminal-dialog.browser.spec.py` | `pages/terminal/TerminalDialog` | focus containment and return, safe destructive default, nested and first-focus Escape, quick-open option identity, scrolling and activation, composition-key guards; names, texts and the status line in all five languages, a refused value explained at its field, a button that keeps the focus while its action runs and gets it back from a screen reader without disturbing who reads, no deletion by Enter on the text, everything within reach in a window of 320 × 256, contrast, and forced colours |
| `terminal-page.browser.spec.py` | `pages/terminal` | the whole page at an address that Chromium treats as plain HTTP, where `crypto.randomUUID` is missing: a terminal opens and echoes input, three tabs can be switched, renamed and closed one by one, and two uploads cancelled one by one. `127.0.0.1` counts as secure, so a spec that opens only that address cannot see such a fault |
| `selector-state.browser.spec.py` | `components/SelectorDialog`, `components/NodeSelectorDialog` | cancel/confirm and external value updates, an uncontrolled node dialog's open/cancel/confirm, and a parent-controlled open without a trigger |
| `number-picker.browser.spec.py` | `components/ui/number-picker`, and the real `pages/admin/log` | one `onChange` per valid keystroke, an out-of-range draft kept then clamped on blur, a `defaultValue` change re-syncing without reporting, an unrelated parent render reporting nothing, and the log page's pagination: page 2 stays page 2, and editing the limit returns to page 1 exactly once |
| `remote-file-tree.browser.spec.py` | `pages/terminal/RemoteFileTree` | the root listing exactly once on mount, the directory memo (expanding lists once and re-expanding does not re-list), refresh forcing a re-list, reveal expanding and listing its ancestor chain, a root-path change dropping the memo, selection and context-menu targeting, and the menus of a row and of the folder from the keyboard |
| `account-sso-2fa.browser.spec.py` | `pages/admin/account` | the SSO bind/unbind buttons against the `RequireSensitive2FA` gate: an account without a factor keeps the bare URL and is shown no prompt, an account with one gets the OTP dialog, an empty code sends no request at all, the code reaches the query percent-encoded, and a `401` renders the server's message instead of navigating away to a raw JSON page |
| `client-token.browser.spec.py` | `pages/admin/nodeTable/RotateTokenButton` | independent recovery consent, optional TOTP, duplicate-submit exclusion, no automatic replay after refusal/lost response, secret disposal and mobile-dark in-page behavior |
| `node-token.browser.spec.py` | `pages/admin/nodeTable/NodeActions` with the real RPC client | the install dialog reading the token once per opening, whatever options are changed; no command and no copy button without a token; the prompt after a refusal, a wrong code corrected, a code sent once, a failed read retried; the edit dialog reading nothing until asked; the token gone on closing; no install or edit button for a viewer; a 360 px dark Chinese prompt |
| `node-events.browser.spec.py` | `components/NodeEventTimeline` | no `admin:getEvents` call for a visitor, a viewer, an operator or an account still loading; rows with zone-labelled times; "nothing recorded" and "could not be read" as different answers; "Show more" growing the list and a failure keeping it; a late answer not landing on another node; a 360 px dark Chinese page without clipping |
| `node-traffic-cycle.browser.spec.py` | `components/NodeTrafficCycle` in `components/DetailsGrid` | no call at all for a visitor, a viewer, an operator or an account still loading; the cycle total and its dates on one line of the details card, never one without the other; a node without a cycle, without dates or without a report; an open page moving on to the next cycle, a failure keeping the last answer and a hidden tab asking for nothing; a late answer replacing neither a newer one nor another node's; a 360 px dark Chinese page without clipping |
| `generated-keys.browser.spec.py` | `pages/admin/settings/general`, `pages/admin/settings/site` | both "Generate" buttons: a key of 24 and one of 8 letters and digits, made from the bytes of `crypto.getRandomValues` and saved as shown; without Web Crypto an error, no key and no request |
| `admin-node-table.browser.spec.py` | `pages/admin` | the 5 s poll, search, sort and selection of the node list; no reorder request under a search, by mouse or keyboard, also for a row picked up before it; arrow keys moving a node by one row, the announcements of a move in all five languages; no handle for a viewer |
| `ping-family.browser.spec.py` | `pages/admin/pingTask`, `pages/admin/pingTask_Task` | creating and editing tasks of one address family and their diagnostics; moving a task by keyboard, its announcements in all five languages, and no handle for a viewer |

**On Windows, `npm run build` can die with `[vite:esbuild-transpile] remove
C:\...\esbuild-<hash>: Access is denied`.** That is not a source error and `tsc -b` will
still be green: above an inline size threshold esbuild writes each input to a temp file
under `%TEMP%` and then removes it, and something on the host — a scanner holding the
freshly written file — denies that removal. It reproduces with synthetic input that never
touches this repository. Point `TEMP`/`TMP` at a directory inside the workspace for that
one command and the build completes; CI runs on Linux and never sees it.

Two limits are worth knowing before trusting a green run. The fixtures mount
components directly rather than routing to a page, so a page-level wiring bug is
invisible to them — a page can loop on mount and every fixture stays green, which
is exactly what happened to `pages/admin/settings/sign-on`. And `file-manager`
only opens a menu in the file tree, so `remote-file-tree` is what covers the tree now;
every admin page other than `dashboard` and `log` still has **no** browser
coverage, and changes there rest on the type checker, lint, the unit tests and
the build.

A fixture also answers in the server's place, so it cannot show that the server
leaves a field out. That was half of why the warning icon of a node never appeared,
and the other half was in the page. `uptime-history.spec.py` therefore sends a
warning to a real panel, as an agent does, and looks for the icon as an administrator
and as a visitor.

`file-manager` works every menu with the keyboard alone, on Linux. Browsers differ in
when they send a `contextmenu` event of their own for the menu key: Chromium does so
when the key goes down on Linux, when it comes up on Windows, and never on macOS.
`test_the_keys_of_a_menu` plays the Windows order with synthetic events. On 2026-12-30
the real key was pressed in Chrome 159 on Windows as well: on a row, the list, a row of
the tree, a tab and the text of the editor, each menu opened once and stayed open.

`npm run lint` enforces the React Compiler rules, in `src/` and in the fixtures under
`script/`. `npm run audit:compiler` checks `src/` once more with the list the plugin
recommends, whatever `eslint.config.js` says. Neither compiles anything.

The rules do not see everything. On 2026-12-30 a write to a ref during render and a
`setState` in an effect were put into each of the 322 components and hooks of `src/`, one
at a time, with `eslint-plugin-react-hooks` 7.1.1. Both were reported in 314:

- In `LoadAlertProvider`, `PluginMarketPage`, `UsersPage` and `useRemoteFileUpload` only
  the `setState` was. The plugin cannot analyse something else there and stops before it
  checks refs.
- In `Flag`, `LocaleHint`, `UsageBar` and `SettingCardCollapse.Header` neither was. The
  plugin skips a file in which every component is wrapped in `memo`, and a component that
  is assigned to a property.

Review changes to these eight by eye. The rules can also be satisfied without fixing
anything; see [the migration ledger](./COMPILER-MIGRATION-2026-09-23.md#the-audit-can-be-evaded-and-two-shapes-of-finding-look-alike).

### Admin cold start

After `npm run build` in `frontend/`, run `npm run --silent report:assets`.
It reports each public/admin entry separately from its Vite manifest, then
counts distinct public precache URLs and sums their raw and individual gzip-9
sizes. Pass `-- /path/to/dist` to inspect an existing production build. These
are artifact sizes, not the JS request count or time to first visible node;
measure those in the browser as described here.

The installed `metric-chart-csv-panel.spec.py --admin-chart` regression starts
from a guest deep link. A failed account read must offer Retry, and neither a
guest nor an unknown session should open the monitoring socket or send protected
requests. Signing in through the actual form must reveal the requested chart
without a second document navigation, preserving its query and fragment. The
server still enforces authorization; the UI gate only avoids unnecessary work.

The same browser spec installs a marker theme with the `emerald-insights` short
name: a public guest and a signed-in private browser must see its homepage;
a fresh private guest must reach the real login via an HTTP 302 from `/`,
without starting protected requests. No bundled copy of Emerald or production
credentials are required. `TestPrivateEmeraldHomeNavigation` covers probes,
deep links, share credentials and cache policy for both response variants.

The same installed-browser check inspects the private 302 itself (not just
the final document), then reads `nekomari-app` from Chromium's Resource
Timing entries for `/api/me` and `/api/public`. The router tests check that
cacheable responses are not annotated and the duration stops at first header
commit, including implicit writes, status-only responses and flushes.

The admin-chart run also supplies a synthetic newer release. On the real node
list, neither the accepted legal notice nor the unopened release notes may be
requested. The update button must open the notes with Enter and regain focus on
Escape. A Chinese installation with the notice still outstanding must show the
full text, remain open on a failed settings write and persist acceptance on retry.

In a 17-node comparison of the **v1.8.8 download and the local deferred-notices
candidate**, the admin layout's static import closure decreased from 48 to 42 JS
files (252,094 → 230,372 gzip bytes). Three fresh signed-in visits per build
transferred 73 → 69 JS files and 361,416 → 332,649 JS bytes. Median first node
was 4,483 → 4,218 ms; these small samples overlap and are not production latency.
The public precache is a separate budget, not a saving: 182 → 184 URLs and
4,435,228 → 4,435,970 raw bytes for these builds.

For the signed-in server list the spec also observes real asset requests: the
row-dialog chunk must be absent when the node is visible, and fetched once
when the name button is activated from the keyboard. The drawer must show that
node's UUID, take focus and return it to the same trigger on Escape before the
chart/CSV checks continue. The separate mounted admin-mutations suite covers
edit and billing error/retry without losing the entered values.

`admin-tools-navigation.browser.spec.py` opens the actual tools through the
sidebar in five locales at desktop and phone widths. It checks that a closed
group hides its links, then uses Enter on the disclosure before following the
link. In the 17-node cold-start fixture, the post-v1.8.7 sidebar candidate
reduced the admin layout's static JS closure from 50 to 48 files (294,917 →
252,094 bytes, each file gzipped at level 9). Three signed-in browser visits
per build transferred 75 → 73 JS files and 406,315 → 355,151 JS bytes;
median first visible node was 5,247 → 4,576 ms. The comparison used the v1.8.7
release and a local candidate, not two public deployments.

For a timing comparison, use separate old/candidate panel processes on the same
disposable installation with 17 synthetic nodes. Start a fresh Chromium process
per visit, block service workers, disable the HTTP cache and use a 1365×768
viewport with `zh-CN`. Set 4× CPU slowdown, 150 ms latency, 10 Mibit/s down and
5 Mibit/s up. Start timing before navigation; stop when the password field is
visible on `/admin`, or the first fixture node name is visible on authenticated
`/admin/servers`. Count same-origin JS requests and transfer bytes after another
2 seconds. Sign in via a separate API context for the latter so setup does not
warm the browser. Do not run this against a production account.

Three cold visits per route/build (v1.8.4 → candidate, median):

| Route | Visible | JS requests | JS transfer |
|---|---:|---:|---:|
| Guest `/admin` | 4,167 → 1,922 ms | 66 → 19 | 501,538 → 234,073 bytes |
| Signed-in `/admin/servers` | 5,616 → 4,909 ms | 86 → 80 | 440,318 → 419,697 bytes |

All guest visits went from ten 401 responses and two WebSocket attempts to zero
of each. These are isolated route measurements, not an end-to-end promise for
the Emerald homepage, a production CDN, or scrolling after load.

### Native terminal dialog check

From `frontend/`, run `npm run dev -- --host 127.0.0.1` and open
`/script/terminal-dialog.browser.html` in a desktop Chromium window. The fixture
uses the real dialog with synthetic file names and no terminal, RPC or Agent.
Enable Orca speech and IBus Intelligent Pinyin. Use keyboard focus and Enter to
open the triggers (rather than focusing a DOM element and clicking it at once).

| Action | Check |
|---|---|
| Open delete, then Escape | Orca presents the alert title, warning and Cancel. After Escape it presents the original Open delete button. |
| Open quick, then Down in the field | The initial option is `alpha.txt`; Orca presents `beta.txt` on Down while focus stays in the empty field. Tab goes to Cancel, not through the list; Enter on Cancel does not select a file. |
| Open quick again; wait, type `none`, wait | Orca says `2 results`, then `0 results`, half a second after the list has settled, and nothing about it while you type. |
| Open permissions; type `x`, Enter; Tab to the last field | Orca says `Enter a number.`, and the focus stays in the field. The last field has neither a label nor a placeholder and goes by the title of the dialog, `Permissions`. |
| Open save, Enter | Save All has the focus already and keeps it. Orca says `Working...` after half a second. |
| Open delete, Enter; ten times in a row | Enter reaches Cancel each time, and each time Orca presents Open delete again. |
| Reopen quick; type `nihao`, Space, then `nihao`, Escape | With libpinyin on a fresh profile the first candidate commits `你好`; only the second preedit is cancelled. Text stays `你好`, the dialog stays open and submit/selected/cancel counts do not change. A further Escape closes once. |

On 2026-11-26 the native check used Debian 13, Chromium 156, Orca 48.1 via
AT-SPI2 2.56.2 and IBus/libpinyin on an isolated X11 desktop. On the old
component the focus and alert controls produced Orca speech, but Down changed
the highlight to `beta.txt` without producing the filename. The corrected
component produced that filename in Orca's `SPEECH OUTPUT`. For a soundless
desktop use Speech Dispatcher's `sd_dummy` module: with a stalled speech backend
even the known-good controls can go silent. Inspect timestamps in the completed
log, not the size of the buffered log while Orca is running. This checks Orca's
generated speech text, not human listening, other screen readers or other IMEs.

On 2026-12-30 the rows on the list, the refused value, the running action and the
repeated confirmation were added and checked with the same versions, in a container
with Xvfb and `sd_dummy` and with keys from `xdotool` only. The dialog from before
that day gave Orca nothing to say in the first three, and only `entry` for the field
without a name. The last row needed a record of the focus and the keys inside the page
beside Orca's log, which shows only what Orca believes:

- After Orca has read a confirmation in browse mode, it puts its cursor on the title,
  and Chromium takes the focus off the button. Orca has just named the button, but
  Enter goes nowhere. In the dialog from before, the button still had the focus at the
  next key in 2 of 24 openings. The dialog now gives it back, and the button had it in
  48 of 48. Reading on with the arrow keys sounds as before, in Firefox too, except that
  Orca reads the empty status line at the end as `status bar` and `blank`.
- After that, Orca often did not say where the focus went when the dialog closed: it
  named the button that had opened it 12 times out of 24. With a wait of 100 ms before
  the focus returns it was 48 out of 48. The wait is only for a dialog in which this
  has happened; otherwise the focus is back after 2 to 23 ms.

In Firefox ESR 153.9 the button keeps the focus when a confirmation opens, and Orca
named the opener 12 times out of 12 with either dialog.

Two traps of such a run: give each container an X display of its own, because on the
host's network two servers with the same number are one, and the keys of both runs
arrive in the same window. And press a few more keys after the last step. Orca's log
is buffered, so its end is lost when Orca is stopped.

The spec was run in Firefox 146.0.1 and WebKit 26.0 as well, both from Playwright 1.58
on Linux. Everything passes in Firefox. In WebKit the last step of the pointer test
cannot: Playwright moves the mouse there without reporting any movement.

Run it in Firefox after a change to where the focus goes. CI has only Chromium, and
Firefox takes the text cursor along when a button is focused. The first version of the
dialog that gave a button its focus back passed in Chromium, and in Firefox nobody
could read it with caret browsing (F7) any more, because every arrow key ended at the
button. One test now makes `focus()` do in Chromium what it does in Firefox.

## Charts and dashboards with a screen reader

The panel-smoke CI job starts the built panel with three synthetic nodes, two of which report every half
second, and checks what it offers to a screen reader:

```sh
python -W error::ResourceWarning frontend/script/panel-a11y.spec.py --panel-binary ./nekomari
```

The spec reads the accessibility tree that Chromium computes, presses real keys and records every text that
enters a live region. It covers the home page as cards and as a table, a node's page, the same charts in the
admin area, and the admin dashboard:

- every page has its landmarks and headings, every control and Tab stop a name, and controls that do different
  things have different names
- a plot is a slider: it says its name and a hint, and after each arrow key the next point. A gap says "No
  data". New reports change nothing until the next key
- a table after each chart has the latest, lowest, highest and average value of the lines that are shown
- a new range or a wrong one, a search, a deletion, a moved chart, a refresh, an opened chart and a new page
  are announced, in this order and with nothing in between. Reports are not
- the focus stays close when a chart, metric or server is removed, and returns when a box is closed

Arguments after the binary go to `unittest`; `-k test_home` runs one part. The tests called `stored` need a
range of 24 hours, which has no data in a new panel for about a minute, so they come last.

The expectations are what Orca was found to read well. The spec does not run a screen reader, so it cannot
tell how one words all this.

### Native chart and dashboard check

Run a panel with a node that reports, open it in a desktop Chromium with Orca running, and use the keyboard:

| Action | Orca says |
|---|---|
| Shift+Tab to the plot of a chart on a node's page | "CPU: CPU, Load Chart", the time and values of a point, and "Read the values with the left and right arrow keys." |
| Right | the next point and no more: "12/30/2026, 08:36:32 PM UTC, CPU 36.43%, Load 0.91" |
| No key for 8 seconds, with a report every half second | nothing |
| Select another range | "Loading", "Charts: 10 Minutes" |
| Space on "Move: CPU", Right, Space | "CPU: position 1 of 5", "CPU: position 2 of 5", "CPU dropped at position 2 of 5" |
| Space on "Delete: CPU" | "Chart CPU: Deleted", and the focus is on "Delete: Memory" |
| Open a node, then another from the list beside its charts | the name of each |
| Select a group on the home page; sort the table by name | "Found 2 server out of 3"; "Node Name. sorted ascending" |
| Space on "I've renewed" on the dashboard | "Renewed. New expiry: …", and the focus is on the heading "Expiring soon" |

Start with the plot in browse mode, which is how Orca arrives on a page. From a combobox it comes in focus
mode, and then the arrow keys reach roles that they otherwise do not. Orca also remembers the role an element
had when it first read the page, so reload after changing one.

On 2026-12-30 this check used Debian 13.8, Chromium 156, Orca 48.1 via AT-SPI2 2.56.2 and Speech Dispatcher's
`sd_dummy` module on an isolated X11 desktop, with key events from `xdotool`. Known-good texts were spoken
before and after each run. It read Orca's log, in English. Nobody listened to it, and no other screen reader
and no touch screen was used.

## Nullable expiry in the embedded Panel

The panel-smoke CI job also runs a loopback-only installed Panel against its
actual embedded admin assets, not a Vite fixture or an external asset proxy:

```sh
python frontend/script/price-expiry.spec.py --panel-binary ./nekomari
```

Playwright and Chromium must already be installed. Optional `--output report.json`
retains a sanitized report and Chinese desktop/mobile screenshots. A temporary
account and one priced node exercise real API null -> renewed -> null expiry
across all five locales, desktop-light and mobile-dark; checks include the label,
accent color, custom tag and absence of page errors. The account, databases and
process are removed on exit. No production credentials or nodes are involved.
Malformed/omitted/blank component inputs and minute-driven renewal boundaries
are separately covered by the focused static and mounted tests.

## Provider sign-in with 2FA in the embedded Panel

The panel-smoke CI job also signs in through a provider with an account that has 2FA:

```sh
python -W error::ResourceWarning frontend/script/oauth-2fa.spec.py --panel-binary ./nekomari
```

The provider is a few lines of HTTP in the spec, on loopback, which vouch for one identity. The
panel, its embedded pages, the cookies and the TOTP codes are real. The spec sends a wrong code
and then the right one, tries to use a finished sign-in again, lets the time run out and uses up
the attempts. It also covers password sign-in, binding and a sign-in without 2FA, and checks that
the audit log has every outcome and the server log no token. `--screenshots DIR` keeps pictures
of the page in five languages at two widths.

It covers neither HTTPS, where `TestOAuthChallengeCookieIsSecureBehindHTTPS` pins the cookie's
`Secure` attribute, nor a real provider.

## Database recovery in the embedded Panel

A working panel answers `/database-recovery` with a redirect, so no check that walks its routes sees the
page. The panel-smoke CI job therefore starts one whose monitoring database cannot be reached:

```sh
python -W error::ResourceWarning frontend/script/database-recovery.spec.py --panel-binary ./nekomari
```

The spec installs a panel, points its stored DSN at a closed port and starts it again. `/`, `/admin`,
`/admin/servers` and `/terminal` all have to lead to the guide, also in a browser that opened the dashboard
before the restart and has kept a copy. The spec makes that document 30 days old first: without a caching
policy a browser uses its copy unasked for a tenth of the document's age, and a tenth of a few seconds would
not show the fault. It signs in with a password and through a provider on loopback, both with 2FA, switches
the language during a save that fails, saves without a session, and enters a DSN that works. It lands on the
normal panel, where the same browser has to get `/admin/servers` itself again. Both views of the page are
opened in five languages at two widths; `--screenshots DIR` keeps pictures of them.

A last start with a table of old monitoring data opens the migration guide, which gets the same addresses
and a sign-in through the provider. `TestGuidesLeadEveryOtherPageToThemselves` in `internal/server` checks
the addresses for every guide and the normal panel without a browser. The caching policy of each admin file
is checked in `web/public/cache_headers_test.go`.

Playwright's `page.route` switches the browser's HTTP cache off, and going to the address that is already
open counts as a reload. A test of what a browser keeps can use neither.

React reports a crashed page as a console error and not as a page error, so a spec that listens only to
`pageerror` does not notice one. This one collects both, and every response from 400 up, and each step
names the ones it expects.

`guide-pages.test.mjs`, part of `npm test`, renders the first frame of this page, the installation and
migration guides and the 2FA page without a browser. A page that renders without end fails there too.

Not covered: MySQL and a PostgreSQL server that answers, since the repair goes back to SQLite, and the
later states of the migration guide.

## Cross-backend recovery (bounded integration)

The `metric recovery (mysql + postgres)` CI job uses disposable MySQL 8.4 and
PostgreSQL 17 services and runs `TestCoarseRecovery*` under the race detector.
This gate is not interchangeable with SQLite: SQLite tolerates surplus bind
arguments, and MySQL `/` does not perform integer division. The fixture recovers
a durable child offset from its parent's boundary and verifies that a sealed
parent is not staged again. No production database or credential is used.

To repeat locally, configure `METRIC_MYSQL_DSN` and `METRIC_POSTGRES_DSN` for
**disposable** databases and run:

```sh
GOTOOLCHAIN=go1.27.3 go test -race -count=1 ./pkg/metric -run '^TestCoarseRecovery' -timeout 3m
```

Unset DSNs skip actual backend subtests locally; that is not backend acceptance.
The hermetic binding-shape test and SQLite access-plan test still run without
external services. The separate CI job supplies both DSNs explicitly.

## Encrypted-backup tooling (Linux, opt-in)

The new backup format is tested with temporary keys/accounts/SQLite data only.
Python 3.10+ uses its standard library; install native `age` / `age-keygen`
(tested with 1.2.1). Missing encryption tools fail instead of skipping.

```bash
python3 -W error::ResourceWarning deploy/encrypted_backup_test.py
```

The suite covers real WAL snapshots/config binding, multi-recipient recovery,
producer exit and signal diagnostics, capacity warnings without leaking child
output, authentication/hash/path/type/size refusals, no overwrite, locks/termination,
safe retention under clock/nonce ordering and remote-Docker refusal before
decryption. They need neither production access nor Docker: Docker contracts
in this harness use stubs. CI's `deploy-scripts` job installs age and runs them.

For a real synthetic restore use a compatible prebuilt Panel and a trusted,
already-installed digest-pinned image containing `/app/nekomari` and `curl`:

```bash
python3 -W error::ResourceWarning deploy/encrypted_backup_drill_test.py \
  --panel-binary /private/tools/nekomari \
  --panel-image 'sha256:<installed-image-id>'
```

This installs a new synthetic Panel, encrypts/receives/verifies its backup,
restores into a network-disabled/no-host-port container, tests a wrong-version
refusal and cleans up owned data/containers. It cannot target an existing panel
URL/account/DB. Local Unix-socket Docker is required; Docker is privileged.
CI's `panel-smoke` job reuses its existing candidate binary to build the scratch
image and performs this drill without a second Go/frontend build. Local/OVH
preexisting-image results are synthetic backward-compatibility evidence, not
current-candidate/platform or production escrow-path acceptance. See
[`ENCRYPTED-BACKUPS.md`](./ENCRYPTED-BACKUPS.md) for the D12 rollout gates.

## Environment-dependent tests

Some upstream tests exercise the real network and therefore depend on the host
they run on. They are **not** hermetic and will fail in restricted environments:

| Test | Requirement | Typical failure |
|---|---|---|
| `TestICMPPing` (agent) | privilege to open raw ICMP sockets (root, or `setcap cap_net_raw+ep`) | `error setting traffic class: ... access permissions` |
| `TestTCPPing` / `TestHTTPPing` (agent) | IPv6 connectivity, reachability of the fixed upstream hosts | `unreachable network`, `http status not ok` |
| `TestIpInfo` (server) | reachability of `ipinfo.io` | timeout, or an error body from a rate limit |
| `TestIpApi` (server) | reachability of `ip-api.com` | same |
| `TestGeojs` (server) | reachability of `geojs.io` | same |

These fail identically on the **unmodified upstream** code (verified against
`komari-agent` at tag `1.5.0`), so a red run here is an environment signal, not
a regression. Run them as root on a host with IPv6:

```bash
sudo env "PATH=$PATH" go test -run 'TestICMPPing|TestTCPPing|TestHTTPPing' ./server/
```

`TestICMPLoopbackCalibration` is an opt-in field comparison:
`(cd agent && NEKOMARI_ICMP_SEPARATE_REFERENCE=1 go test ./server -run '^TestICMPLoopbackCalibration$' -count=1 -v)`.
It requires an available ICMP socket and system `ping`. It compares an Agent
median with a system-ping average from a separate group of packets, so the
result can change with scheduling and cannot establish per-packet accuracy.
It failed once after the timestamp change (1 µs versus 73 µs, exceeding the
50 µs tolerance); that failure is retained in the calibration record. The
same-packet capture comparison described there checks the measurement boundary
more directly but shares the kernel software clock and is not a hardware
reference. Live netem and physical-LAN tests additionally require an isolated
network and independent capture/counters; they are not run by the normal suite.

### Why the three GeoIP ones are skipped in CI, and how they fail

They are not broken — each passes on its own, from a machine that can reach the
provider. What makes them unusable in CI is that they bind the suite to three
third-party quotas, two of them notoriously rate-limited, and the failure arrives
as a red run with no relation to the change under review. Observed directly on
2026-09-26: `go test ./...` on one workstation failed `TestGeojs`, then on the next
run failed `TestIpApi` instead, while each passed **alone** and both passed on
retry. That is a flaky signal, not a failing test, so CI's skip list names all
three:

```bash
go test ./... -count=1 -skip '^TestIpInfo$|^TestIpApi$|^TestGeojs$'
```

The anchors matter and are not decoration: this repository has more than thirty
hermetic `TestIpInfo*` tests (`TestIpInfoLookup*`,
`TestIpInfoIPAPICooldownOn429`, `TestIpInfoReputationFormula`, …) that stub their
upstream with `httptest` and **must keep running**. Only the upstream
`TestIpInfo`, which carries no suffix, is the live one.

`TestMmdb` is deliberately **not** skipped, and since v1.8.32 it no longer touches
the network. It used to download `GeoLite2-Country.mmdb` (8.5 MB) from
`raw.githubusercontent.com` whenever `utils/geoip/data` was empty — which is always
true on CI, because that file is gitignored. The cost was 8.5 MB per run — and, worse, a
third party held an unrelated job's verdict: CI run `51941119013` failed
`build & test (ubuntu-latest)` because that host answered **HTTP 503**, in a test
that had nothing to do with the change under review.

The fixture the paragraph above predicted is now checked in:
`utils/geoip/testdata/GeoLite2-Country.mmdb`, 2232 bytes, a hand-built MaxMind DB
v2.0 file holding four networks — `8.8.8.8/32` and `2001:4860:4860::8888/128` →
US, `114.114.114.114/32` → CN, and `198.51.100.1/32` → ZZ *without* `names.en`,
which is what exercises the ISO-code fallback in `GetGeoInfo`. It cannot be much
smaller: the format spends one binary-search-tree node per address bit, and the
reader walks a hard-coded 96 levels down to reach the IPv4 subtree, so a single
`/32` record already costs a few hundred nodes.

`TestMmdb` serves that file over `httptest`, points `geoip.GeoIpUrl` at the server
and `geoip.GeoIpFilePath` at a `t.TempDir()` path (both restored in `t.Cleanup`), so
the download → size and format validation → atomic replace → reload → lookup chain
still runs end to end, and nothing is written into `utils/geoip/data`.
`TestUpdateDatabaseReplacesTheLiveFileAndReloads` reads the same fixture and now
**fails** if it is missing instead of skipping: it is the only coverage of the write
path, and it had been skipping in CI since the day it was written.

```bash
# the three live ones, deliberately, on a machine that can reach the providers
go test ./utils/geoip/ -count=1 -run '^TestIpInfo$|^TestIpApi$|^TestGeojs$' -v
# TestMmdb needs no provider and runs in the ordinary suite
go test ./utils/geoip/ -count=1 -run '^TestMmdb$|^TestUpdateDatabase' -v
```

### The allocation budget of an agent report

`TestGenerateReportAllocationBudget` (`agent/monitoring`) limits how many allocations one
report may cost. It used to include counting the machine's sockets. Linux reads two totals for
that, but on Windows gopsutil formats the addresses of every open socket, so the result followed
the load of the runner: on 2026-12-30 the same agent measured between 1001 and 1274 against a
limit of 1000, and the rerun of one failed job failed as well. The test now gives the report a
fixed socket count and allows 450 on Linux and Windows. No test limits what counting the sockets
costs on Windows.

## Tests that share state

The tests of a package run in one process, and each one finds what the others have left. It has to pass
alone, twice in a row and in any order, so it removes what it adds:

| Shared by the tests of a package | What a test does about it |
|---|---|
| The panel's database. A process opens it once, and not again after it was closed | Leave it to `TestMain`. A test that sets `flags.DatabaseFile` chooses the database only if it is the first to need one |
| Rows in it | Remove them in `t.Cleanup`, as `createNode` in `web/api/client` and `createPingTasks` in `database/tasks` do |
| An in-memory database with a name. It lasts as long as a connection to it | Close it in `t.Cleanup` |
| What the code keeps in memory, such as the last report of each node, the fan-out plans or the RPC methods | Use `useReportTestStore` in `internal/metricstore`, `useOwnLedger` in `utils` and `Unregister` in `pkg/rpc` |
| What a process settles once, such as where its theme cache is, and work that goes on after the test | Run in a child process, as in `internal/server` and `web/rpc/jsonrpc` |
| The directory of the package | `t.Chdir(t.TempDir())` before anything writes to `./data` |

On 2026-12-30, 49 tests did not pass like that, and now do. They were in `database/clients`,
`database/models`, `database/tasks`, `database/unlock`, `internal/metricstore`, `internal/migrations`,
`internal/plugin`, `internal/server`, `pkg/rpc`, `utils`, `utils/messageSender`, `web/api/client` and
`web/mcp`. CI runs these packages once and in the order of their files, so it would not notice a new
one there. The commands below do.

All tests of `web/rpc/jsonrpc` run in one process and use one in-memory database, which
`TestMain` opens. Whatever a test leaves behind, in a table or in a variable of the package, is
found by the tests that run after it. Until 2026-12-30 four of them failed in some orders or when
repeated: a leftover administrator meant that the last one was not the last, a leftover API key
counted towards the limit in another test, and an undelivered event and the limit of one test
message a minute were still there on the second run.

So a test removes what it adds. `seedClients`, `createStepUpAccount`, `seedRoleUser`,
`resetMaintenanceWindows` and `seedConfig` do that by themselves.

`web/api/admin` works the same way since the same day. Three of its tests failed when repeated,
over accounts and an audit line of the first run, and the first test that needed a database chose
it for all others. `testAccount` creates an account and removes it with its sessions and audit
lines. The limits on wrong passwords cannot be reset from there and outlive a test, so its
accounts have new names, and a test that sends wrong passwords takes an address from `newAddress`.

`web/router` works this way too. Nothing failed there, but most of its tests left sessions and audit
lines behind, and some wrote files into the source tree. Its `testAccount` removes all audit lines
since the test began, because some are about an API key or a visitor, and its `TestMain` moves to a
temporary directory.

A test can also need what an earlier one left. `config.GetAs` saves the default of a setting that is
not in the database yet, so the first login of a process wrote one row more than any later one.
`TestLogoutWithoutASessionWritesNothing` counts what a login and a logout write, and failed when none
of the 22 other tests of `web/api/public` that sign in had run before it. That is one shuffled run in
23, and on 2026-12-30 it failed the checks of a pull request that had touched none of this. A panel
saves all its settings when it starts. `TestMain` in `web/api/public` and `web/router` now does that
as well, and in `database/accounts` it saves the one setting that a login reads.

CI has a check for each kind. The first is the race detector with `-shuffle=on` and `-count=2` or
more. Go shuffles once and repeats that order, so in the second pass every test has run after every
other one, and a leftover that breaks a test does so in every order instead of in some. The output
names the seed, and `-shuffle=<seed>` gives the same order again:

```bash
go test -race ./web/api/admin ./web/router ./web/rpc/jsonrpc -count=2 -shuffle=on
go test -race -count=2 -shuffle=on ./database/clients ./database/models ./database/tasks \
  ./database/unlock ./internal/metricstore ./internal/migrations ./internal/plugin ./internal/server \
  ./pkg/rpc ./utils ./utils/messageSender/... ./web/api/client ./web/mcp
```

The second command has the 13 packages that PR #279 isolated. With the packages built it takes two
minutes on four cores, which is how long `web/api/client` takes: some of its tests start real agents
and wait for them.

A test that needs a leftover is found that way only by chance, however often it is repeated: it has
to come first, and only the first pass starts with nothing. The second check runs each test in a
process of its own, twice. The second pass there also finds leftovers that another test would have
removed, as the export tests of `web/rpc/jsonrpc` do when they empty the table of nodes:

```bash
bash script/go-test-alone.sh ./database/accounts ./database/clients ./database/models ./database/tasks \
  ./database/unlock ./internal/metricstore ./internal/migrations ./internal/plugin ./pkg/rpc ./utils \
  ./utils/messageSender ./web/api/admin ./web/api/public ./web/mcp ./web/router ./web/rpc/jsonrpc
```

`internal/server` and `web/api/client` are not in that list. On four cores all 13 packages of PR #279
took 3 min 8 s this way on 2027-01-01, and the 11 others 32 s: 417 of the 529 tests in a sixth of the
time. All 529 passed. What CI gives up is a test of those two packages that needs a leftover, which
the shuffled run finds only by chance, so run the script on them after a change to what their tests
share.

For one test, `go test ./web/router -run '^TestName$' -count=2` does the same.

## Checking a deployed page in a real browser

Two features so far were "implemented, released, and wrong" in ways no suite caught, so opening
the deployed page is now the last step before claiming one works. It is what found:

- **v0.1.31's status page answering its own 404**, because an installed theme replaces the
  panel's built-in router (roadmap H0).
- **The SLA report's nested fields marshalled as PascalCase**, so every figure arrived as an
  absent key. The fixture could not see it: its JSON was written by hand to match the
  TypeScript types, so the page and the API disagreed while both suites passed.
- **`expected 1` against `observed 163`** on a seven-day window (roadmap H1a).

The scripts are throwaway — they run on OC424 against the live panel, through nginx and the
public hostname — but three things about them are worth keeping.

### Prefer the API key: password login notifies the operator

`POST /api/login` sends the operator a Telegram message when `login_notification` is enabled — **one per
call**. A script that polls therefore looks exactly like someone signing in repeatedly, and the notification
alone cannot tell the two apart. That makes routine automation noisy in a way that trains people to ignore the
alert.

The panel's API key authenticates without going near that endpoint:

```bash
export NEKOMARI_API_KEY='<panel: Settings -> API key>'   # optional; otherwise it is read from the database
```

```python
from nekomari_auth import api_key_header, panel_call

headers = api_key_header()                                # Authorization: Bearer <key>
status, data = panel_call("/api/rpc2", "POST", {...}, headers=headers)
```

!!! warning "`configs.value` is JSON-encoded"
    The stored `api_key` carries its own quotes — 42 bytes for a 40-byte key — and sending that value verbatim
    produces a `401` that reads like a wrong key rather than a quoting mistake. `read_api_key_from_database()`
    unquotes it; anything else reading the `configs` table must do the same.

**A session is still needed to drive the admin UI**, because an API key authenticates requests but does not
create a session. So: API key for API work, and log in in the browser only when the browser is the thing under
test — the section below is still current for that case.

### Log in **in the browser**, do not inject the cookie

A session cookie obtained in Python and added with `context.add_cookies` does **not**
authenticate the page's own requests. The symptom is specific and misleading: the HTML renders
(it needs no session), so the page looks alive, while every `public:*` and `api/*` call comes
back 401 and any list is empty. `NodeListProvider` goes through the RPC2 client, which prefers a
WebSocket, and the handshake fails with `HTTP Authentication failed; no valid credentials
available`.

Log in from the page and let the browser set its own cookie:

```python
page.goto("https://<host>/", wait_until="domcontentloaded")
page.evaluate("""async ([u, p, code]) => {
  const r = await fetch("/api/login", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username: u, password: p, "2fa_code": code }),
    credentials: "same-origin",
  });
  return r.status;
}""", [user, password, totp(secret)])
```

### Assert on the store, not on the page's own report

The bulk check applies one field to one node and then reads the result back through
`admin:getClient`, because the page's own report is what is being checked and cannot also be the
evidence. It additionally verifies that a field the page never mentioned is **unchanged** —
that is what "only switched-on fields are sent" means once it reaches the database — and it
restores the original value in a `finally`, so a failure leaves no trace on the fleet.

### Read the console

Both the 401s and the failed WebSocket upgrade appear only in the console. A check that looks at
the DOM alone reports "the list did not render", which is true and useless; the console says
why.

## Tests added by Nekomari

These are hermetic (no network) unless noted:

| Test | Covers |
|---|---|
| `pkg/netcheck` — `TestDecide` | all 7 verdict branches of the reachability probe |
| `pkg/netcheck` — `TestDecideAdviceHasNoFormatVerbs` | regression for an unescaped `%` that produced `100%!超(MISSING)时` |
| `pkg/netcheck` — `TestRunLoopback` / `TestRunPortInTarget` / `TestRunBadDNS` | end-to-end probe paths (loopback only) |
| `agent/server` — `TestDecideAuto` | all 8 branches of the `auto` protocol decision |
| `agent/server` — `TestIsPermissionErr` | separating "no local ICMP permission" from "target unreachable" |
| `agent/server` — `TestResolveAutoCaches` | resolution cache behaviour |
| `agent/server` — `TestMeasureWithRetriesReportsSuccessAfterRetransmit` / `TestTcpRetransmitSuspected` | a completed TCP handshake is reported with the retry's RTT, not as packet loss |
| `agent/unlock` — `TestProbe*` | Netflix (full / originals-only / blocked / transient), YouTube Premium marker, and region-only services. All transports are faked, so the package is hermetic |
| `internal/server` — `TestClientIPIgnoresForwardedHeaderFromUntrustedPeer` | `X-Forwarded-For` is honoured only from loopback/private peers, not from a public client |
| `agent/server` — `TestProbeAutoProtocolLive` | **opt-in**, real network: `NEKOMARI_LIVE_PROBE=1` (run as root) |
| `internal/metricstore` — `TestWritePingRecordsKeepsProtocolsDistinct` | dual-probe results stay two distinguishable series |
| `internal/metricstore` — `TestWritePingRecordsOmitsEmptyProtocol` | old probes without a protocol keep the historical tag shape |
| `web/api/ipinfo` — `TestIpInfo*` | IP information API: contract shapes for all four endpoints, per-source graceful degradation, stale/negative caching, the ip-api.com rate-limit cooldown, private-IP rejection, IPv6, and classification derivation. All four upstreams are faked with `httptest`, so the package is hermetic |
| `web/router` — `TestIpInfoRoutesRegistered` / `TestIpInfoAdminRefreshRequiresAdmin` | the four `/api/*/ip-info/v1` routes exist and the refresh route stays behind `RequireRole(admin)` |
| `utils` — `TestPingTargetHost` / `TestPingTargetFamily` | target parsing: `1.1.1.1:443`, `[2001:db8::1]:443`, a bare IPv6 literal (whose colons are not a port separator), hostnames, and IPv4-mapped IPv6 classified as IPv4 |
| `utils` — `TestClientCanReachFamily` | address-family classification, including the two cases that must **not** filter: a hostname target, and a node with no addresses recorded yet |
| `utils` — `TestFilterClientsByTargetFamily` | the filter: drops mismatches and deleted nodes, keeps order, passes everything through for a hostname target |

### A check that skips is not a check

`frontend/script/role-tiers.test.mjs` compares the menu's declared tiers against
the server's. It passed for months while covering **twenty of thirty-one** menu
entries, in two ways at once:

- `pageFor()` resolved a menu path through a regex over `routes.ts`. Eleven entries
  did not match — the settings and notification subtrees nest two levels deep,
  `servers` renders `pages/admin` itself, `logs` maps to `log.tsx`, and the ping
  page's tabs are sub-routes of one component — and the loop did `if (!page)
  continue`, so being unresolvable counted as being fine.
- The authoritative method set was parsed from
  `RegisterWithGroupAndMeta("name", rpc.RoleAdmin`. Sixty-one of the hundred and
  twenty-two admin methods are registered through the local `reg(name, handler,
  description)` helper instead, so they were in no set at all — and the classifier
  fell through to `viewer`. An admin-only method read as the weakest tier can never
  make the menu look too weak.

Both are fixed, and both are now loud: every `/admin` menu path must resolve to a
page or the test fails, every method named in `admin.tiers.go` must appear at a
registration site, and the coverage assertion prints what it inspected. The two
failures it then found were real: `/admin/notification/channels` was declared
`operator` while its three methods are admin (the configuration values it reads are
unmasked: an SMTP password, a bot token), and `/admin/dashboard` calls
`getDatabaseSize`, which is only exempt because the call site is guarded by
`canSeeDbSize` — the exemption is listed in `CONDITIONALLY_CALLED` and asserted to
keep its guard, so a rename removes the exemption rather than the guard.

The general rule: a test that cannot resolve its input must fail, not continue. The
`-run` allowlist that silently stopped every later test is the same failure in a
different place.

## Known failures in unprivileged environments

The opt-in `NEKOMARI_ORDINARY_EXEC_E2E=1 go test -race ./web/api/client
-run '^TestOrdinaryAgentExecutableUnknownDoesNotBecomeSLAOutage$' -count=1`
builds an actual Agent and runs it with a disposable Panel in an isolated
Linux network namespace. It needs permission to create that namespace and
uses no production data or external network. Its DNS-failure case verifies
the scheduler, authenticated WebSocket, metrics and SLA chain; it does not
stand in for a production deployment or other local failure types.

The separate opt-in `NEKOMARI_ORDINARY_PERMISSION_E2E=1 go test -race
./web/api/client -run '^TestOrdinaryAgentExecutableICMPPermissionUnknown$'
-count=1` additionally requires root, a writable network-namespace-scoped
`ping_group_range`, and the ability to run the disposable Agent as UID/GID
65534. It restricts ping sockets inside the new namespace, drops supplementary
groups and checks the actual scheduler-to-metric-store/SLA path. It does not
change the host network namespace or prove behavior on other platforms.
The same opt-in also enables `TestOrdinaryAgentExecutableICMPMultiPermissionUnknown`
and `TestOrdinaryAgentExecutableICMPMultiControl`. They configure three attempts:
the unprivileged case checks unknown without latency, loss, attempt, success or
loss-percentage points and without an SLA outage; a permitted loopback control
checks that the actual scheduler and Agent produce three successes and zero
percent loss. The tests do not count individual socket calls in the denied case.

A full `go test ./...` reports two failures on a host where the test process cannot
write its own temporary directory — observed on a systemd service with a confined
`/tmp`. Both are in `pkg/jsruntime`:

```
TestNodeCoreModulesAndECMAScriptBuiltins
TestStorageDirIsConfinedAdditionalRoot
```

They exercise a Node child process that needs to create its own temp directory. The
package is not otherwise touched by this fork. If you see exactly these two and
nothing else, it is the environment rather than the change under test — confirm by
running the same command as root, where both pass. GitHub-hosted runners have a
normal `/tmp`, so CI runs them.

## Running the browser and shell suites on Windows

Two environment problems cost an afternoon on 2026-09-26; both are worth knowing
before concluding a change is broken.

**`npm run build` fails at the very end with `Access is denied`.** The error is
`[vite:esbuild-transpile] remove …\Temp\esbuild-<hex>: Access is denied`, after
`built in`, i.e. every chunk was produced and only esbuild's temp-file cleanup
failed. It reproduces on a pristine `d37bc01`, so it is the host, not the change.
`TMPDIR` does **not** help — Node ignores it on Windows and `os.tmpdir()` keeps
returning `%LOCALAPPDATA%\Temp`. What does help is pointing `TEMP` and `TMP` into a
directory the build can delete from:

```powershell
$env:TEMP = "C:\path\to\workspace\.runtest\tmp"; $env:TMP = $env:TEMP
cd frontend; npm run build
```

**The browsery specs need Playwright's own Chromium.** `python -m playwright
install chromium` fetches it; with only a system Chrome available they cannot
launch. Nothing else about them is environment-specific. When Chromium is present,
the suites run as CI runs them:

```powershell
cd frontend
# every mounted fixture
Get-ChildItem script/*.browser.spec.py | ForEach-Object { python $_.Name }

# the real panel, end to end — needs a server, which CI builds and installs
python script/panel-smoke.spec.py http://127.0.0.1:25774
python script/admin-write-paths.spec.py http://127.0.0.1:25774
```

`panel-smoke.spec.py` reports external failures (its update check reaches
`api.github.com`) as warnings and never fails on them, so a blocked third party
does not read as a regression here either.

The deploy scripts have offline shell tests that are worth running on the
workstation too — they need `bash` (Git Bash is enough) and no host access:

```bash
bash deploy/install-node-agent.test.sh   # the token must not reach the unit
bash deploy/panel-probe.test.sh
```

### MAC-WAN as the standing browser-test host

The browser suites also run on **MAC-WAN**, and it is the better place for a long
run: 4 cores, 8 GB, a real Linux userspace, and no Windows temp-file quirks. It was
set up on 2026-09-26 and the full suite was run there to prove it — 43/43.

What is installed, and what was already there:

| Piece | Where | Note |
|---|---|---|
| Chromium | `~/.cache/ms-playwright/chromium-1243/chrome-linux64/chrome` | already downloaded; `chrome --version` → `Google Chrome for Testing 153.0.8010.12` |
| Python Playwright | `~/.venvs/browsertest` (1.63.0) | **was missing** — the browser was cached but no package could drive it |
| Repo | `~/nekomari-test/frontend` | source only; `npm ci` there installs the 761 packages the specs need |

The revision matched by luck worth knowing about: Playwright 1.63.0 wants chromium
revision **1243**, which is exactly what was already in the cache, so no second
download was needed. If a future Playwright bump asks for a different revision,
`~/.venvs/browsertest/bin/playwright install chromium` fetches it.

To refresh the checkout and run the suite:

```bash
# from the workstation, shipped as a tar of the committed tree
git archive --format=tar -o /tmp/frontend.tar HEAD frontend
scp /tmp/frontend.tar MAC-WAN:/home/macos/frontend.tar
ssh MAC-WAN 'tar -xf ~/frontend.tar -C ~/nekomari-test'

# then on MAC-WAN
cd ~/nekomari-test/frontend
for f in script/*.browser.spec.py; do ~/.venvs/browsertest/bin/python "$f"; done
```

`npm ci` only needs re-running when `package-lock.json` changes.

```bash
# live protocol-resolution check (needs root for real ICMP)
NEKOMARI_LIVE_PROBE=1 sudo -E env "PATH=$PATH" go test -run TestProbeAutoProtocolLive -v ./agent/server/
```
