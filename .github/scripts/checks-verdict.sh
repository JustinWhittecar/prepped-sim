#!/usr/bin/env bash
# Sourced. checks_verdict <repo> <pr>: none (no check yet), pending, failed, passed or unreadable, from every check on
# the pull request's head commit. passed needs at least one success and nothing pending or failed (owner 2026-12-16:
# upstream update pull requests merge on their own once every check passes).
#
# The pull request's statusCheckRollup leaves out runs started by workflow_dispatch: upstream-bump.sh starts test.yml
# that way, so on 2026-12-19 its failure on #59 read as "none" and the pass waited forever. So the head commit's own
# check runs and statuses are read too. unreadable (the token can't read them, or no head commit) is never passed.
checks_verdict() {
    local pr sha runs statuses
    pr=$(gh pr view "$2" -R "$1" --json headRefOid,statusCheckRollup) || { echo unreadable; return 0; }
    sha=$(jq -r '.headRefOid // ""' <<< "$pr")
    [ -n "$sha" ] || { echo unreadable; return 0; }
    runs=$(gh api "repos/$1/commits/$sha/check-runs?per_page=100" --paginate \
        --jq '[.check_runs[]? | {status: (.status | ascii_upcase), conclusion: ((.conclusion // "") | ascii_upcase)}]') ||
        { echo unreadable; return 0; }
    statuses=$(gh api "repos/$1/commits/$sha/status" --jq '[.statuses[]? | {state: (.state | ascii_upcase)}]') ||
        { echo unreadable; return 0; }
    # --paginate prints one array per page.
    jq -rn --argjson pr "$pr" --argjson runs "$(jq -s 'add // []' <<< "$runs")" --argjson st "${statuses:-[]}" '
        [($pr.statusCheckRollup // [])[], $runs[], $st[] |
        {s: (.status // (if .state == "PENDING" or .state == "EXPECTED" then "PENDING" else "COMPLETED" end)),
         c: ((if (.conclusion // "") == "" then null else .conclusion end) // .state // "")}] as $r
      | if ($r | length) == 0 then "none"
        elif any($r[]; .c | IN("FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE")) then "failed"
        elif any($r[]; .s != "COMPLETED") then "pending"
        elif any($r[]; .c == "SUCCESS") then "passed"
        else "none" end'
}
