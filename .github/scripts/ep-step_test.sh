#!/usr/bin/env bash
# Tests ep-step.sh with stand-ins for cmd/ep: a good run, a skipped spec, an error, a hang.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
bad() { echo "FAIL: $*"; fails=$((fails + 1)); }

# fake <name> <body>: a stand-in for cmd/ep; $out is its -out.
fake() {
    printf '#!/usr/bin/env bash\nout=; while [ $# -gt 0 ]; do [ "$1" = -out ] && out=$2; shift; done\n%s\n' "$2" > "$tmp/$1"
    chmod +x "$tmp/$1"
}
# step <name> [LIMIT]: runs the step on that stand-in; sets status, $run and $summary.
step() {
    run="$tmp/run-$1" summary="$tmp/summary-$1"
    mkdir -p "$run/inputs" "$run/bin"
    echo stale > "$run/inputs/ep.json"
    : > "$summary"
    status=0
    RUN="$run" SPEC="Druid FERAL_CAT" EP_CMD="$tmp/$1" LIMIT="${2:-1m}" GITHUB_WORKSPACE="$tmp" \
        GITHUB_STEP_SUMMARY="$summary" "$here/ep-step.sh" > "$tmp/log-$1" 2>&1 || status=$?
}

fake good 'echo "{}" > "$out"'
step good
[ "$status" -eq 0 ] || bad "good: exit $status"
[ "$(cat "$run/inputs/ep.json")" = "{}" ] || bad "good: ep.json isn't this run's"
[ ! -s "$summary" ] || bad "good: the summary says it failed"

fake skipped 'echo "no EP (healer)"'
step skipped
[ "$status" -eq 0 ] || bad "skipped: exit $status"
[ ! -e "$run/inputs/ep.json" ] || bad "skipped: a stale ep.json is left"

fake broken 'echo half > "$out"; echo "ep: reference StatStrength has weight 0" >&2; exit 1'
step broken
[ "$status" -eq 1 ] || bad "broken: exit $status, want 1"
[ ! -e "$run/inputs/ep.json" ] || bad "broken: ep.json is left for the run to emit"
grep -q "EP: Druid FERAL_CAT failed" "$summary" || bad "broken: not in the job summary"
grep -q "reference StatStrength has weight 0" "$summary" || bad "broken: the summary doesn't say why"

fake hangs 'sleep 30'
step hangs 1s
[ "$status" -eq 124 ] || bad "hangs: exit $status, want 124"
grep -q "stopped after 1s" "$summary" || bad "hangs: the summary doesn't say it was stopped"

[ "$fails" -eq 0 ] || exit 1
echo "ep-step.sh: all tests passed"
