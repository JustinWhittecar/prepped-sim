#!/usr/bin/env bash
# run.yml's "Set bonus and item effect worths" step (prepped#271 Phase 4), built as ep-step.sh is: build cmd/worth, run
# it for the spec, leave $RUN/inputs/worth.json for the stage that finishes the run. A failure (build, error, or LIMIT
# passed) leaves no worth.json, adds a section to the job summary with the reason, and exits non-zero; the step is
# continue-on-error, so the run goes on without them. Run from the prepped-sim checkout.
#
#   RUN                  the run folder (inputs/candidates.json, raid_candidates.json when there is one,
#                        consumables.json; writes inputs/worth.json and worth.txt)
#   SPEC                 the Prepped spec
#   LIMIT                stop after this long (default 9m; cmd/worth itself stops measuring after 5 and writes what it has)
#   WORTH_CMD            TEST ONLY: a command to run in place of the built cmd/worth
#   GITHUB_WORKSPACE     where src/forever is
#   GITHUB_STEP_SUMMARY  the job summary
set -uo pipefail
: "${RUN:?}" "${SPEC:?}" "${GITHUB_WORKSPACE:?}" "${GITHUB_STEP_SUMMARY:?}"
LIMIT=${LIMIT:-9m}
out="$RUN/inputs/worth.json" log="$RUN/worth.txt"
rm -f "$out"
: > "$log"

candidates="$RUN/inputs/candidates.json"
[ ! -f "$RUN/inputs/raid_candidates.json" ] || candidates="$candidates,$RUN/inputs/raid_candidates.json"
args=(-spec "$SPEC" -upstream "$GITHUB_WORKSPACE/src/forever" -consumables "$RUN/inputs/consumables.json"
    -candidates "$candidates" -out "$out")

start=$(date +%s)
status=0
if [ -n "${WORTH_CMD:-}" ]; then
    cmd=("$WORTH_CMD")
else
    cmd=("$RUN/bin/worth")
    # with_db: as prepped-sim's own build (the item database).
    go build --tags=with_db -o "$RUN/bin/worth" ./cmd/worth 2>&1 | tee -a "$log" || status=$?
fi
if [ "$status" -eq 0 ]; then
    timeout "$LIMIT" "${cmd[@]}" "${args[@]}" 2>&1 | tee -a "$log" || status=$?
fi
[ -n "${WORTH_CMD:-}" ] || rm -f "$RUN/bin/worth" # every later job downloads the run folder; none runs it
echo "worth: wall $(($(date +%s) - start))s, exit $status" | tee -a "$log"
[ "$status" -ne 0 ] || exit 0

rm -f "$out" # never half of one
why="exit $status"
[ "$status" -ne 124 ] || why="stopped after $LIMIT"
echo "::warning::$SPEC: no set bonus or item effect worths in this run ($why); its rankings are not affected"
{
    echo "### Set and effect worths: $SPEC failed"
    echo
    echo "None in this run ($why). Its rankings are not affected. Last lines:"
    echo
    echo '```'
    tail -n 15 "$log" | cut -c1-400
    echo '```'
    echo
} >> "$GITHUB_STEP_SUMMARY"
exit "$status"
