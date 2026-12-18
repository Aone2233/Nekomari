# Report payload and compression (G5) — design

**Status: implemented and shipped.** The Agent has offered permessage-deflate on
every WebSocket it dials since v1.8.12: `agent/server/websocket.go`
`newWSDialer()` sets `EnableCompression: !flags.DisableCompression`. The panel
has accepted it since v1.8.20: `web/api/client/report_v2.go` upgrades with
`api.UpgradeSafeConn(c, api.EnableWebSocketCompression)`. A live upgrade request
offering `permessage-deflate` answers `101` with
`Sec-WebSocket-Extensions: permessage-deflate; server_no_context_takeover;
client_no_context_takeover`; the same request without the offer gets no such
header.

The sizes below are the **uncompressed** JSON a report carries. The deflate
column is the same algorithm the negotiated connection now applies, so it is
what those frames cost on the wire. They stay here because they are why the
feature was built, and the baseline any later field trimming has to beat.
Evidence: `.runtest/lean-2026-12-10/REPORT.md` §5 and §M4.

## Measured

One report on a two-mount host: **1,183 B** of JSON, **1,245 B** on the wire
inside the JSON-RPC envelope, before compression. Structure: `quality` map
**230 B (19%)**, mounts array 195 B, the rest counters, a nanosecond timestamp
and a 64-hex counter epoch.

Size grows with mounts, which is what a Docker host has:

| Mounts | Report | Payload (uncompressed) | deflate | ratio |
|---|---|---|---|---|
| 0 | 978 B | 1,040 B | 599 B | 0.58 |
| 2 | 1,183 B | 1,245 B | 693 B | 0.56 |
| 16 | 2,541 B | 2,603 B | 713 B | 0.27 |
| 64 | 7,197 B | 7,259 B | **749 B** | **0.10** |

At the fleet's 5 s interval an uncompressed two-mount payload would be
**20.5 MiB/day (616 MiB/month)** and a 64-mount one **119.6 MiB/day**. With
compression those become approximately **11.4 MiB/day** and **12.3 MiB/day**,
projected from the deflate column (the 24-hour counter re-measure is tracked in
[`OPEN-WORK.md`](./OPEN-WORK.md)).

## How it is wired

- **Agent**: one `newWSDialer()` builds every Agent WebSocket — the main v2 RPC
  connection (`connectWebSocket`) and the terminal one — so the offer is made in
  one place and cannot drift between paths.
- **Panel**: only the Agent's v2 RPC route enables the option
  (`report_v2.go`); the terminal, jsonrpc and public routes keep the default
  upgrader and stay uncompressed.
- **Pinned path**: `agent/server/pinned_ws_handshake.go` has no upgrader. The
  pinned handshake runs on the socket the main dialer already upgraded, so it
  inherits the negotiated compression. There is one handshake, not two.

Negotiation is per connection, so mixed versions are safe:

| Agent | Panel | Result |
|---|---|---|
| old | new | agent does not offer → uncompressed, unchanged |
| new | old | panel does not accept → uncompressed, unchanged |
| new | new | compressed |

Frames, not messages: a report is one text frame and gorilla compresses each
data frame once compression is negotiated, so one `WriteMessage` per report is
still the right shape.

## Cost and the operator switch

Deflate runs on the side that writes the frame, which for reports is the
Agent. The gate set when this was designed — deflate cost
must stay inside the report budget (G1 measured one report at 234 µs) — is what
the existing report timing covers; nothing here throttles deflate at runtime.

`--disable-compression` / `AGENT_DISABLE_COMPRESSION` turns the offer off. It
also turns off the POST fallback's gzip, so it is the whole v2 transport switch,
not a WebSocket-specific one.

## What is left

Two small items, neither of them bandwidth:

- **Flag naming.** The switch is `--disable-compression`; the design text used
  `--disable-ws-compression`. Renaming would be a CLI-compatibility change with
  no byte benefit, and the current name is the honest one because it covers the
  POST fallback too.
- **Cheap field trimming — measured 2026-12-18, and the earlier "a few bytes"
  estimate was wrong.** `counter_epoch` is 64 hex chars repeated every report,
  `sampled_at` carries nanoseconds, `message` is usually empty, and `quality`
  repeats `"ok"` for 14 keys. Deleting each field from a real report and
  re-compressing measures what it saves on the wire: `quality` **−84 B
  (−13 %)**, `boot_id_hash` −50 B, `counter_epoch` −51 B, the nanosecond
  `sampled_at` −29 B, all four **−215 B of 633 B (−34 %)**. The map compresses
  better than its 230 B of JSON suggests, but the two 64-hex strings barely
  compress at all and together cost about what the map does. The mounts array is
  the opposite case: 246 B of JSON, 90 B on the wire, because mount entries
  repeat. So this *is* a bandwidth item, worth ≈3 MiB/day per node at the fleet's
  ≈15 400 reports/day. It is still a contract change on both sides, so it belongs
  in one additive step with an Agent release — sending `boot_id_hash` and
  `counter_epoch` on change (and at connect) is the cheapest half.
  Measurement: [`AGENT-FOOTPRINT.md`](./AGENT-FOOTPRINT.md#2026-12-18-measurement-the-round-after-g1g4).

## Non-goals

- Binary or protobuf encoding: every field change would need both sides released
  together, and the measured win over deflate is small.
- Dropping fields for compatibility: an older panel must keep working.
- A delta envelope for static fields (`mounts`, `boot_id_hash`, GPU names): the
  protocol work is real and after compression a 64-mount node already sends
  ~750 B a report, so the remaining win does not pay for it.
- Compressing the POST fallback harder: it already gzips.

## Verification

`web/api/client/ws_compression_test.go` pins both halves against a real
`httptest` upgrade: the `101` carries `Sec-WebSocket-Extensions` only when
`api.EnableWebSocketCompression` is passed (and never without it), and a ~7 KB
report frame written on the negotiated connection measures **under 70%** of the
uncompressed payload at the TCP layer, while the same frame on an unnegotiated
connection measures the payload plus framing.
`agent/server/websocket_compression_test.go` pins `newWSDialer()` offering
deflate by default and not offering it when the switch is set.
