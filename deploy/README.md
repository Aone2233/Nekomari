# deploy/

Operational scripts and host configuration for running Nekomari. None of this is
needed to *use* the project — it is the tooling used to deploy, verify and operate
the reference instance, kept in-tree so the steps are reproducible rather than
folklore.

**No credentials belong in this directory.** Tokens and passwords come from the
panel or the environment; see [docs/SECRETS.md](../docs/SECRETS.md) for why, and
for the incident that rule came from.

## Deploy

| Script | What it does |
|---|---|
| `hermes_nodes.py`, `hermes_nodes_test.py` | Version-gated HTTPS node metadata CLI with hidden owner-TTY/exclusive0600 key provisioning, display/edit allowlists, explicit-UUID deletion and no token/install/exec/cookie/redirect/proxy/retry fallback. Installed without credentials on MAC-WAN; three references redirected at cutover, dedicated key/live workflow acceptance still pending;17 offline groups and real synthetic HTTPS/Panel evidence. See [`docs/HERMES-NODE-CLIENT.md`](../docs/HERMES-NODE-CLIENT.md). |
| `encrypted_backup.py` | Opt-in recipient-only age backups: WAL-safe paired SQLite snapshots and selected assets, ciphertext producer/receiver, exclusive publication and fail-safe exact-prefix retention. Verify/extract checks full authentication, bounded paths/hashes and both DBs; a local-only, digest-pinned, network-disabled Docker drill tests recovery. Running the tool alone does not provision keys or a scheduler. The OC424/OVH encrypted schedule is now installed separately; see [`docs/ENCRYPTED-BACKUPS.md`](../docs/ENCRYPTED-BACKUPS.md). |
| `encrypted_backup_test.py`, `encrypted_backup_drill_test.py` | Real-age/WAL regressions and a separate opt-in synthetic Panel -> ciphertext -> offline Docker restore drill. Use throwaway identities/data; no production custody acceptance. CI reuses its existing Panel build. |
| `hosts/oc424-encrypted-backup-stream.sh`, `hosts/ovh-receive-oc424-encrypted-backup.sh` | Exact installed host-specific, zero-argument canary wrappers: fixed recipient-only producer and SSH-pinned OVH receiver. Require separately provisioned restricted SSH/sudo/public recipients; no key material or scheduler is installed by these files. Actual MAC-WAN pre/post restore, encrypted nightly cutover and remaining independent-media recovery are in [`docs/MAC-WAN-RECOVERY.md`](../docs/MAC-WAN-RECOVERY.md). |
| `hosts/nekomari-oc424-encrypted-backup.service`, `hosts/nekomari-oc424-encrypted-backup.timer` | Installed OVH-only encrypted receiver schedule: daily 03:30 UTC/persistent, locked root oneshot, bounded timeout, journal failures and constrained writable paths. Requires the restricted receiver/SSH/recipients first; never enable alongside old plaintext cron. First actual service-run archive passes MAC-WAN v1.7 restore; old backups remain. |
| `encrypted_backup_schedule_test.py` | Small offline unit/timer safety contract; no host changes, credentials, network or backup creation. |
| `agent-footprint.sh` | Measures what the agent costs the host it runs on: resident memory, CPU over a window, the agent's own socket byte counters, disk writes, threads, file descriptors and its effective capabilities. Takes `[unit] [system\|user] [window-seconds]` and works for a user unit with the agent running as another account. Redacts the agent token out of `ExecStart`. Results and the resulting minimum-spec recommendation are in `docs/AGENT-FOOTPRINT.md`. |
| `prune-agent-backups.sh` | Keeps only the newest agent rollback binary per directory and removes older `*.pre-v*`/`*.bak-*` copies (dry run by default, `--apply` deletes). Only matches `komari-agent-*`, so credential backups are never touched. OC424's agent directory went from 231 MB to 39 MB; see `docs/AGENT-FOOTPRINT.md`. |
| `deploy-verify.sh` | Proves a **published release** actually deploys: downloads the assets, checks `SHA256SUMS.txt`, starts the server on its own port and data directory, completes the first-run install via the API, confirms the panel's own routes serve the panel's own documents (`/install` by its title *and* its `/assets/entry-*` naming, `/database-recovery` by its `307` to `/`, `/admin` by its title), connects an agent, confirms the node reports. Cleans up after itself. Runs in CI as the `verify` job. For manual-only Agent releases, set `NEKOMARI_MANUAL_AGENT_ASSET=1` and supply the explicit version. When `KOMARI_BASE_URL` and `KOMARI_API_KEY` are also set it adds one step against *that* panel — the admin API and the theme it serves — and skips it otherwise. |
| `verify-image.sh` | Pulls a published container image and proves the binary inside it actually starts. Listing tags needs `read:packages`, but that is not the question — the question is whether the binary executes on the image's own base, which is what broke in v0.1.1 (glibc binary in a musl base). |
| `verify-settings-persist.sh` | Runs a real upgrade (old image → new image) against a **copy** of production data and diffs the settings. Evidence that an update does not reset anything, rather than an assurance. |
| `test-volume-footgun.sh` | Reproduces the anonymous-volume trap: install without `-v`, recreate the container, watch the settings disappear. |
| `test-persist-warning.sh` | Checks the startup warning fires on an anonymous volume and stays quiet on a named volume and a bind mount. |
| `docker-compose.yml` | The reference container setup: host networking off, bound to `127.0.0.1`, bind-mounted `./data`. It requires `NEKOMARI_VERSION` to name a released tag — the file used to pin `v0.1.14`, about thirty releases behind, and a stale reference file gets copied. |
| `../Dockerfile.agent` | The agent image (`ghcr.io/aone2233/nekomari-agent`), built by `docker.yml` from the release's `komari-agent-linux-*` assets. Its `/data` volume is the agent's working directory — the panel's Docker install command mounts it so a container replacement does not reset the traffic ledger or the node identity. |
| `nginx-nekomari.conf` | Host nginx vhost. WebSocket-safe (agents hold long-lived connections) and forwards `CF-Connecting-IP` so the panel records the real visitor rather than Cloudflare's edge. |
| `install-node-agent.sh` | Installs the agent on a node: refuses to run if one is already active, verifies the download against `SHA256SUMS.txt`, retires older agent units, then writes the service for the init system the host actually runs: a **systemd unit**, or on Alpine/LXC an **OpenRC `/etc/init.d` script under `supervise-daemon`** (`respawn_delay=5`, `respawn_max=0`). OpenRC older than 0.21 has no supervisor and gets `command_background`, which the installer says out loud. Either way it is enabled at boot, started, and the start is verified. Detection is `/run/systemd/system` rather than the presence of `systemctl`, and `NEKOMARI_INIT` / `NEKOMARI_INIT_DIR` override it. Works as root or through passwordless sudo. It accepts `-t <token>` (what the panel hands out) but **moves the token into `<install-dir>/.agent-credentials` (0600) and starts the agent with `--token-file`**, so the node's identity is not in `ExecStart`, `ps` or `systemctl show`. Use `--install-token-file PATH` to place the credential elsewhere; a re-run with no token reuses the file an earlier install wrote. `--dry-run` writes the credential and prints the command without downloading or touching the service. |
| `install-node-agent.test.sh` | Proves the above with the real script: an offline harness confining every write to a temp directory, asserting that each spelling of the token argument (`-t v`, `--token=v`) ends up in a mode-0600 file and never in the unit's `ExecStart`, that a re-run reuses the stored credential, that a missing identity still fails instead of starting a node with none, and, for the OpenRC branch, that the generated `/sbin/openrc-run` script runs the installed binary under `supervise-daemon` with a respawn policy, carries no token, is added to the boot runlevel, and is zapped before it is started (a crashed service is what left Alpine nodes offline). Runs in CI as the `deploy-scripts` job. |
| `install-staged-agent.sh` | Installs an **already copied** binary over the running agent: finds the unit rather than the process name (a `pgrep -f komari-agent` also matches the shell running the script, and a leftover `docker run` of the agent image looks like a host process), verifies the hash, keeps the old binary, preserves owner and mode, restores `cap_net_raw` if the node had it, restarts and confirms. This is how the v0.1.16 fleet upgrade was done — copy the release asset to each node first, which also covers nodes that cannot reach the release assets. |
| `fleet/upgrade-agent.sh` | **The upgrade path for the fleet.** Downloads the release asset **on the node** and installs it by writing `<bin>.new` and renaming it over the old one (`mktemp -d` for the staging directory, `trap` for cleanup), comparing SHA-256 against `SHA256SUMS.txt`. It asks the host where the running agent actually is instead of assuming a layout. |
| `upgrade-agent.sh` | Upgrades one node's agent by hand: takes `VERSION=`, `--version vX.Y.Z` or a positional tag (default: the newest release), and is **idempotent through the agent's own `--version`** (falling back to the published SHA-256 for agents that predate the flag). It stages into a `mktemp -d`, verifies `SHA256SUMS.txt`, **runs the new binary once before replacing anything**, keeps the file capabilities (`setcap cap_net_raw+ep` is lost by a binary replacement, and the loss shows up as ICMP loss rather than as an error), restarts by init system (`systemctl restart`, or `rc-service restart` and `zap` then `start` on OpenRC so a crashed service comes back), then checks that the running process maps the **new** file (inode of `/proc/<pid>/exe`) and prunes `*.bak-*` and `*.pre-v*` down to the newest copy. `--dry-run`, `BIN=` and `RESTART_CMD=` for hosts that do not fit; `fleet/upgrade-agent.sh` is still the fleet path. |
| `upgrade-agent.test.sh` | Offline: a fake `curl` serves a release, `getcap`/`setcap` and `rc-service` record what they were asked to do, and `ps` reports no process so the evidence step is deterministic. Pins the `--version` skip (no download), the SHA-256 fallback and its idempotent case, the dry run (nothing fetched, nothing written), the full upgrade (replace, capability restored, `rc-service restart`, only this run's backup kept), and that a checksum mismatch or a binary that cannot execute is refused **before** the old binary is touched. |
| `upgrade-agent.ps1` | The Windows counterpart of the above. The agent there runs from a **scheduled task**, not a service, and there is no `/proc` to resolve an inode from -- so it reads the binary **and its flags** out of the task (`Get-ScheduledTask`, or `schtasks /query /v` parsed from whichever line carries a `.exe`, because those labels are translated) and never rewrites either. Same steps in the same order: `--version` for idempotence, a staged download checked against the published SHA-256, **the new binary executed once before anything is replaced**, a `.pre-<version>-<ts>` backup, then the task restarted. A running image cannot be overwritten on Windows, so the task is stopped first and **started again if the swap throws** -- a failed upgrade must not leave the node offline. `-TaskName`, `-StagedBinary`/`-StagedSha256`, `-BaseUrl` (including `file://` for a share) and `-DryRun`. Flags are redacted before they are logged, because a node installed before the credential file existed carries `-t <token>` in the task itself. |
| `upgrade-agent.test.ps1` | Offline: a fake `schtasks` prints a task whose path contains a space (the `C:\Program Files\Nekomari-Agent-v1.8.7` shape) and logs every call, so what is asserted is what was asked of Windows. Pins the idempotent skip, the dry run, the full upgrade (space-in-path parse, stop-then-start order, the `.pre-v*` copy being the binary that was replaced), a checksum mismatch and a staged binary of the wrong version both refused **before** the task is touched, a token in the task redacted out of the log, and the task started again when the replacement fails. Runs in CI as part of `build & test (windows-latest)`. |
| `enable-webssh-all.sh` | Re-applies units without `--disable-web-ssh`. That flag also disables remote command execution, so it is opt-in per node. Tokens come from `NEKOMARI_NODE_TOKENS`. |
| `set-month-rotate.sh` | Sets `--month-rotate` to a node's billing day and adopts the previous agent's `net_static.json`. Without it the panel divides a since-boot counter by the plan limit and reports inflated traffic. |

## Check

| Script | What it does |
|---|---|
| `healthcheck.py` | Post-deployment check of the running instance: host services, container, agent unit, databases, API reachability, which nodes are actually reporting, retained history, the ip-info endpoints, private-IP rejection, active theme. |
| `panel-upgrade-check.sh` | The "Verification" row of a rollout in `docs/DEPLOY-OC424.md`, in one command: container health **and restart count** (a container that is "Up" while crash-looping is the v1.6.16 shape), `/api/version` version *and* commit against `EXPECTED_VERSION` / `EXPECTED_HASH`, `/api/public`, the front page, `PRAGMA quick_check` on a **read-only** connection, the pre-upgrade archives in `data/backup` (zero of them means no rollback point), and the ERROR count in the log window (`LOG_WINDOW`, default `5m`). Read-only throughout — no restart, no delete, nothing written; the test below asserts that. Exit `0` all passed, `1` a check failed, `2` misconfigured. A missing `docker` or `sqlite3` is a **SKIP**, not a failure: the checks that can run still run. **Seven checks pass on a healthy host** — container health and restart count, `/api/version` and its commit hash, `/api/public`, `GET /`, `quick_check`, the pre-upgrade archives, and the ERROR count in the log window. The script prints `N passed, M failed, K skipped`; cite that line rather than a remembered total. Documents written before 2026-12 said "9/9", which was never the number of checks this script runs — measured 2026-12-06 by running it against a deliberately broken configuration, which reported `0 passed, 6 failed, 1 skipped` plus the one health check that short-circuits on the first container failure. |
| `panel-cycle-report.sh` | What the panel currently owes the billing-period experiment: `/api/version`, container health and restart count, every node whose period the panel defines, and the `traffic_cycles` shadow rows with the panel's total beside the agent's. **Copies `komari.db` + `-wal` + `-shm` to a temp dir and reads the copy**, because opening the live file with the `sqlite3` CLI while the panel runs unlinked the panel's WAL (it showed as `(deleted)` in `/proc/1/fd`), after which the panel read a stale snapshot and lost a committed write on shutdown; the mechanism and the recovery are in [`docs/DEPLOY-OC424.md`](../docs/DEPLOY-OC424.md#the-lost-update-a-sqlite3-cli-write-while-the-panel-was-running). Read-only: the `cp` is all it touches. |
| `cycle-boundary-check.sh` | The yes/no behind `panel-cycle-report.sh`: `--expect UUID=YYYY-MM-DD` fails when a node's latest shadow period is still the previous window, which is the failure a printed table hides because the row keeps a plausible number and only its window is wrong. Drift is a WARN, not a FAIL — a period's first report only sets the baseline, so the panel is short by up to one sample interval. Also reads `/api/version`, container health and restart count, and the ERROR count; `Cycle total disagrees` is counted **per node**, because three nodes configured mid-period produce ~190 such lines per five minutes and a fleet-wide count hides the node the run is about. Reads the database through a copy of db+wal+shm. Exit `0` every expected period is open, `1` a check failed, `2` misconfigured. Both branches were run against the live panel on 2026-12-23 before and after the expectation flipped; there is no offline harness, and that run is the evidence. |
| `panel-upgrade-check.test.sh` | Proves the above can fail: an offline harness with a local fake panel (real curl, real status codes) and `docker`/`sqlite3` PATH stubs pins the previous tag, a restart loop, an unhealthy or absent container, a corrupt and an unreadable database, a missing rollback archive, ERROR lines over the limit, both missing-tool SKIP branches, both configuration errors — and asserts `DATA_DIR` is byte-for-byte unchanged after a run, plus that docker was only ever asked to `inspect` and read `logs`. |
| `panel-auth-smoke.py` | The half the anonymous checks cannot see: it calls the **admin API with the panel's API key** (`admin:getDatabaseSize` over `POST /api/rpc2`) and then fetches `/` to confirm the panel serves an HTML document that references a theme build, and that the referenced asset loads as a file rather than as another document. No password, no session cookie, no 2FA code — so it neither needs the account's password nor sends a login notification per run. Reads `KOMARI_BASE_URL` and `KOMARI_API_KEY`; missing either prints `SKIP` and exits 0, which is what lets `deploy-verify.sh` call it unconditionally. |
| `panel-auth-smoke.test.sh` | Proves the above can fail, which is the whole point: a stub panel answers the same requests with a JSON-RPC error, a 401, a non-JSON-RPC body, an empty result, a document with no build references, a non-HTML document, a 404 asset and an asset served as HTML, and the exit code plus the named reason are pinned for each — alongside the `SKIP` path and direct assertions on the JSON-shape helpers. Offline and deterministic; nothing leaves 127.0.0.1. |
| `panel-probe.sh` | The always-on version of the check above: every 10 minutes it records the origin TTFB (the only number that implicates the panel, so it has the tight threshold) plus the public TTFB with the `cf-ray` POP and cache status, one line per run. A sample only counts as healthy when curl succeeded, the status is 200 and the body is a valid success envelope — a fast 500 or a refused connection exits nonzero and names the reason instead of looking fast. Installed with `hosts/panel-probe.{service,timer}`. `docs/PERFORMANCE.md` explains how to read it. |
| `panel-probe.test.sh` | Proves `panel-probe.sh` can actually fail: local listeners serve a 200 envelope, a 200 with an HTML or `{"status":"error"}` body, a 500 and a deliberately slow response, and the assertions pin the exit code and the named reason for each, plus a refused connection and a zero `time_starttransfer`. Offline and deterministic; `PROBE_LOG` points at a temp file, so it never touches `/var/log`. |
| `node_status.py` | Which nodes are live. Distinguishes a restored-but-silent node from a reconnected one. |
| `ping-task-stats.py` | Per-node loss and latency for one ping task. Picks the newest series tag shape automatically — the pre-fork agents tagged `{"task_id":"N"}` and this fork's tag `{"protocol":"tcp","task_id":"N"}`, so matching only the old shape returns history that stopped when the old instance was retired and makes every node look dead. |
| `ping-tasks-audit-all.py` | Fleet-wide: which tasks pair a node with a target its address family cannot reach, and which carry references to deleted nodes. |
| `fix-ping-family.py` | Removes those mismatches and stale references. Reads address families from the database, not `/api/nodes`, which does not expose them. `--apply` to write; dry run by default. |
| `ping-store-locate.py` | Where ping results are stored and at what resolution, for when a chart's granularity is mistaken for packet loss. |
| `ping-history-depth.py` | How much ping history is actually retained. |
| `check-node-freshness.py` | Which tasks are producing fresh samples and whether a given node is in any of them. Answers "is this node actually contributing anything" after the address-family filter means an IPv6-only node legitimately reports on some targets and not others. |
| `test-family-skip-live.py` | End-to-end: re-adds an IPv6-only node to an IPv4 task and confirms the panel skips it without configuration help. |
| `unhide-node.py` | Unhides a node once it is genuinely contributing data. Dry run by default, and refuses while nothing is fresh — a hidden node with no data is usually hidden for a reason. |
| `webhook_receiver.py` | A throwaway HTTP endpoint that records every request it receives, used to prove the notifier really dispatched an alert rather than trusting the UI's "sent" state. |
| `traffic_explain.py` | Prints, per node, the counters the panel divides by the limit and the resulting percentage — so a traffic figure can be checked against the provider's dashboard instead of guessed at. |
| `theme-contract-check.mjs` | Runs the **installed theme's own zod schemas** against the live ip-info responses and exits non-zero on any rejection. It pulls the schema block out of whatever theme build is on disk, so the contract is re-derived rather than transcribed. Run it before shipping any change to `web/api/ipinfo`. |
| `inventory-monitoring.sh` | Lists every monitoring agent on a host. Kept because two systems coexisted here and are easy to confuse. |
| `inspect-node-traffic.sh`, `inspect-netstatic.sh` | Per-interface kernel counters and the agent's netstatic coverage. |
| `docker-workflow-check.py` | Pins three promises in `.github/workflows/docker.yml` that a green run cannot show. **(1)** `latest` only moves when the release run that triggered the build verified — v1.6.6's `13 passed / 2 failed` still shipped as `latest` — while the version tag is pushed either way. **(2)** No value a git ref name can carry reaches a `run:` script as text: a tag may contain `;`, `$` and backticks, and `${{ ... }}` is substituted before bash parses it, so event data has to arrive through `env:`. **(3)** The Dockerfile the *matrix* names for the agent image creates the marker in `agent/update/update.go` (`containerMarkerPath`) — `agent/Dockerfile` is not the published image, and without the marker a hand-started probe replaces itself on the next release and exits 42. The truth table is produced by running the workflow's own `Resolve tag` script, so it cannot agree with a bug in the check. Needs PyYAML and bash; no docker and no network. A missing dependency exits 2 instead of skipping, because a check that skips itself looks exactly like one that passed. |

### Why there is no hand-written contract validator

There was one: `validate_contract.py`, a Python mirror of the theme's zod schemas. It was
deleted. It required `classification` to have `type` and `label` and nothing else, because
that is what the server sent — so it validated the implementation against itself and passed
while the real theme rejected the same payload for a missing `classification.source`. The
IP 信息 tab stayed invisible and this script said everything was fine.

A transcription of a contract you cannot see is not a check. `theme-contract-check.mjs`
extracts the schema from the installed bundle and runs it with the theme's own bundled zod,
so it cannot agree with a bug in the server.

## Browser checks

Run with Playwright against a live panel. Each drives the real UI rather than the
API, because that is the only way to see what a user sees.

### Setup

Needs Node 20+ and a Chromium download (~115 MB). From this directory:

```bash
npm install          # installs playwright (declared in deploy/package.json)
npm run setup        # playwright install chromium
```

### Running

All four take the same arguments — panel URL, username, password, and optionally
an output directory for screenshots:

```bash
node ip_panel_check.js    https://your-panel admin 'password' /tmp
node ip_panel_capture.js  https://your-panel admin 'password'
node favicon_ui_check.js  https://your-panel admin 'password' /tmp
node admin_version_check.js https://your-panel admin 'password'
```

The password goes on the command line, so it is visible in `ps` while the script
runs and lands in your shell history. That is acceptable for a throwaway test
account and not for a real one; see [docs/SECRETS.md](../docs/SECRETS.md).

A panel with `private_site` enabled answers anonymous requests with 401, so the
scripts log in through `/api/login` first rather than driving a login form.

| Script | What it does |
|---|---|
| `ip_panel_check.js` | Logs in, opens a node detail, reports which tabs render and every ip-info response the browser saw. |
| `ip_panel_capture.js` | Installs a fetch interceptor before app code runs, so the exact bodies the theme parses are recorded. This is what separates "the server sent something the theme rejects" from "the theme gates the UI elsewhere". |
| `favicon_ui_check.js` | Uploads a favicon through the admin UI and reports whether the icon actually changed. |
| `admin_version_check.js` | Confirms the admin version banner queries this repository, not upstream's. |

Each exits non-zero if its own expectations fail, so they can be wired into a
script; none of them are part of CI, because all four need a running panel and
real credentials.

## Themes

| Script | What it does |
|---|---|
| `upload_theme.py` | Uploads a theme archive through the server's chunked upload API, so its own extract-and-validate path runs rather than files being written into the data volume by hand. |
| `rebrand_theme.py` | Rebrands a third-party theme's user-visible strings for Nekomari, while deliberately leaving the theme *identifier* alone — that string is the theme's contract with the server. |

## Cloudflare

| Script | What it does |
|---|---|
| `cloudflare_dns.py` | Lists, shows or points a hostname at the origin. Reuses the token `cloudflared tunnel login` wrote, so no separate secret is needed. |
| `retire-monitor-dns.py` | Removes the DNS record fronting the retired CF-Server-Monitor worker. Documents why it cannot finish the job: worker-managed records are read-only through the DNS API. |
| `update-cloudflare-ips.sh` | Regenerates the Cloudflare range list that the vhost's `geo` block includes, from Cloudflare's published lists. `--check` compares without writing. `--ufw` additionally brings UFW's 80/443 allowlist in line with the same list — **it only adds**: missing ranges are added, and ranges Cloudflare no longer publishes are printed with the command to remove them rather than deleted, because silently dropping firewall rules is worse than leaving one extra. |

The vhost trusts `CF-Connecting-IP` only when the connection really came from
Cloudflare, and UFW admits 80/443 only from the same ranges. The two are
complementary: the `geo` block stops a forged header, the firewall stops the
direct connection that would carry it. **Keep both halves in step** — v4 and v6
are separate rule sets, and a half-configured pair fails quietly. When only the v4
rules exist, nothing breaks while the origin record is an A record, but the day an
AAAA is added those origin fetches are dropped before nginx and show up as
intermittent 522s with nothing in the origin's logs. `--ufw` exists because that
gap was found in production.

## CI maintenance

Actions pinned to a Node 20 runtime still run, but GitHub forces them onto Node 24
and warns on every job. These four make the upgrade a re-run rather than a
research task, and they check the things that only fail at run time.

| Script | What it does |
|---|---|
| `check-action-versions.py` | Which pinned actions are behind their latest release. Reads the list out of the workflows, so it cannot drift from what is used. |
| `check-action-breaking.py` | Surfaces the breaking-change lines between the pinned version and the latest, before jumping majors. |
| `check-action-inputs.py` | Confirms every `with:` input a workflow passes still exists on the pinned action. A dropped input only fails when the workflow runs — for `release.yml` that means at release time, which is the worst moment to find out. |
| `bump-actions.py` | Rewrites the pins to each action's latest major. Targets come from the actions themselves, because they differ per publisher — `docker/build-push-action` was already past the version `actions/checkout` needed. Dry run by default. |

Watch out for one thing when bumping `setup-go`: `go-version-file` must point at
the **higher** of the two modules' requirements. The root `go.mod` says 1.25.0 and
`agent/go.mod` says 1.26.0, and both are built from the same job. Pointing at the
root installed too old a toolchain and the agent tests failed with
`go.mod requires go >= 1.26.0`. Older versions of the action tolerated the
mismatch; v7 installs exactly what the file asks for, which is correct behaviour
that simply exposed the wrong file being named.

## Retiring the previous stack

See [docs/RETIRE-CF-PROBE.md](../docs/RETIRE-CF-PROBE.md) for the full record.
These are kept because the rollback path matters more than the removal path.

| Script | What it does |
|---|---|
| `retire-cf-probe.sh` | Per host: backs up, disables, removes, and sweeps for residual traces. `--dry-run` supported. |
| `retire-cf-probe-all.sh` | Drives the above across the fleet. |
| `verify-cf-probe-retired.sh` | Confirms cf-probe is gone **and** that the Nekomari agent is still active. |

## Token rotation

| Script | What it does |
|---|---|
| `rotate-all-tokens.py` | Issues a new token for every node through `admin:editClient` and writes a push map to a `0600` file. Tokens never reach stdout. |

Pushing the new tokens to each host depends on where the SSH keys live, so it is
done per-reachability rather than by one script: some hosts are reachable from the
panel host, others only from a workstation, one only over IPv6, and two need a
sudo password. That variation is why the ad-hoc push scripts were removed once
used — keeping them implied a single supported path that does not exist.

## Script authentication, and what 2FA changes

Every script here that talks to the panel logs in through `nekomari_auth.py`, which
handles TOTP. **Enabling 2FA on the account breaks any script that logs in with just
a username and password** — they start returning `401 2FA code is required`. That is
not a bug in the scripts; it is 2FA working.

```bash
export NEKOMARI_PASSWORD='<panel password>'
export NEKOMARI_2FA_SECRET='<base32 secret from enrolment>'
sudo -n env NEKOMARI_PASSWORD="$NEKOMARI_PASSWORD" \
            NEKOMARI_2FA_SECRET="$NEKOMARI_2FA_SECRET" \
            python3 deploy/<script>.py
```

`nekomari_auth.py` implements RFC 6238 directly rather than depending on a TOTP
library, so the scripts stay runnable on a host with nothing installed. If the
variable is missing while 2FA is on, login fails with a message naming the variable
instead of a bare 401.

`enable-2fa.py` enrols the account and prints the secret and `otpauth://` URI; that
secret is the only way back in short of the `disable-2fa` CLI.

### Verifying a deployment with the API key instead

`panel-auth-smoke.py` does not log in at all: it authenticates with the panel's API key
(`Settings -> Sign-on -> API`, grant only `nodes:read`), which needs no password, no session cookie and no 2FA code, and which
does not send a login notification the way `/api/login` does. That is what makes it safe to
run after every upgrade, and from a CI variable.

```bash
export KOMARI_BASE_URL='https://panel.example.com'   # the deployed panel, not 127.0.0.1
export KOMARI_API_KEY='<one-time nodes:read token; provision explicitly>'
python3 deploy/panel-auth-smoke.py                  # exit 0 = passed, 1 = a named check failed
```

It checks two things the anonymous checks cannot: that `admin:getDatabaseSize` answers for a key
holder (judged on the **body**, because `/api/rpc2` is JSON-RPC 2.0 and reports a rejection as
HTTP 200 with an `error` member), and that `GET /` returns an HTML document naming a theme
build under `/assets/` or `/themes/` whose asset really loads. Missing either variable prints
`SKIP` and exits 0, so `deploy-verify.sh` and CI can call it unconditionally;
`deploy/panel-auth-smoke.test.sh` pins both directions.

Scoped keys are not recoverable from SQLite. `nekomari_auth.api_key_header()`
accepts an explicit token or `NEKOMARI_API_KEY` only; the smoke deliberately keeps
its existing `KOMARI_API_KEY` variable. Old global keys migrate to read-only for
30 days, so inventory write/exec/backup consumers before deployment. See
[`API-KEYS.md`](../docs/API-KEYS.md) for the compatibility and paired-DB rollback gate.

## hosts/

Per-host configuration that does not fit the generic installer.

| File | Why it is separate |
|---|---|
| `oc424.service` | The reference panel host. Uses the restored node's own token rather than `--auto-discovery`, so the panel keeps that node's group, tags and history. |
| `macwan.service` | Runs as a **user** unit: that host has no passwordless sudo. Also documents that `PrivateTmp` and `NoNewPrivileges` must stay unset or a file capability stops working. |
| `tender-guard.service` | The NOSLA Tokyo node. Runs as a non-root `komari` user with `AmbientCapabilities=CAP_NET_RAW` (a *file* capability would be defeated by `NoNewPrivileges`/`PrivateTmp`), carries its own node token rather than `--auto-discovery`, and sets `--month-rotate` to its own billing day. |
| `nekomari-agent.openrc` | The OpenRC equivalent for hosts without systemd — first used by JPKD2 (Alpine 3.19, LXC). Takes the endpoint, token and flags from `/etc/conf.d/nekomari-agent` (mode 0600) and supervises with `supervise-daemon`. The generic installer is systemd-only, so this is what to copy on Alpine, and it pairs with `--prefer-ip-version 4` on a host with no IPv6. |
| `pzyc.sh` | Cannot fetch release assets (the CDN resets TLS), so it installs a separately fetched, checksum-verified binary. Takes its token from `NEKOMARI_AGENT_TOKEN`. |
| `macwan-webhook-sink.service` | An artificial notification channel used to prove alerts are really dispatched. |

## experiments/

One-off probes kept because they captured knowledge that was otherwise expensive
to obtain. Not part of any operational path.

| File | What it established |
|---|---|
| `capability-probe.sh` | That `NoNewPrivileges=yes` and `PrivateTmp=yes` each defeat a `setcap cap_net_raw` file capability — with `/proc/<pid>/status` still reporting `CAP_NET_RAW` in `CapEff`. This is why MAC-WAN's ICMP tasks failed while an identical command from a login shell worked. |
| `rawicmp-probe.go` | Minimal raw-ICMP socket probe, used to separate "the capability does not work here" from "the agent does something else". |
