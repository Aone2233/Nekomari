#!/usr/bin/env bash
# Check a billing-period boundary on the panel: did the panel open the new period, and does its
# independent total agree with the agent's ledger inside that new window?
#
# Why a gate and not a report: panel-cycle-report.sh prints the shadow, which is what a human needs
# while configuring a node. The question after a boundary is a yes/no -- "is this node's period now
# the one its agent is accumulating?" -- and a printed table answers it only if someone reads it
# every period. The failure it exists for is silent by nature: the panel keeps writing a row, the
# row keeps a plausible number, and the only thing wrong is that the window is a month off, so the
# published traffic_up covers a period nobody asked for.
#
# Read-only: the database is read through a copy of db + wal + shm, because opening the live file
# with the sqlite3 CLI while the panel runs unlinks the panel's WAL (measured 2026-12-23, see
# panel-cycle-report.sh and docs/DEPLOY-OC424.md). Nothing is restarted, written or deleted.
#
# Usage:
#   bash deploy/cycle-boundary-check.sh --expect b3179085-...=2026-12-23
#   bash deploy/cycle-boundary-check.sh --expect 646e7117-...=2026-12-31 --expect 6b8733e0-...=2026-12-31
#
# --expect UUID=YYYY-MM-DD is the period key the panel should have opened by now. A period's key is
# its start instant in UTC, to the day: a node on "monthly, day 24, Europe/Berlin" opens 2026-12-23
# (24 Dec 00:00 CET). Repeat the flag once per node. A node still on an earlier key is the FAIL this
# script exists for.
#
# Environment:
#   DATA_DIR          default /opt/nekomari/data   where komari.db lives (on the panel host)
#   BASE_URL          default http://127.0.0.1:25774
#   EXPECTED_VERSION  optional  the tag /api/version should report; checked only when set
#   EXPECTED_HASH     optional  the commit /api/version should report; checked only when set
#   TOLERANCE         default 5   percent: panel vs agent, above which the pair is a WARN. The
#                                 panel's own drift line in web/api/client/ingest.go uses 5 too.
#                                 A WARN and not a FAIL because a period's first report only sets
#                                 the baseline: every period is short by at most one sample
#                                 interval, which on a bursty node is several percent of a total
#                                 that is only hours old. The FAIL is the wrong window, which is
#                                 not a rounding question.
#   MAX_AGE           default 900 seconds since the period row's last report before a WARN (a node
#                                 that stopped reporting keeps an old row and no new one)
#   CONTAINER         default nekomari
#   MAX_RESTARTS      default 0
#   MAX_ERRORS        default 0     ERROR lines allowed in the log window
#   LOG_WINDOW        default 5m    docker logs --since value
#   HTTP_TIMEOUT      default 10    curl --max-time, seconds
#   DOCKER_BIN / SQLITE_BIN / CURL_BIN   the CLIs to use, so a host with different names or an
#                                 offline harness with stubs can point them elsewhere
#
# Exit codes: 0 every check passed (WARN and SKIP are not failures), 1 a check failed,
# 2 configuration error -- nothing was checked in that case.
set -uo pipefail

DATA_DIR="${DATA_DIR:-/opt/nekomari/data}"
BASE_URL="${BASE_URL:-http://127.0.0.1:25774}"
EXPECTED_VERSION="${EXPECTED_VERSION:-}"
EXPECTED_HASH="${EXPECTED_HASH:-}"
TOLERANCE="${TOLERANCE:-5}"
MAX_AGE="${MAX_AGE:-900}"
CONTAINER="${CONTAINER:-nekomari}"
MAX_RESTARTS="${MAX_RESTARTS:-0}"
MAX_ERRORS="${MAX_ERRORS:-0}"
LOG_WINDOW="${LOG_WINDOW:-5m}"
HTTP_TIMEOUT="${HTTP_TIMEOUT:-10}"
DOCKER_BIN="${DOCKER_BIN:-docker}"
SQLITE_BIN="${SQLITE_BIN:-sqlite3}"
CURL_BIN="${CURL_BIN:-curl}"

usage() {
  # Everything between the shebang and the first non-comment line, un-commented.
  awk 'NR > 1 && /^set -uo pipefail/ { exit } NR > 1' "$0" | sed 's/^# \{0,1\}//'
}

EXPECTS=()
while [ $# -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --expect)
      [ $# -ge 2 ] || { echo "--expect needs UUID=YYYY-MM-DD" >&2; exit 2; }
      EXPECTS+=("$2"); shift 2 ;;
    --expect=*)
      EXPECTS+=("${1#--expect=}"); shift ;;
    *) echo "unknown argument: $1 (see --help)" >&2; exit 2 ;;
  esac
done

if [ "${#EXPECTS[@]}" -eq 0 ]; then
  echo "no --expect given; refusing to run without knowing which periods should be open." >&2
  echo "  e.g. bash $0 --expect b3179085-648d-4909-9514-b5123f1f6e2a=2026-12-23" >&2
  exit 2
fi

# A spec that does not name a UUID and a period date would pass every comparison below while
# checking nothing.
for spec in "${EXPECTS[@]}"; do
  case "$spec" in
    *-*-*-*-*=[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]) ;;
    *) echo "--expect '$spec' is not UUID=YYYY-MM-DD" >&2; exit 2 ;;
  esac
done

for spec in "TOLERANCE:$TOLERANCE" "MAX_AGE:$MAX_AGE" "MAX_ERRORS:$MAX_ERRORS" "MAX_RESTARTS:$MAX_RESTARTS" "HTTP_TIMEOUT:$HTTP_TIMEOUT"; do
  name="${spec%%:*}"; value="${spec#*:}"
  case "$value" in
    ''|*[!0-9]*) echo "$name must be a non-negative integer (got '$value')" >&2; exit 2 ;;
  esac
done

for tool in "$CURL_BIN" "$SQLITE_BIN"; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "required tool missing: $tool" >&2
    exit 2
  fi
done

tmp=$(mktemp -d) || { echo "cannot create a work directory" >&2; exit 2; }
trap 'rm -rf "$tmp"' EXIT

pass=0; fail=0; skipped=0
ok()   { pass=$((pass + 1));    printf '  PASS  %s\n' "$*"; }
bad()  { fail=$((fail + 1));    printf '  FAIL  %s\n' "$*"; }
skip() { skipped=$((skipped + 1)); printf '  SKIP  %s\n' "$*"; }
warn() { printf '  WARN  %s\n' "$*"; }
note() { printf '        %s\n' "$*"; }

first_line() { head -1 "$1" 2>/dev/null | tr -d '\r'; }

# drift <panel> <agent> -- how far the panel's total is from the agent's, in percent of the agent's,
# as a signed string. "n/a" when the agent reports nothing yet, which is not a disagreement.
drift() {
  awk -v p="$1" -v a="$2" 'BEGIN {
    if (a <= 0) { printf "n/a"; exit }
    printf "%+.2f%%", (p - a) * 100 / a
  }'
}

# ---- the panel is the right build and is up ------------------------------------------------
printf '== panel ==\n'
if ! "$CURL_BIN" -s --max-time "$HTTP_TIMEOUT" "$BASE_URL/api/version" >"$tmp/version.json" 2>"$tmp/version.err"; then
  bad "/api/version: $(first_line "$tmp/version.err")"
else
  version=$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$tmp/version.json")
  hash=$(sed -n 's/.*"hash"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$tmp/version.json")
  if [ -z "$EXPECTED_VERSION" ]; then
    note "/api/version answers ${version:-?} (${hash:-?}); EXPECTED_VERSION unset, not compared"
  elif [ "$version" = "$EXPECTED_VERSION" ]; then
    if [ -n "$EXPECTED_HASH" ] && [ "${hash#"$EXPECTED_HASH"}" = "$hash" ]; then
      bad "/api/version: version $version matches, hash $hash does not start with $EXPECTED_HASH"
    else
      ok "/api/version: $version ${EXPECTED_HASH:+($hash)}"
    fi
  else
    bad "/api/version: $version, expected $EXPECTED_VERSION"
  fi
fi

if ! command -v "$DOCKER_BIN" >/dev/null 2>&1; then
  skip "container: $DOCKER_BIN is not installed, so health and restart count were not read"
elif ! "$DOCKER_BIN" inspect "$CONTAINER" >"$tmp/inspect.json" 2>"$tmp/inspect.err"; then
  bad "container $CONTAINER: docker inspect failed: $(first_line "$tmp/inspect.err")"
else
  status=$("$DOCKER_BIN" inspect "$CONTAINER" --format '{{.State.Status}}' 2>/dev/null)
  health=$("$DOCKER_BIN" inspect "$CONTAINER" --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' 2>/dev/null)
  restarts=$("$DOCKER_BIN" inspect "$CONTAINER" --format '{{.RestartCount}}' 2>/dev/null)
  [ -n "$status" ] || status=unknown
  [ -n "$health" ] || health=none
  [ -n "$restarts" ] || restarts=0
  if [ "$status" != "running" ]; then
    bad "container $CONTAINER: $status (health $health, restarts $restarts)"
  elif [ "$health" != "healthy" ] && [ "$health" != "none" ]; then
    bad "container $CONTAINER: health $health, restarts $restarts"
  elif [ "$restarts" -gt "$MAX_RESTARTS" ]; then
    bad "container $CONTAINER: $restarts restart(s), limit $MAX_RESTARTS"
  else
    ok "container $CONTAINER: $status, health $health, restarts $restarts"
  fi
fi

# ---- read the shadow from a copy, never the live file ---------------------------------------
printf '\n== shadow ==\n'
for f in komari.db komari.db-wal komari.db-shm; do
  [ -f "$DATA_DIR/$f" ] && cp -a "$DATA_DIR/$f" "$tmp/"
done
if [ ! -f "$tmp/komari.db" ]; then
  echo "no komari.db under $DATA_DIR" >&2
  exit 2
fi

q() { "$SQLITE_BIN" -separator '|' "$tmp/komari.db" "$1"; }

for spec in "${EXPECTS[@]}"; do
  uuid="${spec%%=*}"
  expected="${spec#*=}"
  name=$(q "select name from clients where uuid='$uuid';")
  [ -n "$name" ] || name="(no such client: $uuid)"

  row=$(q "select period||'|'||\"in\"||'|'||\"out\"||'|'||agent_in||'|'||agent_out||'|'||updated_at
             from traffic_cycles where client_uuid='$uuid' order by period desc limit 1;")
  if [ -z "$row" ]; then
    bad "$name: no shadow row at all -- the panel has defined no period that accumulated anything"
    note "uuid $uuid, expected period $expected"
    continue
  fi

  period=$(printf '%s' "$row" | cut -d'|' -f1)
  pin=$(printf '%s' "$row" | cut -d'|' -f2)
  pout=$(printf '%s' "$row" | cut -d'|' -f3)
  ain=$(printf '%s' "$row" | cut -d'|' -f4)
  aout=$(printf '%s' "$row" | cut -d'|' -f5)
  stamp=$(printf '%s' "$row" | cut -d'|' -f6)

  # ISO dates compare as strings, which is why the period key is a date.
  if [ "$period" \< "$expected" ]; then
    bad "$name: latest period is $period, expected $expected -- the panel is still on the previous window"
    note "panel in/out $pin/$pout, agent $ain/$aout (the agent's totals belong to a different period, so the pair is not comparable)"
    continue
  fi
  ok "$name: period $period is at or past $expected"
  note "panel in/out $pin/$pout | agent $ain/$aout | drift $(drift "$pin" "$ain") in, $(drift "$pout" "$aout") out"

  for pair in "in:$pin:$ain" "out:$pout:$aout"; do
    label="${pair%%:*}"; rest="${pair#*:}"
    p="${rest%%:*}"; a="${rest#*:}"
    [ "$a" -le 0 ] && continue
    diff=$((p - a)); [ "$diff" -lt 0 ] && diff=$((-diff))
    if [ $((diff * 100)) -gt $((TOLERANCE * a)) ]; then
      warn "$name: $label differs by $(drift "$p" "$a"), above the ${TOLERANCE}% tolerance"
      note "expected while the period is young: the first report of a period only sets the baseline, so the panel is short by up to one sample interval"
    fi
  done

  # A row that stopped being updated is a node that stopped reporting, not a disagreement; say so
  # rather than calling it drift.
  clean=$(printf '%s' "$stamp" | sed -E 's/\.[0-9]+//')
  if t=$(date -u -d "$clean" +%s 2>/dev/null); then
    age=$(( $(date -u +%s) - t ))
    if [ "$age" -gt "$MAX_AGE" ]; then
      warn "$name: last shadow update ${age}s ago (limit ${MAX_AGE}s) -- the node may have stopped reporting"
    fi
  fi
done

# ---- the panel's own log does not disagree --------------------------------------------------
printf '\n== log ==\n'
if ! command -v "$DOCKER_BIN" >/dev/null 2>&1; then
  skip "logs: $DOCKER_BIN is not installed, so no log window could be read"
elif ! "$DOCKER_BIN" logs --since "$LOG_WINDOW" "$CONTAINER" >"$tmp/logs.txt" 2>"$tmp/logs.err"; then
  bad "logs: docker logs failed: $(first_line "$tmp/logs.err")"
else
  errs=$(grep -c -E '\[ERROR/|level=ERROR' "$tmp/logs.txt" 2>/dev/null)
  [ -n "$errs" ] || errs=0
  # The panel logs its own drift line at the same 5 percent threshold; counting it here means the
  # server's opinion of this fleet is part of the answer, not something to be discovered later.
  if [ "$errs" -gt "$MAX_ERRORS" ]; then
    bad "logs: $errs ERROR line(s) in the last $LOG_WINDOW (limit $MAX_ERRORS)"
    grep -E '\[ERROR/|level=ERROR' "$tmp/logs.txt" | head -3 | sed 's/^/          /'
  else
    ok "logs: $errs ERROR line(s) in the last $LOG_WINDOW (limit $MAX_ERRORS)"
  fi
  # Counted per node, not for the fleet: a node configured mid-period warns on every report until
  # its own boundary, and on 2026-12-23 that was three nodes and ~190 lines per five minutes. A
  # fleet-wide count would scroll the one node this run is about off the screen.
  for spec in "${EXPECTS[@]}"; do
    uuid="${spec%%=*}"
    n=$(grep -c "Cycle total disagrees for $uuid " "$tmp/logs.txt" 2>/dev/null)
    [ -n "$n" ] || n=0
    if [ "$n" -gt 0 ]; then
      warn "logs: $n 'Cycle total disagrees' line(s) for $uuid -- the panel's 5% check fired"
      grep "Cycle total disagrees for $uuid " "$tmp/logs.txt" | tail -2 | sed 's/^/          /'
    else
      note "$uuid: no disagreement line in the window"
    fi
  done
fi

# ---- summary --------------------------------------------------------------------------------
printf '\n===== %d passed, %d failed, %d skipped =====\n' "$pass" "$fail" "$skipped"
if [ "$fail" -gt 0 ]; then
  printf 'A period that did not open is a window mismatch, not a delayed report: compare the cycle\n'
  printf 'columns in clients (cycle_mode, cycle_reset_day, cycle_reset_time, cycle_timezone)\n'
  printf 'against the agent'"'"'s own rotation flag on that node before touching either. The\n'
  printf 'procedure and the fields are in docs/DEPLOY-OC424.md.\n'
  exit 1
fi
printf 'Every expected period is open. Drift above tolerance on a young period is expected; record\n'
printf 'the pair from above in docs/DEPLOY-OC424.md and revisit after one full period.\n'
exit 0
