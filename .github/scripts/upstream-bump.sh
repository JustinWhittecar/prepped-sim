#!/usr/bin/env bash
# One pass of .github/workflows/upstream-bump.yml (owner 2026-12-14: stay on the newest wowsims/forever release at all
# times). When wowsims/forever has a release newer than UPSTREAM_TAG, open a pull request here that pins it:
# UPSTREAM_TAG, go.mod's require line and the "engine" line of profile/specmap.json, heal/specmap.json and
# tank/specs.json. Its body lists the upstream files under ui/specs/ that changed between the two tags, since the spec
# maps copy talents and options from them, and those copies need a reviewer's check. Then start test.yml on the branch
# (a pull request opened with the workflow's token starts no workflow by itself). Merging stays the owner's.
#
# A release that already has an upstream/<tag> branch or pull request, open, merged or closed, is left alone, and so is
# any release while an open pull request changes UPSTREAM_TAG (a hand bump such as #54).
#
#   SIM_REPO  this repo (owner/name)
#   GH_TOKEN  the workflow's token: contents and pull requests write, actions write (to start test.yml)
#   DRY_RUN   true: print what it would do, change nothing
#   SIM_DIR   the checkout to edit, default the repo this script is in
#   SUMMARY   where the report goes (GITHUB_STEP_SUMMARY), default stdout
set -euo pipefail
: "${SIM_REPO:?}" "${GH_TOKEN:?}"
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SIM_DIR=${SIM_DIR:-$here/../..}
DRY_RUN=${DRY_RUN:-false}
SUMMARY=${SUMMARY:-/dev/stdout}
say() { echo "$*"; [ "$SUMMARY" = /dev/stdout ] || echo "$*" >> "$SUMMARY"; }
act() { if [ "$DRY_RUN" = true ]; then echo "(dry run) $*"; else "$@"; fi; }

cd "$SIM_DIR"
pinned=$(tr -d '[:space:]' < UPSTREAM_TAG)
latest=$(gh api repos/wowsims/forever/releases/latest --jq .tag_name)
if [ -z "$latest" ] || [ "$latest" = "$pinned" ] ||
    [ "$(printf '%s\n%s\n' "$pinned" "$latest" | sort -V | tail -n1)" != "$latest" ]; then
    say "Pinned $pinned is the latest wowsims/forever release (${latest:-none found}): nothing to do."
    exit 0
fi
branch="upstream/$latest"
seen=$(gh pr list -R "$SIM_REPO" --state all --head "$branch" --limit 1 --json number,state --jq '.[] | "#\(.number) \(.state)"')
if [ -n "$seen" ] || git ls-remote --exit-code --heads origin "$branch" > /dev/null 2>&1; then
    say "wowsims/forever $latest is out (pinned $pinned); $branch already has ${seen:-a branch}: left alone."
    exit 0
fi
moving=$(gh pr list -R "$SIM_REPO" --state open --limit 100 --json number,files \
    --jq '.[] | select(any(.files[]; .path == "UPSTREAM_TAG")) | "#\(.number)"' | paste -sd' ')
if [ -n "$moving" ]; then
    say "wowsims/forever $latest is out (pinned $pinned); open pull request $moving already moves the pin: left alone."
    exit 0
fi
say "wowsims/forever **$latest** is out, pinned **$pinned**: opening $branch."

sed -i "s|^v.*|$latest|" UPSTREAM_TAG
sed -i "s|^\(\s*github.com/wowsims/forever\) $pinned$|\1 $latest|" go.mod
engines=(profile/specmap.json heal/specmap.json tank/specs.json)
sed -i "s|\"engine\": \"wowsims/forever $pinned\"|\"engine\": \"wowsims/forever $latest\"|" "${engines[@]}"
for f in UPSTREAM_TAG go.mod "${engines[@]}"; do
    if ! grep -q "$latest" "$f"; then
        say "::error::$f does not name $latest after the edit: its pin line has a shape this script doesn't know."
        exit 1
    fi
done

specs=$(gh api "repos/wowsims/forever/compare/$pinned...$latest" --paginate --jq '.files[].filename' |
    grep '^ui/specs/' | sort -u | sed 's|^|- `|; s|$|`|' || true)
body="Pins wowsims/forever **[$latest](https://github.com/wowsims/forever/releases/tag/$latest)** in place of **$pinned**: \`UPSTREAM_TAG\`, \`go.mod\` and the spec maps' \`engine\` lines. Changes: https://github.com/wowsims/forever/compare/$pinned...$latest

Upstream files under \`ui/specs/\` that changed between the tags:

${specs:-None.}

The spec maps copy some talents and options from these files (a \`source\` line names each one). Check every simmed spec above against its \`presets.ts\` or \`defaults.siml\` at $latest and update the copy in this branch. Rotations are read from upstream's files, so they follow on their own.

Opened by \`.github/workflows/upstream-bump.yml\`. test.yml runs on this branch. Merging is the owner's; the next weekly rerun then runs every spec on $latest."

act git checkout -q -b "$branch"
act git -c user.name="github-actions[bot]" -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
    commit -q -am "Pin wowsims/forever $latest"
act git push -q origin "$branch"
act gh pr create -R "$SIM_REPO" --head "$branch" --base main --title "Pin wowsims/forever $latest" --body "$body"
act gh workflow run test.yml -R "$SIM_REPO" --ref "$branch"
say "- opened the pull request and started test.yml on $branch"
