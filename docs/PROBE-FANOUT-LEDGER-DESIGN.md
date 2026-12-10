# Probe fan-out ledger (G9) — design

**Status: not implemented.** `utils/probeGroup.go` (this branch) decides *which*
tasks describe the same probe on the same node. Nothing dispatches a plan yet.
This file is the design for the half that changes delivery, so it can be
reviewed before it is wired and verified against the canary.

Evidence for the problem: `.runtest/lean-2026-12-10/REPORT.md` §9. Fourteen tasks
on one fixture produced **14x the probe traffic for 14x the same measurement**;
the panel dispatches one probe per *task*, and two tasks pointing at one target
from one node probe it twice in the same cycle.

## What exists today

| Step | Where |
|---|---|
| Group tasks by interval, one `scheduler.Every` per group | `utils/pingSchedule.go` |
| Fan out to every client a task applies to | `executePingTask` → `agent_runtime.DispatchPing` |
| Agent measures once and answers with **one** `task_id` | `agent/server/task.go` |
| Panel writes one metric record per (task, client) | `web/api/client/report_v2.go` (`MethodAgentPingResult`) → `metricstore.WritePingRecord` |
| Task guards: `pingguard.With` + `CheckNotReserved`, client guard | `internal/pingguard`, `internal/clientguard` |
| Family-pinned tasks have their own admission ledger | `web/agent/pinned_dispatch.go` (excluded from G9) |

## The ledger

**Dispatch side.** For one scheduler tick, build the plan per interval group:
`utils.PlanProbeGroups(tasks, clients)`. For each group dispatch **only the
leader**, and remember the followers.

```go
type fanoutEntry struct {
    client     string
    leader     uint
    identity   string   // utils.ProbeIdentity.Key()
    followers  []uint
    dispatched time.Time
    expires    time.Time // dispatched + interval + dispatch slack
}
```

Keyed by `(client, leader, nonce)`, where the nonce is the dispatch ticket the
panel already mints per delivery, so a retried or delayed result cannot consume
a later cycle's entry. In memory only: no schema change, and a restart loses at
most one cycle (documented, not silent).

**Result side.** `MethodAgentPingResult` for the leader looks the entry up:

1. Consume once. A duplicate result (agent retry) finds no entry and is written
   as the leader's record only, exactly as today.
2. For each follower still in the entry:
   - **re-read the row** and require `ProbeIdentityOf(current).Key() == entry.identity`;
     a task edited between dispatch and result must not inherit a measurement
     of its old definition;
   - require the follower still applies to the client
     (`AppliesToClient`, and the node row still exists);
   - take its task guard and `CheckNotReserved`; a follower deleted mid-flight is
     **skipped**, never turned into a failed leader;
   - write the same measurement (value, microseconds, family, role, stats,
     HTTP phases) with the follower's `task_id`.
3. Delete the entry whatever happened to the followers.

The write order is leader first, followers after: a follower write that fails
must not lose the measurement the Agent actually reported.

## Failure modes and what each one does

| Event | Behaviour |
|---|---|
| Leader result never arrives | Entry expires after one interval. Followers have no data that cycle, which is indistinguishable from their own probe failing — never a fabricated success. |
| Follower has no task guard / was deleted | Skipped; leader unaffected. |
| Follower edited to a different probe since dispatch | Dropped with a counter (`fanout_dropped_identity`). |
| Panel restarts mid-cycle | Ledger is memory; followers lose that cycle. |
| Agent retries the same result | Consumed once; the second write is leader-only. |
| Two identical tasks in different interval groups | They never share a tick, so they never group. |
| Node disconnects between dispatch and result | Entry expires; the next cycle re-plans from the live client list. |

## Why not the alternatives

- **Synthetic task id** (dispatch once with a made-up id): the Agent's result and
  the metric store both key on a real task; a synthetic id would need schema and
  query changes, and the per-task history would lose its own series.
- **Merge the tasks in the database**: changes user-visible configuration and
  makes two deliberately separate series indistinguishable.
- **Persist the ledger**: a schema and a migration for one interval of state,
  with no benefit a restart could not recover by waiting one cycle.

## Verification before any rollout

1. Unit (this branch): identity sensitivity, rejections, grouping, membership,
   determinism — done.
2. Unit (with the ledger): fan-out writes N records with identical values; TTL
   expiry drops; identity change drops a follower; deleted follower is skipped;
   duplicate result consumes once; **no entry leaves today's behaviour**.
3. Integration: the 14-task fixture with a counting target must show
   target-side bytes down by (N-1)/N **and every task still receiving a point
   each cycle** — the second half is the assertion that matters.
4. Canary: one node, two tasks that are identical except their names, one target,
   24 h. Expect the target to see one probe per cycle, and both tasks to have a
   complete series.

## Rollout

Opt-in panel setting, default off. Counters to watch:
`fanout_followers`, `fanout_expired`, `fanout_dropped_identity`,
`fanout_skipped_guard`. Any `expired` above a few per hour means the TTL or the
dispatch slack is wrong, not that dedupe should be relaxed.

## Non-goals

- **Jitter.** It only cuts a 100 ms peak by ~2x (measured) and would misalign
  task timestamps; dedupe is the 14x lever.
- **Dedupe across intervals.** Different intervals are different measurements by
  definition.
- **Family-pinned tasks.** They already have an admission ledger keyed by
  (task, dispatch) and refuse legacy results; merging them would need the pinned
  wire to carry a group, which is a separate change.
