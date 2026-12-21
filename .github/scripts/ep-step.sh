#!/usr/bin/env bash
# run.yml's "Stat weights (EP)" step (prepped#271 Phase 1): build cmd/ep, run it for the spec, leave $RUN/inputs/ep.json
# for the stage that finishes the run. A failure (build, error, or LIMIT passed) leaves no ep.json, adds a section to
# the job summary with the reason, and exits non-zero; the step is continue-on-error, so the run goes on without EP.
# Run from the prepped-sim checkout.
#
#   RUN                  the run folder (inputs/consumables.json; writes inputs/ep.json and ep.txt)
#   SPEC                 the Prepped spec
#   PRESET               TEST ONLY: check against this upstream preset instead of the spec's own
#   LIMIT                stop after this long (default 12m; it took 16 s to 3.6 min per spec)
#   EP_CMD               TEST ONLY: a command to run in place of the built cmd/ep
#   GITHUB_WORKSPACE     where src/forever is
#   GITHUB_STEP_SUMMARY  the job summary
set -uo pipefail
: "${RUN:?}" "${SPEC:?}" "${GITHUB_WORKSPACE:?}" "${GITHUB_STEP_SUMMARY:?}"
LIMIT=${LIMIT:-12m}
out="$RUN/inputs/ep.json" log="$RUN/ep.txt"
rm -f "$out"
: > "$log"

args=(-spec "$SPEC" -upstream "$GITHUB_WORKSPACE/src/forever" -consumables "$RUN/inputs/consumables.json"
    -out "$out" -summary "$GITHUB_STEP_SUMMARY")
if [ -n "${PRESET:-}" ]; then
    args+=(-preset "$PRESET")
    echo "::warning::TEST ONLY: EP checked against $PRESET, not the spec's own preset"
fi

start=$(date +%s)
status=0
if [ -n "${EP_CMD:-}" ]; then
    cmd=("$EP_CMD")
else
    cmd=("$RUN/bin/ep")
    # with_db: as prepped-sim's own build (the item database).
    go build --tags=with_db -o "$RUN/bin/ep" ./cmd/ep 2>&1 | tee -a "$log" || status=$?
fi
if [ "$status" -eq 0 ]; then
    timeout "$LIMIT" "${cmd[@]}" "${args[@]}" 2>&1 | tee -a "$log" || status=$?
fi
echo "ep: wall $(($(date +%s) - start))s, exit $status" | tee -a "$log"
[ "$status" -ne 0 ] || exit 0

rm -f "$out" # never half of one
why="exit $status"
[ "$status" -ne 124 ] || why="stopped after $LIMIT"
echo "::warning::$SPEC: no stat weights (EP) in this run ($why); its rankings are not affected"
{
    echo "### EP: $SPEC failed"
    echo
    echo "No stat weights in this run ($why). Its rankings are not affected. Last lines:"
    echo
    echo '```'
    tail -n 15 "$log" | cut -c1-400
    echo '```'
    echo
} >> "$GITHUB_STEP_SUMMARY"
exit "$status"
