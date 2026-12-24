#!/usr/bin/env bash
# Whether Prepped's item data for a class is from the wowsims/forever tag a run sims on. Run in the Prepped checkout.
#   item-tag.sh <Class> <tag> <Prepped ref>
# On a weekly/ branch another tag (or none) is an error: its item data was regenerated at the rerun's tag. On any other
# ref it is a warning: a run by hand on a newer tag is allowed.
set -euo pipefail
class=$1 want=$2 ref=$3
got=$(sed -n 's/^PreppedItemData\.[A-Z]*\.upstream = "\(.*\)"$/\1/p' "PreppedData_$class/Data.lua")
[ -n "$got" ] || { echo "::error::PreppedData_$class/Data.lua names no wowsims/forever tag"; exit 1; }
if [ "$got" = "$want" ]; then echo "PreppedData_$class: $got, the engine's tag"; exit 0; fi
case "$ref" in
    weekly/*) echo "::error::PreppedData_$class is from $got, the engine is $want: the weekly branch's item data and sims must share a tag"; exit 1 ;;
    *) echo "::warning::PreppedData_$class is from $got, the engine is $want: items upstream changed between them are simmed as $want has them" ;;
esac
