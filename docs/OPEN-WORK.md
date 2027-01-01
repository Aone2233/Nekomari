# Open work

**This is the live list.** It is the only document in `docs/` that claims to say what is
still open; every other one is a dated record of a moment. If you are looking for "what
is left", read this file and nothing else. The long-term version plan (features, SLOs and exit criteria) is [`LONG-TERM-PLAN.md`](./LONG-TERM-PLAN.md).

Rewritten 2026-10-13, after [`IMPROVEMENT-AUDIT-2026-10-13.md`](./IMPROVEMENT-AUDIT-2026-10-13.md).
That audit found the reason this file had stopped being usable: the complete open list
had been delegated to `docs/audits/2026-10-01/FINDINGS-STATUS-2026-10-01.md` — a frozen
snapshot that was already wrong on four findings within days — while `ROADMAP.md`,
`DEPLOY-OC424.md` and this file each still presented their own superseded state as
current. Three tables, none of them live.

What changed on 2026-10-13 is in `CHANGELOG.md` under `[Unreleased]`; the audit document
holds the evidence and the acceptance criteria for each item. This file is the list.

**v1.8.27 (2026-12-21): closed at both ends — panel and all 20 registrations.** The
[panel cutover](./DEPLOY-OC424.md#v1827-cutover-2026-12-21-utc) passed `panel-upgrade-check.sh`
9/9 with zero restarts and zero ERROR lines, and the badge answers `200 image/svg+xml` on the
private site while `/metrics` stays `401`. **One node proved the Agent half on production:**
`BERO HOST | 建站机` was upgraded at `11:12:06` and its next report carried
`traffic_up: 8,369,709,849` (7.795 GiB) with `quality: {cgroup: unknown, traffic_cycle: ok}` —
the same number the panel had been storing and refusing to publish. **All 20 registrations are on
v1.8.27**, and each one's cycle total appeared on its first report after the restart; the rollout
routes and what each needed are in
[DEPLOY-OC424](./DEPLOY-OC424.md#v1827-cutover-2026-12-21-utc).

**The billing-cycle total is published only for an explicit marker.**

- **Closed 2026-12-24: 19 of 20 nodes publish a cycle total, and the twentieth is `disabled`.** The
  panel publishes `traffic_up`/`traffic_down` only for `quality["traffic_cycle"] == "ok"`, and until
  v1.8.27 the Agent never sent that value — it deletes the key on success — so this item read "every
  node still reports `traffic_up: null`" for as long as any node was behind. All twenty moved to
  v1.8.27 on 2026-12-21, and `common:getNodesLatestStatus` now reports the field for nineteen of them;
  the one null is `HKHKT | shlii` with `"disabled"`, which is configuration. Measured through the
  API rather than from a database copy, because a key could not reach the methods until v1.8.29.
  The defect record it came from is in
  [TRAFFIC-ACCOUNTING](./TRAFFIC-ACCOUNTING.md#the-same-shape-a-third-time-one-key-two-conventions-2026-12-21).
- **Answered: `HKHKT | shlii` is `"disabled"` on v1.8.27, so it has no `--month-rotate` and no
  billing cycle to publish.** Its `traffic_up` stays `null` by configuration, not by failure — the
  distinction the new marker exists to make. If any node ever reports `"unknown"` from here, that
  one's `net_static.json` is failing and is the node to look at.

**Where the deployment is, 2026-12-21:** panel and fleet are both on **v1.8.26**
(`cf0fe61`, image `sha256:579b8928…`); `panel-upgrade-check.sh` 9 passed / 0 failed / 0 skipped
with 0 restarts and 0 ERROR lines, and the panel database showed **20 of 20 registrations on
v1.8.26**, none behind. The cutover, the rollout and the seven routes it needed are in
[DEPLOY-OC424](./DEPLOY-OC424.md#v1826-cutover-and-agent-rollout-2026-12-21-utc). Two things this
deployment leaves open: the status badge answers `401` because the private-site gate runs before
the public `/api/badge` route (decide whether a badge is meant to be embeddable here), and
`data/backup` holds 1091.9 MB across three archives, above the 512 MB advisory —
`deploy/prune-upgrade-backups.sh` keeps the newest three. The entries below are the earlier
rollouts, kept for their evidence.

**Agent rollout to v1.8.22 (2026-12-18/19): all 21 nodes done — 20 still registered**,
each with `deploy/fleet/upgrade-agent.sh v1.8.22` over SSH or a staged install where the
node could not reach the release assets — the record, the five shapes that needed a different route
and the per-node acceptance are in
[DEPLOY-OC424](./DEPLOY-OC424.md#v1822-agent-rollout-2026-12-18-utc). Every node verified
the same five things (checksum, the new binary executing, a kept `*.pre-v1.8.22-*` backup,
the unit active, `cap_net_raw` intact), and across twenty Agent restarts **no
`system.restarts` row appeared** — the 16-character fingerprint is not read as a reboot.
`Windows-WAN` left its v1.8.7 hold the same day, upgraded in place as a `SYSTEM`
scheduled task without invoking that account's `Restricted` PowerShell.

The last node was `MAC Server | 微服务器`, which is MAC-WAN itself
(`59.66.23.138:52022` is a DNAT to `192.168.100.168`) and whose Agent is a **system**
unit with `User=root` and a root-owned binary under `/home/macos`. The operator supplied
that host's `macos` sudo password; it was piped to `sudo -S` on stdin, never written to
disk, this repository or a log, and the upgrade ran the same per-node script with the same
five proofs (`checksum ok`, the new binary executing, a kept
`*.pre-v1.8.22-20261219-090132` backup, `service: active`, `ICMP: available via raw
socket`), after which the node reported v1.8.22 at `01:01:33` UTC with
`icmp_capability=raw`.

Two rules this round produced, louder than the nodes they came from: a database pin is
**not** a substitute for an access path — the panel re-sends a persisted target only when
the node's WebSocket (re)connects (`resendPersistedAgentUpdateTargetOperation`), and a
healthy Agent socket never reconnects on its own, so the pin looks like a rollout that
silently did not happen; and `AONE` runs with `--disable-auto-update`, so a dispatch
would not have reached it either.

Two operational notes from this round, both about the *paths* rather than the nodes:
the workstation's ssh config still reaches MAC-WAN through `ProxyJump OC424`, and that is
the one route that fails (OC424 cannot reach the campus address at all, not even ICMP),
while a direct connection from this host works — intermittently, and the campus DNAT
refused port 52022 for about fifteen minutes after a burst of attempts from one source
while the panel kept reporting the node throughout, so an inbound failure there is not
evidence that the host is down; and `GLBB` is only reachable with `-o ProxyJump=QWRT`
because its vendor NAT accepts Beijing sources alone.

**One defect found while doing this, now fixed; one still open:**

- `deploy/fleet/fleet-upgrade.sh` piped `upgrade-agent.sh` into the node over stdin
  (`sudo -n sh -s`), so it **could not pass a version**, and the per-node script then
  resolved its target from `releases/latest` — still **v1.8.2**, because this project keeps
  GitHub Latest behind the fleet. Run as the comment documented it, the batch would have
  had every node download whatever Latest points at, i.e. move the fleet from v1.8.22 to
  v1.8.2. **Fixed**: the version is required, checked against `^v[0-9]+\.[0-9]+\.[0-9]+$`
  and forwarded as `sh -s -- "$TARGET"` (the only place a positional argument can come from
  when the script text itself arrives on stdin), and a missing argument or a bare `latest`
  exits 1 with a usage line instead of resolving Latest. Verified by running it: no
  argument, `latest` and `v1.8.22-rc1` each exit 1 with their message, `sh -n` is clean.
  The fleet in the entry above was moved with the **per-node** script, one host at a time,
  so no node was ever downgraded by this.
  Writing the offline contract test for it (`deploy/fleet-upgrade.test.sh`, now a CI step
  in `deploy scripts`) found a second defect in the same loop: `OUT=$(ssh ...)` followed
  by `STATUS=$?` under `set -e` meant an assignment carrying a failing status **ended the
  batch at the first node that failed**, with the nodes after it never attempted and no
  summary printed — the opposite of the "not fatal, and deliberately so" rule in the same
  function. Fixed as `STATUS=0` plus `|| STATUS=$?`; the test asserts both the forwarded
  argument and that a failing node is named while the run exits non-zero.
- Stable Agent release tracking already selects only newer eligible assets, regardless
  of the Latest label. Startup now respects `AGENT_TARGET_VERSION` as well. A panel-only
  target lives in memory and remains unknown on restart until the panel resends it.
  Use the environment setting when the pin must apply before the first connection.
- **Open, and now instrumented:** a pin on `BandwagonHost MegaBox Pro` reappeared within
  one to two minutes of each clear four times, and the v1.8.22 panel kept no record of the
  caller. The audit line that names it ships in v1.8.23, which is deployed and carries `ip`
  and `actor`; the contact was cleared at `03:17:08` after that cutover and had not come
  back by `03:24:55`, so the next write is the one to read. Measured rather than inferred:
  `SetAgentUpdateState` is the only writer of a non-empty target, the pin returned at
  `02:10:03` after a `02:08:5x` clear, and in that second the panel logged exactly one
  `POST /api/rpc2`, from `5.231.26.107` (this host), in 861 µs. What is ruled out — the
  Agent, the report and resend paths, a process on this host — plus the watcher left in
  place to record the next write, is in
  [DEPLOY-OC424](./DEPLOY-OC424.md#v1822-agent-rollout-2026-12-18-utc). Cosmetic while the
  pin names the running version, but it has to be re-cleared after each rollout or that
  node stays behind at the next release.

**Production panel (2026-12-19):** OC424 runs the pinned v1.8.23 panel (`d686d3e`,
`sha256:dd85eb2e…`); the
[cutover](./DEPLOY-OC424.md#v1823-panel-cutover-2026-12-19-utc) passed 9/9 with zero
restarts and zero ERROR lines, and it is panel-only — the Agent diff against v1.8.22 is
empty. It exists because the v1.8.22 panel wrote no audit line for a rollout call that
cleared or re-pinned a node. **20 nodes are registered**: the operator removed
`Mkcloud IPLC` at `01:38:07` and confirmed that was intended, after it had been upgraded.
The prior entry, kept for its evidence: v1.8.22 panel (`1c0e6a5`,
`sha256:fda95e84…`); the
[cutover](./DEPLOY-OC424.md#v1822-panel-cutover-2026-12-18-utc) passed 9/9 with zero
restarts, zero ERROR lines and all 21 registered nodes reporting minutes later. It had to
go first: v1.8.22 shortens both report fingerprints to 16 hex characters, and a panel
still storing 64 would have read every upgraded node as having rebooted once — the
restart counter across the switch is what shows it did not. **All 21 registered nodes were
on v1.8.22** (see the Agent rollout entry below); the last of them, `MAC Server`, needed
root on the Mac it runs on. `Mkcloud IPLC` was upgraded and then deleted from the panel at
`01:38:07`; the operator confirmed the removal was intended, and its Agent answers `401`
until that host's service is stopped — the record is in
[DEPLOY-OC424](./DEPLOY-OC424.md#v1822-agent-rollout-2026-12-18-utc). The prior entry, kept for its evidence: v1.8.20 panel (`df1ce6e`,
image digest `sha256:19193e57…`, image 61.9 MiB against 66.7 MiB); the
[cutover](./DEPLOY-OC424.md#v1820-panel-cutover-2026-12-10-utc) passed 9/9 with zero ERROR
lines, and the retired standalone URLs were confirmed 301 on the running instance. The
prior entry, kept for its evidence: v1.8.19 panel (`f4d242f`, `sha256:341e7c3a…`), the
[cutover](./DEPLOY-OC424.md#v1819-panel-cutover-2026-12-10-utc) with zero ERROR lines.
Earlier: v1.8.18
panel (`1d1932f`, `sha256:24d41359…`), 22 registrations with all of them reporting
and zero ERROR lines. Earlier: v1.8.17 panel (`42443bd`,
`sha256:8caf42f9…`); the [cutover](./DEPLOY-OC424.md#v1817-panel-cutover-2026-12-09-utc)
passed 9/9 with 22/22 Agents reporting and zero ERROR lines. The prior entry, kept
for its evidence: v1.8.16 panel (`c45d9f0`, `sha256:a8fa5030…`), the
[cutover](./DEPLOY-OC424.md#v1816-panel-cutover-2026-12-09-utc)
passed `panel-upgrade-check.sh` 9/9 with zero restarts, 22/22 Agents reporting and
zero ERROR lines. v1.8.16 is the security release for three credential disclosures
that the `viewer` tier enabled; production held one `admin` account and no viewer
or operator, so nothing was exposed. v1.8.14 added the `users.role` column. Use **21 live registrations and 13
probe definitions** (read-only count on the production database, 2026-12-18; the
earlier 23 was before the roster changed). DAL01 was sold; do not contact or re-register it. Keep the
pre-v1.8.14 archive and the previous Compose file as the rollback pair. **Still
needs an operator's signed-in check** that the roles menu and `/admin/users`
render correctly under the third-party `emerald-insights` theme — the backend and
the panel's own admin shell are verified, the theme's menu is not.

**Footprint cuts of 2026-12-20 (panel and Agent), and what is still open:**

- **The panel's 690 MiB was goja, not the panel.** `cpu-steal-monitor` held 90 days of
  samples in JS objects: 170 of the 244 MiB live heap. Its storage is now per-node per-day
  files and the reference panel went from 1,028 MB of cgroup memory to 153 MB. The patched
  `script.js` is a **local change to an installed plugin, not a repository change** — it is
  on OC424 as `/opt/nekomari/data/plugin/cpu-steal-monitor/script.js` with the previous file
  beside it as `script.js.pre-lean-20261220T123245Z` and the original history kept as
  `history.json.migrated-<ms>`. It is **carried in the repository as a patch now**
  (`deploy/plugin-patches/cpu-steal-monitor-0.2.3-on-disk-history.patch`, applied by
  `deploy/patch-cpu-steal-plugin.sh`, which refuses any source whose md5 is not the one the
  patch was cut from). A pull request was considered and dropped: the author's repository keeps
  a 275-line source layout while the installed 0.2.3 is a 407-line bundle, so a PR would be a
  354-line diff against code that does not line up. **Open:** a plugin update still needs
  `patch-cpu-steal-plugin.sh` re-run — it exits 2 rather than applying a stale patch, which is
  how the regression stays loud instead of silent. Numbers and the rollback pair are in
  [PERFORMANCE.md](./PERFORMANCE.md).
- **`/api/plugin/cpu-steal-monitor/v1/summary` over 30 days takes ~2 s** for 16 nodes
  (480 day files parsed in the JS runtime) against ~130 ms for 24 hours. Acceptable for an
  administrator page view and not for a polled endpoint; if the theme ever polls a 30-day
  window, the fix is a per-day precomputed aggregate, not a bigger cache (a cache large
  enough for the window was measured and removed).
- **Agent `lean` profile (v1.8.25) shipped, and all 20 registered nodes report it.**
  The default is a 32 MiB ceiling plus a 30% GC target, which holds **70–74% of the
  pre-v1.8.25 default's median RSS** across three independent same-window runs — inside the
  ≤80% acceptance — for under 0.2 percentage points of a CPU core. The rollout finished at
  `2026-12-20 16:27:23 UTC` with `MAC Server | 微服务器`, the last node; a read of the panel
  database then showed **20 of 20 rows on `v1.8.25` and none on `v1.8.24`**, latest report
  `16:27:58`. The fleet table in [AGENT-FOOTPRINT.md](./AGENT-FOOTPRINT.md) now describes
  this build, not the old one.
  **How the last node was reached, because it is the one path the fleet script cannot take:**
  "MAC Server" *is* `MAC-WAN` — `macbook-linux`, x86_64, Ubuntu 24.04.5, kernel 6.8.0-155,
  the same three values the panel reports — and its Agent is a **system** unit running as
  `root` out of `/home/macos`. That account has **no passwordless sudo**, so
  `upgrade-agent.sh` cannot run there, and `--disable-auto-update` rules the panel out.
  The binary was staged, hash-checked against the release (`77ac5c63…`) and swapped with the
  `.pre-v1.8.25` backup kept, then the unit was restarted through a one-shot privileged
  container with `nsenter -t 1 -m -u -i -n -p systemctl restart nekomari-agent` — note
  `-a`, the flag busybox `nsenter` does not have. The report flipped to `v1.8.25` one second
  later, which is also the proof that the restart, not just the file swap, took effect.
- **The panel runs the v1.8.25 image (2026-12-20 23:50 +08).** It was cut over from v1.8.24
  after the image was published, the temporary `GOGC: "50"` line was removed from
  `/opt/nekomari/docker-compose.yml` at the same time, and the startup log now names the code
  path: `Soft memory limit set to 921.6 MiB (90% of the 1.0 GiB detected from cgroup-v2)` and
  `GC target set to 50 (a ceiling was detected and GOGC is unset)`. Post-cutover: RSS 136 MiB,
  `anon` 129 MB, 0 ERROR lines, `/api/public` 200. Prior state, kept for its numbers: 194 MB
  with the environment variable, 145 MB after it.
- **The fleet rollout target was reached from `MAC-WAN`, not from OC424.** `megabox` and
  `HK04` were upgraded first, from OC424, with `deploy/fleet/upgrade-agent.sh v1.8.25`
  (checksum ok, backup kept, `--version` executed before the swap, service active). The rest of
  the fleet is not in OC424's ssh config, and the earlier claim that the "other 17 nodes" were
  therefore unreachable was wrong: OC424's config holds nine aliases for **three** hosts, while
  `MAC-WAN` — reached as `ssh -o ProxyJump=OC424 MAC-WAN`, and `macbook-linux` rather than the
  macOS host its name suggests — holds aliases for the whole fleet. The same mistake appeared as "what `GLOBE01` reports is unexplained": the
  operator confirms `GLOBE01` **was never registered on the panel**, so it reports nothing, and
  the absence of an agent on it is not a fault. It needs no upgrade.
  **Measured after the upgrade, with the repo's own script**: MegaBox 24.3 → **20.0 MiB**
  (84%) and HK04 ~15.2 MiB, i.e. **the lab's 70–74% does not transfer to small nodes** —
  8.6 of the 19.5 MiB on a constrained host is the binary's own pages, so there is little heap
  left to tighten. `docs/AGENT-FOOTPRINT.md` now says that instead of quoting the lab ratio
  for the fleet.
  The open question this entry used to carry — "does `lean` cost more CPU than it returns on a
  small node" — **is answered: no**. Measured with the same script on the same nodes:
  HK04 `rss` 15,112 KiB and `cpu_percent` **0.050%**, against 15.8 MiB and 0.083% before the
  upgrade; MegaBox 20.0 MiB and 0.275% against 24.3 MiB and 0.089%. One node's CPU went down,
  the other's up, both under a quarter of one percent, and neither at a level a 1 vCPU host
  notices. So `lean` stays the default everywhere, and no node needs a per-node
  `--memory-profile` override: heterogeneity for a sub-percent trade would be worse than the
  trade. **Closed:** the remaining nodes followed the same day and the fleet is 20 of 20 —
  see the `lean` entry above for the last one.
- The earlier arithmetic, kept because it was wrong once: probed from OC424 on 2026-12-20, its
  nine ssh aliases reach **three** distinct hosts —
  `megabox`/`US08`/`BWG08` report the same pid and start time, `HK04`/`HYTRON04` likewise,
  and `GLOBE01` is a separate Alpine/openrc box; `riven-gen2` times out and `LCKD` refuses the
  port. The other nodes are not in that config at all, so a sweep there is worth ~18 MB, not the
  fleet. Do not repeat the arithmetic error this entry originally carried (it said eleven).

**Agent probe lean (2026-12-11):** the six changes from this audit were merged
into `main` (`a62a18a1`) as unreleased work on top of the v1.8.20 tag.
**v1.8.21 released them and the fleet now reports that version** — see the
rollout entry below; v1.8.13–v1.8.20 were panel-only releases.

| Step | Merged as | What landed, with its measurement |
|---|---|---|
| G7 | `6c35de54` (#223) | `http_probe_method` on a task: `head`/`range`, empty = legacy GET; HEAD falls back to exactly one GET on 405/501 and a 404 does not; `method`/`fallback` ride the wire. 100 KiB page: **102,539 B → 139 B per probe (737×)**, i.e. 8.9 GB/month → 12 MB/month per target per node at a 30 s interval. |
| G10 | `6c35de54` (#223) | `--dns-cache-ttl` (off by default): TTL plus in-flight dedupe (200 concurrent probes otherwise issue 200 lookups), failures never cached. 5 names × 60 probes: **600 queries → 10**. |
| G8 | `138c97a3` (#224) | A new task defaults to **one** probe attempt (was three); the form states that N attempts make the target write its response N times per cycle. Existing rows keep their stored value. |
| G1 | `cbdfede3` (#225) | Static CPU identity, boot id and the mount table are cached; RAM, swap and the detail fields share one `/proc/meminfo` parse. Report: **728,628 ns / 2,078 allocs → 233,838 ns / 824 allocs** on the audit host, and **1,799 µs / 2,522 → 686 µs / 369** on OC424 (arm64). |
| G2 | `fdc8ed58` (#227) | The GPU poll runs at most once per 30 s (failures cached too), the basic-info identity is memoised per process, and `--query-gpu` is tried before the XML path. Basic-info spawns: the independent re-check measured **4 per upload on OC424** (`lspci`, `pveversion`, `systemd-detect-virt`, `uname`) — 12 in a 150 s window at a 1-minute info interval, against 4 for main (first upload only); the earlier "3 per upload" missed `pveversion`, which does fire on a host that looks like Proxmox. nvidia-smi: **125 ms → 23 ms** per call on an RTX 5070 Ti. |
| G3 | `874c3d13` (#228) | Pooled `getdents` process count: **5,000 processes 2.94 ms / 10,033 allocs → 1.41 ms / 3 allocs**, 290 real processes 350 µs → 209 µs; **200 mounts 539 µs / 579 allocs → 21 µs / 28**. The re-measurement is written up in `docs/AGENT-FOOTPRINT.md`. |

- **G11 — done, ships in v1.8.22.** The three per-report /proc parsers
  (`/proc/meminfo`, `/proc/net/sockstat`, `/proc/net/dev`) read into one pooled
  buffer and scan bytes instead of `bufio.Scanner` + `strings.Fields`, and
  gopsutil's per-interface structs are gone from the report path (with a fallback
  when `/proc/net/dev` cannot be read). On production hardware the report went
  from 65,656 B / 356 allocations to 22,697 B / 146, and meminfo from 121
  allocations to 9; the report's own time falls 10 %, because what is left is
  syscalls, not text. It shipped in v1.8.22 together with the fan-out ticket and
  the payload trims, not on its own. Measurement, the differential tests and the
  bounds are in [`AGENT-FOOTPRINT.md`](./AGENT-FOOTPRINT.md).

Still open from the same audit:

- **G9** — merged (`16378490`, #242). The dispatch half plans each interval cycle
  with `utils.PlanProbeGroups`, records one `internal/fanout` entry per
  (node, leader) and skips the followers; the result half writes each follower
  from the leader's result after the leader's own record, re-reading the row and
  requiring the probe identity to be unchanged and the node to still apply, under
  `pingguard`. Counters `fanout_dispatched`, `fanout_written`,
  `fanout_dropped_identity`, `fanout_dropped_membership`, `fanout_dropped_reserved`,
  `fanout_dropped_ticket` and `fanout_expired` log once a minute. Correlation
  started panel-only (keyed by node and leader), so a genuinely delayed result
  could consume the next cycle's entry and write one stale follower sample. The
  per-dispatch `ticket` is additive on the wire and ships in **v1.8.22**: the
  panel attaches it to the leader dispatch of a planned group, the Agent echoes it on every result path (main, reference, HTTP,
  dual, multi-probe), and `fanout.Consume` rejects a non-matching ticket without
  consuming the entry. An Agent that does not echo it — the whole fleet today —
  still matches by the old empty-ticket rule, so deploying this panel cannot stop
  followers from receiving points before the fleet upgrades. The echo is tested
  at the protocol builder and over a loopback WebSocket for tcp
  main/reference and http; it has not yet run against a real upgraded Agent or in
  the canary.
  Verified two ways. The 14-task fixture (`utils/fanout_fixture_test.go`,
  `web/api/client/fanout_fixture_test.go`) shows 14 identical tasks on one node
  producing **one** dispatch — target-side cost down **13/14** — while **all 14
  tasks still receive exactly one point** per cycle, and a duplicate Agent retry
  adds none. Then a live canary on OC424, entirely off production: a local build
  of this branch as `nekomari:v1.8.21-g9` in a third compose project
  (`nekomari-staging-g9`, `127.0.0.1:25782`), a temporary v1.8.12 Agent
  (`g9-canary-node`, connected only to it) and two http tasks identical except
  for their names (`g9-canary-alpha`, `g9-canary-beta`,
  `http://127.0.0.1:25800/`, 30 s). Over 06:22:30-06:31:55 UTC (9.4 minutes, 19
  cycles) `fanout_dispatched` reached **19** and `fanout_written` **18** (the
  last cycle's result was still in flight), every drop counter stayed **0**, the
  counting target saw **20 hits** (one self-check plus 19 probes, i.e. **1.0 per
  cycle** against 2 without fan-out) and both tasks held **9 rollup rows**, equal
  and without a gap.
  Still open from this round: the canary covered http only, one node and N=2, so
  icmp/tcp tasks end to end, dispatch jitter and the ticket path against a
  ticket-capable Agent build are untested. Tasks that differ in interval are no
  longer a canary item: the interval is part of the grouping key and
  `TestPlanProbeGroupsNeverMixesIntervals` pins it, so a future caller that hands
  over a mixed list still cannot merge two schedules.
- **G5** — permessage-deflate is **already in production**, not a remaining
  optimisation: the Agent offers it by default (`newWSDialer`,
  `EnableCompression: !flags.DisableCompression`, in v1.8.12) and the panel
  upgrades the client socket with `api.EnableWebSocketCompression` (v1.8.20). A
  direct upgrade request against the running panel answers `101` with
  `Sec-WebSocket-Extensions: permessage-deflate; server_no_context_takeover;
  client_no_context_takeover`, and plain without the offer. There is no second
  upgrader — the pinned handshake rides the same socket. What remains is small:
  `--disable-ws-compression` now exists for operators who want to stop deflating
  WebSocket reports without losing the gzip POST fallback (the broader
  `--disable-compression` still turns off both), and the
  cheap field trims (64-hex `counter_epoch`, nanosecond `sampled_at`, the
  `quality` map's repeated "ok") buy little once deflate is in front of them.
- **G4** — merged as `b9799594` (#236), opt-in by design. Two
  profiles for the Go runtime soft heap limit: `guard` (default, 64 MiB) sits
  well above the working set, so it changes nothing at steady state and only
  sharpens collection if the heap runs away; `small` (opt-in, 8 MiB) trades CPU
  for resident memory; `off` and an explicit `--memory-ceiling-mib` also exist.
  Two measurements on the 1 GB test node (722 MiB, 1 vCPU, Debian 12). First a
  tight-loop harness, driving the Agent's own report function: unrestricted
  12,024 KiB median RSS, 3,048 collections/min, 152.7 ms/min of pause; at 8 MiB
  **11,332 KiB, 9,071 collections/min, 372 ms/min**, and 12 MiB behaves like
  unrestricted, as the audit said. A 24 MiB transient allocation under the 8 MiB
  limit neither OOMed nor stopped reporting (253,303 reports in 90 s) and RSS
  returned to baseline. Then **two 30-minute runs over a real WebSocket**
  (local gorilla stub, no TLS, same machine): `guard` 20,516 KiB median RSS with
  28 collections (0.9/min) and 1.94 ms of pause, `small` **17,476 KiB with 1,538
  collections (50/min) and 52.67 ms**, i.e. **−3,040 KiB (−14.8%) for 54× the
  collections**; the CPU cost measured over ten minutes is **0.032% → 0.099%,
  +0.067 points ≈ 2.1 s/hour**, with **0.034 ms of STW per collection** and 0.003%
  of the time in STW either way.
  Settled scope: `small` is for nodes with **≤ 1 GiB of memory** and stays
  **opt-in** — 3 MiB is worth 2.1 s/hour on a 1 vCPU node and meaningless on a
  64 GB one, so the default does not move.
  Bounds on the numbers: both runs were TLS-less (the fleet uses https), the stub
  is not the panel, and each run was 30 minutes rather than 24 hours. Against the
  audit's 13.66 → 10.95 MiB (−20%) and 5 → 40 collections/min only the direction
  and the "about 3 MiB" scale agree; the absolute values are not comparable.
- **24 h traffic counter** — an exact figure is still owed, but the interim
  measurement replaces both earlier numbers. The panel's own rollups put the
  fleet at **≈15,300–15,500 reports/day**, not 17,280: the 1 s report ticker
  quantises the 5 s target to 5–6 s. A 300 s socket sample on the canary read
  **1,056 B up and 97 B down per report** — already deflated, because the panel
  negotiates permessage-deflate (see G5) — which puts that sample at
  **≈15.5 MiB/day**; the uncompressed payload of 1,245 B would put the same
  report count at 18.3 MiB/day, so "20.5 MiB/day" is only a pre-compression upper
  bound. A **continuous counter started 2026-12-11 16:00 (+08)** samples the
  canary's socket every 60 s (`/home/ubuntu/traffic-counter/canary-24h.jsonl`) and
  reads **≈12.4 MiB/day** in its first minutes; its 24 h total replaces both
  figures. The panel's `net.in/out.rate` is interface-wide — on
  OC424 it reads ~11.2 GiB/day for the whole host — and must not be quoted as
  Agent traffic.

**24 h canary (2026-12-11):** `Auto-oc424-canary-g7g10` (uuid 73824e2f…, agent
1.8.21 built from the pre-merge branch) was still running on OC424 at the last
check — 20 h 36 m uptime, 24 MB RSS, 36 metric series — with its review
scheduled for 2026-12-11 18:00 (+08). It compares the new Agent against the
v1.8.20 panel; it does not exercise G7's HEAD path, which needs the new panel.

**v1.8.21 (2026-12-12):** the first Agent release since v1.8.12 is published —
tag `v1.8.21` on `0063b612`, GitHub release marked Pre-release, five
architectures built and both deploy verifications green (11/11 jobs). It carries
the six probe-audit changes, the two memory profiles (G4: `small` is for 1 GiB
nodes or less and stays opt-in) and the panel heartbeat/offline-grace fix (P0).

The production panel was cut over to `ghcr.io/aone2233/nekomari:v1.8.21` on that
digest with the databases backed up first (`.backup` under `mode=ro`,
`quick_check` ok, 23 registrations before and after); the banner reports
`v1.8.21 (hash: 0063b61)` and `/api/public`, `/install`, `/admin` answer 200 while
the `/standalone` tool URLs keep their 301s.

**P0 acceptance passed**: in the hour after the cutover, `is reconnected` was
**0** on every node against a 46/hour baseline (AKKO 29, BERO 17), with zero error
lines, and a 45-second capture on the staging panel showed the heartbeat pinging
every **15.0 s** with a pong each time. AKKO's stale `komari.orderly2233.org`
endpoint (retired by the operator) was replaced with
`https://nekomari.orderly2233.org`, its agent now runs from a per-node token file
with the shared auto-discovery key removed from the host, and the shared key
still needs rotating in the panel.

**Agent rollout (2026-12-17):** the fleet reports it. A read-only query on the
production database at 08:12 UTC found 22 of 23 registrations reporting
`v1.8.21` with a fresh `updated_at` (all within the preceding 15 minutes), plus
`Windows-WAN` on `v1.8.7` — the same hold as the v1.8.12 rollout, where its
SYSTEM account's PowerShell policy is `Restricted`. That is a version-and-
freshness check, **not** the per-host acceptance the v1.8.12 rollout recorded
(two disjoint telemetry windows and a host acknowledgement); it establishes what
the services report, not that each path was exercised. `AX6600 | iStoreOS` had
not reported since 2026-12-16 15:27 UTC and is the one stale registration.

**v1.8.22 (2026-12-18):** published — tag `v1.8.22` on `1c0e6a51`, marked
Pre-release, five architectures built, all nine release jobs green and the image
publication green; the record is in [`RELEASING.md`](./RELEASING.md#cut-a-release).
The assets carry the standard `komari-agent-<os>-<arch>` names, so this tag
cleared the Agent publication gate on the first attempt; GitHub Latest is still
**v1.8.2** and the image's `latest` and `1.8` keep the previous digest.
**The panel is deployed** to it (see the production-panel entry above); **no Agent is
upgraded yet**, which is the remaining half of this rollout. It trims four report fields the panel never read
and reads the per-report /proc files into one pooled buffer (G11), and the panel
normalises the two fingerprints at ingest.
Measured on OC424 against the previous tree, same /proc: one report 1,165 B to
895 B of JSON and 629 B to 509 B deflated (**-19%**), `GenerateReport` 356 to 146
allocations and 65,656 B to 22,697 B of churn, `ReadProcMeminfo` 121 to 9
allocations.

**The panel goes first.** `boot_id_hash` and `counter_epoch` are compared as
strings, so an Agent sending the 16-character form to a v1.8.21 panel that still
stores 64 characters is read as one reboot — one `system.restarts` point and one
dropped traffic bucket per node, once. `quality` needs no ordering: the shipped
mapping already treats an absent key as healthy (`!exists || q == "ok"`), which is
what the failures-only map relies on, so a v1.8.21 panel reads a v1.8.22 report
correctly and so does a theme that follows the same rule. A theme that tests
`quality[key] == "ok"` instead will read every healthy field as unknown.

Two build-tooling defects went with it (`2fd3de6f`): `build.sh` was committed
mode 644, so the documented `./build.sh` could not run at all, and its unguarded
`[[ =~ ]]` failed under `sh build.sh`. The archive it regenerates
(`web/public/defaultTheme/dist.tar.zst`) was left uncommitted at that point, because the
rollup chunk split is not reproducible; the script now says so where it writes it. The
v1.8.24 panel refresh does commit a regenerated archive, and `build.sh` still reports a
diff between the two as expected rather than as a build failure.


**Production database (2026-11-30):**

**Production database (2026-11-30):** The [shutdown-state reconciliation](./DEPLOY-OC424.md#main-database-reconciliation-2026-11-30-utc)
closed the stale-reader hold on OC424. Keep the verified recovery points;
do not reinsert missing history from old snapshots. Before further upgrades,
compare the running database and sidecar inodes with the named files and
require a fresh basic-info write visible to both the API and a read-only
connection. A healthy container or a successful `quick_check` alone did not
detect the previous split. The cause of the unlink is still unknown.

**Agent rollout (2026-12-02):** [20 of 21 passed v1.8.12](./DEPLOY-OC424.md#v1812-fleet-rollout-and-roster-reconciliation),
each with two disjoint telemetry windows and a host acknowledgement. At
03:22 UTC all four fleet metrics were fresh for 21/21; the API and an
independent database reader agreed. **Windows-WAN is the only hold**, still on
its verified v1.8.7 executable. Its SYSTEM account's effective PowerShell
policy is `Restricted`; the temporary rollback task exited before the swap.
Use an operator-approved, policy-compatible rollback procedure and rehearse
it before retrying. Do not weaken policy or count staging as acceptance.
Keep rollback copies, the [release opt-in](./RELEASING.md#cut-a-release),
GitHub Latest at v1.8.2 and fleet targets empty.
TW's post-acceptance temporary installer cleanup is unconfirmed. Wait for
a fresh authenticated route, reverify the host and identify the retry's
staging file before removing it; keep the verified service and rollback copy.

**v1.8.11 production (2026-11-29, historical):** OC424 ran the [pinned v1.8.11 panel](./DEPLOY-OC424.md#v1811-panel-cutover-2026-11-28-utc).
Of 21 registrations, seventeen passed staged v1.8.7 upgrades (the [earlier eight](./DEPLOY-OC424.md#v187-agent-canaries-and-first-batch),
[Po0](./DEPLOY-OC424.md#po0-single-agent-canary-2026-11-28-utc),
[SB01](./DEPLOY-OC424.md#sb01-single-agent-canary-2026-11-28-utc),
[Windows-WAN](./DEPLOY-OC424.md#windows-wan-protected-directory-canary-2026-11-28-utc),
[QWRT and PZYC](./DEPLOY-OC424.md#qwrt-and-pzyc-single-agent-upgrades-2026-11-28-utc),
[MAC Server](./DEPLOY-OC424.md#mac-server-single-agent-upgrade-and-fleet-recheck-2026-11-28-utc),
[TW Hinet](./DEPLOY-OC424.md#tw-hinet-single-agent-rollout-2026-11-29-utc),
and [Mkcloud IPLC and DAL01](./DEPLOY-OC424.md#mkcloud-iplc-and-dal01-single-agent-upgrades-2026-11-29-utc)).
Two others registered on v1.8.7. Two newer registrations report v1.8.11;
do not downgrade them. No v1.8.2 Agents remain. The operator accepted
the uncertainty about the [previous stops](https://github.com/Aone2233/Nekomari/issues/208) and authorized
continuing; this does not identify the Docker caller. The panel-only cutover
and off-host recovery passed. Retain all local rollback copies and the Windows
task export. Keep the operator-approved changes to probe tasks **10** and
**28**. The staged v1.8.7 rollout is complete; all four telemetry checks
passed for 21/21 nodes. No targets are pending. GitHub Latest remains v1.8.2;
local fleet acceptance does not promote a release or disable DAL01's existing
periodic updater.
Recheck unexpected changes to the panel's start
time rather than relying on its restart counter alone.

**Opening speed remaining ([#187](https://github.com/Aone2233/Nekomari/issues/187)):**
The [released sidebar](./RELEASING.md#cut-a-release) reduced the signed-in
17-node fixture from 75 to 73 JS requests, still over the target of fewer than 35.
The separate private homepage cache replay is [verified closed at two public edges](./DEPLOY-OC424.md#v188-panel-cutover-and-public-homepage-2026-11-27-utc).

The [downloaded v1.8.9 panel](./RELEASING.md#cut-a-release) reproduced 69 JS
requests on that fixture. This is release acceptance, not production timing.
Continue reducing signed-in startup requests and track the public precache separately.
The [deployed v1.8.10 fix](./DEPLOY-OC424.md#v1810-panel-cutover-2026-11-27-utc)
stops background node-list polling. The old/new signed downloads reproduced
2/0 requests in 11 simulated hidden seconds and 0/1 immediately on return.
This reduces background traffic; it does not meet or measure the signed-in
first-open request budget: [the two signed downloads each fetched 69 JS files
in three cold fixture visits](https://github.com/Aone2233/Nekomari/issues/187#issuecomment-7222246966).
The [November 30 guest checks](./DEPLOY-OC424.md#guest-opening-times-after-maintenance)
again saw an intermittent slow homepage, up to 10.57 s to the login form;
direct `/admin` avoids the redirect. The instrumented visits showed variable
document and API response waits but did not reproduce that tail. Correlate a
slow browser waterfall with same-request origin timing before attributing
the delay to JavaScript, the panel or the public network. The published v1.8.13 panel
now emits `Server-Timing: nekomari-app` on non-cacheable opening responses;
the installed-browser fixture sees it on the private redirect and both login
bootstrap reads. [Six production guest visits](./DEPLOY-OC424.md#public-login-timing)
confirmed same-request timing, but did not reproduce the long tail. Capture a
slow visit on an affected connection; do not count instrumentation as a speedup
or as progress on the separate signed-in request budget.

**v1.8.3 panel slice (2026-11-26, historical):** OC424 ran the [verified execution-history
panel](./DEPLOY-OC424.md#v183-panel-cutover-2026-11-26-utc). All 17 registered
Agents remain on v1.8.2; this panel rollout changed neither their targets nor
GitHub Latest or any Docker moving alias. The wider v1.9 roadmap is not complete.

**v1.8.2 production (2026-11-24, historical):** OC424 ran the [verified v1.8.2 panel](./DEPLOY-OC424.md#v182-panel-cutover-2026-11-24-utc). All 16 Agents then registered passed the final binary, version and telemetry checks. The same release was promoted to GitHub Latest; Docker aliases were unchanged.

**v1.8.1 publication (2026-11-16):** The [formal release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.1)
is published from merge commit `787a4cd19e3750ad4fcd6c25aa273b303c415b7a`.
Exact-commit CI passed 8/8, the release workflow 10/10 and Docker publication
2/2. Published checksums and binary attestations verified; a separate local
deployment check passed 23/23. See [`RELEASING.md`](./RELEASING.md) for the
release evidence and limitations. OC424 then ran the pinned v1.8.1 panel;
fresh pre/post encrypted archives and isolated recovery drills passed. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md). That cutover did not upgrade any Agents.

**Agent verification (2026-11-23):** All 16 registered nodes then reported v1.8.1
and had recent CPU, memory and ping samples. On BERO (amd64) and OC424 (arm64),
the running executables also matched the published release checksums. See the
[production verification](./DEPLOY-OC424.md#v181-agent-verification-2026-11-23).

**Admin chart deployment gate (2026-11-24):** #181 merged as `ae10d8c` after
8/8 PR checks. Its [merge CI](https://github.com/Aone2233/Nekomari/actions/runs/45300595197)
flagged `GO-2026-6278` in the panel’s Gorilla WebSocket v1.5.3. The nested
Agent module independently pinned the same version. That failed commit was
not deployed. #182 fixed both dependencies; the release commit passed
[exact CI](https://github.com/Aone2233/Nekomari/actions/runs/45307225895)
and the later cutover is recorded above.

**CI follow-up (2026-12-18, resolved 2026-12-19):** the Windows `build & test` job failed the
unnegotiated branch of `TestReportFrameShrinksOnTheWireWhenNegotiated` three times — 7,039 B
on 2026-12-18, 4,086 B on run 50423623141, 7,039 B again on run 50426231129 (`5dca8687`) —
each passing on re-run with no code change, while Linux was deterministic across 40 repeats: `935 B (13.5%)` negotiated, `6,910 B (100.1%)` not. **The measurement was
wrong, not the panel.** The counting wrapper increments its total *after*
`net.Conn.Write` returns, and the test took its baseline by reading that total once
`Dial` returned — so the 101 response's own bytes could land after the baseline: on
`5dca8687` the count is exactly `129 + 6,910 = 7,039`, and the per-write log now printed on
Linux shows `[129 4086 2824]`, where 129 is the 101 response and 4,086 + 2,824 is the
frame. 4,086 is also the first of the frame's two writes, so that reading was taken
mid-frame — the same race, not a second bug. Nothing about compression, the hijacked
connection or the platform differed.

Fixed by moving the window to the writer instead of guessing at it: the handler zeroes the
counter immediately before `WriteMessage` and closes a signal immediately after it, so the
client measures once the frame's writes are counted, and the handler holds the connection
open until the client goes away so the close frame stays out of the window. With that, the
unnegotiated case asserts **exactly `payload + 4`** (a 6,906 B unmasked server frame needs
the two-byte extended length) instead of a `+64` range — the range is what made a wrong
number look like framing. Every failure now prints the size of each write, so the next one
that is not exactly the frame names its own cause.

**CI follow-up (2026-11-15):** Windows run 43714186713 failed the `series`
case of `TestLostDeleteAcknowledgementStopsPendingDataFromReturning`: its two
fixture writes used wall-clock time and could straddle a minute boundary, so
the second write legitimately flushed the hot bucket before the deletion.
The test now supplies a fixed clock to both writes and verifies pending hot
data before injecting the lost commit acknowledgement. This is a plausible
cause, not a confirmed explanation of that failure; Linux repeated the test 25
times and race-checked it three times. The candidate still needs its own
complete Windows CI result.

Windows run 43747130955 later failed `TestPanelPoolReadsRealSQLWaitCounters`:
the SQL wait count incremented but the measured interval rounded to zero.
The test cancelled as soon as it saw the queued request, leaving no minimum
wait for the platform clock. It now holds the connection for 100 ms after
observing the wait; 25 Linux repetitions passed. This is a plausible timing
explanation, not proof of the original Windows failure. The changed test still
required exact-commit Windows CI; the v1.8.1 merge commit passed it.

**Local ICMP follow-up (2026-11-15):** The Agent `server` and
`monitoring/unit` suite failed `TestICMPLoopbackCalibration` once on the
Linux x86-64 development host: Agent median 126 µs versus system-ping average
65 µs, a 61 µs difference against the 50 µs tolerance. The test uses two
sequential groups and different summary statistics. A subsequent predeclared
same-probe loopback capture found all 90 Agent RTT values more than 50 µs
above their captured intervals; details and timing-boundary limitations are
in [the calibration record](./V1.8.1-NETEM-PRELIMINARY.md). A receive-only
prototype also exceeded the bound. The candidate now uses Linux software TX
and RX timestamps on amd64/arm64, with legacy fallback before sending when
unavailable. Integrated same-packet loopback and physical LAN comparisons
passed within their stated scope; clock changes within the tolerance and
platforms using the legacy path remain limitations. The separate-packet
system-ping test subsequently failed once and is now an explicit field check,
not a substitute for the same-packet comparison. Exact-commit CI and remaining
release acceptance are documented in the calibration record and release record.

**v1.8.1 acceptance record:** See [the dated acceptance
record](./V1.8.1-ACCEPTANCE.md) for what was accepted by 2026-11-16 and
the theme decision below for the approved exception. The published release
keeps Agent assets manual, GitHub Latest unchanged, and both Docker moving
tags unchanged. Publication does not itself deploy the panel or Agents.

**Owner theme decision (2026-11-16, Asia/Shanghai):** confirmed third-party
theme defects can be recorded and excluded as v1.8.1 release blockers; a
candidate regression or an issue not established to be third-party does not
receive that exception. The original ZIPs and the observed defects remain
unchanged. Existing browser scans are bounded, and untested interactions are
not a pass. See [`COMPATIBILITY-V1.8.md`](./COMPATIBILITY-V1.8.md) and the
[theme record](./V1.8.1-THEME-SMOKE.md).

The 2026-11-15 locked-plugin load/unload rerun now includes `komari-gfw` and
passes 26/26 in a network-isolated namespace; the earlier skipped failure's
cause was not established. This covers load/unload, not all plugin features.
See [`COMPATIBILITY-V1.8.md`](./COMPATIBILITY-V1.8.md).

**Historical v1.8.0 Probe Truth checkpoint (2026-11-09, Asia/Shanghai):** The formal
[v1.8.0 release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.0)
and its pinned panel image were deployed on OC424; the release record, image digest,
backup hashes, rollout evidence and caveats are in
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md). At that checkpoint there were 14 clients and 13 ping tasks;
all 14 Agents reported v1.7.30. The panel is additive and compatible with
old Agents, so no Agent rollout was required for this release. The Agent release
remains manual-only; nodes need an explicitly staged upgrade.
HKHKT was reached through MAC-WAN and the OC424 IPv4 jump and its CPU and ping
samples resumed. Task 30 has actual IPv6 latency and loss samples from MegaBox,
Riven and the updated Frankfurt Agent. Task 28's formerly configured reference
was cleared and, following the owner's subsequent choice, its type changed from
dual to ICMP. Both assigned nodes have fresh ICMP samples and stopped producing
TCP and reference samples. The prior protocol and reference history is retained
but hidden in the patched detail chart when current type/role are known.

Remaining acceptance and operational limits:

- The remaining v1.8.0 verification gate is 64-theme
  browser/hydration/mobile. LAN ICMP and isolated `tc netem` loss checks now
  have the evidence described below. The configured
  Telegram delivery gate is verified as described below. The 12-run isolated netem experiment met predeclared
  loss and independent-counter checks. On 2026-11-13, three predeclared runs
  from OC424 to its cloud subnet gateway each received 30/30 Agent probes and
  30/30 system pings; Agent-to-capture per-probe RTT differences were at most
  0.264 ms, with no capture drops. The gateway's physical topology is unknown;
  this does not establish physical LAN calibration. Details are in
  [`V1.8.1-NETEM-PRELIMINARY.md`](./V1.8.1-NETEM-PRELIMINARY.md).
  A single test message sent directly from OC424 using the configured Telegram
  provider received HTTP 200 and Telegram `ok=true` at 09:03:28 Asia/Shanghai.
  The owner confirmed receiving it on 2026-11-13. A separate disposable Panel
  on OC424, using the production v1.8.0 binary and the same configured sender,
  successfully invoked `admin:testSendMessage` at 15:53:34 Asia/Shanghai. Its
  database and account were temporary; the production Panel was not changed.
  The owner confirmed receiving that second message. On 2026-11-15 the owner
  also tested the production Panel notification and confirmed receipt. The
  configured Telegram delivery gate is therefore verified for that channel.
  On the same date, MAC-WAN reached AONE over SSH but three ICMP requests to
  that Windows workstation received no replies; no workstation settings were
  changed. The physical local router did reply, but the Agent test on MAC-WAN
  could not open an ICMP socket under its unprivileged account. A separate
  privileged-container calibration could not be completed after MAC-WAN SSH
  became intermittent. A subsequent three-run physical wired-LAN ICMP
  comparison from MAC-WAN to its router passed the predeclared 1 ms bounds;
  see [`V1.8.1-NETEM-PRELIMINARY.md`](./V1.8.1-NETEM-PRELIMINARY.md).
  The preliminary 64-theme browser scan identified errors and did not cover
  every mobile interaction or authenticated route; see
  [`V1.8.1-THEME-SMOKE.md`](./V1.8.1-THEME-SMOKE.md).
  A further isolated scan clicked recognisable mobile menu controls in two
  themes. Authenticated `/admin/` returned nonempty content without page
  exceptions at both viewports for all 64 archives; theme-specific private
  routes and remaining interaction coverage are open.
  The original Next Pro archive's hydration exception also reproduces when
  served by a standalone static server without a Panel; this control does not
  identify the underlying mismatch or make the original archive pass.
  A subsequent real Tab and Enter check reached Naive's outer card link and
  opened the synthetic node detail at desktop and 390-pixel widths on both
  candidate and published v1.7.30 Panels. The earlier focus check targeted an
  inner element and did not establish a keyboard limitation. See the
  [theme record](./V1.8.1-THEME-SMOKE.md).
  The locked btop-terminal theme displayed the synthetic node offline and
  zero-valued on both Panels. Its `/api/clients` socket sent no request in a
  focused capture, while a separate `get` control returned the fixture report.
  The offline display also reproduced with a continuously reporting real Agent
  while a separate request reported it online on both Panels; further protocol
  controls and limitations are in the same theme record.
  In another isolated real-Agent check, locked Light displayed the initial
  online and subsequent offline states on both Panels, but remained offline
  for 25 seconds after the Agent reconnected and a separate control confirmed
  it online. A page reload restored online in a separate candidate run; a
  manual `get` on the theme socket restored it on both Panels. The upstream
  v1.1.1 source polls only while its last online list is nonempty, consistent
  with this result. Longer-term behavior remains unverified.
  The candidate Agent also omits HTTP DNS duration for literal-only targets
  and failed lookups rather than recording resolution overhead as a successful
  DNS measurement. It also omits TLS duration for a failed final handshake or
  a plain-HTTP final redirect, and omits TTFB when only a 1xx response arrives
  before timeout; these changes do not rewrite historical samples.
  An isolated Linux network-namespace test ran a real Agent executable through
  the ordinary scheduler and authenticated WebSocket: a reserved invalid
  hostname produced `dns_failure`, no loss or latency point, and no SLA outage.
  A separate root-run namespace restricted ping sockets and ran the real
  Agent as an unprivileged UID with supplementary groups dropped; the same
  chain produced `permission_denied` without a loss or latency point or SLA
  outage. One normal and three race-enabled runs passed on the Linux x86-64
  test host. The initial fixture retained group 0 and therefore still had a
  ping socket; it failed to create the intended permission condition. These
  checks do not establish production rollout or every failure type. A further
  three-attempt permission fixture likewise produced unknown with no attempt,
  success, loss-percentage, latency or loss points and no SLA outage; a permitted
  control recorded three successful attempts. It does not independently count
  the denied socket calls.
  Three 60-second function-level CPU comparisons on OC424 met the predeclared
  two-percentage-point limit; the [field record](./V1.8.1-CPU-CALIBRATION.md)
  describes their scope and the remaining reporting-path and other-host checks.
  Three default-memory function comparisons on OC424 also passed; the
  [record](./V1.8.1-MEMORY-CALIBRATION.md) limits the claim to that mode.
  Local comparisons covered DNS, TCP, TTFB, TLS and one HTTP redirect in
  isolation, including a failed TLS delay-only reference; [their record](./V1.8.1-HTTP-CALIBRATION.md)
  identifies the remaining configured-resolver, delayed/physical TCP and
  other redirect paths. A subsequent two-hop HTTPS loopback comparison also
  passed within the limits in that record. A delayed virtual-link TCP probe
  comparison passed with a warm neighbor cache, while the cold run failed the
  packet-only bound with ARP preceding the SYN; see the
  [network record](./V1.8.1-NETEM-PRELIMINARY.md). A later warm-neighbor TCP
  comparison on MAC-WAN's physical wired LAN passed nine same-connection
  checks within 1 ms; other LAN paths and cold-neighbor behavior remain distinct.
  An [isolated mixed-Agent check](./V1.8.1-MIXED-AGENT.md) exercised the
  ordinary scheduler, actual v1.7.30 and candidate executables, authenticated
  WebSockets and metric storage with a dual-stack hostname and IPv4 preference.
  A read-only OC424 audit on 2026-11-15 found two pinned tasks: task 30 has no
  advanced options, while task 31 retains attempts 3, spacing 200 ms and
  legacy HTTP/default address options that its pinned dispatcher never sends.
  The candidate marks such saved options as ignored in the task list. No task
  configuration or history was modified; the warning does not make those
  options effective or reconstruct earlier probe results.
  **v1.8.1 was published on 2026-11-16 and its panel was deployed to OC424 the
  same day**; it also fixes existing probe correctness and visibility defects.
  That panel-only deployment did not deliver the Agent-side fixes; the November 23
  verification above describes the subsequent fleet state. See
  [`PROBE-TRUTH-V1.8-CHECKLIST.md`](./PROBE-TRUTH-V1.8-CHECKLIST.md),
  [`COMPATIBILITY-V1.8.md`](./COMPATIBILITY-V1.8.md) and
  [`RELEASING.md`](./RELEASING.md).
- The owner should refresh the signed-in MegaBox and HK04 detail pages to
  confirm that only the ICMP primary appears; mocked browser
  tests and public assets do not substitute for that session. The home-card
  `common:getRecords` aggregate can mix roles, protocols and families while
  historical data remains in its window; use the dimensioned detail chart for
  per-path readings. Reinstalling the online theme overwrites the local patch.
- One recent MegaBox task-30 minute was absent despite the v1.7.30 follow-up,
  with a `permit_write` warning. Missing observations are not packet loss; the
  underlying intermittent skip is not claimed fixed or fully diagnosed.
- On 2026-11-16 MAC-WAN's backup and health timers were observed enabled and
  active, contradicting the earlier absent/inactive record; the backup service
  last succeeded on 2026-11-15 and the health service on 2026-11-16. This
  deployment changed neither. Verify actual alert delivery and independent-media
  recovery separately; online archives are not atomic across databases and
  in-memory queues.
- PZYC's pre-existing `/dev/null` is a regular root-owned mode-755 file, not a
  character device. Its Agent was updated and reports, but the host-level issue
  remains for the owner to assess; the rollout did not alter it.

**Historical IPv6 reliability follow-up (2026-11-08, superseded above):** At that point OC424 ran
the internal `v1.7.30/canary3`, not a GitHub release. From 04:31 through 04:43 UTC
the persisted task 30 loss series had 10/13 complete MegaBox minutes and 13/13
Riven minutes. MegaBox skips at 04:32 and 04:42 followed its normal HTTP basic
info reports; an authenticated POST retires the pinned WS lease by design.
The 04:38 permit failure had no matching observed POST, so the earlier gaps
cannot all be attributed to that cause. Missing minutes are not loss samples.

The local follow-up adds a target-free, best-effort retirement hint: the Agent
cancels the old capability and completes a fresh challenge before any new
dispatch. If the hint cannot be sent, normal lease renewal still recovers.
An additional synchronous 100 ms retry handles transient metric write lock
contention while the existing task, credential and session fences remain held.
This is not proof of the cause of all historic gaps. Bounded, redacted stage
logs distinguish failures without printing targets or credentials, and an old
or disconnected Agent does not create one warning per scheduled minute. The
new source has not yet passed release CI or been formally published/deployed;
the exact source, GitHub assets, production panel and staged Agents all need
separate acceptance. No credentials, task assignments or history were changed.

**Historical IPv6 production canary (2026-11-07 17:25 UTC, superseded above):** At that point OC424 ran
the locally built, non-public candidate `v1.7.30/d1a15af`, not a published
stable release. Exact-commit CI 42393310935 passed 8/8. The arm64 image is
`sha256:7988a75ea14363e4e131ed577946afac27d0d7f69791b47928b73e5cae3b44b7`,
assembled on OC424 from the pinned v1.7.29 base and a Go 1.27.3 bookworm
cross-built binary. The public version endpoint reports the candidate; the
post-cutover panel check passes 9/9, with 14 fresh CPU streams, unchanged 14
client and 13 ping-task counts, and no container restarts. Task 29 is unchanged.
MegaBox and Riven alone run a separately built `v1.7.30-rc.1` Agent from the
same source, both with auto-update disabled; their existing CPU, memory, ping
latency and loss streams resumed. Original Agent binaries and unit copies are
in root-only `pinned-canary-20261107T170131Z` backup directories on each host.

A stopped-old-panel encrypted handoff is on MAC-WAN at
`manual/ipv6-cold-handoff-20261107/cold-handoff.age` (SHA-256
`a12f91567db3e5906fd76d9e8327aea90d8b2512bb38e81a0ad7a1481fdd2443`). The old
panel exited zero, no other holder of either DB was observed, and this archive
boots both old and candidate images in isolated MAC-WAN drills. A separate
isolated no-pinned-task candidate-to-old rehearsal retained all 14 client and
13 original task rows. This is **not** a proven atomic snapshot of every
in-memory sample or external writer, and it is not a downgrade procedure after
pinned tasks exist. Do not copy the archive over live data or blindly start an
old binary. A post-cutover online archive also passes the candidate restore
drill; it has the usual online snapshot RPO limitations.

On 2026-11-08 the owner created IPv6 TCP task 30 assigned to MegaBox, Riven and
Frankfurt. Real `family=ipv6` latency and loss samples are persisted for both
compatible canary Agents. Frankfurt still reports Agent v1.7.1, so it has no
pinned series and must not be presented as a packet-loss measurement. The
owner's task and node configuration must be retained. User-facing chart
rendering still needs acceptance. The old task 29 is no longer present; do not
recreate it or change current data without an explicit owner instruction.

The current candidate has not yet been published as a stable GitHub Release.
The pending release workflow changes stage Agent assets under manual-only names,
keep GitHub's latest release and the Agent image's moving aliases unchanged,
and require exact-commit CI and published-artifact checks. Retain the internal
canary and use restore/forward-fix rather than a blind old-image downgrade.
Configuration import limitations described below apply in this running candidate.

**Earlier IPv6 release-candidate checkpoint (2026-11-07 16:30 UTC):** the
production scheduler and public task creation/edit paths in the local candidate
now call the fenced WebSocket-only pinned dispatcher, and the admin task form
exposes the family selector. Existing legacy tasks cannot be converted in place:
create a new pinned task to keep its measurement history separate. The form now
explains this and says that older or POST-only Agents are skipped rather than
counted as packet loss. Configuration preview/import is also wired to the local
reviewed transactional path; schema 1/2 documents containing tasks or maintenance
windows are refused, and only the site name and description can be changed by
the importer. This is a compatibility restriction, not full legacy import
support. Earlier checkpoints below describing disabled entrypoints are historical.

The browser-to-real-handler test now uses the production RPC and scheduler with
three isolated Agent test processes, fake DNS and IPv6 loopback. It verifies a
successful sample, an absent-family diagnostic without false loss, and that a
disabled Agent receives no pinned probe. Local race suites pass 838 focused
config/task/transport cases and 615 metric/lifecycle/rollback cases; the full
frontend unit suite passes 219, the build passes, and the updated task browser
fixture passes seven cases. A synthetic clean-shutdown encrypted handoff passes;
the v1.7.29 old-image experiment again confirms that parking task rows does not
fence late legacy results or the old metric-delete path. None of these tests is a
production backup or a safe downgrade procedure. At that checkpoint the
candidate had not been committed, CI-tested, published or deployed; the
production-canary record above supersedes that status.

Read-only checks show OC424 healthy on v1.7.29/94e1973 with root disk at 50%,
and MAC-WAN at 38% with both backup timers active. MegaBox and Riven each resolved
the reported hostname to an IPv6 address and made a successful TCP connection
to port 80; their running systemd Agents have automatic updates disabled. This
is reachability evidence, not a pinned-Agent acceptance or proof that future DNS
answers will remain unchanged. Other Agent auto-update flags are not all known.
The fresh 16:31 UTC encrypted online snapshot on MAC-WAN passes checksum,
authenticated verification and a network-free v1.7.29 isolated restore drill;
it does not capture a coordinated cross-store boundary or all in-memory samples.
Before release: establish and verify a non-destructive rollback and coordinated
backup boundary; choose an Agent publication/canary strategy that accounts for
unknown automatic updates; run exact-commit CI; and verify the actual OC424 and
node paths. The existing task 29, all node credentials and production services
remain unchanged.

**Load-rule backup metrics (deployed in v1.7.21 on 2026-11-02):** `backup_age`
and `backup_ok` evaluate end to end with explicit semantics. `backup_age` uses
seconds since the last successful backup; an agent-reported unknown (`-1`) is
excluded from both the ratio count and the baseline window instead of being
read as a zero-age healthy sample. `backup_ok` is inverted into a not-ok
signal for the engine's single `>=` comparison: threshold 1 alerts when the
last run failed or the status is unknown, and never alerts while it is
healthy. `temp` was removed from the metric options because no metric-store
series backs it. The production rule set contains no saved `temp`/`backup_*`
rules, so nothing dormant became active at cutover. This is distinct from the
operational MAC-WAN backup-health watcher. See
[`ALERT-RULE-PREVIEW.md`](./ALERT-RULE-PREVIEW.md).

**CI follow-up (2026-10-31):** exact merge CI41111906239 for the SLA span
clarification failed 7/8: the existing panel-history smoke asserted a
theme-cache sample immediately after startup. The scheduler starts that sample
on a goroutine; the test now waits a bounded 15 seconds for a real observed
pair and still fails if none appears. This addresses a plausible startup race,
not a proven root cause of that particular failure. Test-fix candidate
CI41113452947 and the subsequent exact merge CI41114880987 pass 8/8; the
original failure remains part of the record.

**CI follow-up (2026-11-05):** draft commit `6d765c9` CI42025602346 fails
7/8 in the synthetic backup-health recovery-notice smoke, timing out while
waiting for the second message. A race is possible in that fixture: its fake
receiver appends a message before the panel has persisted `Notified`, while
the fixture immediately terminates the process. The fixture now waits for
both the expected message and persisted `Notified` before each stop; this is
a plausible fix, not a proven root cause of that particular failure. Three
local synthetic runs passed both before and after the change; exact-commit CI
`42027687020` for `804208d` passed 8/8. This does not establish the original
failure's root cause. No production backup or alert state was touched.

**Theme follow-up, 2026-11-06:** OC424 now serves the existing online Emerald
Insights theme, based on official v2.0.6 plus the local compatibility patch in
[`deploy/theme-patches/emerald-insights-v2.0.6`](../deploy/theme-patches/emerald-insights-v2.0.6/README.md).
The upstream update fixes long-window drawing; the patch handles nullable
statistics and separates family/protocol/reference groups. Mocked Chromium
fixtures reproduce both old defects and exercise the repaired component and
the actual served bundle. Signed-in owner acceptance on HK04 and MegaBox is
still open. This is not the unmodified official bundle, and an online theme
update can overwrite the patch. The owner confirms the 14th node was added
intentionally; no node or token was changed here.

**MAC-WAN Agent handover, 2026-11-07:** the owner confirmed Hermes created the
system/root Agent as a replacement for the earlier `macos` user service. The
two services used the same binary, arguments, token file and node identity, but
the old user watchdog kept restarting the user instance. Both instances then
repeatedly displaced one another's WebSocket. The root service retains the
node and supports raw ICMP. At approximately 15:10 UTC the old user Agent and
its watchdog timer were stopped and disabled, with all their unit/script files
retained. A root system watchdog from
[`deploy/mac-wan-agent-watchdog`](../deploy/mac-wan-agent-watchdog/README.md)
was installed and enabled; it checks the system unit PID, rechecks after 30 s
and restarts that unit when its outgoing TLS socket is absent. Seven isolated
stub cases cover its decision logic; a real healthy timer firing succeeded, but
an actual disconnected-socket restart has not been induced. A seven-minute
observation showed one root process, no Agent restarts or further Agent-side
WebSocket disconnects, and fresh CPU/memory plus existing TCP and ICMP
latency/loss samples on OC424. This verifies those paths, not every remote-exec
or failure scenario. The watchdog's 443 check is only a socket heuristic and may
see unrelated Agent connections; panel-side freshness remains necessary.
Backup and health timers remain enabled, no node token or task was changed, and
the old watchdog is not removed. The duration of the connection conflict before
the handover is not established; it may have affected data or notifications and
is not retroactively repaired.

An additional 2026-11-07 check exposed that running the watchdog's diagnostic as
the unprivileged `macos` user could falsely report a healthy root-owned socket as
absent. The timer runs as root and its last firing succeeded; a root check also
passes. The local and installed script now refuse non-root invocation with an
inspection-error exit code, verified by an unprivileged subprocess and a root
host check. The atomic script replacement did not restart the Agent. The next
real timer firing at 23:44:47 Asia/Shanghai succeeds; a real disconnected-socket
restart remains unverified. At 15:56 UTC a further read-only panel-store check
found CPU, memory, ping latency and loss buckets for the same MAC node at 15:55
UTC; this confirms recent samples, not every remote-command or failure path.

**Agent release-policy recheck, 2026-11-07:** a read-only OC424 query finds 14
registered nodes: ten report v1.6.24, one v1.6.25, two v1.7.1 and one v1.7.29.
All persisted rollout targets are empty and none have a pending-clear marker;
reported version and an empty target do not reveal each process's periodic
auto-update flag. The MAC-WAN and OC424 system-unit command lines both include
`--disable-auto-update`, while the other processes' flags are unverified. In
the v1.7.29 source that flag suppresses periodic self-update but still permits
explicit panel-requested updates; automatic stable selection and targeted
updates exclude prereleases. A new stable release with Agent assets can therefore
affect unpinned nodes whose flags are unknown. No Agent update, target, or token
was changed by this check.

**Backup follow-up, 2026-11-06:** the MAC-WAN scheduled 03:30 UTC job failed
because its directory lock was held; a later manual service run succeeded at
05:40 UTC. Fresh manual pre/post theme-change backups are separate from the
scheduled set. On 2026-11-07 the timer actually triggered at 03:30:27 UTC,
completed successfully and produced a ciphertext whose sidecar verifies on
MAC-WAN. The cause of the earlier lock conflict remains unproven; the new run
is not a fresh restore drill and still has the in-memory RPO limitation below.
The then-non-root MAC-WAN Agent also logged `socket: permission denied` for
ICMP tasks 17/18/19 (observed at 11:01 UTC); this was a probe permission
failure, not an actual network-loss measurement. The later system/root handover
and its observed successful samples are recorded above.

**Phase as of 2026-11-05 (historical — superseded):** OC424 ran
`v1.7.29/94e1973` at that time. `v1.7.28` was published but skipped for
deployment; its CSV correctness fixes were released in v1.7.29. OC424 checks
passed 9/9 and fresh MAC-WAN pre/post encrypted backups passed isolated restore
drills. The owner still needed to verify chart and history-bucket CSV downloads
in the signed-in UI — that gate closed 2026-11-26 and the current production
state is the v1.8.13 entry at the top of this file. The release list below is
kept as the record of what was planned then, not as the current queue.
The next bounded releases and operational gates, in order:

1. **v1.7.24 SLA window coverage — done (2026-11-03).** `window_coverage`,
   the inferred cadence and the window-bucket count ship next to the pinned
   observed-span `coverage`; the UI shows both figures side by side in five
   locales. Deployed on OC424 with upgrade9/9 and identical client rows.
   Owner on-page acceptance of the window figure: confirmed 2026-11-04.
2. **v1.7.25 alert-rule test button — delivered (2026-11-03).** One bounded
   real test notification through the existing channel from the saved-rule
   editor; the preview stays read-only and the send is rate-limited globally
   (60 s) and never writes `last_notified`. Deployed on OC424 with
   upgrade9/9, identical client rows, fresh pre/post archives and two
   passing isolated restore drills. Exit closed 2026-11-04: the owner
   sent a test notification from the button and acknowledged the real
   receipt.
3. **v1.8.0 Probe Truth delivered; v1.8.1 published 2026-11-16 and deployed to
   OC424 the same day.** The uptime restart-count metric
   (`system.restarts`) shipped in v1.7.26 and the 50-node capacity/memory gate
   passed on 2026-11-04; see [`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md).
   v1.8.0 itself shipped as `v1.8.0/a92a242`; all 14 Agents were on v1.7.30
   at the later v1.8.1 panel cutover.
   Of the three v1.8.0 gates, two are closed and one is excepted rather than
   closed:

   - 64-theme browser/hydration/mobile visual gate. **Excepted**: the owner
     accepted confirmed third-party theme defects as non-blocking for v1.8.1.
     The original Next Pro archive still raises hydration #418, and a
     LuminaCustom mobile `/connections` click stays on `/` while the desktop
     link and keyboard activation navigate. Patched variants render, but
     reinstalling an online theme overwrites the patch; per-theme private
     routes and the remaining mobile interactions stay open.
   - Real external provider delivery. **Closed**: the owner confirmed receipt of
     a production Panel test message over the configured Telegram channel.
   - LAN ICMP and `tc netem` loss. **Closed**: isolated loss runs plus physical
     wired-LAN ICMP checks passed within their documented scope; TCP LAN
     calibration is separate.

   v1.9.0 exec-result history and the other v1.9 slices stay out of scope for
   v1.8.1. Agent versions were checked separately on November 23 (above).
   The second off-host destination decision remains with the owner.
4. **Still open acceptance.** Real remote notification receipt (a genuine
   incident, not the acknowledged test send) and MegaBox provider-billing
   equivalence; the latter needs provider-side data and must never be
   claimed from panel numbers alone.
5. **v1.9.0 next (v1.7.27 and v1.7.29 CSV; v1.8.0 Probe Truth released 2026-11-08, deployed 2026-11-09).** Metric CSV export
   on the node chart page — a wide CSV (time plus one column per metric
   series with tags preserved) of the loaded window, built from the same
   `public:queryMetrics` data the charts draw, with a shared quoting util
   and five-locale button. Deployed on OC424 with upgrade9/9, identical
   client rows, fresh pre/post archives and two passing isolated restore
   drills. The v1.7.29 correction replaces misleading v1.7.28 reconstructed
   history rows with retained bucket data and is now deployed. On 2026-11-23
   the owner downloaded MegaBox’s load-history CSV via its URL and confirmed
   the bucket headers and data rows. The built-in chart CSV button passed a
   separate isolated v1.8.1 browser check. Neither is an owner click on an
   export button: the deployed Emerald Insights node page has neither control.
   The deployed v1.8.2 admin node-row entry provides both buttons independently of
   the public theme. The owner confirmed both buttons on 2026-11-26; the CSV
   acceptance gate is closed. See [`METRIC-CSV-EXPORT.md`](./METRIC-CSV-EXPORT.md).
   Bounded exec-result history shipped in the v1.8.3 panel slice above. The
   v1.8.4 terminal-dialog slice is described below; cost forecast, roles UI,
   frontend budgets and the wider accessibility pass are separate slices.

**Terminal-dialog accessibility slice:** merged PR #167 traps Tab focus, restores the
previous element where possible, and defaults destructive dialogs to Cancel.
It also fixes the separately reproducible quick-open bug where Enter on Cancel
could select a highlighted suggestion and open a file. Mounted Chromium tests
exercise the actual file-manager delete and editor quick-open paths with stubbed
RPC, plus suggestion buttons, disabled submission, nested dialogs and mobile.
Follow-up preserves deliberate post-close focus and checks that submitting Go
to Line/Column focuses the real Monaco editor with the requested cursor;
cancelling still returns to the launcher. On 2026-11-26,
PR CI left a nested child open on Escape. Sending Escape at its first focus
also reproduced that result locally. The follow-up routes Escape to the dialog
containing the focused target before the document capture handler; composing
Escape still belongs to the input method. A desktop Orca check then found that
arrowing to a file changed only the visual highlight. Quick open now exposes
the highlighted option of an editable combobox. Orca reported the actual file
name after Down; IBus/libpinyin committed text and cancelled preedit without
opening a file or dismissing the dialog. See the [checks and their limits](./TESTING.md#native-terminal-dialog-check).
This is not cross-platform or human accessibility sign-off. The slice is
[deployed in v1.8.4](./DEPLOY-OC424.md#v184-panel-cutover-2026-11-26-utc).

**Trust budget (design only, 2026-11-17).** One number per node, computed on the
server from what the panel already stores: scheduled work versus stored points,
usable versus unusable samples, agent clock offset, rollup-versus-raw agreement
and scheduler delay, multiplied rather than averaged, `null` when a factor
cannot be computed. The interface shows the number and the dominant factor; the
calculation lives behind an admin API so it can be recomputed and explained.
[`TRUST-BUDGET-DESIGN.md`](./TRUST-BUDGET-DESIGN.md) records the definition,
thresholds, storage, job budget and acceptance. Nothing is implemented, and it is
not on `v1.9.0`'s committed list — [`LONG-TERM-PLAN.md`](./LONG-TERM-PLAN.md) owns
that. Four existing defects are prerequisites rather than polish: Windows load
average is published as 0 instead of unknown, the panel's traffic cycle day is
global while agents rotate on their own day, `disk` quality is dropped without
recording why, and no agent reports a clock offset at all. The measurement in that
document also shows what was optimistic: the probe covers 300 series while the
live roster is 21 registrations of roughly 30 series each, so its query times are
a floor, not a forecast, and the two factors that need `received_at` and `quality`
at ingest cannot be computed from the store at all yet.

**Hostname probe family selection (draft, 2026-11-05):** the reported
multi-node IPv6 hostname is rejected by the conservative mixed-family guard.
[`PING-DOMAIN-FAMILY-DESIGN.md`](./PING-DOMAIN-FAMILY-DESIGN.md) records a
proposed end-to-end, fail-closed solution and its Agent compatibility and
rollback gates. The transport-specific race and test plan is in
[`PING-FAMILY-TRANSPORT-DESIGN.md`](./PING-FAMILY-TRANSPORT-DESIGN.md).
An isolated Agent probe engine and WS handshake on both sides exist in draft
PR #170; the production dispatch hook is disabled. POST-only sessions and
production delivery/result integration remain open. The Agent has a
clock-independent, one-use permit/start fence. An isolated panel helper sends
a target-free permit request directly over the current WebSocket, orders its
sequence/write and consumes a bounded response under credential admission;
local race and simulated-peer loopback tests pass. The scheduler does not call
it. Agent probe execution and same-socket result writing now exist behind a
disabled-by-default dispatch hook, tested with injected DNS/dials; no
production probe consumes its ticket. An isolated per-session
registration now bounds pending dispatches and retains completed/canceled
tombstones until expiry; it rejects duplicate legs, expired leases and results
from retired sessions. **Local uncommitted follow-up (2026-11-05):** a draft
task guard, fail-closed mode column, synchronous metric writer and
result-admission helper have been added. A bounded WS-only handler now calls
the fenced admission helper under current-credential/current-socket admission;
the scheduler does not send pinned probes. A random persisted incarnation replaces the earlier
configuration hash, and the default-on assignment path renews it. Private
create/edit helpers and a real SQLite batch test exercise incarnation renewal;
public mutation/import paths remain gated and ID reuse is not yet fully solved
(see the later reservation checks and their limits below).
The helper currently holds the
node-specific session fence through its writer, but releases the global Agent
mutex before calling the store. Local race tests cover blocked injected writes,
other-node progress, replacement, disconnect, reset, rehandshake and expiry.
The synchronous writer now has a local, nonblocking real-store append: it
refuses contended locks and validates the whole small batch before changing
raw/hot data, without SQL or a background writer. A busy store, duplicate
timestamp, missing definitions, disabled metric or minute rollover can drop
an observation rather than block retirement; admitted points follow normal
hot-rollup durability. Real-store lock-contention, cancellation, atomicity,
rollup and concurrent-ingest tests pass locally with `-race`. Panel admission
time rather than dispatch time is used for the point. Isolated tests now also
exercise the real Agent against the panel's actual HTTP authentication and
WebSocket result handler, as detailed below. They do not prove scheduler
integration, hard real-time bounds, or the coverage impact of skipped samples;
integration remains gated. At this earlier checkpoint diagnostics were not yet visible;
see the later diagnostic snapshot follow-up. Nonempty pinned tasks are
deliberately skipped, and add/edit/import do not enable them. Configuration
import identifies ping tasks by the wrong field and must be repaired and
validated. No task, Agent or production configuration was changed, and
neither the designs nor the draft authorize a release.

**Agent execution checkpoint, local only (2026-11-07):** the candidate
Agent's real WebSocket entrypoint now enables the already session- and
one-use-ticket-fenced probe hook. A real production-entrypoint loopback test
performs the handshake, issues a permit, connects to a real IPv6 listener,
checks its IPv6 result and verifies replay does not dial again. The separate
fake-DNS multi-Agent tests use the same production enable function. The panel's
public mutation, production scheduler and family selector remain gated, and
POST-only nodes remain unsupported. No binary or release was pushed. The
focused Agent race suite passes; the unfiltered local suite still fails its
pre-existing public-network ICMP/TCP/HTTP tests because targets/DNS are not
reachable from this machine, so that run is not a full pass. The production
entrypoint loopback passes ten race-enabled repetitions. The isolated
browser-to-three-Agent flow also passes with the existing Playwright 1.58.0
environment after the first attempt failed because system Python lacks that
module; it remains a test-only scheduler and does not prove live reachability.
Another production-entrypoint test now exercises an actual local DNS exchange:
the Agent requests AAAA from its configured resolver and reaches an IPv6 TCP
listener without injected lookup or dial hooks. Five race-enabled repetitions
pass. This remains an isolated loopback test, not an OC424/node acceptance.
Agent rollout,
rollback, restore, configuration import and exact-commit CI remain open.

**Pinned reference timeout fix, local only (2026-11-07):** the independently
resolved reference probe reused its DNS timeout as the parent context for the
actual connection. When an attempted TCP/HTTP connection consumed that deadline,
it could be misclassified as canceled and omitted rather than recorded as a
failed probe. DNS and probe deadlines are now separate while the session context
still cancels both. Race-enabled tests distinguish a timed-out dial from session
cancellation for both protocols, across eight repetitions. This fixes the local
draft only; pinned tasks remain disabled in production.
After this change the executable three-Agent/real-DNS isolated test and the
mounted browser-to-three-Agent test each pass once under `-race`; both use an
injected test scheduler and do not establish production readiness or a real
node acceptance.

**Executable-Agent and restore-snapshot follow-up, local only (2026-11-07):**
an opt-in race-enabled test builds and starts three actual Agent executables in
a loopback-only Linux network namespace. Real local DNS sockets answer AAAA for
two Agents and no AAAA for the third; the first two write IPv6 TCP success
samples and the third records a DNS diagnostic without a false loss sample.
The panel scheduler remains test-injected, and the fixture is not live-node
acceptance. The startup-restore draft now journals the snapshot's SHA-256 as
well as the pending archive's digest; replacing a snapshot with another valid
ZIP is refused on restart. It also refuses a symlinked snapshot directory or
special/symlink entries instead of silently following them. The executable test
passes once under `-race`; the four-package restore/server suite passes 181
tests under `-race`. These are scratch tests, not proof against external writers,
all filesystem failures, or a production backup/rollback procedure. No
production process, task, Agent or backup was changed.

**Configuration review draft, local only (2026-11-07):** an isolated importer
preview now has a process-keyed review token over the parsed document and the
configuration state consulted by the transaction, including node credentials,
reported address-family presence, task incarnations and deletion reservations.
Apply rechecks it in its own transaction and refuses a missing, malformed or
stale token before writes; ordinary telemetry and address-value changes that do
not change family presence do not invalidate it. The key is never returned and
is regenerated on process restart. The focused config/import race selection
passes 72 tests. This is not public RPC/UI wiring: schema 1/2 handling,
sensitive-operation/audit, error semantics, concurrent external writers, browser
integration and release/rollback gates remain open. Preview/import stay gated.
The unregistered fixture subsequently gained actor audit messages and an
explicit committed-but-schedule-pending response. Authenticated HTTP and
WebSocket tests now exercise stale refusal and a newly reviewed import with an
integer above 2^53; the focused race selection passes 75 tests. A later local
change writes the fixture's audit row in the same transaction as its imported
configuration; SQLite fault injection confirms audit failure rolls back the
configuration, and a post-commit reload failure retains both configuration and
audit. Fourteen focused review/transport cases passed under `-race` at that
checkpoint. See the follow-up below for the later sensitive-operation gate;
cross-process isolation and a registered/public import endpoint remain open.

**Configuration import follow-up, local only (2026-11-07):** the public import
remains disabled, but `admin:importConfig` is now marked sensitive even while
disabled. A test temporarily binds the draft handler to that method and checks
real authenticated HTTP and WebSocket 2FA refusal/success and atomic actor
audit; it restores the disabled handler afterwards. The frontend draft requires
the server's 64-character review token, sends it and an optional one-time code,
and discards the review after any import attempt. Schema 1/2 documents containing
tasks or maintenance windows are explicitly refused: their panel-local numeric
IDs cannot establish cross-panel identity. Legacy documents without those
entities can use the reviewed path; the token binds the original schema. A
768 KiB document and 2048-record limit bound this draft, and a concurrent
SQLite test permits only one commit for two identical reviewed updates. Focused
race tests and 15 mounted browser cases pass, including display of implicit
default-on task assignments caused by newly imported nodes. This does not prove MySQL or
PostgreSQL isolation, comprehensive external-writer exclusion, complete public
wiring, or a safe pinned-task downgrade, and does not authorize a release. A
separate SQLite WAL fixture using two connections and the production-style
`_txlock=immediate` shows a preceding external update invalidates the review
and a writer arriving during the import waits for its commit; this does not
prevent a later external write or test other SQLite connection settings. The
main configuration DB currently supports SQLite only; MySQL/PostgreSQL apply
to the separate metric store. The 768 KiB
document limit also remains subject to the existing 1 MiB total RPC frame limit.

**Startup restore follow-up, local only (2026-11-07 09:35 UTC):** startup now
revalidates a pending ZIP, including manually placed archives, before touching
the data directory. A successful, uniquely named and synced pre-restore
snapshot is journaled with the pending archive's SHA-256 before cleanup starts.
Failures abort startup before opening the database. A restart resumes only if
the journal's archive hash and original snapshot still match; a missing archive,
changed archive, corrupt journal or missing snapshot requires operator
inspection. Extraction checks file sync/close and syncs created directories.
Account commands and new restore staging also refuse an outstanding journal.
Scratch tests simulate a destructive-phase interruption, repeated restarts,
changed archive, missing snapshot, archive-free journal and name collision;
the seven-package race suite passes 191 tests. This is not proof of atomic
cross-database backup, immunity to external writers or every power-loss and
filesystem failure. Do not start an older binary over an unresolved journal.
Subsequent focused tests pass 179 cases across four race-enabled packages,
including two fresh-process starts with an invalid archive; earlier inert
pending archives and journal staging evidence survive a later restore. The
directory sync has a Windows-specific implementation that cross-compiles, but
its actual filesystem behavior still needs the Windows CI run.
The current draft remains uncommitted and undeployed. A fresh read-only check
at 09:32 UTC found OC424 on v1.7.29/94e1973, healthy, zero restarts and 50%
root usage. No production restart, backup, task, node or token was changed.

**IPv6 local follow-up (2026-11-07 02:45 UTC):** an opt-in Chromium test
now exercises the mounted family selector through a real administrator session,
REST/RPC bridge, scratch database, isolated scheduler and three real Agent
test processes. Fake DNS and an IPv6 loopback prove a successful IPv6 sample,
a no-family diagnostic without false packet loss, and a disabled Agent that
receives no probe; pinned work does not enter the legacy queue. Anonymous
requests and the real production pinned-add method are rejected. The panel
smoke CI job now invokes this test. This is an isolated test-only path, not
production wiring or live acceptance.

A shutdown audit found that a failed report-batcher flush replied with an
error while the caller waited indefinitely for the retained worker to exit.
The local fix returns the error, retains the accepted queue for retry, and
allows concurrent stop callers to observe completion. Node metric cleanup now
also drains queued records and fences local store transitions. Focused race
tests pass, but cleanup still has no durable node-deletion journal or safe
ID-recreation policy, and the server can continue shutting down after a flush
error or deadline. These changes do not supply a production rollback procedure.
SQLite metric split/merge now rejects physical file aliases as a preliminary
check; it cannot fence other writers or path replacement. Production pinned
creation, scheduling, Agent hook, and import/preview remain gated.

**Backup and shutdown audit, local only (2026-11-07):** a synthetic current
minute reproduced a missing sample in the old panel download snapshot: SQLite
contained no rollup yet even though the live store had accepted the point. A
draft panel-download path now fences process-local report admissions, drains
the accepted queue and snapshots SQLite plus the in-memory summaries; it leaves
the live store unchanged. A subsequent scratch restore exposed a second defect:
sealing an unfinished 5-minute/hour parent in the copy let continued writes
replace its pre-snapshot contribution. The local draft now seals only parents
past their grace window. Open parents remain reconstructible from durable
children; a missing/mismatched child or a pre-existing durable parent/ancestor
fails the snapshot and removes its incomplete destination. Reopening the copy,
continuing the same window, closing it and checking SQLite integrity now pass.
Higher-tier reads include disjoint pending finer parents and reduce rate samples
by source bucket; filtering, aligned windows, percentiles, budgets and mixed
pending levels have local regressions. A separately reproduced imported-parent
collision formerly caused double counting and could overwrite the imported row:
the draft now rejects a conflicting durable ancestor on reads and sealing rather
than guessing which history is complete. These process-local checks do not fence
another Store instance or external SQL, and their cost on the real fleet has not
been measured. Current-minute hot samples have not yet propagated to coarse
parents, so the new reads do not establish real-time completeness. The copy retains
minute aggregates, not the ten-minute exact raw window. Other synthetic tests
cover WAL, queued reports, hot replacements, concurrent batch writes, failure
cleanup and retry. This is not a cross-database or cross-process snapshot, and raw
SQL or a separate writer can bypass its fence. The main DB and filesystem are
still captured independently. Importantly, **MAC-WAN's
installed encrypted producer uses its own external SQLite snapshot, not this
panel-download path**; its database snapshots and prior successful restore
drills do not include or prove capture of queued/hot memory. Its exact RPO and a
coordinated off-host handoff still need design and a real isolated recovery
test. No production backup script or timer was changed.

Store close now leaves hot buckets and the active handle available when a
pre-commit flush fails, and a synthetic lost-acknowledgement test confirms that
an uncertain commit blocks a blind retry. Reload first persists the active hot
buckets and refuses replacement on failure. These are process-local safeguards,
not crash durability: shutdown still proceeds after cleanup errors, and
reopening/replacing a store can reconstruct pending parents only from retained
children. A separate scratch test now reproduces a pre-existing late-upsert
defect across a clean reopen: a persisted 10 followed by a new 20 and its
replacement 30 in the same minute ends as 30, not 40, because the new raw
cache lacks the old point. A subsequent baseline-aware reconstruction now passes
that scratch regression and preserves label transitions and sketches; ambiguous
older identities fail closed rather than being guessed. `PersistHotRollups`
before same-store reload is still not a downgrade protocol. None of this supplies
a production rollback coordinator.

**IPv6 local reliability follow-up (2026-11-07):** filtered series deletion
now preserves other tag sets' cached baselines and partial-deletion markers;
the raw and hot paths share one timestamp. A write that reaches memory but then
fails maintenance returns an explicit accepted outcome so the report/ping
batchers do not replay it; SQLite fault injection covers pre-commit failure,
coarse failure and replay. An ambiguous queued report is retained and blocks
later reports of that node, while other nodes can progress; pings use the same
rule per series. This is bounded memory with error logging, not durable
quarantine or an operator reconciliation workflow. A persistent ambiguous
record can still fill the queue, and a crash can lose accepted in-memory work.
Imports reject overlap with pending coarse windows; coarse-only history and
retention invalidate unsafe minute assumptions. `DeleteBefore` also removes
fully deleted pending parents. Space reclaim, schema migration and restructure
now coordinate with process-local snapshots; a missing or non-SQLite active
metric store no longer silently falls back to a default-path file in UI backups.
Coarse reconstruction now refuses to replace a differing durable parent,
since the finer source may have been expired; imported bucket boundaries and
first/last times are validated. Retention cleanup removes fully expired pending
hot/coarse buckets, but refuses cleanup if a still-retained coarser tier needs
an unflushed source or startup recovery has not run. Tests cover recovery and
subsequent cleanup, but no automatic reconciliation of repeated failures is
claimed. Explicit history discard clears pending parents.
Lost-COMMIT fault injection covers deletion, disabling, retention, discard,
representative/rollup imports and coarse rebuild: an uncertain outcome fences
subsequent supported mutations, flushes, snapshots, discard and reclaim for
that Store instance. Imports and rebuild now take the exclusive retention
fence, and rebuild refuses unrecovered coarse state. This is a fail-closed in-memory alarm, not a
durable transaction journal or reconciliation procedure; process restart,
external SQL/writers, other Store instances, cross-database atomicity and
filesystem replacement remain outside these fences. Legacy migration can now
stop on a conflicting parent rather than overwrite it and needs an operator
recovery workflow. Per-metric cleanup of a disabled definition now removes its
pending raw, hot and coarse data too, preventing re-enablement from reviving
the cleaned history. A conservative store-migration import now rejects a
differing existing aggregate or type/unit/retention instead of overwriting
destination data; identical rows are retained without rewriting. Batches and
metrics still commit separately; status identifies conflict or uncertain
commit without including DSNs. External writers or another Store instance are
not fenced. Conflict resolution and cross-tier reconciliation remain open.
SQLite tests exercise the destination conflict; MySQL/PostgreSQL integration
coverage is added but still requires configured servers or exact-candidate CI.
SQLite-to-SQLite migration now checks filesystem identities before opening the
source as well as after opening it; this avoids opening a hard link under a
second WAL name in the normal stable-path case. A missing, in-memory or
unsupported source URI fails closed rather than creating an empty source.
The checks are not an exclusive cross-process or path-replacement lease, and
the pre-existing source opener can still auto-migrate a distinct source.
The SQLite snapshot draft also refuses to create an archive while startup
coarse recovery remains pending; a fixture verifies cleanup and successful
retry after recovery. The installed MAC-WAN producer still does not use it.
The earlier local nine-package panel race run for this follow-up passed 1,307 tests;
the Agent pinned/local test selection passed 119, and the opt-in isolated
Chromium-to-three-Agent test passed once. These do not enable the feature or
substitute for exact-commit CI and live acceptance. On 2026-11-07 04:11 UTC,
OC424 was healthy and its root disk was 50%. The executor's reproducible Go
build cache was cleared after the tests, reducing its root usage from 81% to
72%; user data and `.runtest` were not removed.
After that run, imported rollup metric/entity names were additionally checked
for valid UTF-8. The latest nine-package race run after the local
durable-ancestor/rate fixes passed 1,320 tests. On 2026-11-07 04:48 UTC a
read-only check found OC424 still healthy on v1.7.29, its site returned HTTP 200,
and its root disk was 50%. Final candidate CI, complete release checks and
live acceptance remain necessary. A subsequent isolated SQL run used the
digest-pinned PostgreSQL 17 and MySQL 8.4 CI images with generated test
credentials and loopback-only disposable containers. It passed the race-enabled
coarse-recovery and aligned-read selection, including a new imported-ancestor
read/seal conflict case on both backends with one database connection. The
containers were removed; this is not exact-commit CI or a production test.
These changes are local only. A five-package race run after
the first retention changes passed 570 tests; focused race tests after the
discard/reclaim changes passed 21. The isolated browser-to-three-real-Agent
fixture and 119 Agent pinned race tests passed earlier. A fresh full run and
exact candidate CI remain necessary; no deployment or live task acceptance is
implied.

**IPv6 local correctness follow-up (2026-11-07):** supported queries and
retention mutations on the same metric Store now serialize across deletion,
flush and uncertain COMMIT boundaries. A nine-package race run after the lock
and SQL predicate regressions passed 1,390 tests. This is process-local: other Store instances and
external SQL bypass it; long reads can delay writes and a nonblocking pinned
append may skip an observation. SQLite recovery and transfer tests also cover
pre-1970 aligned buckets; the signed indexed parent-range query passed against
SQLite and disposable MySQL 8.4/PostgreSQL 17 instances. A separate SQL
predicate test covers the int64 endpoints and deliberately unaligned parent
rows; this does **not** establish extreme timestamps as supported by the rest
of the rollup engine. A synthetic SQLite startup probe with 27 metrics, 594
series, 498,960 rows and a 345 MiB file measured 168 ms to open and 153/164 ms
for warm scans on this executor. It is not a production or concurrent-load SLO.

Agent probes previously inherited their original session deadline even if the
session renewed, causing premature cancellation. The local session timer now
tracks timely renewals, expires without traffic and rechecks a queued callback
against the current session. An additional fault test reproduced a blocked
handshake write holding the session lock past expiry; control writes now wait
only within a bounded deadline and a busy writer can complete first. Unit race
tests cover expiry, replacement, continuation across renewal and the blocked
write. After these changes the isolated real Agent/actual HTTP and WebSocket
transport test and the Chromium-to-three-Agent fixture passed. These fixtures
use fake DNS and opt-in hooks: they do not enable or validate production pinned
scheduling. The Agent full race run failed external ICMP/TCP/HTTP tests whose
public targets or IPv6 paths were unavailable; running the remaining suite
passed 449 tests across 17 packages. These failures are not proof of a product
regression or live target reachability. Read-only OC424 inspection found
v1.7.29/94e1973 healthy and the root filesystem at 50%; no production switch,
node change or backup change was made. The MAC-WAN producer, cross-database
backup boundary, downgrade, import, final candidate CI and live acceptance
gates remain open.

Two further scratch-only rollback experiments passed. After a clean close,
both sides of a metric split can reconstruct an unfinished coarse parent from
their persisted minute children. A separate 48-hour downtime simulation also
reproduced that the experimental merge revives archived rows which normal
retention would have expired. It has neither a cutover time nor a binding to
the effective tier retention policy. These experiments do not authorize a
production split, merge, rollback or retention change.

**Shutdown follow-up, local only (2026-11-07):** stopping the batch worker used
to leave a gap in which a late report could fall back to synchronous ingest.
A terminal shutdown fence now waits for admitted report writes, refuses later
ordinary and pinned writes, and drains the accepted queue before store close.
The scheduler now tracks its callbacks, including replaced/removed jobs, and
waits before plugin and store teardown; it does not track child goroutines
spawned by those callbacks. Critical cleanup failures stop dependent cleanup,
but the caller still exits and an external supervisor may kill the process;
this is not durable recovery or a zero-loss guarantee. An isolated subprocess
with file-backed stores verifies scheduled and queued observations after a
successful close and reopen. Race tests cover a blocked drain, retained queue,
concurrent scheduler registration and timed-out/retried scheduler drain. The
same stopped synthetic databases were also encrypted with a throwaway age
identity, verified and extracted with the real producer, then reopened to
check the synthetic task and the queued and shutdown-time samples. The test uses a detached scratch
copy whose metric DSN is rewritten for the producer; it neither boots the
restored panel nor establishes a live cross-database or filesystem cutover.
Its opt-in CI step is separate from the existing offline-panel restore drill.
The first extraction fixture used a non-private parent and was correctly
refused; after moving the destination under the private directory, three
race-enabled repetitions pass. The old deployed binary lacks these changes, so
its shutdown cannot inherit this
proof. An offline coordinated backup, external writers, complete child-worker
drain, graceful termination budget and restart-on-failure policy remain open.
At 06:07 UTC a read-only OC424 inspection found Docker's default stop grace and
`unless-stopped` restart policy. Those settings do not establish that the old
panel has time to drain before a forced kill or that a failed shutdown stays
stopped. They were not changed.
One scratch plugin experiment confirmed that `unload()` can start an
unawaited `server.call`: the JavaScript runtime closes while that independent
admin RPC is still running. The draft now tracks such calls at manager level,
cancels and waits for them after unload, and refuses further calls during
shutdown; a blocked synthetic RPC proves timeout and retry behavior. Plugin
filesystem work, callbacks that spawn other goroutines, notification workers,
active WebSockets and a durable failure path remain outside that narrow fence.
These changes do not establish coordinated shutdown.

A fresh local 12-package race run passed 1,494 tests after correcting a
time-dependent snapshot fixture: its supposedly closed hourly bucket was still
inside the ten-minute grace immediately after the hour. Five repetitions of the
closed/open-parent snapshot cases pass. The isolated real-Agent transport and
browser-to-three-Agent tests also pass after the latest Agent timer change;
they still use test hooks and fake DNS, not production scheduling or real
reachability. Plugin and scheduler shutdown additions were tested separately;
the entire current candidate has not passed exact-commit CI.

**Shutdown follow-up, local only (2026-11-07 06:50 UTC):** the preceding
paragraphs describe earlier drafts, not the deployed binary. The current
draft now joins ping scheduler child and pinned-dispatch workers, bounds
plugin unload with the cleanup deadline and joins unawaited `server.call`
and `server.getConfig` operations. It closes and joins hijacked WebSocket
handlers and close hooks, joins detached terminal forwarders, and fences
configuration reloads, notification timers/sends, asynchronous metric deletion
and the remote-upload sweeper before their dependencies close. A failed async
metric deletion is retained as a shutdown error, not silently treated as a
successful backup boundary. Background notification sends share the provider
lifetime lock with provider replacement. These are process-local, terminal
fences; timeout still causes process exit and external supervisors can kill or
restart it. They do not cover every plugin-host task, external writer, backup
restore's direct `os.Exit`, guided migration, or all filesystem effects.

In an isolated subprocess, a blocked WebSocket handler wrote a synthetic ping
sample as it closed and a canceled notifier wrote the synthetic task name;
both were present after the queued and scheduled samples had drained, the
file-backed databases had closed, and the real encrypted backup producer had
verified, extracted and reopened them. Three race-enabled repetitions pass.
This fixture rewrites the scratch metric DSN and does not boot the extracted
panel or establish a production dual-store/filesystem boundary. The first
attempt was rejected by the real WebSocket origin check because the fixture
omitted `Origin`; the same-origin fixture passes. Shutdown, WebSocket,
notification, plugin, upload and metric-cleanup timeout/race tests also pass
locally; exact-commit CI and the old arm64 executable remain unverified.
At 06:44 UTC a read-only OC424 recheck showed `v1.7.29/94e1973`, healthy,
zero restarts, default Docker stop timeout, `unless-stopped` and 50% root
usage. No production restart, task, Agent, token, timer or backup was changed.
The pinned feature gates and the old-image rollback/late-result and retention
blockers remain open; this checkpoint is not a release or live acceptance.

**Restore and shutdown checkpoint, local only (2026-11-07):** a failed first
shutdown is now terminal for that `App`: concurrent and subsequent callers
receive the same error and cannot rerun partial cleanup as a successful restore
handoff. Fatal listener errors use the same HTTP-draining path. A scratch
subprocess covers failure, concurrent retry, lease retention and fresh startup
without applying the inert `.backup-pending-*.zip`; another verifies fatal
shutdown waits for an active HTTP request. A guide HTTP/worker drain failure
likewise prevents a later process shutdown from publishing a staged restore.
Uploaded archive data and its staged directory entry are synced; publication
uses an exclusive hard link and directory sync. A
failure after linking is **uncertain**: `backup.zip` may be eligible at the next
startup even though shutdown reports an error. The data lease only coordinates
cooperating new binaries; it cannot fence the deployed old binary, external
SQL, or escaped plugin subprocesses.

The upload validator now rejects unsafe, duplicate or conflicting ZIP paths,
reserved restore paths and database journals, verifies each entry's size and
checksum, and runs SQLite `quick_check` on both the main and optional metric
DB. These checks do **not** establish logical cross-database consistency,
atomic asset capture, or successful extraction under disk/filesystem failure.
The later startup-restore follow-up above also validates a manually installed
`backup.zip`. Account CLI commands acquire
the cooperating data lease, require an existing DB and refuse a pending restore
instead of starting a second writer or accidentally triggering a restore.
Neither these nor migration-worker and panel download changes are deployed.
Failed and uncertain handoffs and retained staging archives need operator
inspection as described in [`ENCRYPTED-BACKUPS.md`](./ENCRYPTED-BACKUPS.md);
no automatic cleanup was run. Local server, backup and command race tests pass;
this is not full exact-commit CI or a real two-database restore drill.

**IPv6 local checkpoint (2026-11-06 21:47 UTC):** no release, Agent update,
live task, backup or OC424 deployment has been made. Public pinned creation,
the production scheduler and Agent probe hook, the family selector, and both
configuration import RPCs remain disabled. A completed rollout and real-node
acceptance are still open.

Report/store transitions now take an admission fence before flushing queued
reports and acquiring the exclusive store lease; synchronous pinned, queued
legacy ping and ordinary report writes fail fast while the fence is held.
Focused race tests cover the drain/fence and unrelated history, but an Agent
WebSocket notification rejected during that interval may lose a sample. This
has not been assessed under production load and the fence does not protect old
binaries, another data directory, external SQL writers or deleted lock files.

Ordinary configuration exports now allow only reviewed scalar setting keys;
database DSNs, migration fingerprints, discovery credentials and unknown
settings require sensitive export. Notification provider credentials remain
excluded even from that export; arbitrary free-text metadata is not guaranteed
secret-free. The disabled importer refuses changes to metric-store or
unreviewed settings. Migration status and errors no longer include DSNs or
driver error text, and writing its fingerprint uses the quiet transactional
settings path. A synthetic failing connection verifies the status behavior.
This is not a security audit of every metric connection/recovery error path.

The local transactional importer is still disabled. Its task-creation fence
now also covers legacy creation, preventing a new task from appearing between
guard enumeration and the import transaction. The standalone document parser
rejects unknown or differently cased envelope fields, duplicate keys, trailing
data and excessive nesting. The draft import binder now uses original RPC
bytes, accepts either an object or untouched `document_json` text, and rejects
ambiguous request/parameter keys. Browser imports send original text; new
separately registered text exports avoid JavaScript integer rounding and the
credential-bearing variant has the same step-up/audit boundary. Synthetic
real HTTP/WS calls to a test-only transaction validate the path, including a
traffic limit above 2^53. A mounted browser fixture confirms untouched text is
handed to the callback; it is not a full live browser-to-RPC import. Schema 1/2
compatibility, settings validation, audit/step-up for import, preview/apply
staleness and real UI/RPC integration remain open; three old success tests
remain skipped. Exports are configuration documents, not database backups.

The config, metricstore and RPC suites passed 606 tests before this checkpoint;
subsequent focused race runs passed 56 tests across config, guards, tasks and
RPC, plus the migration status/source cases. These are local tests, not the
exact release commit or live acceptance. In this follow-up 47 focused race
tests, 467 config/RPC tests, 218 frontend unit tests, lint, TypeScript and 11
mounted config browser cases pass; the isolated old-image delete experiment
also passes. At 21:47 UTC OC424 was healthy on
v1.7.29/94e1973 with root disk at 50%; at 21:47 UTC MAC-WAN was reachable,
root disk 38%, and timers active. The next automatic backup trigger has not
yet established recovery from its previous lock-conflict failure.

The old-image rollback experiment proves the old result handler accepts
late legacy samples for a parked task and its delete path erases persisted
parked metrics before the main-DB trigger rejects deletion; the isolated
archive survives. A previously accepted queued result then repopulated the
old store at shutdown, and scratch merge excluded it. This does not establish
that a live downgrade is safe; parking is not a safe downgrade.
An offline two-store quarantine/merge strategy, failure recovery, isolation
from old/other writers, the actual arm64 image, and its operator procedure
must be designed and tested before treating any downgrade as safe. Stable
release publication may auto-update unpinned Agents, including at startup
before a panel target is received; verify a safe canary plan rather than
assuming a target-version setting controls all nodes.

**IPv6 local deletion/recovery follow-up (2026-11-06 16:00 UTC):** deleting a
task now commits a durable ID reservation with the main-database delete before
touching its separate metric store. Cleanup flushes accepted queued results,
removes each metric and marks the reservation complete; it is retried after
failure or restart. A completed reservation remains, and the supported auto-ID
creation paths reject it. A bounded, oldest-attempt-first retry prevents a
damaged/live ID from starving other pending reservations and logs each failure.
SQLite fixture tests reopen two file-backed stores after interruptions at main
commit, queue flush, partial/full metric deletion and completion; they verify
retry, retained unrelated history and reservation. These are orderly reopen
simulations, not a power-loss or multi-process proof. A real authenticated
legacy result/queue/deletion lifecycle and local race tests also pass.

The reservation is not yet a complete identity boundary: direct SQL, a future
importer, legacy results arriving during a downgrade, and multiple panel
processes do not share its in-process task guards. In particular, changing or
migrating the metric store after a completed cleanup can reintroduce historical
rows for a deleted ID. A future import or migration path must preserve the
reservation and prevent stale metrics from being attached to another task.
Do not enable or deploy this draft until that boundary, configuration import,
rollback, and the other release gates are resolved. No production mutation or
Agent update was made in this follow-up.

The local Agent resolver also now honors that node's configured custom DNS
while still requesting only the pinned address family. A loopback DNS server
test confirms an IPv6 request reaches that configured resolver as AAAA-only;
this does not establish how a live node's DNS is configured or whether it can
reach the target. The panel and Agent reject bracketed hostnames and bracketed
IPv4 HTTP authorities rather than accepting targets the actual dialer cannot
probe. Focused race tests pass locally; all deployment gates remain unchanged.
Pinned create/edit drafts now reject duplicate or malformed assignments, check
assigned nodes exist in the transaction, and acquire the relevant node guards
before task guards. The scheduler defensively deduplicates previously stored
rows. An assignment query initially exposed GORM's `StringArray` SQL-valuer
binding as one parameter rather than an `IN` list; it is converted explicitly to
`[]string` here and in the draft importer, with actual changed-assignment tests.
Node-deletion races, default-on creation coordination and cross-process paths
still require integration review; this is not yet a complete public mutation
path.

**IPv6 local follow-up (2026-11-06 17:00 UTC):** legacy monitoring import
now cleans reserved task history before writing, excludes reserved task IDs
from its source stream, and rechecks before completion. An interrupted SQLite
fixture retries without restoring deleted history and preserves other tasks.
Store-to-store migration also holds a process-local identity fence against
task deletion and drains already accepted report batches before it takes the
exclusive store lease. A race test covers the fence and queued-ping drain;
external writers and other panel processes are not fenced.

Configuration import has a **local, disabled draft**, not a production-ready
replacement. Startup backfills stable per-task/window configuration identities;
schema-3 exports carry them separately from local numeric IDs. The isolated
transactional importer generates destination IDs, refuses a deleted task
identity, preserves pinned measurement semantics, and creates new nodes and
default-on assignments in the same transaction. A SQLite fixture covers numeric
ID collisions, preview rollback, failure atomicity and repeated import. Schema
1/2 imports remain refused by this draft pending an explicit compatibility
policy; public import/preview are still disabled and the existing success tests
still skipped. This adds an as-yet unreleased schema migration and needs further
security, credential, compatibility, event, cross-process and recovery review.
The experimental rollback snapshot was updated to include the new identity,
but is still **not** a safe production downgrade procedure. No production
configuration, token, binary or Agent was changed.

The full local panel suite passes 2,414 tests across 105 packages with only the
existing three external GeoIP tests excluded; an initial run found that the
real-Agent helper fixture had not created the new reservation table, and it was
corrected before the passing rerun. The Agent suite passes 441 tests with the
three CI-excluded live ICMP/TCP/HTTP suites omitted. An earlier Agent command
used the wrong exclusions and failed those external-network cases (20 failures);
that is not evidence of a regression or a successful real-network probe. These
are local results, not exact-commit CI or production acceptance.

At 16:55 UTC OC424 was healthy on v1.7.29/94e1973 and root disk was 51%;
MAC-WAN was reachable at 16:59 UTC, root disk 38%, daily timer active. The
next scheduled backup has not yet run; the prior lock-conflict failure is not
closed. These read-only checks are not a fresh backup or an acceptance test.

**IPv6 local follow-up (2026-11-06 16:30 UTC):** the draft now reconciles
reserved task IDs before activating an existing metric store and filters them
from store-to-store rollup migration. Reconciliation also runs on the old
active store before replacement so its close cannot flush a deleted hot bucket
back into an aliased target. A migration refreshes reservations before it
reports success; a deletion concurrent with that final check still relies on
the durable pending-cleanup retry. SQLite tests cover stale source and target
stores, a live-ID conflict, same-store reload, retained unrelated history and
the ping writer's replacement fence. This does not fence a second panel process,
direct SQL, old binaries or external writers. New-node creation and its
default-on assignments now share a roster/node/task lock order and one main-DB
transaction, including pinned generation renewal; failed assignments roll the
node back rather than leaving a partially configured credential. Focused race
tests cover the roster, deletion ordering and transaction rollback. These are
local draft changes, not a deployed fix; import, multi-process exclusion,
rollback and production transport gates remain open.

**IPv6 follow-up (2026-11-06):** the owner confirms MegaBox or Riven alone
can be selected, while two or three nodes reproduce the guard. The guard is
based on each node's reported addresses, not on the task's name or a live DNS
lookup: one node cannot mix paths *between nodes*, but a dual-stack or
unknown-address node in a multi-node hostname task makes the address family
ambiguous. The executor's lookup returned AAAA and no A for the target at
11:07 UTC, which is only a transient resolver observation and not proof of
the nodes' answers or future behavior.

**IPv6 local checkpoint (2026-11-06 13:43 UTC):** the HTTP probe now binds
the Go HTTP transport's detached DNS/dial context to the probe deadline and
session cancellation. Before the change, a request timeout could return while
a dial remained active and its outcome could lose the fact that an IPv6 dial
had begun. It records the selected family at dial start, treats a timeout after
that point as a probe failure, and does not turn a canceled session into loss.
Isolated DNS-timeout, slow/fast dial-timeout and retirement cases plus the
Agent `TestPinned*` race suite pass. Context cancellation is cooperative and
does not constitute a real-network or production verification. The isolated
real-handler/real-Agent slow-scheduler case also passes after this change,
with fake DNS and a test-only dispatch hook. The feature remains disabled
and all release blockers below remain open.

**IPv6 local checkpoint (2026-11-06 13:28 UTC):** the dispatch ledger now
refuses an overlapping attempt for the same task and session until every
expected leg is consumed or the bounded dispatch expires. Previously each
new dispatch superseded the older result; a slow probe could therefore be
starved indefinitely by a shorter interval. An isolated real-scheduler,
real-Agent/HTTP-handler test holds an IPv6 dial across two one-second schedule
ticks, verifies no second probe is sent, then admits exactly one IPv6 result.
It uses a fake resolver and an explicitly enabled test-only Agent hook; this
does not establish production coverage. Lost results can still hold a slot
until expiry and scheduler overload can skip samples. A Go DNS `IsNotFound`
now remains the generic DNS-failure diagnostic because it cannot reliably
distinguish NXDOMAIN from a missing A/AAAA answer; neither is recorded as
packet loss.

Configuration import **and preview are temporarily disabled for all
documents** in this local draft, including legacy configurations. Export
remains available; a schema-2 pinned export is inspection-only and cannot be
restored by the importer. The UI directs recovery to encrypted database
backups. This is an unresolved user-visible regression, not a deployable
replacement for a transactionally correct importer. Three existing successful
import tests are explicitly skipped; identity mapping, cross-entity atomicity,
configuration change notifications and safe coexistence with pinned tasks
remain to be implemented and tested. No such restriction is running on
OC424.

After the slow-probe change, the focused Agent and panel `-race` suites,
the isolated real-handler/scheduler Agent fixture, and 16 mounted browser
cases pass. The provider browser fixture also verifies that an older successful
schedule response cannot hide a newer pending state. The first full frontend
run failed two fixture contracts (a new
module alias and the added localized keys); those tests were corrected and
the 218-test Node suite passes. The first current-source frontend build
failed because a new TypeScript constructor used parameter properties while
`erasableSyntaxOnly` is enabled; it was corrected. Final-source lint and build
pass (with existing Rollup annotation and large-chunk warnings). The initial wide panel race run
also exposed tests assuming overlapping dispatches and a test waiting forever
after an early delivery failure; the fixtures were corrected and the focused
panel pinned race suite passes. These results are local, not exact-commit CI.

At 13:22 UTC a read-only OC424 check showed v1.7.29/94e1973, a healthy panel
and root disk at 50%; MAC-WAN was reachable at 13:24 UTC with root disk at
37%. This is not a fresh backup or restore proof. No production mutation,
Agent update, release or deployment has been made. The public add/edit path,
production scheduler, Agent probe hook and family selector remain gated.
Safe downgrade over the current two databases, transactional import, bounded
Agent rollout, exact-candidate CI and fresh MAC-WAN pre/post recovery drills
remain release blockers. A delayed/unsolicited legacy Agent result can still
pollute a parked task on v1.7.29, and its delete API can remove metrics before
the main DB trigger blocks the delete; the experimental parking helper is
not a production rollback plan. Never overwrite live databases with a backup.

**IPv6 local follow-up (2026-11-06 12:10 UTC):** the experimental rollback
research now retains and parks pinned task rows rather than deleting them,
preserving parent IDs and avoiding SQLite cascading deletes. The SQLite tests
exercise FK preservation, sealed rows, damaged state and all-or-nothing
restore; an isolated v1.7.29 amd64 image test boots normal service against a
fresh synthetic fixture. That actual old binary still accepts a legacy
`agent.pingResult` for a parked task: parking does **not** fence the separate
metric store, and the old delete path can remove history before a SQL trigger
rejects the delete. This is a confirmed release blocker, not a usable rollback
procedure; details and test limitations are in
[`PING-FAMILY-ROLLBACK-DRAFT.md`](./PING-FAMILY-ROLLBACK-DRAFT.md). There is no
production rollback CLI and no live rows or metrics were changed.

The draft create/edit path now explicitly reports when persistence succeeded
but schedule reload failed, including the created ID and a no-duplicate-retry
message; the old REST bridge displays the message but omits structured RPC
error data. A process-local pending flag triggers a 30-second scheduler retry
only after failure, and successful reconciliation clears it; startup always
attempts an initial load. Focused SQLite/RPC/reconciliation and Agent tests
pass with `-race`. A failed reconciliation-job registration, persistent errors,
full browser localization, and a real end-to-end production rollout remain
open; this is not an assertion that scheduling is healthy. The separate
configuration importer still has identity, mapping and atomicity problems.

Read-only OC424 checks at 12:01-12:10 UTC still show v1.7.29/94e1973,
healthy with zero restarts, 14 reported nodes, root disk 50%, and both SQLite
`quick_check` results `ok`. Agent versions remain 10 x v1.6.24, one v1.6.25,
two v1.7.1, one v1.7.29; version alone does not establish current-session
capability. No new candidate, panel/Agent deployment, backup or live task was
created. The earlier scheduled MAC-WAN lock failure still requires observation
of a later successful scheduled trigger.

**Further IPv6 safety work (2026-11-06 11:35 UTC, local only):** configuration
exports now preserve explicit address families rather than refusing every
export when a pinned task exists. A pinned export uses schema 2, deliberately
refused by both the current schema-1 importer and older panels; it does not
export the runtime generation. Invalid family/generation combinations refuse
the export. Legacy exports remain schema 1. This is an export-only archive,
**not a restorable configuration import**: the planner's identity, node
mapping and partial-application issues remain unresolved, and import/preview
still refuse while pinned tasks exist. The configuration page explicitly
warns in five locales that a schema-2 archive is inspection-only and directs
recovery to an encrypted database backup; its mounted browser fixture passes.

The Agent draft now cancels its old session and immediately requests a new
challenge after a rejected active-session renewal, without retrying an old
panel that says the handshake is unsupported. An isolated, race-enabled real
Agent/real panel-handler/real scheduler fixture with a production 25-second
handshake cadence verifies a no-sample gap following an authenticated POST,
followed by a correctly tagged IPv6 sample after re-handshake. The fixture
uses fake DNS, a test-only probe hook, a one-second task interval and regular
test requests to keep the socket alive; it does not establish production
coverage or remote Agent behavior. An earlier fixture failed because it sent
only WebSocket control frames, which did not reset the panel's application
read deadline; the corrected fixture uses ordered application messages.

At 11:22-11:33 UTC the live panel is still v1.7.29/94e1973, healthy/restart0,
root 50%, both databases pass read-only quick checks, and 14 node UUID/token
pairs match digest `a1dc45812f0174f432eccf185fddd2bc1439fed8965fdf21ec8ece03a83d40d6`.
Reported Agent versions are 10 x v1.6.24, one v1.6.25, two v1.7.1 and one
v1.7.29; no update targets are set. Reported versions are not proof of a
current session's capability. A stable release can cause periodic self-update,
so a staged rollout must not assume only the chosen nodes will update.
No live task, node, token, Agent, backup or panel deployment was changed in
this follow-up. Public creation, production scheduler and probe hook remain
disabled pending safe import/rollback policy, actual Agent canary, exact
candidate CI, fresh MAC-WAN pre/post backup and recovery, and live acceptance.

The local pinned resolver now requests `ip6` or `ip4` DNS for the selected
primary family instead of querying both and filtering afterward. A reference
keeps its independently selected family; a local HTTP redirect regression
also checks its independent lookup. A real-Agent/real-panel-handler fixture
now retires a WS session with an authenticated POST while a probe is in
flight, verifies that the retired sample is not admitted, and obtains a new
IPv6 sample after re-handshake. This is a direct test dispatch with fake DNS,
not the production scheduler or fleet. A further local guard rejects pinned
intervals too large for `time.Duration`; the scheduler skips and logs any
overflowing stored interval instead of letting one bad task prevent other
valid schedules from being reloaded. Unit/create/edit and scheduler tests
cover both overflow and preservation of the valid task.

At that earlier checkpoint, focused `-race` runs passed for the Agent's `TestPinned*` and protocol module,
the panel's `TestPinnedRealAgentProductionTransport`, and the affected
scheduler/task tests, including a final-source transport rerun. A first run of
the new reference redirect test exposed a recursive closure introduced during
this follow-up; the closure now captures the original resolver and the Agent
suite passes. Production creation, Agent execution and scheduling are still
gated: import/export, safe rollback/ID policy, real scheduler coverage after
POST retirement, staged Agent compatibility and exact-candidate CI remain
unresolved at that checkpoint; the later follow-up above supersedes the export
and isolated scheduler evidence, but not the remaining release gates. OC424
was read-only checked at 11:15 UTC: v1.7.29/94e1973,
healthy, root 50%. No live task, Agent, backup or deployment was changed.

**Pinned history-boundary follow-up (2026-11-05):** the private, unwired
create/edit helpers now validate the explicit pin and persist a random
incarnation; the draft edit path rejects changes to the target, protocol,
reference or family within an existing pinned task. A fresh incarnation
prevents stale results from being admitted, but it does not partition stored
metric history, so allowing those edits would still merge incompatible series.
Rename, interval and assignment changes remain testable without changing the
probe's identity; changing its target, protocol, reference or family requires
a new task. This is local draft behavior only: the public mutation API,
scheduler and Agent execution hook are still disabled. The running OC424
panel remains on v1.7.29 and no production task or Agent was changed.

**Lifecycle and delivery follow-up (2026-11-05):** local, still-uncommitted
work adds an unwired direct-WS delivery helper. It requests a one-use permit,
then holds the credential, task and per-node session fences while it reloads
the current assignment and registers the dispatch before a bounded write.
Real SQLite batch-edit tests now exercise atomic rollback and renewed
incarnations. A successful authenticated POST conservatively retires pinned
WS capability; ordinary Agent unlock and exec-result POSTs can therefore skip
some pinned observations while the WS handshake recovers. An isolated loopback
test now runs the real race-instrumented Agent reader, handshake and probe
engine against panel session, direct-delivery and result-admission helpers and
a real SQLite metric store. A dual-answer fixture records an IPv6 TCP success,
an A-only fixture writes no loss point, duplicate replies are rejected, and a
simulated authenticated POST retirement skips a permit then recovers through
Agent re-handshake and records another IPv6 sample. This uses a test-only Agent
hook and a panel handshake harness, not production HTTP authentication, result
intake or scheduler. Separate WS result-handler tests reject malformed frames,
POST, stale sockets and unregistered dispatches.

A separate isolated transport test now runs the real Agent reader, handshake
and probe engine through the panel's actual HTTP credential middleware and
WebSocket handler, using real SQLite and the metric store. A dual-stack DNS
fixture records an IPv6 TCP result; an A-only answer yields a diagnostic but
no loss point. Invalid credentials and WS-only results submitted over POST are
rejected; a successful authenticated POST retires the session and the real
Agent re-handshakes before another result is admitted. A test-only token reset
during a blocked probe verifies that the old credential is rejected and no
point is written after the probe finishes. Dispatch is explicitly invoked by
the test, the Agent probe hook and DNS/dial routes are test-only, and its
wrapped socket does not exercise the production socket registry's transport
failure path. The scheduler and Agent hook remain disabled in production;
POST-triggered gaps need visible diagnostics and coverage assessment before
enabling the feature.

**Isolated scheduler follow-up (2026-11-05):** a non-production scheduler can
now opt in to the direct dispatcher. A real SQLite/metric-store integration test
drives three separate real Agent test processes through the authenticated WS
handler: an IPv6 success is recorded, an A-only response produces a diagnostic
without loss, and a disabled Agent refuses its permit and receives no probe.
Initially the fixture inserted the task directly; the later create/edit
follow-up below uses the draft persistence helper. Neither version covers the
production add API or browser. Production does not opt in. The 64-worker bound applies to delivery,
not Agent execution, so probes may overlap after a successful socket write.
In the same session the ledger now rejects every older leg once a newer
dispatch for that task is registered, even if the newer delivery fails; this
avoids admitting a late sample with a newer admission timestamp at the cost of
potentially skipped observations. A delayed older permit also cannot register
after a newer dispatch for the same task. Per-task rotating start positions avoid a
shared counter's prefix bias under saturation, while cross-task fairness is
not guaranteed. Pinned IP literals no longer get legacy address-family skip
labels. These are isolated draft changes, not a rollout. Session replacement,
coverage impact and dispatch/Agent execution limits still need explicit tests.
Race checks pass for the panel's pinned dispatch/admission, scheduler and
three-Agent fixture, including three repeats of the ordering and scheduler
checks. The first expanded Agent command accidentally matched the existing
`TestHTTPPing` external-network cases and failed on DNS, timeouts and an HTTP
status; a narrower Agent pinned/local-HTTP race run and protocol package pass.
These local results do not replace exact-commit CI. At 17:51 UTC OC424 still
reports v1.7.29/94e1973, healthy with zero container restarts, its local Agent
is active, and its root disk is 50%. No production write, backup or release
was made during this follow-up.

**Create/edit and mounted-UI follow-up (2026-11-05):** the draft create and
batch-edit paths now accept an explicitly injected scratch database and reload
callback. An isolated RPC test binds the requested three-node IPv6 hostname,
checks the persisted family/incarnation and verifies invalid inputs and atomic
mixed legacy/pinned edits. A separate test-only RPC method exercises the
actual REST bridge and its authorization: anonymous calls are refused, the
production add method remains gated, and an admin call to the fixture stores
the explicit IPv6 pin. The isolated real-scheduler/three-Agent test now creates
its task with that same scratch persistence helper instead of inserting the
scheduled task directly. It observes an IPv6 result, an A-only diagnostic
without a loss point and a disabled Agent refusing a permit. These tests use
separate harnesses, a test-only Agent hook and fake DNS: they are not one
end-to-end production browser-to-Agent test and do not prove live readiness.

The add UI has a family selector only when a fixture explicitly opts in;
production still hides it. Mounted Chromium tests at desktop and mobile widths
cover the requested target, three nodes, `auto`, 60 seconds, IPv6 and default
off; pinned task edits keep their target/protocol/reference locked, and the
server-view membership payload preserves the legacy omitted-field contract.
Create/edit/delete now use the existing REST-envelope verifier so an HTTP 200
business refusal is not shown as a successful save; create keeps the form on
failure. Browser tests use a mocked endpoint, not the live panel. Frontend
lint, build and all 217 Node tests pass; the focused browser and Go race tests
pass locally. A mistakenly issued `go test -race ./agent/...` from the root
failed at setup because Agent is a separate module; the intended pinned Agent
and Agent protocol tests pass when run from `agent/`.

Import preflight and apply now hold an exclusive process-local fence against
the draft pinned-create transaction, with concurrency tests. This does not
make import atomic across entities, fix its planner identity/client mapping or
support multiple panel instances. Import/export deliberately refuse when pinned
rows are present. After a create commits, the helper currently ignores reload
failure to avoid falsely reporting creation failure and encouraging a duplicate;
visible failure and a retry/reconciliation path are still needed. Public add,
edit, the production scheduler and Agent execution hook remain disabled.
Current-session diagnostics, safe downgrade with pinned rows, numeric-ID
reuse policy, measured Agent compatibility/rollout, exact-commit CI and a
fresh MAC-WAN encrypted backup and isolated restore are still release gates.
At 18:13 UTC OC424 was healthy/restart0 on v1.7.29/94e1973 and root usage was 50%.
No production mutation, backup, release or deployment was made in this pass.

**Diagnostic primitive follow-up (2026-11-05):** admitted WS results now
update a private, bounded in-memory diagnostic store under the existing task
and session fences. It records non-probe reasons without writing loss, marks
metric-write refusal separately, and records successful ingestion; a
panel-issued permit sequence prevents a late older result from replacing a
newer result in the same session. Dual primary legs and the independent
reference leg have separate state. Entries expire after two minutes, writes
fail immediately on contention or capacity, and a dropped-update counter is
retained. Local race tests cover ordering, expiry, dual-leg capacity,
contention, concurrency and result admission. At this checkpoint it was not
exposed by an API or UI; the later diagnostic snapshot follow-up describes the
administrative exposure and its remaining limits. Public creation and
production probe dispatch remain disabled.

**Diagnostic snapshot follow-up (2026-11-05):** an authenticated, admin-only
single-task/single-node REST/RPC read now provides an on-demand, bounded
point-in-time snapshot for a currently assigned pinned task. It rechecks the
node, task incarnation and current socket under the credential/task/session
fences, omits expired or stale legs, and reports the global dropped-update
count. The mounted UI does not poll and expires responses conservatively based
on server timestamps and request duration; it explicitly warns that a task,
node or connection can change after the snapshot. It distinguishes offline,
POST-only, unknown and active handshake, without treating a handshake as proof
of probe execution. A refused, timed-out or otherwise failed reserved permit is
reported only as `permit_unavailable` (reason unknown, no probe sent): the
same Agent wire error also covers multiple other causes. Its task/session and
per-leg sequence fences prevent a late failed request or old result from
overwriting a newer observation. Canceled or unreserved attempts may still
appear unknown, as can scheduler saturation and Agent-side silent refusal
after a successful write; diagnostic absence is not evidence of a probe.
Local tests cover guard order, assignment/session changes, expiry, contention,
dual legs, cancellation and late recovery; a real-Agent handler fixture checks
the refused-permit status without a loss sample. This is draft work, not
authorization to enable production creation or scheduling.

**Agent capability gate correction (2026-11-05):** the handshake alone is
not evidence that the probe execution hook is enabled. The draft Agent had
issued a valid permit even with its hook disabled; a future scheduler could
therefore send a probe that was silently dropped. Permit issuance now refuses
while the execution hook is nil. A regression test checks the wire error and
that no ticket is issued. A second real-Agent/production-handler fixture
completes the handshake with the probe hook disabled, observes the panel's
permit request and the Agent's rejection, and verifies that no probe frame or
metric is produced. The other isolated transport fixtures pass with their
explicitly enabled test hook. This does not release or roll out an Agent.

An authenticated local POST/real SQLite/metric-store lifecycle test drains
queued legacy results before deletion and checks that the current draft rejects
later legacy results when the ID is missing or its deletion reservation remains,
even after deliberately inserting a legacy or pinned row with that ID. The
pinned result and delivery helpers also check that reservation. This is not a
complete **legacy numeric-ID reuse boundary**: older binaries, a restored main
database lacking the reservation, external SQL and other processes do not
share these checks. Normal SQLite `AUTOINCREMENT` did not reuse the ID in the
fixture, and the live read-only schema was also `AUTOINCREMENT` (sequence/max
29 at 16:41 UTC); neither observation covers those other paths. The unused unguarded `SavePingRecord`/`ingestPingResult` bypass
has been removed. Draft configuration export now refuses pinned rows instead
of silently dropping their family; import/preview refuse before any writes
while pinned rows exist. This is a temporary fail-closed restriction, not a
working import/export. The existing import planner's identity and partial
apply issues still require repair.

The smaller alternative of resolving the hostname on the panel and sending an
IPv6 literal to old Agents is **not equivalent**: it would use the panel's DNS
view rather than each node's, can select a different CDN endpoint, and does
not preserve hostname-dependent HTTP behavior. It was not deployed or used to
change a live task. A read-only OC424 lookup at 16:37 UTC yielded
`240e:904:800:1f80::b00:137`, while a second lookup at 16:48 yielded
`240e:904:800:1f80::b00:123`; neither is a stable or per-node guarantee.
`migrateLegacyPingAllClientsExpansion` also runs at every startup. The local
draft now excludes pinned rows, preserving an intentionally empty `default_on`
assignment across restarts, while still expanding legacy rows; an isolated
SQLite restart test covers both cases. Older panels do not have that exclusion
and could expand or dispatch pinned rows as legacy on rollback. A tested
rollback policy is still required before enabling the mode. Public creation,
scheduler dispatch and Agent execution remain gated; diagnostic display,
real multi-Agent scheduler tests, exact candidate CI and the fresh MAC-WAN
recovery/deployment gates remain open.

**Agent test follow-up (2026-11-05):** an expanded local
`go test -race ./server ./protocol/v2` in the Agent module failed. The three
live-network ICMP/TCP/HTTP tests depend on external destinations and are
normally skipped in CI; several failed on DNS/timeout here. The same run also
reported a race in the pre-existing legacy `httpPing` family variable when
the HTTP client times out while the transport's dial goroutine writes it; the
same code exists in the v1.7.29 source (the running binary is not established).
Separately, `go test -race ./server -run '^TestPinned'` and the Agent v2
protocol package pass locally.
The local draft now protects that variable and adds a deterministic delayed-DNS
race regression and loopback success check; both pass with `-race`, alongside
the pinned tests. They do not constitute an Agent release or a fleet rollout.

**Unreleased development (2026-11-05).** The remote-execution history UI and
bounded, `tasks:read`-scoped RPC implementation are under verification on an
independent branch; they are not deployed. Targeted Go and synthetic browser
checks pass. A disposable, network-isolated built panel also shows synthetic
history via the real admin UI and backend in English desktop/light and Chinese
mobile/dark. A network-isolated synthetic v1.7.29/candidate/rollback/candidate
startup drill preserves old and rollback-era task data; rollback-era rows were
injected as SQL fixtures, not dispatched to an agent. CSV owner acceptance and
the normal release/backup gates remain open; this is not a production rollout.
An additional scratch stress check showed SQLite may materialize an entire
legacy output despite the 16 KiB response cap. The next candidate uses SQLite
incremental blob reads on the same connection and snapshot to preserve bounded
access to large TEXT/BLOB records; malformed non-text values fail closed. A
16 MiB connection limit still guards other materialized fields. See the design
document for local measurements, security boundaries and remaining portability
gates. Commit `3db976c` passed 8/8 CI and native OC424 ARM64 synthetic tests.
A subsequent audit reproduced a stale result cursor silently retargeting a
duplicate after a table rebuild and rowid renumbering. The unreleased follow-up
adds indexed stable result identities and rollback-compatible insert/backfill
handling; its new head requires its own CI and fresh platform verification.
CSV owner acceptance remains a separate release gate.

**Read-only production identity/task recheck (2026-11-05 04:02 UTC):** 13
current node UUID/token pairs match the previously audited `55bc6191…d2bde`
snapshot; this does not rule out an intervening change subsequently reversed.
All six retained task parents have matching retained audit entries; the latest
task-result creation and execution audit are dated 2026-10-25, and none are
newer than the v1.7.29 switch. Three 2026-10-20 results lack a completion time,
which does not establish they are still executing. These checks cannot prove
the absence of deleted or unrecorded activity; the old digest discrepancy
remains unexplained. No production credential, node or task was changed.

**Reconciliation onto v1.8.1 main (2026-11-17).** The six commits above now sit on
`codex/exec-history-implementation`, replayed onto current main. Three files conflicted:
`CHANGELOG.md`, this file (both kept both sides' additions) and the committed
`web/public/defaultTheme/dist.tar.zst`, which was regenerated from the merged sources rather
than merged. `go build ./...`, `go vet ./...` and the database/tasks, dbcore, sqlitetune,
pkg/rpc, web/rpc/jsonrpc and web/router suites pass locally, as do frontend lint and the 219
frontend tests. 8/8 CI evidence exists for `706685c`, `89b900c`, `34ee5e4` and `32c8485`;
the work is draft PR #165, and anything pushed after this paragraph must bring its own run. A later review found that one malformed legacy row failed the whole page and
could not be paged past; unaddressable rows are now skipped and counted in
`skipped_malformed`, and the next cursor now comes from the last row fetched, so a page of
nothing but bad rows still advances (see the design contract for what counts as unaddressable
and when the response reports `blocked` instead of a cursor). Nothing is deployed or
released; owner acceptance and the release, backup and deploy gates remain open.

**Prior backup close-out (2026-11-03).** The v1.7.22 post and v1.7.23
pre/post archives reached MAC-WAN with matching sidecars, `incoming/` holds
the two older verified copies, and four isolated restore drills pass (see
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md) and
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md)). Historical success does not prove
current access. On 2026-11-05 direct MAC-WAN SSH timed out; the pinned
reverse-tunnel route worked and the new v1.7.29 pre/post backups passed
isolated recovery. Validate fresh backups before every subsequent release.

Deferred by owner decision: 200-node capacity work stays on hold; a stable
release may still trigger agent auto-updates. OVH is sold and its disk
sanitization is no longer possible — that item is closed with the residual
credential-exposure risk recorded, not re-opened.

**Prior identity gate (2026-11-04, rechecked 13:38–13:42 UTC):** OC424
was healthy on v1.7.27 with 13 clients. A consistent identity digest over
the live database, v1.7.27 pre/post archives and v1.7.26 post archive matches
(`55bc6191…d2bde`) in all four snapshots; the earlier recorded v1.7.27 digest
`a2737fd0…d0ce` is inconsistent with those archives. Its cause or original
method is not established. The owner is unsure about any intervening change;
the snapshots cannot rule out a change subsequently reversed. Do not overwrite
or rotate live identities. At that checkpoint MAC-WAN SSH worked and the
three older archives passed checksum, decryption and SQLite quick checks;
the later fresh pre/post recovery is recorded above. Stable releases can
trigger Agent auto-update. Client-reported version fields at 02:51 UTC on
2026-11-05 were v1.6.24=10, v1.6.25=1 and v1.7.1=2; these fields may be
stale and do not verify the binaries actually running. Comparison method and
archive details: [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Pre-release recheck (2026-11-05):** OC424 was healthy/restart0 on
v1.7.27, both production databases pass read-only `quick_check`, and the
13-client identity digest still matches the audited snapshots. A fresh
encrypted pre-release archive reached MAC-WAN and passes ciphertext checksum,
authenticated decryption, all 1,345 manifest file checks and both database
integrity checks. The first isolated drill used a mistyped image digest and
failed to start the container; the retry with the inspected pinned v1.7.27
image passes with networking disabled. This verifies the pre-release archive,
not a later post-upgrade backup. The subsequent post-upgrade drill also passes;
see the current checkpoint. No production node or credential was changed.

**Prior operational checkpoint (2026-11-04 05:10 UTC):** OC424 was
healthy/restart0 on **v1.7.27/24faa9d** (metric CSV export on node charts).
Pull-request CI41773313554 passes 8/8, exact merge CI41774384405 8/8,
release41775304251 10/10 and Docker41775869827 2/2; the released arm64 asset
and the image's `/app/nekomari` hash identically (`c6deb156…41ee`) on OC424,
and the image is pinned by the index digest
`sha256:b706f097…bad0`. OC424 upgrade9/9 passes and all 13 clients keep
matching `uuid`/`token` rows (originally recorded as `a2737fd0…d0ce`; the
later audit corrects this to `55bc6191…d2bde`); fresh encrypted
pre (`5c142e5d…4b86`) and post (`9e8a312b…26bf`) archives reached MAC-WAN's
`manual/v1727-recovery-20261104/` with sidecars, and two isolated drills pass
(pre boots v1.7.26, post boots v1.7.27). Owner on-page acceptance of the CSV
export and the second off-host destination decision remain. The alert-rule
send path was regression-checked on v1.7.27: the
owner sent a test notification from the saved load rule and acknowledged the
real `[TEST]` receipt (2026-11-04). The v1.8.0 50-node gate passes as recorded in
[`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md); the `< 1 MiB/day` drift SLO and
the 200-node benchmark stay standing items.

**Prior operational checkpoint (2026-11-04, 50-node gate):** the v1.8.0
50-node capacity/memory gate passes on a scratch panel built from
`2cf1cc8` (v1.7.26 code): 50/50 nodes, 30047 reports accepted, report p95
2.0 ms / p99 2.5 ms, `/api/public` p95 2.6 ms, RSS plateau 92–96 MiB with
flat Go heap and zero ERROR lines. Full method, results and limits in
[`CAPACITY-50NODE.md`](./CAPACITY-50NODE.md). The next bounded slice is the
second off-host destination decision **[Owner]**, then v1.9.0 planning. The
`< 1 MiB/day` drift SLO and the 200-node benchmark stay standing items.

**Prior operational checkpoint (2026-11-04 02:16 UTC):** OC424 is
healthy/restart0 on **v1.7.26/60b4524**. Pull-request CI41756421918 passes
8/8, exact merge CI41757342465 8/8, release41758329063 10/10 and
Docker41759156088 2/2. The released arm64 asset and the extracted image
binary verify natively on OC424; the image is pinned by the index digest
`sha256:7a666e3e…65d6a`. OC424 upgrade9/9 passes and all 13 clients keep
byte-identical `uuid`/`token` rows (digest `55bc6191…d2bde`); the
`system.restarts` definition exists post-switch. Fresh encrypted pre/post
archives exist with matching hashes, both reached MAC-WAN's
`manual/v1726-recovery-20261104/` with sidecars, and two isolated drills
pass (pre boots v1.7.25, post boots v1.7.26). The next bounded slice is the
50-node capacity/memory gate, then the second-destination decision.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous operational checkpoint (2026-11-03 15:25 UTC):** OC424 was
healthy/restart0 on **v1.7.25/05e7fe2**. Pull-request CI41657862603 passes
8/8, exact merge CI41659496229 8/8, release41660958531 10/10 and
Docker41662404758 2/2. The released arm64 asset and the extracted image
binary verify natively on OC424; the image is pinned by the index digest
`sha256:2f6bbfde…245c1`. OC424 upgrade9/9 passes and all 13 clients keep
byte-identical `uuid`/`token` rows (digest `55bc6191…d2bde`). Fresh
encrypted pre/post archives exist with matching hashes, both reached
MAC-WAN's `manual/v1725-recovery-20261103/` with sidecars, and two isolated
drills pass (pre boots v1.7.24 amd64; post boots and serves
v1.7.25/05e7fe2). Owner-session UI acceptance of the test button, one
owner-acknowledged real test receipt and real remote alert receipt remain
unverified. At that point the next bounded slice was the v1.8.0
remainder: uptime restart-count metric, then the 50-node gate and the
second-destination decision.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Previous operational checkpoint (2026-11-03 14:20 UTC):** OC424 was
healthy/restart0 on **v1.7.24/64b8f57**. Pull-request CI41646180928 passes
8/8, exact merge CI41647810219 8/8, release41649086456 10/10 and
Docker41650325053 2/2. The released arm64 asset and the extracted image
binary verify natively on OC424; the arm64 image is pinned by the index
digest `sha256:597f6314…52e6a3`. OC424 upgrade9/9 passes and all 13 clients
keep byte-identical `uuid`/`token` rows (digest `8e0928f3…6790`). Fresh
encrypted pre/post archives exist with matching hashes, both reached MAC-WAN's
`manual/v1724-recovery-20261103/` with sidecars, and two isolated drills pass
(v1.7.23 pre boots v1.7.24 amd64 with the migration applied; post boots and
serves v1.7.24/64b8f57). Owner-session UI acceptance of the window-coverage
figure and real remote alert receipt remain unverified. The next bounded
slice is the v1.7.25 alert-rule test button.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Current operational checkpoint (2026-11-03 01:00 UTC):** OC424 is
healthy/restart0 on **v1.7.23/1e4d22a**. Pull-request CI41484802139 passes
8/8, exact merge CI41554085010 8/8, release41554944654 10/10 and
Docker41555850720 2/2. The arm64 image binary matches the release asset
natively on OC424 and the multi-arch OCI index verifies. OC424 upgrade9/9
passes; all 13 clients keep byte-identical `uuid`/`token` rows. Fresh
encrypted pre/post archives exist with matching OC424-root and executor
copies, and the deferred MAC-WAN archive copy and four isolated restore
drills are now complete. Owner-session UI and real remote notification
receipt remain unverified.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Current operational checkpoint (2026-11-03 00:08 Asia/Shanghai):** OC424 is
healthy/restart0 on **v1.7.22/5a81d96**. Pull-request CI41468164541 passes
8/8, exact merge CI41469995167 8/8, release41473382220 10/10 and
Docker41474774363 2/2. Both architectures of the assets and images verify and
the arm64 image binary matches the release asset natively on OC424. OC424
upgrade9/9 passes; both DB quick checks pass and all 13 clients (owner's
post-v1.7.21 node changes) keep byte-identical `uuid`/`token` rows. The local
Agent (PID 499631, NRestarts 2) is unchanged. Preserve the live node set and
never restore an older database over it. Owner-session UI and real remote
notification receipt remain unverified.

Fresh manual pre/post encrypted backups have matching OC424-root and executor
ciphertext copies. The MAC-WAN `incoming/` copy and the isolated restore
drills are deferred: MAC-WAN SSH (59.66.23.138:52022) timed out repeatedly
from about 16:00 UTC while its 15:51:49 health report to OC424 was `ok`. Run
both drills and push the post archive to MAC-WAN as soon as the host is
reachable again. The SAO-Nekomari theme premium sync is now verified: the
owner applied the authenticated payload after the v1.7.22 switch, the row
keeps all 45 keys and `/api/public` matches the three live entries; see
[`SAO-CYCLE-ROLLOUT.md`](./SAO-CYCLE-ROLLOUT.md).
Neither online ciphertext copies nor an isolated restore prove
independent-media recovery. OVH is sold; disk sanitization is closed as
unrecoverable. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**SAO cycle-display rollout (2026-11-02):** the owner confirms the active
upstream SAO v1.3.4 upgrade. Its 322 files match the official release. A
separate, unofficial [`v1.3.4-nekomari.1`](https://github.com/Aone2233/Komari-Theme-SAO/releases/tag/v1.3.4-nekomari.1)
variant based on upstream `918fb899` is published from `ed6dd31`: quota,
instance details and mobile mini cards use quality-marked Agent cycle counters,
preserving valid zero and treating missing or invalid values as unknown. The
locally built asset has SHA-256
`9bdacc816dcc195b2592dc9f4eaf663d1f2444f9cd3ebe8c2e44b80f1084f90b`.
Tests (389), typecheck, lint and isolated published-panel/Agent/browser
checks pass; this is not a CI or build-attestation claim. OC424 retains
**upstream SAO intact for rollback**; the owner activated the staged
`SAO-Nekomari` (`v1.3.4-nekomari.2`) on 2026-11-02 through the authenticated
themes UI, with eight older hashed assets retained and no database change.
The separate upstream "today traffic" path now validates historical series
semantics: legacy cumulative series are shown as unknown instead of being
summed. MegaBox's Agent reset day and provider accounting remain unverified:
never change the Agent cycle, reset a ledger, or claim provider-billing
equivalence.

**Historical operational checkpoint (2026-10-31 03:48 Asia/Shanghai):** OC424 is
healthy/restart0 on **v1.7.19/cf221de**. Exact merge CI41114880987 passes 8/8,
release41116050542 10/10 and Docker41117063818 2/2. Linux panel/Agent
checksums and attestations, both architectures of both OCI identities and
the native panel binaries verify. The released panel passes four isolated
MAC-WAN SLA browser cases. OC424 upgrade9/9, public27/27, scoped
forecast13rows and 13 fresh CPU/uptime reporters pass. Node identity digest,
API-key scopes/expiry, SSH keys, GeoIP and local Agent remained unchanged during
the switch. This
clarifies existing observed-span coverage; full-window coverage semantics,
owner-session UI and actual incident receipt remain open.

Fresh manual pre/post encrypted backups have matching MAC-WAN `incoming/` and
online executor copies. Pre restores under pinned v1.7.18/v1.7.19; post under
v1.7.19. Post compares 21,140 archived rows across 12 histories: zero
in-retention rows missing or changed; 48 expired or inactive-tier rows absent.
The 03:35 automatic health report succeeded before manual backups; it checks
`scheduled/` and does not verify those archives or the next daily timer via the
new route (2026-10-31 11:30 Asia/Shanghai). Scheduled retention remains 14/14
pairs; the next successful receive applies existing `keep=14` and retires its
oldest eligible pair, with a matching `incoming/` copy already verified.
Independent-media restore and OVH disk sanitization are unverified. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**Historical operational checkpoint (2026-10-30 22:38 Asia/Shanghai):** OC424 is
healthy/restart0 on **v1.7.18/8dbfd8c**. Candidate CI41066053281 and exact
merge CI41067514587 pass 8/8; release41068843126 passes 10/10 and
Docker41071110757 2/2. Published binary provenance, dual-platform images and
isolated MAC-WAN API and browser acceptance pass. OC424 upgrade9/9,
public27/27, scoped forecast13rows and 13 fresh CPU/uptime reporters pass.
The session-only preview is read-only, not a notification delivery test; owner
login acceptance and actual incident receipt remain open.

Fresh manual pre/post encrypted backups have matching MAC-WAN `incoming/` and
online executor copies. Pre restores under pinned v1.7.17/v1.7.18; post under
v1.7.18. Post compares 21,768 archived rows across 12 histories: zero
in-retention rows missing or changed; 820 expired or inactive-tier rows absent.
The 22:30 automatic health report succeeded before the isolated manual backups;
those backups do not verify the next daily timer via the new route (2026-10-31
11:30 Asia/Shanghai). Scheduled retention remains 14/14 pairs; the next
successful receive applies existing `keep=14` and retires its oldest eligible
pair, with a matching `incoming/` copy already verified. Independent-media
restore and OVH disk sanitization are unverified. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**Historical operational checkpoint (2026-10-30 17:11 Asia/Shanghai):** OC424 is
healthy/restart0 on **v1.7.17/0a9fd1d**. Candidate CI41026965107 and exact merge
CI41028016613 pass 8/8; release41028983238 passes 10/10 and Docker41029876841
2/2. The published binary passes isolated MAC-WAN maintenance/grace tests;
upgrade9/9, public27/27, scoped forecast13rows, and all 13 fresh CPU/uptime
reporters pass. No existing Agent tokens, API-key scope/expiry, database schema
or authorized SSH keys changed. This is a bounded offline-alert correction, not
the v1.8 rule-test button or proof of real incident receipt.

Manual pre/post encrypted backups have matching MAC-WAN `incoming/` and online
executor copies. Pre boots both pinned v1.7.16/v1.7.17; post boots v1.7.17
and compares 20,492 archived rows across 12 histories with zero missing within
retention or changed values. The 17:01 manual pre-backup attempt collided with
the health timer's shared lock and failed without creating an archive; a 17:02
manual retry and 17:08 manual post backup succeeded. A 17:10 manual health
report identifies the post backup. This does not establish the next automatic
daily trigger via the new route (2026-10-31 11:30 Asia/Shanghai), independent
media recovery, actual alert receipt or owner-session acceptance. Scheduled
retention is now 14/14 pairs: a successful next scheduled receive applies the
existing `keep=14` policy and retires its oldest eligible pair; a matching
`incoming/` ciphertext copy was verified. No broad cleanup or schedule change.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md) and
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**Historical operational checkpoint (2026-10-30 15:59 Asia/Shanghai):** OC424 is
healthy/restart0 on **v1.7.16/e7323c8**. Exact merge CI41021022614 passes 8/8,
release41021806313 10/10 and Docker41022572275 2/2. The published binary's
isolated scheduled-logging test passes, as do upgrade9/9, public27/27, scoped
forecast13rows and 13 fresh CPU/uptime reports. The owner-added QWRT node and
all other current UUIDs/tokens remain. The persistent forecast reset logs one
warning instead of a minute-by-minute error; it still refuses that prediction.

Manual pre/post encrypted backups have hash-matching MAC-WAN `incoming/` and
additional online executor copies. The pre archive restores under pinned old
and new images, the post under the new image; 12 selected histories show no
missing in-retention or changed archived rows. The new proxy's automatic health
timer works, but its next daily backup (2026-10-31 11:30 Asia/Shanghai), actual
alert receipt, independent-media restore, OVH disk sanitization and owner UI
acceptance remain unverified. A stable release may trigger other Agents with
self-update enabled. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Historical operational checkpoint (2026-10-30 15:16 Asia/Shanghai):** OC424 was
healthy/restart0 on **v1.7.15/7c13e50**. Exact push CI41016555952 passes 8/8,
release41017359338 10/10 and Docker41018148539 2/2. Linux asset checksums and
tag/source/workflow attestations, both architectures of both OCI images,
published-binary synthetic forecast6/6, OC424 upgrade9/9 and public27/27 pass.
All 13 registered clients retain their UUID/token digest and have fresh CPU and
uptime rollups; the read-only scoped forecast has 13 rows (10 linear, three
insufficient). Owner-session UI acceptance remains outstanding.

MAC-WAN's repaired proxy passes the actual 14:54 automatic health timer and a
15:15 manual health report for the post-upgrade backup. Fresh manually initiated
pre/post encrypted backups have matching MAC-WAN and additional online-host
copies; the pre archive restores under pinned old/new images and the post under
the new image. The post recovery compares 12 selected metric histories without
missing in-retention or changed archived rows. The **next daily timer via the
new route is still unverified** (2026-10-31 11:30 Asia/Shanghai); manual runs do
not prove it. Independent-media restore, actual alert receipt and OVH disk
sanitization remain unverified. Stable release can trigger auto-updates on
Agents whose local settings allow them. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md)
and [`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**Historical operational checkpoint (2026-10-30 14:40 Asia/Shanghai):** the owner
confirms a deliberate deletion followed by their addition of `QWRT 主路由 | 宿舍`;
13 clients are now registered and all 13 have fresh CPU/uptime rollups. This
replaces the earlier 13-client identity set; do not restore deleted nodes or
overwrite the live database. OC424 remains on v1.7.14/7f94561, healthy. Forecast
fixes are merged in PR128/129; exact merge CI41013963594 passes 8/8, but v1.7.15
has **not** been tagged, published or deployed. PR128's first merge CI failed an
hour-dependent SQL fixture assertion, deterministically corrected by PR129;
it is not erased by the subsequent pass. A stable release may trigger periodic
updates of Agents whose local configuration does not disable them.

MAC-WAN's scheduled 2026-10-30 11:30 backup and recurring health reports failed
after its egress changed and later the direct SSH route stopped delivering new
connections. The now-installed pinned MegaBox proxy was manually verified with a
fresh 13-client encrypted backup, two online ciphertext copies, isolated old
image recovery and a real health report. The 14:35 successful backup and 14:38
health report are **manual**, not proof of the next automatic timer. Check the
next actual health and daily timer; independent-media restore is unverified.
See [`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md).

**Historical security checkpoint (2026-10-28 23:53 Asia/Shanghai):** the owner reports
OVH/KSLE has been relinquished. It is no longer a trusted backup/test host.
Historical plaintext backups held panel secrets; disk sanitization and other
credential exposure are unknown. Three specifically identified OVH backup/
health SSH authorizations are revoked on OC424; other keys are unchanged.
The owner confirms intentional deletion of the OVH node; 13 nodes now form the
approved baseline. MAC-WAN's replacement backup and health timers are active;
fresh 13-node encrypted recovery and an additional online-host ciphertext copy
pass. The first scheduled MAC-WAN daily backup succeeds on 2026-10-29;
independent-media recovery, real incident delivery and OVH disk sanitization
remain unverified. Before each production
rollout, take fresh pre/post backups and verify continuity/recovery. See
[`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md) and
[`OVH-RETIREMENT-2026-10-28.md`](./OVH-RETIREMENT-2026-10-28.md).
All OVH availability/schedule statements below are historical, not current.

**Historical checkpoint (2026-10-29, Asia/Shanghai):** OC424 served
**v1.7.14/7f94561** at `nekomari.orderly2233.org`, healthy/restart0. Candidate
CI40807334416 8/8, exact merge CI40808023833 8/8, release40808682926 10/10,
Docker40809339436 2/2, Linux checksums/provenance, dual-architecture image
identity, isolated MAC-WAN published-binary browser checks, OC424upgrade9/9,
public27/27 and scoped forecast13rows pass. Prior v1.7.6 actual SQL recovery is dated
evidence; no unrelated broad local SQL/capacity rerun.
Earlier v1.7.4 SLA14nodes/58tasks remains dated evidence, not a newly rerun
SLA live comparison. The existing tools and new uptime page remain
in the admin shell. After the earlier removal, Pi adds a node with the owner's
explicit authorization: 14 registered clients were the earlier release baseline;
the owner later intentionally removes OVH, leaving 13 at this historical checkpoint.
Preserve all remaining nodes. Existing UUIDs/tokens and Agent services are
unchanged. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for immutable artifacts,
actual evidence and patch rollback to v1.7.13. The earlier v1.7.0->v1.6
auth-migration rollback still requires the paired old binary and DB.

**Historical operational follow-up (2026-10-29, Asia/Shanghai):** `VT01 | vps.taxi`
is observed offline at 11:42, with 12 of 13 nodes reporting. Its last persisted
sample is 11:26:18.909, after the 11:12 panel switch and successful 13-node
acceptance. The scoped live status reports it offline. Its configured SSH
endpoint accepts a TCP connection from MAC-WAN but does not provide an SSH
banner within 20 seconds; OC424's attempt also times out. At 12:15-12:17,
VT01 resumes reporting and all 13 nodes have fresh CPU/uptime readings; at
12:20 it is stale again, last sample 12:17:22.908, with 12 of 13 reporting.
The intermittent cause remains unknown. No node or Agent was modified or
restarted. Check the provider console and host/Agent service if it persists;
retain its registration and credentials. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

**Adjusted active objective:** close the bounded v1.7 delivery/handoff, then
continue small v1.8 observability/correctness batches. Do not mark the entire
roadmap or every v1.7 exit criterion complete. All 200-node experiments/benchmarks
and their 26 failed reports remain deferred. Reuse exact-source and unchanged
source-batch checks; no redundant broad local frontend/Go/capacity rerun.

**Prior bounded delivery:** v1.7.14 samples default-theme disk and memory
cache state into two independently retained, session-only panel history series.
The UI uses points instead of asserting exact transitions. Published-binary
browser checks, 13-node pre/post encrypted recovery and OC424 continuity pass;
older-image manual reclaim can delete the new history. See
[`THEME-CACHE-HISTORY.md`](./THEME-CACHE-HISTORY.md).

**Prior bounded delivery:** v1.7.13 adds session-only connection-pool wait
interval history to the existing Performance profiles page. Six independently
retained metrics are sampled naturally on OC424. Published-binary browser and
13-node pre/post encrypted recovery pass; the first post-boot total-row count
assertion failed and its cause was not reproduced. Two subsequent drills on
the same archive compare all selected rows and preserve all retained data, but
do not explain the earlier failure. Keep it as an observation to investigate
if it recurs; totals alone are not a safe recovery invariant. Old-image manual
reclaim can delete the new history. See [`PANEL-POOL-HISTORY.md`](./PANEL-POOL-HISTORY.md).

**Prior bounded delivery:** v1.7.12 avoids false container data-mount
persistence claims. Custom-root anonymous-like paths warn, while other mounts
require runtime configuration verification. Exact publication, four actual
isolated OVH published-image mount scenarios, encrypted pre/post recovery and
OC424 continuity pass. See [`DATA-MOUNT-WARNING.md`](./DATA-MOUNT-WARNING.md).

**Prior bounded delivery:** v1.7.11 adds session-only panel RSS, heap and
goroutine history in the existing Performance profiles page, with independent
one-day default retention and unknown gaps. Published-binary OVH browser/auth
checks, encrypted pre/post recovery and OC424 continuity pass. Older images can
delete panel history during manual reclaim; preserve the post backup. Reboot
counts and full v1.8 remain open. See
[`PANEL-HISTORY.md`](./PANEL-HISTORY.md).

**Prior bounded delivery:** v1.7.10 bounds a successful but completely empty
GeoIP country result to one hour, without changing positive/error results or
provider configuration. Exact CI/publication, OVH synthetic published-binary
checks, encrypted pre/post recovery and OC424 continuity pass. See
[`GEOIP-EMPTY-COUNTRY.md`](./GEOIP-EMPTY-COUNTRY.md).

**Prior bounded delivery:** v1.7.9 adds last-observed built-in theme disk-cache
and in-memory fallback state to the session-only in-panel Performance profiles
page. It is not continuous disk verification, byte usage or historical sampling.
Exact CI/publication, OVH isolated browser/authorization, encrypted pre/post
recovery and OC424 acceptance pass. See
[`THEME-CACHE-DIAGNOSTICS.md`](./THEME-CACHE-DIAGNOSTICS.md).

**Prior bounded delivery:** v1.7.8 adds node uptime history and an
in-panel admin view, one bounded part of v1.8 observability. Historical buckets
retain the last positive valid reading, not reboot events; zero/absent/invalid
readings remain unknown and old history is not backfilled. The new metric has
its own default one-day retention. Publication, OVH published-artifact checks,
encrypted pre/post backup, old/new isolated recovery and OC424 acceptance pass.
Old versions can delete the new metric on manual storage reclaim after rollback;
preserve a post-upgrade encrypted backup before any downgrade or reclaim. See
[`UPTIME-HISTORY.md`](./UPTIME-HISTORY.md).

**Prior bounded delivery:** v1.7.7 fixes missing/invalid paid-node expiry:
neutral localized unset/unknown labels replace fabricated countdowns/NaN,
without claiming lifetime service or changing valid dates. Focused static/mounted
checks and ten real published-binary admin scenarios pass across five locales
and desktop-light/mobile-dark. The test-only AbortController arrival race is
closed without changing fetch runtime. Pre encrypted recovery boots pinned
v1.7.6/v1.7.7 in8.25/9.42s, both DBs/14clients/current auth, no `ANALYZE`.
Post ciphertext boots exact-v1.7.7 in7.81s with the same checks and cleanup.
No schema/API/auth/Agent/dependency/credential change. See the deployment runbook.

**Prior bounded delivery:** v1.7.6 closes the dsh review's MySQL/PostgreSQL
recovery argument mismatch and MySQL parent-division defect, preserving the
v1.7.5 series-driven SQLite optimization. Real SQL old-source failures, fixed
races, dedicated CI and actual released-binary install/recovery pass. Fresh
pre ciphertext boots pinned-v1.7.5/v1.7.6 in8.41/9.74s; post boots exact-v1.7.6
in8.71s, without `ANALYZE`. All14UUIDs/tokens/reporters, schemas, grants/expiry,
GeoIP and quiet backup health remain; no Agent/Hermes restart. See
[`DSH-REVIEW-2026-10-27.md`](./DSH-REVIEW-2026-10-27.md).

**Prior bounded delivery:** v1.7.4 SLA task-generation normalization. Unique
chronological measured buckets feed loss/latency/incidents/presence/maintenance;
empty placeholders cannot override actual values. Focused regressions/races,
exact CI/publication, six installed synthetic-Panel groups on OVH, 14-client
old/new-image encrypted recoveries and OC424 continuity pass. Live scoped SLA
reads 14 nodes/58 tasks and compares 11 tasks with preserve-series bucket means
across two reporting nodes; none of those 11 tasks has multiple generations in
that window. The overlap-specific case is verified in synthetic fixtures, not
claimed from this live comparison or the 44 multi-generation source group count.
No history rewrite, coverage-definition, Agent/token/scope/backup-health change.
See [`SLA-GENERATIONS.md`](./SLA-GENERATIONS.md).

Existing v1.7.3 health service/timer and quiet persisted state remain unchanged;
recurring 15-minute checks are observed successful. The first scheduled nightly
backup is verified on 2026-10-28: timer11:30:23 -> service11:31:04
Asia/Shanghai, success/exit0, matching ciphertext/checksum pair. This closes the
first-trigger gate for the former OVH receiver; MAC-WAN's replacement first
daily trigger is separately verified on 2026-10-29. Neither proves an
independent-media restore or measured RPO guarantee.
Live incident delivery and independent media remain open. dsh records owner
history/audit/API-key UI acceptance; no new owner session is exercised here.
v1.7.5 provides the SQLite source startup fix; v1.7.6 cross-backend corrections
are released/recovered/live-accepted. No stored history rewrite or production ANALYZE.
Continue one bounded correctness/observability item, with 200-node work deferred.

**Next bounded work:** observe the next actual MAC-WAN daily trigger over the
repaired proxy and its subsequent health report; do not treat a manual run as a
scheduled trigger. The scheduled directory now has 14/14 pairs, and the next
successful receive may remove its oldest eligible pair under the existing
retention policy; the oldest pair has a verified separate incoming copy.
Investigate the earlier post-boot assertion if it
recurs; the v1.7.14 drill separately observes retention cleanup, without
establishing the cause of the earlier failure. The browser jobs passed on their
pinned Ubuntu 24.04 runner in PR121 and exact merge CI. Then select a small correctness/observability batch, with fresh
13-node pre/post backup and isolated recovery gates for any new release. Keep
200-node work deferred. Independent-media recovery, real incident delivery,
complete API-caller inventory and the span/window-coverage decision remain open.
No whole-roadmap app goal change or new owner-session UI acceptance is claimed.

**Delivered in v1.7.15, with limits:** refuse forecast inputs with missing or
invalid required traffic directions, sum overflow or a direction decrease
between selected buckets. An additional unaligned cycle-boundary correction
excludes straddling backing buckets and retains the first partial output bucket;
this can discard valid values from an indivisible backing bucket and does not
prove the node's actual reset timezone. A zero in a refused row is not measured
usage; intra-bucket resets remain undetectable with bucket maxima. See
[`FORECAST-DIRECTIONS.md`](./FORECAST-DIRECTIONS.md).

### Historical v1.7 release readiness checkpoint (2026-10-28)

| Gate | Current state | Required next evidence/action |
|---|---|---|
| Source/publication/deployment | Theme-cache history v1.7.14/`7f94561`; exact merge CI40808023833 8/8, release40808682926 10/10, Docker40809339436 2/2, MAC-WAN published-binary checks, OC4249/9, public27/27, scoped forecast13rows and13-client/auth continuity pass | Retain immutable tags/assets and truthful release evidence; do not rebuild them for documentation |
| Legacy API consumers | Owner-configured `hermes-node-management` matches exactly `nodes:read` + `nodes:write`, active365days until2027-10-27 13:38:02 Asia/Shanghai; actual MAC-WAN disposable create/edit/read/remove passes and original13 metadata is unchanged | Reviewed CLI writes may resume; no token/exec/update grant or key rotation. Other callers/runtime rewiring are not inferred from three reference edits; old30-day read-only key remains |
| Token recovery/edit/import | Owner accepts restrictions and requests no rotation; the remaining 13 UUIDs/tokens and Agent services are unchanged after the deliberate OVH node deletion | No rotation canary now; future rotation requires independent SSH/console and per-node consent |
| D12 custody/recovery | OC424 public recipient only; MAC-WAN receiver and online identity/recovery runner. Fresh current13-node pre/post ciphertext, isolated v1.7.13/v1.7.14 recovery and second online-host copies pass | Owner reports offline copy downloaded; independent-media restore is still unverified. Same-UID Hermes/root/Docker exposure remains explicit |
| Nightly schedule/retention | Enabled daily03:30UTC MAC-WAN timer, keep14 scheduled pairs; first actual daily trigger succeeds 2026-10-29 11:30-11:31 Asia/Shanghai with matching ciphertext/checksum, and the 11:34 health report identifies it | Actual incident delivery remains unverified; changed NAT source can block SSH. No independent-media or measured RPO claim. No old plaintext/manual/local rollback copy is deleted; deletion needs an explicit policy |
| OC424 authenticated acceptance | Owner elects self-run history/audit/API-key UI checks after deployment | **Closed in dsh's 2026-10-27 record**: the owner reported the post-deployment history/audit/API-key pages check out. This review does not repeat an owner session. Public shells, 401 responses and synthetic checks cannot substitute for it; acceptance does not extend to other surfaces or future releases |
| Rollback | Per-DB WAL-safe snapshots/compose + v1.7.13 image in `rollbacks/v1.7.14-20261029T031202Z-ae0f955d` | Patch rollback must keep current data and all 13 remaining nodes; never restore historical snapshots over the live fleet. Manual reclaim on v1.7.13 and older deletes theme history; v1.7.12 and older also deletes pool history, v1.7.10 and older panel history, v1.7.7 and older uptime. Preserve/verify post backup. Across v1.7->v1.6 freeze writers and restore paired old DB + binary, losing newer data/permissions |

**Hermes handoff:** the gateway is active again (PID922780/restart0); AgentPID976/
restart0 is unchanged. The metadata-only CLI stays checksum-matched on MAC-WAN;
three references explicitly forbid old API/token/install examples for this Panel.
Old-key writes are server-denied. Dedicated-key metadata/private storage and
actual disposable CLI writes pass; three reference overrides/marker now permit
that reviewed workflow without a service restart. This is not a complete task
inventory or owner UI acceptance; no key/session is recovered from SQLite,
backups, process args or Hermes history. Installation is owner-UI only; no token-read/exec/update grant is
silently added. See [`HERMES-NODE-CLIENT.md`](./HERMES-NODE-CLIENT.md).

**Backup handoff (historical v1.7.12 release):** fresh v1.7.12 pre/post archives from the pinned installed OVH
receiver pass actual isolated MAC-WAN recovery with pinned v1.7.11/v1.7.12 images
for pre and v1.7.12 for post, both DBs,14 clients/current auth metadata and
cleanup. Post-backup uptime and panel rollups survive the v1.7.12 boot without reclaim.
Independent regular release
copies stay outside14-pair pruning; all older copies remain. Earlier13-client
release backups are historical; never use them to overwrite Pi's added node.
Owner-reported offline download is not independently exercised media recovery.
The former OVH daily timer and its first scheduled backup are historical;
MAC-WAN's replacement timer has now completed its first daily backup. Measured
SLO/RPO/RTO and independent-media restore remain separate. See
[`MAC-WAN-RECOVERY.md`](./MAC-WAN-RECOVERY.md).

**Verification scope:** focused Go races/vet and synthetic browser/auth/restart
tests; required exact-source CI/publication; attested installed-Panel acceptance
on a still-trusted isolated host; encrypted recovery,
scoped forecast and live continuity. Prior SQL/live SLA evidence is reused.
Unchanged backup-health/query/scoped-key/report/queue/rotation/Hermes source
checks are reused, not broadly rerun locally. Only owned disposables are cleaned;
all backups,rollback images and shared caches remain. No fleet upgrade,owner
login,capacity/SLO or unattended decrypted recovery is claimed.

The active app goal is to design the next bounded objective and continue version
delivery; it does not imply that the entire roadmap is complete.
Source-batch details remain in the dedicated guides/changelog and retained CI,
not an open task to rerun unchanged checks.

**Updated 2026-10-19, after the `2026-10-18` review** (`docs/audits/2026-10-18/SUMMARY.md`). Three
batches shipped: the low-risk one (sensitive-operation gate on credential export and fleet rollout,
menu entries for the five standalone pages, maintenance suppression for load/ping alerts, gzip for
static assets, admin-copy deduplication, idle timeout, lazy chart, list polling); the next one
(on-demand language bundles, definition/fingerprint caches on the ingest path, RPC2 exponential
backoff); and the third one (default-theme disk cache, plugin-hook cap and timer, cgroup-aware soft
memory limit, byte-budgeted reads, the coarse-rollup measurement, and a prompt-based service-worker
update). v1.6.16 then closed the operational follow-up (upgrade-archive exclusions and retention,
startup integrity/index check, theme-cache warm-up, H6 target persistence, and maintenance in node
status); v1.6.17 relaxed the startup integrity gate after it proved too strict on this database;
v1.6.18 excluded maintenance windows from SLA, added the daily integrity check, and added an
authenticated deploy verification script. v1.6.19 completed the H6 clear-delivery edge, added
release SBOM/provenance, pprof process/pool data, and made Linux frontend builds reproducible.
v1.6.20 hardened the upgrade path (daily archive pruning and a read-only post-upgrade check),
added the metric store's pool counters, and wired the admin table's selection to the bulk editor.
v1.6.21 added audit-log filters/CSV export; v1.6.22 fixed the three netstatic counter bugs;
v1.6.23 added `--version` and clarified panel-directed updates; v1.6.24 added sub-millisecond
ping precision; v1.6.25 made the ping summaries fractional, gated token reads behind the
sensitive step-up, added OpenRC installer support and a unified upgrade script, and added the
protocol-copy contract test. The memory/performance table is empty as a result; the review's
remaining items are the feature gaps below, and the dated report holds their evidence.

## Decisions waiting on the owner

Things that are not engineering problems but need a person to choose. Each one says what
it blocks, so it can be answered out of order. **Added 2026-10-13**, restoring a practice
that `ROADMAP.md` §F had and lost when it was frozen. A row disappears when it is
answered; where the answer landed is in the commit that acted on it (for example D13,
the plugin/`allowSystemRPC` second factor, is now described in
[`AUTH-HARDENING.md`](./AUTH-HARDENING.md)).

| # | Decision | Options, and what I recommend | What it blocks |
|---|---|---|---|
| D2 | **Turn `ssrf_protection_enabled` on in the panel** | On, **if** every market source you use is a public host. A changed default does not rewrite a stored value, so this is a switch, not a redeploy. | Market downloads stay unfiltered, and the target is chosen by remote catalog content |
| D4 | **Push straight to `main`, or branch + PR?** | General suitable push/OC424 update permission is granted; use branch + PR as the conservative default. | Exact-candidate CI, compatibility, backup/rollback and release acceptance remain required |
| D8 | **Two operational facts I cannot check from here** | (a) the admin password from `SECRETS.md` incident 4 — has it been changed? (b) the `AAAA 100::` record and Worker for `monitor.orderly2233.org` — removed? | Both are recorded as open in `RETIRE-CF-PROBE.md` / `SECRETS.md` and neither can be verified from a checkout |
| D9 | **Authentication policy, as a group** | (a) `sso_id` after a password change; (b) v1.7.0 exact grants and the owner-configured Hermes handoff are deployed, but other callers are not fully inventoried; (c) answered 2026-12-30: a provider sign-in asks for the 2FA code; (d) globally invalidated sessions | The completed scoped-key cutover does not silently decide other account policies, grant broader Hermes permissions or retire remaining callers |
| D10 | **The last frontend-polish batch: the four `dangerouslySetInnerHTML` sites** | The other two batches are done (2026-12-26): the timestamp helpers reached the last two sites, and the 25 hand-rolled envelope checks became 24 shared-helper call sites. What is left is **4** `dangerouslySetInnerHTML` uses — `components/ui/chart.tsx:113` (chart CSS synthesized from the palette), `components/InlineSvgIcon.tsx:153` (icon markup drawn inline from an SVG string; since 2026-12-29 it goes through DOMPurify, because an icon could run script in the admin page), `components/admin/ConfigFormTabs.tsx:172` (the text of a config form, which the theme or plugin supplies; two market plugins put an `<iframe>` with their whole settings page there, so a plugin's text runs once the plugin was approved and is switched on, and a theme's always) and `components/Footer.tsx:63` (owner-supplied custom footer HTML). Each is deliberate, so the remaining question is whether any of them should stop being HTML at all, not whether the count can fall | Whether a theme may inject HTML at these four points is a compatibility decision for already-installed themes, not a refactor |
| D11 | **Agent privilege and platform footprint** | Non-root agents are still the exception (MAC-WAN); ICMP tasks force root on hosts without `setcap`. Windows/macOS agent footprint and peak memory are unmeasured. Ping precision shipped in v1.6.24, so it is no longer part of this decision | Moving agents between users/init systems is a fleet-wide change; the footprint gaps are measurements, not code |
| D12 | **Independent-media recovery and legacy retention** | MAC-WAN custody, actual pre/post encrypted recovery, encrypted nightly schedule and v1.7.3 health/heartbeat alerts are delivered. Owner reports offline copy downloaded; actual independent-media restore remains unverified. | No identity on OC424/OVH; same-UID Hermes/root/Docker remain trusted. All old plaintext/manual rollback copies remain; deletion and periodic restore-drill policy still need explicit treatment |
| D14 | **Should the panel wait for async plugin hooks?** (added 2026-12-29) | It does not: what an async hook changes after its first real wait is ignored, now with a line in the plugin's log. Waiting would let every hook slow down every request, so I recommend leaving it | A hook that has to look something up before it decides about a request |

## How to read this

| Column | Meaning |
|---|---|
| Item | one sentence, enough to recognise it |
| Where | the code or the doc that owns it |
| Why it is still here | the reason it was not done — a decision, a dependency, or a size |

**A row is not a promise.** Several are deliberate decisions to do nothing (marked
*accepted*), and two of the audit's findings were withdrawn after checking (marked
*withdrawn*). Both are listed, because "we decided not to" is a different fact from
"nobody looked".

## Security

| Item | Where | Why it is still here |
|---|---|---|
| History query hardening owner acceptance | `web/rpc/jsonrpc/common.record.go`; `web/rpc/jsonrpc/budget.go` | Released/deployed as v1.6.28/502a269: 366-day ceiling, shared budgets/cancellation and guest visibility filtering. **Closed in dsh's 2026-10-27 owner-acceptance record**; no new owner session is performed here and future releases are not pre-accepted |
| Client-token rotation owner acceptance | PR81, `docs/CLIENT-TOKEN-ROTATION.md` | Published/deployed in v1.7.0. Owner accepts edit/import restrictions and requests no rotation now; no production rotation canary is required. Owner UI acceptance remains; future rotation requires independent per-node recovery, never SQLite edits |
| Scoped API-key remaining consumers | `internal/apikeys/`, `pkg/rpc/apikey_scopes.go`, `docs/API-KEYS.md`, `docs/HERMES-NODE-CLIENT.md` | v1.7.0 delivered; owner-configured Hermes key and actual disposable CLI writes pass; dsh records owner API-key UI acceptance. Reconcile other callers before retiring the migrated30-day read-only key; no complete runtime inventory or new owner session is claimed |
| Audit-log pagination hardening owner acceptance | `web/rpc/jsonrpc/admin.system.go` | Released/deployed as v1.6.28: 1-1000 rows, checked offsets, strict binding and cancellation. REST/filter/CSV compatibility verified in exact-source CI; **closed in dsh's 2026-10-27 owner-acceptance record**, without a new owner session in this review |
| Audit coverage of privileged actions | `web/api/admin/audit.go`, `web/rpc/jsonrpc/admin.plugin.go`, `web/rpc/jsonrpc/admin.notification.go` | **Partly closed (2026-12-09).** The backup download (`GET /api/admin/download/backup`) handed out a zip containing `users` (password hashes, sessions) and every Agent token and wrote **nothing**, while its RPC neighbours (`exportConfigSecrets`, `clearRecords`, `vacuumDatabase`) and the 2FA/user-update handlers beside it all did — so a stolen admin session could take the whole database and leave only the login. Theme install/import/update/delete/switch and the theme market install, plus the plugin lifecycle (`setPluginEnabled` including the `approved` permission grant, `deletePlugin`, `setPluginConfiguration`) and `setNotificationChannelConfiguration`, now log actor + action + target (never the values). Settings updates and file/database operations were already covered. **Market sources closed (2026-12-26).** Theme and plugin *market source* create/update/delete now log the actor, the action and the source ID + URL: adding or repointing a source decides where code is fetched from, and an update records the URL it replaced. **Plugin installs closed (2026-12-29, not yet released).** Upload and market installs of a plugin wrote nothing; both now log the short, version and origin, including an install that failed after it began changing files. A theme installed through the chunked upload (`finalizeThemeUpload`) logs its short and version as well, pinned by `TestThemeUploadWritesAnAuditLine`. Failed enables and deletions, and a configuration that was saved before its reload failed, are logged too, pinned by `TestAdminPluginAuditCoversFailures`. **Still unaudited:** the upload session endpoints themselves, which only move bytes into a staging area. The plugin half is pinned by `TestPluginLifecycleWritesAuditLines`, the market-source half by `TestMarketSourceMutationsWriteAuditLines`, and the backup half by `TestDownloadBackupWritesAnAuditLine`, each failing if its log line is removed |
| `/plugin/*` is still owned by the installed theme | `web/public/public.go` | **Accepted**: the panel took back only its own pages. Tightening it would break installed themes |
| Roles: delivered, with field gating to finish per page | `pkg/rpc/permission.go`; `web/rpc/jsonrpc/admin.tiers.go`; `web/api/Auth.go` | **Delivered and guarded.** `User.Role` + backfill (empty/unknown reads as admin, so an upgrade never demotes), the staff chain (viewer < operator < admin by rank, while agent methods stay exact-match so no tier can impersonate an agent), 31 method tiers, `/admin/users`, `minRole` menu filtering, `<RequireRole>` control gating, audit lines for account mutations, and a transaction-scoped last-admin rule. Four tests keep it honest: the tier table vs the menu, the tier table vs gated controls, the `/api/admin` REST allowlist, and a query-count assertion. **Tier boundaries reviewed end to end (2026-12-09, partly released):** the viewer
tier's 12 methods and the operator tier's 16 were each checked for credentials,
alongside the API-key path (which is scope-gated separately and was already
correct: a `nodes:read` key gets the node list with an empty token and is refused
`admin:getSettings` outright, because an unmapped method is denied). Two tier
decisions came out of it and shipped after v1.8.16: `getClientToken` moved to
operator because `addClient` already returns a new node's token to that tier, so
refusing the deliberate read blocked only the honest path (`rotateClientToken`
stays admin: reading a credential and invalidating it are different acts, and
rotation disconnects the running Agent); and the whole plugin group moved to
admin in v1.8.18. The plugin group is worth reading as a corrected mistake rather
than a decision: v1.8.17 moved `getPluginConfiguration`/`getPluginLogs` to
operator on the reasoning that reading plugin configuration is part of running
plugins, which ignored that the menu entry leading to them is admin-only — so
operators held a permission for pages they could not reach — and left
`listPlugins` at viewer. A plugin declares capabilities the panel grants it, and
`allowSystemRPC` lets it call admin RPCs with admin authority, so listing and
configuring one is not a read-only act. All six are admin now, and the tier
audit itself is fixed: it had been resolving twenty of thirty-one menu entries
and classifying sixty-one of a hundred and twenty-two methods as viewer, so it
passed while covering two thirds of the panel.

**Staff-tier credential disclosures (2026-12-07 → 09, released in v1.8.16):** four
methods reachable by the `viewer` tier returned credentials or credential-bearing
configuration. `admin:listClients` and `admin:getClient` returned Agent tokens;
`admin:getSettings` returned `auto_discovery_key`; `admin:getPluginConfiguration`
and `admin:getPluginLogs` returned a plugin's stored values and its console output,
neither of which can be marked secret in a plugin manifest. They were all
`Shape: "one `if` copied per handler"`, and the copies drifted — the token check
existed on the list method and not on the single-node one, and the settings check
redacted one key out of many. They are now one `callerIsAdmin` plus an allowlist,
and the plugin pair is pinned as a pair. **Production was not exposed**: one
`admin` account, no viewer or operator, no 401/403 in the eight hours before the
release.

**Agent-token disclosure to staff tiers (2026-12-07, released in v1.8.16):** `admin:listClients` withheld the agent token from API keys and from
nobody else, so the `viewer` tier added in v1.8.14 — which may call that method —
received every node's real credential. Measured before the fix: a viewer's
`admin:listClients` returned `"token": "<the node's actual token>"`. An agent token
lets its holder post as that node, so this was a one-call path from "read-only
account" to "operate the fleet". Now only a human administrator session sees it,
and the API-key behaviour it already had is covered by its own test. **Production
was not exposed**: it holds one `admin` account and no viewer or operator, and its
logs show no 401/403 in the last eight hours. **Since 2026-12-30 (not yet released)
that session does not see it either**: no answer that describes a node carries its
token, and `admin:getClientToken`, which asks accounts with 2FA for a code, is the way
to read one ([`AUTH-HARDENING.md`](./AUTH-HARDENING.md#where-an-agent-token-can-be-read)).

**Account count is bounded (2026-12-07, shipped):** nothing
limited how many accounts a panel held, and `ListUsers` returns every row without
paging, so the create RPC could grow both the table and the response without
limit. `MaxAccounts = 100`, checked in `CreateAccountWithRole` — far above real
use; this is a runaway guard, not a licence tier.

**Account-input validation (2026-12-06, released in v1.8.15):** four
defects found by auditing the v1.8.14 account paths against each other, all in
[`database/accounts/accounts.go`](./../database/accounts/accounts.go) and
`web/rpc/jsonrpc/admin.users.go`. Creation accepted an empty username, `"   "`, a
newline, and 5000 characters (SQLite does not enforce `varchar(50)`); it had no
password minimum although the change path has required 6 characters since before
this fork; the rename path guarded with `len()` — bytes — so a two-character CJK
name passed a "3 characters" rule; and an admin could delete the account they were
signed in as whenever a second admin existed, which locked them out. The minimums
and the character counting now live once, in `accounts`, and self-deletion is
refused. Production is unaffected today because it has exactly one account, so the
last-admin rule already covers the deletion case; the rest bite the first person
to use `/admin/users`.

**Field-level check (2026-12-05):** the node list, its detail drawer and the account page needed nothing more — the drawer is pure display (`MachineDetails` has zero write calls) and the account page edits the viewer's *own* account, which is the point of having one. The dashboard did: it fired `admin:getDatabaseSize` on every mount, so a viewer got a 403 on each load, and it offered "I've renewed" (a `client/edit` write) to every tier. Both are now gated, verified in a browser with a real viewer session (≥400 responses went 1 → 0). The scoped API-keys UI is **not** outstanding — `APIKeysCard.tsx` is mounted on the sign-on settings page and end-to-end verified (8 scopes listed, create/rotate/revoke with step-up 2FA); it had been mis-listed here. The migration needs no cross-driver test: the main configuration database supports SQLite only (`flags.SupportedDatabaseTypes`), and MySQL/PostgreSQL apply to the separate metric store. |
| An installed theme that renders "no data" as 0 | outside this repository (SAO) | **Accepted**: the default document is the panel's own now; the remaining risk is a third-party bundle |
| The frontend dependency tree had no advisory gate at all | `frontend/package.json`, `.github/workflows/ci.yml` | **Half closed 2026-12-22.** The server and agent have had `govulncheck` in CI since v1.6.11 was blocked by it; `npm audit` was never run anywhere, and the tree carried 27 advisories (2 critical, 7 high), including three in packages that ship in the bundle: `dompurify` (the XSS boundary behind `LocaleHint`), `react-router-dom` and `zod`. Those three are bumped, and CI now runs `npm audit --omit=dev --audit-level=high`. **Still open:** (a) `i18next` <26.3.4 is a **moderate** deepExtend DoS with no fix inside major 25, so it needs a 25→26/27 bump and a locale-loading retest; (b) the dev-only chain (`vite`'s launch-editor RCE advisories, `terser`, `source-map-js`) is excluded by `--omit=dev` on purpose — it never reaches a built artifact — and closing it means a Vite major; (c) there is no `dependabot.yml`, so everything above drifts again silently. `@tailwindcss/vite` and `tailwindcss` moved to `devDependencies` in the same change, because being runtime `dependencies` is what dragged Vite into the production audit tree |

## Data safety

| Item | Where | Why it is still here |
|---|---|---|
| Restored metrics startup could exhaust connection deadlines with stale planner statistics | `pkg/metric/coarse_rollup.go`; `docs/METRIC-RECOVERY-STARTUP.md` | **Fixed and deployed in v1.7.5**: the recovery statement constrained the tier through a join, so stale statistics drove the scan from the resolution index and re-read every series' rows once per metric; it now binds the tier id and forces the series-leading index on SQLite. Released binaries on a production-shaped restored store: 1.7s vs 30s+ deadline-exceeded, and MAC-WAN pinned v1.7.5 recovery passes on fresh pre/post ciphertext. The pinned v1.7.4 image still cannot restore a fresh archive without the scratch `ANALYZE` workaround, which is a rollback caveat rather than an open defect. Independent-media restore remains unverified and no production database was ever analysed |
| The legacy monitoring migration has no checkpoint, so a crash restarts it from the beginning | `internal/migrations/legacy_monitoring.go` | Re-running is idempotent (argued in the audit report), so the cost is time, not correctness |
| ~~The recovery page crashes in the browser~~ **closed 2026-12-30** | `frontend/src/pages/database_recovery.tsx`; `frontend/script/database-recovery.spec.py` | **The page opens and repairs the connection again.** From v0.1.24 to v1.8.33 it kept the translation function as state: React calls a function given to a state setter instead of storing it, so the page rendered until React gave up (error #301). That state is gone. The loader is outside the component now and runs when the page opens and after a sign-in, not when the language changes; [`REJECTED.md`](./REJECTED.md#panel-pages) has why the one-line cure this row used to name was not enough. CI starts a panel with a database it cannot reach and repairs it in a browser, which fails on the old page with React's own message. The same mistake was looked for with the type checker in all 1,730 calls of a state setter in `frontend/src`, and this was the only one |
| ~~`/admin` does not lead to a guide that is running~~ **closed 2026-12-30** | `internal/server/guide_server.go`; `frontend/script/database-recovery.spec.py` | **While a guide runs, every other page leads to it.** The redirect was a `NoRoute` handler, which sees only addresses without a route, and `/admin` with what is below it has had routes since 2026-09-27, `/terminal` since 2026-09-30. Installation, migration and recovery all had the fault. The redirect is middleware now (`leadToGuide`), so a route that the front end gets later is covered as well; [`REJECTED.md`](./REJECTED.md#panel-pages) has why it is not a list of addresses. A guide still serves its own page and, where people sign in, `/admin/oauth-2fa`. The answer is a 307 with `no-store`, because the address belongs to the panel again once the guide is done. `TestGuidesLeadEveryOtherPageToThemselves` asks every guide and the normal panel for the same addresses, and CI opens them in a browser on a panel in recovery and in migration. A browser that had kept a copy of the dashboard did not ask the server at all, which the next row closes |
| ~~A browser's copy of the dashboard can hide a guide that is running~~ **closed 2026-12-30** | `web/public/public.go` (`serveAdminAsset`); `frontend/script/database-recovery.spec.py` | **The browser asks before it uses its copy.** The document of `/admin` and `/terminal` had `Last-Modified` but no `Cache-Control`, so a browser could use its copy unasked for a tenth of the document's age: three days for one that is 30 days old. After an upgrade that showed the old dashboard as well. `serveAdminAsset` is nearly a copy of `serveAsset`, and in v0.1.47 only the original got a policy for files without a hash in their name. Both send `no-cache` now. It costs one round trip per opening, answered with an empty 304 while the document is the same; hashed files stay `immutable`. `TestEveryAdminFileStatesAPolicy` asks for every file of the admin, `TestAdminPagesAreAskedForEachTime` for the 304 and for a new document. CI opens the dashboard with a document 30 days old, restarts the panel into recovery and opens the same addresses in the same browser; without the header that browser stays on the dashboard. Three limits remain. The home page keeps its 60 seconds, which are there for the edge cache, and can hide a guide that long. The Back button shows the page as it was, also with `no-cache`; [`REJECTED.md`](./REJECTED.md#panel-pages) has why that is accepted. A copy from before this change is still used until it runs out or is reloaded |
| The auto-upgrade archive excludes `metrics.db` by design | `database/dbcore/dbcore.go` | **Accepted**. The upgrade log already says the local metric store is excluded and left in place; the archive is not a full backup |
| Empty-country GeoIP results can hide recovery | `utils/geoip/geoip.go`; `docs/GEOIP-EMPTY-COUNTRY.md` | Fixed/deployed in v1.7.10: successful completely empty results expire after one hour, positive/partial results retain 48 hours, and overlapping lookups cannot extend or overwrite a cached result. No incident had been traced to this cosmetic issue |
| The "persistent data" warning is inverted under a custom docker data-root | `database/dbcore/data_mount.go`; `docs/DATA-MOUNT-WARNING.md` | Fixed/deployed in v1.7.12: anonymous-like paths are not tied to the default root and no mountinfo path is proof of persistence. OVH published-image custom-root cases and OC424 actual bind log pass; runtime configuration still determines persistence |
| Session tokens and the 2FA secret are stored unencrypted at rest | `docs/AUTH-HARDENING.md` §3 | Proposal only; needs a key-management decision before code |
| ~~The auto-discovery key and the key of a temporary share link are checked without a limit~~ **closed 2026-12-30** | `internal/attempts/secret.go`; `web/api/client/autoDiscovery.go`; `internal/sharelink/sharelink.go` | **An address has ten tries at each of the two keys, and used ones come back one a minute.** A try is taken before the key is compared: of 60 wrong keys sent at once to a built panel, `main` checked 60 and this ten. That holds for either key, and the share link keys came in over six ways at once. Right keys cost nothing, so 60 agents that register at once next to nine with a wrong key all get their node. The same wrong key costs one try in 30 minutes, because an agent with an old key and a browser with an old cookie go on sending it. Neither limit shares tries with the other, the login form or the codes of sensitive operations. Two of the three places that compared the share link key did not take constant time; there is one place now. Found on the way and fixed: one failed read of a setting saved its default over the value, which could make a private site public. Rules, tests and what this gives up are in [`AUTH-HARDENING.md`](./AUTH-HARDENING.md#the-limits-on-shared-keys), the ways not taken in [`REJECTED.md`](./REJECTED.md#credentials). What this row said about `Math.random` is the next one |
| ~~The panel's pages make both of these keys with `Math.random`~~ **closed 2026-12-30** | `frontend/src/utils/randomKey.ts`; `frontend/src/pages/admin/settings/general.tsx`; `frontend/src/pages/admin/settings/site.tsx` | **Both come from `crypto.getRandomValues` now.** Length and characters are as they were: 24 and 8 letters and digits. A byte has 256 values and there are 62 characters, so the last 8 values are thrown away; otherwise the first 8 characters would come up more often than the rest. A browser without Web Crypto gets an error and no key, because `Math.random` must not step in unnoticed. `random-key.test.mjs` counts the characters over all values of a byte, and fails when another file in `frontend/src` starts to use `Math.random`. The three that use it make no secret with it: a delay between retries, a suggested name and the ID of a row in the list of uploads. `generated-keys.browser.spec.py` presses both buttons and compares the keys with the bytes they were made from. On a built panel over plain HTTP an agent registers with the one key, and the other opens a private site. Keys that exist already stay as they are until somebody makes new ones |
| ~~`GET /api/logout` writes an audit line for callers without a session~~ **closed 2026-12-30** | `web/api/public/login.go` (`Logout`); `database/accounts/sessions.go` (`EndSession`) | **Only a logout that ends a session leaves a line, and the line names the account.** Without a cookie, or with one that is made up, expired or already ended, the answer is the same redirect as before, and there is no line. A made-up token costs one lookup and no write. Of 60 such requests to a built panel, `main` logged 60 and this none. Of several logouts of one session that arrive together, one gets the line. Found on the way and fixed: when the database failed to delete the session, the panel logged a logout and answered as if it had ended. That is a `500` without a line now, and the browser forgets its cookie all the same. `web/api/public/logout_test.go` has each case, and `TestOnlyALogoutThatEndsASessionIsAudited` goes through the real router. The ways not taken are in [`REJECTED.md`](./REJECTED.md#credentials) |
| ~~While "disable password login" cannot be read, the login form accepts passwords~~ **closed 2026-12-30** | `web/api/public/login.go` (`Login`) | **The login form answers `500` until the setting can be read.** It is read before the limit and the password, so such a login checks nothing, creates no session and costs no try. On a built panel with passwords turned off and the table of the settings renamed away, `main` signed in 12 of 12 right passwords and this none. The guides for migration and recovery use the same handler. A stored value that is neither `true` nor `false` counts as one that cannot be read, and `nekomari permit-login` replaces it. `TestLoginIsRefusedWhileTheSettingForItCannotBeRead` sends more right passwords during the fault than the limit allows, then finds no session, no audit line, the whole limit and the setting as it was |
| Replacing an installed theme has no directory to serve off Linux | `web/api/admin/theme_install.go`, `web/api/admin/theme_swap_linux.go` | **Closed on Linux 2026-12-20.** The swap is one `RENAME_EXCHANGE`, so a request is served the old or the new copy and never a missing directory; the same reader loop saw the directory missing 86 times across 40 updates before the change and zero after. Windows, and any filesystem that refuses the exchange (`ENOSYS`, `EINVAL`, `EOPNOTSUPP`, `EXDEV`), keep the two-rename path where the window is real. A crash inside the swap leaves the previous copy under `data/theme/.install-*/`, and `sweepThemeStaging` removes it an hour later instead of leaving a whole theme on disk. Not exercised: power loss during the swap, and the Windows path on a real host — CI's Windows job compiles it, nothing runs it |

## Numbers and correctness

| Item | Where | Why it is still here |
|---|---|---|
| `Presence.Coverage` is a span, not a window coverage | `internal/sla/availability.go`; `docs/SLA-COVERAGE.md` | The v1.7.19 UI labels the existing span ratio, shows first/last observed bucket starts and explains that node presence uses ping tasks rather than agent uptime. Backend values are unchanged. A separate window-coverage field, including its boundary, cadence and maintenance semantics, remains undecided; an in-place redefinition would move stored figures and is not done |
| `PriceTags` missing/invalid expiry | `frontend/src/components/PriceTags.tsx` | **Fixed/deployed v1.7.7**: neutral localized unset/unknown labels preserve real dates/tags; focused, real embedded-browser, publication and OC424 continuity pass |
| ~~Dragging under a filter reorders only the visible subset~~ **closed 2027-01-01** | `frontend/src/pages/admin/index.tsx`; `frontend/src/pages/admin/nodeTable/NodeTable.tsx` | **A searched list cannot be reordered.** The request numbers the rows on screen from 0, so they collided with the weights of the hidden nodes. While the trimmed search is not empty the handles are disabled and say why, as does a text above the table, and a row that was picked up before the search is not moved when it is dropped. [Why not reorder the visible ones among themselves](./REJECTED.md#panel-pages). `frontend/script/admin-node-table.browser.spec.py` tries the mouse and the keyboard under a search and expects no request, then moves a node after clearing it. Orders that were mixed up before stay as they are until somebody moves a node |
| Uptime history / restart count | `docs/UPTIME-HISTORY.md` | Uptime history is deployed in v1.7.8. It records bucketed positive readings, not reboot events; trustworthy restart counting remains open |
| ~~The restart counter and the event log can disagree~~ **closed by v1.8.30** | `internal/metricstore/report_batcher.go`; `internal/eventlog/`; `database/models/models.go` | A reboot used to be two independent derivations, and on 2026-12-24 both of them recorded 32 reboots that never happened. **The counter now publishes `clients.restart_count`**, written in one transaction with the event row, so the number starts at whatever the row holds rather than at zero, cannot go backwards, and a reboot recorded while the panel was down arrives with the node's next report. A report carrying no boot identity still supplies nothing and keeps the uptime inference, which is now the only place a restart is inferred rather than read. **`clients.last_boot_id_since`** makes a replacement count only once the identity it replaces has been held for two sample intervals, which is what the flap needed. **Measured in production on 2026-12-25** ([DEPLOY-OC424](./DEPLOY-OC424.md#v1830-cutover-2026-12-25-utc)): the two metrics moved from a one-day retention to 30 with the one-time marker recorded, the columns arrived with 19 rows, the counter kept its 0 points because no reboot has been confirmed since the restart, and the **32 false rows were deleted in a transaction** after a `.bak` and a row-level `INSERT` dump, leaving events, the count and the metric agreeing at zero. **Measured in production on 2026-12-25**: KFC's identity moved after three hours of stability and the three sources moved together — one event row, `restart_count` 0→1, and `system.restarts` 1.0 published at the same second — while the panel restart ten minutes later changed none of them ([DEPLOY-OC424](./DEPLOY-OC424.md#v1831-cutover-2026-12-25-utc)). **Three more paths the shipped v1.8.30 code still had** — a compare-then-swap that could count one reboot twice under concurrent reports, the uptime inference moving a count the client row owns, and a row behind the published point publishing a decrease — are fixed in v1.8.31 and on the panel. **Still open**: two nodes (`Windows-WAN`, `AONE 9800X3D`) send no boot identity at all, so their count still comes from the uptime inference, which is why the fallback has to exist; and the node page still reads the last published point inside the selected window rather than the durable column |
| ~~A definition's stored retention is never revised, so two node metrics kept a one-day policy~~ **closed by v1.8.30** | `internal/metricstore/definitions.go`; `pkg/metric/store.go` | `system.uptime_seconds` and `system.restarts` were stored with `retention_days = 1` in production while every other node metric was 90, because an existing definition keeps its stored retention on purpose and the legacy monitoring import creates the definitions it lacks with the span of the data it copies, which `legacy_monitoring.go` floors at one day. `repairLegacyImportRetention` moves only a definition still at exactly that legacy span, once, recorded through a new `StateMarker` pair on the metric store; an operator's value is left alone, including a one-day value set after the repair has run. Verified by the production reading that motivated it (904 uptime points over exactly 24 h against 1,846 `cpu.usage` points over 30 days) and by two tests: the production shape is corrected, and 3 days stays 3. **What is still open**: the row cost of the correction is real — uptime is one row per node per minute, so 30 days over 20 nodes is about 860,000 rollup rows on a store holding 1.35 M — and an install that wants less should set the preset |
| ~~`admin:getEvents` has no panel UI~~ **closed 2026-12-30** | `frontend/src/components/NodeEventTimeline.tsx`; `web/api/client/uploadBasicInfo.go` | **A node's reboots and public address changes are listed below the charts** on `/instance/:uuid` and on `/admin/servers/:uuid/charts`, which stays the panel's own page when a theme replaces the first. Only an administrator's page sends the request: the method is not in the tier table, so the server refuses every lower role, and `/instance/:uuid` is public. This row used to say that the rows are written. That was true of reboots only: v1.8.28 put the `ip_change` writer into a function the v2 handler had already stopped calling, so no release ever recorded an address change. It does now, from the first upload after the upgrade; earlier changes cannot be recovered. **Still open**: nothing holds back a node whose address alternates, as the two-interval rule does for reboots, so it gets a row per change, at most one per basic-info upload (every 5 minutes by default) |
| Panel self-metrics history | `docs/PANEL-HISTORY.md`; `docs/PANEL-POOL-HISTORY.md`; `docs/THEME-CACHE-HISTORY.md` | RSS, heap and goroutine history is deployed in v1.7.11; interval pool-wait history in v1.7.13; theme-cache history in v1.7.14. Restart counts and complete v1.8 remain open |
| The 160 KB entry target was withdrawn for a ratchet; the fleet's 35-request figure is still a hand measurement | `frontend/src/main.tsx`; `frontend/script/asset-budget.mjs` | Measured 2026-12-05 on a clean build of `main`: entry 180,181 B gzip, of which 81 % is third-party and `react-dom` alone is 114 KB. Routes are already fully lazy. The three cheap fixes were measured and closed — lazy `en.json` reaches 147 KB but breaks the no-flash first frame and `script/i18n-lazy.test.mjs`; `sonner` is bound to `src/lib/api.ts`; the `react-router` build switch is worth 6 bytes. The 160 KB target was therefore withdrawn on 2026-12-05 and replaced by a 2 % ratchet against the measured baseline, enforced in CI (`node script/asset-budget.mjs dist --check`); lowering the baseline when the build shrinks keeps it honest. Nothing in CI runs `npm run report:assets`, and the 35-request figure exists only as hand measurement against the fleet (73/69) — but the panel's own signed-in first open is now a CI assertion: `frontend/script/js-request-budget.spec.py` runs in the `panel-smoke` job and fails above 75 JS requests or below a floor of 10 (measured 58 on a fresh install). That guards the panel's payload; it does not make the fleet reach 35. See [`REJECTED.md`](./REJECTED.md#frontend-payload-budget) |
| ~~One bad metric parameter fails a whole batch query~~ **closed by v1.7.22** | `web/rpc/jsonrpc/public.metric.go` | **Deployed in v1.7.22**: mixed batches keep valid keys and return per-key `errors`; an all-invalid batch is still rejected with the per-key failures in the error data |
| Non-root ICMP and Windows/macOS agent footprint | `agent/` | netstatic, ping precision and the Linux footprint measurement shipped (v1.6.22–v1.6.25). Still open: non-root agents without `CAP_NET_RAW` cannot probe, and Windows/macOS peak memory/disk growth are unmeasured. Found 2026-12-30: on Windows every report formats the addresses of all open sockets only to count them (`agent/monitoring/unit/net.go`), two allocations per TCP socket and one per UDP socket, so its cost grows with the host's connections. Counting the rows of the table would do, but needs a system call of its own and an agent release |
| Legacy ping quantiles are unknown across the migration window | `web/rpc/jsonrpc/public.metric.go` | **Accepted**: the report says so itself |
| ~~Timestamps render in the viewer's own timezone with no zone label~~ **closed 2026-12-26** | `frontend/src/pages/admin/probe-quality.tsx`, `frontend/src/pages/admin/PingUnknownDiagnostic.tsx` | **Both measured sites now render through `components/status/slaFormat.ts`'s `formatTime`**, which takes the language and appends the zone, so a probe's own clock reading no longer disagrees with the SLA incident list beside it; the helper now reaches 22 files. The eleven remaining `toLocale*` occurrences are unchanged and were never this item: five format **numbers** (`pprof`, `PanelHistory`, `settings/metrics`), four are the helper's own internals, two sit inside a commented-out block in `pages/admin/exec.tsx`, and `Footer.tsx`'s `zh-CN`/`GMT+8` build stamp is a deliberate fixed zone. "~33" counted all of those, which is how a two-site job looked like a thirty-site one |
| The panel's own cycle total is a shadow with no consumer | `internal/trafficcycle/`, `web/rpc/jsonrpc/admin.trafficcycle.go` | 2026-12-23: a per-node `CycleConfig` exists (`agent`/`monthly`/`fixed_days`/`manual`, with reset time and timezone), the panel accumulates its own period total beside the agent's, `admin:getTrafficCycle` returns both with the drift, and the forecast now projects each node over its own window. What is still missing: nothing publishes the panel-computed total (the published `traffic_up` is still the agent's ledger). The forecast page and, since 2026-12-30, the node pages show it only as a comparison. Publishing is the step that changes a released metric's meaning, so it waits for fleet-wide drift evidence from `admin:getTrafficCycle`, which is the reason the shadow was written first |
| ~~The node detail page shows a published total without the period it covers~~ **closed 2026-12-30** | `frontend/src/components/NodeTrafficCycle.tsx`; `frontend/src/utils/trafficCycle.ts` | **Both node pages show administrators the published cycle total and the dates it covers**: in the details card of `/instance/:uuid` and at the top of `/admin/servers/:uuid/charts`. `admin:getTrafficCycle` is not in the tier table, so nobody else's page sends it. This row had the premise wrong: `Traffic` in the card counts since the node booted, and neither page showed the published `traffic_up`/`traffic_down` at all. The method names only the UTC day a cycle starts on, so the browser works the dates out from the node's settings and shows them only if they start on that day. Against `internal/cycle` on 60,320 settings and moments, 133 differ, for two reasons: the server had newer time zone data (Cuba, 2026f), or the reset was on a 31 March whose midnight the Azores skip. **Still open**: for a node in `agent` mode the page says that the panel does not know the dates, and a monthly cycle without a time zone of its own shows only its first day, because no answer names the panel's zone |
| A cycle that starts on a moved reset day is reported to end one reset too late | `internal/cycle/cycle.go` (`nextReset`); `internal/cycle/cycle_test.go` | Found 2026-12-30. With reset day 29, 30 or 31, a month without that day resets on the 1st of the next one, and that month still has its own reset ahead. `nextReset` skips it: for day 31 and a start on 1 March it answers 1 May, and a test pins that. But the panel's next period and the agent's `GetLastResetDate` both start on 31 March. In 2026 and 2027 the reported end is wrong on 56, 58 and 300 of 730 days for reset days 29, 30 and 31, and never for 1, 24 or 28. Stored totals are right, because a period is keyed by its start. The forecast page and the forecast alerts project to that end, over about two months instead of one, so on those days they can warn of a limit the node will not reach. The node pages work the end out themselves and show 31 March. Left alone here because another branch is changing the traffic-cycle code |
| The shadow agrees with one node's ledger to 0.25%, and with no other yet, because no reading can be comparable before its node's next boundary | `deploy/panel-cycle-report.sh`, `admin:getTrafficCycle` | **Asked and running since 2026-12-23**: three representative nodes are in `monthly` mode with the panel stopped while the columns were set (see [DEPLOY-OC424](./DEPLOY-OC424.md#v1828-cutover-and-the-billing-period-experiment-2026-12-23-utc)) — one that rebooted inside its cycle (BERO, day 24 CET, and its agent's own `--month-rotate` moved to match), one non-UTC pair on a day-1 CST boundary (MAC Server, Windows-WAN). The shadow rows exist and accumulate. **The first comparable readings are BERO at `2026-12-23 23:00 UTC` and MAC Server/Windows-WAN at `2026-12-31 16:00 UTC`** — before its own boundary a node reads *lower* than its ledger by construction, because the panel can only count what it saw, and the first report of a period is a baseline so each period is short by at most one sample interval. Read the pair with `deploy/panel-cycle-report.sh` (it copies db+wal+shm first; see below for why) or `admin:getTrafficCycle`. **Reading it is scheduled, not remembered**: `deploy/cycle-boundary-check.sh --expect <uuid>=<period>` fails when a period did not open, and two systemd timers on BERO fire it at `2026-12-24 01:00 UTC` and `2026-12-31 18:00 UTC` (units and log paths in [DEPLOY-OC424](./DEPLOY-OC424.md#v1828-cutover-and-the-billing-period-experiment-2026-12-23-utc)). **The 01:00 UTC run passed** (`3 passed, 0 failed`, exit 0): BERO's period is `2026-12-23`, panel **15,177,696 / 99,496,597** against the agent's **15,215,332 / 99,586,020** — −0.25% in, −0.09% out, and the panel low by the one-sample interval it is short by construction. The 53 `Cycle total disagrees` lines per five minutes became **zero**: the two counters were counting different windows (the agent's began on 11 November, its old rotate day, while the panel's began 23 November 23:00 UTC), which a panel-lower number cannot be told apart from a bug without checking the window first. **Reading and configuring are API calls since v1.8.29** — `admin:getTrafficCycle` and `admin:setClientCycle` are reachable by a key, so the stop-the-panel-then-SQL workaround and the database-copy read are retired — and **a panel restart inside a period was measured** during that cutover: same period, total continued, drift shrank by the reports the panel missed, no reset and no double count ([DEPLOY-OC424](./DEPLOY-OC424.md#v1829-cutover-2026-12-24-utc)). What is still unmeasured is an Agent restart inside a period and a boundary crossed while the panel is down. The other two nodes' boundaries are `2026-12-31 16:00 UTC`. What is still missing is any publish switch-over, which waits for a full period on each node — BERO's next boundary is `2027-01-23 23:00 UTC` |
| ~~A node's billing period cannot be set without an interactive admin session~~ **closed by v1.8.29** | `web/rpc/jsonrpc/admin.trafficcycle.go`, `pkg/rpc/apikey_scopes.go` | `admin:setClientCycle` is the audited writer, and since v1.8.29 it carries `nodes:write`, so a key sets a cycle without a session and without stopping anything: measured 2026-12-24 against production, three separate writes (a no-op round trip on BERO, a `fixed_days` excursion on OC424 and its revert to `agent`). The v1.8.28 detour is kept because it is the reason the scope exists: on 2026-12-23 the columns were set with `sqlite3` against the live database, the panel held a `komari.db-wal` that had been unlinked (`/proc/1/fd` → `(deleted)`), kept reading the old snapshot and checkpointed its own over the update on shutdown, so the write vanished and nothing logged a thing. The two workarounds that followed — stop the panel, and read the shadow from a copy of the database — are both retired. The measurement is in [DEPLOY-OC424](./DEPLOY-OC424.md#the-lost-update-a-sqlite3-cli-write-while-the-panel-was-running) |
| Report ingestion is measured off a file, not in production | `internal/metricstore/report_persistence_bench_test.go` | **The flush itself is measured since 2026-12-25.** `BenchmarkWriteReportBatchPersistence` times `writeReportBatch` against a file-backed store, so transaction, WAL and rollup maintenance are in the number: fleet=1 2.82 ms, fleet=20 50.5 → 37–39 ms, fleet=128 318 → 230–242 ms, after caching prepared statements by SQL text (−26%, [PERFORMANCE](./PERFORMANCE.md#the-report-flush-measured-end-to-end-2026-12-25)). What is still unmeasured: the network side of ingestion, a fleet at its real peak (20 nodes is this fleet, not a ceiling), and p99 on a live panel. The mapping benchmark's 204 KB/op remains its own preallocated `points` buffer, not the mapping. The largest remaining item is `prepare` inside the transaction cascade (~34% of a flush), which needs a per-transaction statement cache; it is closed in [REJECTED](./REJECTED.md#report-ingestion), because 37 ms per fleet-minute is 0.06% of one core and the change moves a chain of function signatures |
| ~~A viewer who stops reading a plugin's stream for a moment gets a shortened response that looks complete~~ **closed 2027-01-01** | `internal/plugin/response.go` (`waitForRoom`, `send`); `utils/log/gin.go` (`GinRecovery`) | **Once output was refused, the response is broken off**: `send` panics with `http.ErrAbortHandler`, and `GinRecovery`, which took that for a bug and so let the response end as usual, passes it on. Over real connections behind the panel's middleware the viewer now gets `unexpected EOF` with HTTP/1.1 and a stream reset (`INTERNAL_ERROR`) with HTTP/2; with either half of the change taken out both read a clean end again. A viewer who asks with HTTP/1.0 still cannot tell, because there the end of the connection is the end of the response: a reverse proxy needs `proxy_http_version 1.1`, which the configurations here set |
| A plugin's stream that ends early for another reason than a slow viewer still looks complete | `internal/plugin/response.go` (`fail`, `send`) | Found 2027-01-01 beside the row above. If the script throws after its first `res.write()`, writes nothing for its `timeout`, or is stopped with its plugin or the panel, the response ends as usual. For an endless stream that is what one would want, and `TestRequestsEndWithThePlugin` and `TestEndStreamsEndsOnlyStreams` expect it. For a download it hides that something is missing, and the host cannot tell the two apart |
| ~~Three settings fall back to the opposite of their default~~ **closed 2027-01-01** | `utils/messageSender/sender.go`, `utils/messageSender/operational.go`, `utils/notifier/offline.go`, `utils/notifier/expire.go`, `web/rpc/jsonrpc/admin.system.go`, `web/api/client/uploadBasicInfo.go` | **A missing `notification_enabled`, `expire_notification_enabled` or `geo_ip_enabled` now counts as on, and that is what gets saved.** A failed read is still an error or counts as off, and changes nothing. Two more places had it: the notices about backups and the region of a node took a missing setting for off, without saving it. With the right default, `CheckExpire` would have panicked when `expire_notification_lead_days` was missing too, because the fallback was an `int` and the code asserted `float64`; it reads the number as an `int` now. `configtest.OnByDefault` runs each place with the setting missing, on, off and unreadable, and checks what is stored afterwards. Those tests fail with the old code |
| ~~Visitors can read a node's `message` in its recent reports~~ **closed 2027-01-01** | `web/rpc/jsonrpc/public.go` (`publicGetClientRecentRecords`), `web/api/ws.go` (`WithoutMessages`), `web/router/recent_message_test.go` | **`GET /api/recent/:uuid` and `public:getClientRecentRecords` give `message` and `backup.message` only to administrators and API keys with `nodes:read`**, by the rule of `/api/clients` and with the same function, for every report in the list. Everybody else gets an empty `message` and a `backup` without its reason. The tests send both requests through the real routes as eight kinds of caller and compare the whole answer, and let administrators and visitors read at the same time. They fail with the old code, and the second one also, under `-race`, with a version that writes to the stored reports. No other method returns these texts to visitors: of the callers of `GetLatestReport` and `GetRecentReports`, `common:getNodesLatestStatus` already had the rule, `common:getNodeRecentStatus` and `admin:getProbeQuality` copy neither text, and the traffic notifier answers nobody |

**Acceptance for the switch-over**, written 2026-12-24 so that January is a check rather than a debate. The
panel's own total replaces the agent's ledger for a node only when all five hold, each measured rather
than argued:

1. **One full period, read as it goes.** BERO through `2027-01-23 23:00 UTC`, read at least daily: `|drift|`
   under 1% at every reading, and under 0.5% at the last reading before the boundary. A single number at
   the end cannot show a total that was wrong in the middle and caught up.
2. **A boundary with the panel running.** Measured 2026-12-24: the period key moved, both totals restarted
   from the first report, and the 53 `Cycle total disagrees` lines per five minutes became zero.
3. **A panel restart inside a period.** Measured twice on 2026-12-24 (the v1.8.29 cutover, then the
   boundary test): the period did not change, the total continued, and the drift shrank by exactly the
   reports the panel was not running for — no reset, no double count.
4. **An agent restart inside a period.** Measured 2026-12-24: the counters persisted (they live in
   `net_static.json`), the `counter_epoch` changed, and the panel continued adding deltas.
5. **A boundary crossed with the panel down.** Measured 2026-12-24: the old period froze at the stop
   (`updated_at` equal to the stop second) and the new period opened from a fresh baseline with nothing
   carried forward.

The one shape still backed by unit tests alone is **a counter regression** — an agent that loses its
`net_static.json` and reports a smaller total — where the accumulator must rebase instead of adding a
negative delta. It is the case HKHKT produced in the opposite direction. If any of the five fails on the
day, the answer is not "switch anyway": it is that the panel cannot be the billing source **for that
node**, which is a per-node decision because the mode is per-node.

## Feature gaps (from the 2026-10-18 review)

| Item | Where | Why it is still here |
|---|---|---|
| The MCP endpoint is off by default and unreachable with an API key | `web/mcp/`, `pkg/rpc/apikey_scopes.go` | Shipped 2026-12-23 as a bridge to the RPC registry, since 2026-12-29 through `jsonrpc.CallFromGin`, so a sensitive method asks for the 2FA code there too; it answers only when `NEKOMARI_MCP=1`, and only to a session principal — `APIKeyHTTPAllowed` fails closed on a route with no reviewed mapping, so a key cannot use it until `/mcp` is added to `apiKeyRoutes`. That mapping is a permission decision, not a code detail: the same key could then drive `admin:*` from an LLM client, and the scope that should mean "may operate the panel through an agent" does not exist yet |
| Feedback from the `2026-10-18` feature audit not yet scheduled | `docs/audits/2026-10-18/feature-gaps.md` §FG-10…FG-20 | Audit-log filtering and CSV export shipped in v1.6.21. Still open: metric/record CSV export, exec result history, forecast cost column, CPU temperature and disk I/O (agent release), HTTP status/TLS expiry (agent release), single-account/roles decision, English server errors in the UI |

## Release, deployment and operations

| Item | Where | Why it is still here |
|---|---|---|
| Most agents still run as root; only MAC is non-root | `docs/DEPLOY-OC424.md` | The NOSLA pattern (unprivileged user + `AmbientCapabilities=CAP_NET_RAW`) works; Alpine has no `setcap`. OpenRC install support shipped in v1.6.25, but moving users is still a fleet-wide change |
| ~~An agent's long poll can outlast the shutdown limit~~ **closed 2027-01-01** | `web/agent/v2_events.go`; `internal/server/runtime.go` | **A stopping server ends the waits of its long polls through `RegisterOnShutdown`, as it does plugin streams.** An ended poll gets the ordinary empty answer. Only the wait ends: the contexts of the requests stay valid, and the signal belongs to one server, not to the process. `TestShutdownEndsLongPolls` stops a panel with an open poll and a report that is not handled yet: it stopped in 21 ms, all cleanups ran, and the report was in the metric database. Without the fix the poll is still open after 5 s. **Still open**: other requests can outlast the 10 s too, such as a large download, or a file operation that waits up to 90 s for its agent |
| Windows local builds can fail on a locked esbuild temp file | Windows dev environment | The build itself is deterministic on Windows: two builds with a project-local `TEMP`/`TMP` were byte-identical (819 files, diff 0). With the system `%TEMP%`, esbuild sometimes cannot delete its temp file ("Access is denied"); CI's Windows runner is unaffected. Not a source change — a dev-environment workaround until the temp cleaner/AV exclusion is settled |
| Encrypted backup follow-up | `docs/ENCRYPTED-BACKUPS.md`; `docs/MAC-WAN-BACKUP.md` | MAC-WAN's encrypted daily timer is active and has run repeatedly; the newest scheduled archive is 2026-11-16T03:30:16Z, about 258 MB, and the 15-minute health timer reported `status=ok` for it. The v1.8.1 cutover added pre and post archives that passed isolated v1.8.0 and v1.8.1 boot drills. Owner-reported offline download is not independent-media restore. Live incident delivery and a stronger drill policy remain open; keep all old plaintext and manual rollback copies until explicit deletion approval |
| Bounded execution history | [Merged PR #165](https://github.com/Aone2233/Nekomari/pull/165); [design and rollback evidence](./EXEC-HISTORY-DESIGN.md) | Included in the v1.8.3 panel slice above. The owner approved proceeding after the synthetic UI handoff, not a new production browser test. |
| ~~OIDC + 2FA makes SSO login fail-closed with no way for the browser to answer the challenge~~ **closed 2026-12-30** | `web/api/public/oauth_challenge.go`; `frontend/src/pages/oauth_2fa.tsx` | **The browser is asked for the code, and only a right one creates a session.** The callback starts a challenge that lasts five minutes, takes five codes and can be finished once. [`AUTH-HARDENING.md`](./AUTH-HARDENING.md#the-second-factor-of-a-provider-sign-in) has the rules and why the token is in a cookie. CI runs the whole flow against the real binary with a provider on loopback (`frontend/script/oauth-2fa.spec.py`). **Still open**: no real provider has been used, as in the row on OAuth admission below |
| `sso_id` survives a password change, and `DeleteAllSessions()` is global | `database/accounts/` | Policy questions now that the SSO path requires TOTP; recommendation was (b)+(c) in the audit report |
| A committed admin password from the SECRETS incident still has to be changed | `docs/SECRETS.md` incident 4 | An ops action on the live panel, not a repository change |
| A Cloudflare Worker and an `AAAA 100::` record for `monitor.orderly2233.org` remain | `docs/RETIRE-CF-PROBE.md` | Removable only in the Cloudflare dashboard |
| The connection-pool counters are snapshots, not history | `web/api/admin/pprof.go`; `docs/PANEL-POOL-HISTORY.md` | **Delivered in v1.7.13:** bounded, session-only interval-delta history supplements the v1.6.20 instantaneous snapshots. It is not request latency, a cumulative total, an alert or full observability |
| ~~The terminal page opens no terminal on a panel reached over plain HTTP~~ **closed 2026-12-30** | `frontend/src/utils/uniqueId.ts`; `frontend/src/pages/terminal/terminalTypes.ts` | **Tabs are numbered now**, by a counter that needs nothing from the browser; `crypto.randomUUID` exists only over HTTPS and on localhost. The only other call in the panel, for the rows of the upload list, had a fallback and uses the same counter. `frontend/script/terminal-page.browser.spec.py` opens the page under an address that Chromium treats as plain HTTP, and `unique-id.test.mjs` fails if anything in `frontend/src` asks for `randomUUID` again. Not tried on a deployed panel |

## Accessibility, verification and visual checks

| Item | Where | Why it is still here |
|---|---|---|
| ~~No screen-reader pass over the node-detail chart or the dashboard~~ **closed 2026-12-30** | `frontend/src/components/ui/chart.tsx`; `frontend/src/pages/instance/LoadChart.tsx`; `frontend/src/pages/admin/dashboard.tsx`; `frontend/src/components/Node.tsx` | **Both were gone through with Orca, and what it could not read is fixed**, on the public home page and on the admin dashboard. The charts gave only a time when they got the focus, kept the arrow keys from the user and talked with every report; now each point is read on request, and a table sums up the lines. Buttons say which chart or server they act on, and changes are announced. CI runs `frontend/script/panel-a11y.spec.py` against the real binary; each of 61 deliberate breakages, a name, role or announcement taken away, turned a test red. [What Orca says and how to repeat it](./TESTING.md#charts-and-dashboards-with-a-screen-reader). **Still open**: Orca's log was read, in English; nobody listened, and no other screen reader or touch screen was used |
| ~~Moving a node or a ping task with the keyboard is announced in English, by internal ID~~ **closed 2027-01-01** | `frontend/src/components/admin/ReorderHandle.tsx`; `frontend/src/lib/reorder.ts` | **The arrow keys move a row by one place, and the handle and each step are announced by name and position in all five languages.** Before, a key moved the row by 25 pixels. Viewers get no handle, because the server refuses them. `admin-node-table.browser.spec.py` and `ping-family.browser.spec.py` in `frontend/script/` move rows by keyboard in every language and compare all that is announced; `reorder.test.mjs` checks the texts. Checked in Chromium's accessibility tree, not with a screen reader: the handle has the markup that [Orca was found to need](./TESTING.md#charts-and-dashboards-with-a-screen-reader) for the charts |
| Moving a tab of the terminal or of its editor with the keyboard is announced in English, by internal ID | `frontend/src/pages/terminal/TerminalTabBar.tsx`; `frontend/src/pages/terminal/FileEditorDialog.tsx` | Found 2026-12-30, split from the row above on 2027-01-01. These are the default texts of `@dnd-kit/core`. `frontend/src/lib/reorder.ts` has the ones of the admin lists |
| OAuth admission has never been exercised against a real provider | `docs/OAUTH-INTEGRATION.md` | Production OAuth is off; every provider path is tested against a fake |
| A mixed-family task's chart legibility has not been reviewed on real data | `docs/ROADMAP.md` C2 | Visual; needs a human looking at the dashboard |
| The edge path (origin → US-East POPs) and whether `PUBLIC_MAX` is the right alert threshold | `deploy/panel-probe.sh` | POP-specific and time-window-specific; needs a live sample, not a code change |
| No person has used the terminal dialogs with a screen reader | [Terminal dialog check](./TESTING.md#native-terminal-dialog-check) | They have been through Orca on Linux, driven by a script that reads its log. NVDA, JAWS and VoiceOver have not been tried. Needs somebody who uses one: whether the words are right, and whether they come at the right moment |
| ~~The right-click menus of the file manager and its editor need a mouse~~ **closed 2026-12-31** | `frontend/src/pages/terminal/FileContextMenu.tsx` | **Shift+F10, the menu key, and each row's "…" button now open the full context menu** across file rows, the editor file tree, editor tabs, and editor text, with arrow/Home/End/typeahead navigation, submenu Left/Right, Escape focus return, and accessible labels in all five languages (PR #281) |

## Repository and documentation hygiene

| Item | Where | Why it is still here |
|---|---|---|
| ~~`docs/audits/` has no retention policy or owner, and one tree ships a production-mutating script~~ **closed 2026-12-30** | `docs/audits/README.md`, `script/docs-index.mjs` | **The policy and the owner are in [`docs/audits/README.md`](./audits/README.md): evidence stays for good, a script that changes a machine does not.** There were three of those, not one: two deployments of the panel and the installer of an agent, each of which had run on production and still could. They are gone, the README of that day says what they did, and Git has the originals. CI fails when a file there can be run, when a script is not in the list of those that only read, and when a listed one has changed. It cannot tell what a script does |
| ~~The React Compiler rules are advisory until the remaining findings are triaged~~ **closed 2026-12-30** | `frontend/eslint.config.js`, `docs/ROADMAP.md` A4 | **`npm run lint` enforces all 14 of them now**, in `src/` and in the fixtures. `src/` had no findings left; the three in `script/number-picker.browser.tsx` are fixed and nothing is suppressed. Lint rules only: no compiler is in the build. With a violation put into each of the 322 components and hooks, 314 were reported in full; the other eight are named in [`TESTING.md`](./TESTING.md) |
| ~~Terminal dialog accessibility~~ **closed 2026-12-30** | `frontend/src/pages/terminal/TerminalDialog.tsx` | **Every gap found in the dialog is fixed, and undoing a fix turns a test red.** The focus was lost after a dialog from a menu, when what had opened it was gone, and under Orca in Chromium, where Enter then did nothing. In "Delete", Enter deleted the file after no more than a click on the text. The number of suggestions, a running action and the reason for a refusal were never announced. Suggestions covered the focused button, and at 400% zoom the buttons were out of reach. Some colours were too faint, and some buttons English in every language. Checked in Chromium, Firefox and WebKit, and with [Orca on Linux](./TESTING.md#native-terminal-dialog-check). What a person with a screen reader would say of it is [still open](#accessibility-verification-and-visual-checks) |
| ~~`README_zh-cn.md` has drifted 129 lines behind `README.md`~~ **closed 2026-12-30** | `README_zh-cn.md`, `script/docs-index.mjs` | **Translated in full again, and CI now notices when the two part.** `docs-index.mjs` writes the list of documents into both and fails if their headings, table lengths, code blocks or links differ. It cannot tell whether a changed sentence was translated. Two claims were out of date in both: which files a release has, and which releases use the `komari-agent-*` names |
| ~~`docs/V1.8.1-CURRENT-STATUS.md` is named "current" and is six versions old~~ **closed 2026-12-30** | `docs/V1.8.1-ACCEPTANCE.md` | **Renamed to what it is, an acceptance record of 2026-11-16**, which it now says at the top. All references follow, and no release, issue or pull request linked to the old address |
| ~~CI does not repeat or shuffle most of the server's packages~~ **closed 2027-01-01** | `.github/workflows/ci.yml` | **CI runs the 13 packages that PR #279 isolated with `-race -count=2 -shuffle=on`.** Before that they ran once and in the order of their files, and 49 tests had come to depend on it unnoticed. `script/go-test-alone.sh` covers 11 of the 13 as well; `internal/server` and `web/api/client` are left out for their running time. See [tests that share state](./TESTING.md#tests-that-share-state) |
| ~~The mutation-envelope check is re-implemented at 25 call sites~~ **closed 2026-12-26** | `frontend/src/lib/apiResponse.ts`, `frontend/src/pages/admin/nodeTable/mutationResult.ts` | **24 hand-rolled checks in 15 files now call the shared helpers** — `requireApiSuccess` where the response is still an unread stream, `assertApiSuccess` where the body was already parsed, and a new non-throwing `isApiSuccess` for the pollers that must keep polling on a non-envelope answer. The fifteen that never tested `response.ok` now do by construction, so a 500 carrying `{"status":"success"}` no longer reads as saved. Only the two modules that own the definition compare `status` themselves, plus `exec.tsx`'s task-status badge, which is a task state string rather than a response. The upload client's test harness now resolves its `@/lib` import instead of running one bare CommonJS file, which is what let it exercise the shared helper at all |
| ~~`/api/clients` re-identifies the principal on every WebSocket message~~ **closed 2026-12-30** | `web/api/ws.go`, `database/accounts/sessions.go` | **A connection now keeps its session lookup for as long as asking again would give the same answer** (`SessionPrincipal.Current`): until a session is revoked, an account is written, the session expires or the cached row reaches its 30 seconds. The check takes no lock and runs no query; 200 messages make one lookup instead of 200. Access that is taken away still ends with the next message. API keys are still read from the database for every message, as [`API-KEYS.md`](./API-KEYS.md) promises, and so are agent tokens. `/api/rpc2` still looks the session up for every frame; it was not part of this |
| ~~Three tests of `web/api/admin` fail when the package runs twice in one process~~ **closed 2026-12-30** | `web/api/admin/test_db_test.go`; `web/api/admin/2fa_test.go`; `web/api/admin/download_audit_test.go` | **The tests share one database that `TestMain` opens, and remove the accounts and audit lines they add.** CI runs the package with `-race -count=2 -shuffle=on`, as it does `web/rpc/jsonrpc`; 40 of 40 seeds passed, and so did each of the 59 tests twice on its own. See [tests that share state](./TESTING.md#tests-that-share-state) |
| ~~Tests of 13 other packages depend on the tests before them~~ **closed 2026-12-30** | `database/clients`, `database/models`, `database/tasks`, `database/unlock`, `internal/metricstore`, `internal/migrations`, `internal/plugin`, `internal/server`, `pkg/rpc`, `utils`, `utils/messageSender`, `web/api/client`, `web/mcp` | **All 49 repeat-run and order-dependent test leaks across the 13 packages are fixed** (PR #279), and all 75 Go packages now pass alone, repeated, shuffled, and on a read-only source tree. CI repeats and shuffles them since 2027-01-01. See [tests that share state](./TESTING.md#tests-that-share-state) |

## Withdrawn — checked, and not defects

| Item | Why it is not a finding |
|---|---|
| "The rollup cleanup deletes a whole tier unconditionally" | Both branches are deliberate. A metric with `RetentionDays: 0` is a **disabled metric**, and tiers that `withMetricRetention` omits are derivable from the retained finer tier. `TestCleanupExpiredRemovesExpiredAndInvalidTiers` and `TestUpdateMetricRetentionDefersDisabledMetricCleanup` pin both |
| "The restore path overwrites `MigrationTargetKey`, so a migration sees source == target" | The write is correct; the *documentation* was narrower than the behaviour. The key records the current target, and the refusal is explicit and now says what to pass instead |

## Historical

The 2026-09-18 batch this file used to track is fully released (v0.1.6 through v0.1.8),
and its decisions are recorded where they happened:

| Record | What it holds |
|---|---|
| `docs/ROADMAP.md` | the audit of what was wrong (sections A–G), the six-feature plan (H), and the decisions waiting on the owner (F). **Frozen 2026-09-27**; read it as history |
| `docs/DEPLOY-OC424.md` | the deployment runbook and one section per rollout, each dated |
| `docs/audits/` | dated audit evidence; [its README](./audits/README.md) lists the audits and says what stays. The 2026-10-01 `FINDINGS-STATUS` table is a **snapshot**, superseded by this file |
| `docs/FOLLOWUP-v0.1.*.md` | per-release follow-ups |
| `CHANGELOG.md` | what shipped, per release |

**Things that will bite again** (kept from the previous revision, all still true):

- **2FA breaks password-only automation.** Every script that logs in must go through
  `deploy/nekomari_auth.py` with `NEKOMARI_2FA_SECRET` set. The failure looks like a
  broken script rather than a rejected login.
- **`/api/me` returns 200 for guests.** Check `logged_in`, not the status code.
- **Test theme changes against the origin on the host.** Through Cloudflare a cache hit
  and dead code are indistinguishable.
- **Do not reason about minified bundles.** Run `deploy/theme-contract-check.mjs`: it
  pulls the schema out of the installed theme and reports the exact rejected field path.
- **A client's strict schema is part of the server's contract even though the server
  cannot see it.** Four rounds were spent reasoning about minified code and three of them
  produced confident wrong answers.
- **Deleting a node does not tell the host to stop reporting.** Pair it with stopping the
  agent, or the panel logs a permanent 401 stream that looks like an auth problem.
