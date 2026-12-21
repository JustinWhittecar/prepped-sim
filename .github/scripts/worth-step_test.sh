#!/usr/bin/env bash
# Tests worth-step.sh with stand-ins for cmd/worth: a good run (with and without a raid case), a skipped spec, an error,
# a hang.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
bad() { echo "FAIL: $*"; fails=$((fails + 1)); }

# fake <name> <body>: a stand-in for cmd/worth; $out is its -out, $cands its -candidates.
fake() {
    printf '#!/usr/bin/env bash\nout= cands=; while [ $# -gt 0 ]; do case "$1" in -out) out=$2 ;; -candidates) cands=$2 ;; esac; shift; done\n%s\n' "$2" > "$tmp/$1"
    chmod +x "$tmp/$1"
}
# step <name> [LIMIT]: runs the step on that stand-in; sets status, $run and $summary.
step() {
    run="$tmp/run-$1" summary="$tmp/summary-$1"
    mkdir -p "$run/inputs" "$run/bin"
    echo stale > "$run/inputs/worth.json"
    : > "$summary"
    status=0
    RUN="$run" SPEC="Druid FERAL_CAT" WORTH_CMD="$tmp/$1" LIMIT="${2:-1m}" GITHUB_WORKSPACE="$tmp" \
        GITHUB_STEP_SUMMARY="$summary" "$here/worth-step.sh" > "$tmp/log-$1" 2>&1 || status=$?
}

fake good 'echo "$cands" > "$out"'
step good
[ "$status" -eq 0 ] || bad "good: exit $status"
[ "$(cat "$run/inputs/worth.json")" = "$run/inputs/candidates.json" ] || bad "good: read $(cat "$run/inputs/worth.json")"
[ ! -s "$summary" ] || bad "good: the summary says it failed"
echo '[]' > "$run/inputs/raid_candidates.json"
step good
[ "$(cat "$run/inputs/worth.json")" = "$run/inputs/candidates.json,$run/inputs/raid_candidates.json" ] ||
    bad "good with a raid case: read $(cat "$run/inputs/worth.json")"

fake skipped 'echo "no worths (healer)"'
step skipped
[ "$status" -eq 0 ] || bad "skipped: exit $status"
[ ! -e "$run/inputs/worth.json" ] || bad "skipped: a stale worth.json is left"

fake broken 'echo half > "$out"; echo "worth: nothing could be measured" >&2; exit 1'
step broken
[ "$status" -eq 1 ] || bad "broken: exit $status, want 1"
[ ! -e "$run/inputs/worth.json" ] || bad "broken: worth.json is left for the run to emit"
grep -q "Set and effect worths: Druid FERAL_CAT failed" "$summary" || bad "broken: not in the job summary"
grep -q "nothing could be measured" "$summary" || bad "broken: the summary doesn't say why"

fake hangs 'sleep 30'
step hangs 1s
[ "$status" -eq 124 ] || bad "hangs: exit $status, want 124"
grep -q "stopped after 1s" "$summary" || bad "hangs: the summary doesn't say it was stopped"

[ "$fails" -eq 0 ] || exit 1
echo "worth-step.sh: all tests passed"
