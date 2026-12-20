#!/bin/sh
# Re-apply the cpu-steal-monitor storage patch to an installed plugin, or say why not.
#
# Why a patch and not an upstream pull request: the installed plugin is the 0.2.3 *bundle*
# (407 lines), while the author's repository keeps a different layout (275 lines), so a pull
# request would be a 354-line diff against code that does not line up. Until that is ported,
# the patch lives here with the checksum it was cut from, so the next person can tell "this
# plugin was updated" from "this plugin was patched".
#
# The patch replaces the plugin's in-memory history (one JS object per sample, ~100 MB of
# panel heap on a 16-node instance) with one file per node per UTC day, read per request.
# The REST payloads are byte-identical; docs/PERFORMANCE.md has the measurements.
#
#   sudo sh patch-cpu-steal-plugin.sh [plugin-dir]
#
# Default plugin-dir: /opt/nekomari/data/plugin/cpu-steal-monitor
# Exit: 0 patched or already patched, 2 source is not the version the patch was cut from,
#       1 failure.
set -eu

# Resolved before the cd below, or the relative default breaks once we are inside $DIR.
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
DIR=${1:-/opt/nekomari/data/plugin/cpu-steal-monitor}
PATCH_FILE="${PATCH_FILE:-$SCRIPT_DIR/plugin-patches/cpu-steal-monitor-0.2.3-on-disk-history.patch}"
# md5 of the unpatched 0.2.3 script.js this patch was generated against.
EXPECTED_MD5=26203f76bbcfb2893c094347cc398a41
# md5 of the patched result, so a second run is a no-op instead of a double apply.
PATCHED_MD5=458e744a54d269e39e60070fdcdef639

[ -f "$DIR/script.js" ] || { echo "no script.js under $DIR" >&2; exit 1; }
[ -f "$PATCH_FILE" ] || { echo "patch not found: $PATCH_FILE" >&2; exit 1; }

md5_of() { md5sum "$1" 2>/dev/null | cut -d' ' -f1 || md5 -q "$1"; }

current=$(md5_of "$DIR/script.js")
if [ "$current" = "$PATCHED_MD5" ]; then
  echo "already patched (md5 $current); nothing to do"
  exit 0
fi
if [ "$current" != "$EXPECTED_MD5" ]; then
  echo "script.js is md5 $current, not the $EXPECTED_MD5 this patch was cut from." >&2
  echo "The plugin changed underneath the patch. Re-derive it against the new source rather" >&2
  echo "than applying this one: docs/PERFORMANCE.md records what it does and why." >&2
  exit 2
fi

backup="$DIR/script.js.pre-lean-$(date -u +%Y%m%dT%H%M%SZ)"
cp -a "$DIR/script.js" "$backup"
echo "backup: $backup"
( cd "$DIR" && patch -p1 --no-backup-if-mismatch < "$PATCH_FILE" )
echo "patched: $(md5_of "$DIR/script.js")"
echo "restart the panel to load it (docker compose restart nekomari); the plugin migrates"
echo "history.json to day files on first start and keeps the original as"
echo "history.json.migrated-<ms>."
