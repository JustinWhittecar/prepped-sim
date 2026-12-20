#!/usr/bin/env bash
# Tests upstream-bump.sh against a fixture prepped-sim checkout (with a bare origin) and a fake gh that answers from
# fixtures and logs every call. Run from anywhere: bash .github/scripts/upstream-bump_test.sh. Exits non-zero if
# anything failed.
# shellcheck disable=SC2015 # ok() always succeeds
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
ok() { echo "ok: $*"; }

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
    "api repos/wowsims/forever/compare/"*) out "${FX_COMPARE:-{\"files\":[]\}}" ;;
    "pr list"*"--state all"*) out "${FX_SEEN:-[]}" ;;
    "pr list"*"--state open"*) out "${FX_OPEN:-[]}" ;;
    "pr create"*) echo "https://example.invalid/pull/9" ;;
    "api repos/"*"/check-runs"*) [ -z "${FX_API_FAILS:-}" ] || exit 1; out "${FX_COMMIT_RUNS:-{\"check_runs\":[]\}}" ;;
    "api repos/"*"/status"*) out "${FX_STATUSES:-{\"statuses\":[]\}}" ;;
    "pr view"*statusCheckRollup*) out "${FX_CHECKS:-{\"headRefOid\":\"abc123\",\"statusCheckRollup\":[]\}}" ;;
    "pr view"*comments*) out "${FX_COMMENTS:-{\"comments\":[]\}}" ;;
    "pr merge"*) [ -z "${FX_MERGE_FAILS:-}" ] || exit 1 ;;
esac
GH
chmod +x "$tmp/bin/gh"

# A fresh fixture checkout pinned at v1.0.52, its origin a bare repo.
fixture() {
    rm -rf "$tmp/origin.git" "$tmp/sim"
    git init -q --bare "$tmp/origin.git"
    mkdir -p "$tmp/sim/.github/scripts" "$tmp/sim/profile" "$tmp/sim/heal" "$tmp/sim/tank"
    cp "$here/upstream-bump.sh" "$here/checks-verdict.sh" "$tmp/sim/.github/scripts/"
    echo v1.0.52 > "$tmp/sim/UPSTREAM_TAG"
    printf 'module x\n\nrequire (\n\tgithub.com/wowsims/forever v1.0.52\n)\n\nreplace github.com/wowsims/forever => ../src/forever\n' > "$tmp/sim/go.mod"
    for f in profile/specmap.json heal/specmap.json tank/specs.json; do
        printf '{\n  "engine": "wowsims/forever v1.0.52",\n  "specs": []\n}\n' > "$tmp/sim/$f"
    done
    git -C "$tmp/sim" init -q -b main
    git -C "$tmp/sim" -c user.name=t -c user.email=t@t add -A
    git -C "$tmp/sim" -c user.name=t -c user.email=t@t commit -qm fixture
    git -C "$tmp/sim" remote add origin "$tmp/origin.git"
    git -C "$tmp/sim" push -q origin main
}
run() {
    : > "$tmp/gh.log"
    PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" SIM_REPO=o/psim GH_TOKEN=x SUMMARY=/dev/stdout \
        bash "$tmp/sim/.github/scripts/upstream-bump.sh" > "$tmp/out" 2>&1
}
logged() { grep -qF -- "$1" "$tmp/gh.log"; }

# A newer release: the pin moves in all five places, upstream/<tag> is pushed, a PR opened, test.yml started.
fixture
FX_LATEST=v1.0.57 FX_COMPARE='{"files":[{"filename":"ui/specs/warrior/dps/presets.ts"},{"filename":"sim/core/x.go"}]}' run || fail "bump exited non-zero: $(cat "$tmp/out")"
if [ "$(cat "$tmp/sim/UPSTREAM_TAG")" = v1.0.57 ] && grep -q "github.com/wowsims/forever v1.0.57$" "$tmp/sim/go.mod" &&
    grep -q "=> ../src/forever" "$tmp/sim/go.mod" &&
    [ "$(grep -l '"engine": "wowsims/forever v1.0.57"' "$tmp/sim"/{profile,heal}/specmap.json "$tmp/sim/tank/specs.json" | wc -l)" = 3 ]; then
    ok "newer release: UPSTREAM_TAG, go.mod and the three engine lines name it"; else fail "edits: $(git -C "$tmp/sim" diff main)"; fi
git -C "$tmp/origin.git" rev-parse -q --verify refs/heads/upstream/v1.0.57 > /dev/null &&
    ok "upstream/v1.0.57 pushed" || fail "branch not pushed: $(cat "$tmp/out")"
if logged "pr create -R o/psim --head upstream/v1.0.57 --base main --title Pin wowsims/forever v1.0.57" &&
    logged '- `ui/specs/warrior/dps/presets.ts`' && ! logged "sim/core/x.go"; then
    ok "PR opened, its body lists the ui/specs change only"; else fail "pr create: $(cat "$tmp/gh.log")"; fi
logged "workflow run test.yml -R o/psim --ref upstream/v1.0.57" && ok "test.yml started on the branch" || fail "no test run: $(cat "$tmp/gh.log")"

# The pin is the latest release, or newer than it (v1.0.9 sorts below v1.0.52): nothing.
for tag in v1.0.52 v1.0.9; do
    fixture
    FX_LATEST=$tag run || fail "$tag exited non-zero"
    if ! logged "pr create" && [ "$(cat "$tmp/sim/UPSTREAM_TAG")" = v1.0.52 ]; then ok "latest $tag: nothing done"; else fail "latest $tag: $(cat "$tmp/gh.log")"; fi
done

# Already handled: a PR for upstream/<tag> in any state, or an open PR moving the pin by hand.
fixture
FX_LATEST=v1.0.57 FX_SEEN='[{"number":60,"state":"CLOSED"}]' run || fail "seen exited non-zero"
! logged "pr create" && grep -q "#60 CLOSED" "$tmp/out" && ok "a closed upstream/<tag> PR: left alone" || fail "seen: $(cat "$tmp/out")"
fixture
FX_LATEST=v1.0.57 FX_OPEN='[{"number":54,"files":[{"path":"UPSTREAM_TAG"},{"path":"go.mod"}]},{"number":55,"files":[{"path":"README.md"}]}]' run || fail "moving exited non-zero"
if ! logged "pr create" && grep -q "#54 already moves the pin" "$tmp/out" && ! grep -q "#55" "$tmp/out"; then
    ok "an open hand bump: left alone"; else fail "moving: $(cat "$tmp/out")"; fi

# A pin line the script doesn't know (go.mod disagrees with UPSTREAM_TAG): fail, push nothing.
fixture
sed -i 's/forever v1.0.52$/forever v1.0.50/' "$tmp/sim/go.mod"
if FX_LATEST=v1.0.57 run; then fail "unknown go.mod shape exited zero"; else ok "unknown go.mod shape: fails"; fi
! logged "pr create" && ! git -C "$tmp/origin.git" rev-parse -q --verify refs/heads/upstream/v1.0.57 > /dev/null &&
    ok "and pushes nothing" || fail "pushed anyway: $(cat "$tmp/gh.log")"

# DRY_RUN: no branch, no PR, no run.
fixture
: > "$tmp/gh.log"
PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" SIM_REPO=o/psim GH_TOKEN=x DRY_RUN=true FX_LATEST=v1.0.57 \
    bash "$tmp/sim/.github/scripts/upstream-bump.sh" > "$tmp/out" 2>&1 || fail "dry run exited non-zero"
if ! logged "pr create" && ! logged "workflow run" && grep -q "(dry run) gh pr create" "$tmp/out" &&
    ! git -C "$tmp/origin.git" rev-parse -q --verify refs/heads/upstream/v1.0.57 > /dev/null; then
    ok "dry run changes nothing upstream"; else fail "dry run: $(cat "$tmp/gh.log")"; fi

# Owner 2026-12-16: an open upstream/<tag> PR merges once every check on its head commit passed, then the pass ends.
OPEN_BUMP='[{"number":61,"headRefName":"upstream/v1.0.57","headRefOid":"abc123","files":[{"path":"UPSTREAM_TAG"}]},{"number":54,"headRefName":"feat/hand","headRefOid":"def456","files":[{"path":"UPSTREAM_TAG"}]}]'
PASSED='{"headRefOid":"abc123","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"SUCCESS"}]}'
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED run || fail "merge pass exited non-zero: $(cat "$tmp/out")"
if logged "pr merge 61 -R o/psim --merge --delete-branch --match-head-commit abc123" && ! logged "pr merge 54" && ! logged "pr create"; then
    ok "checks passed: the upstream PR merges (its head commit), the hand bump doesn't, no new PR this pass"
else fail "merge: $(cat "$tmp/gh.log")"; fi
for case in 'pending|{"headRefOid":"abc123","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"IN_PROGRESS","conclusion":""}]}' \
    'none|{"headRefOid":"abc123","statusCheckRollup":[]}' 'pending|{"headRefOid":"abc123","statusCheckRollup":[{"state":"PENDING"}]}'; do
    fixture
    FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=${case#*|} run || fail "${case%%|*} exited non-zero"
    if ! logged "pr merge" && ! logged "pr comment" && grep -q "checks ${case%%|*}" "$tmp/out"; then
        ok "checks ${case%%|*}: waits"; else fail "${case%%|*}: $(cat "$tmp/gh.log") $(cat "$tmp/out")"; fi
done
FAILED='{"headRefOid":"abc123","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"FAILURE"}]}'
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$FAILED run || fail "failed exited non-zero"
if ! logged "pr merge" && logged "pr comment 61" && grep -q "a check failed" "$tmp/out"; then
    ok "a failed check: not merged, one comment"; else fail "failed: $(cat "$tmp/gh.log")"; fi
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$FAILED FX_COMMENTS='{"comments":[{"body":"<!-- upstream-bump: checks failed -->\nA check failed"}]}' run || fail "failed again exited non-zero"
! logged "pr comment" && ok "a failed check, already said: no second comment" || fail "commented twice: $(cat "$tmp/gh.log")"
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED FX_MERGE_FAILS=1 run || fail "merge refused exited non-zero"
grep -q "won't merge" "$tmp/out" && ! logged "pr create" && ok "merge refused (new commit or conflict): reported, left open" || fail "refused: $(cat "$tmp/out")"
fixture
: > "$tmp/gh.log"
PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" SIM_REPO=o/psim GH_TOKEN=x DRY_RUN=true FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED \
    bash "$tmp/sim/.github/scripts/upstream-bump.sh" > "$tmp/out" 2>&1 || fail "dry merge exited non-zero"
! logged "pr merge" && grep -q "(dry run) gh pr merge 61" "$tmp/out" && ok "dry run: no merge" || fail "dry merge: $(cat "$tmp/gh.log")"

# 2026-12-19, #59: test.yml started by workflow_dispatch failed, but the PR's statusCheckRollup leaves such runs out, so
# the pass read "none" and waited forever. The head commit's own check runs and statuses count too.
EMPTY='{"headRefOid":"abc123","statusCheckRollup":[]}'
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$EMPTY FX_COMMIT_RUNS='{"check_runs":[{"status":"completed","conclusion":"failure"}]}' run || fail "dispatch failure exited non-zero"
if ! logged "pr merge" && logged "api repos/o/psim/commits/abc123/check-runs" && logged "pr comment 61" && grep -q "a check failed" "$tmp/out"; then
    ok "a dispatched run failed on the head commit (not in the PR rollup): failed, not merged"; else fail "dispatch failure: $(cat "$tmp/gh.log") $(cat "$tmp/out")"; fi
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED FX_COMMIT_RUNS='{"check_runs":[{"status":"in_progress","conclusion":null}]}' run || fail "dispatch running exited non-zero"
! logged "pr merge" && grep -q "checks pending" "$tmp/out" && ok "rollup passed, a dispatched run still going: waits" || fail "dispatch running: $(cat "$tmp/out")"
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$EMPTY FX_COMMIT_RUNS='{"check_runs":[{"status":"completed","conclusion":"success"}]}' run || fail "dispatch passed exited non-zero"
logged "pr merge 61" && ok "only a dispatched run, passed: merges" || fail "dispatch passed: $(cat "$tmp/gh.log")"
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED FX_STATUSES='{"statuses":[{"state":"failure"}]}' run || fail "status failure exited non-zero"
! logged "pr merge" && grep -q "a check failed" "$tmp/out" && ok "a failed commit status: not merged" || fail "status failure: $(cat "$tmp/out")"
fixture
FX_LATEST=v1.0.60 FX_OPEN=$OPEN_BUMP FX_CHECKS=$PASSED FX_API_FAILS=1 run || fail "unreadable exited non-zero"
! logged "pr merge" && ! logged "pr comment" && grep -q "can't read its checks" "$tmp/out" && ok "commit checks unreadable: not merged" || fail "unreadable: $(cat "$tmp/out")"

[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
