#!/usr/bin/env bash
# Read the panel's billing-cycle shadow (traffic_cycles) without touching the live database.
#
# Why a copy and not a query: on 2026-12-23, opening /opt/nekomari/data/komari.db with the sqlite3
# CLI while the panel was running left the panel holding a komari.db-wal and komari.db-shm that had
# been unlinked -- `/proc/1/fd` showed both as "(deleted)". The panel then read a stale snapshot (a
# column this script's author had just UPDATEd kept reading as its old value) and its own writes went
# into an anonymous inode, invisible to everything else. A restart fixed it. So: copy db + wal + shm,
# read the copy, never the live file.
#
# Read-only by construction: the cp is the only thing that touches the data directory, and the panel
# keeps running throughout.
#
# Usage: panel-cycle-report.sh [data-dir]        (default /opt/nekomari/data)
set -uo pipefail

DATA_DIR="${1:-/opt/nekomari/data}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
SQLITE="${SQLITE_BIN:-sqlite3}"
CONTAINER="${CONTAINER:-nekomari}"

for f in komari.db komari.db-wal komari.db-shm; do
  [ -f "$DATA_DIR/$f" ] && cp -a "$DATA_DIR/$f" "$WORK/"
done
[ -f "$WORK/komari.db" ] || { echo "no komari.db under $DATA_DIR"; exit 2; }

q() { "$SQLITE" -separator '|' "$WORK/komari.db" "$1"; }

echo "== what the panel should be running =="
curl -s --max-time "${HTTP_TIMEOUT:-10}" "${BASE_URL:-http://127.0.0.1:25774}/api/version" || echo "(no answer)"
echo
docker inspect "$CONTAINER" --format 'container {{.State.Status}}, health {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}, restarts {{.RestartCount}}' 2>/dev/null || true
echo

echo "== nodes whose period the panel defines =="
q "select name||' | '||cycle_mode||' day '||cycle_reset_day||' '||cycle_reset_time||' '||cycle_timezone from clients where cycle_mode <> 'agent' order by name;"
echo

echo "== shadow rows (panel total beside the agent's) =="
q "select client_uuid||' | '||period||' | panel in/out '||\"in\"||'/'||\"out\"||' | agent '||agent_in||'/'||agent_out
     from traffic_cycles order by period desc, client_uuid limit 40;"
echo

echo "== counts =="
q "select 'traffic_cycles rows: '||count(*) from traffic_cycles;"
q "select 'events rows: '||count(*) from events;"
