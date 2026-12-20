# Agent footprint, and the smallest server it will run on

Measured 2026-09-24 on the live nine-node fleet with `deploy/agent-footprint.sh`
(a 180-second window per node). This is what the agent costs the machine it runs
on, and what a host has to provide for it — including behind NAT, which is the
case the two residential nodes already prove.

Reproduce with:

```bash
bash deploy/agent-footprint.sh '' system 180     # system unit, agent may run as another user
bash deploy/agent-footprint.sh '' user 180       # a user unit (needs XDG_RUNTIME_DIR=/run/user/<uid>)
```

The script never prints the agent token: the unit's `ExecStart` is redacted before
it is echoed.

## Measured

| Node | OS / arch | host vCPU | host RAM | agent RSS | CPU (% of one core) | agent tx | agent rx | threads |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| 甲骨文 OC424 | Ubuntu 22.04 arm64 | 4 | 24.5 GB | 16.9 MiB | 0.050 | 10.4 KB | 1.2 KB | 11 |
| 华纳云 HN-JP1 | Debian 12 amd64 | 1 | 964 MB | 20.3 MiB | 0.106 | 11.0 KB | 1.3 KB | 7 |
| HK04 | Debian 13 amd64 | 1 | 476 MB | 15.8 MiB | 0.083 | 11.4 KB | 1.4 KB | 7 |
| AkkoCloud SJ | Debian 12 amd64 | 1 | 997 MB | 21.0 MiB | 0.050 | 12.2 KB | 1.7 KB | 7 |
| 并行智算云 PZYC | Ubuntu 22.04 amd64 | 4 | 7.5 GB | 16.0 MiB | 0.050 | 15.4 KB | 2.6 KB | 11 |
| NOSLA 东京 | Debian 13 amd64 | 2 | 4.2 GB | 23.5 MiB | 0.050 | 12.3 KB | 2.1 KB | 9 |
| MegaBox | Debian 13 amd64 | 2 | 2.1 GB | 24.3 MiB | 0.089 | 12.9 KB | 2.1 KB | 8 |
| MAC Server | Ubuntu 24.04 amd64 | 4 | 8.0 GB | 17.8 MiB | 0.178 | n/a¹ | n/a¹ | 11 |
| CloudLeadInno | Debian 12 amd64 | 2 | 2.0 GB | 22.0 MiB | 0.050 | 8.6 KB | n/a¹ | n/a¹ |

Network columns are **bytes per 180 s**. ¹ MAC's agent runs as `macos` under a user
unit with no passwordless sudo, so its `/proc/<pid>/exe` and its socket counters
are unreadable; RSS and CPU still are. CloudLeadInno was reached through the
MAC-WAN hop, which truncated the `rx` figure.

The spread is small and it tracks the work each node was given, not the host:

- **Resident memory 15.8–24.3 MiB**, mean ≈ 20 MiB. The 4-vCPU hosts are not
  higher than the 1-vCPU ones; the two largest are MegaBox (2 vCPU) and NOSLA
  (2 vCPU), and both run five ping tasks.
- **CPU 0.05–0.18 % of a single core.** Even the worst case is under two
  thousandths of one core. Nothing here needs a fast CPU.
- **Outbound 8.6–15.4 KB per 180 s** = 48–86 B/s = **4.1–7.4 MB/day**, so roughly
  **125–220 MB/month** per node. Inbound is 1.2–2.6 KB per 180 s, about a tenth of
  that.
- **Disk writes 0–213 KB per 180 s**, and 0 on three nodes: this is the traffic
  ledger being rewritten, not continuous logging.
- **7–11 threads, 6 file descriptors, exactly 1 TCP socket** — the panel
  WebSocket. The two extra sockets that appear transiently are unlock probes.

### What drives it

Read off the units and the agent's own flags:

| Source | Setting in the field | Effect |
|---|---|---|
| Metrics report | `-i 5` (5 s) | 17 280 reports/day — this is the traffic figure above |
| Basic info | `--info-report-interval 10` (10 min) | 144/day, and it is what refreshes `clients.updated_at` |
| Ping tasks | 3–7 per node, `interval=60` | 3–7 probes/minute; the CPU and the transient sockets |
| Traffic ledger | `--month-rotate <day>` | the occasional disk write |
| Unlock probes | periodic | the transient sockets to streaming endpoints |

`-i 5` is the single biggest lever on traffic. The default is 3 s; every node in
this fleet was set to 5 s. Raising it multiplies the traffic figure down almost
linearly, and costs chart resolution.

## The `lean` default (v1.8.25), and what the floor is

v1.8.25 changes the default `--memory-profile` from `guard` to `lean`: a 32 MiB soft heap
limit plus a 30% GC target. `guard` was a limit without a target, and the target is what
sets a small process's steady state — with Go's default GOGC of 100 the collector keeps a
dead heap the size of the live one, and the Agent's live heap is about 9 MiB.

**Acceptance: the Agent must sit at 80% or less of the pre-v1.8.25 default.** It does, in
every controlled run so far. Measured on the reference host (Debian 13, 4 vCPU, 11 GiB) with
every arm running the same live 5-second report loop against one panel, in the same window
and the same process mix, so the arms differ only in their heap settings:

| Run | `guard`, `GOGC=100` (old default) | `lean` (`GOGC=30`) | ratio | `GOGC=50` | ratio |
|---|---:|---:|---:|---:|---:|
| 4 arms × 360 s, 33 samples | 28,196 KiB | 20,500 KiB | **72.7%** | 22,104 KiB | 78.4% |
| 3 arms × 240 s | 27,460 KiB | 19,344 KiB | **70.4%** | 23,888 KiB | 86.9% |
| 3 arms × 300 s, 28 samples | 24,788 KiB | 18,368 KiB | **74.1%** | 25,400 KiB | 102.5% |

Two things this table is for. First, the ratio is the only number that survives the noise:
absolute RSS moves by 15% between runs on the same host and configuration, so a single-run
figure is a coincidence, not a measurement. Second, `GOGC=50` is the setting someone will
reach for to spend less CPU, and it lands between 78% and 103% of the old default — i.e. it
sometimes misses the 80% line. `lean` stays at 30 because it holds 70–74% across all three.

The CPU column is the noisy one: /proc-tick deltas over 240–360 s came out 0.20% (guard),
0.07% (GOGC=50) and 0.15% (`lean`) of a core, which is the ordering noise produces, not the
collector. Treat the cost as "under a quarter of one percent either way, single-digit
seconds per hour", which is the scale the earlier `small` work already established.

### The lab ratio does not transfer to small nodes

Measured on two production nodes after they were upgraded to v1.8.25, with the same script the
table at the top of this file was made with:

| Node | pre-v1.8.25 (documented, 180 s window) | v1.8.25 (`agent-footprint.sh`, 40 s) | ratio | CPU before → after |
|---|---:|---:|---:|---:|
| MegaBox (2 GB, 2 vCPU) | 24.3 MiB, 0.089% | **20.0 MiB**, 0.275% | 84% | +0.19 points |
| HK04 (476 MB, 1 vCPU) | 15.8 MiB, 0.083% | **15.1 MiB**, 0.050% | ~96% | −0.03 points |

The 70–74% above is what a *large* report buys: that host has many interfaces, mounts and
processes, so its live heap is big enough for the GC target to matter. On a small node the
heap is a small share of RSS — **8.6 of the 19.5 MiB measured by `smaps_rollup` is the
binary's own pages** — so tightening the collector cannot move much, and on the smallest node
it moves nothing measurable. Do not quote 70–74% for the fleet; quote "0–15% on a small node,
25–30% on a host with a large report", and measure the node you care about with this script.

The windows differ (180 s in the original table, 40 s here) and the days differ, which is the
same reason the earlier lab numbers had to be re-stated as ratios. The direction is what the
two nodes agree on.

The CPU column is the answer to "is `lean` worth it on a node this small": one node went up
0.19 points, the other down 0.03, both under a quarter of one percent. At a heap this size the
extra collections are cheaper than the report loop they sit inside, so the trade is not
CPU-for-memory at all — it is memory for nothing, and the default does not need to be
per-node.

### Where the floor is: 8.6 MB of it is the binary

`smaps_rollup` for a running Agent on the reference host, after a forced settle:

```
Rss:            19472 kB
Private_Clean:   8576 kB   <- the executable's own text and rodata pages
Anonymous:      10888 kB   <- Go heap, runtime metadata, goroutine stacks
```

A connected Agent at `lean` and an Agent that never connects at all (endpoint pointing at a
closed port, so no report, no probe, no WebSocket) both sit at **~20 MiB** on that host. So
"40% of the pre-v1.8.25 baseline" — about 9.9 MiB — is below what the *binary alone* maps, with
the heap at zero. It is not a tuning target; it would need a different program: fewer
dependencies, or a language whose runtime is not 10 MB before it does anything.

What is reachable, and what v1.8.25 ships, is the 65–75% band in the table above. The two
paths further down cost something real:

- **No WebSocket compression** removes the flate writer and reader (4.0 of 9.2 MiB of live
  heap). Measured, it does not help: 19,064 KiB median without compression against 17,928 KiB
  with it, because the pooled writer is shared and the reader is transient, while the
  uncompressed frames cost bigger buffers on both ends.
- **`GOGC=off` with a `GOMEMLIMIT` ceiling** measured 44–46 MiB, i.e. worse than doing
  nothing: the heap grows to the limit and Go returns the pages lazily.
- **Huffman-only deflate** (`flate.HuffmanOnly`) is not a cheaper compression either: 61% of
  the payload against 13% at BestSpeed on the same report, because JSON's repetition is what
  LZ finds and Huffman cannot.



So for planning: **~19 MiB resident now** (70–74% of the pre-v1.8.25 default in the table
above), ~24 MiB on builds before v1.8.25, and the earlier
15.8–24.3 MiB spread above still describes the fleet until it is upgraded.

## The smallest server it will run on

| Resource | Measured need | Recommendation |
|---|---|---|
| CPU | < 0.2 % of one core | any 1 vCPU, any architecture (amd64/arm64) |
| RAM | 16–25 MiB resident on builds before v1.8.25, ~19 MiB after | **64 MiB floor**, 128 MiB comfortable — the OS needs the rest |
| Disk | 9.4 MB binary + 27–431 KB ledger + one rollback copy (~9 MB) | **~40 MB**, so 100 MB free is plenty² |
| Network | 4–7 MB/day up, ~0.5 MB/day down | any link; no burst behaviour observed |
| Privileges | none for TCP/HTTP tasks | see below for ICMP |
| Inbound | **nothing** | no public IP, no port forwarding |

² Each upgrade historically kept every previous binary as `<bin>.bak-pre-<version>`
or `<bin>.pre-v<version>`, ~8–9 MB each; on 2026-10-20 OC424's agent directory had
grown to **231 MB** this way. `deploy/prune-agent-backups.sh` keeps the newest copy
per directory and removes the rest (dry run by default, `--apply` to delete); it only
matches `komari-agent-*`, so credential backups are untouched. After pruning OC424 was
39 MB, PZYC/HK04/MegaBox 29 MB, BERO/NOSLA/MAC 19 MB, OVH 9.4 MB.

The ledger now also carries the counter baseline (`last_counters`): one small object
per monitored interface, ~120 bytes on a one-NIC node against a 53 KB ledger. It is
there because a delta without a baseline is not a delta — see the incident below.

## The traffic ledger, and the time it reported 59.5 GB in a minute

`net_static.json` records per-interval deltas of the interface counters. On
2026-09-26 one node reported a single **59,480.5 MB** delta in the minute its agent
started. Its provider's own usage page showed **184 GB for the whole cycle** (26
days, ~7 GB/day), and the interface's lifetime counter read **187 MB**, so the
number was impossible by three orders of magnitude — but it was stored, uploaded,
and summed into the panel's "today", which read ~160 GB instead of ~7 GB.

What made it possible: the previous counter reading lived only in memory. A restart
lost it, the next sample compared a live counter against nothing, and the entire
cumulative value was attributed to one interval. The fix has two halves, and the
second is what makes the first safe to trust:

- the baseline is persisted with the ledger and restored on start, so a restart no
  longer throws it away
- a delta is now checked before it is recorded: it is discarded, once per burst and
  with a log line, when it is larger than a 1 Gbps link could carry in the elapsed
  time, when the baseline is older than the bucket it would be attributed to, or
  when there is no elapsed time at all

The throughput ceiling is an assumed 1 Gbps rather than the interface's real speed,
because `/sys/class/net/<iface>/speed` returns -1 or nothing on many virtual NICs
and the whole point is to have a bound on hosts where the real speed is unavailable.
The headroom (×3) keeps bursty counters from tripping it.

**What is deliberately lost:** a baseline old enough to be rejected means the
interval it covers is not counted at all. That is bounded by the ledger's rewrite
interval, and it is the same tradeoff the ledger already made — up to that interval
of buckets can be lost if the process is killed, which is why `Stop()` still writes
unconditionally.

A 1 vCPU / 64 MiB / 1 GB-disk VPS is comfortably above what the agent needs. The
smallest host in this fleet that is actually running it is HK04 at 1 vCPU and
476 MB, and its agent uses 15.8 MiB and 0.083 % of that core.

## Behind NAT

The agent is NAT-compatible **by construction**: it never listens.

- `agent/` contains no `net.Listen`, no `ListenAndServe` and no `http.Server{` —
  it only dials out. `ss -tlnp` for the agent's PID returns 0 listening sockets on
  every node.
- It holds one outbound WebSocket to the panel over 443 (through Cloudflare), plus
  DNS and the probe targets. Commands from the panel — web-ssh, remote exec —
  travel back down that same connection, which is why nothing needs to reach the
  host.

Two nodes in this fleet are live proof, not a laboratory case:

- **MAC Server** has only private addresses (`192.168.100.168/169`) behind a home
  router and reaches the panel through it. Its public path exists solely as a
  router DNAT for SSH; the agent does not use it.
- **CloudLeadInno** is a US residential ISP node, reached from this workstation
  only by hopping through MAC-WAN.

So a NAT'd host needs: outbound TCP 443 to the panel, and working DNS. That is
all. No public IP, no port forwarding, no UPnP, and CGNAT is fine — the agent
behind a carrier-grade NAT behaves identically because it is the one opening the
connection. The connection is long-lived and the agent reconnects on its own, so a
NAT table that drops idle mappings costs a reconnect, not data.

## Privileges: only ICMP needs any

TCP and HTTP ping tasks need nothing. ICMP tasks need `CAP_NET_RAW`, because the
agent asks pro-bing for a **raw** socket (`pinger.SetPrivileged(true)` in
`agent/server/task.go:190`). Measured on NOSLA as its agent user, without the
capability:

```
$ sudo -u komari python3 -c "import socket; socket.socket(socket.AF_INET, socket.SOCK_RAW, socket.IPPROTO_ICMP)"
PermissionError: [Errno 1] Operation not permitted
```

Three ways to grant it, best first:

1. **systemd ambient capability** — what NOSLA does, and the pattern worth copying
   for a small or shared host. The agent runs as an unprivileged dedicated user
   and still gets raw ICMP:
   ```ini
   User=komari
   AmbientCapabilities=CAP_NET_RAW
   CapabilityBoundingSet=CAP_NET_RAW
   NoNewPrivileges=yes
   ```
   Verified on the running process: `CapEff: 0000000000002000` (`cap_net_raw`).
2. **File capability** — `setcap cap_net_raw+ep <bin>`. Note that *replacing the
   binary drops it*, which is why the fleet's upgrade script records and restores
   it; MAC Server has no passwordless sudo and restores it through a privileged
   container.
3. **Run as root** — what the other eight nodes do. It works, and it is the
   least privilege-conscious of the three.

`net.ipv4.ping_group_range` does **not** help here: it permits unprivileged
`SOCK_DGRAM` ping sockets, and the agent uses `SOCK_RAW`. A host that allows only
the former will report ICMP tasks as loss unless the capability is granted.

What happens without it is not silent-failure-proof, but it is bounded: the
`auto` protocol decision checks `isPermissionErr` and falls back to TCP
(`agent/server/task.go:369`), so an `auto` task keeps working. A task typed
explicitly as `icmp` has no fallback and reports the failure as loss.

## What this did not measure

- **Peak, not average.** The window covers three minutes of steady state. A burst
  of unlock probes, or a reconnect storm, would show higher instantaneous CPU and
  sockets than the table above.
- **The panel side.** This is the agent on a monitored host, not the panel's own
  cost.
- **Windows and macOS agents**, and the arm64 agent beyond OC424's numbers.
- **Long-run disk growth.** The ledger was 53 KB after ~2 days with `--month-rotate`
  set. It is bounded by the number of buckets, not by uptime, but that is read from
  the code and one sample rather than from a months-long measurement.
- **Reconnect churn.** Two nodes stood out over 24 hours — 华纳云 HN-JP1 at 166
  WebSocket errors and NOSLA at 181, against 10–18 everywhere else. The nodes kept
  reporting throughout, so this is a connectivity observation about those two
  paths (both go through Cloudflare), not a footprint figure. It is recorded here
  because a host that drops idle mappings will look like this.
## 2026-10-20 re-measurement (v1.6.23 fleet)

After the v1.6.22/v1.6.23 rollouts, the same six-host sample was re-measured. The
resident cost is unchanged; the largest long-term growth was not the ledger but the
rollback binaries that manual upgrades left behind.

| Host | Agent binary | RSS | `net_static.json` | Agent dir after prune |
|---|---:|---:|---:|---:|
| OC424 (arm64) | 8.7 MB | 20.0 MiB | 36 KB | 39 MB (was 231 MB) |
| BERO (amd64) | 9.4 MB | 22.7 MiB | 61 KB | 19 MB |
| OVH (amd64) | 9.4 MB | 20.6 MiB | 27 KB | 9.4 MB |
| MAC (amd64) | 9.4 MB | 22.4 MiB | 424 KB | 19 MB |
| PZYC (amd64) | 9.4 MB | 17.0 MiB | 223 KB | 29 MB |
| HK04 (amd64) | 9.4 MB | 15.8 MiB | 225 KB | 29 MB |
| NOSLA (amd64) | 9.4 MB | 25.0 MiB | 109 KB | 19 MB |
| MegaBox (amd64) | 9.4 MB | 24.1 MiB | 431 KB | 29 MB |

Long-term behaviour:

- **The ledger is bounded by retention**, not by uptime: 31 days at the 600 s bucket
  is ~4 460 samples per interface, and the file is rewritten every 30 minutes. The
  observed 27–431 KB range is the interface count, not age; it does not keep growing
  after the retention window.
- **Rollback binaries were the unbounded part.** Each manual upgrade copied the old
  binary to `*.pre-v*`/`*.bak-*` and nothing removed them. OC424 alone had 23 copies
  (231 MB). The new pruning script reclaimed ~300 MB across the fleet and keeps one
  newest rollback per node.
- **Migration backups** (`migration-backup-20260926/`, ~9.3 MB each) are one-time
  token-file migration snapshots. They are deliberately not pruned automatically;
  remove them after confirming the current `.agent-credentials` works.
- **Network and CPU** remain as measured: ~4–7 MB/day up and <0.2 % of one core.

## 2026-12-11 re-measurement (agent-probe audit G1–G3)

The audit recorded in `.runtest/lean-2026-12-10/REPORT.md` found the agent's own
cost in two places: every report re-read facts that cannot change between
reports, and counting processes allocated one string per process. Three
unreleased changes address that. Everything below was measured **side by side on
OC424** (Oracle Ampere A1, 4 vCPU, arm64, Ubuntu 22.04): four builds, four
transient systemd units, four independently registered clients, all with the
fleet's own flags (`-i 5 --info-report-interval 10 --exclude-nics lo,docker0
--month-rotate 1`). The production container was not touched.

| Build | RSS | CPU (script) | threads | fds | agent tx / rx per 90 s |
|---|---:|---:|---:|---:|---:|
| v1.8.20 (`main`, `c9bc6a2d`) | 22.0 MiB | 0.067 % | 9 | 7 | 12.4 KiB / 0.61 KiB |
| G1 (`feat/probe-lean-g1`) | 21.5 MiB | 0.056 % | 10 | 7 | 12.7 KiB / 0.85 KiB |
| G2 (`feat/probe-lean-g2`) | 21.0 MiB | 0.056 % | 10 | 8 | 13.4 KiB / 1.43 KiB |
| G3 (`feat/probe-lean-g3`) | 19.3 MiB | 0.067 % | 9 | 8 | 13.4 KiB / 1.62 KiB |

**Resident cost and measured CPU are unchanged within the script's resolution.**
The saving is about a millisecond per report against a 90 s window, and
`agent-footprint.sh` reads CPU in clock ticks, so it cannot resolve it. Read
the table as "no regression, and the resident cost is still 19–22 MiB".

The report's own cost was therefore measured directly, on the same machine, by a
harness that calls the production functions (median of 300 runs, warm caches):

| Call | v1.8.20 | G1 | G3 (G1+G2+G3) | Δ |
|---|---:|---:|---:|---:|
| `GenerateReport` | 1 799 µs / 2 522 allocs / 291 KB | 797 µs / 1 206 / 115 KB | **686 µs / 369 / 69 KB** | −62 % time, −85 % allocs |
| `Cpu` (static identity rebuild) | 299 µs / 518 | 21 µs / 7 | 19 µs / 7 | −94 % |
| `Disk` (mount table parse) | 543 µs / 579 | 21 µs / 28 | 21 µs / 28 | −96 % |
| `Ram` | 30 µs / 121 | 30 µs / 121 | 30 µs / 121 | unchanged |
| `ProcessCount` (real `/proc`, 290 entries) | 350 µs / 826 | 355 µs / 826 | **209 µs / 3** | −40 % time, −99.6 % allocs |
| `BootIDHash` | 8.5 µs / 11 | 25 ns / 0 | 24 ns / 0 | −99 % |
| `NetworkSpeed` / `ConnectionsCount` | 97 / 31 µs | 96 / 31 µs | 99 / 31 µs | unchanged |

At the fleet's 5 s interval the report alone is **31.1 s of CPU a day** on this
host (17 280 reports), 43.6 M allocations and 5.0 GB of allocation churn; G3
makes it **11.9 s, 6.4 M allocations and 1.2 GB**. The absolute number is higher
than the amd64 figure in the audit (1.80 ms against 0.73 ms) because this host is
an Ampere A1 rather than an EPYC; the ratio is what carries over.

### Process spawns

Measured with `PATH` shims around the commands the agent spawns, over a 150 s
window with `--info-report-interval 1` so that two basic-info uploads happen
inside it:

| Build | Spawns in 150 s | Per day at the fleet's 10-minute interval |
|---|---:|---:|
| v1.8.20 | 9 (3 `lspci`, 3 `systemd-detect-virt`, 3 `uname`) | 432 |
| G1 | 9 | 432 |
| G2 / G3 | 3 (the first upload only) | 3, then **0 in steady state** |

`free` never ran — it is only used by `agent --check-mem` — but `pveversion`
**did**, so the three commands above are a floor rather than the whole story: the
independent re-check on OC424 counted **four spawns per upload** (`lspci`,
`pveversion`, `systemd-detect-virt`, `uname`), **12 in a 150 s window at a
one-minute info interval**, against the first upload only for the merged build.
Whether the fourth fires depends on the host looking like Proxmox.

### Scale

| Scenario | v1.8.20 | G1 | G3 |
|---|---:|---:|---:|
| 5 000 processes, `HOST_PROC` fixture | 2.94 ms / 10 033 allocs / 581 KB | 2.94 ms / 10 033 | **1.41 ms / 3 / 460 B** |
| 290 real processes | 350 µs / 826 | 355 µs / 826 | **209 µs / 3** |
| 200 extra mounts (private mount namespace, 277 entries) | 539 µs / 579 / 84 KB | **21 µs / 28 / 1.3 KB** | 21 µs / 28 |

The 5 000-process case is a fixture (`HOST_PROC` pointing at a directory with
5 000 numeric entries), not 5 000 real processes: spawning that many on a
production host would be the load being measured. The mount case is real: 200
bind mounts of `/` inside a private mount namespace, so the host's own table was
never modified.

### What this did not measure

- **The GPU path on OC424** (no card). Measured separately on an RTX 5070 Ti
  through a jump host: `nvidia-smi -q -x` cost **125 ms** per call where
  `--query-gpu=… --format=csv` costs **23 ms** (ten runs each, SSH overhead
  subtracted). At 5 s that was 17 280 spawns a day, roughly **36 minutes** of
  process time; G2 polls once per 30 s and uses the cheap query, about **1
  minute** a day.
- **The fleet table at the top of this file.** It is the 2026-09-24 v1.6-era
  sample and was not re-run; its 15.8–24.3 MiB resident range still contains
  today's 19.3–22.0 MiB on OC424, so it has not been rewritten.
- **Traffic.** G1–G3 do not change the report payload, but they make the
  "4.1–7.4 MB/day" line in the 2026-09-24 section look out of date: the audit
  measured the payload at **1 245 B**, which at 17 280 reports a day is
  **≈20.5 MiB/day**, and the 90 s socket counter above read 12.4–13.4 KiB
  (≈12–13 MiB/day) — a lower bound, because it samples the kernel's per-socket
  accumulators. Both are above that range, so read it as superseded for the
  current payload rather than as a current number; a proper 24 h counter run is
  still owed. Payload work is G5, designed and not implemented
  (`docs/PROBE-PAYLOAD-DESIGN.md`).
- **Windows and macOS agents.** These changes are platform-neutral on paper, but
  only Linux was measured.

The four measurement clients (`footprint-base` … `footprint-g3`) are still
registered on the panel and are stopped; their results are in
`/home/ubuntu/footprint-results/` on OC424.

## 2026-12-18 measurement (the round after G1–G4)

Method: one amd64 host (AMD EPYC 9575F, container, Go 1.26.9), the package's own
benchmarks (`monitoring`, `monitoring/unit`), 2 000 iterations each, medians.
This is a development host, not a fleet node: 18 `/proc/net/dev` lines and four
mount entries. Absolute microseconds will not match OC424's arm64 figures; the
shares and the allocation counts are what carry over.

### Where the remaining report cost is

`BenchmarkGenerateReport`: **214 µs / 56.6 KB / 325 allocs** per report, against
686 µs / 69 KB / 369 allocs measured on OC424 after G1–G3. The absolute time is
lower here because the CPU is; the alloc count is the same order, and it now has
a shape:

| Call inside the report | time | allocated | allocs |
|---|---:|---:|---:|
| `ReadProcMeminfo` (`bufio.Scanner` + `strings.Fields` over 55 lines) | 16.2 µs | 12 128 B | **125** |
| `collectNetworkSample` (gopsutil `net.IOCounters`) | 26.4 µs | 13 576 B | 48 |
| `ConnectionsCount` (sockstat path, via `parseSockstatFile`) | 18.7 µs | 9 496 B | 32 |
| `Disk` (gopsutil `Statfs` per mount) | 7.1 µs | 1 296 B | 24 |
| **subtotal** | **68.4 µs (32 %)** | **36.5 KB (64 %)** | **229 (70 %)** |

The floor below that is a single open-and-read of the same files into a pooled
buffer, with no parsing at all: **8.0 µs / 3 allocs** for `/proc/meminfo` and
**16.9 µs / 3 allocs** for `/proc/net/dev`. So the parsers, not the kernel, own
most of what is left: meminfo costs twice its read, and the network sample costs
1.6× its read.

Note what this says about G1–G3: they removed the *repeated* work (static
identity, mount table, per-process strings) and left the *per-report* text
parsing, which is where 70 % of the allocations now are. `quality` (a
`map[string]string`) and `boot_id_hash` are also rebuilt every report.

### What the payload trims are actually worth

One report: **1 179 B** of JSON → **633 B** after `flate.BestCompression`
(0.54). Field sizes before compression: `disk` 246 B, `quality` 230 B, `ram`
130 B, `network` 108 B, `boot_id_hash` 66 B, `counter_epoch` 66 B, `load`
41 B, `swap` 37 B, `sampled_at` 32 B, everything else ≤ 18 B.

Deleting a field and re-compressing measures what it would save **on the wire**:

| Removed | deflate | Δ vs 633 B |
|---|---:|---:|
| nothing | 633 B | — |
| `quality` | 550 B | **−84 B (−13 %)** |
| `boot_id_hash` | 584 B | −50 B (−8 %) |
| `counter_epoch` | 583 B | −51 B (−8 %) |
| `sampled_at` (nanoseconds) | 605 B | −29 B (−5 %) |
| all four | **419 B** | **−215 B (−34 %)** |
| `disk.mounts` | 544 B | −90 B (−14 %) |

The repeated `"ok"` map compresses better than its 230 B of JSON suggests, but
the two 64-hex strings do not compress at all, and together they cost about what
the map does. The mounts array is the reverse case: 246 B of JSON, 90 B on the
wire, because mount entries repeat. At the fleet's ≈15 400 reports/day, 633 B is
**≈9.3 MiB/day** and 419 B would be **≈6.2 MiB/day** per node.

### The binary is already as small as this toolchain gets

`build.sh` builds the Agent without `-s -w`: **12.85 MB**. With `-s -w`:
**8.87 MB**, which is what the release workflow already passes — so the 9.4 MB
fleet binary *is* the stripped size and there is no size win left here. Where
the stripped binary's 8.87 MB goes: `.text` 3.92 MB, `.gopclntab` 3.13 MB
(Go 1.26 keeps it for stack traces), `.rodata` 1.18 MB, the rest headers.

### Resident memory is not heap

After 200 reports in the test binary: **RSS 17.2 MiB**, but `HeapAlloc`
**2.17 MiB**, `HeapInuse` 2.68 MiB, `HeapSys` 11.59 MiB, stacks 416 KiB, 2
goroutines, 3 GC cycles. Live data is an eighth of the RSS; the rest is GC
headroom (`GOGC=100` lets the heap double before collecting), arena pages the
runtime has already touched, and the binary's own text and rodata.

That bounds the remaining RSS work: G4's `small` profile measured −3 MiB for
54× the collections, and there is no second −3 MiB behind it without shrinking
the live set, which is 2.2 MiB in total. **Resident memory is at its floor.**

### What follows from this

1. **The /proc text parsers are the next real win** (G11): replace the
   `bufio.Scanner` + `strings.Fields` reads of `/proc/meminfo`,
   `/proc/net/sockstat` and `/proc/net/dev` (the last one through gopsutil)
   with one pooled-buffer read and byte-level field scanning. The floors above
   say the report should go from 214 µs / 325 allocs to roughly **150 µs /
   120 allocs**.
2. **The payload trims are worth 34 %, not "a few bytes"** — see
   `docs/PROBE-PAYLOAD-DESIGN.md`, corrected with these numbers. They need a
   panel-side step, so they belong with an Agent release.
3. **No binary-size work.** Already stripped.
4. **No further RSS work.** At the floor.

Both of the first two were implemented the same day and are recorded where they
belong: the parser rewrite as the G11 section above, the field trims as
["Field trims, implemented 2026-12-18"](./PROBE-PAYLOAD-DESIGN.md#field-trims-implemented-2026-12-18)
(one report went 1 179 B → 931 B of JSON and 633 B → 525 B after deflate on a
host that keeps four genuinely unknown fields; a fully healthy node drops the
whole `quality` map instead).

Bounds: one host, one architecture, a test binary rather than the Agent process,
`flate.BestCompression` rather than the negotiated permessage-deflate framing,
and no arm64 repeat of any of it.

### G11: the three /proc parsers, rewritten (same day)

The first recommendation above was implemented immediately after it was
measured, because the change is local: three parsers, no protocol change, no
panel change.

| Call | before | after | delta |
|---|---:|---:|---:|
| `ReadProcMeminfo` | 16.2 µs / 12 128 B / **125 allocs** | 7.3–9.9 µs / 760 B / **9** | −50 % time, −94 % bytes |
| `parseSockstatFile` | 10.0 µs / 4 856 B / 16 | 7.5–8.9 µs / 128 B / 3 | −20 % time |
| `collectNetworkSample` | 26.4 µs / 13 576 B / 48 | 20.0–22.0 µs / 156 B / 5 | −24 % time, −99 % bytes |
| `GenerateReport` | 214 µs / 56 595 B / 325 | 157–171 µs / 22 369 B / 142 | **−25 % time, −61 % bytes, −56 % allocs** |

What changed: one pooled 32 KiB buffer and a single read per file
(`withProcFile`), byte-level scanning instead of `bufio.Scanner` +
`strings.Fields`, a twelve-entry field table instead of a map keyed by every
line's name, and `/proc/net/dev` read directly instead of gopsutil building one
`IOCountersStat` per interface. `Seen` now records exactly the twelve keys
`hasFields` asks about — the previous parser stored all 55.

Then the same A/B on the production host (OC424, arm64, 4 vCPU) with both trees
compiled there and run back to back:

| Call | before (v1.8.21 tree) | after | delta |
|---|---:|---:|---:|
| `GenerateReport` | 597.8 µs / 65 656 B / 356 allocs | **539.7 µs / 22 697 B / 146** | −10 % time, −65 % bytes, −59 % allocs |
| `ReadProcMeminfo` | 28.6 µs / 11 952 B / 121 | **15.7 µs / 768 B / 9** | −45 % time |
| `collectNetworkSample` | 87.7 µs / 22 168 B / 79 | **69.9 µs / 160 B / 5** | −20 % time |
| `ConnectionsCount` | 29.6 µs / 9 496 B / 32 | **26.7 µs / 304 B / 8** | −10 % time |

The report's own time falls only 10 % on that host because the remaining cost is
not text parsing: it is `Statfs` per mount, the CPU and process reads, and the
syscalls themselves. **The win that matters is the allocation rate**, which is
what a small node's GC pays: 65 656 B × 17 280 reports/day = **1.13 GB/day** of
churn before, 22 697 B = **392 MB/day** after.

Correctness on the production host was checked by running both trees' report
path against the real `/proc` there: identical key set, identical structure,
identical `connections` (250 TCP / 11 UDP), `process` (282) and cumulative
network totals, with `ram.used` differing by 1 MB because the two runs are
seconds apart.

What makes it safe to ship: `g11_parsers_test.go` compares every new parser
against the implementation it replaced — on fixtures that include the malformed
shapes (missing colon, non-numeric value, overflow, CRLF, truncated counter
line) and on the real `/proc` files — and compares the network parser against
gopsutil on a fixed file through `HOST_PROC`, so the comparison is exact rather
than racing the host's own traffic. `collectNetworkSample` falls back to
gopsutil whenever the direct read fails, so an unusual procfs keeps reporting
what it reported before. Allocation budgets (12 for meminfo, 12 for the network
sample, 500 for the whole report) keep the next regression from being invisible.

