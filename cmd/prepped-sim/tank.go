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
// varies far more per iteration than DPS: at the DPS default (0.2%) most lanes would run to the 40000 cap.
const tankPrecision = 1.0

// tankMode: tank mode's player (the tank spec map's) and profile (spec §6): the ranking boss from the calibration
// at calPath, its healing and its threat floor (floor > 0 overrides the calibration's), its hits hitScale times the
// fitted size (an experiment; 1: as fitted).
func tankMode(spec, upstream, calPath string, floor, hitScale float64, seed int64) (*proto.Player, *tank.Profile) {
	player, healing, err := tank.Player(spec, upstream)
	must(err)
	b, err := os.ReadFile(calPath)
	must(err)
	var cal tanklog.Calibration
	must(json.Unmarshal(b, &cal))
	p, err := tank.Reference(cal, spec, player, healing, floor, hitScale, seed)
	must(err)
	fmt.Printf("tank mode: %s (%d kills %s to %s); boss %+v; healing %.0f HPS; threat floor %.1f TPS\n",
		calPath, cal.Source.Kills, cal.Source.From, cal.Source.To, p.Boss, p.Healing.Hps, p.Floor)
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
