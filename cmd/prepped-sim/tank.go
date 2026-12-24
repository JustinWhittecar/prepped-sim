package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core/proto"
)

// tankPrecision: tank mode's -precision unless one is given, percent of the baseline's TMI (spec §6 "Tanks"). TMI
// varies far more per iteration than DPS: at the DPS default (0.2%) most lanes would run to the 40000 cap. 2% since
// 2026-12-20 (owner): at 1% a Umbrinoth run (22 targets, 493 s) outran GitHub's 6 h job limit in prepare.
const tankPrecision = 2.0

// tankRowPrecision: the precision of a tank's rows and of the wide check's deciding races (search.Refiner), owner
// 2026-12-22: at 2% two items had to differ by about 2.5-3% of TMI to be told apart, and most of a bear's rings and
// trinkets read "≈ BiS". 1% halves that for about four times the iterations, in the shard jobs' rows.
const tankRowPrecision = 1.0

// tankRowBatch: a tank slot's rows race at most this many lanes per task (search.Options.RowBatch): Paladin's main hand
// is about 400 setups, hours on one runner. tankRowWork: a rows lane at tankRowPrecision against a search lane at
// tankPrecision, for the task costs: four times the iterations, less what settled lanes save (#84's estimate).
const (
	tankRowBatch = 60
	tankRowWork  = 1.7
)

// tankSettle: how many times a tank's final rows may change its best set (search.Options.Settle, step 5c), owner
// 2026-12-23: after the 2026-12-22 rerun 28 tank rows still beat their best set by up to 3.4%. run.yml has the rounds
// for 2.
const tankSettle = 2

// tankMode: tank mode's player (the tank spec map's) and profile (spec §6): upstream's default tank encounter, the
// Barrow Deeps/Umbrinoth preset with its healing model (tank.Umbrinoth), and the threat floor from the calibration at
// calPath (floor > 0 overrides it).
func tankMode(spec, upstream, calPath string, floor float64) (*proto.Player, *tank.Profile) {
	player, err := tank.Player(spec, upstream)
	must(err)
	b, err := os.ReadFile(calPath)
	must(err)
	var cal tanklog.Calibration
	must(json.Unmarshal(b, &cal))
	if floor <= 0 {
		floor = cal.Threat.Floor
	}
	p, err := tank.Umbrinoth(floor)
	must(err)
	fmt.Printf("tank mode: encounter %s (%d targets, %.0f s ± %.0f), healing %.0f HPS (the preset's); threat floor %.1f TPS (%s: %d kills %s to %s)\n",
		p.Preset, len(p.Encounter.Targets), p.Encounter.Duration, p.Encounter.DurationVariation, p.Healing.Hps, p.Floor,
		calPath, cal.Source.Kills, cal.Source.From, cal.Source.To)
	fmt.Printf("tank mode: every DPS figure below is the score, -TMI (higher takes less damage)\n")
	return player, p
}

// tankPlan (spec §6 "Tanks"): in tank mode every potion is one exclusive group (profile.Exclusive) and upstream
// drinks the plan's first, so the search's plan puts first the potion that takes the most damage off, raced on the
// weights' set (K 1, the reference filters: the same set, so the same plan, in every job of a staged run).
// Prepped's plan lists Major Healing Potion before Greater Stoneshield; Stoneshield takes far more off.
func tankPlan(r *engine.Racer, cands []search.Candidate, cons []profile.Consumable) []profile.Consumable {
	set := search.Run(noRace{}, cands, search.Options{K: 1, Exclude: referenceFilters()}).Best
	exclusive := profile.Exclusive(cons, int32(set["main hand"]), int32(set["off hand"]), true)
	if len(exclusive) == 0 {
		return cons
	}
	var ids []int
	byID := map[int]profile.Consumable{}
	for _, c := range cons {
		ids = append(ids, c.ID)
		byID[c.ID] = c
	}
	order := search.BestFirst(r, set, nil, ids, exclusive)
	out := make([]profile.Consumable, len(order))
	for i, id := range order {
		out[i] = byID[id]
	}
	var potions []string
	for _, c := range out {
		if c.Family == "potion" {
			potions = append(potions, c.Name)
		}
	}
	fmt.Printf("tank mode: potions %v, best first on the weights' set (upstream drinks the first)\n", potions)
	return out
}
