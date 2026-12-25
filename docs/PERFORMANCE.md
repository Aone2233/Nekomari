# Panel load performance

What made the panel feel slow on 2026-09-21, how it was measured, and what to check
when it happens again. Two independent causes: one in the delivery path (not ours to
fix) and one in the page payload (ours, now fixed). It carries the panel's own runtime
costs as well — where its memory went (2026-12-20) and what a report flush costs
(2026-12-25) — measured the same way, because those are what an operator experiences as
the panel getting slow. The order below matters — check the
path before the payload, because a 0.5 MB file once took 109 s to fetch.

## Measure in this order

```bash
# 1. The panel itself. Milliseconds here means the panel is not the problem.
ssh OC424 'curl -s -o /dev/null -w "%{time_starttransfer}\n" http://127.0.0.1:25774/api/public'

# 2. Which Cloudflare POP served the request, and how long it took.
curl -s -D - -o /dev/null -w "%{time_starttransfer}\n" \
  https://komari.orderly2233.org/api/public | grep -iE 'cf-ray|^[0-9]'

# 3. Cache fill or cache hit on a static asset.
curl -s -D - -o /dev/null -w "%{size_download} %{time_total}\n" \
  https://komari.orderly2233.org/assets/<file> | grep -iE 'cf-cache-status|^[0-9]'
```

> A bare `time_starttransfer` measures nothing on its own: a fast HTTP 500, and a
> connection refused (which reports `0.000000`), both look like an excellent number.
> Add `-w '%{http_code} %{time_starttransfer}\n'` and check the status, or just read
> `/var/log/nekomari-panel-probe.log` — `deploy/panel-probe.sh` runs these checks every
> ten minutes and refuses to call a sample healthy unless curl succeeded, the status is
> 200 and the body is a valid success envelope. This is not hypothetical: the probe
> itself had that bug until 2026-09-22, and the numbers in this file were read with it.

Reading them:

- **The POP suffix in `cf-ray`** is the whole story for an uncached request. Measured on
  one client within minutes: `HKG` 0.32 s, `FRA` 1.30 s, `SYD` 20.3 s. The origin is in
  Singapore, so a far POP is a long round trip before the request even starts.
- **`cf-cache-status`** separates "the CDN is slow" from "we are slow". `HIT` is served
  from the edge; `MISS`/`EXPIRED` goes to the origin and is where the multi-second
  stalls appear.
- A slow *container-local* number is the only one that implicates the panel.

## Finding 1 — the origin was healthy; the edge path was not

Measured while the panel felt slow:

| Where | Result |
|---|---|
| Container, `/api/public` and `/admin` | 1–2 ms |
| Host nginx (loopback, no Cloudflare) | 9 ms |
| Container CPU / memory | 0.13% / 94 MB of 1 GB |
| Accept queue, conntrack, retransmits | `recvq=0`, no listen overflows, 465/262144, 0 in a 10 s sample |
| Through Cloudflare, same URL, seconds apart | HKG 0.32 s, FRA 1.30 s, SYD 20.3 s |
| PZYC (China) / TG (Tokyo) | LHR & AMS 1.6–2.9 s / NRT 0.28 s |
| check-host nodes | Europe & North America 0.27–1.8 s; Vietnam 10.7 s; Iran 25 s |
| A new 0.5 MB background, first fetch | `MISS` — **108.9 s**; second fetch `HIT` — 0.5 s |

The last row is the clearest: the file size was irrelevant, the *cache fill* stalled.
Nothing on the panel can make a far POP close, so this is a Cloudflare-side or
topology-side item:

- a Cache Rule giving `/assets/*` a long Edge Cache TTL (fewer fills; Cloudflare's own
  4-hour browser TTL currently overrides the origin's `no-store`),
- Tiered Cache (free), or Argo Smart Routing (paid), to change how fills reach the origin,
- or not proxying the admin path at all: a DNS-only hostname straight to the origin needs
  a real certificate and exposes the origin IP, and it needs origin-side gzip, because
  through Cloudflare the compression is Cloudflare's (see Finding 2).

## Finding 2 — the dashboard shipped a 6.34 MB background (fixed)

The active theme is LuminaPlus, and its `backgroundImage` / `backgroundImageMobile`
settings pointed at four files installed from OpenList on 2026-09-18. Every visitor
downloads one of them on every cold load:

| File | Before | After | Gain |
|---|---|---|---|
| `bg-desktop-dark` (3840×2160) | 6.34 MB | 0.51 MB (2560×1440, JPEG q80) | 12.5× |
| `bg-mobile-light` (PNG photo) | 5.39 MB | 0.23 MB (1080×1578, JPEG q82) | 23.2× |
| `bg-mobile-dark` | 1.25 MB | 0.25 MB | 5.1× |
| `bg-desktop-light` | 1.13 MB | 0.17 MB | 6.8× |

Two details worth keeping:

- **New filenames, not overwrites.** The optimized files are `*.v2.jpg` and the settings
  were repointed. Cloudflare's own `max-age` (4 h) overrides the origin's `no-store`, so
  only a changed URL is guaranteed to be fetched fresh — the repository already learned
  this once, in the favicon comment in `web/public/public.go`.
- **The legacy names were shrunk in place too**, so a stale reference (a browser with the
  old settings cached, a cached HTML page) cannot pull 6 MB either. Full-quality
  originals are in `/opt/nekomari/data/theme-assets-backup-20260921-150521/` on the panel
  host; reverting is pointing the settings back at the legacy paths.

Cold-load payload afterwards, measured with a browser-like `Accept-Encoding`:

| Page | Payload |
|---|---|
| Public dashboard | 0.24 MB over 12 requests |
| Admin console (first screen) | 0.33 MB over 3 requests (entry 238 KB gz + CSS 93 KB gz) |

Text assets were already fine through Cloudflare: it compresses at the edge (CSS 172 KB →
27 KB, entry JS 186 KB → 57 KB). The origin's own `gzip_types` is commented out in
`/etc/nginx/nginx.conf`, which only matters if something stops going through Cloudflare.

## Re-measured 2026-09-26, with a tool that stays in the tree

The numbers above were re-derived end to end on 2026-09-26 by
`frontend/script/first-visit-transfer.py`, which measures a first visit against any
panel you point it at:

```bash
python frontend/script/first-visit-transfer.py https://komari.orderly2233.org 3
```

It reports the first-visit transfer split by resource kind, the repeat visit, and
whether an offline navigation still mounts the app. A fresh browser **context** per
run makes each cold (a new context shares neither the HTTP cache nor the
service-worker registration), and the offline check asks whether the app *mounted*
rather than whether the body had text, because the shell is a placeholder until
React runs.

Production, three runs, 480 KiB every time: **JS 226 KiB / 9 requests, images
218 KiB / 2, CSS 32 KiB / 2, HTML 3 KiB**; repeat visit 2 KiB; offline navigation
mounts with only `/api/*` failing; 448 entries precached. Every figure agrees with
the tables above, so the 2026-09-21 work is still in effect.

Two conclusions this pass adds:

- **Measure production, not a local instance.** The panel's Go server compresses
  nothing: `/assets/*.js` and `*.css` return raw `Content-Length` with no
  `Content-Encoding` even when the request offers gzip. The identical first visit
  without Cloudflare and without nginx's gzip is **1669 KiB** — `index-*.css` 763 KiB
  and `entry-index-*.js` 756 KiB against production's 31 KiB and 58 KiB. A local
  number will therefore mislead you by 3.5x about the payload *and* about what is
  worth optimising, because compression, not size, is what the edge is contributing.
- **What the service worker stores is not what a visit pays.** The precache holds
  448 entries; a first visit transfers 480 KiB, because it fetches what it renders
  and the precache fills afterwards. The two figures were being used
  interchangeably; they differ by 4x.

## Finding 3 — theme settings need a restart

The panel serves `theme_configurations` from memory: an out-of-process `UPDATE` is
invisible to `/api/public` until `docker compose restart nekomari`. The elimination
(not dbcache, not managedconfig, not the wrong database file) and the `zzProbe` trick
that located it are in `deploy/set-theme-background-local.py`.

## Where the panel's memory went (2026-12-20)

The reference instance reached its 1 GiB cgroup limit: `memory.current` 1,028,251,648
bytes, of which **692 MB was anonymous** (the kernel was already reclaiming — `pgscan`
32,704 pages in the preceding window). The panel's own `panel.self.*` series recorded
660–700 MiB resident and 240–450 MiB of `HeapAlloc` for 20 nodes, 2,214 series and
1.5 M rollup rows, which is not a shape those numbers explain.

The heap profile did. Fetched from the running instance through the admin endpoint
(`/api/admin/pprof/heap`, administrator session, nothing installed):

```
96.52MB 39.5%  goja.(*baseObject)._put
33.00MB 13.5%  goja.newBaseObjectObj
16.00MB  6.6%  goja.(*Runtime).newBaseObject
13.50MB  5.5%  goja.(*baseObject).init
 6.54MB  2.7%  goja.(*arrayObject).expand
13.52MB  5.5%  metric.(*TDigest).clone
 5.88MB  2.4%  metricstore.StartReportBatcher
```

**~170 of the 244 MiB live heap was goja** — the JavaScript runtime the plugin host
uses. One plugin, `cpu-steal-monitor` 0.2.3, parsed its `history.json` (19 MB: 90 days
of two-minute samples for 16 nodes, 294,215 samples) into a live JS array of objects at
load and kept it for the process lifetime. Measured by disabling it: **RSS 574 MiB →
142 MiB, heap 226 MiB → 47 MiB**.

That plugin keeps its history on disk per node per UTC day now (the same 19 MB, the same
samples, the same `/history` and `/summary` payloads), and parses only the day files a
request asks for. The migration is one-off and reversible: `history.json` is renamed
`history.json.migrated-<ms>`, never deleted, and the previous `script.js` is kept as
`script.js.pre-lean-<ts>`.

| Measurement (same data, same panel build, 20 live agents) | before | after |
|---|---:|---:|
| Panel RSS, local reproduction | 548 MiB | 152 MiB |
| Panel heap in use, local reproduction | 231 MiB | 47 MiB |
| Panel RSS, production (`memory.current`) | 1,028 MB | 153 MB |
| Panel `anon` in the cgroup | 692 MB | 145 MB |
| Panel page cache (`file`) | 322 MB | 6 MB |
| `/history` 1 h payload | 2,254 B | byte-identical |
| `/history` 24 h payload | 51,690 B | byte-identical |
| `/history` 30 d payload | 1,549,380 B | byte-identical |
| `/summary` latency, 1 h / 24 h | 40 / 130 ms | 34 / 130 ms |
| `/summary` latency, 30 d | not measured before the change | ~2,000 ms |

The one cost is that last row: a 30-day summary over 16 nodes parses 480 day files, which
takes about 2 s in the JS runtime instead of reading an in-memory array. Dropping the final
sort of the concatenated window (each day file is already sorted, and days are appended in
order) took it from 2.5 s to 2.0 s; a parsimony cache of parsed days was measured and
removed, because a 30-day window needs 480 entries, so a cache small enough to be safe
thrashed and bought nothing. It is an administrator page view, the theme's default windows
are 1 h and 24 h, and 2 s once per page is what the 100 MiB was buying.

One panel-side change rides with it in the image (`internal/server/memory_limit.go`): a
detected ceiling now also installs `GOGC=50`, because a soft limit alone bounds how far a
runaway heap can grow, not the steady state (152 MiB → 132 MiB on the same data, no
measurable change in report latency). It is in the Unreleased section of
[CHANGELOG](../CHANGELOG.md).

**Production after both changes (2026-12-20, 20 nodes reporting):** `memory.current` went
1,028,251,648 → **145,244,160** bytes (14.1% of the original), `anon` 692 MB → 120 MB.
When the v1.8.25 image was cut over later the same day, `memory.current` read 730 MB again —
587 MB of that was `file`, the page cache from reading the 618 MB metrics.db, which the kernel
reclaims on demand. **`anon` and the process RSS are the numbers to quote** (129 MB and 136 MiB
after the cutover); `memory.current` measures how much of the database the kernel is caching. The
last 49 MB of that came from `GOGC=50` alone, set as an environment variable in
`/opt/nekomari/docker-compose.yml` — Go reads `GOGC` at startup, so the deployed v1.8.24
image did not have to be rebuilt; the code change in `internal/server/memory_limit.go` exists
so a v1.8.25 image does it by itself. CPU stayed at ~1% of one core over a 60 s cgroup
`cpu.stat` delta, the container stayed healthy, and the 10-minute origin probe logged
`origin=0.002s public_max=0.134s` afterwards.

**How to catch this earlier next time.** A panel whose `panel.self.rss_bytes` grows while
`panel.self.heap_alloc_bytes` grows with it, with goroutines flat, is holding objects, not
leaking goroutines — and `goja` frames in the heap profile name the plugin. Attribute first:
disabling one plugin at a time is a restart each and settles it in minutes.

## The report flush, measured end to end (2026-12-25)

`BenchmarkReportBatchMapping` (`internal/metricstore/report_append_test.go`) times the
conversion stage and stops there — no transaction, no WAL append, no rollup
maintenance — so nothing in the tree said what a fleet's report interval costs the
panel. The first CPU profile of the real path was therefore a surprise: it was not
the mapping.

`BenchmarkWriteReportBatchPersistence` (`internal/metricstore/report_persistence_bench_test.go`)
closes that gap. It opens the store on a file in `b.TempDir()` rather than `:memory:`
(a memory database has no commit, no WAL append and no rollup maintenance, which is
most of what a flush pays), makes it the package's active store the way
`InitializeStore` does, and times `writeReportBatch` for 1, 20 and 128 reports per
flush. Each subtest runs one warm-up flush first: a node's first flush also restores
four baselines, which a panel pays once per start, not once per report.

```bash
# Run the three separately, with a timeout: fleet=128 dominates a package-wide run.
timeout 120 go test ./internal/metricstore/ -run XXX -bench 'BenchmarkWriteReportBatchPersistence/fleet=1$'   -benchtime 300x
timeout 200 go test ./internal/metricstore/ -run XXX -bench 'BenchmarkWriteReportBatchPersistence/fleet=20$'  -benchtime 300x
timeout 400 go test ./internal/metricstore/ -run XXX -bench 'BenchmarkWriteReportBatchPersistence/fleet=128$' -benchtime 300x
```

`-run XXX` matches no test, so only the benchmark runs. Reference box: AMD EPYC 9575F,
4 cores, SQLite file on local disk.

| Reports per flush | Before (one run each) | After (three runs) | Change |
|---:|---:|---:|---:|
| 1 | 2.82 ms | 2.13 / 2.72 / 2.81 ms | inside the noise |
| 20 | 50.5 ms | 37.0 / 39.0 / 38.6 ms | **−26%** |
| 128 | 318 ms | 230 / 238 / 242 ms | **−25%** |

Allocations are 6,669/op at fleet=1, 105,018/op at fleet=20 and 665,209/op at
fleet=128 — about 5,200 per report, unchanged by the fix.

**What it found.** A CPU profile of fleet=20 put 79% of the flush in `writeReportBatch`,
of which 41–48% of the whole flush was `_sqlite3_prepare_v2_internal` reached through
`SQLiteConn.prepare`: go-sqlite3 parses and plans the SQL on every `Query` and `Exec`
call and caches nothing, and the ingest path runs its statements once per point.
`loadRawBaseline`, which resolves the exact-history and coarse-history baselines, was a
further 39%.

**What changed.** `Store.prepared` (`pkg/metric/store.go`) caches prepared statements
by their exact SQL text; the ingest path and `loadRawBaseline`'s two queries use it. A
cached statement is not a stale plan: the driver compiles with `prepare_v2`, which
re-plans when the schema changes under a live statement, and `database/sql` re-prepares
an entry on a new connection when the original one is gone. The cache is closed in
`CloseContext` before the owned read database, and its statements are safe for
concurrent use.

**Read the numbers this way.**

- **This was a measurement gap, not a production problem.** 37 ms per fleet-minute at
  20 nodes is about **0.06% of one core**. The panel was never slow because of this.
- **The before column is one measurement per row; the after column is three.** fleet=1
  varied 2.13–2.81 ms on this box, so the noise is not small, and a single-point
  difference is not a conclusion.
- **Still unmeasured:** the network side of ingestion, a fleet at its real peak (20
  nodes is this fleet, not a ceiling), and p99 latency on a live panel.
- **The remaining 34% is a closed path.** It sits inside the write transaction, whose
  statements cannot borrow the pool's cache: the write pool holds one connection, the
  transaction owns it, and `db.PrepareContext` waits forever for a second. The deadlock
  and the shape a correct version would need are in [REJECTED](./REJECTED.md#report-ingestion).

## Housekeeping

`data/backup` accumulates one 60–100 MB `upgrade-*.zip` per version change — 17 files and
1.4 GB in four days. `deploy/prune-upgrade-backups.sh` keeps the newest few and verifies
each survivor before deleting anything; `deploy/hosts/prune-upgrade-backups.{service,timer}`
run it weekly (installed on OC424 on 2026-09-21).
