#!/usr/bin/env bash
# Tests handoff.sh against a local Prepped (a bare repo) and a fake gh that records what it was asked. Run from
# anywhere: bash .github/scripts/handoff_test.sh. Exits non-zero on the first failure.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0
fail() { echo "FAIL: $*"; fails=$((fails + 1)); }

# The fake gh: repo reads succeed, no PR is open, a create prints a URL; every call is logged.
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gh" << 'GH'
#!/usr/bin/env bash
echo "$*" >> "$GH_LOG"
prev=
for a in "$@"; do
    if [ "$prev" = --body-file ]; then cat "$a" > "$GH_LOG.body"; fi
    prev="$a"
done
case "$1 $2" in
    "api repos/"*) echo "owner/prepped" ;;
    "pr list") echo "" ;;
    "pr create") echo "https://example.invalid/pull/1" ;;
esac
GH
chmod +x "$tmp/bin/gh"

# A Prepped whose main lists FERAL_CAT's and MAGE's sim files in its toc, each a stub.
seed="$tmp/seed"
git init --quiet -b main "$seed"
mkdir -p "$seed/Prepped/data/sim"
printf 'data\\SimRankings.lua\ndata\\sim\\FERAL_CAT.lua\ndata\\sim\\FIRE.lua\n' > "$seed/Prepped/Prepped.toc"
for s in FERAL_CAT FIRE; do echo "-- stub $s" > "$seed/Prepped/data/sim/$s.lua"; done
echo "local _, ns = ... ns.SimRankings = {}" > "$seed/Prepped/data/SimRankings.lua"
git -C "$seed" add -A
git -C "$seed" -c user.name=t -c user.email=t@t commit --quiet -m seed
git clone --quiet --bare "$seed" "$tmp/prepped.git"

# A run's out/: the spec's file, its report and run.json.
run() { # spec key, exhaustive
    local out="$tmp/out-$1"
    mkdir -p "$out/data/sim"
    echo "-- new $1 data" > "$out/data/sim/$1.lua"
    echo "report" > "$out/report.md"
    echo '[{"Provenance":{"UpstreamTag":"v1.0.30","Seed":1}}]' > "$out/run.json"
    : > "$tmp/gh.log"
    PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_TOKEN=fake REPO=owner/prepped BASE=main SPEC="X $1" SPEC_KEY="$1" \
        OUT="$out" RUN_URL=https://example.invalid/runs/7 GIT_URL="$tmp/prepped.git" WORK="$tmp/work-$1" \
        EXHAUSTIVE="$2" EXHAUSTIVE_SLOTS=0 ROW_ITEMS=narrow ROWS=15 K=5 EXHAUSTIVE_CHUNK=1024 PREPPED_COMMIT=aaa SIM_COMMIT=bbb bash "$here/handoff.sh" > "$tmp/stdout-$1" 2>&1
}

# A full run: the PR goes into main, its branch changes only that spec's file, and it isn't a draft.
if run FIRE true; then
    files="$(git -C "$tmp/prepped.git" diff --name-only main sim/FIRE)"
    [ "$files" = "Prepped/data/sim/FIRE.lua" ] || fail "sim/FIRE changes '$files', want only Prepped/data/sim/FIRE.lua"
    record="$(git -C "$tmp/prepped.git" show -s --format=%B sim/FIRE | sed -n 's/^Sim-Run: //p')"
    [ "$(jq -r '[.spec, .upstream, .prepped, .sim, .args.k, .args.exhaustive, .args.exhaustive_slots, .args.exhaustive_chunk, .args.rows, .args.row_items, .args.ep_preset] | join(" ")' <<< "$record")" = "X FIRE v1.0.30 aaa bbb 5 true 0 1024 15 narrow " ] ||
        fail "the commit doesn't record the run: '$record'"
    grep -q -- "--base main" "$tmp/gh.log" || fail "PR not opened into main: $(cat "$tmp/gh.log")"
    if grep -q -- "--draft" "$tmp/gh.log"; then fail "a full run opened a draft"; fi
    grep -qF "| Rows | 15 per slot, narrow |" "$tmp/gh.log.body" || fail "the PR body doesn't record the rows: $(cat "$tmp/gh.log.body")"
else
    fail "full FIRE run failed: $(cat "$tmp/stdout-FIRE")"
fi

# Not a full search: a draft.
if run FERAL_CAT false; then
    grep -q -- "--draft" "$tmp/gh.log" || fail "a quick run's PR is not a draft: $(cat "$tmp/gh.log")"
else
    fail "quick FERAL_CAT run failed: $(cat "$tmp/stdout-FERAL_CAT")"
fi

# A spec whose file Prepped's toc doesn't load: refused, nothing pushed (the addon would never read it).
if run ARCANE true; then
    fail "ARCANE, not in the toc, was handed off"
else
    grep -q "Prepped.toc" "$tmp/stdout-ARCANE" || fail "ARCANE refused without naming the toc: $(cat "$tmp/stdout-ARCANE")"
    if git -C "$tmp/prepped.git" rev-parse --verify --quiet sim/ARCANE > /dev/null; then fail "sim/ARCANE was pushed"; fi
fi

if [ "$fails" -gt 0 ]; then
    echo "$fails failed"
    exit 1
fi
echo "handoff_test: ok"
