#!/usr/bin/env bash
# The weekly run's upstream gate (docs/SPEC.md §7, "Weekly rerun"; owner 2026-12-13: prepped-sim follows the latest
# wowsims/forever release, moved up on Tuesdays only). Run by .github/workflows/weekly-rerun.yml's gate job, once per
# Tuesday pass; nothing else checks or moves to a new tag mid-week.
#
# It lists wowsims/forever's vX.Y.Z tags newer than the pin (UPSTREAM_TAG), newest first, and for each (at most
# MAX_TRIES) checks prepped-sim out against it as CI does (test.yml): upstream at the tag in ../src/forever, its Go
# protos generated, go.mod and UPSTREAM_TAG moved to the tag, then gofmt, go vet and go test, then Prepped's item data
# from the tag's db.json (item-data.sh: a tag that lost items fails), written nowhere that stays. The first tag that passes
# is the week's tag; with none passing (or none newer) the week stays on the pin. The checkout's go.mod and
# UPSTREAM_TAG are put back either way.
#
# Outputs ("key=value" lines to GITHUB_OUTPUT, or stdout):
#   tag       the tag this week's sims run on
#   newest    the newest tag upstream (the pin when none is newer)
#   failures  one line per tag that failed, newest first ("v1.0.60: go test"), multi-line; empty when none did
#
#   SIM_DIR       the prepped-sim checkout (default: this script's repo); upstream goes to $SIM_DIR/../src/forever
#   PREPPED_DIR   Prepped's main, whose generator and current item data the item check uses
#   MAX_TRIES     most tags to check (default 3: a check is ~15 min on a runner)
#   LOG_DIR       where each tag's check log goes (default a temp dir); the workflow uploads it
#   FX_TAGS       TEST ONLY: the upstream tag list, one per line, in place of git ls-remote
#   GATE_CHECK    TEST ONLY: a command run as "$GATE_CHECK <tag>" in place of the real checkout and checks
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SIM_DIR=${SIM_DIR:-$(git -C "$here" rev-parse --show-toplevel)}
MAX_TRIES=${MAX_TRIES:-3}
LOG_DIR=${LOG_DIR:-$(mktemp -d)}
[ -n "${GATE_CHECK:-}" ] || : "${PREPPED_DIR:?}"
mkdir -p "$LOG_DIR"
upstream_dir="$SIM_DIR/../src/forever"

pinned=$(tr -d '[:space:]' < "$SIM_DIR/UPSTREAM_TAG")
if [ -n "${FX_TAGS+x}" ]; then
    tags=$FX_TAGS
else
    tags=$(git ls-remote --tags --refs https://github.com/wowsims/forever.git 'refs/tags/v*' | sed 's|.*refs/tags/||')
fi
# vX.Y.Z only, newest first; the pin itself sorts in so "newer" is a plain cut.
sorted=$(printf '%s\n%s\n' "$tags" "$pinned" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -Vu -r)
newest=$(head -n1 <<< "$sorted")
newer=$(awk -v p="$pinned" '$0 == p { exit } { print }' <<< "$sorted")

# The real check of one tag, as test.yml does it. Prints the step that failed, if one did.
check() {
    local tag=$1 log="$LOG_DIR/$1.log" step=
    cp "$SIM_DIR/go.mod" "$LOG_DIR/go.mod.keep"
    cp "$SIM_DIR/UPSTREAM_TAG" "$LOG_DIR/UPSTREAM_TAG.keep"
    {
        rm -rf "$upstream_dir"
        git clone --quiet --depth 1 --branch "$tag" https://github.com/wowsims/forever.git "$upstream_dir" || step="upstream checkout"
        [ -n "$step" ] || make -C "$upstream_dir" sim/core/proto/api.pb.go || step="upstream protos"
        if [ -z "$step" ]; then
            cd "$SIM_DIR"
            go mod edit -require="github.com/wowsims/forever@$tag" && echo "$tag" > UPSTREAM_TAG || step="pin edit"
            [ -n "$step" ] || [ -z "$(gofmt -l .)" ] || step="gofmt"
            [ -n "$step" ] || go vet --tags=with_db ./... || step="go vet"
            [ -n "$step" ] || go test -count=1 --tags=with_db ./... || step="go test"
            [ -n "$step" ] || DB_JSON="$upstream_dir/assets/database/db.json" "$here/item-data.sh" "$tag" "$(mktemp -d)" ||
                step="Prepped's item data"
        fi
    } > "$log" 2>&1 || step=${step:-"check"}
    cp "$LOG_DIR/go.mod.keep" "$SIM_DIR/go.mod"
    cp "$LOG_DIR/UPSTREAM_TAG.keep" "$SIM_DIR/UPSTREAM_TAG"
    if [ -n "$step" ]; then
        echo "$step"
        return 1
    fi
}

tag=$pinned failures= tries=0
while IFS= read -r t; do
    [ -n "$t" ] || continue
    [ "$tries" -lt "$MAX_TRIES" ] || { failures+="(stopped after $MAX_TRIES tags: older ones not checked)"$'\n'; break; }
    tries=$((tries + 1))
    echo "Checking prepped-sim against wowsims/forever $t" >&2
    if [ -n "${GATE_CHECK:-}" ]; then
        step=$($GATE_CHECK "$t") && ok=true || ok=false
    else
        step=$(check "$t") && ok=true || ok=false
    fi
    if [ "$ok" = true ]; then
        tag=$t
        break
    fi
    failures+="$t: ${step:-check} failed"$'\n'
done <<< "$newer"

{
    echo "tag=$tag"
    echo "newest=$newest"
    echo "failures<<GATE_EOF"
    printf '%s' "$failures"
    echo "GATE_EOF"
} >> "${GITHUB_OUTPUT:-/dev/stdout}"
echo "Week's upstream: $tag (pinned $pinned, newest $newest)" >&2
