# Encrypted off-host backups (v1.7.0)

**2026-10-28 supersession:** OVH is relinquished and the OVH schedule/receiver
described below is no longer a trusted current backup path. Earlier plaintext
archives contained panel secrets. See [`OVH-RETIREMENT-2026-10-28.md`](./OVH-RETIREMENT-2026-10-28.md)
for containment and [`MAC-WAN-BACKUP.md`](./MAC-WAN-BACKUP.md) for the new
receiver, initial 13-node recovery and still-pending scheduled trigger.

`deploy/encrypted_backup.py` ships in v1.7.0. OC424 has only public recipients,
OVH stores ciphertext, and MAC-WAN holds the online age identity/recovery runner.
**The nightly production schedule is now encrypted:** enabled persistent OVH
systemd timer at 03:30 UTC,14ciphertext pairs, old plaintext cron row removed.
The installed service succeeds, and its actual v1.7 backup passes isolated
MAC-WAN recovery; fresh pre-cutover old-image recovery also passes. The owner
reports downloading an offline identity copy and authorizes the switch; this
is not independently exercised offline-media recovery. All old plaintext/manual
and local rollback assets remain. See [`DEPLOY-OC424.md`](./DEPLOY-OC424.md)
and [`MAC-WAN-RECOVERY.md`](./MAC-WAN-RECOVERY.md) for exact evidence.

The original opt-in source batch PR84/f567128 and exact5899614 CI 7/7 are retained
source history, not claims that that earlier batch changed live operations.

## Contract and dependencies

`deploy/encrypted_backup.py` requires Linux, Python 3.10+ and native `age` /
`age-keygen` (tested with age 1.2.1). Python dependencies are standard library
only. `drill` also needs local Docker and a trusted, already-installed,
digest-pinned image containing `/app/nekomari` and `curl`. A local Unix-socket
Docker endpoint is checked **before decryption**; remote/unknown contexts and
SSH/TCP endpoints, including loopback TCP, fail closed.

### UI ZIP handoff failures (local draft, not deployed)

The draft upload flow stages a validated ZIP as `.backup-pending-*.zip` and
publishes `data/backup.zip` only after a clean shutdown. A failed shutdown keeps
the staged name inert; it is intentionally not automatically deleted. The
hard link creating `backup.zip` can succeed before a subsequent directory sync
fails. In that case the error explicitly says publication is uncertain, and an
automatic restart can still apply the ZIP. Do not infer the outcome from the
exit code alone, retry the upload blindly, or start an older binary over it.

For an incident, stop the supervisor and **verify the panel and all writers are
stopped before examining or moving anything**. Preserve the full data directory
and existing encrypted backups separately; inspect logs and the presence,
ownership, inode, size and hashes of `data/backup.zip` and any
`.backup-pending-*.zip` without printing archive contents or credentials.
Retain the panel lock file. Decide whether to proceed with recovery only after
validating the intended archive and testing a separate restore. A pending ZIP
alone is not proof of a consistent main/metric/assets snapshot. Never rename it
to `backup.zip` or remove either name as an automatic cleanup step. If a
published ZIP remains, the next server startup can destructively restore it.
The draft tests cover scratch files, not a crash-proof production runbook; the
deployed v1.7.29 binary has different behavior.

The same local draft revalidates a published `backup.zip` at startup and writes
`data/.restore-in-progress` only after retaining an independent pre-restore
snapshot under `data/backup/`. Once that journal exists, do not replace the
ZIP or remove the journal/snapshot to force startup: the new binary resumes only
the journaled ZIP while the snapshot is readable and matches its recorded
SHA-256. If either archive is missing, changed or invalid, startup remains stopped
for operator inspection. The draft also refuses a symlinked snapshot directory
and any symlink or special source entry instead of creating a misleading raw
snapshot; an operator must first inspect and independently preserve such data.
Preserve these files and the entire data directory;
an older binary does not understand the journal. A successful extraction syncs
files and directories before consuming the ZIP. This still does not prove an
atomic main-DB/metric-DB/filesystem snapshot or fence external writers.

The new format is `nekomari-offhost-v1`: gzip/USTAR inside native age X25519
encryption, with a `*.tar.gz.age` archive and `.sha256` sidecar. It is not the
Panel's UI ZIP format or the old off-host `*.tar.zst` format.

| Location | Allowed material | Not allowed |
|---|---|---|
| Source/Panel host | Public recipients, restricted pull authorization, source data, private snapshot scratch | Restore private identity |
| OVH receiver | Dedicated restricted SSH pull key, ciphertext/checksums | Restore private identity or decrypted archive |
| Approved restore runner | Temporarily unlocked identity, ciphertext, private scratch, trusted image | Restored Panel reaching production networks |
| Independent escrow | Recovery identity and documented custodians/access procedure | Sole readable key on either backup host |

Age authenticates ciphertext during **decryption**; anyone with a public
recipient can encrypt a replacement archive. Checksums detect accidental
damage, not a malicious writer replacing both files. The receiver trusts its
restricted producer and checks successful exit, native-age header, minimum
size and ciphertext byte limit. It cannot prove decryptability without an
identity. A successful receive is not restore, freshness or RPO/RTO evidence.
This encryption tool adds no signatures or persistent receive-order ledger. v1.7.3
adds bounded non-secret health/heartbeat alerts separately; they do not authenticate
archive creation or decrypt contents. See [backup health](./BACKUP-HEALTH.md).

Only 1-16 native X25519 recipients/identities per file are supported. Password,
SSH-key, plugin/hardware identities and interactive prompting are unsupported.
The tool does not generate production recovery keys.

## D12: Implemented custody and remaining recovery scope

The owner chooses MAC-WAN for online identity custody and recovery. Only public
recipients go to OC424; OVH never receives a decryption identity. MAC-WAN's
unencrypted 0600 identity under 0700 is reachable by same-UID Hermes/root/Docker
administrators. File modes do not create an untrusted-agent isolation boundary.
No private identity is exported to Git/chat/the workspace/OC424/OVH.

The owner reports downloading a protected independent offline copy and
explicitly authorizes the switch. Public-recipient comparison and actual
independent-media recovery remain unverified by this task. The current/new
and previous/old encrypted archives both pass actual online MAC-WAN isolated
recovery; this is not RPO/RTO or offline-escrow proof.

Production schedule files are
`deploy/hosts/nekomari-oc424-encrypted-backup.service` and matching `.timer`,
installed on OVH only after the restricted producer/SSH/recipient setup and
actual recovery pass. The root oneshot receiver is locked with `flock`, has a
360s service deadline and existing 300s receiver deadline, read-only system/home
protection, explicit writable backup/lock paths and journal success/failure.
The daily 03:30 UTC timer is persistent; a missed event runs after the host returns.
No general sudo grant or identity is supplied to the old ubuntu cron account.
Only its old backup row is removed; other cron rows and the old script/keys
remain. Enabling these units by itself does not provision their prerequisites.

Retention keeps 14 top-level encrypted pairs. Exact pre/post v1.7 release pairs
also remain under `manual-v1.7.0-20261027`, outside that pruning namespace, and
on MAC-WAN. **No legacy plaintext/manual/local rollback copy is deleted.**
An explicit deletion policy and separately documented independent-media recovery
are still needed. v1.7.3 separately installs ciphertext freshness/heartbeat
alerts and verifies the initial automatic health-timer trigger. Later recurring
checks and the first nightly backup remain to observe. This does not add an
unattended decryption scheduler, periodic restore policy or independently
measured RPO/RTO acceptance.

Adding a new public recipient affects future archives only. Verify a new backup
with the new identity before removing a retired public recipient. Keep old
identities for retained archives: removing a recipient cannot revoke access to
existing ciphertext. Re-encryption/deletion needs a separate verified migration.

## Source: Snapshot and encrypt

These commands are **templates**, not executed production configuration.
Install the script at a controlled path and prepare a dedicated `0700` work
directory owned by the snapshot user. Use encrypted storage or sufficiently
large tmpfs according to the threat model.

**Metric-memory limitation (identified 2026-11-07):** this external producer
reads SQLite directly. It captures committed WAL pages but cannot see reports
still queued inside the running panel or minute/coarse summaries held only in
that process. A successful integrity check or isolated boot therefore does not
prove zero loss of the latest accepted observations. The draft panel-download
snapshot path is separate and is not wired into this producer. A local restore
test found that an earlier draft could prematurely seal an unfinished parent
and lose its pre-snapshot contribution after new writes; the revision keeps
open parents reconstructible from verified durable children and rejects
conflicting ancestors. That local safeguard does not coordinate the databases,
filesystem or separate processes. Until a reviewed coordination protocol is
installed and tested, treat the actual metric RPO as unmeasured; do not use
these backups as proof of a zero-loss rollback boundary.

```bash
python3 /usr/local/lib/nekomari/encrypted_backup.py create \
  --data-dir /opt/nekomari/data \
  --panel-dir /opt/nekomari \
  --compose /opt/nekomari/docker-compose.yml \
  --recipients-file /etc/nekomari/backup.recipients \
  --work-dir /var/lib/nekomari-backup-scratch \
  --output -
```

Use a **fixed** command in the existing restricted SSH forced-command wrapper.
Never evaluate `SSH_ORIGINAL_COMMAND`, accept caller-selected paths or grant
a general Python/sudo shell. Preserve `restrict` and the dedicated pull key.
Source authorization needs read access to DBs/assets, not a restore identity
or access to the receiver. Stdout carries only ciphertext; diagnostics use
stderr without raw child/parser diagnostics or credentials.

- Both SQLite databases are mandatory. The online backup API captures committed
  WAL pages, followed by full `PRAGMA integrity_check` on each snapshot. Source
  transaction data is not rewritten; SQLite readers may update SHM bookkeeping.
- The **captured main DB's** metrics driver/DSN must identify the supplied local
  SQLite file before metrics are read. Non-SQLite, in-memory, absent, corrupt or
  mismatched sources fail. `--database`, `--metrics-database` and `--panel-dir`
  support actual custom paths/relative DSNs; container absolute paths must be
  accessible in the snapshot namespace. No host/container mapping is guessed.
- Selected assets are `favicon.ico`, `font.ttf`, `theme/`, `plugin/`,
  `plugin-data/`, `backup/upgrade-*.zip` (as `upgrade-archives/`) and optional
  compose. WAL/SHM files, arbitrary siblings, logs and upload fragments are not
  archived. DB-resident secrets, filenames and the manifest are encrypted.
- The two DBs are individually consistent, **not one cross-DB/filesystem
  transaction**. Avoid simultaneous theme/plugin/config changes when coordinated
  recovery matters; this tool does not provide global point-in-time replay.
- Temporary plaintext snapshots live only in private source scratch. No plaintext
  tar is written or sent. Exceptions/timeouts/catchable termination clean scratch;
  SIGKILL/power loss may leave orphans. Inspect before reclaiming them. Cleanup
  is not secure erasure, and swap/filesystem snapshots can retain plaintext.

For a local encrypted file use a **new** safe basename, for example
`--output /private/backups/snapshot.tar.gz.age`. Exclusive publication creates
mode-0600 archive/checksum files without overwriting either name.

## Receiver: Publish, then retain

Prepare a dedicated `0700` destination owned by the receiving user. Provision
restricted SSH credentials and host-key pinning separately, not as inline secrets.

```bash
python3 /usr/local/lib/nekomari/encrypted_backup.py receive \
  --output-dir /srv/backups/oc424-encrypted \
  --prefix oc424 --keep 14 --timeout 300 \
  -- ssh -T -o BatchMode=yes -o StrictHostKeyChecking=yes \
     -o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=2 \
     oc424-backup
```

The producer is an argv command, never shell text or unchecked stdin. The tool
locks the destination, stages only ciphertext, waits for successful producer
exit, fsyncs and exclusively publishes the archive/sidecar. Failed, interrupted,
oversized or plaintext producers do not start retention. This receiver command
alone enables no scheduler; the installed production timer is described in the
D12 checkpoint.

When the producer exits unsuccessfully, `receive` logs its exit status or
signal, the number of ciphertext bytes received and the receiver's limit.
It discards the producer's stderr and command arguments from the diagnostic.
A successful receive at or above 90% of the limit writes a warning to stderr
after retention. Its JSON on stdout stays unchanged.

If a transfer stops at the limit, compare `--max-archive-bytes` on both
hosts. The producer can stop the stream before the receiver sees an excess
byte. Check the producer's `--max-expanded-bytes` against both database
snapshots, assets and all retained `upgrade-*.zip` files. Budget space for
one incoming archive in addition to the retained copies.

Retention recognizes only complete
`PREFIX-YYYYMMDDTHHMMSSffffffZ-<12 hex>.tar.gz.age` pairs. It reserves one slot
for the newly received archive before choosing remaining survivors by descending
filename. Clock rollback, a future-dated predecessor or nonce order cannot prune
the newly received copy while reporting success. **All selected survivors**
must pass ciphertext checksum checks before any old pair is deleted. Orphans,
other prefixes and legacy plaintext archives remain untouched. Retention failure
returns nonzero and keeps the newly published archive for inspection.

This is not decryption verification, authenticated freshness, a persistent
receive-order ledger or crash-atomic publication/deletion across multiple files.
Do not delete known-good legacy backups because a receive returns zero.

Defaults: 16 GiB ciphertext, 16 GiB expanded payloads, 10,000 filesystem entries,
2 MiB manifest and 300-second snapshot/receive/verify timeout. Configure
`--max-archive-bytes`, `--max-expanded-bytes` and `--timeout` for the host. Budget
source scratch, ciphertext and restore scratch space. Review scheduler logs and
exit status; the encryption source batch installs no notifications. v1.7.3 adds
a separate opt-in health reporting/notification monitor without changing this
tool. Producer/Docker arguments are trusted operator inputs, not an
untrusted-code sandbox.

## Verify, extract and restore drill

Copy both ciphertext and sidecar to the approved runner. Prepare private `0700`
scratch and a `0600` identity owned by that user. Use local Docker, not a remote
daemon/context; socket proxies remain within the trusted operator boundary.

```bash
python3 deploy/encrypted_backup.py verify \
  --archive /private/incoming/snapshot.tar.gz.age \
  --identity-file /run/secrets/nekomari-restore.agekey \
  --work-dir /private/restore-scratch

python3 deploy/encrypted_backup.py drill \
  --archive /private/incoming/snapshot.tar.gz.age \
  --identity-file /run/secrets/nekomari-restore.agekey \
  --work-dir /private/restore-scratch \
  --panel-image 'ghcr.io/aone2233/nekomari@sha256:<approved-64-hex-digest>' \
  --expected-version v1.7.0 --boot-timeout 90
```

`verify` checks ciphertext SHA-256, age authentication through EOF, bounded
manifest, strict USTAR names/types, every listed hash/size, no unlisted/trailing
content and full integrity of both DBs. No `tar.extract*` is used; traversal,
links/devices/PAX and oversized content fail. Temporary plaintext is removed
before return. Wrong keys/damaged archives cannot publish a restore directory.

`drill` first verifies, then requires an installed account and rewrites **only
scratch** metrics paths/driver, disabling notifications, OAuth and GeoIP. It
boots the already-installed digest/image-ID with `--pull=never`, `--network=none`,
no host ports, read-only rootfs, dropped capabilities, no-new-privileges and
CPU/memory/PID limits. A random named container mounts only scratch, runs as
the invoking UID/GID and answers internal `/api/public` and `/api/version`
checks; the latter must match. Cleanup removes the container and plaintext on
success/failure. A cleanup failure is nonzero and requires inspection.

Plugins remain trusted executable code; Docker and its privileged access are
not proof malicious plugins are safe. The drill does not show fleet reconnection,
authenticated UI correctness, production escrow recovery or monthly RPO/RTO.
Schedule only on the approved runner; record archive/image digest, version,
duration and acknowledgement without secrets.

`extract` accepts the same archive/identity/work arguments with
`--destination /private/recovered-data`, a **new** directory under a private
parent. It never overwrites live data or starts/stops services. Before actual
restore, preserve current data, stop the Panel, review stored paths/compose,
map `upgrade-archives/` where needed and install with correct ownership. Never
blindly execute restored compose. Restoring an old auth DB resurrects its old
credentials/revocations; pair it with the old binary and repeat incident rotation.
See [`API-KEYS.md`](./API-KEYS.md) and
[`CLIENT-TOKEN-ROTATION.md`](./CLIENT-TOKEN-ROTATION.md).

## Bounded evidence (2026-10-27, Asia/Shanghai)

- Local real-age/WAL tests pass **22/22 groups**, with ResourceWarnings treated
  as errors: multi-recipient recovery, snapshot/config binding, corruption,
  traversal/link/PAX/size refusals, no overwrite, locks, interruption cleanup,
  fail-safe exact-prefix retention and local-Docker enforcement.
- A real installed synthetic Panel from existing smoke image
  `sha256:75b210579883a67396eed898d20f06299b05c039f31d7475a4c8087884769808`
  passes producer/receiver retention, DB verification and offline Docker restore.
  Wrong-version restore refuses and cleans up. This image has provisional
  `0.0.1/unknown` metadata and is not current-candidate/release evidence.
- OVH runs the exact checksum-matched scripts and temporary age 1.2.1 executables:
  **22/22 groups** plus the real synthetic restore/wrong-version drill against
  its preinstalled amd64 v1.6.27 image
  `sha256:9116f9cc38d6f41586fd18c1fad4fccf289fbf3fd0c38d14da835b4c43eec685`.
  Only throwaway keys/accounts/DBs are used; no production data is read. Agent
  PID495903/restart0 remains unchanged, no restore containers remain, and the
  owned workspace/tools are removed. This is not remote-native compilation,
  current-candidate platform acceptance or production custody acceptance.
- Exact candidate `5899614` CI40426994745 passes **7/7 jobs**, including
  **22/22** real-age groups in `deploy-scripts` and the real synthetic restore /
  wrong-version cleanup in `panel-smoke`, using its **candidate-built** binary
  and image. The existing smoke build is reused, not rebuilt for this drill.
  PR84 is merged as `f567128`; this is not production escrow-path recovery.

No local broad Go/frontend rebuild, fleet update, 200-node run, production
encryption cutover or legacy-copy deletion occurs in the source batch. Subsequent
MAC-WAN custody, restricted source/namespace review, actual pre/post encrypted
recovery and the nightly schedule cutover now pass. Owner-reported offline
download is not independent-media restore; freshness/periodic drill policy and
explicit legacy deletion remain open. Reverting the
schedule/wrapper does not decrypt new archives or erase old plaintext; keep
the last readable key/copy while reverting.
