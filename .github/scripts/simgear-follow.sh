#!/usr/bin/env bash
# One pass of .github/workflows/simgear-follow.yml: when Prepped has an open SimGear update PR (simgear/<version>,
# opened by Prepped's simgear-watch.yml), rerun every spec in SPECS on that branch, MAX at a time, with each spec's sim
# PR going into the simgear branch, so the one SimGear PR ends up holding the new SimGear data and the sim rankings
# made from it. Each pass: merge the sim PRs that landed in the branch, dispatch specs until MAX runs are going, and
# once every spec is in, say so on the SimGear PR. Never touches main: merging the SimGear PR stays the owner's.
#
#   REPO          Prepped (JustinWhittecar/prepped)
#   SPECS         the spec list (.github/sim-specs.txt)
#   MAX           most run.yml runs going at once (any branch, manual ones included)
#   GH_TOKEN      this repo's token: read Prepped (public), list and dispatch run.yml
#   PREPPED_TOKEN Prepped's PAT (contents + pull requests): merge sim PRs into the simgear branch, comment
#   DRY_RUN       true: report what it would do, change nothing
#   FINISHED_RUN  a run.yml run that started this pass from its last job: counted as ended, not active
#   FINISHED_OK   true when that run's handoff succeeded (success), else it counts as failed
#   SUMMARY       where the pass's report goes (GITHUB_STEP_SUMMARY), default stdout
set -euo pipefail
: "${REPO:?}" "${SPECS:?}" "${MAX:?}" "${GH_TOKEN:?}"
DRY_RUN=${DRY_RUN:-false}
SUMMARY=${SUMMARY:-/dev/stdout}
say() { echo "$*"; echo "$*" >> "$SUMMARY"; }
act() { if [ "$DRY_RUN" = true ]; then echo "(dry run) $*"; else "$@"; fi; }

pr=$(gh pr list -R "$REPO" --state open --limit 50 --json number,headRefName,createdAt \
    --jq '[.[] | select(.headRefName | startswith("simgear/"))] | sort_by(.createdAt) | last // empty | "\(.number) \(.headRefName)"')
if [ -z "$pr" ]; then say "No open SimGear update PR in $REPO: nothing to do."; exit 0; fi
read -r number branch <<< "$pr"
say "### SimGear update $REPO#$number ($branch)"

# 1. Sim PRs that landed in the branch: merge them (the quick runs open drafts; ready them first).
if [ -n "${PREPPED_TOKEN:-}" ]; then
    while IFS=$'\t' read -r n draft; do
        [ -n "$n" ] || continue
        if [ "$draft" = true ]; then GH_TOKEN=$PREPPED_TOKEN act gh pr ready "$n" -R "$REPO"; fi
        if GH_TOKEN=$PREPPED_TOKEN act gh pr merge "$n" -R "$REPO" --merge; then
            say "- merged sim PR #$n into $branch"
        else
            say "- **sim PR #$n won't merge into $branch** (conflict?): left open"
        fi
    done < <(GH_TOKEN=$PREPPED_TOKEN gh pr list -R "$REPO" --state open --base "$branch" --limit 50 \
        --json number,isDraft,headRefName --jq '.[] | select(.headRefName | startswith("sim/")) | [.number, .isDraft] | @tsv')
else
    say "- no PREPPED_TOKEN: sim PRs into $branch are left for a person to merge"
fi

# 2. Dispatch. A spec counts as started once any run.yml run is titled "<spec> @ <branch>" (run.yml's run-name),
# whatever became of it: a failed run is reported, not retried, so a broken spec can't loop.
runs=$(gh run list -w run.yml --limit 500 --json displayTitle,status,conclusion,databaseId)
if [ -n "${FINISHED_RUN:-}" ]; then
    outcome=failure; [ "${FINISHED_OK:-}" = true ] && outcome=success
    runs=$(jq --argjson id "$FINISHED_RUN" --arg c "$outcome" \
        'map(if .databaseId == $id then .status = "completed" | .conclusion = $c else . end)' <<< "$runs")
fi
active=$(jq '[.[] | select(.status != "completed")] | length' <<< "$runs")
total=0 done_ok=0 running=0 failed=0 dispatched=0 waiting=0
while IFS= read -r line; do
    case "$line" in ''|'#'*) continue ;; esac
    spec=${line%%|*}; extra=${line#*|}; [ "$extra" = "$line" ] && extra=
    total=$((total + 1))
    title="$spec @ $branch"
    run=$(jq -c --arg t "$title" '[.[] | select(.displayTitle == $t)] | first // empty' <<< "$runs")
    if [ -n "$run" ]; then
        status=$(jq -r .status <<< "$run"); conclusion=$(jq -r .conclusion <<< "$run")
        if [ "$status" != completed ]; then running=$((running + 1))
        elif [ "$conclusion" = success ]; then done_ok=$((done_ok + 1))
        else failed=$((failed + 1)); say "- **$spec: run $(jq -r .databaseId <<< "$run") ended $conclusion** (not retried; re-dispatch run.yml by hand)"
        fi
        continue
    fi
    if [ "$active" -ge "$MAX" ]; then waiting=$((waiting + 1)); continue; fi
    args=(-f "spec=$spec" -f "prepped_ref=$branch" -f "prepped_base=$branch")
    for kv in $extra; do args+=(-f "$kv"); done
    act gh workflow run run.yml --ref main "${args[@]}"
    say "- dispatched $spec"
    active=$((active + 1)) dispatched=$((dispatched + 1))
done < "$SPECS"
say ""
say "$total specs: $done_ok done, $running running, $dispatched dispatched now, $waiting waiting (most $MAX runs at once), $failed failed."

# 3. All in: one comment on the SimGear PR (marked, so it's said once).
open_sims=0
if [ -n "${PREPPED_TOKEN:-}" ]; then
    open_sims=$(GH_TOKEN=$PREPPED_TOKEN gh pr list -R "$REPO" --state open --base "$branch" --limit 50 \
        --json headRefName --jq '[.[] | select(.headRefName | startswith("sim/"))] | length')
fi
if [ $((done_ok + failed)) -eq "$total" ] && [ "$open_sims" -eq 0 ] && [ -n "${PREPPED_TOKEN:-}" ]; then
    marker="<!-- simgear-follow: sims done -->"
    if ! GH_TOKEN=$PREPPED_TOKEN gh pr view "$number" -R "$REPO" --json comments --jq '.comments[].body' | grep -qF "$marker"; then
        failures=
        if [ "$failed" -gt 0 ]; then failures=", **$failed failed** (see the simgear-follow run summary)"; fi
        body="$marker
Sim reruns for $branch are in: $done_ok of $total specs merged into this branch$failures. Ready for review and the in-game check."
        GH_TOKEN=$PREPPED_TOKEN act gh pr comment "$number" -R "$REPO" --body "$body"
        say "Commented on $REPO#$number: sims done."
    fi
fi
