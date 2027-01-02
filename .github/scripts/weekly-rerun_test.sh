#!/usr/bin/env bash
# Tests weekly-rerun.sh, sim-inputs.sh, upstream-gate.sh and rerun-follow.sh's branch choice, record and tag against a fixture prepped-sim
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
# A blob: git's own hash of its content, as GitHub answers.
if [[ "$*" == *"/git/blobs "* ]]; then
    sha=$(jq -rj .content | git hash-object --stdin)
    [ -z "${FX_BADBLOB:-}" ] || sha=bad
    echo "blob $sha" >> "$GH_LOG"; echo "$sha"; exit 0
fi
# A body sent on stdin (--input -) goes to the log too.
if [[ " $* " == *" --input - "* ]]; then cat >> "$GH_LOG"; fi
jqf=
args=("$@")
for i in "${!args[@]}"; do [ "${args[$i]}" = --jq ] && jqf=${args[$((i + 1))]}; done
out() { if [ -n "$jqf" ]; then jq -r "$jqf" <<< "$1"; else echo "$1"; fi; }
case "$*" in
    "pr list -R o/psim"*) out "${FX_BUMP:-[]}" ;;
    "api repos/o/psim/contents/go.mod"*) out "{\"content\":\"$(printf '%s\n' "${FX_GOMOD:-$DEF_GOMOD}" | base64 -w0)\"}" ;;
    "api repos/o/psim/git/matching-refs/heads/upstream/latest"*) out "${FX_BUMPREFS:-[]}" ;;
    "api repos/"*"/git/trees/beef?recursive=1"*) out "$(itemtree i-branch)" ;;
    "api repos/"*"/git/trees/"*"?recursive=1"*) out "${FX_TREE:-$(itemtree "$FX_ITEMS")}" ;;
    "api repos/"*"/git/trees"*) out '{"sha":"tr1"}' ;;
    "issue list"*) out "${FX_ISSUES:-[]}" ;;
    "pr list"*"--state open"*) out "${FX_OPEN:-[]}" ;;
    "pr list"*"--state merged"*) out "${FX_MERGED:-[]}" ;;
    "pr view"*) out "${FX_VIEW:-{\"body\":\"\",\"comments\":[]\}}" ;;
    "api repos/"*"/contents/tools?ref="*) out "${FX_TOOLS:-$DEF_TOOLS}" ;;
    "api repos/"*"/contents/Prepped/data?ref="*) out "${FX_DATA:-$DEF_DATA}" ;;
    "api repos/"*"/contents/Prepped/data/RaidLoot.lua"*) [ -z "${FX_LOOTFAIL:-}" ] || { echo '{"message":"Server Error"}'; exit 1; }; out "{\"sha\":\"$FX_RAIDLOOT\"}" ;;
    "api repos/o/prepped/commits/weekly/"*) out '{"sha":"beef"}' ;;
    "api repos/o/prepped/commits/c1"*) [ -z "${FX_READFAIL:-}" ] || exit 1; out '{"sha":"beef"}' ;;
    "api repos/"*"/commits/"*) out '{"sha":"0123456789abcdef"}' ;;
    "api repos/"*"/git/matching-refs/heads/"*) out "${FX_REFS:-[]}" ;;
    "api repos/"*"/git/ref/heads/main"*) out '{"object":{"sha":"m1"}}' ;;
    "api repos/"*"/git/commits/m1"*) out '{"tree":{"sha":"t1"}}' ;;
    "api repos/"*"/git/commits "*) out '{"sha":"c1"}' ;;
    "api repos/"*"/git/refs "*) out '{}' ;;
    "pr create -R o/psim"*) [ -z "${FX_PRFAIL:-}" ] || exit 1; echo "https://example.invalid/pull/9" ;;
    "pr create"*) echo "https://example.invalid/pull/9" ;;
    "run list"*) out "${FX_RUNS:-[]}" ;;
esac
GH
chmod +x "$tmp/bin/gh"
# Prepped's tools/ and Prepped/data listings (contents API), for the export part.
listing() { jq -n --args '$ARGS.positional as $a | [range(0; $a | length; 3) | {path: $a[.], sha: $a[. + 1], type: $a[. + 2]}]' "$@"; }
itemtree() { # blob, [files, default 18]: Prepped's recursive tree, nine classes' PreppedData_* and a file that doesn't count
    jq -n --arg b "$1" --argjson n "${2:-18}" '{truncated: false, tree: ([range(9) | "PreppedData_C\(["a","b","c","d","e","f","g","h","i"][.])/" + ("Data.lua", "Weights.lua")][:$n] | map({path: ., sha: $b}))}'
}
export -f itemtree
DEF_TOOLS=$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x2 file tools/smoke.lua x3 file)
DEF_DATA=$(listing Prepped/data/Excluded.lua e1 file Prepped/data/Overrides.lua o1 file Prepped/data/RaidLoot.lua r1 file \
    Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)
DEF_GOMOD=$(printf 'module github.com/o/psim\n\ngo 1.27.0\n\nrequire (\n\tgithub.com/wowsims/forever v1.0.37\n\tgoogle.golang.org/protobuf v1.36.12\n)\n')
export DEF_TOOLS DEF_DATA DEF_GOMOD

# A fixture prepped-sim: cmd/prepped-sim imports search, which imports profile; other/ is not imported.
sim="$tmp/sim"
mkdir -p "$sim/cmd/prepped-sim" "$sim/search" "$sim/profile" "$sim/other" "$sim/docs" "$sim/.github/actions/prepped-sim"
printf 'module example.com/psim\n\nrequire github.com/wowsims/forever v1.0.37\n' > "$sim/go.mod"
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

# A fixture Prepped checkout: its generator writes nine classes at the tag, refuses v9.9.9 as one that lost items.
prep="$tmp/prepped"
mkdir -p "$prep/tools"
cat > "$prep/tools/build_items.py" << 'PY'
import os, sys
a = sys.argv
db, tag, out = a[a.index("--write") + 1], a[a.index("--tag") + 1], a[a.index("--out") + 1]
assert open(db).read()
if tag == "v9.9.9": sys.exit("build_items.py: Druid has 9 items: more than 5% fewer")
for c in "Druid Hunter Mage Paladin Priest Rogue Shaman Warlock Warrior".split()[: 8 if tag == "v8.8.8" else 9]:
    os.makedirs("%s/PreppedData_%s" % (out, c), exist_ok=True)
    open("%s/PreppedData_%s/Data.lua" % (out, c), "w").write('PreppedItemData.%s.upstream = "%s"\n' % (c.upper(), tag))
print("wrote PreppedData_<Class> from db.json %s: Druid 1" % tag)
PY
echo '{}' > "$tmp/db.json"
git init --quiet -b main "$prep"
(cd "$prep" && python3 -I tools/build_items.py --write "$tmp/db.json" --tag v1.0.37 --out "$prep" > /dev/null && git add -A &&
    git -c user.name=t -c user.email=t@t commit --quiet -m seed)
prep_main=$(git -C "$prep" rev-parse HEAD)
export PREPPED_DIR="$prep" DB_JSON="$tmp/db.json"

# shellcheck source-path=SCRIPTDIR source=sim-inputs.sh
. "$here/sim-inputs.sh"
export SIM_DIR="$sim"
paths=$(sim_input_paths | tr '\n' ' ')
[ "$paths" = ".github/actions/prepped-sim cmd/prepped-sim go.mod go.sum profile search " ] &&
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
# The pin is not code: upstream records the tag, so merging a bump PR doesn't count twice.
echo v1.0.44 > "$sim/UPSTREAM_TAG"; sed -i 's/forever v1.0.37/forever v1.0.44/' "$sim/go.mod"; commit "pin moved"
[ "$(sim_code_hash)" = "$h0" ] && ok "pin moved (UPSTREAM_TAG, go.mod's forever line): hash same" || fail "pin moved: hash changed"
echo v1.0.37 > "$sim/UPSTREAM_TAG"; sed -i 's/forever v1.0.44/forever v1.0.37/' "$sim/go.mod"; commit "pin back"
change go.mod "require example.com/y v1.0.0" "another go.mod require" diff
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
xcase "tools/smoke.lua change" same FX_TOOLS="$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x2 file tools/smoke.lua x9 file)"
xcase "Excluded.lua change" diff FX_DATA="$(listing Prepped/data/Excluded.lua e2 file Prepped/data/Overrides.lua o1 file \
    Prepped/data/RaidLoot.lua r1 file Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)"
xcase "a new data file" diff FX_DATA="$(listing Prepped/data/Excluded.lua e1 file Prepped/data/Overrides.lua o1 file Prepped/data/New.lua n1 file \
    Prepped/data/RaidLoot.lua r1 file Prepped/data/SimRankings.lua s1 file Prepped/data/sim d1 dir)"
xcase "sim_export.lua change" diff FX_TOOLS="$(listing tools/sim_export.lua x7 file tools/simexport_lib.lua x2 file tools/smoke.lua x3 file)"
xcase "simexport_lib.lua change" diff FX_TOOLS="$(listing tools/sim_export.lua x1 file tools/simexport_lib.lua x7 file tools/smoke.lua x3 file)"
h=$(xh FX_TOOLS="$(listing tools/sim_export.lua x1 file)")
[ -z "$h" ] && ok "export: a missing export script gives no hash (the record then fails)" || fail "export with a missing script: $h"

# The items part: every class's Data.lua and Weights.lua, or nothing.
ih() { env PATH="$tmp/bin:$PATH" GH_LOG=/dev/null "$@" bash -c ". '$here/sim-inputs.sh'; prepped_items_hash o/prepped c1" 2> /dev/null; }
i_now=$(ih FX_ITEMS=i3)
[ -n "$i_now" ] && [ "$(ih FX_ITEMS=i4)" != "$i_now" ] && ok "items hash follows the data ($i_now)" || fail "items hash: $i_now"
[ "$(ih FX_TREE="$(itemtree i3 | jq '.tree += [{path: "PreppedData_Ca/PreppedData_Ca.toc", sha: "t"}, {path: "Prepped/Core.lua", sha: "t"}]')")" = "$i_now" ] &&
    ok "items: a toc or addon code change doesn't count" || fail "items: counts other files"
[ -z "$(ih FX_TREE="$(itemtree i3 17)")" ] && ok "items: a missing class file gives no hash (the record then fails)" || fail "items: 17 files accepted"
[ -z "$(ih FX_TREE="$(itemtree i3 | jq '.truncated = true')")" ] && ok "items: a cut-off listing gives no hash" || fail "items: truncated accepted"

rec=$(printf 'notes\n```sim-inputs\nupstream v1\n```\nmore\n```sim-inputs\r\nupstream v2\r\nitems i3\r\n```\r\n' | last_record)
[ "$(record_get upstream <<< "$rec")" = v2 ] && [ "$(record_get items <<< "$rec")" = i3 ] &&
    ok "last_record takes the last block (CRLF too)" || fail "last_record: '$rec'"

# weekly-rerun.sh with the fixtures; DRY_RUN unset (a real pass) unless given.
weekly() {
    : > "$tmp/gh.log"
    git -C "$prep" reset --quiet --hard; git -C "$prep" clean -qfd
    env PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_TOKEN=fake PREPPED_TOKEN=pat PREPPED_REPO=o/prepped SIM_REPO=o/psim \
        SIM_DIR="$sim" FX_ITEMS=i3 FX_RAIDLOOT=r1 "$@" bash "$here/weekly-rerun.sh" > "$tmp/out" 2>&1 ||
        { echo "(exit $?)" >> "$tmp/out"; }
}
logged() { grep -qF -- "$1" "$tmp/gh.log"; }
stored() { # a merged rerun PR whose body records these inputs (UP: its upstream, default v1.0.37)
    local r; r=$(printf 'upstream %s\nprepped-sim %s\nitems %s\nraidloot %s\nexport %s\n' "${UP:-v1.0.37}" "$h_now" "$1" "$2" "${3:-$x_now}")
    jq -n --arg b "$(record_block "$r")" '{body: $b, comments: []}'
}
merged='[{"number":178,"headRefName":"weekly/2026-12-08","mergedAt":"2026-12-11T00:00:00Z"},{"number":100,"headRefName":"weekly/2026-12-01","mergedAt":"2026-12-01T00:00:00Z"},{"number":120,"headRefName":"feature/x","mergedAt":"2026-12-12T00:00:00Z"}]'

# The schedule guard: each cron goes on only under its offset; a delay doesn't matter.
weekly SCHEDULE="0 5 * * 3" NOW="2026-07-08 04:00 UTC"
grep -q "nothing to do" "$tmp/out" && [ ! -s "$tmp/gh.log" ] && ok "PDT: the 05:00 UTC cron stops" || fail "PDT 05 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 4 * * 3" NOW="2026-07-08 05:40 UTC" FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)"
grep -q "Weekly sim rerun check (2026-07-07 22:40 PDT)" "$tmp/out" && ok "PDT: the 04:00 UTC cron goes on, late too" || fail "PDT 04 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 4 * * 3" NOW="2026-12-16 04:00 UTC"
grep -q "nothing to do" "$tmp/out" && ok "PST: the 04:00 UTC cron stops" || fail "PST 04 cron: $(cat "$tmp/out")"
weekly SCHEDULE="0 5 * * 3" NOW="2026-12-16 05:01 UTC" FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)"
grep -q "2026-12-15 21:01 PST" "$tmp/out" && ok "PST: the 05:00 UTC cron goes on (Tuesday 9pm)" || fail "PST 05 cron: $(cat "$tmp/out")"

# Nothing changed: no branch, no PR, no dispatch.
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)"
if grep -q "Nothing changed" "$tmp/out" && ! logged "pr create" && ! logged "workflow run" && ! logged "git/refs "; then
    ok "unchanged inputs: no rerun"; else fail "unchanged: $(cat "$tmp/out")"; fi
logged "pr view 178" && ok "compares with the newest merged rerun PR (#178)" || fail "compared with: $(grep 'pr view' "$tmp/gh.log")"

# A new raid (raid loot changed): branch, draft PR with the record, rerun-follow started.
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r0)" NOW="2026-12-16 05:01 UTC"
if grep -q "raidloot (r0 -> r1)" "$tmp/out" && logged "ref=refs/heads/weekly/2026-12-15" && logged "--draft" &&
    logged "pr create -R o/prepped --base main --head weekly/2026-12-15" && logged "workflow run rerun-follow.yml -R o/psim --ref main" &&
    logged "parents[]=$prep_main"; then ok "raid loot change: weekly/2026-12-15 draft PR + rerun-follow"
else fail "raid loot change: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
grep -A5 '```sim-inputs' "$tmp/gh.log" | grep -q "raidloot r1" && ok "the PR body holds the new record" || fail "no record in the PR body"
if logged "pr merge" || logged "pr ready"; then fail "touched a PR's merge state"; fi

# The new commit can't be read back: stopped before there is a branch, so the next try starts clean.
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r0)" NOW="2026-12-16 05:01 UTC" FX_READFAIL=1 || true
if logged "git/commits " && ! logged "git/refs " && ! logged "pr create" && ! logged "workflow run"; then ok "record unreadable: no branch left behind"
else fail "record unreadable: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi

# gh prints a failed read's error body: not a raid loot value. Called in $( ), as weekly-rerun.sh does: set -e is off there.
if rec=$(env PATH="$tmp/bin:$PATH" GH_LOG=/dev/null PREPPED_REPO=o/prepped SIM_DIR="$sim" FX_ITEMS=i3 FX_RAIDLOOT=r1 FX_LOOTFAIL=1 \
    bash -c ". '$here/sim-inputs.sh'; r=\$(sim_inputs) && echo \"\$r\"" 2>/dev/null); then fail "raid loot read failed, record made: $rec"; else ok "a failed raid loot read makes no record"; fi

# New item data, and the branch name taken: weekly/<date>-2.
weekly FX_MERGED="$merged" FX_VIEW="$(stored i2 r1)" NOW="2026-12-16 05:01 UTC" FX_REFS='[{"ref":"refs/heads/weekly/2026-12-15"}]'
grep -q "items (i2 -> $i_now)" "$tmp/out" && ok "item data change detected" || fail "items change: $(cat "$tmp/out")"
# (the fake answers every matching-refs call the same, so it can't show the -2 suffix landing; just that it looked)
logged "git/matching-refs/heads/weekly/2026-12-15-2" && ok "a taken branch name moves on to -2" || fail "branch suffix: $(cat "$tmp/gh.log")"

# Prepped's export side changed: a rerun.
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1 0000)"
grep -q "export (0000 -> $x_now)" "$tmp/out" && logged "pr create" && ok "export change: rerun" || fail "export change: $(cat "$tmp/out")"

# The gate fell back to a tag older than the last merged rerun's (the pin lags the weeks' tags): rankings would go
# backwards, so nothing starts and the run fails. The same for a record that names no tag. v1.0.100 > v1.0.44 as versions.
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.100 stored i2 r1)" SIM_UPSTREAM=v1.0.44
if grep -q "older than v1.0.100" "$tmp/out" && grep -q "(exit 1)" "$tmp/out" && ! logged "pr create -R o/prepped" &&
    ! logged "workflow run" && ! logged "repos/o/prepped/git/refs "; then ok "older tag than the last rerun's: no rerun, the run fails"
else fail "older tag: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(UP=unknown stored i2 r1)"
grep -q "(exit 1)" "$tmp/out" && ! logged "pr create -R o/prepped" && ok "a record with no readable tag: no rerun" || fail "unreadable tag: $(cat "$tmp/out")"
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.44 stored i2 r1)" SIM_UPSTREAM=v1.0.44
logged "pr create -R o/prepped" && ok "the same tag as the last rerun's: rerun" || fail "same tag: $(cat "$tmp/out")"

# No record on the newest merged rerun: counts as changed.
weekly FX_MERGED="$merged"
grep -q "no sim-inputs record" "$tmp/out" && logged "pr create" && ok "no record: rerun" || fail "no record: $(cat "$tmp/out")"

# Dry run: reports, changes nothing.
weekly DRY_RUN=true FX_MERGED="$merged" FX_LATEST=v1.0.44
if grep -q "Would start" "$tmp/out" && grep -q '```sim-inputs' "$tmp/out" && ! grep -Eq "^gh (pr create|workflow run|issue (create|edit|close)|api .*git/(refs|commits) )" "$tmp/gh.log"; then
    ok "dry run: prints, changes nothing"; else fail "dry run: $(cat "$tmp/gh.log")"; fi

# This week's tag (the gate's) newer than the pin: the rerun runs on it, and the rolling bump PR moves the pin to it.
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 UPSTREAM_NEWEST=v1.0.44
grep -q "upstream (v1.0.37 -> v1.0.44)" "$tmp/out" && logged "pr create -R o/prepped" && ok "a new tag alone: rerun" ||
    fail "new tag rerun: $(cat "$tmp/out")"
grep -A5 '```sim-inputs' "$tmp/gh.log" | grep -q "upstream v1.0.44" && ok "the rerun's record names the week's tag" || fail "record tag: $(cat "$tmp/gh.log")"
if logged "ref=refs/heads/upstream/latest" && logged "pr create -R o/psim --base main --head upstream/latest --draft" &&
    grep -qF '"content": "v1.0.44\n"' "$tmp/gh.log" && grep -q 'github.com/wowsims/forever v1.0.44' "$tmp/gh.log" &&
    grep -q 'google.golang.org/protobuf v1.36.12' "$tmp/gh.log"; then ok "bump PR: upstream/latest from main, UPSTREAM_TAG and go.mod moved, draft"
else fail "bump PR: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
if logged "issue create" || logged "pr merge" || logged "pr ready"; then fail "bump: an issue, or touched a merge: $(cat "$tmp/gh.log")"; else ok "bump: no issue, nothing merged"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.45 FX_BUMP='[{"number":12}]' \
    FX_BUMPREFS='[{"ref":"refs/heads/upstream/latest"}]'
if logged "api -X PATCH repos/o/psim/git/refs/heads/upstream/latest" && logged "pr edit 12 -R o/psim --title Pin wowsims/forever v1.0.45" &&
    ! logged "pr create -R o/psim"; then ok "next week's tag: the same bump PR and branch moved"
else fail "bump update: $(cat "$tmp/gh.log")"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 FX_PRFAIL=1
grep -q "couldn't open the bump PR" "$tmp/out" && logged "pr create -R o/prepped" && ok "bump PR refused: said so, the rerun still starts" ||
    fail "bump PR refused: $(cat "$tmp/out")"
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 DRY_RUN=true
if logged "o/psim/git/trees" || logged "pr create" || logged "git/refs "; then fail "dry run bump: $(cat "$tmp/gh.log")"
else grep -q "Would move upstream/latest" "$tmp/out" && ok "dry run: bump reported, nothing pushed" || fail "dry run bump: $(cat "$tmp/out")"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" FX_BUMP='[{"number":12}]'
logged "pr close 12 -R o/psim" && ! logged "o/psim/git/trees" && ok "this week's tag is the pin: bump PR closed" || fail "bump close: $(cat "$tmp/gh.log")"

# Merging the bump PR after the rerun on its tag: the pin and the record agree, no second rerun.
UP=v1.0.44 stored_44=$(UP=v1.0.44 stored "$i_now" r1)
echo v1.0.44 > "$sim/UPSTREAM_TAG"; sed -i 's/forever v1.0.37/forever v1.0.44/' "$sim/go.mod"; commit "bump merged"
weekly FX_MERGED="$merged" FX_VIEW="$stored_44"
grep -q "Nothing changed" "$tmp/out" && ok "bump PR merged after its rerun: no rerun" || fail "bump merged: $(cat "$tmp/out")"
echo v1.0.37 > "$sim/UPSTREAM_TAG"; sed -i 's/forever v1.0.44/forever v1.0.37/' "$sim/go.mod"; commit "pin back again"

# The weekly branch holds Prepped's item data at the week's tag, and the record is that branch's.
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.37 stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44
if [ "$(grep -c '^blob ' "$tmp/gh.log")" = 9 ] && logged '"path": "PreppedData_Druid/Data.lua"' && logged "tree=tr1" &&
    logged "blob $(printf 'PreppedItemData.DRUID.upstream = "v1.0.44"\n' | git hash-object --stdin)" &&
    logged "$(git -C "$prep" rev-parse 'HEAD^{tree}')"; then ok "new tag: nine classes' data at v1.0.44 committed on main's tree"
else fail "item data commit: $(cat "$tmp/out" "$tmp/gh.log")"; fi
grep -A5 '```sim-inputs' "$tmp/gh.log" | grep -q "items $(ih FX_ITEMS=i-branch)" && ok "the record's items are the branch's" || fail "record items: $(cat "$tmp/gh.log")"
grep -q "^wrote PreppedData_<Class> from db.json v1.0.44" "$tmp/gh.log" && ok "the PR body says what the item data is" || fail "PR body item data"
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.37 stored "$i_now" r0)"
if logged "git/blobs" || logged "o/prepped/git/trees --input"; then fail "same tag: committed files: $(cat "$tmp/gh.log")"
else logged "tree=$(git -C "$prep" rev-parse 'HEAD^{tree}')" && ok "item data already at the tag: an empty commit" || fail "same tag: $(cat "$tmp/gh.log")"; fi
for t in v9.9.9 v8.8.8; do
    weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.37 stored "$i_now" r1)" SIM_UPSTREAM=$t
    if grep -q "no rerun started" "$tmp/out" && grep -q "(exit 1)" "$tmp/out" && ! logged "o/prepped/git/refs" && ! logged "pr create -R o/prepped" &&
        ! logged "workflow run"; then ok "item data refused ($t): nothing started"
    else fail "refused $t: $(cat "$tmp/out")"; fi
done
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.37 stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 FX_BADBLOB=1
grep -q "not the file made here" "$tmp/out" && ! logged "o/prepped/git/refs" && ok "a file GitHub stored wrong: nothing started" || fail "bad blob: $(cat "$tmp/out")"
weekly FX_MERGED="$merged" FX_VIEW="$(UP=v1.0.37 stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 DRY_RUN=true
[ -z "$(git -C "$prep" status --porcelain)" ] && grep -q "item data at v1.0.44" "$tmp/out" && ok "dry run: the checkout left as it was" || fail "dry run item data: $(cat "$tmp/out")"

# item-tag.sh: a weekly run's item data and engine share a tag.
tagcheck() { (cd "$prep" && bash "$here/item-tag.sh" Druid "$1" "$2"); }
tagcheck v1.0.37 weekly/2026-12-15 > /dev/null && ok "item tag: the same" || fail "item tag: same refused"
tagcheck v1.0.44 weekly/2026-12-15 > /dev/null && fail "item tag: weekly mismatch let by" || ok "item tag: a weekly mismatch stops the run"
tagcheck v1.0.44 main | grep -q "::warning::" && ok "item tag: another ref warns" || fail "item tag: main"

# The gate's failures: one issue, updated, closed once clean; the old release issue closed.
gate='[{"number":8,"body":"<!-- weekly-rerun: upstream gate -->"}]'
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 UPSTREAM_NEWEST=v1.0.45 GATE_FAILURES="v1.0.45: go test failed"
if logged "issue create -R o/psim --title wowsims/forever v1.0.45 fails prepped-sim's checks (simming v1.0.44)" &&
    logged "v1.0.45: go test failed"; then ok "newest tag fails: issue names it and the fallback"
else fail "gate issue: $(cat "$tmp/gh.log")"; fi
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.44 UPSTREAM_NEWEST=v1.0.46 GATE_FAILURES="v1.0.46: go vet failed" FX_ISSUES="$gate"
logged "issue edit 8 -R o/psim --title wowsims/forever v1.0.46" && ! logged "issue create" && ok "still failing: the same issue updated" || fail "gate issue update: $(cat "$tmp/gh.log")"
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" SIM_UPSTREAM=v1.0.46 FX_ISSUES="$gate"
logged "issue close 8" && ok "clean week: gate issue closed" || fail "gate issue close: $(cat "$tmp/gh.log")"
weekly FX_MERGED="$merged" FX_VIEW="$(stored "$i_now" r1)" FX_ISSUES='[{"number":7,"body":"<!-- weekly-rerun: upstream release -->"}]'
logged "issue close 7" && ok "the old release-available issue is closed" || fail "old issue: $(cat "$tmp/gh.log")"

# The schedule phase: go=true or go=false, nothing else.
# (GITHUB_OUTPUT set here: on a runner the environment already has one.)
: > "$tmp/ghout"
weekly PHASE=schedule SCHEDULE="0 5 * * 3" NOW="2026-07-08 04:00 UTC" GITHUB_OUTPUT="$tmp/ghout"
grep -qx "go=false" "$tmp/ghout" && [ ! -s "$tmp/gh.log" ] && ok "schedule phase: wrong cron, go=false" || fail "schedule phase false: $(cat "$tmp/out" "$tmp/ghout")"
: > "$tmp/ghout"
weekly PHASE=schedule SCHEDULE="0 4 * * 3" NOW="2026-07-08 04:00 UTC" GITHUB_OUTPUT="$tmp/ghout"
grep -qx "go=true" "$tmp/ghout" && [ ! -s "$tmp/gh.log" ] && ok "schedule phase: Tuesday 9pm, go=true" || fail "schedule phase true: $(cat "$tmp/out" "$tmp/ghout")"

# upstream-gate.sh: the newest tag that passes, newest first, at most MAX_TRIES; else the pin.
printf '#!/usr/bin/env bash\ncase " $FAIL_TAGS " in *" $1 "*) echo "go test"; exit 1 ;; esac\n' > "$tmp/bin/gatecheck"
chmod +x "$tmp/bin/gatecheck"
gate_run() {
    : > "$tmp/gate.out"
    env SIM_DIR="$sim" GITHUB_OUTPUT="$tmp/gate.out" LOG_DIR="$tmp/gatelogs" GATE_CHECK="$tmp/bin/gatecheck" \
        FX_TAGS="$(printf 'v1.0.9\nv1.0.36\nv1.0.37\nv1.0.44\nv1.0.45\nv1.0.46\nnightly\nv1.0.46-rc1\n')" "$@" \
        bash "$here/upstream-gate.sh" 2> /dev/null
}
gate_run FAIL_TAGS=""
grep -qx "tag=v1.0.46" "$tmp/gate.out" && grep -qx "newest=v1.0.46" "$tmp/gate.out" && ! grep -q "failed" "$tmp/gate.out" &&
    ok "gate: newest passes, taken" || fail "gate newest: $(cat "$tmp/gate.out")"
gate_run FAIL_TAGS="v1.0.46"
grep -qx "tag=v1.0.45" "$tmp/gate.out" && grep -qx "v1.0.46: go test failed" "$tmp/gate.out" &&
    ok "gate: newest fails, falls back to v1.0.45" || fail "gate fallback: $(cat "$tmp/gate.out")"
gate_run FAIL_TAGS="v1.0.46 v1.0.45 v1.0.44"
grep -qx "tag=v1.0.37" "$tmp/gate.out" && [ "$(grep -c "failed" "$tmp/gate.out")" = 3 ] &&
    ok "gate: nothing newer passes, the pin" || fail "gate all fail: $(cat "$tmp/gate.out")"
gate_run FAIL_TAGS="v1.0.46 v1.0.45" MAX_TRIES=1
grep -qx "tag=v1.0.37" "$tmp/gate.out" && grep -q "stopped after 1" "$tmp/gate.out" && ok "gate: MAX_TRIES caps the checks" || fail "gate max: $(cat "$tmp/gate.out")"
gate_run FX_TAGS="$(printf 'v1.0.9\nv1.0.37\n')"
grep -qx "tag=v1.0.37" "$tmp/gate.out" && grep -qx "newest=v1.0.37" "$tmp/gate.out" && ok "gate: pin is newest, nothing checked" || fail "gate none newer: $(cat "$tmp/gate.out")"
[ "$(cat "$sim/UPSTREAM_TAG")" = v1.0.37 ] && ok "gate: checkout's pin left as it was" || fail "gate moved the pin"

# A rerun PR already open: nothing started.
weekly FX_OPEN='[{"number":5,"headRefName":"weekly/2026-12-08"}]'
grep -q "a rerun PR is open" "$tmp/out" && ! logged "pr create" && ok "open rerun PR: nothing started" || fail "open PR: $(cat "$tmp/out")"

# rerun-follow.sh: which branch it follows, and the record.
printf 'Druid FERAL_CAT|exhaustive=true\n' > "$tmp/specs"
follow() {
    : > "$tmp/gh.log"
    env PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_TOKEN=fake REPO=o/prepped SPECS="$tmp/specs" MAX=2 \
        SIM_DIR="$sim" FX_ITEMS=i3 FX_RAIDLOOT=r1 "$@" bash "$here/rerun-follow.sh" > "$tmp/out" 2>&1 ||
        { echo "(exit $?)" >> "$tmp/out"; }
}
both='[{"number":5,"headRefName":"weekly/2026-12-15","createdAt":"2026-12-16T05:00:00Z"},{"number":6,"headRefName":"simgear/0.19.4","createdAt":"2026-12-10T00:00:00Z"},{"number":4,"headRefName":"weekly/2026-12-08","createdAt":"2026-12-09T00:00:00Z"}]'
weekly_only='[{"number":5,"headRefName":"weekly/2026-12-15","createdAt":"2026-12-16T05:00:00Z"}]'
follow FX_OPEN='[{"number":6,"headRefName":"simgear/0.19.4","createdAt":"2026-12-10T00:00:00Z"}]'
grep -qx "No open rerun PR (weekly/) in o/prepped: nothing to do." "$tmp/out" && ok "no weekly PR: nothing to do" || fail "no weekly PR: $(cat "$tmp/out")"
follow FX_OPEN="$both"
grep -q "### Sim rerun o/prepped#5 (weekly/2026-12-15)" "$tmp/out" && ok "the newest weekly PR (#5)" || fail "which PR: $(cat "$tmp/out")"
logged "prepped_ref=weekly/2026-12-15" && ok "dispatches on the weekly branch" || fail "dispatch: $(cat "$tmp/gh.log")"
follow FX_OPEN="$weekly_only" PREPPED_TOKEN=pat RECORD=true
if grep -q "### Sim rerun o/prepped#5 (weekly/2026-12-15)" "$tmp/out" && logged "pr comment 5" && grep -q "items $(ih FX_ITEMS=i-branch)" "$tmp/gh.log" &&
    logged "/commits/weekly/2026-12-15"; then ok "weekly PR followed, record added from its branch"
else fail "weekly follow: $(cat "$tmp/out"; cat "$tmp/gh.log")"; fi
follow FX_OPEN="$weekly_only" PREPPED_TOKEN=pat RECORD=true FX_VIEW="$(stored "$i_now" r1)"
if logged "pr comment"; then fail "recorded twice: $(cat "$tmp/gh.log")"; else ok "a PR with a record gets no second one"; fi
follow FX_OPEN="$weekly_only" PREPPED_TOKEN=pat
if logged "pr comment"; then fail "recorded without RECORD"; else ok "no record without RECORD=true"; fi

follow FX_OPEN="$weekly_only" FX_VIEW="$(UP=v1.0.44 stored "$i_now" r1)"
logged "upstream_tag=v1.0.44" && ok "dispatches on the rerun record's tag" || fail "follow tag: $(cat "$tmp/gh.log")"
follow FX_OPEN="$weekly_only"
if logged "upstream_tag="; then fail "no record, but a tag: $(cat "$tmp/gh.log")"; else ok "no record: run.yml's default (the pin)"; fi

if [ "$fails" -gt 0 ]; then echo "$fails failed"; exit 1; fi
echo "all passed"
