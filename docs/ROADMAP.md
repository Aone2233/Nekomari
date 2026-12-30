# Roadmap

> **Frozen 2026-09-27. This is history, not status.** Every state table below was true
> when it was written and several are not true now: the "state as of 2026-09-26" table
> names `v0.1.30` as the latest tag and production version, and by 2026-10-13 those were
> `v1.6.10` and `v1.6.9`; sections D1 and D2 describe a fleet that has since changed.
>
> **The live list of what is still open is [`OPEN-WORK.md`](./OPEN-WORK.md)** — since
> 2026-10-13 it is the only document that claims to be current. Read this file for the
> reasoning behind a decision (the audit of what was wrong, the six-feature plan and why
> each acceptance criterion reads the way it does), and read that one to find out what is
> left.
>
> The sections kept their original text deliberately. Rewriting them would destroy the
> record of what was believed at the time — which is the thing that makes the four
> corrections in them (A4, D1, D2, H1a) worth reading.

Consolidated 2026-09-24, after the v0.1.26 rollout; revised 2026-09-26 to
distinguish what is *implemented*, what is *released*, and what is *deployed*, and
again on the same day to add section H, which is where the work now is.

**Read section H first.** Sections A-G are the audit of what was wrong and are
nearly exhausted: the correctness work is closed, the performance items are
measured, and what remains in them is a handful of migrations and one visualization
pass. Section H is the forward plan — the six features being built next, in order,
each with its acceptance criteria and, for each, what would make it wrong.

## State as of 2026-09-26 (after the v0.1.30 rollout) — superseded, see the header

Each row is a separate claim, and each has its own evidence. "Released" means a
tag exists; "deployed" means a host is running it, and the two are never the same
claim.

| Claim | State | Evidence |
|---|---|---|
| Repository `main` | `7ba066b` | `git log` |
| Latest tag | `v0.1.30` → `96f65c2` | `gh release view v0.1.30`; assets for 8 platforms + `SHA256SUMS.txt` |
| CI on the released commit | green before tagging | `ci` run on `96f65c2` completed success; the tag was pushed only after it |
| Production panel | **`v0.1.30`, deployed 2026-09-26** | `/api/version` → `v0.1.30` / `96f65c2`; image `ghcr.io/aone2233/nekomari:v0.1.30`, `healthy`, `RestartCount=0`; backup `/opt/nekomari-backups/pre-v0.1.30-20260926-153310` |
| All ten agents | **`v0.1.30`, deployed 2026-09-26** | every node reports `version=v0.1.30` and `icmp_capability=raw` within one 10-minute info interval |
| Fleet restart traps encountered | four, all in `docs/DEPLOY-OC424.md` | `sh` vs `bash` on Debian, a CRLF-terminated script, a staged file that vanished, an amd64 binary sent to an arm64 host |
| D1 credential path | **done and deployed**, ten of ten | no token on `/proc/<pid>/cmdline` or in `ExecStart` on any node; NOSLA rotated and migrated |
| D2 non-root agents | **two of ten** | MAC-WAN (file capability) and NOSLA (`AmbientCapabilities`); the other eight still run as root |
| Traffic counter-baseline bug | fixed, released, deployed | `fd6508f` + `59aa8f3`; a canary restart on v0.1.30 produced 0.1 MB where v0.1.29 produced 37 GB |
| Polluted traffic samples (2026-06-29 onward) | removed | 4 minute samples + 63 coarser rows; after cleanup NOSLA reports 3.8 GB and MAC Server 0.5 GB, matching both providers' meters |
| `icmp_capability` (E2 phase 1) | visible on every node | badge in the table and the node drawer; `clients.icmp_capability` present |
| i18n for the six new keys | **English fallback** in `ja_JP`, `zh_TW`, `id_ID` | `npm run i18n:sync` needs `OPENAI_API_KEY`, which is not available in this environment |
| Next features | planned in section H below | H1-H6, each with its acceptance criteria |

Two claims that used to be wrong here and are worth not repeating: a version in the
repository is not a deployed version, and a tag is not a rollout. The state table
carried "the other nine nodes not verified" for a day because only one host was
reachable from that session; the 2026-09-26 work made every node reachable from
OC424, so the rows above are read from the panel's own database rather than inferred.

### H0. A themed deployment cannot show a new panel page — found 2026-09-26, blocks H1-H5

The status page was built, tested and deployed, and the production panel returned its
own 404 for it. The cause is the deployment, not the feature:

| Check | Result |
|---|---|
| Entry JS in the panel container | only `/app/data/theme/LuminaPlus/dist/assets/index-Kbf1m-l1.js` |
| Does that bundle contain the new route? | **no** — it is a LuminaPlus build from 2026-09-18 |
| nginx for `/status` | **200**, so the proxy is not the problem |
| What the page renders | the theme bundle's own NotFound route |

**LuminaPlus is an installed third-party theme whose compiled `index.html` and `assets`
replace the panel's built-in UI entirely.** Everything the panel serves at `/` comes from
`data/theme/<name>/dist`, and the built-in frontend is shadowed. A route added to
`frontend/src/routes.ts` therefore exists in the image and in no browser.

This is not new — the repository already worked around the same wall twice, and both
workarounds are injections rather than edits:

- `deploy/theme-unlock-panel/unlock-panel.js` injects a block into the theme's DOM from a
  `<script defer>` tag appended to the theme's `index.html`. Its README states the reason:
  "压缩过的 React bundle 改起来极易出错，而且主题一升级就失效."
- `docs/PERFORMANCE.md` Finding 2 repointed theme settings for the background images.

**What this means for section H.** H1 through H5 are panel features, and on this
deployment a panel feature needs somewhere to live. Three routes, in the order worth
considering:

1. **Somewhere a theme cannot shadow.** The panel still serves its own assets: a request
   for a built-in chunk under `/assets/` answers 200 even with the theme installed. A
   self-contained page served from a path the theme does not claim would work in every
   deployment, themed or not, at the cost of not inheriting the theme's chrome.
2. **An injected script in the theme's DOM**, following `unlock-panel.js`. It has to
   render the whole feature itself — the theme bundle exposes no route registration — so
   it is the same self-contained work as option 1 plus a DOM integration.
3. **Ask the theme to add it.** Not in this repository's control; LuminaPlus is built
   elsewhere and its source is not here.

**Decided 2026-09-26: option 1.** The report is a standalone page at
`/standalone/sla.html`, built by its own Vite config (`vite.standalone.config.ts`) into
its own output directory and folded into `dist/` by
`frontend/script/build-standalone-sla.mjs`. It is one bundle with React inside it, no
chunk imports, its own stylesheet, and no service worker.

It is not an entry in the main Vite build, and that is the part worth remembering: a
shared build splits the page's dependencies into `chunk-*.js` files inside the `/assets/`
namespace the theme owns, where a name collision resolves to the theme's file — and the
theme's `index.html` would begin preloading chunks built for the UI it replaced. Two
builds, two namespaces, no collisions.

The cost, stated where it will be read again: **it does not inherit the theme's chrome or
navigation.** Somewhere in the theme its link has to be added, which is the same
injection the repository already does for other panel features. Until that link exists the
page is reachable by URL only.

**Contract tests now guard this, in two places, because the failure was invisible to every
other kind of test.** The page was unreachable while go tests, node tests and a mounted
browser fixture all passed: nothing asserted that it could be *reached*.

| Where | What it pins |
|---|---|
| `frontend/script/standalone-sla.test.mjs` (5, in `npm test`) | the entry mounts `#root`, does not import the app router, the build config stays isolated, nothing new lives in `/assets/` |
| `web/public/standalone_test.go` (5) | the built page is in the embedded archive, references only `/standalone/`, registers no service worker, and its bundle has React and no chunk imports |

The Go half failed the first time it ran — `frontend/dist` had been rebuilt but
`tools/zstdpack` had not been re-run, so the archive the binary carries did not contain the
page. That is precisely the packaging mistake a source-level test cannot see, and it is
why the contract is split across the two.

**The pattern generalises to H2-H5**, all of which are panel features: a source-level
contract test for the wiring, an artefact-level one for the build output, and a check that
the page is reachable in the deployment that actually runs.

### H1a. Resolved: a task reported `expected_buckets: 1` against 160 observed — **fixed 2026-09-26**

Found by opening the deployed page in a real browser, which is the step that caught the
PascalCase bug an hour earlier and this one too.

**The cause was duplicate bucket timestamps within one task, and it is deterministic.**

A task's series are split by their tags, and the tags have grown over time. One `task_id`
in this fleet carries three generations, over *overlapping* windows:

```
sid=713  {protocol:tcp, task_id:1}                  hourly, 09-20 07:00 .. 09-24 15:00
sid=835  {family:ipv4, protocol:tcp, task_id:1}     hourly, 09-24 15:00 .. 09-27 05:00
sid=540  {task_id:1}                                (older, empty in this window)
```

The report groups by `task_id`, so all three arrive as one task, and because the windows
overlap the same bucket is present once per generation — **327 of 489 adjacent gaps were
zero** when measured on the live store.

`cadence()` takes the *median* of the gaps, so a majority of zeros made it 0, and the
`step <= 0` branch reported `expected 1, observed 163, coverage 100%`. A denominator of
"unknown" was rendered as "one", and 100% hid the gaps coverage exists to expose.

**The fix** is `dedupe()`: samples sharing a timestamp merge before anything measures
them, combining counts and keeping the worst loss — the same rule `unionPresence` already
used across tasks. It runs at the query boundary (`ReadSeriesPerEntity`) so every consumer
downstream sees one entry per bucket, because the cadence, the coverage, the incident
grouping and the presence union all assume that.

**Why it took a live database to find.** Three tests and two hours of theory did not
locate it. What did was a read-only script printing the report's numbers beside the
buckets the store holds for the same series — which showed the three tag generations and
their overlapping windows in one screen. The lesson is in the shape of the evidence, not
the effort: the bug lived in the *relationship between series*, and every unit test built
its own samples, so every unit test was blind to it by construction.

Two things this leaves behind:

- The `observed <= expected` guard added while hunting it **was not the cause** — removing
  it leaves the new tests green — and it is kept only as an invariant that makes a
  self-contradictory pair impossible to render. The code says so.
- `pkg/metric` keeps raw points for ten minutes and flushes coarser rollups on its own
  schedule, so a test cannot seed a week of hourly data synchronously. A test that tried
  is what established that, and it was deleted rather than left failing.

**Verified after the fix:** the live report is self-consistent for every node and task at
24h, 7d, 30d and 90d (observed never exceeds expected), and 7d now reads about 97% with
matching counts.

## H. The next features — planned 2026-09-26

Sections A-G are close to exhausted: the correctness work is closed, the security
items are single migrations, and the performance items have all been measured (B1,
B2, B4) or are not ours to fix (B3). The last four releases — v0.1.27 through
v0.1.30 — were three-quarters bug fixes. This section is what comes next, in the
order it will be built, with the evidence and the acceptance test for each.

**The rule this section keeps:** a feature here has to turn something the panel
*already collects* into something it can *state*. The metrics store holds 90 days at
four resolutions, the notification stack already has per-event senders, grace
periods and channel plugins, and none of it is missing data — what is missing is
answers. Nothing below needs a new data source; two of the six need no agent change
at all.

| # | Feature | Batch | Touches the agent? |
|---|---|---|---|
| H1 | Status page and SLA report | v0.1.31 | no |
| H2 | Bulk operations | v0.1.32 | no |
| H3 | Maintenance windows | v0.1.33 | no |
| H4 | Configuration import/export | v0.1.34 | no |
| H5 | Traffic and cost forecasting | v0.1.35 | no |
| H6 | Panel-triggered agent upgrade | v0.1.36 | **yes — moves the fleet** |

H6 is last on purpose. It is the one that changes the agent, and it is also the one
that makes every later fleet change cheap, so it should be built on top of the
panel-side plumbing the earlier batches establish rather than beside it.

### H1. Status page and SLA report — **closed 2026-09-26, v0.1.31 through v0.1.35**

Shipped in five releases, and four of them were fixes to the first one. The sequence is
worth reading as a unit, because each fix was found by a different kind of check and no
single check would have found all of them:

| Release | What it fixed | Found by |
|---|---|---|
| v0.1.31 | the feature: availability, coverage, percentiles, outages, a public page | — |
| v0.1.32 | nested fields marshalled as PascalCase, so every figure was an absent key | calling the deployed API |
| v0.1.33 | the page was unreachable on a themed deployment (H0), and the packaging step was unrun | opening the deployed page in a browser |
| v0.1.34 | a task's coverage read `expected 1` against 163 observed (H1a) | a read-only script comparing the report to the store |
| v0.1.35 | the latency series was never read, so every task said "no data" | the same deployed-page check as v0.1.33 |

**Final state, verified on production at 24h / 7d / 30d / 90d:** 11 nodes, 45-56 tasks,
zero self-inconsistent figures (observed never exceeds expected), latency present for every
task, and the page renders with figures through nginx.

Three lessons the section keeps rather than tidies away:

- **"Implemented", "released" and "visible" are three claims.** v0.1.31 satisfied the first
  two and failed the third, and every suite was green, because nothing asserted that the
  page could be *reached*. That is what H0's contract tests now cover, from the source and
  from the artefact.
- **Some bugs live between series, where unit tests are blind by construction.** H1a needed
  a script printing the report beside the store; three tests and two hours of theory had not
  found it.
- **A field that is always empty is indistinguishable from a measurement of nothing.**
  v0.1.35's latency bug would have shipped as "no latency on this fleet" and looked like an
  answer.

**Original entry follows, for the record.**


**Evidence.** The metrics store keeps every node's history for 90 days at four
resolutions, and `ping.*` series carry loss and latency per task. Nothing computes an
availability figure from any of it. Asked "how long was NOSLA down this month?", the
answer today is to open a chart and read it by eye — and the peak/loss readings the
2026-09-26 traffic work had to clean up show how badly an aggregate can mislead when
nobody has stated what it means.

**Scope.** A public page (guest-readable, like the existing public dashboard) plus an
RPC that computes, per node and per ping task, over a chosen window (24 h / 7 d / 30 d
/ 90 d):

- **availability** as a percentage, from the node's own online/offline history and
  from task loss, with the two reported separately — a node can be up while a *target*
  is unreachable, and conflating them is the same misreading E2 exists to remove
- **latency percentiles** p50 / p95 / p99, not a mean, because a mean hides the tail
  that users actually feel
- **incident list**: contiguous intervals where the node was offline or a task was
  failing, each with a start, an end, a duration, and which of the two it was
- **a shareable URL** that encodes the window and the entity, so a report can be sent
  to someone without an account

**Why the computation is the deliverable and not the chart.** The three numbers above
each have a definition that can be wrong in a way nobody notices — "availability"
over a window with no data at all, a gap in the series treated as downtime, a single
one-minute blip counted as an incident. Each definition is a decision, and each gets a
test that fails if the definition changes silently.

**Acceptance.**
- A window with **no data** reports "no data", never 0 % and never 100 %.
- A gap in the series is not downtime; only a *reported* offline or a *recorded*
  failure counts, and the report names which.
- The incident list reconstructs a synthetic outage of known length to within one
  bucket of the source resolution.
- Percentiles come from the stored values, and a window spanning resolutions does not
  mix a 1-minute p95 with an hourly one.
- Guest-readable: the page and its RPC work without a session, and a hidden node stays
  hidden (the same `clientHistoryReadable` rule the history endpoints use).
- Fixtures: a mounted browser spec for the page (loading / no data / one incident /
  hidden node), and Go tests for each definition above.

### H2. Bulk operations — **closed 2026-09-26, v0.1.36**

Shipped in one release, with the H1 lessons applied: the page was built as a standalone entry
from the start, the contract was tested from both ends before the release, and the deployed page
was opened in a browser as the last step.

**Final state, verified on production:** the page at `/standalone/bulk/bulk.html` rendered 11
node rows, applied one field to one node, the store showed the new value, and **a field the page
never mentioned was unchanged** — the property the whole design is built around, checked against
the database rather than against the page's own report. The check restored the original value.

Three things the acceptance criteria forced, and each is asserted somewhere:

- **only switched-on fields are sent** — asserted on the payload the page produced
  (`bulk-fields.test.mjs` and `bulk-edit.browser.spec.py`), because it is invisible in a
  rendered page and one typo would set a fleet's group to the empty string
- **a partial failure is reported per node, with the applier's own reason** — asserted in
  `internal/bulk` (a fake applier that fails one uuid), in `admin.bulk_test.go` (a real database,
  proving a value the single-node path refuses is refused in bulk too), and in the fixture
- **the selection survives a poll** — asserted by replacing the node list mid-test and checking
  that the same *nodes* stay selected rather than the same row positions

The build gained a shared factory (`vite.standalone.shared.ts`, four lines per page) because the
output directory, `inlineDynamicImports`, `copyPublicDir: false` and the `@` alias were four
things to forget per page.

**Original entry follows, for the record.**


**Evidence.** Ten nodes, each configured by opening a dialog, editing, and saving.
Changing a group, a billing cycle, a notification policy or a weight across the fleet
is that many round trips, and it is the kind of edit where one node silently keeps the
old value.

**Scope.** Multi-select on the node table, then apply one change to the selection:
group / tags / billing cycle and price / notification policy / weight / hidden flag.
Plus "copy this node's settings to…". Every field the edit dialog can write, the bulk
path can write, through the same `admin:editClient` handler rather than a second
implementation of the rules.

**Acceptance.**
- A partial failure is reported **per node** and leaves the successful ones applied —
  no all-or-nothing rollback, and no silent skip.
- The selection survives a poll refresh (the table re-renders every 5 s).
- Bulk writes go through the existing per-node validation, proved by a test that a
  value refused for one node is refused in a bulk apply too.
- Fixtures: selection across a poll, a partial failure, and "copy settings" with a
  field the target legitimately rejects.

### H3. Maintenance windows — **closed 2026-09-26, v0.1.37**

One release, and the deployed page was checked in a browser as the last step — which is now the
pattern.

**Final state, verified on production:** the page rendered, the form created a fleet-wide window,
the store held it with `open=True`, `remaining=1768s`, and the active list named it. The check
deleted what it created.

Four decisions the acceptance criteria forced, each stated in code and tested:

- **The alert is deferred, not dropped.** A node offline inside a window and still offline when it
  closes is reported then; a node that came back is not. The sweeper requires the window closed, the
  deferral not stale (30 minutes), **and the node still offline under the same connection** — that
  last one is what a naive implementation omits, and omitting it delivers every suppressed alert
  late as a false alarm.
- **Half-open windows** (`start <= now < end`), so two back-to-back windows neither overlap for an
  instant nor leave a gap.
- **The soonest-ending matching window is reported**, so "when do my alerts come back" does not
  depend on storage order.
- **An empty client list means every node**, not none, and the page says which per row — "every
  node" and "these three" are different claims and the fleet-wide one is easy to create by accident.

Suppression is scoped to notification and never to collection, which is stated in the package
comment: a gap in the charts after a window would be a lie about what happened.

One test of my own failed loudly and is recorded in it: `clearDeferred` registered itself as its own
`t.Cleanup`, so the binary ran for the full ten-minute timeout with a stack of identical frames.

**Original entry follows, for the record.**


**Evidence.** Every planned restart during the 2026-09-26 work was indistinguishable
from an outage to the notifier. The offline sender already has a grace period and
per-client state (`utils/notifier/offline.go`), so the machinery for "do not shout
about this" exists — it just has no way to be told *in advance*.

**Scope.** A window, scoped to nodes or to a whole fleet, with a start, an end and a
reason. While a node is inside a window: offline and ping notifications are suppressed
for it, the panel marks the node as "in maintenance" rather than "down", and the
suppression is recorded so a report can show why an alert did not fire. Suppression is
scoped to notification, never to collection — the metrics keep recording, because the
whole point of a maintenance window is that the node is doing something real.

**Acceptance.**
- A window that has not started, or has ended, changes nothing.
- Inside a window, no offline/ping notification is sent **and** the reason is
  retrievable afterwards; the senders' existing grace-period tests keep passing.
- A node that goes offline inside a window and stays offline past its end is notified
  once the window closes — the "silenced, then forgotten" failure.
- The status page distinguishes "maintenance" from "down".
- Fixtures: a notification suppressed inside the window and delivered after it, plus a
  Go test for the boundary (a window ending mid-outage).

### H4. Configuration import/export — **closed 2026-09-26, v0.1.38**

**Final state, verified on production:** 11 real agent tokens were read out of the database and the
export was asserted against their *values*, not their field names — none appeared, and the token
field is not named at all. The panel's own export re-planned as `creates=0, unchanged=60`, and the
page's Import button was confirmed locked until a check had been shown.

Three things the acceptance criteria forced, each asserted somewhere:

- **No credential in the default export.** The exported fields are hand-written lists, so a new
  column is invisible until someone names it — the failure direction that does not leak. Settings
  keys are matched by *suffix* (`password`, `secret`, `token`, …), because settings keys are
  free-form and a list would be a list to forget. There are already five credential incidents in
  docs/SECRETS.md, and a config file is a new place for a sixth.
- **The dry run's report equals the import's.** Both call the same planner, which makes that
  structural rather than two code paths kept in step. A second import reports what it found
  unchanged rather than reporting nothing, because "nothing to do" should be visible.
- **An import never deletes.** A record the panel has and the document omits is counted, listed and
  left alone: absence in a snapshot is not intent, and a node added since the export would otherwise
  vanish on re-import. A newer schema is refused rather than partly applied; so is a document with no
  version at all, since an unknown shape is not "version 1".

The page locks Import until a check has been shown **for the document currently in the box**, and
editing the document withdraws the check — a plan for a different document is worse than no plan,
because it looks like one.

**Original entry follows, for the record.**

**Evidence.** The only backup path is a whole-database migration
(`/admin/database-migration`). That moves a database; it does not answer "give me this
fleet's node and task configuration as a file I can read, diff and re-apply", which is
what is wanted when rebuilding a panel or reproducing a setup.

**Scope.** Export nodes, ping tasks, notification policies and settings as one JSON
document, with a versioned schema; import with a **dry run first** that reports what
would be created, changed and removed. Secrets (tokens, notification credentials, the
2FA secret, SMTP passwords) are excluded by default and, when included, require an
explicit flag and produce a file that says so in its own header — the panel has enough
credential incidents in `docs/SECRETS.md` without adding a config file to the list.

**Acceptance.**
- Round trip: export, import into an empty instance, and the resulting configuration
  equals the source for every field the schema claims to carry (asserted, not eyeballed).
- Import is idempotent: applying the same document twice changes nothing the second
  time and says so.
- The dry run's report matches what the real import does, on the same input.
- A document from a future schema version is refused with a readable message rather
  than partially applied.
- No secret appears in the default export — asserted by a test that greps the output
  for the known credential fields.

### H5. Traffic and cost forecasting — **v0.1.35**

**Evidence.** The 2026-09-26 traffic work established what the `traffic.*` series
actually mean (per-bucket byte deltas, month-to-date totals in the ledger) and cleaned
out three months of impossible samples. `netstatic`'s own `--month-rotate` defines the
billing window. Nothing projects forward, so hitting a plan limit is discovered by
hitting it — which for a NAT'd node means the provider suspends it.

**Scope.** Per node, from the current cycle's traffic and the elapsed fraction of it:
the projected end-of-cycle total, the day the plan limit would be reached, and the
projection's own uncertainty. A warning through the existing notifier before the limit,
at a configurable threshold. The forecast states its method and refuses to project from
too little data rather than extrapolating two points into a confident number.

**Acceptance.**
- A cycle with under a day of data reports "not enough data", not a projection.
- A node with a flat rate projects within a stated tolerance of a synthetic known total.
- The limit-crossing date is reported with the basis (rate, window, samples used).
- The threshold warning fires once per cycle per node, not once per scan.
- A node with no plan limit set is not forecast at all, rather than forecast against
  infinity.
- Go tests for each case; a fixture for the panel's presentation of the forecast.

### H6. Panel-triggered agent upgrade — **v0.1.36 — moves the fleet**

**Evidence.** This is the batch that pays for the other five. Deploying v0.1.28, .29
and .30 by hand took two sessions and produced four distinct operational traps
(`sh` vs `bash` on Debian, a CRLF-terminated script, a staged file that had vanished, an
amd64 binary sent to an arm64 host), each documented in `docs/DEPLOY-OC424.md`. PZYC
cannot reach the release assets at all, so for that node the hand-carry is not a
preference — it is the only route.

**Scope.** The panel offers a version to a node over the connection the node already
holds; the agent fetches the binary from the panel (not GitHub), verifies its checksum,
installs it keeping the current binary as a rollback, restarts, and reports the result.
Staged: one canary node first, each node's outcome recorded, and an automatic rollback
if the new binary fails to report within a timeout. Refuses to send a binary whose
architecture does not match the node's report, which is the trap above made impossible
rather than documented.

**Acceptance.**
- The architecture check refuses a mismatched binary **before** anything is transferred.
- A canary rollout upgrades one node, verifies it reports, and only then offers the
  rest.
- A binary that fails to start is rolled back automatically and the node reports the
  old version again; the operator sees which node and why.
- The transfer is resumable or restartable: a dropped connection does not leave a
  half-written binary where the agent can execute it (write to a temp path, verify,
  then rename — the property the manual rollouts had to do by hand).
- An agent too old to understand the command is left alone and reported as such,
  never upgraded forcibly.
- Proven on a real node before the fleet: the canary is the acceptance test, and its
  transcript goes into `docs/DEPLOY-OC424.md`.

### What is deliberately not in this section

- **A second notification channel implementation.** `utils/messageSender/` already has
  Bark, mail and a JavaScript escape hatch, and plugins cover the rest; H3 and H5 add
  events, not channels.
- **A new time-series store.** The four-resolution store is adequate for all six
  features, and B5 found no evidence of a problem that would justify replacing it.
- **Anything requiring the agent for H1-H5.** They are panel work, so they ship by
  restarting one container rather than moving ten nodes.

## A. Correctness and coverage

### A1. Split `frontend/src/pages/admin/index.tsx`, with a fixture first — **closed 2026-09-26**

It was 2 962 lines, larger than the next two files combined, and the structural
review called it "the single worst compound-risk item". Both halves of the
ordering the review asked for are now done: the mounted regression first
(`5453503`), then the split held by it (`d2d2269`, `e442e23`).

`index.tsx` is **88 lines** and holds only what the page owns — the provider, the
5 s poll, the search filter, the weight sort, the selection, and the choice
between the empty-state guide and the table. What left:

| Module | Lines | Was |
|---|---:|---|
| `nodeTable/GenerateCommandButton.tsx` | 882 | the install-command dialog |
| `autoDiscovery/AutoDiscoverySection.tsx` | 911 | the "add node" dialog's body |
| `nodeTable/NodeDialogs.tsx` | 718 | `DetailView`, `DeleteButton`, `EditButton`, `BillingButton` |
| `nodeTable/NodeTable.tsx` | 343 | `NodeTable` and `SortableRow` |
| `autoDiscovery/Header.tsx` | 101 | the title bar |
| `autoDiscovery/EmptyNodesGuide.tsx` | 37 | the first-run hint |
| `nodeTable/NodeActions.tsx` | 40 | the per-row action strip |
| `nodeTable/mutationResult.ts` | 36 | the write-envelope check, previously duplicated by convention across four components |
| `nodeTable/useIsSnapshotBackend.ts` | 37 | the snapshot-build hook, moved out of `NodeTable.tsx` because a file exporting both a hook and a component breaks fast refresh |

Two dead copies of `EditButton` and `BillingButton` were also removed: the second
commit found them still defined in the page after their live versions had moved,
unused but identical. That is the duplication A1 existed to remove.

The fixture mounts `Layout`, so it covers the poll, the filter, the sort and the
selection across the whole page rather than one component, and it passed
unchanged through both commits. Verified: `npx tsc -b` clean, `npm run lint`
clean, `npm test` 71/71, all twelve mounted browser specs 43/43, `npm run build`
clean, `panel-smoke.spec.py` over 36 real routes with no same-origin console error
or failed request, `admin-write-paths.spec.py` 2/2 with persistence.

Not done here, and worth knowing before calling the area finished: the new
`autoDiscovery/` modules have no fixture of their own. The page-level fixture
mounts them, and the panel smoke renders them, but the auto-discovery key
round-trip is still covered only by the server-backed write-path spec.

**Closed 2026-09-26: `autoDiscovery/` has its own fixture, and it found a bug.**
`script/admin-autodiscovery.browser.{html,tsx,spec.py}` mounts
`AutoDiscoverySection` directly — the page-level fixture only ever reaches its
*disabled* branch, because the "add node" dialog has to be open and the settings
have to carry a key before the rest renders. Nine cases: the loading placeholder,
the disabled branch and its link target, the enabled command (Linux, Windows,
macOS, Docker), the script-domain override, the install options, the snapshot
build pinning `--version`, copy-to-clipboard, and settings arriving after mount
flipping the section from disabled to enabled.

Writing it immediately found a real defect: **the "go to general settings" button
did not navigate.** `AutoDiscoverySection` imported `Link` from `lucide-react`
(the icon) and used it as the router link, so the disabled branch rendered an
`<svg to="/admin/settings/general">` wrapped around the button. The import now
comes from `react-router-dom`, and the fixture asserts the anchor's href — which
is the assertion that would have caught it, since it is visible, styled correctly,
and inert.

Two fixture-level traps worth recording, because both look like product bugs:
`RPC2Client.call` prefers the WebSocket when connected, so the fixture must stub
`WebSocket` to fail in order for `common:getVersion` to reach the HTTP stub; and
the wrapper has to use `BrowserRouter` (as `main.tsx` does), because under
`MemoryRouter` the section's `<Link>` did not render as an anchor at all.


### A2. Accessibility and integration the fixtures cannot prove

Two things are still asserted only by construction:

- **Chart keyboard and announced status.** `chart-a11y.spec.py` covers keyboard
  entry, but nobody has driven a screen reader against live dashboard data. The
  Recharts 3 upgrade also flipped `accessibilityLayer` on by default for two
  dashboard charts, which changed what is announced.
- **OAuth admission against a real provider.** Production OAuth is disabled, so
  every provider path is tested against a fake. `docs/OAUTH-INTEGRATION.md`
  records exactly which claims are test-verified and which need a real provider;
  a controlled instance with a real GitHub (and one QQ aggregator) app is the
  only way to close them.

Acceptance: a recorded screen-reader pass over the node-detail load chart and the
dashboard, and one real end-to-end login per provider family on a throwaway
instance.

### A3. Make the authentication suite repeatable in-process — **closed 2026-09-26**

`-count=10` runs of the auth tests used to fail on the later iterations because
the rate limiter and database fixtures were shared. The limiter and fixtures are
now isolated per test, and CI runs the suite that way
(`.github/workflows/ci.yml`, "Race-check authentication"):
`go test -race ./database/accounts ./web/api/public -count=10 -shuffle=on`.

Checked locally on 2026-09-26 (windows/amd64, go1.27.1, `-race` omitted on
Windows as CI omits it there):

```
go test ./database/accounts ./web/api/public -count=10 -shuffle=on
ok  github.com/Aone2233/nekomari/database/accounts  2.103s
ok  github.com/Aone2233/nekomari/web/api/public    1.386s
```

`-shuffle=on` makes the run order vary, so a pass is no longer evidence about
one lucky ordering.

### A4. React Compiler rules — **adopted 2026-12-30**

`eslint.config.js` now names all 14 compiler rules of the recommended set, so
`npm run lint` fails on them. The triage this section asked for:

- `src/` had nothing left: 0 findings and no suppressed ones.
- `script/`, which the audit had never looked at, had three, all `immutability` in
  `number-picker.browser.tsx`: the fixture wrote to `window` while rendering. It does so in
  an effect now. Nothing is suppressed.

This covers the lint rules only. The compiler itself is not in the build, and nothing here
proposes that. What the rules cannot see is in [`TESTING.md`](./TESTING.md).

The state before, **as corrected 2026-10-13**:

`react-hooks` v7 folds 14 compiler rules into `recommended`; `eslint.config.js` names
the two classic rules explicitly so the upgrade did not silently adopt them.

Two claims in the paragraph that used to stand here were wrong, and both in the
direction that hid a failing gate:

- it said the audit "raises 133 findings". Measured on 2026-10-13 it raised **1**
  (`react-hooks/set-state-in-effect` in `frontend/src/pages/sla/index.tsx`); the other
  132 had been cleared by the compiler migration in the meantime.
- it said the audit "is in CI and currently reports 0". It was in **no** workflow, and
  it was **failing** (`exit 1`). `npm run lint` cannot see this: `eslint.config.js`
  enables only 8 react-hooks rules, so the two checks disagree by construction.

Fixed 2026-10-13: the `setState`-in-effect shape in `pages/sla/index.tsx` was replaced
with the promise-callback form (which also cancels a stale response), and
`npm run audit:compiler` is now a step in `ci.yml`'s `build & test` job — removing it
turns CI red. `docs/TESTING.md` had this right all along; this section was the wrong one.

Acceptance for adoption stays: triage the remaining findings into real / cosmetic, fix
the real ones, suppress the rest per-rule with a reason. Not before.

## B. Performance — measure, then change

The rule this project has adopted, after the upload-lock proposal was correctly
deferred: **instrument first, change second.** Each item below says what to
measure before touching anything.

### B1. What the service worker precaches (the biggest first-visit cost) — **measured 2026-09-26**

Measured: a first visit transfers **1.9 MB gzipped across 540 files**, because
every route chunk is precached rather than just the shell. The editor (3.09 MB
raw) is already excluded and the stylesheet is 96 KB gzipped, so neither is the
lever.

Next: measure the first visit's actual transfer and cache contents on a fresh
profile, then decide which route chunks belong in the precache. Acceptance: a
first-visit figure and a stated policy per route group, not a guess.

**Re-measured 2026-09-26, against production, on a cold profile** (script:
`frontend/script/_b1_panel.py`, three runs, one fresh browser context each):

| | Transfer | Detail |
|---|---:|---|
| First visit | **480 KiB** | deterministic across three runs |
| Repeat visit | 2 KiB | nothing left to fetch |
| Offline navigation | works | app mounts from the precached shell; only `/api/*` fails |

Split of that 480 KiB: **JS 226 KiB** across 9 requests, **images 218 KiB** across
2, **CSS 32 KiB** across 2, HTML 3 KiB. The precache holds **448 entries**.

Three things this measurement changes about the entry:

1. **"1.9 MB gzipped across 540 files" is the precache's contents, not a visit.**
   The two differ by a factor of four, and this entry had been quoting the larger
   one as a first-visit cost. The real visit is 480 KiB.
2. **The precache policy is not the lever, and neither is the stylesheet.** CSS is
   32 KiB compressed, and the largest single asset is
   `bg-desktop-light.v2.jpeg` at 170 KiB — **already optimised**, from 1.13 MB, in
   `docs/PERFORMANCE.md` Finding 2. Both numbers agree with that file, which is
   reassuring rather than new: it means the 2026-09-21 work is still in effect, and
   this re-measurement is a check on it as much as on the precache.
3. **Caching an offline shell already works.** The precache contains no HTML entry
   (`navigateFallback: null` is deliberate), yet an offline navigation still mounts
   the app: the served shell is cached by the *runtime* path, and the app then fails
   only on `/api/*`. So "offline capability" is not a reason to put route chunks in
   the precache.

**Policy, per route group, as the acceptance asked:** keep precaching the shell's
own chunks and drop nothing. There is no evidence that the precache costs a visitor
anything — a first visit fetches what it renders and the precache fills after
`load` — and the two levers this entry named (route chunks, the stylesheet) measure
as 448 stored entries and 32 KiB respectively. The one thing worth acting on this
entry surfaced was the deployment gap below, which is configuration rather than
precache policy.

**A gap in the deployment, restated with a number.** `docs/PERFORMANCE.md` already
records that the origin's `gzip_types` is commented out and that Cloudflare is what
compresses text assets; this measurement puts a size on the consequence. The same
first visit **without Cloudflare or nginx compression is 1669 KiB** — `index-*.css`
at 763 KiB and `entry-index-*.js` at 756 KiB, the same files production serves as
31 KiB and 58 KiB. So JS and CSS are compressed only as long as Cloudflare is in
front, and a self-hosted deployment can therefore pay 3.5x what this instance pays.
Uncommenting `gzip_types`, or letting the Go server compress text assets, closes it.

Local (no nginx, no Cloudflare) for comparison: **1669 KiB / 52 requests**, of
which `index-*.css` 763 KiB and `entry-index-*.js` 756 KiB — the same files
production serves as 31 KiB and 58 KiB.

### B2. Upload scan duration and reservation-lock contention — **answered from production 2026-09-26**

v0.1.20 added the instrumentation: refusals and hold durations per operation,
exposed through `Store.Stats()` and logged hourly **only when caller work
happened**. The reason it was not acted on is the measurement: production had
served **zero** archive uploads across every retained nginx log, so there was
nothing to size. That is still true.

Next: exercise concurrent admin uploads against a throwaway instance and read the
counters. Only then decide whether the single store lock needs splitting.

**Read from production instead of staging the exercise, and it answers the
question.** `admin:getUploadStats` on the live panel:

```json
{"sessions": 0, "reserved_bytes": 0, "reclaimed_files": 0,
 "last_scan_duration_ns": 110440,
 "contention": {"busy": {}, "hold": {"cleanup": {"count": 3, "total": 251280, "max": 112800}}}}
```

Two figures matter. **`busy: {}`** — the store lock has never refused a caller.
And the only holder is the **cleanup pass**: three holds totalling 251 µs, longest
113 µs. A reservation scan measures 110 µs.

So the exercise would have measured an idle system, and the conclusion the entry
was waiting for is available without it: **there is no contention to split.** A
lock held for ~0.1 ms by a background pass, never refusing anyone, is not a
bottleneck. Revisit only if `busy` becomes non-empty, which is exactly what the
counter exists to tell us.

### B3. The edge path — the largest real latency factor

Measured, repeatedly: the origin answers in **0.002 s**, while the same request
through Cloudflare ranges **0.17 s to 26.9 s** depending on which POP serves it.
US-East POPs (IAD, EWR, MIA, ATL) sit at 3-17 s for this origin; Asian and
European POPs sit at 0.2-1.5 s. Two ~20 s outliers predate the probe fix, so
this is not a regression from it.

This is not application performance, and no amount of frontend work moves it. The
open questions are whether the origin's own network path to those POPs can
improve, and whether `PUBLIC_MAX` (default 3.0 s) is the right alert threshold
given the spread. The probe now records the distinction, which is what makes the
question answerable.

Not re-measured in this pass, and deliberately: the figures above are POP-specific
and time-window-specific, and `docs/PERFORMANCE.md` already documents the method
(`deploy/panel-probe.sh`, one line per run, every ten minutes) plus the 2026-09-21
reading. Re-deriving them from a single client would produce a number about that
client's route rather than about the edge. What this pass did confirm is that the
probe's own health gate is sound, since every figure quoted above came from a
sample that had to pass a status and envelope check.

### B4. Agent sampling interval versus traffic — **the entry had the wrong quantity**

Measured across the fleet: `-i 5` costs **4-7 MB/day per node** (roughly
125-220 MB/month), and it is the single biggest lever on that figure. The default
is 3 s, and the fleet was set to 5 s. Raising it trades chart resolution for
bandwidth; with ten nodes the absolute numbers are small, so this is a dial to
note rather than turn.

**Confirmed 2026-09-26: every node runs `-i 5`** (checked on all six reachable
ones). The 4-7 MB/day figure stands and is unchanged — but it is worth being
precise about what measures it, because the panel's own traffic figures measure
something else entirely.

- **The agent's own bandwidth** is what `docs/AGENT-FOOTPRINT.md` measured, from
  the agent's socket byte counters: 8.6-15.4 KB per 180 s outbound = **4.1-7.4
  MB/day**, inbound about a tenth of that. That is the number this entry is about,
  and it is the right one for "what does the interval cost".
- **`traffic.up` / `traffic.down` in the metric store are not that.** They are
  `agent/monitoring/netstatic`, which reads **per-interface kernel counters** — the
  whole host's traffic, every process included — and the panel divides them by the
  plan limit to show a quota. MAC Server's month-to-date figure is 8.6 GB down and
  7.9 GB up, ~305 MB/day, against the agent's own 4-7 MB/day. Both are correct;
  they answer different questions.

Mixing the two would have read as "the agent costs 300 MB/day" and made raising the
interval look urgent. It is not: `--month-rotate` exists precisely because these are
host totals, and the entry's own conclusion — a dial to note rather than turn —
survives the check.

### B5. SQLite connection pool

Deferred by two reviews for the same reason: no evidence of pool waits, and a
guest API latency sample is not evidence. Revisit only with `Store.Stats()`-style
pool-wait counters showing a queue.

Still no evidence, and the same production read that closed B2 bears on it: with
zero upload sessions and a store lock that has never refused a caller, there is no
queue to measure. No pool-wait counter exists, and adding one would be the way to
reopen this — not a latency sample. Unchanged.

## C. Visualization

### C1. Ping latency has one-millisecond resolution, so intra-city paths read 0

The agent reports `stats.AvgRtt.Milliseconds()` — an integer. Two hosts in the
same city therefore flatline at `0.0`, which is what the new JPKD2 → NOSLA relay
task shows (0 ms) against CLISP → MegaBox (1-2 ms). Sub-millisecond numbers are
all rendered as zero, so the chart cannot distinguish "0.2 ms" from "0.9 ms" and
a regression inside that band is invisible.

Next: carry microsecond precision (or a float millisecond) through the ping
result and the metric store, and check that existing charts still scale. Note the
compatibility constraint that made the family work safe: the store's series
identity is its tags, so this is a value-precision change, not a tag change.

### C2. The address-family split is now live — check how it reads

As of v0.1.26 a mixed-family task renders as two series tagged `family:ipv4` and
`family:ipv6`. 39 of 122 `ping.loss` series carry a family tag. Nobody has looked
at the result on a real chart yet: whether the labels are legible, whether the
legend distinguishes them, and whether the statistics table is clear.

Next: open a mixed task in the dashboard and evaluate. Acceptance: a reader can
tell the two paths apart without knowing the tag format.

### C3. Long-window charts and the "last 1 day" panel

The Recharts 3 verification rendered the instance LoadChart, the dashboard traffic
AreaChart and MiniPingChart with real data, but **`MiniMetricChart` ("最近 1 天")
was never rendered with data** — it needed no change (single default-id axis) and
shares the code path, but it is unverified. Worth one pass, together with dark
theme, since the migration touched every chart's wrapper.

## D. Security and deployment hardening

### D1. The agent token is visible in `ps` — **fixed in the repository 2026-09-26, fleet not migrated**

The repository no longer puts the token on a command line:

- The agent reads `--token-file` (or `AGENT_TOKEN_FILE`, or an `AGENT_TOKEN=` line
  in a systemd `EnvironmentFile`), and refuses a credential file that group or
  other can read. `-t` still works, because the panel hands it out and existing
  units carry it, but the agent logs a warning at startup naming the exposure and
  the fix. Precedence: `-t`/`AGENT_TOKEN`, then `--token-file`, then
  `AGENT_ENV_FILE`, then the `token` field of `--config`.
- `deploy/install-node-agent.sh` moves `-t <token>` into
  `<install-dir>/.agent-credentials` (0600) and passes `--token-file`, so the unit
  it writes has no token in `ExecStart`. `deploy/install-node-agent.ps1` does the
  same for a scheduled task, with an ACL limited to SYSTEM and Administrators.
- `deploy/install-node-agent.test.sh` runs the real installer offline and asserts
  the token never reaches the unit, for every spelling of the argument. In CI as
  the `deploy-scripts` job.

What is **not** done: **one node**, NOSLA, still passes `-t <token>`. The other
nine are migrated — OC424, MAC-WAN and JPKD2 with their tokens rotated because
they had been read out during this work, and the five systemd nodes (AKKO06,
megabox, HK04, HNJP01, CLISP) moved without rotation on purpose, so a failed
migration could not also cost the node its identity. NOSLA has no SSH route from
OC424 or from the workstation, so it needs one before it can be migrated; it is
healthy and reporting in the meantime. The records, the rollback for each shape,
and the two traps are in `docs/DEPLOY-OC424.md`.

Acceptance: `ps aux | grep komari-agent` on a node shows no token, and the
installer's generated one-liner is updated to match — **met on nine of ten nodes**,
open for NOSLA.

> **Corrected 2026-10-01, and the paragraph above was wrong on both counts.**
> `DEPLOY-OC424.md` (the "What the fleet looks like now" table) records that **NOSLA
> was never on `-t`** — its reporting unit already passed `--token-file`, and its
> legacy sibling did too, so the `-t` reading matched neither unit; the SSH route had
> also been fixed the day before. **No node is left on a command-line credential.**
> D1 is closed, not "nine of ten".

### D2. Prefer `AmbientCapabilities` over running as root

> **Corrected 2026-10-13.** The two paragraphs below name NOSLA as the non-root
> example and the state table says "two of ten". `DEPLOY-OC424.md`'s fleet table
> records NOSLA's identity as **root**; the only non-root node is MAC-WAN, so the
> count is **one of ten** and the pattern to copy is MAC-WAN's file capability (or
> NOSLA's `AmbientCapabilities` shape, which is the recommendation — just not the
> example it was described as).

Eight of ten nodes run the agent as root. NOSLA shows the better pattern — a
dedicated unprivileged user with `AmbientCapabilities=CAP_NET_RAW` — and
`docs/AGENT-FOOTPRINT.md` records it as the recommendation. JPKD2 runs as root
because Alpine has no `setcap` and the agent needs raw ICMP for ICMP-type tasks.

Next: move the systemd nodes onto the NOSLA pattern; for Alpine, either install
`libcap` or accept root there with a note.

### D3. Release checks that still need a human

`deploy/deploy-verify.sh` runs in the release pipeline and proves a fresh install
end to end, including an authenticated admin flow. Since 2026-10-01 it also asserts
that the panel-owned routes serve the **panel's own** documents on an instance with
no theme installed (`/install` by title and entry naming, `/database-recovery` by
its `307` to `/`, `/admin` by title). What it still does not do: exercise the
**installed production theme** — it installs none, so the theme-takeover case can
only be observed on a themed instance — or an authenticated admin smoke test
against the real panel. Both were proposed in the v0.1.19 review and remain open;
the theme half could reuse `deploy/theme-contract-check.mjs`.

## E. Agent-side improvements

Reviewed 2026-09-25 against `agent/`. These are the things worth changing in the
probe itself, ordered by how much they remove rather than how clever they are.
Note the cost: any of these makes the fleet move, per the cadence rule in
`docs/RELEASING.md`, so they are worth batching into one release.

**E1, E3 and E4 are implemented** (PR #49) and merged; **they were released in
v0.1.27** (tag `6a1e875`, 2026-09-25), which is the release that moves the fleet.
Whether each node is *running* it is a deployment question, and not verified
here — see the state table at the top. **E2 is still a design question** — it
needs a representation that crosses agent → panel → store → frontend, and the
representation is worth choosing before writing it; the design note
(`099f32c`) is merged on `main` and in no tag.

### E1. ICMP does not need root, but the agent demands it — **implemented**

`icmpPing` called `pinger.SetPrivileged(true)` unconditionally
(`agent/server/task.go:190`), which asks pro-bing for a **raw** socket — and a raw
socket needs root or `CAP_NET_RAW`. The kernel also offers an unprivileged ICMP
socket (`SOCK_DGRAM`, gated by `net.ipv4.ping_group_range`), which pro-bing uses
with `SetPrivileged(false)` and which is enough to measure echo latency.

Nothing is lost by using it: the agent sets no TTL, traffic class, mark or source
address on the pinger, which are the options the unprivileged socket cannot
carry. Measured on NOSLA as the agent's own user: a raw socket answers
`PermissionError: [Errno 1] Operation not permitted` while a `SOCK_DGRAM` ICMP
socket opens fine.

So this is a deployment constraint the agent imposes on itself. It is why eight of
ten nodes run the agent as root, and why JPKD2 runs as root specifically — Alpine
ships no `setcap`, so the file-capability route is closed there even though the
agent's own capability handling would otherwise allow a dedicated user.

Acceptance: ICMP tasks work on a host whose process has no `CAP_NET_RAW` and whose
`ping_group_range` permits the process's group, with the raw path kept as the
fallback for hosts where it does not.

**Implemented** — with the order reversed from that draft, and the reason is worth
keeping. It is raw first and unprivileged as the fallback: every existing node's
history comes from the raw socket, and the two sockets are not guaranteed
byte-identical at the edges, so a node that already has the privilege keeps the
path it has. The goal was never "use less privilege everywhere"; it was "a node
without the privilege works instead of reporting a permanent phantom loss".

Verified live on NOSLA as the agent's own unprivileged user, on a host where a raw
socket is refused outright:

```
raw socket:        PermissionError: [Errno 1] Operation not permitted
agent's icmpPing:  非特权回退生效：ICMP 往返 1 ms（ipv4）
```

The opt-in test (`NEKOMARI_LIVE_PROBE=1`) skips itself where the raw socket works,
so it can only pass where it proves something.

### E2. A denied ICMP probe is reported as packet loss — **phase 1 implemented 2026-09-26**

Only the `auto` protocol path consults `isPermissionErr`
(`agent/server/task.go:369`), which falls back to TCP when the local permission is
what failed. A task typed explicitly as `icmp` calls `icmpPing` directly on every
dispatch path and turns the error into `-1`, which the panel converts to packet
loss — indistinguishable from the target not answering. The node's journal has the
truth; the panel does not.

The comment on `isPermissionErr` states the principle exactly: *"把工具的限制误读成
目标的事实，会得出相反的结论"*. This is the same misreading, one layer down.
MAC Server's documented 15.2% phantom loss came from precisely this, and it was
fixed by restoring the capability rather than by making the agent honest.

E1 removes the cause on most hosts; E2 is what makes the remaining ones
self-describing. Acceptance: a locally-denied ICMP probe is distinguishable from
target loss in the panel, not only in the journal.

**Phase 1 (the node states what it can do) is done.** The agent probes its own ICMP
sockets once at startup — opening each kind for real, 300 ms timeout, rather than
inspecting capabilities or `ping_group_range`, because a capability can be present
in `CapEff` and still unusable (the `NoNewPrivileges`/`PrivateTmp` trap in
`docs/AGENT-FOOTPRINT.md`) — and reports one of:

| Value | Meaning |
|---|---|
| `raw` | a raw socket opens: the path every pre-v0.1.27 node has always used |
| `ping` | only the kernel's unprivileged ping socket opens; measures echo latency just as well |
| `none` | neither opens, so an ICMP task here reports the tool's limit, not the target's |
| absent | **the agent has not said** — an older build. Unknown, never "unavailable" |

It travels in the existing basic-info upload (`icmp_capability`), which is a
free-form map, so it is additive in both directions: an older panel ignores the
key, and an older agent simply omits it. The panel stores it in a new
`clients.icmp_capability` column and shows a badge beside the node's version (icon
only in the table, icon plus label in the node drawer), whose tooltip names the
cause and the fix.

Verified against a real host rather than by reasoning: on MAC-WAN, as the `macos`
user with no `cap_net_raw` and `net.ipv4.ping_group_range = 1 0`, the agent logs
"neither a raw socket nor an unprivileged ping socket opens"; the same binary after
`setcap cap_net_raw+ep` logs "raw socket available". Two builds of the same code on
the same machine, differing only in the permission.

**Still open under E2, deliberately:** warning on an ICMP-typed task that includes a
capability-less node, and phase 2 (the scheduler skipping impossible probes, only
when the fact is known). Neither is in this change: `docs/ROADMAP.md` keeps
scheduling out of the visibility step, because silently narrowing coverage is a
decision with its own risks, and an old agent must never be skipped.

**Recommended design: report it as a node capability, not as a per-sample value.**

The failure is not a property of a measurement. It is a property of the *node and
protocol* pair: this host cannot send ICMP, and no number of samples will change
that. Encoding it in the sample — a distinct value, or a tag on the series — keeps
the panel plotting something meaningless and needs the same four layers anyway
(agent → protocol → store → stats/frontend). Meanwhile "can this node do ICMP at
all?" is a fact the panel can state once, explain, and act on.

*Phase 1 — the node says what it can do.* The agent already learns this at probe
time; make it a startup fact and carry it in the basic-info upload that already
carries `version` and the addresses (every `--info-report-interval`, 10 minutes by
default). One probe at startup answers it: can I open a raw ICMP socket, can I open
the ping socket. The panel stores it on the client and shows it where it matters —
a badge on the node ("ICMP unavailable: no `CAP_NET_RAW` and
`net.ipv4.ping_group_range` excludes this user"), and a warning on ICMP-typed tasks
that include that node. The user gets a cause and a fix instead of a flat 100 %
loss line.

*Phase 2 — the scheduler stops assigning impossible probes.* The scheduler already
filters nodes by target family (`filterClientsByTargetFamily`), and it already
carries the rule that makes this safe: **only skip when the fact is known**. The
same shape extends to protocol capability — don't send an `icmp` task to a node
whose reported capability says it cannot send ICMP, and it generalizes for free
(a node behind a proxy that blocks HTTP, and so on). The caveat is the same one the
family filter documents: an old agent, or one that has not reported yet, must not
be skipped. And the UI has to say *why* a node is excluded, or it just looks
broken.

*Phase 0, if you want relief before either lands:* when the agent is denied ICMP on
an explicitly-typed task, log it once per task rather than once per probe. It does
not fix the panel, but it stops the journal from being a wall of identical lines
and points at the cause the first time.

Worth noting the population this now covers is small: after E1, ICMP fails only
where the raw socket *and* the ping socket are both unavailable. That is an argument
for Phase 1 alone — one field, no scheduler change — rather than for the full
program.

### E3. Reconnects have no backoff — **implemented**

The WebSocket loop retries on a fixed `--reconnect-interval` (default 5 s) with
`--max-retries` (default 3) inner attempts, forever, and logs each attempt. A
panel outage therefore has every node retrying every few seconds for as long as it
lasts. At ten nodes that is harmless; it is the shape that stops being harmless
when the fleet grows.

Measured churn over 24 hours: 华纳云 HN-JP1 logged 166 WebSocket lines and NOSLA
181, against 10-18 on every other node.

Acceptance: bounded exponential backoff with jitter, reset on a successful
connect, so a single blip still recovers in seconds. It should also cut those two
nodes' log volume by an order of magnitude.

### E4. The traffic ledger swallows its own save errors — **implemented**

`monitoring/netstatic/static.go` discards the result of `saveToFileLocked()` in
both the periodic rewrite (L344) and the immediate flush (L595). A full disk or an
unwritable file therefore stops persisting traffic accounting silently, and the
first symptom is wrong traffic numbers — after a restart, or after the plan limit
is hit. The panel's own upload-cleanup path was changed to log once per failure
burst for the same reason.

Acceptance: the failure is logged (rate-limited, so a persistent error does not
become its own outage) and visible in the agent's output.

## F. Decisions waiting on you

1. ~~**Mixed-family ping tasks.**~~ **Decided and shipped in v0.1.27: creation is
   refused.** `utils.ValidatePingTaskTargetFamily` is called from both the create
   and the edit path (`web/rpc/jsonrpc/admin.ping.go:64` and `:101`), so the
   option is no longer open. The rule, and why an address literal is always
   allowed while a hostname needs every probe to be known single-stack: an
   address literal has no room to mix, a hostname is resolved per node, and
   `default_on` would let each future node decide for itself. A task with one
   probe is allowed because one probe is one path; a dual-stack node, or one
   that has not reported addresses yet, is refused at two or more probes.
   Covered by `utils/pingFamily_test.go`.
2. ~~**Nomao's orphaned agent.**~~ **Closed.** The agent was already gone when
   checked on 2026-09-24: no unit, no binary, no `/opt/komari*`, and the panel has
   logged no request from that address since. `docs/OPEN-WORK.md` entry 4 carries
   the full record.
3. ~~**Release cadence.**~~ **Decided: the fleet moves only when the agent source
   changes.** A panel-only release leaves the agents alone — which is what the four
   releases before v0.1.26 did, and v0.1.26 is the exception that proves the rule,
   because it changed agent behaviour and the fleet had to move. The check before
   every rollout is `git diff --stat <previous-tag>..<tag> -- agent/ protocol/ pkg/`:
   empty means the agents stay. Recorded in `docs/RELEASING.md`.
4. ~~**The `MAC Server` jitter.**~~ **Resolved 2026-09-25, and the premise was
   wrong.** It was never MAC. The panel's task is a **TCP** probe, and the TCP
   handshake to that one target intermittently takes 240-590 ms from that host,
   while **ICMP to the very same address from the very same machine stays clean**
   (0 of ~900 pings over 50 ms, in parallel with 27 of ~900 TCP connects). MAC
   just has the best baseline in the fleet — p50 **3 ms** on that task against
   OC424's 68 ms — which is exactly why a 250 ms handshake stands out there and is
   invisible in everyone else's noise. Full measurements in
   `docs/DEPLOY-OC424.md`.

5. **`latest` follows only a verified release.** Decided 2026-10-01. A release whose
   own verification fails now gets its images under the version tag but does not move
   `latest`, which stays on the last release that passed. v1.6.6 is why: its
   verification failed (13 passed, 2 failed, the agent's WebSocket handshake refused
   with `403 Forbidden`) and the image had moved `latest` anyway. Cancelled runs still
   build and publish — that skip was deliberate and is kept. Mechanism and truth table
   in `.github/workflows/docker.yml`; policy in `RELEASING.md`.
6. **The real-network test in CI.** Decided 2026-10-01. `agent/update`'s
   `TestProbeRealTargetedUpdateSelection` talks to the GitHub API, and unauthenticated
   it fails on the rate limit — it turned a documentation-only PR red. It now skips
   when no credential is present and runs authenticated in CI
   (`GITHUB_TOKEN`), instead of joining the `-skip` denylist, which would have been a
   quiet decision to stop testing it.
7. **`--token` on the agent command line.** Decided 2026-10-01: keep it working, warn
   on use and point at `--token-file`, and **set no removal date**. It is a public
   compatibility surface (deploy scripts, docs, other people's installs) while the
   hardened path is already what the whole fleet uses — see D1.
8. **The theme versus the panel's PWA assets.** Decided 2026-10-01: **stay
   compatible.** An installed theme may still supply `dist/sw.js` and
   `manifest.json`, and `/plugin/*` is still the theme's. The panel took back only its
   own pages (`/admin`, `/install`, `/database-recovery`, `/terminal`). Tightening
   this further would break installed themes, so it needs its own decision.
9. **The legacy agent units.** Decided and executed 2026-10-01: HK04's and NOSLA's
   second, legacy `komari-agent.service` (the `/opt/komari/agent … --auto-discovery`
   one) is now **masked**, so a stray `systemctl start` can no longer enrol the node
   twice. Disabled was not enough — it only keeps a unit out of boot. The unit files
   were archived to `/root/legacy-units/` first, and reversal is unmask + copy back.
   Reporting units were untouched. Evidence in `DEPLOY-OC424.md`.
10. **What the next batch of audit findings is.** Decided 2026-10-01 by default:
    security first, then data safety, then wrong numbers. That means P1-5 (anonymous
    per-uuid egress IP), P1-7 (OAuth bypassing 2FA) and P1-6 (a fully successful probe
    reported as 100% loss) — this is the v1.6.9 batch. Because P1-6 lives in `agent/`,
    the fleet moves with this release, per item 3 above. Everything still open is
    enumerated in `docs/audits/2026-10-01/FINDINGS-STATUS-2026-10-01.md`; the next
    batch is picked from that table.
11. **The second half of the off-host backup — this one is still yours.** F3c
    delivered one full, verified, off-host copy (MAC-WAN, 510 MB, both databases
    `quick_check=ok`). The archives the **panel writes itself**
    (`data/backup/upgrade-*.zip`) are still on the same disk as the databases, and by
    design they exclude `metrics.db`. Covering that path needs a scheduled copy and a
    destination, so it waits on a target and an authorisation from you.
12. **SSO + 2FA is fail-closed now, and the second step is a follow-up.** Decided
    2026-10-01: ship the gate, do not build half of the follow-up. P1-7 is closed by
    requiring the same second factor `login.go` requires — same rules, same wording,
    same rate limiter, so an SSO login cannot be used to brute-force TOTP either. But
    the browser has no way to *answer* that challenge yet: the only route to
    `/api/oauth_callback` is the provider redirect, and its pending state is
    single-use (pinned by `TestOAuthCallbackReplayIsRejected`). So on a panel with
    OIDC enabled **and** 2FA on, SSO login is refused rather than silently bypassing
    the factor — password login is unaffected, and OIDC is disabled in this
    deployment, so today's production impact is zero. Making it usable needs a second
    confirmation (server: short-lived one-time pending token + a `POST /api/oauth/2fa`
    that consumes it and only then creates the session; client: a code prompt on the
    SSO page). That is a new piece of authentication state machine, it is unit-testable
    but not end-to-end exercisable without its client, and it is the wrong thing to add
    unexercised at the end of a security batch. **Closed 2026-12-30**, with server and
    client together: see [`AUTH-HARDENING.md`](./AUTH-HARDENING.md#the-second-factor-of-a-provider-sign-in).
13. **What happens to an SSO binding when the password changes.** Deferred
    2026-10-01, now a policy question rather than a hole: with item 12 in place,
    whoever holds the provider identity still has to answer TOTP after a password
    change, so `sso_id` surviving `UpdateUser` is no longer a bypass. Options, in
    increasing strength: (a) clear `sso_id` on both password paths — every routine
    password change would also unbind SSO; (b) clear it only in `ForceResetPassword`,
    the lost-device recovery path, at the cost of a re-bind there; (c) add an explicit
    "unbind SSO" action. Recommendation: (b) + (c). Related and separate:
    `DeleteAllSessions()` is **global**, so changing any one account's password logs
    out every account, other administrators included — that deserves its own entry
    rather than being folded into this one.
14. **API keys are exempt from sensitive 2FA.** Noted, not changed 2026-10-01. An
    API key can call `/api/admin/oauth2/bind`, `/2fa/disable` and `/task/exec` without
    a TOTP code, because `VerifySensitive2FACore` lets API keys through by design.
    Consistent across all three, so tightening it is its own decision.

## G. Not on this list on purpose

- **Increasing SQLite concurrency** (see B5) — no evidence.
- **Splitting the editor chunk or trimming the CSS** — the editor is already out
  of the precache and the CSS is 96 KB gzipped; neither is the first lever.
- **Migrating Vite or TypeScript across major versions** — no forcing reason yet.
- **Replacing the npm `lodash/throttle` import with a local throttle** — declared
  now (`v0.1.26`), and a behaviour-changing cleanup that belongs with someone
  actually touching the terminal page.

## H7. The admin interface belongs to the panel, not the theme — **closed 2026-09-27, v0.1.39**

**Found while releasing v0.1.39**, and it is the reason that release is not tagged: making LuminaPlus the
embedded default theme left a fresh installation with no way to administer the panel.

### What actually happens

`web/public/public.go` has always forced `/admin` and `/terminal` to the **embedded default theme**,
ignoring any installed theme. So the panel's admin pages have always come from the embedded default —
originally `komari-web`, which is both a front page and an admin interface. Replacing it with LuminaPlus
removed the admin half:

```
LuminaPlus's router declares:  /   /instance/:uuid   /assets   /traffic   /404
everything under /admin is its service-worker recovery screen
```

LuminaPlus's own README is honest about this being a front-end theme; its `/admin` route exists to replace a
stale cached admin bundle from an earlier version. The panel's admin pages are `frontend/src/pages/admin`
(43 files) plus the `/admin/*` table in `frontend/src/routes.ts`.

### Why it was not noticed sooner

On this deployment the admin is reached through the **admin-path plugin**, which serves the panel's admin at
a private path, and the installed theme takes precedence over the embedded one — so the gap is invisible to
the person who made the change and to every test that existed. It only appears on a *fresh* installation,
which is exactly and only what the embedded default affects.

### The fix

Bundle the panel's own admin as a **standalone page**, on the same mechanism as the five that already exist
(`vite.standalone.*.config.ts`, `script/build-standalone.mjs`, and the staging step in
`script/embed-theme.mjs`), served at a path no theme claims. Then:

- a fresh installation gets the same admin interface that exists today, independent of the theme
- `public.go`'s `/admin`/`/terminal` override can be revisited, since its purpose was to reach the embedded
  default's admin pages — a rule worth re-examining once the admin no longer lives in a theme at all
- two CI suites (`panel-smoke.spec.py`, `admin-write-paths.spec.py`) can go back to asserting real behaviour
  instead of naming why they cannot run

### Acceptance

- The standalone admin is reachable on a clean data directory with the embedded default installed, and
  every `/admin/*` route renders with no console error and no failed request.
- The panel's `AdminLayout` and its permission gating are reused, not reimplemented.
- Both halves of the standalone-page contract list it (source-level and artefact-level).
- `pnpm`/`npm` build, `tsc`, `eslint`, the frontend unit suite, all browser specs and the Go suite are green,
  and `script/embed-theme.mjs` reports the archive holds the theme, its manifest and all six pages.

**Not weakening the tests to make CI green.** `admin-write-paths.spec.py` fails on purpose, naming the
cause, until the admin exists.