# Audits

Each directory here is evidence from one day: what was examined, how, and what it showed.
An audit is true of its date and is not kept up to date. What is still open is in
[`docs/OPEN-WORK.md`](../OPEN-WORK.md) and nowhere else.

| Audit | What it holds | Status |
|---|---|---|
| [`2026-09-30`](./2026-09-30/README.md) | The acceptance of v1.6.4 and v1.6.5 in production: how it was measured, two reproductions of the old defects, working notes | Archived. The record is [`MONITORING-ACCURACY-FIXES-2026-09-30.md`](../MONITORING-ACCURACY-FIXES-2026-09-30.md) |
| [`2026-10-01`](./2026-10-01/BUG-AUDIT-2026-10-01.md) | A search for bugs in v1.6.5, the plan for fixing them and an independent review of the fixes | Archived. The [state of the findings](./2026-10-01/FINDINGS-STATUS-2026-10-01.md) is that of the same evening |
| [`2026-10-18`](./2026-10-18/SUMMARY.md) | Memory, speed and missing features of v1.6.12 | Archived. `OPEN-WORK.md` still points to FG-10 to FG-20 of its [feature gaps](./2026-10-18/feature-gaps.md), and comments in the code cite its measurements |

## What stays, and what does not

- **Reports, notes and reproductions stay for good.** They take little room, and later records
  and comments in the code refer to them. None of them expires.
- **They are not rewritten.** The findings, the numbers and the verdicts stay as they were
  written, also where they turned out to be wrong. What may change: a dead link, a dated note
  that says what has replaced a statement, a secret that has to go
  ([`SECRETS.md`](../SECRETS.md)), and a script that the next rule forbids.
- **No script that changes a machine.** One that deploys, installs, restarts, deletes or writes
  to a database does not belong here, not even as evidence of what was run. It keeps the
  hosts, paths and versions of its day, and it still runs. Say in the report what it did; the
  script itself stays in the Git history. What is meant to be run again belongs in
  [`deploy/`](../../deploy/README.md), where it is maintained.
- **A script that only reads may stay**, as proof of how a number came about, if it is in the
  list below.
- **Raw output of machines stays out**: samples, logs, databases, whole configurations.

## Who looks after it

The owner of the repository, `Aone2233`, decides what stays and answers for this directory.
Whoever adds an audit adds its line to the table above in the same commit, and the line of
every script that comes with it to the list below, after reading that script to the end.

CI holds the directory to this with `node script/docs-index.mjs`. It fails if

- a file here can be executed, begins with `#!` or is a shell, PowerShell or batch script;
- a file that is neither Markdown nor text is missing from the list, or has changed since
  (`git rev-parse --short=12 :<path>` prints the number to enter);
- an audit has no line in the table.

It cannot tell what a script does. That is for the person who enters it.

## Scripts that only read

They ran once, against the hosts of 2026-09-30. Do not expect them to work today.

| Script | What it reads | Git blob |
|---|---|---|
| [`canary-kernel.py`](./2026-09-30/canary-kernel.py) | Network, memory, disk and socket counters of the kernel it runs on | `a737008aadd7` |
| [`canary-panel.py`](./2026-09-30/canary-panel.py) | The API of the panel, and its databases opened read-only | `8ca629144768` |
| [`canary-runtime.py`](./2026-09-30/canary-runtime.py) | The container, its image and its log, and the databases opened read-only | `accd2ad7f4de` |
| [`live-evidence.py`](./2026-09-30/live-evidence.py) | One and a half hours of the metrics database, opened read-only | `56f6acc9e07c` |
| [`sao-interval-contract.cjs`](./2026-09-30/sao-interval-contract.cjs) | One file of the installed theme, over SSH, to replay a function of it | `841498288560` |
| [`sao-repair-repro.cjs`](./2026-09-30/sao-repair-repro.cjs) | The same file, to reproduce the defect | `36ca6545cb2c` |
