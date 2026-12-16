#!/usr/bin/env bash
# Sourced. checks_verdict <repo> <pr>: none (no check yet), pending, failed or passed, from the check runs and statuses
# on the pull request's head commit. passed needs at least one success and nothing pending or failed (owner 2026-12-16:
# upstream update pull requests merge on their own once every check passes).
checks_verdict() {
    gh pr view "$2" -R "$1" --json statusCheckRollup --jq '[.statusCheckRollup[]? |
        {s: (.status // (if .state == "PENDING" or .state == "EXPECTED" then "PENDING" else "COMPLETED" end)),
         c: (.conclusion // .state // "")}] as $r
      | if ($r | length) == 0 then "none"
        elif any($r[]; .c | IN("FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE")) then "failed"
        elif any($r[]; .s != "COMPLETED") then "pending"
        elif any($r[]; .c == "SUCCESS") then "passed"
        else "none" end'
}
