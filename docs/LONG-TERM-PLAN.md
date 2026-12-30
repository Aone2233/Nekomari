# Nekomari long-term plan (2026-10-20 onward)

Status: living document. Version targets are windows, not promises; a release ships when
its exit criteria are met, not when the calendar says so.

## Baseline at v1.6.25 (2026-10-20)

- Panel: `v1.6.25` (`371d688`), 12 nodes, ~103 MiB RSS, 0 errors in the last hour.
- Agents: 12/12 `v1.6.24`, all online, targets cleared; SB01 runs the new OpenRC
  `supervise-daemon` unit and survives a child `SIGKILL`.
- Metrics: 168 MB SQLite store, 433 ping series, fractional ping values live.
- Backups: OVH nightly pull, 4 copies / 446 MB, upgrade archives included, restore drill
  completed against a scratch v1.6.24 panel.
- Delivery: CI 7/7, SBOM + provenance on releases, Linux and Windows frontend builds
  reproducible, panel upgrade check 9/9, offline install/upgrade harnesses in CI.

## Principles

1. **Security and data safety before features.** A monitoring panel that leaks agent tokens
   or loses history is worse than one missing a chart.
2. **No silent failures.** Every new failure mode gets a log line, a metric or a test.
3. **Small, reversible releases.** Canary the panel, stage agent rollouts, keep one rollback
   binary and a pre-upgrade database backup.
4. **One source of truth per contract.** Protocol, version and release metadata must not be
   duplicated without a test that compares them.
5. **Measure before optimizing.** Memory, disk and latency targets below are measured, not
   estimated.

## Version roadmap

| Version | Window | Theme | Main deliverables | Exit criteria |
|---|---|---|---|---|
| `v1.6.x` | ongoing | Patch/soak | Bug fixes, dependency and CVE updates, backup/monitoring tweaks | CI green; no P0 regression; panel check 9/9 |
| `v1.7.0` | 2026-11 | Security and invariants | API-key scopes + rotation, scoped/step-up policy for `exec`/`roll`/`getClientToken`; input caps for `getRecords`/`getLogs`; `v2EventQueues` cleanup; `used > total` clamp; encrypted off-host backups (`age`/`gpg`) with key-management decision; token rotation API/UI | No unbounded admin inputs; no global all-powerful API key; every sensitive method gated or scoped; backup encrypted and restore drill automated; zero P0 |
| `v1.8.0` | 2026-11 (released 2026-11-08) | Probe Truth | Additive multi-probe (1–10 attempts), RFC3550 jitter, HTTP phases with `legacy`/`status_aware`, host detail, retention presets and quality panel; 26-plugin/64-theme compatibility gates. Uptime/restart, alert-test, SLA and 50-node items shipped earlier in v1.7.x. | v1.8.0 checklist; OC424 9/9; fresh pre/post backups and isolated restore drill. Three verification gates remain open: 64-theme browser/hydration/mobile, external provider delivery, LAN ICMP/`tc netem` loss. |
| `v1.9.0` | 2027-02 → 2027-03 | Operator features and UX | cost-forecast column (blocked on the owner's sanitized tariff semantics); roles (viewer/operator/admin) — **delivered**: schema + migration, staff-chain semantics, 31 method tiers, account management UI, menu filtering, control gating, audit lines and four guard tests; frontend entry held to a recorded ratchet (currently 176 KB, baseline 180,492 B ±2%, enforced in CI) instead of the unreachable "< 160 KB" — see [the measurement](#frontend-budget-measurement-2026-12-05); < 35 JS requests — the panel's own first open is now a CI assertion (58 measured, ceiling 75, floor 10); the fleet figure stays a hand measurement; PWA precache < 3 MB — within at 1.25 MB; raw-HTML locale hardening; screen-reader pass. Already shipped and no longer part of this row: metric/record CSV export (v1.8.2, owner-accepted 2026-11-26), exec-result history (v1.8.3), timezone labels (pulled forward to v1.7.23), TerminalDialog focus trap (v1.8.4). | Feature acceptance tests; a11y checklist signed off; budget targets met on a production build — measured as in [the 2026-12-05 measurement](#frontend-budget-measurement-2026-12-05) |
| `v2.0.0` | 2027-Q2 | Agent and platform v2 | non-root agent default with capability/ICMP strategy; Windows/macOS agent support and footprint measurement; single protocol source (remove root/agent duplication); agent updater/rollback hardening; secrets at rest (session/2FA) with key management; optional DB encryption; 200-node capacity | Migration guide; protocol compatibility policy (two-minor deprecation); 200-node benchmark; no plaintext session/2FA secrets on new installs |
| `v2.1.0` | 2027-Q3 | Scale and ecosystem | HA/read-replica evaluation, plugin/theme marketplace signing, multi-region backup, optional external metrics export | Scale/HA runbook; marketplace signature verification; backup across two providers |

## Update plan (designed 2026-11-03)

Long-term cadence, redesigned after the v1.7.24 delivery and the MAC-WAN
recovery close-out. Version targets remain windows, not promises; the owner
decides at the gates marked **[Owner]**.

### Cadence rules

- **One bounded release at a time.** Every release goes through branch+PR CI,
  exact-merge CI, tag/release with SBOM/provenance, Docker, then OC424
  upgrade9/9 with byte-identical client rows and fresh pre/post archives. No
  two independent features share one release.
- **Weekly bounded-slice rhythm.** Target one v1.7.x delivery per working
  week, each ending with OC424 acceptance, unless a decision gate blocks it.
- **Gate before tag.** A slice does not reach a tag until its repo tests are
  green and the unattended runbook steps pass.
- **Freeze on decision.** Slices that change operator-visible behavior wait
  for owner UI acceptance before the next slice starts; coding may continue
  on the following slice in a separate branch.

### Phases

| Phase | Window | Slices | Exit gate |
|---|---|---|---|
| `v1.7.25` | 2026-11-03 → 04 | Alert-rule test button: one bounded, rate-limited real send from the saved-rule editor, five locales — **delivered 2026-11-03, owner-acknowledged receipt 2026-11-04** | CI green; OC424 9/9; one owner-acknowledged real test receipt **[Owner]** |
| `v1.7.2x` patches | as needed | CVE, dependency and bug fixes only | standard delivery gates |
| `v1.7.27` | 2026-11-04 → 05 | First v1.9.0 slice: metric CSV export on the node chart page — wide table of chart series, BOM + CRLF, five locales — **deployed 2026-11-04**; tagged headers need the follow-up fix | CI green; OC424 9/9; owner on-page acceptance **[Owner]** |
| `v1.7.28` / `v1.7.29` | 2026-11-04 → 05 | Ping/load CSV export was published in v1.7.28 but skipped in production; the v1.7.29 correction deploys explicit historical bucket semantics | CI and release complete; backup/identity gates pass; signed-in OC424 CSV acceptance **[Owner]** |
| `v1.8.0` | 2026-11 (released 2026-11-08) | Probe Truth: additive multi-probe, HTTP phases, host detail, retention/quality and compatibility gates; see [`PROBE-TRUTH-V1.8-CHECKLIST.md`](./PROBE-TRUTH-V1.8-CHECKLIST.md) | CI/release green; OC424 9/9; fresh pre/post backups and restore drill. Three verification gates remain open. |
| `v1.8.1` | 2026-11 (released 2026-11-16) | Probe correctness and verification close-out **formal patch**: existing capability fixes; 64-theme browser/hydration/mobile; configured external provider delivery; LAN ICMP and `tc netem` loss | All three gates close with retained evidence; exact-commit CI; Agent rollout only after the gates. |
| `v1.9.0` | 2027-02 → 2027-03 | Metric CSV shipped as v1.7.27 with the corrected history-bucket CSV in v1.7.29, exec-result history in v1.8.3, timezone labels in v1.7.23 and the TerminalDialog focus trap in v1.8.4; remaining: cost-forecast column, roles (viewer/operator/admin), frontend budgets and the a11y pass | feature acceptance tests; budget targets met on a production build |
| `v2.0.0` | 2027-Q2 | non-root agent default, protocol consolidation, secrets at rest, 200-node benchmark | migration guide; two-minor compat policy; benchmark |

### v1.8.1 verification close-out patch

Status: **released 2026-11-16 and deployed to OC424 the same day**; covers
correctness fixes for existing probe capabilities and the three v1.8.0 verification
gates. Execution history and new product features remain separate. See [the acceptance
record](./V1.8.1-ACCEPTANCE.md) and [the release record](./RELEASING.md).

| Item | Recorded basis | Proposed acceptance | Status |
|---|---|---|---|
| 64 themes: browser, hydration, mobile | 64/64 manifests, preflight, install and reinstall already pass; browser/hydration/mobile is the recorded pending visual gate ([`COMPATIBILITY-V1.8.md`](./COMPATIBILITY-V1.8.md)) | Disposable panel; every theme loaded at the existing desktop/mobile browser viewports; check rendered pages, hydration diagnostics, console errors and primary public/admin routes; record a per-theme pass/fail matrix and retain failures. | Excepted for confirmed third-party defects; remaining interaction checks open. |
| External provider delivery | Registry/load/unload and fake-channel dispatch are tested; real external delivery is the recorded pending item ([`PROBE-TRUTH-V1.8-CHECKLIST.md`](./PROBE-TRUTH-V1.8-CHECKLIST.md)) | Use every provider configured in the runtime at gate time; send one bounded test message per provider, record provider, receipt and timestamp; never print secrets; retain failures. | Closed: production Panel test confirmed by the owner. |
| LAN ICMP and `tc netem` loss | Loopback ICMP ±50 µs, TCP ±1 ms and HTTP TTFB tests pass; LAN ICMP and 0/1/5/20% loss are recorded NOT RUN ([`PROBE-TRUTH-V1.8-CHECKLIST.md`](./PROBE-TRUTH-V1.8-CHECKLIST.md)) | Disposable root host and the real measurement path; LAN ICMP against `ping` within ±1 ms; compare reported loss with independent send/receive counts; assess random injection against a predeclared statistical interval; without root the item is NOT RUN, never pass. | Closed: physical wired-LAN ICMP checks passed; TCP LAN calibration is separate. |

The v1.8.1 policy published manual-only Agent assets, kept GitHub Latest on v1.7.29
and did not move the Docker aliases. The panel is deployed; no Agent was upgraded, so
none of the Agent-side fixes runs in production yet. Two of the three gates closed
(notification delivery, LAN ICMP); the theme gate was excepted rather than closed
for confirmed third-party defects, and its interaction checks remain open.

### Delivery sequence checkpoint (2026-11-05, historical)

1. v1.7.29 is released and deployed with exact-merge CI, verified artifacts,
   node-identity and freshness checks and isolated pre/post MAC-WAN recovery.
   Owner UI acceptance of chart and history-bucket CSV remains open.
2. Develop the next v1.9.0 slice separately, starting with bounded exec-result
   history and an explicit retention and authorization contract. Do not release
   the next operator-visible slice until CSV owner acceptance is complete.
   A separate unreleased terminal-dialog candidate adds focus confinement and
   restores Cancel behavior with highlighted suggestions; mounted browser tests
   do not substitute for the planned assistive-technology pass.
3. Keep the second off-host destination as an owner decision; maintain MAC-WAN
   recovery checks in the meantime. The 200-node work remains deferred and
   existing Agent tokens are not rotated as part of these releases.

### Owner decision calendar

1. **v1.7.25 acceptance** — closed: the owner confirmed receipt of the real
   `[TEST]` notification on 2026-11-04. A real incident remains unverified.
2. **Second off-host destination** — decide whether a second receiver is
   wanted and where; until then MAC-WAN stays the sole off-host receiver.
   v1.8.0 was released without this decision. OVH is sold and removed from all
   plans.
3. **Key/token rotation cadence** — currently "no rotation for now"; revisit
   at each monthly SLO review.
4. **200-node target** — stays deferred; revisit after the v1.8.0 50-node gate
   (passed 2026-11-04).

### Standing maintenance

- Monthly SLO review: availability, errors, fleet freshness, backup age,
  upgrade success, memory trend; recorded in the delivery checkpoints below.
- Weekly read of the MAC-WAN backup timer and restore-drill log.
- Quarterly panel rollback drill (< 5 min) and monthly restore check
  (RPO ≤ 24 h, RTO ≤ 30 min).

## Delivery checkpoint (2026-12-02, historical)

**This is a dated record, not the live state.** What is current is
[`OPEN-WORK.md`](./OPEN-WORK.md); the checkpoints below are kept for their evidence, and four
of this one's facts were overtaken within days of writing it: the latest OC424 delivery is
v1.8.27, the roster is 20 registrations rather than 21, Windows-WAN left its v1.8.7 hold on
2026-12-18, and roles — listed below as remaining v1.9.0 scope — shipped in v1.8.14 on
2026-12-06.

**Latest OC424 delivery: v1.8.13 panel** (`b5cd5f4`, release ID `463187276`),
switched 2026-12-01 UTC; see
[the cutover](./DEPLOY-OC424.md#v1813-panel-cutover-2026-12-01-utc).
Exact-commit CI passed 8/8, release verification 10/10, image publication 2/2,
and the panel image index is
`sha256:124ef17a63a5099480e9f1014994124679e4f2b53dec2df7eb52652ba8e9dcc4`.
The [December 2 reconciliation](./DEPLOY-OC424.md#v1812-fleet-rollout-and-roster-reconciliation)
verified the later start of that same container and KRKT's registration: **21 live
registrations and 14 probe definitions**. DAL01 was sold; do not contact or
re-register it. GitHub Latest remains `v1.8.2` and neither Docker moving alias
moved, so deploy the versioned panel image.

**Agent fleet:** [20 of 21 passed v1.8.12](./DEPLOY-OC424.md#v1812-fleet-rollout-and-roster-reconciliation),
each with two disjoint telemetry windows and a host acknowledgement; at 03:22 UTC
all four fleet metrics were fresh for 21/21 and the API and an independent
database reader agreed. **Windows-WAN is the only hold**, still on its verified
v1.8.7 executable, because its SYSTEM account's effective PowerShell policy is
`Restricted` and the temporary rollback task exited before the swap. Rehearse an
operator-approved, policy-compatible rollback before retrying; do not weaken
policy or count staging as acceptance. TW's temporary installer cleanup is
unconfirmed and needs a fresh authenticated route first.

**Backups:** the encrypted MAC-WAN schedule and its 15-minute health timer are
active; keep the verified recovery points and all rollback copies. The
[2026-11-30 database reconciliation](./DEPLOY-OC424.md#main-database-reconciliation-2026-11-30-utc)
closed the stale-reader hold, but the cause of the unlink is still unknown, so
compare the running database and sidecar inodes with the named files before the
next upgrade instead of trusting `quick_check` alone.

**Next: v1.9.0's remaining scope, not its published checklist.** The v1.9.0 row
below still lists items that already shipped: metric/record CSV (v1.8.2, owner
accepted 2026-11-26), exec-result history (v1.8.3), timezone labels (pulled
forward to v1.7.23 as `95ad7296`) and the TerminalDialog focus trap (v1.8.4).
What is actually left is cost-forecast (blocked on the owner's sanitized
tariff semantics; its design is unmerged on PR #166), roles
(viewer/operator/admin), the frontend request budget and the assistive-
technology pass. The frontend entry is already **over** its target; see
[the measurement below](#frontend-budget-measurement-2026-12-05). The second
off-host destination remains an owner decision; 200-node work and token
rotation remain deferred.

### Frontend budget measurement (2026-12-05)

Measured with `node frontend/script/asset-budget.mjs frontend/dist` after a
clean `npm run build` of `main` at `810aafc4`, not from a stale `dist/`:

| Figure | Measured | v1.9.0 target | State |
|---|---|---|---|
| public entry JS, gzip | 180,181 B (176 KB) | < 160 KB | **over by ~16 KB** |
| admin entry JS, gzip | 176,508 B (172 KB) | — | unmeasured target |
| public precache, gzip | 1,311,773 B (1.25 MB), 184 URLs | < 3 MB | within |
| entry JS requests | 73 on the 17-node signed-in fixture, 69 on two signed downloads | < 35 | **over; measured by hand, not by CI** |

The request-count target has no enforcement at all: `npm run report:assets`
prints the three figures and nothing fails, no CI job runs it, and no script
counts a request chain. The only numbers in this repository come from manual
browser measurement — 73 JS requests on the 17-node signed-in fixture and 69 on
two signed downloads, recorded in [`OPEN-WORK.md`](./OPEN-WORK.md) against
[issue #187](https://github.com/Aone2233/Nekomari/issues/187). Treat the
entry-size target as the only one of the three that is checkable in CI, and
treat the request budget as open work with a hand-measured baseline rather than
a passing gate. The largest single chunks are
`chunk-FileEditorDialog` (gzip 801 KB, loaded only when the editor opens) and
`chunk-encoding-indexes` (189 KB). A size fix has to start from what the entry
actually imports; see [`OPEN-WORK.md`](./OPEN-WORK.md) for the open list.

**The 160 KB target is withdrawn (2026-12-05).** It was never met — the earliest
recorded figure in `docs/PERFORMANCE.md` is 238 KB gzip — and the three reachable
fixes were measured and closed in [`REJECTED.md`](./REJECTED.md#frontend-payload-budget).
A target that has always failed and cannot be reached does not constrain
anything. It is replaced by a ratchet against the measured baseline
(`frontend/script/asset-budget.mjs`, run in CI as `--check`): each figure may not
exceed its baseline by more than 2 %, and a shrink should lower the baseline in
the same commit. That fails on the regression this is actually about — an
accidental eager import — without pretending 160 KB is around the corner.

**What the entry is made of (2026-12-05).** The public entry gzips to 180,181 B
and is 81 % third-party code; the routes are already fully lazy (52 `lazy()` /
`import()` sites in `src/routes.ts`), so there is no page left to defer. Inside
the entry: `react-dom` 114 KB, the static `en.json` 30.8 KB, `react-router`
20.7 KB, `i18next` 18.7 KB, `sonner` 14.5 KB, `@radix-ui/themes` 7.6 KB.

Three candidate fixes were measured and all three were closed rather than half-
applied; each is recorded with its numbers in
[`REJECTED.md`](./REJECTED.md#frontend-payload-budget). In short: making `en`
lazy does reach the target (176 KB → 147 KB) but costs the no-flash first frame
and the contract in `script/i18n-lazy.test.mjs`; `sonner` cannot leave the entry
while `src/lib/api.ts` imports `toast` statically for 269 call sites; and the
`react-router` development-vs-production build switch is worth 6 bytes. **So the
160 KB target is not reachable from the current architecture without giving up
behaviour the panel already promises** — either the target moves, or the next
attempt has to start at `react-dom`/`i18next`, which are core framework and not
deferable. Recording this is cheaper than someone re-measuring it next quarter.

## Previous Delivery Checkpoint (2026-11-04, CSV gate)

**Release gate at that time:** v1.7.28/`545d3ac` was published at 05:44 UTC but
not deployed to OC424. A 2026-11-04 recheck found matching identity digests
across the live 13-client database and three older backup snapshots; it
corrects an inconsistent v1.7.27 record but cannot rule out an intervening
change later reversed. Do not overwrite or rotate live identities. MAC-WAN
SSH was reachable; a fresh off-host backup was required before a switch.
Stable v1.7.28 can trigger Agent auto-updates, whose fleet status has not been
verified. See [`OPEN-WORK.md`](./OPEN-WORK.md).

**OC424 delivery at that time: v1.7.27 (2026-11-04 approximately 05:02 UTC).**
The node chart page gains metric CSV export: an Export CSV button downloads
the loaded window as a wide CSV (time + one column per metric series, tags
preserved, values may already be aggregated, BOM + CRLF) in five locales, with cell quoting shared
with the log export. Pull-request CI41773313554 passes 8/8, exact merge
CI41774384405 8/8, release41775304251 10/10 and Docker41775869827 2/2; the
released arm64 asset and the image's `/app/nekomari` hash identically
(`c6deb156…41ee`) on OC424 and the image is pinned by the index digest
`sha256:b706f097…bad0`. OC424 upgrade9/9 passes with the 13-client node
set matching across the pre/post snapshots (the original `a2737fd0…d0ce`
record was corrected to `55bc6191…d2bde` by the later recheck), and fresh
encrypted pre/post archives exist with matching MAC-WAN copies and two passing
isolated restore drills (pre boots v1.7.26, post boots v1.7.27). Owner on-page
acceptance of the export and the second off-host destination decision remain. The
alert-rule send path was regression-checked on that release: the owner
sent a test notification from the saved load rule and acknowledged the real
`[TEST]` receipt (2026-11-04). See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Then in development: CSV correctness follow-up.** The published v1.7.28
history endpoints reconstructed compatibility records rather than raw samples;
missing fields and cycle counters can consequently be misleading. The local
patch exports retained buckets with aggregation, interval, sample count and
tags, fixes chart-header quoting and preserves custom time windows. Its schema
changes v1.7.28's new CSV schema; see [`METRIC-CSV-EXPORT.md`](./METRIC-CSV-EXPORT.md).
CI, release and OC424 acceptance were pending at that checkpoint.

**50-node capacity/memory gate (2026-11-04 approximately 05:10 UTC).** The
v1.8.0 capacity exit criterion is measured with the new
`deploy/capacity50.py` harness against a scratch panel built from `2cf1cc8`
(v1.7.26 code): 50 synthetic v2 nodes reporting every 3 s for 30 minutes.
30047/30047 reports are accepted (100%), report RPC p95 2.0 ms / p99 2.5 ms,
`/api/public` p95 2.6 ms, panel RSS peaks at 101.4 MiB during provisioning
and plateaus at 92–96 MiB with a flat Go heap (20–21 MB live) and zero ERROR
log lines; the early climb is allocator high-water mark plus SQLite cache
fill, not a leak. All gates pass; the `< 1 MiB/day` drift SLO stays the
standing weekly OC424 measurement. Method and limits are recorded in
[`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md). Remaining before v1.8.0 closes:
the second off-host destination decision **[Owner]**. At the benchmark's
earlier checkpoint OC424 was unchanged on `v1.7.26/60b4524`.

## Previous Delivery Checkpoint (2026-11-04, 50-node gate detail)

**50-node capacity/memory gate (2026-11-04 approximately 05:10 UTC).** The
v1.8.0 capacity exit criterion is measured with the new
`deploy/capacity50.py` harness against a scratch panel built from `2cf1cc8`
(v1.7.26 code): 50 synthetic v2 nodes reporting every 3 s for 30 minutes.
30047/30047 reports are accepted (100%), report RPC p95 2.0 ms / p99 2.5 ms,
`/api/public` p95 2.6 ms, panel RSS peaks at 101.4 MiB during provisioning
and plateaus at 92–96 MiB with a flat Go heap (20–21 MB live) and zero ERROR
log lines; the early climb is allocator high-water mark plus SQLite cache
fill, not a leak. All gates pass; the `< 1 MiB/day` drift SLO stays the
standing weekly OC424 measurement. Method and limits are recorded in
[`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md). Remaining before v1.8.0 closes:
the second off-host destination decision **[Owner]**. OC424 itself is
unchanged on `v1.7.26/60b4524`.

## Previous Delivery Checkpoint (2026-11-04, 50-node gate)

**50-node capacity/memory gate (2026-11-04 approximately 05:10 UTC).** The
v1.8.0 capacity exit criterion is measured with the new
`deploy/capacity50.py` harness against a scratch panel built from `2cf1cc8`
(v1.7.26 code): 50 synthetic v2 nodes reporting every 3 s for 30 minutes.
30047/30047 reports are accepted (100%), report RPC p95 2.0 ms / p99 2.5 ms,
`/api/public` p95 2.6 ms, panel RSS peaks at 101.4 MiB during provisioning
and plateaus at 92–96 MiB with a flat Go heap (20–21 MB live) and zero ERROR
log lines; the early climb is allocator high-water mark plus SQLite cache
fill, not a leak. All gates pass; the `< 1 MiB/day` drift SLO stays the
standing weekly OC424 measurement. Method and limits are recorded in
[`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md). Remaining before v1.8.0 closes:
the second off-host destination decision **[Owner]**. OC424 itself is
unchanged on `v1.7.26/60b4524`.

## Previous Delivery Checkpoint (2026-11-04)

**Latest bounded delivery: v1.7.26 (2026-11-04 approximately 02:16 UTC).**
Conservative per-node restart counting ships as `system.restarts`: a restart
is recorded when an accepted uptime reading drops more than 300 seconds
below the previous accepted reading, the detector rebases after each event
and restores its baseline from the stored series after a panel restart, and
the uptime history page shows the count in five locales. Pull-request
CI41756421918 passes 8/8, exact merge CI41757342465 8/8,
release41758329063 10/10 and Docker41759156088 2/2; the arm64 image binary
matches the release asset natively on OC424 and the image is pinned by the
index digest `sha256:7a666e3e…65d6a`. OC424 upgrade9/9 passes with the live
13-client node set byte-identical (digest `55bc6191…d2bde`), and fresh
encrypted pre/post archives exist with matching MAC-WAN copies and two
passing isolated restore drills. The next slice is the 50-node
capacity/memory gate, then the second-destination decision; see
[`OPEN-WORK.md`](./OPEN-WORK.md).

## Previous Delivery Checkpoint (2026-11-03)

**Latest bounded delivery: v1.7.25 (2026-11-03 approximately 15:25 UTC).**
Saved load-alert rules get a bounded, rate-limited real test send: a Send
button beside the read-only preview asks for confirmation and
`admin:testLoadNotification` (`POST /api/admin/notification/load/test`)
delivers one `[TEST]` alert through the configured channel behind a
fleet-wide 60-second gate, without writing `last_notified`. Pull-request
CI41657862603 passes 8/8, exact merge CI41659496229 8/8,
release41660958531 10/10 and Docker41662404758 2/2; the arm64 image binary
matches the release asset natively on OC424 and the image is pinned by the
index digest `sha256:2f6bbfde…245c1`. OC424 upgrade9/9 passes with the live
13-client node set byte-identical (digest `55bc6191…d2bde`), and fresh
encrypted pre/post archives exist with matching MAC-WAN copies and two
passing isolated restore drills (pre boots v1.7.24, post boots v1.7.25).
Owner on-page acceptance of the v1.7.24 window figure and of the v1.7.25
test notification receipt are both confirmed on 2026-11-04, closing the
v1.7.25 exit gate. At that point the next slice was the v1.8.0 remainder;
that work has since shipped in v1.7.26/v1.7.30 and the v1.8.0 Probe Truth
release. See [`OPEN-WORK.md`](./OPEN-WORK.md).

## Previous Delivery Checkpoint (2026-11-03)

**Latest bounded delivery: v1.7.24 (2026-11-03 approximately 14:12 UTC).**
SLA reports carry `cadence_seconds`, `window_buckets` and `window_coverage`
beside the pinned span `coverage`; the window denominator is
`floor(window/cadence)` from the same inferred cadence, so a perfect span and
its window figure answer different questions without any existing field
changing meaning. The status page renders the window figure beside the span
figure for nodes and tasks in all five locales and stays silent for
older-server or evidence-free series. Pull-request CI41646180928 passes 8/8,
exact merge CI41647810219 8/8, release41649086456 10/10 and
Docker41650325053 2/2; the arm64 image binary matches the release asset
natively on OC424 and the image is pinned by the index digest
`sha256:597f6314…52e6a3`. OC424 upgrade9/9 passes with the live 13-client
node set byte-identical, and fresh encrypted pre/post archives exist with
matching MAC-WAN copies and two passing isolated restore drills. Owner-session
UI acceptance of the window figure remains open. The next slice is the
alert-rule test button, since delivered as v1.7.25; see
[`OPEN-WORK.md`](./OPEN-WORK.md).

## Previous Delivery Checkpoint (2026-11-02)

**Latest bounded delivery: v1.7.23 (2026-11-03 approximately 01:00 UTC).**
Zone-labelled timestamps pulled forward from the v1.9 UX column: a single
formatter family in `frontend/src/components/status/slaFormat.ts` renders
expiry dates, logs, sessions, chart axes/tooltips, load-rule preview windows
and the home-page clock with the time zone named beside each instant, and
renders missing or invalid values as "—". Pull-request CI41484802139 passes
8/8, exact merge CI41554085010 8/8, release41554944654 10/10 and
Docker41555850720 2/2; the arm64 image binary matches the release asset
natively on OC424. OC424 upgrade9/9 passes with the live 13-client node set
byte-identical, and fresh encrypted pre/post archives exist. Owner-session UI
acceptance, the MAC-WAN archive copy/restore drills and real incident receipt
remain unverified. The next goal sequence (MAC-WAN backup close-out, then
one-at-a-time v1.8 increments) is in [`OPEN-WORK.md`](./OPEN-WORK.md).

**Previous bounded delivery: v1.7.22 (2026-11-03 approximately 00:08
Asia/Shanghai; 16:07:56 UTC 2026-11-02).** Batch metric queries report
per-key errors instead of all-or-nothing: mixed batches keep valid series and
add an `errors` map, request-level failures still reject, and an all-invalid
batch keeps the old rejection with per-key detail in the error data.
Pull-request CI41468164541 passes 8/8, exact merge CI41469995167 8/8,
release41473382220 10/10 and Docker41474774363 2/2. Both architectures of the
assets and images verify; OC424 upgrade9/9 passes and the 13 registered
clients (owner-confirmed after v1.7.21) keep byte-identical UUID/token rows.
Fresh encrypted pre/post backups have matching OC424-root and executor
copies; the MAC-WAN incoming copy and isolated restore drills are deferred by
a MAC-WAN SSH reachability gap. Owner UI, real incident receipt and
independent-media recovery remain unverified. This does not complete v1.8 or
the deferred 200-node work. The owner's locally staged `SAO-Nekomari` theme
still needs its `costPremiums` sync verified. See
[`OPEN-WORK.md`](./OPEN-WORK.md) and [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous bounded delivery: v1.7.21 (2026-11-02 approximately 22:13
Asia/Shanghai).** `backup_age`/`backup_ok` load rules evaluate end to end
with explicit semantics and the unsupported `temp` option is removed; the
production rule set contains no dormant `backup_*`/`temp` rules. Exact merge
CI41454470023 passes 8/8, release41454839939 10/10 and Docker41457061876 2/2.
Published provenance, dual-platform images, released-binary load-rule browser
cases, fresh encrypted pre/post recoveries, OC424 upgrade9/9 and all 14 fresh
CPU/uptime reporters pass; the 14 registered clients keep byte-identical
UUID/token rows across the switch. Owner UI, real incident receipt and
independent-media recovery remain unverified. This does not complete v1.8 or
deferred 200-node work. Investigate SAO quota field and missing/rollover
semantics separately before changing traffic presentation; provider accounting
is not established. See [`OPEN-WORK.md`](./OPEN-WORK.md) and
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous bounded delivery: v1.7.20 (2026-11-02 approximately 19:51
Asia/Shanghai).** Load-rule edits preserve explicit zero baseline floors,
validate inputs and report save errors; concurrent refreshes preserve the
newest state. Exact merge CI41437154107 passes 8/8, release41438202648 10/10
and Docker41439178485 2/2. Published provenance, dual-platform images, isolated
MAC-WAN browser tests, fresh encrypted recovery, OC424 upgrade9/9, public28/28
and all 14 fresh CPU/uptime reporters pass. The owner confirmed the current
node changes. The daily backup through the new route and a later automatic
health report after this switch succeeded. Owner UI, real incident receipt and
independent-media recovery remain unverified. This does not complete v1.8 or
deferred 200-node work. Investigate SAO quota field and missing/rollover
semantics separately before changing traffic presentation; provider accounting
is not established. See [`OPEN-WORK.md`](./OPEN-WORK.md) and
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous bounded delivery: v1.7.19 (2026-10-31 approximately 03:45
Asia/Shanghai).** The SLA page labels the existing observed-span coverage and
shows first/last buckets without presenting ping gaps as node downtime. Server
arithmetic and API fields remain unchanged; full-window semantics remain open.
Exact merge CI41114880987 passes 8/8, release41116050542 10/10 and
Docker41117063818 2/2. Published panel/Agent Linux provenance, dual-platform
image identities, MAC-WAN isolated browser tests, fresh encrypted recoveries,
OC424 upgrade9/9, public27/27 and all 13 fresh CPU/uptime reporters pass. The
next daily backup through the new route, owner UI, actual incident receipt and
independent-media recovery remain unverified. This does not complete v1.8 or
the deferred 200-node work. See [`SLA-COVERAGE.md`](./SLA-COVERAGE.md),
[`OPEN-WORK.md`](./OPEN-WORK.md) and [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous bounded delivery: v1.7.18 (2026-10-30 approximately 22:34
Asia/Shanghai).** Administrator-only read-only previews explain current saved
load/ping rules without modifying state or sending alerts. Unsupported
`temp`, `backup_age` and `backup_ok` remain separate work. Candidate/merge CI,
release, isolated browser/API verification, encrypted recovery and OC424
continuity pass. Preview is not real notification delivery or the whole v1.8
test-button acceptance. See [`ALERT-RULE-PREVIEW.md`](./ALERT-RULE-PREVIEW.md).

**Previous delivery: v1.7.17 (2026-10-30 approximately 17:06
Asia/Shanghai).** Offline alerts now respect both grace and maintenance when
their boundaries cross, and reconnects cancel pending outages. Candidate/merge
CI, release, dual-architecture artifacts, MAC-WAN isolated published-binary
testing, fresh encrypted recoveries and OC424 acceptance pass. The in-memory
deferred queue is not restart-durable; real remote alert receipt remains
unverified. This does not complete the alert-rule test button or v1.8. See
[`OFFLINE-MAINTENANCE-GRACE.md`](./OFFLINE-MAINTENANCE-GRACE.md),
[`OPEN-WORK.md`](./OPEN-WORK.md) and [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous delivery: v1.7.16 (2026-10-30 approximately 15:56 Asia/Shanghai).**
Repeated forecast input refusals are bounded by node/category while real store
errors remain unsuppressed. Exact merge CI41021022614 passes 8/8,
release41021806313 10/10 and Docker41022572275 2/2; published-binary scheduled
logging, OC424 upgrade9/9, public27/27, scoped forecast13rows and 13 fresh
CPU/uptime reporters pass. Fresh pre/post archives restore on MAC-WAN; the post
comparison retains 12 selected histories. The next daily backup via the new
route, real alert receipt, independent-media restore and owner UI remain
unverified. This does not complete v1.8 or deferred 200-node work. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and [`OPEN-WORK.md`](./OPEN-WORK.md).

**Previous delivery: v1.7.15 (2026-10-30 approximately 15:12 Asia/Shanghai).**
Traffic forecasts refuse missing/decreasing directions and exclude backing
buckets crossing a billing-cycle start. Unknown usage is no longer shown as
zero. Exact push CI41016555952 passes 8/8, release41017359338 10/10 and
Docker41018148539 2/2; published-binary forecast6/6, OC424 upgrade9/9,
public27/27, scoped forecast13rows and all13 fresh CPU/uptime reporters pass.
Fresh pre/post encrypted archives recover on MAC-WAN; the post recovery
preserves 12 selected metric histories. The owner-added QWRT node is included
in the then-current 13-client baseline, which differs from the earlier 13. The
new proxy's automatic health timer passes, but its next daily backup, actual
alert receipt, independent-media restore and owner UI remain unverified. This
does not complete v1.8 or the deferred 200-node work. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and [`OPEN-WORK.md`](./OPEN-WORK.md).

### Previous checkpoint (2026-10-29)

**Operational supersession:** OVH is relinquished; the owner intentionally
removed its node, leaving a 13-node baseline. MAC-WAN now receives encrypted
backups and sends health reports; fresh archives pass isolated 13-node
recovery and have a second online-host copy. Its first scheduled daily backup
succeeds on 2026-10-29. Independent-media recovery, actual incident delivery
and OVH plaintext-disk sanitization remain unverified. See [`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md)
and [`OVH-RETIREMENT-2026-10-28.md`](./OVH-RETIREMENT-2026-10-28.md).
The OVH/14-node release records below describe their original dates.

At 11:42 Asia/Shanghai, after the successful 13-node v1.7.14 rollout check,
`VT01 | vps.taxi` is offline and the other 12 nodes are reporting. Its last
persisted sample is 11:26:18.909; SSH banner checks time out. All 13 nodes
report again at 12:15-12:17 without an action here, but VT01 is stale again at
12:20, last sample 12:17:22.908. The cause is unknown and no node or Agent has
been changed. See [`OPEN-WORK.md`](./OPEN-WORK.md).

**Prior delivery: v1.7.14 (2026-10-29 approximately 11:12 Asia/Shanghai).**
The session-only Performance profiles page adds sampled default-theme disk
and memory-cache history. Candidate CI40807334416 8/8, exact merge CI40808023833
8/8, release40808682926 10/10 and Docker40809339436 2/2 pass. The published
binary passes isolated MAC-WAN browser checks. Fresh 13-node pre/post encrypted
recovery, OC424 upgrade9/9, public27/27, scoped forecast13rows and all13 fresh
CPU/uptime reporters pass; retention-aware comparison finds no missing in-window
or changed selected archived rollups. This is not complete v1.8, an owner UI
session or an independent-media restore. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.13 (2026-10-29 approximately 09:46 Asia/Shanghai).**
The existing session-only Performance profiles page adds database-pool wait
interval history. Exact CI40722073534 8/8, same-tree merge CI40723135889 8/8,
release40800943975 10/10 and Docker40801663163 2/2 pass. MAC-WAN verifies
the published binary in isolated synthetic browser/auth scenarios and recovers
the current13-node pre/post ciphertext. A row-level repeat retains the selected
uptime/panel/pool rollups; the first post-boot count assertion failure was not
reproduced or explained. OC424 upgrade9/9, public27/27, scoped forecast13rows
and all13 fresh CPU/uptime reporters pass. This is not complete v1.8, an owner
UI session or an independent-media restore. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.12 (2026-10-28 23:10:34 Asia/Shanghai).** Container
mount logging no longer claims persistence based on a mountinfo path and warns
on anonymous-volume-like paths under custom roots. Exact CI40708356223 8/8,
same-tree main CI40709676910 8/8, release40710985497 10/10 and
Docker40712289115 2/2 pass. OVH verifies four isolated published-image mount
cases; MAC-WAN recovers pre ciphertext with v1.7.11/v1.7.12 and post with
v1.7.12, retaining uptime and panel history. OC424 upgrade9/9,public27/27,
scoped forecast14rows and all14 fresh CPU/uptime reporters pass. Independent
media and owner-session acceptance are not claimed. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.11 (2026-10-28 22:19:47 Asia/Shanghai).** The existing
session-only Performance profiles page adds RSS, heap and goroutine history,
one bounded part of v1.8, with independently configurable one-day defaults and
unknown gaps. Exact CI40668605937 8/8, same-tree merge CI40669574427 8/8,
release40670453345 10/10 and Docker40671399212 2/2 pass. OVH verifies the
published binary in isolated browser/auth/restart checks; MAC-WAN recovers
fresh pre ciphertext with v1.7.10/v1.7.11 and post with v1.7.11, preserving
uptime and panel rollups. OC424 upgrade9/9,public27/27,scoped forecast14rows
and all14 fresh CPU/uptime reporters pass. No owner-session or independent-media
restore is claimed. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.10 (2026-10-28 17:23:20 Asia/Shanghai).** Completely
empty GeoIP country results use a one-hour rather than 48-hour process cache;
valid or partial results, errors and providers are unchanged. Exact CI40660304364
8/8, same-tree merge CI40661304807 8/8, release40661328099 10/10 and
Docker40662206501 2/2 pass. OVH tests the published binary against a local fake
upstream; MAC-WAN recovers fresh pre ciphertext with v1.7.9/v1.7.10 and post
with v1.7.10. OC424 upgrade9/9,public26/26,scoped forecast14rows and all14
fresh CPU/uptime reporters pass. No owner-session or independent-media restore
is claimed. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.9 (2026-10-28 16:34:31 Asia/Shanghai).** The existing
session-only performance page reports last-observed built-in theme disk-cache
state and whether the memory fallback loaded; no historical sampling is
claimed. Exact CI40655268852 8/8, merge CI40656067694 8/8,
release40656102364 10/10 and Docker40656768684 2/2 pass. The published binary
passes isolated OVH browser/auth checks; fresh encrypted pre recovery passes
under v1.7.8/v1.7.9 and post recovery under v1.7.9 on MAC-WAN. OC424
upgrade9/9, public26/26, scoped forecast14rows and 14 fresh CPU/uptime reporters
pass. Owner UI acceptance and independent-media recovery remain separate. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.8 (2026-10-28 15:42:01 Asia/Shanghai).** The new
same-shell node uptime history records last positive valid readings with a
one-day default retention, no backfill and no reboot inference. Exact
CI40649551718 passes8/8, release40650315129 10/10, Docker40651006736 2/2;
OVH published-binary report/permission/browser tests pass. Fresh MAC-WAN pre
and post ciphertext restores under both pinned v1.7.7/v1.7.8, preserving the
post-upgrade uptime rollups without reclaim. OC424 upgrade9/9, public24/24,
scoped forecast14rows and all14 fresh CPU/uptime reporters pass. No Agent,
schema, credential, permission or schedule change. Independent-media restore,
production owner UI acceptance and real incident delivery remain open. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.7 (2026-10-28 14:30:19 Asia/Shanghai).** Missing/invalid
paid-node expiry is neutral and localized, preserving actual countdowns and the
shared theme. The fetch-abort test synchronizes with handler arrival; no runtime
fetch change. Exact CI40642445800 passes8/8, release40643116847 10/10 and
Docker40643699302 2/2. Ten actual embedded-admin scenarios pass on the attested
published binary on OVH. Fresh MAC-WAN pre pinned-v1.7.6/v1.7.7 recovery takes
8.25/9.42s and post-v1.7.7 takes7.81s without `ANALYZE`. OC424 upgrade9/9,
public23/23,scoped forecast14rows and all14fresh reporters pass. No schema/API,
auth/Agent/dependency/credential change. First actual scheduled nightly backup
is independently observed today; independent-media and real incident delivery
remain open. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Prior delivery: v1.7.6 (2026-10-27 21:25:17 Asia/Shanghai).** The dsh review
finds three recovery placeholders supplied with five arguments, rejected by
actual MySQL/PostgreSQL, and a preexisting MySQL fractional parent-division
defect. Both are fixed while preserving v1.7.5's series-driven SQLite startup
optimization. Exact CI40506697515 passes 8/8, release40507767971 10/10 and
Docker40511319737 2/2. Published-binary actual SQL install/recovery, OVH 6/6,
fresh MAC-WAN pre old/new and post new encrypted recovery, OC424 upgrade9/9,
public23/23 and scoped forecast14rows pass. No schema, auth, Agent, frontend or
dependency change; no production `ANALYZE`. See
[`DSH-REVIEW-2026-10-27.md`](./DSH-REVIEW-2026-10-27.md).

**Adjusted active objective (owner-authorized):** close v1.7's actual handoff and
remaining operational gates, then continue independently verified v1.8 observability/
correctness batches. The full v1.8-v2.1 roadmap is not one continuous task.
All 200-node work remains deferred, preserving its original limits and 26 failed
reports. Publication is not proof that every roadmap exit criterion passed.

**Historical v1.7.14 delivery:** OC424 served v1.7.14/7f94561 at `nekomari.orderly2233.org`, healthy/
restart0, after exact-source CI 8/8, release 10/10, Docker 2/2 and upgrade check 9/9.
Both Linux assets pass checksums/tag/source/workflow attestations; both image
architectures identify exact source. Public checks27/27 and scoped forecast13rows
pass; the earlier v1.7.4 bounded live SLA reads are dated evidence, not rerun
for v1.7.14. The owner approved Pi's earlier addition and later intentionally
removed OVH; the baseline was then 13 clients. All 13 reported during the
upgrade acceptance and briefly after the intermittent VT01 disconnect recorded above.
UUIDs/tokens/Agent services are unchanged. The existing tools and new uptime page
retain shared in-panel navigation. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

Scoped keys, history/audit bounds, report/queue invariants, session-only token
rotation and encrypted-backup tooling are published. The one old global key
migrates to 30-day `nodes:read`; no live Agent token is rotated. Generic token
edit/import restrictions are owner-accepted. During the earlier v1.7.0 cutover,
Hermes's gateway was paused and resumed with three references directed to the metadata-only CLI;
the owner-configured scoped key now matches only `nodes:read` + `nodes:write`
and passes actual disposable CLI create/edit/read/remove. Original13 metadata is
unchanged at that handoff; Pi's later authorized addition is preserved after
the owner's intentional OVH removal. The owner selects365days to2027-10-27 13:38:02
Asia/Shanghai, not the suggested90; no silent rotation. Other runtime callers
are not fully inventoried. v1.7.14 does not restart Hermes or any Agent.

**Historical backup delivery:** OC424 has only public recipients; MAC-WAN receives encrypted
backups and sends health reports. Its 03:30 UTC daily timer retains 14 scheduled
ciphertext pairs, and its first scheduled daily run succeeds on 2026-10-29.
The then-current 13-node pre ciphertext recovers under pinned v1.7.13/v1.7.14 and post
under v1.7.14, without production `ANALYZE` or reclaim. Separate release copies are
outside automatic pruning; both pre/post ciphertexts also have matching online
executor copies. All old plaintext/local rollback assets are kept. The owner
reports downloading the offline identity copy; independent-media restore is
not claimed. Online same-UID Hermes/root/Docker exposure remains explicit.
No unattended decrypt scheduler or production RPO/RTO/SLO acceptance is implied.
The first nightly trigger observed on 2026-10-28 was for former OVH, not MAC-WAN.

**Historical next bounded actions (v1.7.14):**

1. dsh records the owner's history/audit/API-key UI acceptance as closed; no
   new owner session is performed in this review, nor is that acceptance
   extended to future versions. Private key handoff and disposable
   create/edit/read/remove have passed; reviewed Hermes CLI
   metadata writes may resume. No admin session/token-read/exec/update privilege is given
   to Hermes. See [`HERMES-NODE-CLIENT.md`](./HERMES-NODE-CLIENT.md).
2. Preserve evidence of MAC-WAN's first scheduled encrypted backup and its
   subsequent health report, document independent-media recovery separately,
   and retain all old recovery copies until an explicit
   deletion policy. Automated restore harness/real manual restores exist, but
   scheduled decryption and measured RPO/RTO remain separate. v1.7.3 health/
   heartbeat alerts are delivered.
3. Continue one bounded correctness or observability change at a time, with
   exact candidate CI, safe backups and OC424 acceptance. The first completed
   batch is the compatible v1.7.1 forecast-boundary patch, not a full v1.8 feature release.
   The next completed batch is v1.7.2 GeoIP configuration safety/hot reload:
   focused lifecycle races,exact CI,8/8 isolated OVH real-Panel groups,
   fresh14-node old/new encrypted recovery and OC424 deployment pass. See
   [`GEOIP-RELOAD.md`](./GEOIP-RELOAD.md).
   Do not bundle fleet privilege/platform changes or 200-node work.
   v1.7.3 backup freshness/heartbeat alerts are delivered with restricted
   metadata-only SSH reporting and existing Panel notification delivery. Exact
   CI/publication, six real OVH synthetic groups, 14-node recovery/continuity,
   installed service and initial/later recurring health checks pass. First actual
   nightly backup is now verified2026-10-28; live Telegram delivery is separate. See
   [`BACKUP-HEALTH.md`](./BACKUP-HEALTH.md).
   v1.7.4 SLA task-generation normalization is delivered: unique chronological
   measured buckets before loss/latency/incidents/maintenance; focused races,
   exact CI/publication, 6/6 OVH synthetic groups, 14-client old/new-image recovery
   and OC424 acceptance pass. Bounded live SLA reads cover 14 nodes/58 tasks;
   11 independent task-level bucket comparisons pass, with no multi-generation
   task in that selected live window. Synthetic fixtures verify the overlap case.
   The separate span-based
   coverage definition remains open. Existing backup-health recurring checks now
   succeed; first nightly backup is now observed, live incident delivery is not.
   The subsequent v1.7.5 SQLite recovery-startup fix removes the need for
   scratch `ANALYZE`; v1.7.6 fixes SQL backend compatibility and adds real
   MySQL/PostgreSQL CI. Actual published binaries and fresh encrypted restores
   pass. Old v1.7.4 restores still need the documented workaround. See
   [`METRIC-RECOVERY-STARTUP.md`](./METRIC-RECOVERY-STARTUP.md) and
   [`SLA-GENERATIONS.md`](./SLA-GENERATIONS.md).
   v1.7.7 closes the small nullable-expiry UI gap and test arrival race.
   v1.7.8 adds and deploys node uptime history as a partial v1.8 observability
   milestone, not reboot counts or a completed v1.8 release. Release, encrypted
   recovery and OC424 continuity gates pass; owner UI acceptance remains
   separate. See [`UPTIME-HISTORY.md`](./UPTIME-HISTORY.md).
   v1.7.9 adds session-only current theme-cache/fallback diagnostics; this is
   not self-metrics history or a complete v1.8 observability release. See
   [`THEME-CACHE-DIAGNOSTICS.md`](./THEME-CACHE-DIAGNOSTICS.md).
   v1.7.10 fixes the empty-country GeoIP cache lifetime with bounded upstream
   retries and no stored data or provider changes; see
   [`GEOIP-EMPTY-COUNTRY.md`](./GEOIP-EMPTY-COUNTRY.md).
   v1.7.11 adds private panel RSS/heap/goroutine trends with independent
   retention; restart counting and full v1.8 remain separate. See
   [`PANEL-HISTORY.md`](./PANEL-HISTORY.md).
   v1.7.12 corrects misleading container data-mount persistence logs with
   custom-root published-image and real OC424 bind-mount verification; see
   [`DATA-MOUNT-WARNING.md`](./DATA-MOUNT-WARNING.md).
   v1.7.13 adds interval-based database pool wait history; see
   [`PANEL-POOL-HISTORY.md`](./PANEL-POOL-HISTORY.md).
   v1.7.14 adds sampled default-theme cache history; see
   [`THEME-CACHE-HISTORY.md`](./THEME-CACHE-HISTORY.md).

v1.7 is released/deployed, **not unconditionally exit-complete**: remaining
caller inventory, independent-media recovery, live incident delivery and
stronger restore-drill policy remain open in
[`OPEN-WORK.md`](./OPEN-WORK.md#v17-release-readiness-2026-10-28).
v1.7.14->v1.7.13 needs the pinned prior compose/image (keeping the health opt-in/state),
preserving current DB data and all13nodes. Fresh per-DB WAL-safe snapshots/compose
are retained in `rollbacks/v1.7.14-20261029T031202Z-ae0f955d`; they do not claim
cross-DB atomicity. Manual reclaim on v1.7.13 and older deletes theme history;
v1.7.12 and older deletes pool history;
v1.7.10 and older deletes panel history; v1.7.7 and older deletes uptime history, so
retain and verify the fresh post-upgrade ciphertext before downgrade or reclaim.
Across credential migration to v1.6, rollback needs the old binary and pre-upgrade
DB, not an image-only downgrade; frozen-writer/failure-preservation instructions
are retained with the paired local snapshots.

The active app goal covers selecting bounded work and continuing delivery, not
a declaration that the long-term roadmap is done. OC424 remains the
real acceptance host; MAC-WAN is the current backup and isolated-test host.
OVH is relinquished and no longer trusted. Only
owned disposable downloads/fixtures are cleaned; unchanged broad local suites
are not rerun. Earlier source-batch checks remain in their dedicated guides,
changelog and retained exact-source CI.

## Agent probe lean (2026-12-10, in progress)

An audit of what the Agent costs the host it runs on and the targets it probes
measured ten first-level targets (evidence: `.runtest/lean-2026-12-10/REPORT.md`,
not published). The result that drives the order: the Agent is already small on
its own host (710 us per report, 0.001 % CPU for wakeups), and the waste is on
the **probe target** — an HTTP probe downloads the whole body (102,539 B per
probe on a 100 KiB page) and the panel dispatches one probe per task rather than
per target.

| Step | Scope | State | Gate |
|---|---|---|---|
| G7 | `http_probe_method` (head/range) on a task, HEAD falls back to one GET on 405/501 | `feat/probe-lean-g7-g10`, PR #223, CI 9/9 | unit + RPC round-trip + real-Agent e2e; 24 h canary on OC424 |
| G10 | `--dns-cache-ttl` on the Agent (TTL + in-flight dedupe, failures never cached) | same PR | 600 -> 10 queries per 300 lookups |
| G8 | new tasks default to one probe attempt instead of three | `feat/probe-lean-g8` | default assertion + panel copy states the cost |
| G9 | one probe per target (merge tasks), dispatch jitter | not started | needs the panel's `pinnedDispatch` admission semantics |
| G1/G3/G5/G6 | host side: static-field caching, getdents, allocation and payload cuts | not started | each is measurable on its own; none changes the wire |
| G2/G4 | GPU spawn frequency, memory ceiling | deferred | needs a host with a card / a 1 GB node |

Rules for every step: additive and opt-in; an empty field and an old Agent keep
byte-identical behaviour; no panel or Agent reaches the fleet until its gate and
its canary pass. `docs/OPEN-WORK.md` is the live list; this table only fixes the
order and what each step must prove.

## Stability and quality targets

| Area | Metric | Current baseline | Target | When / how measured |
|---|---|---|---|---|
| Panel availability | monthly uptime (external probe) | not formally tracked | **99.9%** (≤43 min/month), planned maintenance excluded | `deploy/panel-probe.sh` every minute + incident log |
| Panel errors | 5xx / ERROR rate | 0 in recent checks | **< 0.1%** of requests, no repeating ERROR class | reverse proxy/panel logs, daily review |
| API latency | p95 / p99 for common RPCs | not formalized | **p95 < 300 ms, p99 < 1 s** | panel metrics or access-log histogram |
| Dashboard UX | LCP on a cold visit | not formalized | **< 2.5 s** on a 10 Mbps link | Lighthouse/CI browser run |
| Panel memory | RSS p95, post-warmup growth | ~103 MiB | **< 256 MiB**; < 1 MiB/day drift after warmup | cgroup/RSS samples, 7-day window |
| Agent memory | RSS p95 per node | 16–25 MiB | **< 40 MiB**; no monotonic growth over 30 days | `deploy/agent-footprint.sh` weekly |
| Agent disk | directory size per node | 9–39 MB after pruning | **≤ 50 MB**, one rollback binary, ledger ≤ 1 MB/interface | backup/footprint script |
| Fleet freshness | nodes reporting within 2 min | 12/12 | **≥ 99.5%** of node-minutes | panel last-report timestamps |
| Upgrade success | panel + agent rollouts reaching target | 12/12 last rollout | **≥ 99%** first attempt; **100%** eventually | rollout outcomes + version counts |
| Rollback | time to restore previous known-good | not exercised this quarter | **< 5 min** panel, **< 15 min** agent | quarterly drill |
| Backup | RPO / RTO | MAC-WAN first daily trigger and later health report pass; independent-media restore and measured RPO/RTO pending | **RPO ≤ 24 h, RTO ≤ 30 min**; restore check monthly | MAC-WAN backup log + restore drill |
| Data integrity | `quick_check` result | ok | **100% pass** at startup/daily; monthly full `integrity_check` | startup/daily logs |
| Security | sensitive operations gated | API keys exempt, token read now gated | **100%** of sensitive methods require step-up or a scoped key | `sensitiveMethodsAllowlist` + tests |
| Dependencies | known critical/high CVEs | scan green | **0 critical**, high fixed within 7 days | CI vulnerability scan + Dependabot |
| Delivery | CI first-pass success / flaky tests | not tracked | **≥ 95%** first-pass; **< 2%** flaky | GitHub Actions history |
| Capacity | supported nodes | 12 | **50** by v1.8, **200** by v2.0 | load test with synthetic agents |

## Feature backlog by priority

### P0 — security and data integrity (v1.7)
- API-key scopes, rotation, audit attribution and a policy for step-up on `exec`/`roll`.
- Rotation API + UI for client tokens; no direct SQLite edits.
- Encrypted off-host backups + documented key management.
- Input ceilings (`getRecords` hours, `getLogs` limit/offset).
- `v2EventQueues` cleanup on client removal; report clamping.
- Secrets-at-rest plan (session token / 2FA secret); implement by v2.0.

### P1 — observability and correctness (v1.8)
- uptime/restart-count metric (uptime history ships in v1.7.8; reboot
  counting remains open); panel self-metrics history and export — **history and
  export delivered**: panel self-metrics are stored, and `/metrics` exports them
  (with node metrics) in Prometheus text format.
- Backup freshness/agent-offline alerts with a test button.
- SLA tag-generation dedupe, coverage definition, forecast boundary fixes.
- Automated restore drill (monthly), second backup destination.
- 50-node capacity and memory test.

### P2 — operator features (v1.9)
- cost forecast (blocked on the owner's sanitized tariff semantics).
- roles (viewer/operator/admin) — delivered end to end. The scoped API-keys UI was already shipped and had been mis-listed as outstanding.
- frontend budgets (entry gzip is over target; no request-count assertion exists), raw-HTML locale hardening, screen-reader pass.
- Shipped and no longer P2 work: metric/record CSV export, exec-result history, timezone labels, TerminalDialog focus trap.

### P3 — agent/platform (v2.0)
- non-root default and capability strategy for ICMP; Windows/macOS support.
- single protocol module and migration policy; updater/rollback hardening.
- 200-node benchmark; optional HA/read replica; marketplace signing.

## Release and verification process

1. Branch + PR; CI must be green (ubuntu/windows, frontend, panel smoke, deploy scripts,
   workflow contracts, vulnerability scan).
2. Remote build on BERO (Go + frontend) and two-build comparison; update embedded archive.
3. Tag creates SBOM/provenance assets; Docker multi-arch image published.
4. Canary the panel on OC424: backup → digest-pinned deploy → `panel-upgrade-check.sh` 9/9
   → auth smoke.
5. Agent rollout: one node first, then 10%, then 100%; targets cleared afterwards; watch
   version counts and error logs for 24 h.
6. Record backup path, image digest, check output and rollback line in
   `docs/DEPLOY-OC424.md`.
7. Monthly SLO review: availability, errors, fleet freshness, backup age, upgrade success,
   memory trend.

**Compatibility policy:** within `v1.x`, RPC methods and protocol fields stay
backward-compatible; new fields are optional and old panels/agents keep working. Removing or
changing a field requires a two-minor deprecation window and a migration note. `v2.0` is the
first allowed breaking release.

## Risks and mitigations

| Risk | Impact | Mitigation / milestone |
|---|---|---|
| Global API key compromise | Full panel and fleet control | Scopes/rotation and step-up policy (v1.7); audit attribution already added |
| Unencrypted OVH backup | Token/notification secrets exposed | Encrypt with `age`/`gpg` + key management (v1.7) |
| Alpine/OpenRC service left down after update | Node silently offline | Installer now writes `supervise-daemon`; verify respawn in rollout; monitor fleet freshness (v1.6.25+) |
| Non-root ICMP unavailable | False packet loss | Capability strategy and pilot migration (v2.0); keep root fallback documented |
| Protocol copies drift | Silent data loss | Contract test added (v1.6.25); consolidate module (v2.0) |
| Single maintainer / bus factor | Slow fixes | Documented runbooks, CI gates, reproducible releases; keep scripts in repo |
| Backup only on one provider | Correlated loss | Second destination decision (v1.8) and multi-region copies (v2.1) |
| Feature creep before hardening | Regressions in auth/data paths | This roadmap's P0/P1 order; no feature release before v1.7 exit criteria |

## Non-goals

- Multi-tenant SaaS or per-customer isolation.
- A general-purpose Prometheus/Grafana replacement.
- Native mobile apps.
- Storing raw high-frequency metrics indefinitely; rollups and retention remain the model.
- Supporting arbitrary untrusted plugin/theme code with host privileges.
