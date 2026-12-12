#!/usr/bin/env bash
# Tests weekly-rerun.sh, sim-inputs.sh and simgear-follow.sh's branch choice and record against a fixture prepped-sim
# repo and a fake gh that answers from fixtures and logs every call. Run from anywhere:
# bash .github/scripts/weekly-rerun_test.sh. Exits non-zero if anything failed.
# shellcheck disable=SC2015,SC2016 # ok() always succeeds; backticks are Markdown
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
ok() { echo "ok: $*"; }

# The fake gh. Fixtures come from FX_* variables; --jq is applied with jq, as gh does.
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gh" << 'GH'
#!/usr/bin/env bash
echo "gh $*" >> "$GH_LOG"
jqf=
args=("$@")
for i in "${!args[@]}"; do [ "${args[$i]}" = --jq ] && jqf=${args[$((i + 1))]}; done
out() { if [ -n "$jqf" ]; then jq -r "$jqf" <<< "$1"; else echo "$1"; fi; }
case "$*" in
    "api repos/wowsims/forever/releases/latest"*) out "{\"tag_name\":\"$FX_LATEST\"}" ;;
    "issue list"*) out "${FX_ISSUES:-[]}" ;;
    "pr list"*"--state open"*) out "${FX_OPEN:-[]}" ;;
    "pr list"*"--state merged"*) out "${FX_MERGED:-[]}" ;;
    "pr view"*) out "${FX_VIEW:-{\"body\":\"\",\"comments\":[]\}}" ;;
    "api repos/"*"/contents/tools?ref="*) out "${FX_TOOLS:-$DEF_TOOLS}" ;;
    "api repos/"*"/contents/Prepped/data?ref="*) out "${FX_DATA:-$DEF_DATA}" ;;
    "api repos/"*"/contents/tools/simgear-pin.txt"*) out "{\"content\":\"$(printf '# pin\n%s\n' "$FX_SIMGEAR" | base64 -w0)\"}" ;;
    "api repos/"*"/contents/Prepped/data/RaidLoot.lua"*) out "{\"sha\":\"$FX_RAIDLOOT\"}" ;;
    "api repos/"*"/commits/"*) out '{"sha":"0123456789abcdef"}' ;;
    "api repos/"*"/git/matching-refs/heads/"*) out "${FX_REFS:-[]}" ;;
    "api repos/"*"/git/ref/heads/main"*) out '{"object":{"sha":"m1"}}' ;;
    "api repos/"*"/git/commits/m1"*) out '{"tree":{"sha":"t1"}}' ;;
    "api repos/"*"/git/commits "*) out '{"sha":"c1"}' ;;
    "api repos/"*"/git/refs "*) out '{}' ;;
    "pr create"*) echo "https://example.invalid/pull/9" ;;
    "run list"*) out "${FX_RUNS:-[]}" ;;
esac
GH
chmod +x "$tmp/bin/gh"
# Prepped's tools/ and Prepped/data listings (contents API), for the export part.
listing() { jq -n --args '$ARGS.positional as $a | [range(0; $a | length; 3) | {path: $a[.], sha: $a[. + 1], type: $a[. + 2]}]' "$@"; }
DEF_TOOLS=$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x2 file tools/smoke.lua x3 file tools/simgear-pin.txt x4 file)
DEF_DATA=$(listing Prepped/data/Excluded.lua e1 file Prepped/data/Overrides.lua o1 file Prepped/data/RaidLoot.lua r1 file \
    Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)
export DEF_TOOLS DEF_DATA

# A fixture prepped-sim: cmd/prepped-sim imports search, which imports profile; other/ is not imported.
sim="$tmp/sim"
mkdir -p "$sim/cmd/prepped-sim" "$sim/search" "$sim/profile" "$sim/other" "$sim/docs" "$sim/.github/actions/prepped-sim"
echo "module example.com/psim" > "$sim/go.mod"
: > "$sim/go.sum"
echo v1.0.37 > "$sim/UPSTREAM_TAG"
printf 'Druid FERAL_CAT|exhaustive=true\n' > "$sim/.github/sim-specs.txt"
echo "name: x" > "$sim/.github/actions/prepped-sim/action.yml"
printf 'package main\nimport "example.com/psim/search"\n' > "$sim/cmd/prepped-sim/main.go"
printf 'package search\nimport "example.com/psim/profile"\n' > "$sim/search/search.go"
printf 'package search\nimport "example.com/psim/other"\n' > "$sim/search/search_test.go"
echo "package profile" > "$sim/profile/profile.go"
echo "{}" > "$sim/profile/specmap.json"
echo "package other" > "$sim/other/other.go"
echo "# spec" > "$sim/docs/SPEC.md"
commit() { git -C "$sim" add -A && git -C "$sim" -c user.name=t -c user.email=t@t commit --quiet --allow-empty -m "$1"; }
git init --quiet -b main "$sim"
commit seed

# shellcheck source-path=SCRIPTDIR source=sim-inputs.sh
. "$here/sim-inputs.sh"
export SIM_DIR="$sim"
paths=$(sim_input_paths | tr '\n' ' ')
[ "$paths" = ".github/actions/prepped-sim UPSTREAM_TAG cmd/prepped-sim go.mod go.sum profile search " ] &&
    ok "input paths follow cmd/prepped-sim's imports, not tests' ($paths)" || fail "input paths: $paths"
h0=$(sim_code_hash)
change() { # file, content, label, want same|diff
    echo "$2" >> "$sim/$1"; commit "$3"
    local h; h=$(sim_code_hash)
    if { [ "$4" = same ] && [ "$h" = "$h0" ]; } || { [ "$4" = diff ] && [ "$h" != "$h0" ]; }; then ok "$3: hash $4"
    else fail "$3: hash should be $4 ($h0 -> $h)"; fi
    h0=$h
}
change docs/SPEC.md "more" "docs-only change" same
change search/search_test.go "// t" "test-only change" same
change other/other.go "// o" "change in a package the run doesn't import" same
change profile/specmap.json '{"a":1}' "preset data change" diff
change search/search.go "// s" "search code change" diff
change .github/sim-specs.txt "# a note on the list" "sim-specs comment-only edit" same
change .github/sim-specs.txt "" "sim-specs blank line" same
change .github/sim-specs.txt "Mage FIRE|exhaustive=true" "sim-specs line added" diff
h_now=$(sim_code_hash)

# The export part: the export scripts and Prepped/data, less RaidLoot, SimRankings and data/sim.
xh() { env PATH="$tmp/bin:$PATH" GH_LOG=/dev/null "$@" bash -c ". '$here/sim-inputs.sh'; prepped_export_hash o/prepped main"; }
x_now=$(xh)
[ -n "$x_now" ] && ok "export hash: $x_now" || fail "export hash empty"
xcase() { # label, want same|diff, FX_ overrides...
    local label=$1 want=$2 h; shift 2
    h=$(xh "$@")
    if { [ "$want" = same ] && [ "$h" = "$x_now" ]; } || { [ "$want" = diff ] && [ -n "$h" ] && [ "$h" != "$x_now" ]; }; then ok "export: $label: $want"
    else fail "export: $label should be $want ($x_now -> $h)"; fi
}
xcase "RaidLoot, SimRankings, data/sim change" same FX_DATA="$(listing Prepped/data/Excluded.lua e1 file Prepped/data/Overrides.lua o1 file \
    Prepped/data/RaidLoot.lua r2 file Prepped/data/SimRankings.lua s2 file Prepped/data/sim d2 dir)"
xcase "tools/smoke.lua or the pin change" same FX_TOOLS="$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x2 file tools/smoke.lua x9 file tools/simgear-pin.txt x8 file)"
xcase "Excluded.lua change" diff FX_DATA="$(listing Prepped/data/Excluded.lua e2 file Prepped/data/Overrides.lua o1 file \
    Prepped/data/RaidLoot.lua r1 file Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)"
xcase "a new data file" diff FX_DATA="$(listing Prepped/data/Excluded.lua e1 file Prepped/data/Overrides.lua o1 file Prepped/data/New.lua n1 file \
    Prepped/data/RaidLoot.lua r1 file Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)"
xcase "sim_export.lua change" diff FX_TOOLS="$(listing tools/sim_export.lua x7 file tools/simexport_lib.lua x2 file tools/smoke.lua x3 file)"
xcase "simexport_lib.lua change" diff FX_TOOLS="$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x7 file tools/smoke.lua x3 file)"
h=$(xh FX_TOOLS="$(listing tools/sim_export.lua x1 file)")
[ -z "$h" ] && ok "export: a missing export script gives no hash (the record then fails)" || fail "export with a missing script: $h"

rec=$(printf 'notes\n```sim-inputs\nupstream v1\n```\nmore\n```sim-inputs\r\nupstream v2\r\nsimgear 0.19.3\r\n```\r\n' | last_record)
[ "$(record_get upstream <<< "$rec")" = v2 ] && [ "$(record_get simgear <<< "$rec")" = 0.19.3 ] &&
    ok "last_record takes the last block (CRLF too)" || fail "last_record: '$rec'"

# weekly-rerun.sh with the fixtures; DRY_RUN unset (a real pass) unless given.
weekly() {
    : > "$tmp/gh.log"
    env PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_TOKEN=fake PREPPED_TOKEN=pat PREPPED_REPO=o/prepped SIM_REPO=o/psim \
        SIM_DIR="$sim" FX_LATEST=v1.0.37 FX_SIMGEAR=0.19.3 FX_RAIDLOOT=r1 "$@" bash "$here/weekly-rerun.sh" > "$tmp/out" 2>&1 ||
        { echo "(exit $?)" >> "$tmp/out"; }
}
logged() { grep -qF -- "$1" "$tmp/gh.log"; }
stored() { # a merged rerun PR whose body records these inputs
    local r; r=$(printf 'upstream v1.0.37\nprepped-sim %s\nsimgear %s\nraidloot %s\nexport %s\n' "$h_now" "$1" "$2" "${3:-$x_now}")
    jq -n --arg b "$(record_block "$r")" '{body: $b, comments: []}'
}
merged='[{"number":178,"headRefName":"simgear/raid-rerun","mergedAt":"2026-12-11T00:00:00Z"},{"number":100,"headRefName":"simgear/0.19.2","mergedAt":"2026-12-01T00:00:00Z"},{"number":120,"headRefName":"feature/x","mergedAt":"2026-12-12T00:00:00Z"}]'

# The schedule guard: each cron goes on only under its offset; a delay doesn't matter.
weekly SCHEDULE="0 5 * * 3" NOW="2026-07-08 04:00 UTC"
grep -q "nothing to do" "$tmp/out" && [ ! -s "$tmp/gh.log" ] && ok "PDT: the 05:00 UTC cron stops" || fail "PDT 05 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 4 * * 3" NOW="2026-07-08 05:40 UTC" FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)"
grep -q "Weekly sim rerun check (2026-07-07 22:40 PDT)" "$tmp/out" && ok "PDT: the 04:00 UTC cron goes on, late too" || fail "PDT 04 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 4 * * 3" NOW="2026-12-16 04:00 UTC"
grep -q "nothing to do" "$tmp/out" && ok "PST: the 04:00 UTC cron stops" || fail "PST 04 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 5 * * 3" NOW="2026-12-16 05:01 UTC" FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)"
grep -q "2026-12-15 21:01 PST" "$tmp/out" && ok "PST: the 05:00 UTC cron goes on (Tuesday 9pm)" || fail "PST 05 cron: $(cat "$tmp/out")"

# Nothing changed: no branch, no PR, no dispatch.
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)"
if grep -q "Nothing changed" "$tmp/out" && ! logged "pr create" && ! logged "workflow run" && ! logged "git/refs "; then
    ok "unchanged inputs: no rerun"; else fail "unchanged: $(cat "$tmp/out")"; fi
logged "pr view 178" && ok "compares with the newest merged rerun PR (#178)" || fail "compared with: $(grep 'pr view' "$tmp/gh.log")"

# A new raid (raid loot changed): branch, draft PR with the record, simgear-follow started.
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r0)" NOW="2026-12-16 05:01 UTC"
if grep -q "raidloot (r0 -> r1)" "$tmp/out" && logged "ref=refs/heads/weekly/2026-12-15" && logged "--draft" &&
    logged "pr create -R o/prepped --base main --head weekly/2026-12-15" && logged "workflow run simgear-follow.yml -R o/psim --ref main" &&
    logged "parents[]=m1"; then ok "raid loot change: weekly/2026-12-15 draft PR + simgear-follow"
else fail "raid loot change: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
grep -A5 '```sim-inputs' "$tmp/gh.log" | grep -q "raidloot r1" && ok "the PR body holds the new record" || fail "no record in the PR body"
if logged "pr merge" || logged "pr ready"; then fail "touched a PR's merge state"; fi

# A SimGear change, and the branch name taken: weekly/<date>-2.
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.2 r1)" NOW="2026-12-16 05:01 UTC" FX_REFS='[{"ref":"refs/heads/weekly/2026-12-15"}]'
grep -q "simgear (0.19.2 -> 0.19.3)" "$tmp/out" && ok "SimGear change detected" || fail "simgear change: $(cat "$tmp/out")"
# (the fake answers every matching-refs call the same, so it can't show the -2 suffix landing; just that it looked)
logged "git/matching-refs/heads/weekly/2026-12-15-2" && ok "a taken branch name moves on to -2" || fail "branch suffix: $(cat "$tmp/gh.log")"

# Prepped's export side changed: a rerun.
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1 0000)"
grep -q "export (0000 -> $x_now)" "$tmp/out" && logged "pr create" && ok "export change: rerun" || fail "export change: $(cat "$tmp/out")"

# No record on the newest merged rerun: counts as changed.
weekly FX_MERGED="$merged"
grep -q "no sim-inputs record" "$tmp/out" && logged "pr create" && ok "no record: rerun" || fail "no record: $(cat "$tmp/out")"

# Dry run: reports, changes nothing.
weekly DRY_RUN=true FX_MERGED="$merged" FX_LATEST=v1.0.44
if grep -q "Would start" "$tmp/out" && grep -q '```sim-inputs' "$tmp/out" && ! grep -Eq "^gh (pr create|workflow run|issue (create|edit|close)|api .*git/(refs|commits) )" "$tmp/gh.log"; then
    ok "dry run: prints, changes nothing"; else fail "dry run: $(cat "$tmp/gh.log")"; fi

# A newer upstream tag alone: an issue, no rerun.
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)" FX_LATEST=v1.0.44
if logged "issue create -R o/psim --title wowsims/forever v1.0.44 available (pinned v1.0.37)" && ! logged "pr create"; then
    ok "new upstream tag alone: issue opened, no rerun"; else fail "upstream: $(cat "$tmp/gh.log")"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)" FX_LATEST=v1.0.45 FX_ISSUES='[{"number":7,"body":"<!-- weekly-rerun: upstream release -->"}]'
logged "issue edit 7 -R o/psim --title wowsims/forever v1.0.45" && ! logged "issue create" && ok "newer still: the same issue updated" || fail "issue update: $(cat "$tmp/gh.log")"
weekly FX_MERGED="$merged" FX_VIEW="$(stored 0.19.3 r1)" FX_LATEST=v1.0.9 FX_ISSUES='[{"number":7,"body":"<!-- weekly-rerun: upstream release -->"}]'
logged "issue close 7" && ok "pin is latest (v1.0.9 sorts below v1.0.37): issue closed" || fail "issue close: $(cat "$tmp/gh.log")"

# A rerun PR already open: nothing started.
weekly FX_OPEN='[{"number":5,"headRefName":"simgear/0.19.4"}]'
grep -q "a rerun PR is open" "$tmp/out" && ! logged "pr create" && ok "open rerun PR: nothing started" || fail "open PR: $(cat "$tmp/out")"

# simgear-follow.sh: which branch it follows, and the record.
printf 'Druid FERAL_CAT|exhaustive=true\n' > "$tmp/specs"
follow() {
    : > "$tmp/gh.log"
    env PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_TOKEN=fake REPO=o/prepped SPECS="$tmp/specs" MAX=2 \
        SIM_DIR="$sim" FX_SIMGEAR=0.19.4 FX_RAIDLOOT=r1 "$@" bash "$here/simgear-follow.sh" > "$tmp/out" 2>&1 ||
        { echo "(exit $?)" >> "$tmp/out"; }
}
both='[{"number":5,"headRefName":"weekly/2026-12-15","createdAt":"2026-12-16T05:00:00Z"},{"number":6,"headRefName":"simgear/0.19.4","createdAt":"2026-12-10T00:00:00Z"},{"number":8,"headRefName":"simgear/0.19.3","createdAt":"2026-12-09T00:00:00Z"}]'
weekly_only='[{"number":5,"headRefName":"weekly/2026-12-15","createdAt":"2026-12-16T05:00:00Z"}]'
follow FX_OPEN="$weekly_only"
grep -qx "No open SimGear update PR in o/prepped: nothing to do." "$tmp/out" && ok "default PREFIXES: as before, weekly PRs ignored" || fail "default prefixes: $(cat "$tmp/out")"
follow FX_OPEN="$both" PREFIXES="simgear/ weekly/"
grep -q "### SimGear update o/prepped#6 (simgear/0.19.4)" "$tmp/out" && ok "simgear/ first, newest of them (#6)" || fail "priority: $(cat "$tmp/out")"
logged "prepped_ref=simgear/0.19.4" && ok "dispatches on the simgear branch" || fail "dispatch: $(cat "$tmp/gh.log")"
follow FX_OPEN="$weekly_only" PREFIXES="simgear/ weekly/" PREPPED_TOKEN=pat RECORD=true
if grep -q "### Sim rerun o/prepped#5 (weekly/2026-12-15)" "$tmp/out" && logged "pr comment 5" && grep -q "simgear 0.19.4" "$tmp/gh.log" &&
    logged "contents/tools/simgear-pin.txt?ref=weekly/2026-12-15"; then ok "weekly PR followed, record added from its branch"
else fail "weekly follow: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
follow FX_OPEN="$weekly_only" PREFIXES="simgear/ weekly/" PREPPED_TOKEN=pat RECORD=true FX_VIEW="$(stored 0.19.3 r1)"
if logged "pr comment"; then fail "recorded twice: $(cat "$tmp/gh.log")"; else ok "a PR with a record gets no second one"; fi
follow FX_OPEN="$weekly_only" PREFIXES="simgear/ weekly/" PREPPED_TOKEN=pat
if logged "pr comment"; then fail "recorded without RECORD"; else ok "no record without RECORD=true"; fi

if [ "$fails" -gt 0 ]; then echo "$fails failed"; exit 1; fi
echo "all passed"
