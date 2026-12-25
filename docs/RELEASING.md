# Releasing

## Cut a release

**v1.8.31 (2026-12-25, 10:38 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.31)
from `84ab4e5`, ten assets with the standard `komari-agent-<os>-<arch>` names plus `SHA256SUMS.txt` and
the SPDX SBOM, `prerelease: true` and `make_latest: false`, so GitHub Latest and the `latest`/`1.8` image
tags did not move (`sha256:119f7aab...`). Release run **10/10** including `verify the release deploys`
on **amd64 and arm64**; image publication 2/2, panel index
`sha256:ffcb090ee4e79a65ab04d92d7910b71aa38fb20f970aa229ae33835c3dcbe4f8`.

The gate passed on the first attempt again, and the allowlists were extended in the release commit
itself (`84ab4e5` adds v1.8.31 to the five lists in `release.yml` and the four in `docker.yml`, moves
`manual-agent-release-contract.py` to `range(2, 32)` with its negative case at v1.8.32, and
`docker-workflow-check.py` to `range(1, 32)`), with both contract scripts and a YAML parse run before the
push. Main's ci was green on that commit before the tag was created.

Cut over the same day; the [panel record](./DEPLOY-OC424.md#v1831-cutover-2026-12-25-utc) shows
`panel-upgrade-check.sh` **9 passed, 0 failed, 0 skipped**, zero restarts and zero ERROR lines, and it
carries the release's real acceptance: a node whose identity changed after three hours of stability
wrote one event row, advanced `restart_count` to 1 and published `system.restarts` 1.0 at the same
second — and the panel restart ten minutes later changed none of the three.

**v1.8.30 (2026-12-25, 08:15 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.30)
from `56ceb47b`, ten assets with the standard `komari-agent-<os>-<arch>` names plus
`SHA256SUMS.txt` and the SPDX SBOM, `prerelease: true` and `make_latest: false`, so GitHub
Latest did not move and neither did the `latest` and `1.8` image tags (both still
`sha256:119f7aab...`). Release run **10/10** including `verify the release deploys` on **amd64
and arm64**; image publication 2/2, panel index
`sha256:58e0f600631422e72d269dfdd84abac987ee47c196cebb06b33e18b9c9f996e0`.

The gate passed on the first attempt, and the difference from v1.8.25 is worth keeping: the
allowlists were extended **in the release commit itself** (`56ceb47b` adds v1.8.30 to the five
lists in `release.yml` and the four in `docker.yml`, moves `manual-agent-release-contract.py` to
`range(2, 31)` with its negative case at v1.8.31, and `docker-workflow-check.py` to
`range(1, 31)`), both contract scripts were run locally before the push, main's ci was green on
that commit *before* the tag was created, and `require green ci on the release commit` therefore
found its run instead of reporting "no ci run found".

**The panel cutover has not happened.** v1.8.29 is still what OC424 runs, and the three changes
in this release are exactly the ones a cutover should be read against: the counter now publishes
`clients.restart_count` (so the first report after the restart rewrites the node's
`system.restarts` from the row rather than from a lost count), `system.uptime_seconds` and
`system.restarts` are moved off the legacy one-day retention on first start, and the event log
stops recording an identity flap as a reboot. The 32 false reboot rows the flap wrote on
2026-12-24 are still in production's `events` table; deleting them is the owner's call.

**v1.8.27 (2026-12-21, 10:56 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.27)
from `2cc1145`, ten assets with the standard `komari-agent-<os>-<arch>` names plus
`SHA256SUMS.txt` and the SPDX SBOM, `prerelease: true` and `make_latest: false` so GitHub Latest
stayed at v1.8.2. Release run **10/10** including `verify the release deploys` on **amd64 and
arm64**; image publication green (2/2), panel index
`sha256:17a8642538f09a5d6e3f295a59289dc6d5ba1ad95c1dfe71515a7dc214874d34`.

The gate passed on the first attempt again, by the rule v1.8.26 established: the allowlists were
extended **in the release commit itself** (`2cc1145` adds v1.8.27 to `release.yml` and
`docker.yml`, moves `manual-agent-release-contract.py` to `range(2, 28)` with its negative case
at v1.8.28, and `docker-workflow-check.py` to `range(1, 28)`), and the tag was only created after
main's ci run for that commit had registered and gone green (9 m 14 s).

Cut over the same day: the [panel record](./DEPLOY-OC424.md#v1827-cutover-2026-12-21-utc) shows
`panel-upgrade-check.sh` **9/9** with zero restarts and zero ERROR lines, and the fleet
followed the same day: **20 of 20 on v1.8.27**, each node's billing-cycle total published on its
first report after the restart (19 `ok`, one `disabled` because that node has no
`--month-rotate`). The routes are in
[DEPLOY-OC424](./DEPLOY-OC424.md#v1827-cutover-2026-12-21-utc); three of them needed a shape the
previous table did not have (a busybox router with no GitHub access, a root-owned agent directory
under a non-root login, and a node whose 30-minute info interval makes its version row lag).


**v1.8.26 (2026-12-21, 08:54 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.26)
from `cf0fe614`, ten assets with the standard `komari-agent-<os>-<arch>` names plus
`SHA256SUMS.txt` and the SPDX SBOM, `prerelease: true` and `make_latest: false` so GitHub Latest
did not move (it is still v1.8.2). Release run 10/10 including `verify the release deploys` on
**amd64 and arm64**; image publication 2/2, panel index
`sha256:579b8928ab801b487b37bc84c34e7c2440bb44ef13a5cfc8bee8e23b35bd3f5f`.

The gate needed no retry this time, and the difference is worth keeping: the allowlists were
extended **in the release commit itself** (`cf0fe614` adds v1.8.26 to `release.yml` and
`docker.yml`, moves `manual-agent-release-contract.py` to `range(2, 27)` with its negative case
at v1.8.27, and `docker-workflow-check.py` to `range(1, 27)`), main's CI went green on that
commit *before* the tag was created, and the tag therefore passed both
`require green ci on the release commit` and the publication gate on the first attempt. The two
v1.8.25 lessons — tag only a commit whose CI has registered, and expect `gh run rerun` to re-read
the workflow from the tagged commit — did not have to be relearned.

Both ends were deployed the same day: the [panel cutover](./DEPLOY-OC424.md#v1826-cutover-and-agent-rollout-2026-12-21-utc)
passed `panel-upgrade-check.sh` 9/9 with 0 restarts and 0 ERROR lines, and **all twenty
registrations reported v1.8.26 twelve minutes later**. The two routers, the two Windows nodes, the
staged node and the panel host's own unit each needed a different route; all of them, with the
three failures they exposed, are in that record. The Agent change is the cycle-ledger durability
fix, and MegaBox proves it in production: its `net_static.cycles.json` appeared one save tick
after the upgrade with the accumulator reading 187.39 G, continuous with the 186.68 G read before
the restart.

**v1.8.25 (2026-12-20, 15:41 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.25)
from `fa225331`, ten assets with standard `komari-agent-*` filenames plus `SHA256SUMS.txt` and
the SPDX SBOM, `prerelease: true` and `make_latest: false` so GitHub Latest did not move, and
`verify the release deploys` green on **amd64 and arm64** — `deploy-verify.sh` against the
published artifacts, which is the only step that cannot be run before publishing.

Two things went wrong on the way and are worth knowing before the next release:

- **The tag has to be created on a commit whose ci already passed.** The first run failed at
  `require green ci on the release commit` with "no ci run found" because `main` and the tag
  were pushed within seconds of each other; the gate queries by full SHA and the run had not
  registered yet.
- **`gh run rerun` re-reads the workflow from the tagged commit**, not from `main`.** The fix
  for the opt-in gate (below) was invisible to the retried run until the tag itself was moved
  onto the commit that carried it — which is why v1.8.25 was force-moved from `95caf76e` to
  `fa225331`. No release had been created under the old position.

The opt-in gate also refused v1.8.25 at first, exactly as designed: the version lists in
`release.yml` and `docker.yml` are extended by hand, one tag at a time. This release added
v1.8.25 to all of them and moved the two checks that pin the lists:
`deploy/manual-agent-release-contract.py` (`range(2, 25)` → `(2, 26)`, and its negative case
from v1.8.25 to v1.8.26) and `deploy/docker-workflow-check.py` (`OPT_IN_TAGS`
`range(1, 25)` → `(1, 26)`). The panel image `ghcr.io/aone2233/nekomari:v1.8.25` was built by
`workflow_run` after the release completed and cut over the same evening.

**v1.8.24 (2026-12-20, 06:33 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.24)
from `dba90e66`, all eleven release jobs green including `verify the release deploys` on both
architectures, and the image publication green. Prerelease, ten assets with the standard
`komari-agent-<os>-<arch>` names, GitHub Latest stays v1.8.2. Both Docker moving aliases still
resolve to `sha256:aba1e09d…` while this release's own index is `sha256:92903016…` — that
comparison is the check, not an assumption. The panel was cut over the same day; see
[DEPLOY-OC424](./DEPLOY-OC424.md#v1824-panel-cutover-and-partial-agent-rollout-2026-12-20-utc).
The Agent rollout reached **all 20** through the `MAC-WAN` jump host. The last four waited
about two and a half hours for the CERNET IPv4 path to the home side to come back after an
upstream blackhole; none of them was left half-changed while it was out. `DEPLOY-OC424`
records the routes, the two Windows agents that run from a scheduled task rather than a
service, and the two `deploy/upgrade-agent.sh` shell-portability defects the rollout
exposed, which the same pull request fixes.

**v1.8.23 rollout audit (2026-12-19, 03:12 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.23)
from `d686d3ee`, all nine release jobs green and the image publication green in 2 m 13 s.
Panel-only: `git diff v1.8.22 v1.8.23 -- agent/` is empty, so the five Agent assets are a
rebuild of the same source. The assets carry the standard `komari-agent-<os>-<arch>` names
and the release is marked prerelease, so GitHub Latest stays v1.8.2 and neither `latest`
nor `1.8` moved — the index is `sha256:dd85eb2e…` for the tag against `119f7aab…` for both
aliases, which is the check, not an assumption. **Deployed to OC424 the same day**:
[cutover](./DEPLOY-OC424.md#v1823-panel-cutover-2026-12-19-utc) passed 9/9 with zero
restarts and zero ERROR lines. That release needed two extra edits before its tag would
pass the gate — the version allowlists in both workflows and the two contract scripts that
pin them — which is recorded with that cutover, because the failure is otherwise
indistinguishable from a broken release.

**v1.8.22 report trim (2026-12-18, 11:00 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.22)
from `1c0e6a51`, all nine release jobs green and the image publication green.
The assets carry the standard `komari-agent-<os>-<arch>` names, so the tag passed
the Agent publication gate on the first attempt — v1.8.21's first tag was stopped
by that same gate, for the opposite reason. GitHub Latest stays v1.8.2, and
`latest` and `1.8` keep the previous image digest (`119f7aab…`) while the
release's own tag is `fda95e84…`. **The panel was cut over the same day**, 9/9 with
zero restarts and 21/21 nodes reporting, in that order and not the reverse: v1.8.22
shortens both report fingerprints, so the panel has to be storing 16 hex characters before
any node starts sending them — see
[DEPLOY-OC424](./DEPLOY-OC424.md#v1822-panel-cutover-2026-12-18-utc) and
[OPEN-WORK](./OPEN-WORK.md). **The fleet followed the same day: all 21 nodes are on
v1.8.22**, including `Windows-WAN` leaving its v1.8.7 hold and `MAC Server` (MAC-WAN
itself) taking the last slot once its host's sudo password was available — see
[DEPLOY-OC424](./DEPLOY-OC424.md#v1822-agent-rollout-2026-12-18-utc).

**v1.8.20 payload (2026-12-10, 06:19 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.20)
from `df1ce6e7`, 11/11 on both architectures. 42.37 MiB → 36.76 MiB per binary
(no duplicated admin bundle in the archive, `-s -w`), four legacy standalone URLs
retired with a 301, and three Go advisories fixed (GO-2026-6866, GO-2026-6860 on
`x/net`; GO-2026-5932 on `x/crypto`) — those were found by this release's own
`govulncheck` step, which failed the first tag. Deployed to OC424 the same day:
[cutover](./DEPLOY-OC424.md#v1820-panel-cutover-2026-12-10-utc) passed 9/9, and the
container image measured 66.7 MiB → 61.9 MiB.

**v1.8.19 second-factor gates (2026-12-10, 03:10 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.19)
from `f4d242f5`, 11/11 on both architectures. A plugin declaring `allowSystemRPC` could
call `admin:dbExec` without a code, and restoring a backup needed none either; both
grants now require the sensitive-operation factor, and the privileged actions that
wrote no audit line now write one. Deployed to OC424 the same day:
[cutover](./DEPLOY-OC424.md#v1819-panel-cutover-2026-12-10-utc) passed 9/9.

**v1.8.18 plugin tier (2026-12-09, 15:19 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.18)
from `1d1932f6`, release 11/11 on both architectures. Corrects the v1.8.17 tier
decision: plugin management is admin in all six methods, matching the menu entry
that leads to it. Deployed to OC424 the same day: 9/9 with 22/22 Agents reporting.

**v1.8.17 tier boundaries (2026-12-09, 11:44 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.17)
from `42443bd7`, release 11/11 on both architectures. Not a security release:
`getPluginLogs` moved to operator so it matches `getPluginConfiguration` (a plugin
prints the configuration it was given), and `getClientToken` moved to operator
because `admin:addClient` already returns a new node's token to that tier.
`rotateClientToken` stays admin. Deployed to OC424 the same day:
[cutover](./DEPLOY-OC424.md#v1817-panel-cutover-2026-12-09-utc) passed 9/9 with
22/22 Agents reporting.

**v1.8.16 credential disclosures (2026-12-09, 09:52 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.16)
from `c45d9f0e`, release workflow passing 11/11 on both architectures. Security
release: three staff-tier credential disclosures and one resource cap, all enabled
by the `viewer` tier v1.8.14 added — `admin:listClients` and `admin:getClient`
returned Agent tokens, `admin:getSettings` returned `auto_discovery_key`, and
`admin:getPluginConfiguration` returned a plugin's stored values. No exploitation
is known: production held one `admin` account and no viewer or operator, with no
401/403 in the preceding eight hours. Deployed to OC424 the same day:
[cutover](./DEPLOY-OC424.md#v1816-panel-cutover-2026-12-09-utc) passed 9/9 with
22/22 Agents reporting.

**v1.8.15 account-input validation (2026-12-07, 01:19 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.15)
from `d5d951e5` (release ID `471693173`), release workflow passing 11/11 on both
amd64 and arm64. Four defects in the v1.8.14 account paths: creation accepted an
empty, whitespace-only, newline-bearing or 5000-character username and enforced no
password minimum, the rename path counted bytes so a two-character CJK name passed
a "3 characters" rule, and an admin could delete the account they were signed in
as when a second admin existed. No schema change, no Agent upgrade. Deployed to
OC424 the same day: [cutover](./DEPLOY-OC424.md#v1815-panel-cutover-2026-12-07-utc)
passed 9/9 with 21/21 Agents reporting.

**v1.8.14 staff roles (2026-12-06, 10:59 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.14)
from `29f4e2d8a7f1b5c5e0af5cad512d914190c656f0` (release ID `471109945`).
[Release workflow](https://github.com/Aone2233/Nekomari/actions/runs/47640902958) passed 11/11:
`resolve version`, `require green ci on the release commit`, five Agent builds,
`create release`, and `verify the release deploys` on both amd64 and arm64.
Ten assets, standard `komari-agent-*` filenames (the v1.8.2 policy), GitHub
Latest unchanged at `v1.8.2`, and no Docker moving alias advanced.

The release changes accounts, so the upgrade order is what matters: an existing
row carries `role = ''` until the backfill runs and is read as `admin` either way,
so the account that already runs the panel keeps working with or without the
backfill. Verified on the published artifact rather than the source tree — the
downloaded `nekomari-linux-amd64` reports `v1.8.14 (hash: 29f4e2d)` and serves
`/install` with its own `entry-index-CrIT2Xyh.js`. The full cycle was measured on
binaries before tagging: v1.8.13 install → v1.8.14 upgrade (889 ms, `role` column
added, `admin` backfilled, the pre-existing node survived, a viewer could be
created) → rollback to v1.8.13 (starts, logs in, reads nodes).

Not done here, and required before a production switch: the OC424 canary
(`panel-upgrade-check.sh`) and the repository's fresh off-host backup. This record
is publication and artifact acceptance, not a deployment.

**v1.8.13 panel opening diagnostics (2026-11-30, 10:06 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.13)
from `b5cd5f4953e108e19a45ba308b801d3e3d64b202` (release ID `463187276`).
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/46392662471) and
[exact main CI](https://github.com/Aone2233/Nekomari/actions/runs/46394398145) passed 8/8 each;
[release and deployment verification](https://github.com/Aone2233/Nekomari/actions/runs/46395852562)
passed 10/10 and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/46397051008) passed 2/2.
All nine checksums, the eight binary attestations and the Linux amd64/arm64
image-to-download comparisons passed. Neither package's moving aliases changed;
GitHub Latest remained v1.8.2. The panel image index is
`sha256:124ef17a63a5099480e9f1014994124679e4f2b53dec2df7eb52652ba8e9dcc4`.
On December 1 the published amd64 binary passed the loopback-only installed
Chromium fixture: the private 302 and both login APIs exposed the timing, login
and chart navigation worked, and both CSV downloads passed. This is artifact
acceptance, not a production cutover or a demonstrated latency improvement.

**v1.8.12 Agent WebSocket writer (2026-11-29, 11:51 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.12)
from `46b02c6173ab85645bb29edcd4a544ba6a7cee32`.
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/46257235905) and
[exact main CI](https://github.com/Aone2233/Nekomari/actions/runs/46258114707) passed 8/8 each;
[release and deployment verification](https://github.com/Aone2233/Nekomari/actions/runs/46258933787)
passed 10/10 and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/46259396724) passed 2/2.
Nine published checksums and eight release-workflow binary attestations verified.
Both packages' Linux amd64 and arm64 image binaries matched the downloads. Panel index
`sha256:78b5379bb4c70505d3e64ee513f26ff60b92a1c004cd412dfacb6329855e6294`;
Agent index `sha256:da17b1ce61198cb7f593b5908b8370ef0845f614461acebefd66fe8ba96dcfa4`.
GitHub Latest stayed on v1.8.2; neither package's `latest` or `1.8` alias changed.

The Agent now unlocks the WebSocket writer before publishing completion; a
fast sequential caller could previously discard its result as a busy write.
Thirty race-enabled runs of the WebSocket package, the hermetic Agent suite
and the real pinned-transport test passed on the candidate. The downloaded
linux-amd64 Agent then passed the actual-executable DNS/pinned-probe fixture
in three fresh network namespaces and databases. An earlier repetition reused
the same database and hit a duplicate fixture credential before probe startup;
that attempt was not counted. This is artifact acceptance, not fleet rollout.
The fix does not require a panel restart or an upgrade of the v1.8.11 panel.

**v1.8.11 on-demand install version (2026-11-27, 20:01 UTC):** [Opt-in release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.11)
from `cad50142b10611ab4214f000ede0c89edfe65c80`.
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/46057858533) and
[main CI](https://github.com/Aone2233/Nekomari/actions/runs/46058944171) each passed 8/8;
[release and deployment verification](https://github.com/Aone2233/Nekomari/actions/runs/46059939959)
passed 10/10 and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/46060817766)
passed 2/2. Nine checksums and eight binary attestations verified; the amd64
and arm64 panel and Agent binaries in the images matched the downloads. Panel
index: `sha256:8d05fe424fc6076552a1cb60b748f9527d74d2ed2f894c1d3e39126d7be63b6a`.
GitHub Latest remained v1.8.2 and neither package's moving tags changed.

On isolated installations of the downloaded v1.8.10 and v1.8.11 panels,
Chromium counted two vs. one `common:getVersion` calls when opening the signed-in
node list, across both HTTP and WebSocket; neither issued a version GET on entry.
On v1.8.11, opening the install dialog with `/api/version` returning 503 showed
an error and no command. Retry against the actual server produced the release
command. Both CSV downloads, the legal notice retry, keyboard release notes and
ten navigation scenarios passed on the new download. This eliminates an eager
version lookup; it does not establish faster first paint or meet the JS request
budget. No production panel or Agent was changed as part of publication.

**v1.8.10 background admin polling (2026-11-27, 14:58 UTC):** [Release v1.8.10](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.10)
(ID `460742001`) is an opt-in prerelease at `d6b5920b3a555a7771d0efa46fde4d7a51f8b292`.
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/46017271605) and
[merge CI](https://github.com/Aone2233/Nekomari/actions/runs/46018630894) passed 8/8 each,
[release and deployment verification](https://github.com/Aone2233/Nekomari/actions/runs/46019940051) passed 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/46020844439) passed 2/2.
All nine checksums and eight binary attestations verified against the tagged
source and release workflow. The linux/amd64 and linux/arm64 binaries in both
image packages matched the downloads. The panel index is
`sha256:45698099e814a0d48cc3570a950d848794cea5b21e93fe2abd3ed4f72d5d8323`.
GitHub Latest remained v1.8.2 and neither package's moving aliases changed.

The installed v1.8.9 and v1.8.10 amd64 downloads each served their actual
embedded UI on a separate loopback-only synthetic installation. A Chromium
visibility-event test counted requests to `/api/admin/client/list`: both
fetched once on mount; over 11 seconds of simulated hidden state the old/new
counts were 2/0, on returning immediately 0/1, and in the next visible poll
window 1/1. Two visible notifications did not duplicate the new timer. The
v1.8.10 download also passed both CSV exports, legal notice retry, keyboard
release notes, guest sign-in and ten navigation scenarios (five locales, two
widths). This is a background polling improvement, not a claim of faster
first paint. The production rollout in this window was **v1.8.9**, not v1.8.10.

**v1.8.9 deferred admin notices (2026-11-27, 14:09 UTC):** [Release v1.8.9](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.9)
(ID `460681128`) is an opt-in prerelease from `c7037cb90a4e5343f6fa402679e48b0e5d4bb2a3`.
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/46009764465) and
[merge CI](https://github.com/Aone2233/Nekomari/actions/runs/46011255595) passed 8/8 each,
[release and deployment checks](https://github.com/Aone2233/Nekomari/actions/runs/46012530046) 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/46013567293) 2/2.
All nine checksums and eight binary attestations verified against the tag,
source commit and release workflow. Both Linux architectures' panel and Agent
image binaries matched their downloads. The panel index is
`sha256:b56a53c3f1ed6e0f54141c59396112dc70f0832f6ebba91f4fb5edfc827a52fd`.
GitHub Latest remained v1.8.2; neither package's moving aliases changed (Agent `1.8` absent).

Three [cold signed-in visits](./TESTING.md#admin-cold-start) per **downloaded**
version on the same 17-node fixture measured v1.8.8 → v1.8.9: 73 → 69 JS
requests, 361,416 → 338,508 transfer bytes, median first visible node 4,420 →
4,292 ms. The timing ranges overlap; these are not production timings. The
downloaded amd64 panel passed both admin CSV exports, guest sign-in, keyboard
release notes with focus return, and legal notice failure/retry/persistence;
closed notices were not fetched. The same binary with its own extracted assets
passed ten navigation scenarios across five languages and two widths. The
public precache grew to 184 URLs (4,435,970 raw bytes; 1,311,471 individually
gzipped); fewer signed-in requests did not reduce this separate budget.

**v1.8.8 admin sidebar (2026-11-27, 08:32 UTC):** [Release v1.8.8](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.8)
(release ID `460334845`) is an opt-in prerelease from `97b2ce5097c39baff51bfb5fd4ec27aa86d2181c`.
[PR CI](https://github.com/Aone2233/Nekomari/actions/runs/45963439736) and
[merge CI](https://github.com/Aone2233/Nekomari/actions/runs/45964731354) passed 8/8 each,
[release and deployment checks](https://github.com/Aone2233/Nekomari/actions/runs/45965769341) 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45966574701) 2/2.
Nine checksums and eight binary attestations verified. Linux amd64/arm64 panel
and Agent image binaries matched the downloads. The panel index is
`sha256:cd9fb874f22d1dd5d147743cc1049e8bff375dd96fd13a8d0789c04cd1da9ecb`.
GitHub Latest remained v1.8.2; neither moving image alias changed (Agent `1.8` absent).

On the [17-node cold-start fixture](./TESTING.md#admin-cold-start), three fresh
signed-in Chromium visits per **published** build measured v1.8.7 → v1.8.8:
median first row **4,581 → 4,509 ms**, 75 → 73 JS requests, 406,315 → 361,416
JS transfer bytes. The payload reduction is clearer than the small timing change;
this does not meet the under-35 target or measure production signed-in latency.
The downloaded amd64 binary passed the guest sign-in, drawer and both admin CSV
downloads. Its extracted admin files passed all ten navigation scenarios (five
languages at two widths). The release artifact report counted 180,163 and
176,481 gzip bytes for the public and admin entry respectively, and 182 public
precache URLs (4,435,228 raw bytes; 1,310,804 when gzipped individually).

**v1.8.7 signed-in node list (2026-11-27, 03:42 UTC):** [Release v1.8.7](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.7)
is an opt-in prerelease at `2a9940d4808bd69a22a1463b7e17088bec8cdeef`.
[Exact main CI](https://github.com/Aone2233/Nekomari/actions/runs/45934276423) passed 8/8,
[release and published deployment checks](https://github.com/Aone2233/Nekomari/actions/runs/45935130505) 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45935827653) 2/2.
All nine checksums and eight binary attestations verified against the source,
tag and signer workflow. Both Linux architectures' panel and Agent image binaries
matched their downloads. The panel index is
`sha256:62ef4b8970009b5581353bf262f35081cc2826904eb6eeb9195e0de97d59cff9`.
GitHub Latest stayed on v1.8.2, and neither image's moving aliases changed
(Agent `1.8` absent). This was not a production or Agent rollout.

On the [17-node cold-start fixture](./TESTING.md#admin-cold-start), three fresh
Chromium visits per published version measured **5,227 → 4,739 ms** median to
the first visible node on authenticated `/admin/servers` (v1.8.6 → v1.8.7).
Each visit transferred 80 → 75 same-origin JS files and 427,600 → 406,315 JS
bytes. The attested amd64 binary also passed the keyboard drawer, focus return,
both admin CSV downloads and guest sign-in tests. This does not measure a
production account, CDN or device, or meet the under-35-request target.

**v1.8.6 private homepage (2026-11-27, 02:47 UTC):** [Release v1.8.6](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.6)
is an opt-in prerelease from `1e34a48c8cb0f0810754ce11128650863cfc336b`.
[Exact main CI](https://github.com/Aone2233/Nekomari/actions/runs/45929154423) passed 8/8,
[release and published deployment checks](https://github.com/Aone2233/Nekomari/actions/runs/45929942608) 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45930532978) 2/2.
All nine checksums and all eight binary attestations verified against the signer
workflow, tag and SHA. Both Linux architectures' panel and Agent image binaries
matched their downloads. The panel index is
`sha256:e514dbac8636dbc2244e31dcabfb04523b490ac5428c993ad87b857a6afdf6ac`.
GitHub Latest stayed on v1.8.2. Neither image's moving aliases changed (Agent
`1.8` absent). This was a GitHub release, not a production cutover.

The attested amd64 panel passed the installed admin CSV and guest sign-in
regression. In a separate loopback-only private installation with the patched
Emerald theme, three fresh Chromium processes per published version navigated
to `/` with service workers blocked, cache disabled, 4× CPU slowdown and 150 ms
latency (10/5 Mibit/s). Median time to a visible password field was **2,879 →
2,240 ms** (v1.8.5 → v1.8.6). Theme scripts fell from seven to zero, HTTP 401s
from one to zero; both versions still loaded 19 admin scripts. The old `/`
returned 200 and booted the theme; the new `/` returned 302 to `/admin`. This
is a cold fixture, not a public CDN or a signed-in server-list measurement.

**v1.8.5 admin cold start (2026-11-27):** [Release v1.8.5](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.5)
is an opt-in prerelease at `60c2d94a3d2812279db1d657fc0ddb3d63f174a5`.
[Main CI](https://github.com/Aone2233/Nekomari/actions/runs/45922264273) passed 8/8,
[release and published deployment checks](https://github.com/Aone2233/Nekomari/actions/runs/45923210369) 10/10,
and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45923904588) 2/2.
All nine checksums and eight binary attestations verified against that tag,
source and release workflow. Both Linux architectures' panel and Agent image
binaries matched the downloads. The published amd64 panel passed the isolated
default and admin CSV tests (including guest retry and deep-link sign-in) and
execution-history browser test. GitHub Latest remained v1.8.2; neither image's
`latest` or `1.8` alias changed (Agent `1.8` absent). See the [production
check and recovery record](./DEPLOY-OC424.md#v185-panel-cutover-2026-11-27-utc).

**v1.8.4 terminal dialogs (2026-11-26):** [Release v1.8.4](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.4)
is an opt-in prerelease from `7003444`, not GitHub Latest. [Exact CI](https://github.com/Aone2233/Nekomari/actions/runs/45835951954)
passed 8/8, [release and published deployment verification](https://github.com/Aone2233/Nekomari/actions/runs/45837668922)
10/10 and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45838918535) 2/2.
All nine checksums verified, as did the eight binaries' attestations against the
tag, source SHA and signer workflow. Both architectures' panel and Agent image
binaries matched the downloads. The published amd64 panel also passed the
isolated CSV and execution-history browser tests. GitHub Latest stayed on
v1.8.2 and neither image's `latest` or `1.8` alias changed (Agent `1.8` absent).
No Agent update is required. See the [production record](./DEPLOY-OC424.md#v184-panel-cutover-2026-11-26-utc).

**v1.8.3 execution-history panel slice (2026-11-26):** [Release v1.8.3](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.3)
was published as a prerelease from `0f4f84d`, with standard Agent filenames.
[Exact-source CI](https://github.com/Aone2233/Nekomari/actions/runs/45765821546) passed 8/8,
[release and published-artifact verification](https://github.com/Aone2233/Nekomari/actions/runs/45766977017) 10/10,
and [Docker](https://github.com/Aone2233/Nekomari/actions/runs/45767724352) 2/2.
All nine checksums and all eight binaries' attestations verified against the tag,
source SHA and release workflow. Linux amd64 and arm64 panel and Agent image
binaries matched the downloads. GitHub Latest remained v1.8.2, the Docker
`latest` and `1.8` aliases were unchanged (Agent `1.8` absent). Do not promote
this release or change Agent targets as part of the panel cutover. This ships
one v1.9 feature, not the whole milestone.

**v1.8.2 publication evidence (2026-11-24):** [Release ID 456220909](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.2) was published as a prerelease at `d58ec32`. [Exact CI](https://github.com/Aone2233/Nekomari/actions/runs/45307225895), [release verification](https://github.com/Aone2233/Nekomari/actions/runs/45308351923) and [image publication](https://github.com/Aone2233/Nekomari/actions/runs/45310050142) passed; the checksums and attestations of all eight binaries were verified. After acceptance of all 16 Agents, GitHub Latest was moved from v1.7.29 to v1.8.2; verification completed at 03:42:37 UTC. The release ID, git tag and attachment IDs/digests were unchanged. All five Agent installer URLs under `releases/latest/download/` selected the v1.8.2 files. Neither image’s `latest` or `1.8` alias changed (the Agent `1.8` alias remained absent).

**v1.8.2 staged publication policy (not a rollout record):** Publish the plain
version tag as a GitHub *prerelease*, not Latest, with standard Agent filenames.
Merely withholding Latest from a stable release is insufficient: stable Agents
search the release list. Drafts and prereleases are skipped by both ordinary
and panel-targeted stable selection. Keep both Docker moving aliases unchanged.

Require green CI on the tagged commit (including the WebSocket fix), published
amd64/arm64 verification, provenance, checksums and both Docker image checks.
Before production, retain and restore-test a fresh off-host backup. Upgrade
the panel by digest, then install the verified Agent explicitly on a canary;
check the service executable, reported version and fresh samples before
continuing in batches. Retain per-node rollback binaries. Stop on failure.
Only after fleet acceptance, promote **the same release ID** (no retag, no
asset replacement) to stable and GitHub Latest. Verify the Latest API and
installer asset URLs; never move Docker `latest` or `1.8` for this release.

**v1.8.1 release (2026-11-16):** The [formal release](https://github.com/Aone2233/Nekomari/releases/tag/v1.8.1)
was published from merge commit `787a4cd19e3750ad4fcd6c25aa273b303c415b7a`.
Exact-commit CI [43790273368](https://github.com/Aone2233/Nekomari/actions/runs/43790273368)
passed 8/8, release [43791367420](https://github.com/Aone2233/Nekomari/actions/runs/43791367420)
10/10, and Docker [43792078669](https://github.com/Aone2233/Nekomari/actions/runs/43792078669)
2/2. The nine published checksums, including the SBOM, passed; all eight
binary attestations verified against the release workflow, tag and commit.
An independent local test using the published amd64 artifacts passed 23/23;
the optional authenticated existing-panel smoke was not run. Extracted amd64
panel and Agent image binaries matched their published release assets.

Version-specific multi-architecture image indexes are panel
`sha256:b1ff8aa19d8d1e1572cda509670c5d3c74ac0861266cbc12481b2b582ada196d`
and Agent `sha256:b0dbfeb386493f4f0456789726dd0388429d20c3710cd29ab368993f9512f1aa`.
Agent binaries remain `manual-komari-agent-*`; GitHub Latest remains v1.7.29
and Docker moving tags were not advanced. Upgrade the panel before any Agent.
The owner excepted confirmed third-party theme defects, not candidate
regressions or unverified interactions; see [`COMPATIBILITY-V1.8.md`](./COMPATIBILITY-V1.8.md).
Publication alone is not production deployment or an Agent rollout.

**v1.7.30 staged policy:** Agent binaries are published as
`manual-komari-agent-<os>-<arch>` and are not matched by the existing Agent's
automatic or panel-requested updater. GitHub's `latest` release and the Agent
image's `latest`/major.minor aliases stay on their previous values. The explicit
`v1.7.30` panel and Agent image tags remain available. Install a manual Agent
only after checking its checksum, node-specific service/capabilities and a
retained rollback binary. The standard installer and panel-targeted update do
not resolve these manual assets. The release workflow intentionally refuses to
reuse this policy for another tag without review. A valid pinned task also
precludes a blind downgrade to an older panel; see
[`PING-FAMILY-ROLLBACK-DRAFT.md`](./PING-FAMILY-ROLLBACK-DRAFT.md).

**Latest delivery: v1.7.27 (2026-11-04).** Immutable `24faa9d`, pull-request
CI41773313554 and exact merge CI41774384405 8/8, release41775304251 10/10,
and Docker41775869827 2/2. The node chart page gets an Export CSV button
downloading the loaded window as a wide CSV (time + one column per metric
series, tags preserved, raw values, BOM + CRLF) in five locales; cell
quoting is shared with the log export via `frontend/src/utils/csv.ts`.
Published arm64 asset/checksums and the extracted image binary verify
natively on OC424; the image is pinned by the index digest
`sha256:b706f097e7941cb611dc9673f7fb39b55a1335aad971ea094fe8f077254bbad0`.
OC424 upgrade9/9, public entry points through Cloudflare and 13
byte-identical client rows pass; fresh encrypted pre/post archives exist
with matching MAC-WAN copies and two passing isolated restore drills (pre
boots v1.7.26, post boots v1.7.27). Owner on-page acceptance of the export
remains open. Stable publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Latest delivery: v1.7.26 (2026-11-04).** Immutable `60b4524`, pull-request
CI41756421918 and exact merge CI41757342465 8/8, release41758329063 10/10,
and Docker41759156088 2/2. Published arm64 asset/checksums and the extracted
image binary verify natively on OC424; the image is pinned by the index
digest `sha256:7a666e3e…65d6a`. `system.restarts` records a conservative,
per-node cumulative restart count from large uptime regressions, and the
uptime history page shows it in five locales. OC424 upgrade9/9, public entry
points through Cloudflare and 13 byte-identical client rows pass; fresh
encrypted pre/post archives exist with matching MAC-WAN copies and two
passing isolated restore drills (pre boots v1.7.25, post boots v1.7.26).
Stable publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Latest delivery: v1.7.25 (2026-11-03).** Immutable `05e7fe2`, pull-request
CI41657862603 and exact merge CI41659496229 8/8, release41660958531 10/10,
and Docker41662404758 2/2. Published arm64 asset/checksums and the extracted
image binary verify natively on OC424; the image is pinned by the index
digest `sha256:2f6bbfde…245c1`. Saved load-alert rules get a bounded,
rate-limited real test send (`POST /api/admin/notification/load/test`)
behind a fleet-wide 60-second gate that never writes `last_notified`.
OC424 upgrade9/9, public entry points through Cloudflare and 13
byte-identical client rows pass; fresh encrypted pre/post archives exist
with matching MAC-WAN copies and two passing isolated restore drills (pre
boots v1.7.24, post boots v1.7.25). The owner confirmed the v1.7.24
window-coverage figure and acknowledged a real test notification receipt on
2026-11-04. Stable
publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Latest delivery: v1.7.24 (2026-11-03).** Immutable `64b8f57`, pull-request
CI41646180928 and exact merge CI41647810219 8/8, release41649086456 10/10,
and Docker41650325053 2/2. Published arm64 asset/checksums and the extracted
image binary verify natively on OC424; the image is pinned by the index
digest `sha256:597f6314…52e6a3`. Fresh encrypted pre/post recovery with
matching MAC-WAN copies and two isolated restore drills, OC424 upgrade9/9,
public entry points through Cloudflare and 13 byte-identical client rows
pass. Owner-session UI acceptance of the new window-coverage figure remains
unverified. Stable publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Latest delivery: v1.7.18 (2026-10-30).** Immutable `8dbfd8c`, candidate
CI41066053281 and exact merge CI41067514587 8/8, release41068843126 10/10,
and Docker41071110757 2/2. Published checksums/attestations and dual-platform
image identities verify; the released binary's isolated MAC-WAN preview API
and embedded browser checks, fresh pre/post encrypted recovery, OC424
upgrade9/9, public27/27 and 13 fresh reporters pass. Independent-media restore,
the new route's next daily timer, actual alert receipt and owner-session UI
remain unverified. Stable publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Prior delivery: v1.7.17 (2026-10-30).** Immutable `0a9fd1d`, exact merge
CI41028016613 8/8, release41028983238 10/10 and Docker41029876841 2/2.
Published binary provenance, isolated maintenance/grace acceptance, encrypted
pre/post recovery and OC424 upgrade/public/reporting checks pass. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for the dated evidence.

**Prior delivery: v1.7.16 (2026-10-30).** Immutable `e7323c8`, exact push
CI41021022614 8/8, release41021806313 10/10 and Docker41022572275 2/2.
Published Linux checksums/attestations and dual-platform image identities
verify; the published binary's scheduled-logging test, fresh MAC-WAN pre/post
encrypted recovery, OC424 upgrade9/9, public27/27 and 13 fresh reporters pass.
Independent-media restore, the new route's next daily timer and owner-session
UI remain unverified. Stable publication may trigger Agent self-updates. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for pinned images and rollback.

**Prior delivery: v1.7.15 (2026-10-30).** Immutable `7c13e50`, exact push
CI41016555952 8/8, release41017359338 10/10 and Docker41018148539 2/2.
Published Linux checksums and tag/source/workflow attestations, dual-platform
OCI identities, six published-binary forecast cases, fresh MAC-WAN pre/post
encrypted recovery, OC424 upgrade9/9, public27/27 and 13 fresh reporters pass.
Independent-media restore and owner-session UI remain unverified. Stable
publication can trigger Agents with self-update enabled; do not treat an empty
Agent source diff as proof that all running processes stay unchanged. See
[`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for exact images and rollback.

**Prior delivery: v1.7.7 (2026-10-28).** Immutable `8e1dafa`, exactCI40642445800
8/8, mergeCI40643111878 8/8, release40643116847 10/10, Docker40643699302
2/2. Linux checksums/attestations, native images, ten actual published-binary
embedded-admin browser scenarios on OVH and fresh MAC-WAN pinned-old/new
encrypted recovery pass. OC424healthy/restart0,upgrade9/9,public23/23,
forecast14rows,14freshreporters; no schema/auth/Agent/dependency or credential
change. Previous pinned-v1.7.6 compose/image is the rollback,
preserving current DBs/health state. Earlier checkpoints below are dated history;
the actual current facts and digests belong to `DEPLOY-OC424.md`.

**v1.7.1 patch delivered (2026-10-27):** immutable3b7e300, exactCI40458344881
7/7, release40459059246 10/10 and Docker40459610734 2/2. OC424 healthy/restart0,
upgrade9/9,public23/23 and actual scoped-key forecast13/13 pass. Fresh encrypted
pre/post archives recover on MAC-WAN using pinned v1.7.0/v1.7.1. No schema/auth,
Agent/protocol/frontend/module dependency change or fleet rollout. Roll back
this patch to pinned v1.7.0 by image while preserving the current DB; do not use
that rule across the earlier v1.7 auth migration. Owner UI remains separate.

**v1.7.0 delivered checkpoint (2026-10-27):** immutable tag/source 8eb711e,
exact CI 40446315166 7/7, release40450095088 10/10 and Docker40450707458 2/2.
OC424 migration/upgrade 9/9 and actual encrypted old/new-image recovery pass.
The maintenance guidance below describes why earlier 1.6 patches were separated;
it is not a statement that v1.7 is still unpublished. After auth migration,
rollback needs old binary **and pre-migration DB**; never use image-only
maintenance rollback instructions. Owner UI remains pending; subsequent Hermes private-key/disposable CLI write
acceptance passes. A no-schema v1.7.1->v1.7.0 patch rollback may use only the
pinned prior image, unlike a downgrade across the earlier auth migration. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md).

Maintenance releases may use `codex/v1.6-maintenance` when main contains an
intentional authentication/schema compatibility change whose production gates
are still open. Its branch and PRs use the maintenance branch's CI workflow;
current main's CI remains main-targeted. Tag the exact tested maintenance
commit, never current main by convenience, and keep release assets/tags immutable.
v1.6.29 is v1.6.28 plus isolated report/queue and source-label backports, not
permission to ship the rest of v1.7. Do not merge the maintenance runtime branch
back into main wholesale: its reviewed runtime fixes are already present there.
See [`V1.7-CUTOVER-READINESS.md`](./V1.7-CUTOVER-READINESS.md).

```bash
git tag v0.1.0
git push origin v0.1.0
```

Pushing a `v*` tag triggers `.github/workflows/release.yml`, which builds every
platform, creates the GitHub Release and attaches the artifacts, `SHA256SUMS.txt`,
`sbom.spdx.json` and a build provenance attestation for each binary (see
[Check the SBOM and the provenance attestation](#3-check-the-sbom-and-the-provenance-attestation)).

> **Wait for CI green on the exact commit before tagging.** The tag starts the
> release pipeline immediately. v0.1.10 was tagged while the `ci` run for that commit
> was failing — the widened suite had just exposed three latent `pkg/jsruntime` bugs —
> so the release shipped ahead of its own green run. Check first:
>
> ```bash
> gh run list --workflow ci.yml --limit 1   # must be `completed success` for your commit
> ```
>
> Only then tag. If CI is red, fix the cause and tag the fix.
>
> **Since 2026-10-13 this is enforced, not just advised.** `release.yml`'s `gate` job
> asks the API for the `ci` conclusion on the resolved commit and fails the run unless
> it is `success`; `build` and `build-agent-darwin` both `needs: [resolve, gate]`. A
> tag on a commit that never ran CI now produces no Release at all. The manual check
> above is still the polite way to find out before you push.

A tag that is not plain `vX.Y.Z` is refused by the `resolve` step — a suffix such as
`-rc1` cannot be compared by the plugin gate, so it would silently disable that check
(see `FORK.md`).

You can also run it manually from the Actions tab (`workflow_dispatch`) by
supplying a tag name.

## Does the fleet move with this release?

**Only when the Agent actually needs an update.** A Panel-only release leaves
the Agents alone, as most releases do. Start with the source diff, then review
Agent dependency/compiler/packaging changes separately before planning rollout:

```bash
git diff --stat <previous-tag>..<tag> -- ':(glob)agent/**/*.go' protocol/
```

This filters Agent Go source and the shared root protocol, not server-only
`pkg/`: the Agent has its own module and does not import root `pkg/rpc`.
Explicit Git glob magic includes `agent/main.go` as well as nested packages.
Review Agent module/dependency, packaging and install changes separately;
not every source change requires deployment, and an empty source diff is not
proof that no Agent dependency/compiler/packaging change exists. In v1.7.0,
Agent/protocol/module bytes are unchanged from v1.6.29, so no fleet rollout is
needed. Deleted Agent workflow/docs or Panel scope changes are not rollout
signals. When actual probe behavior does change, consider an Agent rollout —
v0.1.26 is the example: it makes a probe report the address family it measured,
and the panel half of that change does nothing while the agents still run the
old binary.

Two consequences worth remembering when the fleet does move:

- A node can be running the new binary for several minutes while the panel still
  shows the old version, because `clients.version` is refreshed by the
  **basic-info upload** on the `--info-report-interval` (10 minutes by default).
  Read the running binary's hash, not the panel's version column, when the
  question is whether the upgrade landed.
- A binary-level compile refresh with no source change (v0.1.19) is *not* a
  reason to move the fleet: the agent source was byte-identical, so only the
  version string differed.

## Container images

CI and release builds pin Go 1.27.4 independently of the `go.mod` minimum. This fixes GO-2026-6859 in the standard library.
Update both workflows together when applying compiler security patches. Every
server/agent executable must pass `govulncheck -mode=binary` (tool v1.8.0) before
artifact upload. Local source scanning alone does not verify the compiler used
in distributed binaries. Keep tags immutable; v0.1.19 supersedes the Go 1.26.0-built
v0.1.17 artifacts. v0.1.18 was blocked before publication because `-s` removes
symbol tables, causing conservative module-wide scan findings. Keep `-w` but
omit `-s` so the distributed executable itself remains accurately scannable.

`.github/workflows/docker.yml` builds multi-arch images (`linux/amd64`,
`linux/arm64`) and pushes them to GHCR. Two images, one matrix, same tag scheme and
the same checks:

```
ghcr.io/aone2233/nekomari:<tag>          # the panel
ghcr.io/aone2233/nekomari:latest
ghcr.io/aone2233/nekomari-agent:<tag>    # the agent
ghcr.io/aone2233/nekomari-agent:latest
```

**`<tag>` is published for every build; `latest` is not.** `latest` follows only a
release that passed its own verification. A release whose check fails still gets its
images under the version tag — the version is always pullable, and the tag is the
honest record of what shipped — but `latest` stays on the last release that actually
passed, so nobody pulling `latest` is handed a broken panel. The rule applies to both
images.

**Source identity is the resolved release checkout, not the Docker run's event
SHA.** `workflow_run` executes on the default branch, so its `github.sha` can
name newer, unreleased work even when the checkout and assets are from an older
release. After checking out only the resolved tag, `Verify release source`
compares HEAD with `refs/tags/<tag>^{commit}` (including annotated tags), refuses
missing/mismatched commits before downloading assets, and emits the full commit
used by `org.opencontainers.image.revision` for both images. Keep the supplied
labels in `Build and push`; metadata-action's event-derived default is not source
proof. The offline contract executes the real step in a disposable Git repo,
including a distinct default-branch/event SHA and negative mismatch/ref cases.

This closes the source-label gap observed in v1.6.28: that immutable image still
names `fc84915` in its OCI label, while its packaged/attested executable is
`502a269`. Do not republish it to repair metadata. Its release attestation,
extracted executable checksum and `/api/version` remain the source evidence.
The workflow fix does not authenticate a rewritten tag or replaced release asset
by itself, nor change tag selection/`latest` policy. Continue verifying release
checksums/provenance and record actual image labels/digests for each release.
v1.6.29 Docker40431987946 passes2/2, and anonymous registry inspection verifies
both images on amd64/arm64 label the exact tested release commit510f7d3 rather
than event6b8f340. OCI version is semver `1.6.29` (without the tag's `v`). OC424's
native arm64 packaged/live binary matches the release checksum/attestation.
See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md) for immutable digests and acceptance;
offline fixtures alone are not a completed registry publication.

**A cancelled release run is the one case that publishes nothing at all** — no
version tag, no `latest`: `docker.yml`'s job is skipped outright by its job-level
`if`, which is deliberate and predates this rule. A cancelled run was never published,
so there is nothing to package; the "publish the version tag anyway" behaviour above
is about runs that *completed* and failed. Do not read the truth table as "a cancelled
release still gets its images".

The one thing to know when reading the implementation: **only the automatic path has
a conclusion to read.** A release created by `release.yml` reaches `docker.yml`
through `workflow_run` (GitHub suppresses `release: published` for events raised by
`GITHUB_TOKEN`), and there the gate is `github.event.workflow_run.conclusion ==
'success'` — anything else, `failure` included, keeps `latest` back.

**A manually dispatched release is a different shape, and it used to build no image
at all.** `workflow_run` carries the *branch* in `head_branch` when the run was
dispatched (it carries the tag only for a tag push), and the tag-resolution step
rejected anything that did not start with `v` — so a `workflow_dispatch` release
published a Release and no image, which is the opposite of what this file said. The
step now falls back to the newest Release when `head_branch` is not tag-shaped. That
case is in `deploy/docker-workflow-check.py`'s truth table, and the table's
`head_branch` was previously always a tag, which is why it stayed green.

A **hand-published release** (created in the GitHub UI, not by `release.yml`) reaches
`docker.yml` through `release: published` and has no conclusion to read, so it
publishes `latest` as it always did; if you publish by hand, you are the verification
step. Both are spelled out at the tag-resolution step in `docker.yml`.

It exists because of v1.6.6: its release verification failed (13 passed, 2 failed —
the agent's WebSocket handshake was refused with `403 Forbidden`) **and the image had
already moved `latest` anyway.** The v1.6.6 image is deliberately kept rather than
deleted: removing a published image version is not reversible, and its release page
carries a note pointing at the release that replaced it.

The agent image exists because the panel's install dialog offers a Docker option.
It used to point at `ghcr.io/komari-monitor/komari-agent:latest` — upstream's image,
from another project, without the flags this fork added, and depending on
`--auto-discovery` for the node's identity. Both images are built from the release
assets rather than recompiled here, so the binary in the image is the binary on the
release page — including the embedded default theme, which the release workflow
rebuilt from source before `go build` (see “The embedded default theme” below).
The images need no step of their own for it.

A container cannot update itself: the agent's self-updater replaces its own binary,
while a container is updated by replacing its image. The dialog therefore passes
`--disable-auto-update`, and re-running the command it prints — which starts with
`docker rm -f komari-agent` and uses `--pull always` — is the update path. The
agent's `/data` volume holds `net_static.json` (the traffic ledger for
`--month-rotate`) and `auto-discovery.json`, so recreating the container does not
reset the traffic window or lose the node's identity.

```bash
docker run -d --name nekomari   -p 25774:25774   -v nekomari-data:/app/data   ghcr.io/aone2233/nekomari:latest
```

It runs on `release: published`, or manually via `workflow_dispatch` with a tag.
It consumes the binaries from the GitHub Release rather than rebuilding them, so
the binary inside the image is the same one you download from the release page —
and the CGO cross-compile problem does not come back.

### Checking that the image is publicly pullable

GHCR answers the *first* unauthenticated manifest request with `401` **whether or
not the package is public** -- you have to fetch an anonymous token first. A bare
`curl .../manifests/latest` therefore tells you nothing, which is an easy way to
misread a public image as private.

Do it in two steps instead:

```bash
TOKEN=$(curl -s "https://ghcr.io/token?scope=repository:<owner>/nekomari:pull&service=ghcr.io" | jq -r .token)
curl -s -o /dev/null -w '%{http_code}
'   -H "Authorization: Bearer $TOKEN"   -H "Accept: application/vnd.oci.image.index.v1+json"   "https://ghcr.io/v2/<owner>/nekomari/manifests/latest"
```

`200` means anyone can `docker pull` it. The docker workflow runs this check at
the end of every build, so a package that ends up private is reported rather
than discovered by a user.

## What gets built

| Artifact | Contents |
|---|---|
| `nekomari-<os>-<arch>` | Server + web panel. The default theme is embedded — the panel's own front end, assembled as described below — so it is a single self-contained binary. |
| `komari-agent-<os>-<arch>[.exe]` | The monitoring agent. |
| `SHA256SUMS.txt` | Checksums for the above. |

Platforms: `linux/amd64`, `linux/arm64`, `windows/amd64`.

### The embedded default theme

`web/public/defaultTheme/dist.tar.zst` is what `//go:embed` puts inside the binary, and it is
**assembled from this repository** by `script/embed-theme.mjs`: the panel's own front-end build
(`frontend/dist`), the admin interface copied to `admin/`, the remaining standalone pages, and
`frontend/komari-theme.json` as the manifest. Until 2026-10-01 it was a separate theme repository's
build output instead, which is how `/install` came to serve a theme's unknown-route page while
`/admin` served the panel.

Two things about it look redundant and are not:

- **CI and the release workflow rebuild it before `go build`** (`ci.yml`, `release.yml`), and so does
  `build.sh`, so a shipped binary is always assembled from the sources in the tag. That is the point
  of the rebuild: the archive is a build output, and a stale copy would ship a stale front end.
- **The archive is still committed** even though CI regenerates it. `//go:embed` requires both
  `defaultTheme/dist.tar.zst` and `defaultTheme/komari-theme.json` to exist at build time, and
  producing `frontend/dist` needs a Node toolchain — without the committed copy a plain Go
  environment could not run `go build`, `go test` or `go vet` at all. `web/public/.gitignore` ignores
  `defaultTheme/*` and excepts exactly those two files.

When the front end changes, rebuild both and commit the regenerated archive with the change:

```bash
cd frontend && npm install && npm run build && cd ..
node script/embed-theme.mjs      # build.sh does these two in order
```

`docs/THIRD-PARTY-LICENSES.md` records what the archive contains and whose licence that requires.
`deploy/deploy-verify.sh` verifies the served result after installing: `/install` must be the panel's
own document (its title **and** its `/assets/entry-*` naming — a theme build of the previous kind
uses Vite's default `assets/index-<hash>.js`), `/database-recovery` must still answer `307` to `/` on
the normal listener, and `/admin` must still be the panel's admin interface.

## Two things to be careful about

### 1. The agent asset name is a compatibility contract

The agent's self-updater looks for a specific filename:

```go
// agent/update/update.go
func expectedAssetName(goos, goarch string) string {
	name := fmt.Sprintf("komari-agent-%s-%s", goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}
```

So the agent asset **keeps the `komari-agent-` prefix** even though the project
is called Nekomari. Renaming it without also changing `expectedAssetName` would
silently break auto-update: the agent would report "no suitable asset found" and
stay on its current version forever.

### 2. Why the builds are native rather than cross-compiled

The server links `mattn/go-sqlite3` through CGO, so:

```bash
GOOS=linux CGO_ENABLED=0 go build   # fails
```

```
internal/sqlitetune/connector.go:109:21: conn.Exec undefined
    (type *sqlite3.SQLiteConn has no field or method Exec)
```

Upstream solved this with a bundled `zig cc` cross-compiler. This fork instead
builds on a runner of each target OS (`ubuntu-latest`, `windows-latest`), so
every command is the same one a contributor would run locally. The one
exception is `linux/arm64`, which cross-compiles on an amd64 runner using
`gcc-aarch64-linux-gnu`.

## Verifying a release

There are two levels, and the second is the one that matters most.

### 1. Reproduce the build locally

Both workflow build commands can be reproduced without CI:

```bash
# server (add GOOS/GOARCH for a non-native target)
go build -trimpath \
  -ldflags="-w -X github.com/Aone2233/nekomari/utils.CurrentVersion=v0.1.2 -X github.com/Aone2233/nekomari/utils.VersionHash=$(git rev-parse --short HEAD)" \
  -o nekomari-$(go env GOOS)-$(go env GOARCH) .

# agent
(cd agent && go build -trimpath \
  -ldflags="-w -X github.com/Aone2233/nekomari/agent/update.CurrentVersion=v0.1.2" \
  -o komari-agent-$(go env GOOS)-$(go env GOARCH) .)
```

Check that the version actually landed in the binary — a wrong package path in
`-X` fails silently:

```bash
./nekomari-<os>-<arch> --help | head -1     # expect "Nekomari Monitor v0.1.2"
```

### 2. Deploy the published artifacts

`deploy/deploy-verify.sh` treats the Release as a user would: it downloads the
assets, verifies them against `SHA256SUMS.txt`, starts the server on its own port
with its own data directory, completes the first-run install through the API,
confirms the panel's own routes serve the panel's own documents rather than a
theme's (`/install`, `/database-recovery`, `/admin`), connects an agent, and
confirms the node reports. It cleans up after itself.

```bash
bash deploy/deploy-verify.sh                 # latest release, throwaway temp dir
bash deploy/deploy-verify.sh /tmp/dv 25799 v0.1.2   # explicit dir/port/tag
NEKOMARI_MANUAL_AGENT_ASSET=1 bash deploy/deploy-verify.sh "" 25799 v1.8.1  # after publication
```

The manual-asset flag is required for v1.8.1: it checks the published
`manual-komari-agent-*` filename and checksum. Without the explicit version,
the script selects GitHub Latest, which this release intentionally does not
move. The release workflow uses the same flag for its native amd64 and arm64
published-artifact checks; running these checks against v1.8.1 is possible
only after its artifacts exist.

This runs automatically in CI as the `verify` job, after `release`. It exists
because `build` only proves the code compiles and `release` only proves the assets
upload — neither would have caught the v0.1.2 container bug, where the image's
binary did not match its base image's libc so every `docker run` failed instantly
while all three pipelines were green.

Because it uses its own port and data directory, it is safe to run on a host that
is already serving a panel.

### 3. Check the SBOM and the provenance attestation

Two supply-chain artefacts are attached to every release (they were added in the
batch that introduced this section, so **the first tag after that change is the
first release that carries them**):

| Asset | What it is |
|---|---|
| `sbom.spdx.json` | An SPDX 2.3 JSON SBOM of the files in `dist`, produced by [syft](https://github.com/anchore/syft) through `anchore/sbom-action`. |
| (attestation) | A GitHub **build provenance** attestation per attached binary, signed through Sigstore using the release workflow's OIDC identity. Not a file in the Release listing — it lives in the repository's attestation store and is looked up by the artefact's digest. |

The SBOM is generated **before** `SHA256SUMS.txt` is computed, so the checksum
manifest covers it too — `sha256sum -c` validates every file the release
offers, not just the binaries.

The SBOM and `SHA256SUMS.txt` are deliberately *not* attestation subjects:
provenance is a statement about what the workflow **built**, and naming
generated files as subjects muddies that claim. The binaries
(`nekomari-*` and `komari-agent-*`) are the subjects.

Verify a downloaded binary against the workflow run that produced it:

```bash
gh attestation verify ./nekomari-linux-amd64 -R Aone2233/Nekomari
gh attestation verify ./komari-agent-linux-amd64 -R Aone2233/Nekomari
```

That needs a `gh` new enough to have `attestation` support (2.49+), and it proves
the bytes you hold came from `release.yml` on this repository — not from a
rebuilt or modified file. Inspect the SBOM with `grype sbom:./sbom.spdx.json` (or
`syft` / `jq`) if you want the package list.

Two things this cannot do, on purpose:

- **A pull request cannot prove it works.** The attestation only exists once the
  release workflow has run, so the first verification is the first tagged
  release. What the workflow does guarantee is ordering: the attestation step
  runs **before** `softprops/action-gh-release`, so a broken attestation fails
  the job instead of quietly shipping a release without one.
- **This file does not tell you the provenance is good** — only where it comes
  from. `gh attestation verify` checks the bundle's signature and the workflow
  identity; whether that workflow is the one you trust is the question it answers,
  not a judgement it makes.

The action versions are pinned as major tags (`anchore/sbom-action@v0`,
`actions/attest-build-provenance@v4`). `deploy/check-action-inputs.py` checks
every `with:` input against the action's own `action.yml` at the pinned tag in
CI, which is how an input rename here fails on the pull request instead of at
release time; `deploy/check-action-versions.py` prints when a newer major exists.

## A note on which workflow files exist

The upstream repository shipped ten workflows tied to its multi-repo layout and
a module path this fork no longer uses. They were removed rather than left to
fail. What remains:

- `ci.yml` — build + hermetic tests on push and pull request
- `release.yml` — the release pipeline, then the deploy verification above
- `docker.yml` — multi-arch container images to GHCR, chained off `release`

`docs/TESTING.md` explains which tests are hermetic and which need a privileged
or IPv6-capable host. `docs/DEPLOY-OC424.md` documents the reference deployment,
and `docs/RETIRE-CF-PROBE.md` the monitoring stack this fork replaced.
