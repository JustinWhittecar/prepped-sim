#!/usr/bin/env bash
# Spec §9: the previous run the change report compares against. Finds the last successful run of run.yml on BRANCH
# whose artifact for this spec (prepped-sim-<SLUG>-<run ID>) still holds out/run.json, and writes that run.json and a
# line naming its run to DEST. PREVIOUS_RUN (a run ID, any branch) names it instead, and must have one. With none
# found, DEST gets nothing and the report says "First run".
#
# Environment:
#   GH_TOKEN     a token with actions: read on REPO
#   REPO         owner/name of prepped-sim
#   BRANCH       the branch whose runs to search
#   SLUG         the spec's artifact slug, druid_feral_cat
#   CURRENT_RUN  this run's ID, never its own previous run
#   PREVIOUS_RUN optional: the run ID to compare against
#   DEST         directory for run.json and source.txt
set -euo pipefail

: "${REPO:?}" "${BRANCH:?}" "${SLUG:?}" "${CURRENT_RUN:?}" "${DEST:?}"
mkdir -p "$DEST"
tmp="$(mktemp -d)"

# take <run ID>: that run's run.json into DEST; fails (status 1) if the run has no unexpired artifact with one.
take() {
    local id="$1" name aid
    name="prepped-sim-$SLUG-$id"
    aid="$(gh api "repos/$REPO/actions/runs/$id/artifacts" \
        --jq ".artifacts[] | select(.name == \"$name\" and (.expired | not)) | .id" | head -n 1)" || return 1
    [ -n "$aid" ] || return 1
    gh api "repos/$REPO/actions/artifacts/$aid/zip" > "$tmp/a.zip" || return 1
    unzip -p "$tmp/a.zip" out/run.json > "$tmp/run.json" 2> /dev/null || return 1
    jq -e 'type == "array" and length > 0' "$tmp/run.json" > /dev/null || return 1
    mv "$tmp/run.json" "$DEST/run.json"
    echo "run $id ($GITHUB_SERVER_URL/$REPO/actions/runs/$id), artifact $name" > "$DEST/source.txt"
}

if [ -n "${PREVIOUS_RUN:-}" ]; then
    if ! take "$PREVIOUS_RUN"; then
        echo "::error::previous_run $PREVIOUS_RUN has no unexpired artifact prepped-sim-$SLUG-$PREVIOUS_RUN with out/run.json"
        exit 1
    fi
else
    ids="$(gh run list -R "$REPO" --workflow run.yml --branch "$BRANCH" --status success --limit 100 \
        --json databaseId --jq '.[].databaseId')"
    for id in $ids; do
        [ "$id" != "$CURRENT_RUN" ] || continue
        if take "$id"; then break; fi
    done
fi

if [ -f "$DEST/run.json" ]; then
    echo "previous: $(cat "$DEST/source.txt")"
else
    echo "previous: none (no successful run of $SLUG on $BRANCH with out/run.json): the report has nothing to compare"
fi
