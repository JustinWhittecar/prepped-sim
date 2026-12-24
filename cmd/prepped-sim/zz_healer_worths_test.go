//go:build with_db

package main

import (
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// A healer run measures its set bonuses and item effects on its best set; one it can't measure keeps its rankings.
// In the package's last file: healerWorths takes the set bonuses out of the process for good.
func TestZHealerWorths(t *testing.T) {
	spec, err := heal.SpecFor("Shaman RESTORATION")
	if err != nil {
		t.Fatal(err)
	}
	player, err := spec.Player(upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := heal.DemandFor(heal.Raid, "all", "group", 50)
	if err != nil {
		t.Fatal(err)
	}
	racer := func(cons []profile.Consumable) *heal.Racer {
		return &heal.Racer{Player: player, Consumables: cons, Demand: d, Seed: 1, Iterations: 20}
	}
	run := func() emit.Run {
		return emit.Run{Spec: "SHAMAN_RESTORATION", Encounter: "group", Provenance: emit.Provenance{Upstream: "v1.0.111"},
			EP:      &emit.EP{Fit: &emit.EPFit{PerEP: 0.5}},
			Outcome: search.Outcome{BestDPS: 600, Best: search.Set{"head": 14140, "back": 18510, "main hand": 13360, "ranged": 272431}}}
	}
	cands := []search.Candidate{{ID: 249398, Name: "Polished Driftwood Icon", Slot: "ranged"}, {ID: 272431, Name: "Tidal Totem", Slot: "ranged"}}
	res := healerResult{Runs: []emit.Run{run(), run()}, Racers: []*heal.Racer{racer(nil), racer([]profile.Consumable{})}}
	healerWorths(res, cands, time.Minute)
	if res.Runs[0].Worth != nil || res.Runs[0].Outcome.BestDPS != 600 {
		t.Errorf("no consumable plan: %+v", res.Runs[0].Worth)
	}
	w := res.Runs[1].Worth
	if w == nil {
		t.Fatal("no worths")
	}
	// Mana while casting is worth healing to a rotation that runs dry; Healing Wave's cost is nothing to one of Chain Heals.
	if v := w.Effects[249398]; v.V < 3*v.SE || v.V <= 0 {
		t.Errorf("Polished Driftwood Icon %+v", v)
	}
	if v, ok := w.Effects[272431]; !ok || v.V != 0 {
		t.Errorf("Tidal Totem %+v", v)
	}
	if w.Metric != "hps" || w.PerEP != 0.5 || w.Upstream != "v1.0.111" {
		t.Errorf("%+v", w)
	}
}
