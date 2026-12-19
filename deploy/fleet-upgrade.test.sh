#!/bin/sh
# Offline contract tests for deploy/fleet/fleet-upgrade.sh.
#
# The failure this guards against was silent. The batch script hands the per-node
# script to each node over stdin (`sudo -n sh -s`), and stdin is the script itself,
# so a positional argument only reaches the far side after `--`. It accepted a
# version, never forwarded it, and the per-node script therefore resolved
# `releases/latest` on its own -- v1.8.2 here, because this project holds GitHub
# Latest behind the fleet. Nothing errored: the fleet just moves backwards, one
# node at a time, and every line says it succeeded.
#
# So the assertion that matters is not "the script ran". It is the argument a fake
# `ssh` actually received. No node is contacted and nothing is downloaded.
set -u

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
BATCH="$HERE/fleet/fleet-upgrade.sh"
AGENT="$HERE/fleet/upgrade-agent.sh"

# The script refuses to run as root on purpose (the node aliases live in the
# invoking user's ssh config), so this test cannot either.
if [ "$(id -u)" = "0" ]; then
  echo "skip: fleet-upgrade.sh refuses to run as root, so its test cannot either"
  exit 0
fi

fails=0
pass() { printf '  ok    %s\n' "$1"; }
fail() { printf '  FAIL  %s\n' "$1"; fails=$((fails + 1)); }

WORK=$(mktemp -d "${TMPDIR:-/tmp}/fleet-upgrade-test.XXXXXX")
trap 'rm -rf "$WORK"' EXIT INT TERM

mkdir -p "$WORK/bin" "$WORK/fleet"
printf 'fakehost systemd note\n' > "$WORK/fleet/inventory.txt"
cp "$BATCH" "$AGENT" "$WORK/fleet/"
chmod +x "$WORK/fleet/fleet-upgrade.sh" "$WORK/fleet/upgrade-agent.sh"

# A stand-in for ssh: it records the argv it was given and drains stdin, the way a
# real ssh client does for `sh -s`. SHIM_EXIT fails the privileged call, which is
# the path a node that cannot upgrade takes.
cat > "$WORK/bin/ssh" <<'SHIM'
#!/bin/sh
printf '%s\n' "$*" >> "$SHIM_LOG"
cat > /dev/null
case "$*" in
  *sudo*) exit "${SHIM_EXIT:-0}" ;;
esac
exit 0
SHIM
chmod +x "$WORK/bin/ssh"

run() { # run <log> [args...]
  log=$1; shift
  SHIM_LOG="$log" PATH="$WORK/bin:$PATH" FLEET_PAUSE=0 sh "$WORK/fleet/fleet-upgrade.sh" "$@" 2>&1
}

# 1. A missing version must stop before anything is contacted. Falling back to
#    "newest" is what caused the downgrade, so the refusal is the fix.
out=$(run "$WORK/none.log")
if [ $? -ne 0 ] && printf '%s' "$out" | grep -q 'usage:.*<version>'; then
  pass "no version: refused with a usage line"
else
  fail "no version: expected a refusal, got: $out"
fi
[ -f "$WORK/none.log" ] && fail "no version: ssh was called anyway" || pass "no version: nothing was contacted"

# 2. A tag shape the release gate would reject is rejected here too.
out=$(run "$WORK/latest.log" latest)
if [ $? -ne 0 ] && printf '%s' "$out" | grep -q 'is not vX.Y.Z'; then
  pass "latest: refused as not vX.Y.Z"
else
  fail "latest: expected a refusal, got: $out"
fi

# 3. The version actually reaches the far side, and the summary claims only what
#    happened.
out=$(run "$WORK/ok.log" v1.8.22)
rc=$?
forwarded=$(grep 'sudo' "$WORK/ok.log" 2>/dev/null | tail -1)
if [ "$rc" -eq 0 ] && printf '%s' "$out" | grep -q 'upgraded: fakehost'; then
  pass "v1.8.22: the node is reported upgraded"
else
  fail "v1.8.22: expected an upgrade and rc 0, got rc=$rc: $out"
fi
case "$forwarded" in
  *"sh -s -- 'v1.8.22'") pass "v1.8.22: forwarded as a positional argument after --" ;;
  *) fail "v1.8.22: the far side was told \"$forwarded\", which carries no version" ;;
esac

# 4. A node that fails to upgrade is named as failed, and the run exits non-zero:
#    a batch that reports success while a node kept its old binary is the failure
#    mode the whole script exists to avoid.
out=$(SHIM_EXIT=1 run "$WORK/fail.log" v1.8.22)
rc=$?
if [ "$rc" -ne 0 ] && printf '%s' "$out" | grep -q 'FAILED: fakehost'; then
  pass "a failing node: named in the summary, run exits non-zero"
else
  fail "a failing node: expected FAILED: fakehost and rc 1, got rc=$rc: $out"
fi

echo
if [ "$fails" -ne 0 ]; then
  echo "$fails contract(s) failed"
  exit 1
fi
echo "all fleet-upgrade contracts pass"
