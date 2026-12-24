#!/usr/bin/env bash
# The sim inputs of a full rerun (docs/SPEC.md §7, "Weekly rerun"): what a rerun of every spec in .github/sim-specs.txt
# was made from, so weekly-rerun.sh can tell whether anything changed since. Sourced by weekly-rerun.sh and
# rerun-follow.sh; run directly it prints the record for Prepped's main (PREPPED_REF overrides).
#
# A record is five "key value" lines (lines starting with # are notes, not compared):
#   upstream    the wowsims/forever tag the rerun runs on: SIM_UPSTREAM (the weekly gate's tag, upstream-gate.sh)
#               or UPSTREAM_TAG, the pin
#   prepped-sim a hash of the code and data that change results: every package cmd/prepped-sim imports (followed
#               through its imports), go.mod, go.sum and the prepped-sim action (it turns a spec's line into flags);
#               test files, testdata and Markdown left out, so docs-only and test-only changes don't count. A hash of
#               blob IDs, so it is the same for any commit with that content. Plus .github/sim-specs.txt's
#               non-comment, non-blank lines, so comment edits there don't count either. The pin (UPSTREAM_TAG and
#               go.mod's wowsims/forever line) is left out: upstream says which tag ran, so merging a bump PR to a
#               tag the weekly run already simmed starts no second rerun.
#   items       a hash of the blob IDs of Prepped's item data and stat weights (PreppedData_<Class>/Data.lua and
#               Weights.lua, all nine classes) at PREPPED_REF: new item data changes every run's candidates
#   raidloot    the blob ID of Prepped's raid loot (Prepped/data/RaidLoot.lua) at PREPPED_REF: a new raid changes it
#   export      a hash of the blob IDs of Prepped's export side at PREPPED_REF, which decides every run's candidates:
#               tools/sim_export.lua, tools/simexport_lib.lua and the data files the export loads (Prepped/data/*.lua:
#               Excluded, Overrides, Lists, Sources, Weights, ...), less RaidLoot.lua (its own part) and the sim's own
#               output (data/sim/, SimRankings.lua), which every rerun changes. Prepped's addon code (Core.lua, UI.lua,
#               ...) is left out: it churns daily, and its candidate logic changes come with a data or export change
#               or a Prepped PR that asks for a rerun by hand.
# In a PR body or comment the record sits in a ```sim-inputs fenced block, visible to a reviewer.
#
#   PREPPED_REPO  Prepped (default JustinWhittecar/prepped), read with GH_TOKEN
#   SIM_DIR       the prepped-sim checkout (default: this script's repo)
set -euo pipefail

# shellcheck disable=SC2034 # read by the scripts that source this
SIM_INPUT_KEYS="upstream prepped-sim items raidloot export"

# The prepped-sim paths whose content changes results, one per line.
sim_input_paths() {
    local dir=${SIM_DIR:-$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)}
    local module pkg seen=" " queue="cmd/prepped-sim" f
    module=$(awk '$1 == "module" {print $2; exit}' "$dir/go.mod")
    while [ -n "$queue" ]; do
        read -r pkg queue <<< "$queue"
        case "$seen" in *" $pkg "*) continue ;; esac
        [ -d "$dir/$pkg" ] || { echo "sim-inputs: $pkg is imported but not a directory" >&2; return 1; }
        seen="$seen$pkg "
        for f in "$dir/$pkg"/*.go; do
            case "$f" in *_test.go) continue ;; esac
            queue="$queue $(grep -o "\"$module/[A-Za-z0-9_/.-]*\"" "$f" | tr -d '"' | sed "s|^$module/||" | tr '\n' ' ')"
        done
        queue=${queue# }
    done
    # shellcheck disable=SC2086 # one word per package
    printf '%s\n' $seen go.mod go.sum .github/actions/prepped-sim | LC_ALL=C sort
}

sim_code_hash() {
    local dir=${SIM_DIR:-$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)}
    local paths
    paths=$(sim_input_paths) || return 1
    {
        # shellcheck disable=SC2086 # one word per path
        git -C "$dir" ls-tree -r HEAD -- $paths |
            awk -F'\t' '$2 !~ /(_test\.go|\.md)$/ && $2 !~ /(^|\/)testdata\// && $2 != "go.mod"'
        # go.mod by content, less the pin line ("require github.com/wowsims/forever v..." or inside a require block).
        echo "go.mod:"
        git -C "$dir" show HEAD:go.mod | tr -d '\r' | grep -Ev '^[[:space:]]*(require[[:space:]]+)?github\.com/wowsims/forever[[:space:]]+v' || true
        echo "sim-specs.txt:"
        git -C "$dir" show HEAD:.github/sim-specs.txt | tr -d '\r' | grep -v '^[[:space:]]*#' | grep -v '^[[:space:]]*$' || true
    } | sha256sum | cut -c1-16
}

# The export part: "path blob" for each export file at Prepped's ref, hashed; empty if either listing fails.
prepped_export_hash() {
    local repo=$1 ref=$2 tools data
    tools=$(gh api "repos/$repo/contents/tools?ref=$ref" \
        --jq '.[] | select(.path == "tools/sim_export.lua" or .path == "tools/simexport_lib.lua") | "\(.path) \(.sha)"') || return 0
    data=$(gh api "repos/$repo/contents/Prepped/data?ref=$ref" \
        --jq '.[] | select(.type == "file" and (.path | endswith(".lua")) and .path != "Prepped/data/RaidLoot.lua" and .path != "Prepped/data/SimRankings.lua") | "\(.path) \(.sha)"') || return 0
    [ "$(grep -c . <<< "$tools")" = 2 ] || { echo "sim-inputs: tools/sim_export.lua or simexport_lib.lua missing at $ref" >&2; return 0; }
    [ -n "$data" ] || return 0
    printf '%s\n%s\n' "$tools" "$data" | LC_ALL=C sort | sha256sum | cut -c1-16
}

# The items part: "path blob" for each class's Data.lua and Weights.lua at Prepped's commit, hashed; empty (and said why)
# unless all nine classes have both.
prepped_items_hash() {
    local repo=$1 commit=$2 files n
    files=$(gh api "repos/$repo/git/trees/$commit?recursive=1" \
        --jq 'if .truncated then empty else .tree[] | select(.path | test("^PreppedData_[A-Za-z]+/(Data|Weights)[.]lua$")) | "\(.path) \(.sha)" end') || return 0
    n=$(grep -c . <<< "$files" || true)
    [ "$n" = 18 ] || { echo "sim-inputs: $n PreppedData_<Class> files in $repo at $commit, want 18 (nine classes)" >&2; return 0; }
    LC_ALL=C sort <<< "$files" | sha256sum | cut -c1-16
}

# The record for Prepped at PREPPED_REF (default main), notes included.
sim_inputs() {
    local repo=${PREPPED_REPO:-JustinWhittecar/prepped} ref=${PREPPED_REF:-main}
    local dir=${SIM_DIR:-$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)}
    local upstream code items raidloot exphash prepped_commit
    upstream=${SIM_UPSTREAM:-$(tr -d '[:space:]' < "$dir/UPSTREAM_TAG")}
    code=$(sim_code_hash)
    prepped_commit=$(gh api "repos/$repo/commits/$ref" --jq .sha) || { echo "sim-inputs: can't read $repo at $ref" >&2; return 1; }
    items=$(prepped_items_hash "$repo" "$prepped_commit")
    raidloot=$(gh api "repos/$repo/contents/Prepped/data/RaidLoot.lua?ref=$ref" --jq .sha) || raidloot= # gh prints a failed read's error body
    exphash=$(prepped_export_hash "$repo" "$ref")
    for v in "$upstream" "$code" "$items" "$raidloot" "$exphash"; do
        [ -n "$v" ] || { echo "sim-inputs: a part came back empty" >&2; return 1; }
    done
    printf 'upstream %s\nprepped-sim %s\nitems %s\nraidloot %s\nexport %s\n' "$upstream" "$code" "$items" "$raidloot" "$exphash"
    printf '# prepped-sim %s, %s %s at %s\n' "$(git -C "$dir" rev-parse --short HEAD)" "$repo" "$ref" "${prepped_commit:0:12}"
}

# The last ```sim-inputs block in the text on stdin (a PR body then its comments), or nothing.
last_record() {
    tr -d '\r' | awk '
        /^```sim-inputs[[:space:]]*$/ { inb = 1; cur = ""; next }
        inb && /^```/ { inb = 0; last = cur; found = 1; next }
        inb { cur = cur $0 "\n" }
        END { if (found) printf "%s", last }'
}

# The value of key $1 in the record on stdin.
record_get() { awk -v k="$1" '$1 == k { print $2; exit }'; }

# A record wrapped for a PR body or comment.
record_block() {
    # shellcheck disable=SC2016 # backticks are Markdown
    printf '```sim-inputs\n%s\n```\n' "$1"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
    sim_inputs
fi
