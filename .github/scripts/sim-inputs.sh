#!/usr/bin/env bash
# The sim inputs of a full rerun (docs/SPEC.md §7, "Weekly rerun"): what a rerun of every spec in .github/sim-specs.txt
# was made from, so weekly-rerun.sh can tell whether anything changed since. Sourced by weekly-rerun.sh and
# simgear-follow.sh; run directly it prints the record for Prepped's main (PREPPED_REF overrides).
#
# A record is four "key value" lines (lines starting with # are notes, not compared):
#   upstream    UPSTREAM_TAG, the pinned wowsims/forever tag
#   prepped-sim a hash of the code and data that change results: every package cmd/prepped-sim imports (followed
#               through its imports), go.mod, go.sum, UPSTREAM_TAG, .github/sim-specs.txt and the prepped-sim action
#               (it turns a spec's line into flags); test files, testdata and Markdown left out, so docs-only and
#               test-only changes don't count. A hash of blob IDs, so it is the same for any commit with that content.
#   simgear     Prepped's SimGear pin (tools/simgear-pin.txt) at PREPPED_REF
#   raidloot    the blob ID of Prepped's raid loot (Prepped/data/RaidLoot.lua) at PREPPED_REF: a new raid changes it
# In a PR body or comment the record sits in a ```sim-inputs fenced block, visible to a reviewer.
#
#   PREPPED_REPO  Prepped (default JustinWhittecar/prepped), read with GH_TOKEN
#   SIM_DIR       the prepped-sim checkout (default: this script's repo)
set -euo pipefail

# shellcheck disable=SC2034 # read by the scripts that source this
SIM_INPUT_KEYS="upstream prepped-sim simgear raidloot"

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
    printf '%s\n' $seen go.mod go.sum UPSTREAM_TAG .github/sim-specs.txt .github/actions/prepped-sim | LC_ALL=C sort
}

sim_code_hash() {
    local dir=${SIM_DIR:-$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)}
    local paths
    paths=$(sim_input_paths) || return 1
    # shellcheck disable=SC2086 # one word per path
    git -C "$dir" ls-tree -r HEAD -- $paths |
        awk -F'\t' '$2 !~ /(_test\.go|\.md)$/ && $2 !~ /(^|\/)testdata\//' |
        sha256sum | cut -c1-16
}

# The record for Prepped at PREPPED_REF (default main), notes included.
sim_inputs() {
    local repo=${PREPPED_REPO:-JustinWhittecar/prepped} ref=${PREPPED_REF:-main}
    local dir=${SIM_DIR:-$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)}
    local upstream code simgear raidloot prepped_commit
    upstream=$(tr -d '[:space:]' < "$dir/UPSTREAM_TAG")
    code=$(sim_code_hash)
    simgear=$(gh api "repos/$repo/contents/tools/simgear-pin.txt?ref=$ref" --jq .content | base64 -d |
        grep -v '^[[:space:]]*#' | grep -m1 . | tr -d '[:space:]')
    raidloot=$(gh api "repos/$repo/contents/Prepped/data/RaidLoot.lua?ref=$ref" --jq .sha)
    prepped_commit=$(gh api "repos/$repo/commits/$ref" --jq .sha)
    for v in "$upstream" "$code" "$simgear" "$raidloot"; do
        [ -n "$v" ] || { echo "sim-inputs: a part came back empty" >&2; return 1; }
    done
    printf 'upstream %s\nprepped-sim %s\nsimgear %s\nraidloot %s\n' "$upstream" "$code" "$simgear" "$raidloot"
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
