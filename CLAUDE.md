# prepped-sim

A Go program and a set of GitHub Actions workflows that rank gear for the Prepped addon (World of Warcraft: Forever). It
sims real gear sets on the [wowsims/forever](https://github.com/wowsims/forever) engine and opens PRs against the `prepped`
repo with the results. `docs/SPEC.md` is the design and decision record. Read the section you're changing, and update it in
the same PR.

## Setup

The engine is a dependency, not a fork. `go.mod` replaces it with `../src/forever`, so with this
repo at `<dir>/prepped-sim`, `<dir>/src/forever` must be wowsims/forever checked out **at the tag in `UPSTREAM_TAG`**, with its
protos generated:

```
make -C ../src/forever sim/core/proto/api.pb.go   # protoc 36.2, protoc-gen-go 1.36.12
```

The `replace` ignores versions, so a checkout at another tag builds without complaint and gives wrong results or odd test
failures. Check with `git -C ../src/forever describe --tags`. A `go.work` file, if there is one, overrides the path again.

## Commands

```
gofmt -l .                                    # must print nothing
go vet --tags=with_db ./...
go test -count=1 --tags=with_db ./...         # what CI runs; compiles the engine and runs short sims
go test -count=1 --tags=with_db ./search ./emit ./report ./crosscheck ./setrace ./calibration ./combatlog ./tanklog   # no engine, seconds
for t in handoff weekly-rerun upstream-bump rerun-follow ep-step worth-step; do bash .github/scripts/${t}_test.sh || echo "FAILED $t"; done
python3 .github/scripts/skip-specs_test.py
```

`--tags=with_db` embeds the item database. Keep `-count=1`: Go's cache doesn't notice the engine's files changing. The `emit`
tests need `luajit`. CI (`test.yml`) also checks that `UPSTREAM_TAG` matches `go.mod` and builds Prepped's item data at the tag.

A full search takes from minutes to hours on many cores. Run it with `run.yml` on GitHub, not locally; `open_pr=false` gives
a trial run that opens no PR.

## Layout

- `cmd/prepped-sim`: the search for one spec. `search/`: the algorithm, tested with a fake racer. `engine/`: the real racer.
- `profile/`, `heal/`, `tank/`: the reference fight and the spec map for each role (`specmap.json`, `specs.json`).
- `ep/`, `worth/`, `caps/`, `sets/`: stat weights, effect and set values, hit caps and item sets, exported to Prepped.
- `emit/`: writes Prepped's `data/sim/<KEY>.lua`. `report/`: the change report in each PR.
- `crosscheck/`: Prepped's candidates against the engine's database. `ledger/`: known Forever facts, tested on the engine.
- `upstreamcopy/`: fails when a talent string copied from upstream no longer exists there. Fix: copy the new one.
- `calibration/`, `tanklog/`, `combatlog/`: inputs measured from combat logs. Commit aggregates only, never names or raw lines.
- `.github/sim-specs.txt`: every spec a full rerun runs, with its options.

## Invariants

- **Sims decide rankings.** Weights only choose which candidates are tried, so an item that is "not ranked" wasn't tried; it
  didn't lose. If a result drops sharply, check the candidate lists first.
- **Deterministic:** fixed seed, same tag and inputs, same output at any thread or shard count. Don't break this.
- **Prepped decides which items exist and who can get them; the engine decides stats and effects.** Fix an item's
  availability in Prepped, not here.
- **Follow upstream's presets** (talents, race, rotation, healing model). If upstream is wrong, fix it there with a PR; a
  local override is a stopgap that needs evidence, recorded in `docs/SPEC.md`.
- Items within 0.5% of the best set count as near ties (`search.NearShare`).
- DPS specs are ranked by DPS, tanks by TMI among sets above a threat floor, healers by a healing-demand model. Tanks and
  healers run in quick mode (`exhaustive=false`); tanks need `k` of 8 or more.
- The reference set leaves out PvP and profession-locked items, and runs as Alliance.
- A run's item data and engine must be at the same upstream tag.

## Workflows

| Workflow | What it does |
| --- | --- |
| `run.yml` | One spec, by dispatch. Opens or updates `sim/<KEY>` in Prepped |
| `weekly-rerun.yml` | Tuesdays 9pm US Pacific: picks the newest upstream tag that passes, opens `weekly/<date>` in Prepped if an input changed |
| `rerun-follow.yml` | Every 15 min: dispatches that rerun's specs, merges their PRs, then merges the weekly PR once all is green |
| `upstream-bump.yml` | Hourly: opens a pin bump PR and merges it once checks pass. Idle while any open PR changes `UPSTREAM_TAG` |
| `setrace.yml` | Races weights-only BiS against the sim's best set |

- **Merging here during a rerun changes the rerun.** Runs use this repo's `main`, so specs would mix versions. Look for an
  open `weekly/*` PR in Prepped, and active runs with `gh run list -w run.yml`, before merging anything that affects results.
- Don't disable `rerun-follow.yml`; it drives the weekly rerun.
- To redo a failed spec, dispatch `run.yml` with `prepped_ref` and `prepped_base` set to the weekly branch, `upstream_tag` set
  to that rerun's tag, and the spec's options from `.github/sim-specs.txt`.
- To bump the pin by hand, change `UPSTREAM_TAG`, `go.mod` and the `engine` line in `profile/specmap.json`,
  `heal/specmap.json` and `tank/specs.json`.
- `PREPPED_TOKEN` is the secret that lets workflows write to Prepped. Never print it.
- This repo is public: no character names, account details or raw logs in code, commits or PRs.
