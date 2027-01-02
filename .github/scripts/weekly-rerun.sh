#!/usr/bin/env bash
# One pass of .github/workflows/weekly-rerun.yml (docs/SPEC.md §7, "Weekly rerun"): rerun every spec in
# .github/sim-specs.txt only when a sim input changed since the last full rerun Prepped merged.
#
#   1. Scheduled passes only go on at 9pm Tuesday US Pacific (the workflow has a cron for each UTC offset).
#   2. Upstream, Tuesdays only (owner 2026-12-13): the workflow's gate job (upstream-gate.sh) found SIM_UPSTREAM, the
#      newest wowsims/forever tag prepped-sim builds and tests green on. The week's sims run on it; the rolling bump PR
#      here (branch upstream/latest) moves UPSTREAM_TAG and go.mod to it for the owner to merge (never merged here); a
#      newest tag that failed the gate gets one issue. SIM_UPSTREAM goes in the sim inputs, so a new tag alone reruns.
#   3. A rerun PR (weekly/*) already open in Prepped: rerun-follow is on it, or it waits for the owner.
#      Nothing to start.
#   4. Compare this pass's sim inputs (sim-inputs.sh: for prepped-sim's checkout and Prepped's main) with the record
#      on the newest rerun PR merged into Prepped's main. An older upstream tag than the record's: stop, and fail the
#      run. Same: nothing to do. Different, or no record: create
#      weekly/<date> in Prepped from main with one commit, Prepped's item data regenerated from this week's tag
#      (item-data.sh; empty if nothing moved), so the items and the sims share a tag; open a draft PR into main with
#      the record in its body, and start rerun-follow, which reruns every spec on it and merges each sim PR into it.
#      Merging the weekly PR into main stays the owner's.
#
#   PHASE         schedule: only step 1, writing go=true or go=false to GITHUB_OUTPUT (the gate job's first step)
#   SIM_UPSTREAM  the gate's tag for this week's sims (default: the pin)
#   UPSTREAM_NEWEST the newest upstream tag (default SIM_UPSTREAM)
#   GATE_FAILURES the gate's failed tags, one per line ("v1.0.60: go test failed"); empty: none
#   PREPPED_REPO  Prepped (JustinWhittecar/prepped)
#   PREPPED_DIR   a checkout of Prepped's main: the weekly branch starts from its commit
#   SIM_REPO      this repo (owner/name), for the issue and the rerun-follow dispatch
#   GH_TOKEN      this repo's token: read Prepped (public), issues, the bump branch and PR, dispatch rerun-follow
#   PREPPED_TOKEN Prepped's PAT (contents + pull requests): the branch and the PR
#   SCHEDULE      the cron that started a scheduled pass (github.event.schedule); empty for a manual one
#   DRY_RUN       true: print the inputs, the stored record and what it would do, change nothing
#   NOW           TEST ONLY: a date(1) -d string standing in for now
#   SUMMARY       where the report goes (GITHUB_STEP_SUMMARY), default stdout
set -euo pipefail
: "${PREPPED_REPO:?}" "${SIM_REPO:?}" "${GH_TOKEN:?}"
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source-path=SCRIPTDIR source=sim-inputs.sh
. "$here/sim-inputs.sh"
DRY_RUN=${DRY_RUN:-false}
SUMMARY=${SUMMARY:-/dev/stdout}
say() { echo "$*"; [ "$SUMMARY" = /dev/stdout ] || echo "$*" >> "$SUMMARY"; }
act() { if [ "$DRY_RUN" = true ]; then echo "(dry run) $*"; else "$@"; fi; }
pt() { TZ=America/Los_Angeles date ${NOW:+-d "$NOW"} "$@"; }

# 1. 9pm Tuesday Pacific is 04:00 UTC Wednesday under PDT (-0700) and 05:00 UTC under PST (-0800); the workflow fires
# at both and the pass whose cron fits today's offset goes on. Matching the cron, not the clock, keeps a late-started
# pass (GitHub delays schedules) from being skipped.
if [ -n "${SCHEDULE:-}" ]; then
    case "$(pt +%z)" in
        -0700) want="0 4 * * 3" ;;
        -0800) want="0 5 * * 3" ;;
        *) want="?" ;;
    esac
    if [ "$SCHEDULE" != "$want" ]; then
        say "Cron '$SCHEDULE' is not 9pm Tuesday Pacific today (offset $(pt +%z) wants '$want'): nothing to do."
        [ "${PHASE:-}" != schedule ] || echo "go=false" >> "${GITHUB_OUTPUT:-/dev/stdout}"
        exit 0
    fi
fi
if [ "${PHASE:-}" = schedule ]; then
    echo "go=true" >> "${GITHUB_OUTPUT:-/dev/stdout}"
    exit 0
fi
say "### Weekly sim rerun check ($(pt '+%F %H:%M %Z'))"

# 2. Upstream (owner 2026-12-13: prepped-sim follows the latest wowsims/forever release, moved up on Tuesdays only).
# The gate job (upstream-gate.sh) picked SIM_UPSTREAM, the newest tag prepped-sim builds and tests green on, or the pin.
# This week's sims run on it whatever becomes of the bump PR; the bump PR (one rolling branch) moves UPSTREAM_TAG and
# go.mod to it for the owner to merge; a newest tag that failed the gate gets one issue.
sim_dir=${SIM_DIR:-$here/../..}
pinned=$(tr -d '[:space:]' < "$sim_dir/UPSTREAM_TAG")
SIM_UPSTREAM=${SIM_UPSTREAM:-$pinned}
UPSTREAM_NEWEST=${UPSTREAM_NEWEST:-$SIM_UPSTREAM}
export SIM_UPSTREAM
bump_branch=upstream/latest
say "- upstream: this week's sims run on **$SIM_UPSTREAM** (pinned $pinned, newest $UPSTREAM_NEWEST)"

open_marked_issue() { # marker: the open issue here whose body holds it, if any
    gh issue list -R "$SIM_REPO" --state open --limit 100 --json number,body |
        jq -r --arg m "$1" '[.[] | select(.body | contains($m))] | first | .number // empty'
}

# The old "release available" issue: the weekly run now takes new releases itself.
old_issue=$(open_marked_issue "<!-- weekly-rerun: upstream release -->")
if [ -n "$old_issue" ]; then
    act gh issue close "$old_issue" -R "$SIM_REPO" --comment "The weekly run now moves to the latest wowsims/forever release itself (docs/SPEC.md §7): closing."
    say "- closed the old upstream release issue #$old_issue"
fi

# The rolling bump PR: upstream/latest, one commit on main moving the pin to SIM_UPSTREAM.
bump_pr=$(gh pr list -R "$SIM_REPO" --head "$bump_branch" --state open --json number --jq 'first | .number // empty')
if [ "$SIM_UPSTREAM" != "$pinned" ]; then
    main=$(gh api "repos/$SIM_REPO/git/ref/heads/main" --jq .object.sha)
    main_tree=$(gh api "repos/$SIM_REPO/git/commits/$main" --jq .tree.sha)
    gomod=$(gh api "repos/$SIM_REPO/contents/go.mod?ref=$main" --jq .content | base64 -d |
        sed -E "s#^([[:space:]]*(require[[:space:]]+)?github\.com/wowsims/forever[[:space:]]+)v[0-9.]+#\1$SIM_UPSTREAM#")
    grep -qE "github\.com/wowsims/forever[[:space:]]+$SIM_UPSTREAM\$" <<< "$gomod" ||
        { say "**go.mod on main has no wowsims/forever require line to move**"; exit 1; }
    title="Pin wowsims/forever $SIM_UPSTREAM"
    pr_body="Moves prepped-sim's pin (\`UPSTREAM_TAG\`, \`go.mod\`) from **$pinned** to **$SIM_UPSTREAM**, the newest wowsims/forever tag prepped-sim's build and tests pass on (newest upstream: $UPSTREAM_NEWEST). Changes: https://github.com/wowsims/forever/compare/$pinned...$SIM_UPSTREAM

The weekly rerun takes $SIM_UPSTREAM whether or not this merges (it records the tag it ran on): merging this changes no results and starts no rerun of its own. Review it, merge it by hand; prepped-sim never merges. A spec map that should follow a new upstream preset (talents, healing model, race) still needs its own change.

The weekly gate ran test.yml's checks (gofmt, go vet, go test) on this tag${RUN_URL:+: $RUN_URL}. test.yml does not start on a PR the workflow's own token opens or pushes; close and reopen this PR to run it.

Kept up to date by \`.github/workflows/weekly-rerun.yml\` (Tuesdays, 9pm Pacific)."
    if [ "$DRY_RUN" = true ]; then
        say "Would move $bump_branch to a commit pinning $SIM_UPSTREAM and ${bump_pr:+update #$bump_pr}${bump_pr:-open a draft PR}."
    else
        tree=$(jq -n --arg base "$main_tree" --arg tag "$SIM_UPSTREAM" --arg gomod "$gomod" \
            '{base_tree: $base, tree: [{path: "UPSTREAM_TAG", mode: "100644", type: "blob", content: ($tag + "\n")},
                                      {path: "go.mod", mode: "100644", type: "blob", content: ($gomod + "\n")}]}' |
            gh api "repos/$SIM_REPO/git/trees" --input - --jq .sha)
        commit=$(gh api "repos/$SIM_REPO/git/commits" -f "message=$title" -f "tree=$tree" -f "parents[]=$main" --jq .sha)
        if gh api "repos/$SIM_REPO/git/matching-refs/heads/$bump_branch" --jq "map(select(.ref == \"refs/heads/$bump_branch\")) | length" | grep -qx 1; then
            gh api -X PATCH "repos/$SIM_REPO/git/refs/heads/$bump_branch" -f "sha=$commit" -F force=true --silent
        else
            gh api "repos/$SIM_REPO/git/refs" -f "ref=refs/heads/$bump_branch" -f "sha=$commit" --silent
        fi
        # A failed PR call doesn't stop the week's rerun: the branch is pushed, and the summary says what to fix.
        if [ -n "$bump_pr" ]; then
            if gh pr edit "$bump_pr" -R "$SIM_REPO" --title "$title" --body "$pr_body"; then
                say "- bump PR #$bump_pr now pins $SIM_UPSTREAM"
            else say "- **couldn't update bump PR #$bump_pr**; branch $bump_branch pins $SIM_UPSTREAM"; fi
        elif url=$(gh pr create -R "$SIM_REPO" --base main --head "$bump_branch" --draft --title "$title" --body "$pr_body"); then
            say "- opened the bump PR $url"
        else
            say "- **couldn't open the bump PR** (Settings > Actions > General: \"Allow GitHub Actions to create and approve pull requests\" must be on); branch $bump_branch pins $SIM_UPSTREAM"
        fi
    fi
elif [ -n "$bump_pr" ]; then
    act gh pr close "$bump_pr" -R "$SIM_REPO" --comment "The pin is $pinned, this week's tag: nothing to bump. Closing."
    say "- closed bump PR #$bump_pr (the pin is this week's tag)"
fi

# A tag the gate failed: one issue, kept up to date, closed once a week passes clean.
gate_mark="<!-- weekly-rerun: upstream gate -->"
gate_issue=$(open_marked_issue "$gate_mark")
if [ -n "${GATE_FAILURES:-}" ]; then
    title="wowsims/forever $UPSTREAM_NEWEST fails prepped-sim's checks (simming $SIM_UPSTREAM)"
    body="$gate_mark
The weekly run checks prepped-sim against the newest wowsims/forever tags before it runs the sims (docs/SPEC.md §7). These failed:

\`\`\`
$GATE_FAILURES
\`\`\`

This week's sims run on **$SIM_UPSTREAM** (pinned $pinned). Logs: ${RUN_URL:-see the gate-logs artifact of this weekly-rerun run}. Fix prepped-sim (or upstream) for the newest tag; the next Tuesday's run checks again.

Kept up to date by \`.github/workflows/weekly-rerun.yml\`; it closes this issue once the newest tag passes."
    if [ -z "$gate_issue" ]; then
        act gh issue create -R "$SIM_REPO" --title "$title" --body "$body"
        say "- **opened an issue: $title**"
    else
        act gh issue edit "$gate_issue" -R "$SIM_REPO" --title "$title" --body "$body"
        say "- **updated issue #$gate_issue: $title**"
    fi
elif [ -n "$gate_issue" ]; then
    act gh issue close "$gate_issue" -R "$SIM_REPO" --comment "$UPSTREAM_NEWEST passes prepped-sim's checks: closing."
    say "- closed issue #$gate_issue"
fi

# 3. A rerun already open.
open=$(gh pr list -R "$PREPPED_REPO" --state open --limit 100 --json number,headRefName \
    --jq '.[] | select(.headRefName | startswith("weekly/")) | "#\(.number) \(.headRefName)"' | tr '\n' ' ')
if [ -n "$open" ]; then
    say "- a rerun PR is open in $PREPPED_REPO ($open): rerun-follow is on it or it waits for the owner. Nothing to start."
    exit 0
fi

# 4. Compare with the newest merged rerun.
current=$(sim_inputs)
last=$(gh pr list -R "$PREPPED_REPO" --state merged --base main --limit 200 --json number,headRefName,mergedAt \
    --jq '[.[] | select(.headRefName | startswith("weekly/"))] | sort_by(.mergedAt) | last // empty | "\(.number) \(.headRefName)"')
stored=
if [ -n "$last" ]; then
    stored=$(gh pr view "${last%% *}" -R "$PREPPED_REPO" --json body,comments --jq '.body, .comments[].body' | last_record)
fi
say ""
say "Sim inputs now (prepped-sim checkout, $PREPPED_REPO main):"
say ""
say '```'
say "$current"
say '```'
say ""
if [ -n "$stored" ]; then
    say "Last full rerun merged into main: $PREPPED_REPO#${last%% *} (${last#* }):"
    say ""
    say '```'
    say "$stored"
    say '```'
elif [ -n "$last" ]; then
    say "Last full rerun merged into main: $PREPPED_REPO#${last%% *} (${last#* }), **no sim-inputs record** (made before this check): counts as changed."
else
    say "No rerun PR merged into $PREPPED_REPO main: counts as changed."
fi
say ""
# Never back to an older tag than players' rankings came from: the gate falls back to the pin, which can lag the tag of
# the last merged rerun. A record whose tag can't be read stops here too.
if [ -n "$stored" ]; then
    was=$(record_get upstream <<< "$stored")
    if ! grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$' <<< "$was"; then
        say "**The last rerun's record names no wowsims/forever tag ('$was'): can't tell if $SIM_UPSTREAM is older. No rerun started.**"
        exit 1
    fi
    if [ "$(printf '%s\n%s\n' "$was" "$SIM_UPSTREAM" | sort -V | tail -n1)" != "$SIM_UPSTREAM" ]; then
        say "**$SIM_UPSTREAM is older than $was, which the last merged rerun ran on: no rerun started.** Fix prepped-sim for a newer tag, then start this workflow by hand."
        exit 1
    fi
fi
changed=
for k in $SIM_INPUT_KEYS; do
    now=$(record_get "$k" <<< "$current"); was=$(record_get "$k" <<< "$stored")
    [ "$now" = "$was" ] || changed="$changed $k (${was:-none} -> $now);"
done
if [ -z "$changed" ]; then
    say "Nothing changed since the last full rerun: no rerun."
    exit 0
fi
say "Changed:$changed"

if [ -z "${PREPPED_TOKEN:-}" ] && [ "$DRY_RUN" != true ]; then
    say "**No PREPPED_TOKEN: can't create the rerun branch in $PREPPED_REPO.**"
    exit 1
fi
# The item data at this week's tag, before anything is created: if it can't be made, no rerun starts (the sims and the
# items would be from two tags). A dry run makes it elsewhere, so the checkout stays as it was.
: "${PREPPED_DIR:?}"
items_out=$PREPPED_DIR
[ "$DRY_RUN" != true ] || items_out=$(mktemp -d)
if ! made=$("$here/item-data.sh" "$SIM_UPSTREAM" "$items_out" 2>&1); then
    say "**Prepped's item data can't be made from $SIM_UPSTREAM: no rerun started.**"
    say "$made"
    exit 1
fi
made=$(grep '^wrote ' <<< "$made")
say "$made"
date=$(pt +%F)
branch="weekly/$date"
n=1
while gh api "repos/$PREPPED_REPO/git/matching-refs/heads/$branch" --jq "map(select(.ref == \"refs/heads/$branch\")) | length" | grep -qx 1; do
    n=$((n + 1)); branch="weekly/$date-$n"
done
weekly_body() { cat << EOF
Weekly full sim rerun: every spec in prepped-sim's \`.github/sim-specs.txt\`, because a sim input changed since the last full rerun merged into main:$changed

prepped-sim's rerun-follow reruns each spec on this branch, a few at a time, merges each spec's sim PR in here and comments once all are in.

### For the owner

- [ ] Review the sim PRs merged into this branch (rankings, change reports)
- [ ] In-game check
- [ ] CHANGELOG entry under \`[Unreleased]\`
- [ ] Mark ready, merge (never done by the workflow)

Item data, regenerated from the same tag the sims run on ($SIM_UPSTREAM):

$made

The sim inputs this rerun is made from (prepped-sim \`docs/SPEC.md\` §7). The next weekly check compares against this record once this PR is merged:

$(record_block "$current")
Opened by prepped-sim's \`.github/workflows/weekly-rerun.yml\`${RUN_URL:+: $RUN_URL}
EOF
}
say "Would start: branch **$branch** from $PREPPED_REPO main, item data at $SIM_UPSTREAM, a draft PR into main, then rerun-follow."
if [ "$DRY_RUN" = true ]; then
    echo "(dry run) the PR body would be (its record: main's, before the item data moves):"
    weekly_body
    exit 0
fi
main=$(git -C "$PREPPED_DIR" rev-parse HEAD)
tree=$(git -C "$PREPPED_DIR" rev-parse 'HEAD^{tree}')
git -C "$PREPPED_DIR" add -A
entries='[]'
while IFS= read -r f; do
    [ -n "$f" ] || continue
    blob=$(jq -Rs '{content: ., encoding: "utf-8"}' < "$PREPPED_DIR/$f" |
        GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/blobs" --input - --jq .sha)
    # GitHub's blob is git's: the file arrived whole.
    [ "$blob" = "$(git -C "$PREPPED_DIR" rev-parse ":$f")" ] || { say "**$f: GitHub stored $blob, not the file made here**"; exit 1; }
    entries=$(jq --arg p "$f" --arg s "$blob" '. + [{path: $p, mode: "100644", type: "blob", sha: $s}]' <<< "$entries")
done < <(git -C "$PREPPED_DIR" diff --cached --name-only)
if [ "$entries" != '[]' ]; then
    tree=$(jq -n --arg base "$tree" --argjson t "$entries" '{base_tree: $base, tree: $t}' |
        GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/trees" --input - --jq .sha)
fi
commit=$(GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/commits" \
    -f "message=Weekly sim rerun $date: item data from wowsims/forever $SIM_UPSTREAM" \
    -f "tree=$tree" -f "parents[]=$main" --jq .sha)
# The record is the branch's, regenerated item data included: that is what main holds once this PR is merged. Read from the
# commit, before the branch: a failed read then leaves no branch behind.
current=$(PREPPED_REF=$commit sim_inputs)
GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/refs" -f "ref=refs/heads/$branch" -f "sha=$commit" --silent
body=$(weekly_body)
url=$(GH_TOKEN=$PREPPED_TOKEN gh pr create -R "$PREPPED_REPO" --base main --head "$branch" --draft \
    --title "Weekly sim rerun $date" --body "$body")
say "Opened $url"
gh workflow run rerun-follow.yml -R "$SIM_REPO" --ref main
say "Started rerun-follow."
