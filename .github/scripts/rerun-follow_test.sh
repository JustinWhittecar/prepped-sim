#!/usr/bin/env bash
# Tests rerun-follow.sh's merge step (owner 2026-12-16: an upstream update PR merges into Prepped's main once every
# spec's sim is in with none failed and every check passed) against a fake gh that answers from fixtures and logs
# every call. Run from anywhere: bash .github/scripts/rerun-follow_test.sh. Exits non-zero if anything failed.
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
    "pr list"*"--base"*) out "${FX_SIMS:-[]}" ;;
    "pr list"*) out '[{"number":274,"headRefName":"weekly/2026-12-15","createdAt":"2026-12-15T05:25:01Z"}]' ;;
    "run list"*) out "$FX_RUNS" ;;
    "api repos/"*"/check-runs"*) [ -z "${FX_API_FAILS:-}" ] || exit 1; out "${FX_COMMIT_RUNS:-{\"check_runs\":[]\}}" ;;
    "api repos/"*"/status"*) out "${FX_STATUSES:-{\"statuses\":[]\}}" ;;
    "pr view"*statusCheckRollup*) out "$FX_CHECKS" ;;
    "pr view"*isDraft*) out "{\"isDraft\":${FX_DRAFT:-false},\"headRefOid\":\"abc123\"}" ;;
    "pr view"*comments*) out '{"comments":[]}' ;;
esac
GH
chmod +x "$tmp/bin/gh"
printf 'FERAL_CAT\nFURY\n' > "$tmp/specs"
runs() { # conclusions for FERAL_CAT and FURY
    printf '[{"displayTitle":"FERAL_CAT @ weekly/2026-12-15","status":"completed","conclusion":"%s","databaseId":1},{"displayTitle":"FURY @ weekly/2026-12-15","status":"%s","conclusion":"%s","databaseId":2}]' "$1" "$2" "$3"
}
PASSED='{"headRefOid":"abc123","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"SUCCESS"}]}'
FAILED='{"headRefOid":"abc123","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"FAILURE"}]}'
run() {
    : > "$tmp/gh.log"
    PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" REPO=o/prepped SPECS="$tmp/specs" MAX=8 GH_TOKEN=x PREPPED_TOKEN=y \
        SUMMARY=/dev/stdout bash "$here/rerun-follow.sh" > "$tmp/out" 2>&1
}
logged() { grep -qF -- "$1" "$tmp/gh.log"; }

FX_RUNS=$(runs success completed success) FX_CHECKS=$PASSED run || fail "exited non-zero: $(cat "$tmp/out")"
logged "pr merge 274 -R o/prepped --merge --delete-branch --match-head-commit abc123" &&
    ok "every spec in, every check passed: merged (its head commit)" || fail "no merge: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed success) FX_CHECKS=$PASSED FX_DRAFT=true run || fail "draft exited non-zero"
logged "pr ready 274" && logged "pr merge 274" && ok "a draft: readied, then merged" || fail "draft: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed success) FX_CHECKS=$FAILED run || fail "failed checks exited non-zero"
! logged "pr merge" && grep -q "a check failed" "$tmp/out" && ok "a failed check: not merged" || fail "failed checks: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed failure) FX_CHECKS=$PASSED run || fail "failed spec exited non-zero"
! logged "pr merge" && grep -q "1 spec(s) failed" "$tmp/out" && ok "a failed spec: not merged" || fail "failed spec: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success in_progress "") FX_CHECKS=$PASSED run || fail "running exited non-zero"
! logged "pr merge" && ok "a spec still running: not merged" || fail "running: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed success) FX_CHECKS=$PASSED FX_SIMS='[{"number":300,"isDraft":false,"headRefName":"sim/FURY"}]' run || fail "open sim exited non-zero"
! logged "pr merge 274" && ok "a sim PR still merging into the branch: the update waits" || fail "open sim: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed success) FX_CHECKS='{"headRefOid":"abc123","statusCheckRollup":[{"status":"IN_PROGRESS","conclusion":""}]}' run || fail "pending exited non-zero"
! logged "pr merge" && grep -q "checks pending" "$tmp/out" && ok "checks pending: waits" || fail "pending: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed success) FX_CHECKS='{"headRefOid":"abc123","statusCheckRollup":[]}' FX_COMMIT_RUNS='{"check_runs":[{"status":"completed","conclusion":"failure"}]}' run || fail "dispatch failure exited non-zero"
! logged "pr merge" && grep -q "a check failed" "$tmp/out" && ok "a failed run on the head commit, not in the rollup: not merged" || fail "dispatch failure: $(cat "$tmp/out")"

FX_RUNS=$(runs success completed success) FX_CHECKS=$PASSED FX_API_FAILS=1 run || fail "unreadable exited non-zero"
! logged "pr merge" && grep -q "can't read its checks" "$tmp/out" && ok "commit checks unreadable: not merged" || fail "unreadable: $(cat "$tmp/out")"

[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
