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
    "pr view"*comments*) [ -z "${FX_VIEW_FAILS:-}" ] || exit 1; out "${FX_COMMENTS:-{\"comments\":[]\}}" ;;
    "pr comment"*) [ -z "${FX_COMMENT_FAILS:-}" ] || exit 1 ;;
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

# Specs that keep their rankings (skip-specs.py; prepped-sim#84). FURY is unchanged; nothing has run yet.
printf '#!/usr/bin/env bash\necho planned >> "$GH_LOG"\nprintf "run\\tFERAL_CAT\\tits class changed\\nskip\\tFURY\\tsame inputs\\n"\n' > "$tmp/plan"
printf '#!/usr/bin/env bash\nexit 1\n' > "$tmp/noplan"
chmod +x "$tmp/plan" "$tmp/noplan"
comments() { # who wrote the skips block (true: this workflow's account), the block's specs
    jq -cn --argjson me "$1" --arg s "$2" '{body: "", comments: [
        {viewerDidAuthor: true, body: "```sim-inputs\nupstream v1.0.2\n```"},
        {viewerDidAuthor: $me, body: ("```sim-skips\n" + $s + "\n```")}]}'
}
inputs_only='{"body":"```sim-inputs\nupstream v1.0.2\n```","comments":[]}'
dispatched() { grep -F "workflow run" "$tmp/gh.log" | grep -o 'spec=[A-Z_]*' | tr '\n' ' '; }

FX_RUNS='[]' FX_COMMENTS=$inputs_only SKIP_CMD="$tmp/plan" run || fail "off exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ! logged planned && ok "off by default: every spec reruns" || fail "off: $(cat "$tmp/gh.log")"

export SKIP_UNCHANGED=true
FX_RUNS='[]' FX_COMMENTS=$inputs_only SKIP_CMD="$tmp/plan" run || fail "skip exited non-zero: $(cat "$tmp/out")"
[ "$(dispatched)" = "spec=FERAL_CAT " ] && logged '```sim-skips' && logged "its class changed" && grep -q "1 unchanged (rankings kept)" "$tmp/out" &&
    ok "an unchanged spec: not dispatched, listed on the PR with every reason" || fail "skip: $(cat "$tmp/gh.log" "$tmp/out")"

FX_RUNS='[]' FX_COMMENTS=$(comments true FURY) SKIP_CMD="$tmp/plan" run || fail "read back exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT " ] && ! logged planned && ok "a later pass reads the list back" || fail "read back: $(cat "$tmp/gh.log")"

FX_RUNS='[]' FX_COMMENTS=$(comments true "") SKIP_CMD="$tmp/plan" run || fail "empty list exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ! logged planned && ok "an empty list: nothing skipped, not worked out again" || fail "empty list: $(cat "$tmp/gh.log")"

FX_RUNS='[]' FX_COMMENTS=$(comments false $'FURY\nFERAL_CAT') SKIP_CMD="$tmp/noplan" run || fail "stranger exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ok "somebody else's comment skips nothing; nor does a failed plan" || fail "stranger: $(cat "$tmp/gh.log")"

FX_RUNS='[]' FX_COMMENTS=$inputs_only FX_COMMENT_FAILS=1 SKIP_CMD="$tmp/plan" run || fail "comment failure exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ok "a list that can't be recorded skips nothing" || fail "comment failure: $(cat "$tmp/gh.log")"

FX_RUNS='[]' FX_COMMENTS=$(comments true FURY) FORCE_SPECS="ARMS, FURY" run || fail "force exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ok "a forced spec reruns" || fail "force: $(cat "$tmp/gh.log")"
FX_RUNS='[]' FX_COMMENTS=$(comments true FURY) FORCE_SPECS=all run || fail "force all exited non-zero"
[ "$(dispatched)" = "spec=FERAL_CAT spec=FURY " ] && ok "all forced: every spec reruns" || fail "force all: $(cat "$tmp/gh.log")"

cat_done='[{"displayTitle":"FERAL_CAT @ weekly/2026-12-15","status":"completed","conclusion":"success","databaseId":1}]'
FX_RUNS=$cat_done FX_COMMENTS=$(comments true FURY) FX_CHECKS=$PASSED run || fail "skip merge exited non-zero"
logged "pr merge 274" && logged "1 of 2 specs merged into this branch, 1 unchanged" && ok "the rest in, one unchanged: reported and merged" || fail "skip merge: $(cat "$tmp/gh.log")"

FX_RUNS=$(runs success completed failure) FX_COMMENTS=$(comments true FURY) FX_CHECKS=$PASSED run || fail "failed skip exited non-zero"
! logged "pr merge" && grep -q "1 spec(s) failed" "$tmp/out" && ok "a skipped spec run by hand counts by its run" || fail "failed skip: $(cat "$tmp/gh.log")"
unset SKIP_UNCHANGED

[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
