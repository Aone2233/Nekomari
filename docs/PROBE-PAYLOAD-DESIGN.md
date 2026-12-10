# Report payload and compression (G5) — design

**Status: not implemented.** This records what was measured, the three candidate
levers, and the order they should be taken in. Evidence:
`.runtest/lean-2026-12-10/REPORT.md` §5 and §M4.

## Measured

One report on a two-mount host: **1,183 B** of JSON, **1,245 B** on the wire
inside the JSON-RPC envelope. Structure: `quality` map **230 B (19%)**, mounts
array 195 B, the rest counters, a nanosecond timestamp and a 64-hex counter
epoch.

Size grows with mounts, which is what a Docker host has:

| Mounts | Report | Payload | gzip | gzip ratio |
|---|---|---|---|---|
| 0 | 978 B | 1,040 B | 599 B | 0.58 |
| 2 | 1,183 B | 1,245 B | 693 B | 0.56 |
| 16 | 2,541 B | 2,603 B | 713 B | 0.27 |
| 64 | 7,197 B | 7,259 B | **749 B** | **0.10** |

At the fleet's 5 s interval an ordinary node sends **20.5 MiB/day (616 MiB/month)**
; a 64-mount node sends **119.6 MiB/day**. The WebSocket report is a **text
frame, uncompressed** — the POST fallback path already gzips
(`agent/server/websocket.go` `gzipBytes`), the primary path has no equivalent.

## Lever A — permessage-deflate on the agent WS (recommended first)

RFC 7692 is negotiated per connection: an agent that offers it and a panel that
enables it get compressed frames; either side alone keeps today's bytes. Gorilla
exposes it as `Dialer.EnableCompression` / `Upgrader.EnableCompression`, and
this repo already depends on gorilla.

Expected: the gzip column above is the same algorithm, so **~44% off** an
ordinary node and **~90% off** a mount-heavy one, with no change to what the
panel parses.

Compat matrix — every cell is safe:

| Agent | Panel | Result |
|---|---|---|
| old | new | agent does not offer → uncompressed, unchanged |
| new | old | panel does not accept → uncompressed, unchanged |
| new | new | compressed |

Costs and gates:
- **CPU**: deflate runs on the agent, which is the side that has least to spare
  on a 1 vCPU node. Gate: measure one report's deflate cost against the report
  itself (currently 234 us, G1) and require it stays under the configured
  budget; expose `--disable-ws-compression` for operators who would rather
  spend bytes than cycles.
- **Two handshakes, not one**: the family-pinned probe has its own upgrader
  (`web/agent/pinned_ws_handshake.go` and the agent's matching client). Enable
  it there too, or the pinned path silently stays uncompressed while the
  ordinary path shrinks.
- **Frames, not messages**: gorilla compresses on write when
  `WriteCompressed` (or the connection flag) is set; a report is one text frame,
  so the status quo of one `WriteMessage` per report is already the right shape.

## Lever B — send static fields only when they change (later)

Mounts (`device/mountpoint/fstype`), `boot_id_hash`, GPU names and most of the
`quality` map are constant for hours. Sending them every 5 s is what makes a
64-mount node 7 KB.

This needs a **delta envelope** the panel understands: a first full report, then
a "static block id + dynamic fields" report, with the panel asking for a resend
when it has no block (its restart, a reconnect, a missed frame). That is real
protocol work and should not ride along with A.

## Lever C — trim what is redundant (cheap, do with B)

- `counter_epoch` is 64 hex chars repeated every report; a short id per boot is
  enough (`boot_id_hash` already identifies the boot).
- `sampled_at` carries nanoseconds; seconds are enough for the panel's buckets.
- `message` is usually the empty string and is always present.
- `quality` repeats "ok" for 14 keys; a bitmask or "absent means ok" would cut
  most of the 230 B.

Each of these changes what the panel reads, so they belong in one additive step
with the panel side, not scattered.

## Order and gates

1. **A**, panel first then agent (both orders are safe). Gate: on the fixture,
   frame bytes drop by at least 40% (ordinary) and 85% (64 mounts); deflate CPU
   stays inside the agent's report budget; the pinned path is verified to
   negotiate too; `--disable-ws-compression` works.
2. **C** in one additive change with the panel.
3. **B** only if a mount-heavy node still matters after A and C — after A a
   64-mount node is already ~750 B a report.

## Non-goals

- Binary or protobuf encoding: every field change would need both sides released
  together, and the measured win over deflate is small.
- Dropping fields for compatibility: an older panel must keep working.
- Compressing the POST fallback harder: it already gzips.
