#!/usr/bin/env bash
# Prepped's item data (PreppedData_<Class>/Data.lua, Prepped/data/EnchantData.lua) from wowsims/forever's db.json at one
# tag, by Prepped's own generator (tools/build_items.py --write). The generator is the gate: it exits 1 and writes
# nothing for a db.json it can't read, or one that lost over 5% of a class's items against the files it replaces.
#
#   item-data.sh <tag> [out dir]
#
#   tag      the wowsims/forever tag (vX.Y.Z)
#   out dir  where the files go: default PREPPED_DIR itself; another directory only checks the tag
#   PREPPED_DIR  the Prepped checkout
#   DB_JSON      db.json at that tag, when a wowsims/forever checkout is at hand; else it is downloaded
#
# Used by test.yml (so a pin bump whose item data fails doesn't merge), upstream-gate.sh (so such a tag isn't the week's)
# and weekly-rerun.sh (which commits the files to the weekly branch, so the sims and the items share a tag).
set -euo pipefail
tag=${1:-}
: "${PREPPED_DIR:?}"
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "item-data: tag '$tag' is not vX.Y.Z" >&2; exit 1; }
out=${2:-$PREPPED_DIR}
out=$(cd "$out" && pwd)
db=${DB_JSON:-}
if [ -z "$db" ]; then
    db=$(mktemp)
    trap 'rm -f "$db"' EXIT
    curl -fsSL --retry 5 --retry-all-errors -o "$db" "https://raw.githubusercontent.com/wowsims/forever/$tag/assets/database/db.json"
fi
[ -s "$db" ] || { echo "item-data: no db.json at $db" >&2; exit 1; }
db=$(realpath "$db")
cd "$PREPPED_DIR"
python3 -I tools/build_items.py --write "$db" --tag "$tag" --out "$out"
# Prepped names the tag in each file: what was asked for is what was written.
got=$(sed -n 's/^PreppedItemData\.[A-Z]*\.upstream = "\(.*\)"$/\1/p' "$out"/PreppedData_*/Data.lua | sort | uniq -c | awk '{print $1, $2}')
[ "$got" = "9 $tag" ] || { echo "item-data: wanted nine classes at $tag, got: ${got:-none}" >&2; exit 1; }
