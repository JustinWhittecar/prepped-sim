#!/usr/bin/env bash
# One pass of .github/workflows/weekly-rerun.yml (docs/SPEC.md §7, "Weekly rerun"): rerun every spec in
# .github/sim-specs.txt only when a sim input changed since the last full rerun Prepped merged.
#
#   1. Scheduled passes only go on at 9pm Tuesday US Pacific (the workflow has a cron for each UTC offset).
#   2. A wowsims/forever release newer than UPSTREAM_TAG: open or update one issue here. Bumping the pin is a code
#      change for review, so a new tag alone starts nothing.
#   3. A rerun PR (simgear/* or weekly/*) already open in Prepped: simgear-follow is on it, or it waits for the owner.
#      Nothing to start.
#   4. Compare this pass's sim inputs (sim-inputs.sh: for prepped-sim's checkout and Prepped's main) with the record
#      on the newest rerun PR merged into Prepped's main. Same: nothing to do. Different, or no record: create
#      weekly/<date> in Prepped from main (one empty commit, so a PR can be opened), open a draft PR into main with
#      the record in its body, and start simgear-follow, which reruns every spec on it and merges each sim PR into it.
#      Merging the weekly PR into main stays the owner's.
#
#   PREPPED_REPO  Prepped (JustinWhittecar/prepped)
#   SIM_REPO      this repo (owner/name), for the issue and the simgear-follow dispatch
#   GH_TOKEN      this repo's token: read Prepped (public) and wowsims/forever, issues, dispatch simgear-follow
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
        exit 0
    fi
fi
say "### Weekly sim rerun check ($(pt '+%F %H:%M %Z'))"

# 2. A newer upstream release: one issue, kept up to date, closed once the pin catches up.
pinned=$(tr -d '[:space:]' < "${SIM_DIR:-$here/../..}/UPSTREAM_TAG")
latest=$(gh api repos/wowsims/forever/releases/latest --jq .tag_name)
newer=false
if [ -n "$latest" ] && [ "$latest" != "$pinned" ] &&
    [ "$(printf '%s\n%s\n' "$pinned" "$latest" | sort -V | tail -n1)" = "$latest" ]; then newer=true; fi
issue_mark="<!-- weekly-rerun: upstream release -->"
issue=$(gh issue list -R "$SIM_REPO" --state open --limit 100 --json number,body |
    jq -r --arg m "$issue_mark" '[.[] | select(.body | contains($m))] | first | .number // empty')
if [ "$newer" = true ]; then
    say "- upstream: wowsims/forever **$latest** is out, pinned **$pinned**: a pin bump is a reviewed code change, so this alone starts no rerun"
    title="wowsims/forever $latest available (pinned $pinned)"
    body="$issue_mark
wowsims/forever **[$latest](https://github.com/wowsims/forever/releases/tag/$latest)** is the latest release; prepped-sim pins **$pinned** (\`UPSTREAM_TAG\`, \`go.mod\`). Changes: https://github.com/wowsims/forever/compare/$pinned...$latest

The weekly rerun never bumps the pin. To take it: bump \`UPSTREAM_TAG\` and \`go.mod\` in a PR, review it, merge; the next Tuesday's check sees the new pin and reruns every spec.

Kept up to date by \`.github/workflows/weekly-rerun.yml\`; it closes this issue once the pin is the latest release."
    if [ -z "$issue" ]; then
        act gh issue create -R "$SIM_REPO" --title "$title" --body "$body"
        say "- opened an issue for it"
    else
        act gh issue edit "$issue" -R "$SIM_REPO" --title "$title" --body "$body"
        say "- updated issue #$issue"
    fi
else
    say "- upstream: pinned $pinned is the latest release (${latest:-none found})"
    if [ -n "$issue" ]; then
        act gh issue close "$issue" -R "$SIM_REPO" --comment "The pin is $pinned, the latest release: closing."
        say "- closed issue #$issue"
    fi
fi

# 3. A rerun already open.
open=$(gh pr list -R "$PREPPED_REPO" --state open --limit 100 --json number,headRefName \
    --jq '.[] | select(.headRefName | test("^(simgear|weekly)/")) | "#\(.number) \(.headRefName)"' | tr '\n' ' ')
if [ -n "$open" ]; then
    say "- a rerun PR is open in $PREPPED_REPO ($open): simgear-follow is on it or it waits for the owner. Nothing to start."
    exit 0
fi

# 4. Compare with the newest merged rerun.
current=$(sim_inputs)
last=$(gh pr list -R "$PREPPED_REPO" --state merged --base main --limit 200 --json number,headRefName,mergedAt \
    --jq '[.[] | select(.headRefName | test("^(simgear|weekly)/"))] | sort_by(.mergedAt) | last // empty | "\(.number) \(.headRefName)"')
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
date=$(pt +%F)
branch="weekly/$date"
n=1
while gh api "repos/$PREPPED_REPO/git/matching-refs/heads/$branch" --jq "map(select(.ref == \"refs/heads/$branch\")) | length" | grep -qx 1; do
    n=$((n + 1)); branch="weekly/$date-$n"
done
body="Weekly full sim rerun: every spec in prepped-sim's \`.github/sim-specs.txt\`, because a sim input changed since the last full rerun merged into main:$changed

prepped-sim's simgear-follow reruns each spec on this branch, a few at a time, merges each spec's sim PR in here and comments once all are in.

### For the owner

- [ ] Review the sim PRs merged into this branch (rankings, change reports)
- [ ] In-game check
- [ ] CHANGELOG entry under \`[Unreleased]\`
- [ ] Mark ready, merge (never done by the workflow)

The sim inputs this rerun is made from (prepped-sim \`docs/SPEC.md\` §7). The next weekly check compares against this record once this PR is merged:

$(record_block "$current")
Opened by prepped-sim's \`.github/workflows/weekly-rerun.yml\`${RUN_URL:+: $RUN_URL}"
say "Would start: branch **$branch** from $PREPPED_REPO main, a draft PR into main, then simgear-follow."
if [ "$DRY_RUN" = true ]; then
    echo "(dry run) the PR body would be:"
    echo "$body"
    exit 0
fi
main=$(GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/ref/heads/main" --jq .object.sha)
tree=$(GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/commits/$main" --jq .tree.sha)
commit=$(GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/commits" -f "message=Weekly sim rerun $date" \
    -f "tree=$tree" -f "parents[]=$main" --jq .sha)
GH_TOKEN=$PREPPED_TOKEN gh api "repos/$PREPPED_REPO/git/refs" -f "ref=refs/heads/$branch" -f "sha=$commit" --silent
url=$(GH_TOKEN=$PREPPED_TOKEN gh pr create -R "$PREPPED_REPO" --base main --head "$branch" --draft \
    --title "Weekly sim rerun $date" --body "$body")
say "Opened $url"
gh workflow run simgear-follow.yml -R "$SIM_REPO" --ref main
say "Started simgear-follow."
