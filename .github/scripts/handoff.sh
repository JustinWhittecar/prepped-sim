#!/usr/bin/env bash
# Spec §2 Handoff: open (or update) a PR against Prepped with a finished run's data/sim/<SPEC_KEY>.lua (its spec's file
# only; owner 2026-12-07: one file per spec) and its change report as the body. One rolling branch per spec, sim/<SPEC_KEY>, rebuilt from BASE plus the new file on every run and
# force-pushed, so a re-run updates the same PR. Nothing is opened when the file is byte-identical to BASE's. Never
# merges or approves.
#
# Environment:
#   GH_TOKEN        PREPPED_TOKEN: fine-grained PAT, REPO's Contents + Pull requests read/write. Never printed.
#   REPO            owner/name of Prepped
#   BASE            Prepped branch the PR goes into (main; owner 2026-12-07)
#   SPEC, SPEC_KEY  "Druid FERAL_CAT", FERAL_CAT
#   OUT             the run's out/ directory: data/sim/<SPEC_KEY>.lua, report.md, run.json
#   DEST            (optional) where the file goes in Prepped; default Prepped/data/sim/<SPEC_KEY>.lua, which
#                   Prepped/Prepped.toc must list, or the addon would never load it
#   RUN_URL, ARTIFACT_URL, ARTIFACT_NAME, K, EXHAUSTIVE, EXHAUSTIVE_SLOTS, PREPPED_COMMIT, SIM_COMMIT
#   ROW_ITEMS, ROWS  which items got per-slot rows (full, narrow) and how many per slot (#48)
#   EXHAUSTIVE_CHUNK, EP_PRESET, WARM_START, PREPPED_COMMIT, SIM_COMMIT and the others above: what the run was made from, written
#                   as the commit's "Sim-Run:" line, which skip-specs.py compares a later rerun with
#   GIT_URL         (tests) where to clone and push; default https://github.com/$REPO.git
#   SUMMARY         where to write the outcome in Markdown (the step summary); default /dev/null
#   WORK            scratch directory; default $RUNNER_TEMP/prepped (or a mktemp directory)
set -euo pipefail

: "${REPO:?}" "${BASE:?}" "${SPEC:?}" "${SPEC_KEY:?}" "${OUT:?}" "${RUN_URL:?}"
DEST="${DEST:-Prepped/data/sim/$SPEC_KEY.lua}"
TOC=Prepped/Prepped.toc
GIT_URL="${GIT_URL:-https://github.com/$REPO.git}"
SUMMARY="${SUMMARY:-/dev/null}"
WORK="${WORK:-${RUNNER_TEMP:-$(mktemp -d)}/prepped}"
HEAD_BRANCH="sim/$SPEC_KEY"
LIMIT=65536 # GitHub's limit on a PR body, in characters; the body is kept under it in bytes, which is stricter

fail() {
    echo "::error::$*"
    printf '### Handoff failed\n\n%s\n' "$*" >> "$SUMMARY"
    exit 1
}
token_fail() { fail "PREPPED_TOKEN missing/expired: $*"; }

OUT="$(cd "$OUT" && pwd)"
new="$OUT/data/sim/$SPEC_KEY.lua"
report="$OUT/report.md"
[ -s "$new" ] || fail "the run has no $new"
[ -f "$report" ] || fail "the run has no $report"
[ -f "$OUT/run.json" ] || fail "the run has no $OUT/run.json"

if [ -z "${GH_TOKEN:-}" ]; then
    token_fail "the secret PREPPED_TOKEN is not set in this repo (Settings > Secrets and variables > Actions). Set a fine-grained PAT scoped to $REPO with Contents and Pull requests read/write, or dispatch with open_pr=false."
fi
# Expired, revoked or not scoped to REPO: GitHub answers 401 or 404 here. gh prints no token in its errors.
if ! err="$(gh api "repos/$REPO" --jq .full_name 2>&1 > /dev/null)"; then
    token_fail "it can't read $REPO ($err). Renew the fine-grained PAT (scoped to $REPO, Contents + Pull requests read/write) and update the secret."
fi

# git gets the token from the environment at each request through this helper; the token is never in a command line,
# a URL or .git/config.
# shellcheck disable=SC2016 # $GH_TOKEN is expanded by git's helper shell, not here
helper='!f() { echo username=x-access-token; echo "password=$GH_TOKEN"; }; f'
g() { git -c credential.helper= -c credential.helper="$helper" "$@"; }

rm -rf "$WORK"
if ! g clone --quiet --depth 1 --branch "$BASE" "$GIT_URL" "$WORK" 2>&1; then
    fail "can't clone $REPO at branch '$BASE': the PR base must be a branch of $REPO (prepped_base, or prepped_ref when that is empty)"
fi
cd "$WORK"
base_sha="$(git rev-parse HEAD)"
# The toc lists each spec's file (a stub until its first run): a file it doesn't list would never load in the game.
toc_line="$(printf '%s' "${DEST#Prepped/}" | tr / '\\')"
if ! tr -d '\r' < "$TOC" | grep -qxF "$toc_line"; then
    fail "$BASE's $TOC doesn't list $toc_line, so the addon would never load this spec's data. Add the line (and a stub file) to Prepped first."
fi

if [ -f "$DEST" ] && cmp -s "$new" "$DEST"; then
    open="$(gh pr list -R "$REPO" --head "$HEAD_BRANCH" --state open --json url --jq '.[0].url // ""' 2>/dev/null || true)"
    msg="$DEST is byte-identical to $BASE's ($(git rev-parse --short HEAD)): no PR opened or updated."
    if [ -n "$open" ]; then
        msg="$msg An open PR from $HEAD_BRANCH still proposes an earlier run's data: $open (left as it is)."
    fi
    echo "::notice::$msg"
    printf '### Handoff\n\n%s\n' "$msg" >> "$SUMMARY"
    exit 0
fi

tag="$(jq -r '.[0].Provenance.UpstreamTag' "$OUT/run.json")"
seed="$(jq -r '.[0].Provenance.Seed' "$OUT/run.json")"
run_id="${RUN_URL##*/}"
artifact_name="${ARTIFACT_NAME:-the run artifact}"
artifact_url="${ARTIFACT_URL:-$RUN_URL}"
full=true
if [ "${EXHAUSTIVE:-false}" != true ] || [ "${EXHAUSTIVE_SLOTS:-0}" != 0 ]; then full=false; fi

mkdir -p "$(dirname "$DEST")"
cp "$new" "$DEST"
git checkout --quiet -B "$HEAD_BRANCH"
git add "$DEST"
export GIT_AUTHOR_NAME=JustinWhittecar GIT_COMMITTER_NAME=JustinWhittecar
export GIT_AUTHOR_EMAIL=132640557+JustinWhittecar@users.noreply.github.com
export GIT_COMMITTER_EMAIL="$GIT_AUTHOR_EMAIL"
sim_run="$(jq -cn --arg spec "$SPEC" --arg up "$tag" --arg p "${PREPPED_COMMIT:-}" --arg s "${SIM_COMMIT:-}" \
    --arg k "${K:-}" --arg ex "${EXHAUSTIVE:-}" --arg slots "${EXHAUSTIVE_SLOTS:-0}" --arg chunk "${EXHAUSTIVE_CHUNK:-}" \
    --arg rows "${ROWS:-}" --arg items "${ROW_ITEMS:-}" --arg preset "${EP_PRESET:-}" --arg warm "${WARM_START:-false}" \
    '{spec: $spec, upstream: $up, prepped: $p, sim: $s, args: {k: $k, exhaustive: $ex, exhaustive_slots: $slots,
      exhaustive_chunk: $chunk, rows: $rows, row_items: $items, ep_preset: $preset, warm_start: $warm}}')"
git commit --quiet -F - << EOF
Sim rankings: $SPEC_KEY from prepped-sim run $run_id

Regenerated $DEST by prepped-sim: upstream $tag, seed $seed, k ${K:-?}, exhaustive ${EXHAUSTIVE:-?}, rows ${ROWS:-?} ${ROW_ITEMS:-?}.
Run: $RUN_URL

Sim-Run: $sim_run
Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
EOF
if ! g push --quiet --force origin "HEAD:refs/heads/$HEAD_BRANCH" 2>&1; then
    token_fail "push of $HEAD_BRANCH to $REPO refused. The token needs Contents: read and write on $REPO."
fi

# The body: the run's facts, the owner's checklist, then the change report, cut at a line to stay under LIMIT.
head="$(mktemp)"
tail="$(mktemp)"
body="$(mktemp)"
{
    echo "Regenerated \`$DEST\` for **$SPEC** by prepped-sim. This PR's branch, \`$HEAD_BRANCH\`, is rebuilt from \`$BASE\` and force-pushed by every run of this spec, so a new run updates this PR."
    echo
    if [ "$full" = false ]; then
        echo "> [!WARNING]"
        echo "> Not a full search (exhaustive ${EXHAUSTIVE:-?}, exhaustive_slots ${EXHAUSTIVE_SLOTS:-0}): opened as a draft. Don't ship it as the release data unless that is intended."
        echo
    fi
    echo '| | |'
    echo '|---|---|'
    echo "| Run | $RUN_URL |"
    echo "| Spec | $SPEC |"
    echo "| Upstream tag | \`$tag\` |"
    echo "| Seed | $seed |"
    echo "| K | ${K:-?} |"
    echo "| Rows | ${ROWS:-?} per slot, ${ROW_ITEMS:-?} |"
    echo "| Exhaustive | $([ "${EXHAUSTIVE:-false}" = true ] && echo yes || echo no)$([ "${EXHAUSTIVE_SLOTS:-0}" != 0 ] && echo " (TEST ONLY: first ${EXHAUSTIVE_SLOTS} slots)") |"
    echo "| Exported from Prepped | \`${PREPPED_COMMIT:-?}\` (base \`$BASE\` was \`$base_sha\` when this was pushed) |"
    echo "| prepped-sim | \`${SIM_COMMIT:-?}\` |"
    echo "| Full output | [$artifact_name]($artifact_url) (report.md, run.json, changelog.txt, every job's log) |"
    echo
    echo '### For the maintainer'
    echo
    echo '- [ ] Review the change report below and the diff of `'"$DEST"'`'
    echo '- [ ] In-game check: install this branch, `/reload`, and check the slot panel, tooltips and Equip best for this spec'
    echo '- [ ] Merge (prepped-sim never merges or approves), then release through the normal tag → `release.yml` flow'
    echo
    echo '### Change report'
    echo
} > "$head"
cut=false
budget=$(( LIMIT - 1024 - $(wc -c < "$head") ))
if [ "$(wc -c < "$report")" -gt "$budget" ]; then
    cut=true
    # Whole lines only, so no character is split.
    head -c "$budget" "$report" | sed '$d' > "$tail"
    # An odd number of fence lines leaves a code block open: close it.
    fence='```'
    fences="$(grep -c "^ *$fence" "$tail" || true)"
    if [ $(( fences % 2 )) -eq 1 ]; then echo "$fence" >> "$tail"; fi
    {
        echo
        echo "*Truncated at $(wc -l < "$tail") of $(wc -l < "$report") lines to fit GitHub's $LIMIT-character limit: the full report.md is in [$artifact_name]($artifact_url).*"
    } >> "$tail"
else
    cat "$report" > "$tail"
fi
cat "$head" "$tail" > "$body"
[ "$(wc -c < "$body")" -lt "$LIMIT" ] || fail "PR body is $(wc -c < "$body") bytes, over $LIMIT (a bug in the truncation)"

title="Sim rankings: $SPEC_KEY ($tag, run $run_id)"
existing="$(gh pr list -R "$REPO" --head "$HEAD_BRANCH" --state open --json number,url,isDraft,baseRefName \
    --jq '.[0] // empty | [.number, .url, .isDraft, .baseRefName] | @tsv')" ||
    token_fail "can't list $REPO's pull requests. The token needs Pull requests: read and write on $REPO."
if [ -n "$existing" ]; then
    IFS=$'\t' read -r number url draft pr_base <<< "$existing"
    args=(--title "$title" --body-file "$body")
    if [ "$pr_base" != "$BASE" ]; then args+=(--base "$BASE"); fi
    gh pr edit "$number" -R "$REPO" "${args[@]}" > /dev/null ||
        token_fail "can't edit $url. The token needs Pull requests: read and write on $REPO."
    if [ "$full" = true ] && [ "$draft" = true ]; then gh pr ready "$number" -R "$REPO"; fi
    if [ "$full" = false ] && [ "$draft" = false ]; then gh pr ready --undo "$number" -R "$REPO"; fi
    action=Updated
else
    args=(--base "$BASE" --head "$HEAD_BRANCH" --title "$title" --body-file "$body")
    if [ "$full" = false ]; then args+=(--draft); fi
    url="$(gh pr create -R "$REPO" "${args[@]}")" ||
        token_fail "can't open a PR in $REPO. The token needs Pull requests: read and write on $REPO."
    action=Opened
fi
msg="$action $url ($HEAD_BRANCH into $BASE"
if [ "$full" = false ]; then msg="$msg, draft"; fi
if [ "$cut" = true ]; then msg="$msg, report truncated"; fi
msg="$msg)."
echo "::notice::$msg"
printf '### Handoff\n\n%s\n' "$msg" >> "$SUMMARY"
