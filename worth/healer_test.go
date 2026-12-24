//go:build with_db

package worth

import (
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

const healing = 800_000_100 // a trinket whose effect is 100 healing power

func init() {
	core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{{Id: healing, Name: "Healing", Type: proto.ItemType_ItemTypeTrinket,
		ScalingOptions: map[int32]*proto.ScalingItemProperties{0: {}}}}})
	core.NewItemEffect(healing, func(agent core.Agent) { agent.GetCharacter().AddStat(stats.HealingPower, 100) })
}

// A healer's worths are in what its runs rank on: healing less the overhealing, on the run's own set and demand.
func TestAHealersEffectsAreWorthTheHealingTheyAdd(t *testing.T) {
	spec, err := heal.SpecFor("Priest HOLY")
	if err != nil {
		t.Fatal(err)
	}
	player, err := spec.Player(upstream)
	if err != nil {
		t.Fatal(err)
	}
	d, err := heal.DemandFor(heal.Raid, "all", "group", 50)
	if err != nil {
		t.Fatal(err)
	}
	r := &heal.Racer{Player: player, Consumables: []profile.Consumable{}, Demand: d, Seed: 1, Iterations: 40}
	set := search.Set{"head": 14140, "back": 18510, "main hand": 812}
	cases, skipped, score, err := HealerCases(r, set, []search.Candidate{trinket(healing, "Healing"), trinket(nothing, "Nothing"),
		trinket(bare, "Bare"), {ID: piece1, Name: "Piece 1", Slot: "head", SetID: testSet}}, map[int]*core.ItemSet{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || len(skipped) != 1 { // bare has no effect to measure; the set no code
		t.Fatalf("%d cases, skipped %v", len(cases), skipped)
	}
	res := core.RunRaidSim(cases[0].Without)
	if raw, got := res.RaidMetrics.Parties[0].Players[0].Hps.AllValues[0], score(res)[0]; raw <= 0 || math.Abs(got-raw*(1-d.Overheal)) > 1e-9 {
		t.Errorf("scored %v of %v raw, %v overheal", got, raw, d.Overheal)
	}
	values, _, failed, err := Measure(cases, false, Options{TargetPct: 1, Max: 1000, Workers: 2, Score: score})
	if err != nil || len(failed) > 0 {
		t.Fatal(err, failed)
	}
	if v := values[0]; v.V < 10 || v.V > 60 || v.SE <= 0 || v.SE > v.V/4 {
		t.Errorf("100 healing power = %+v HPS", v)
	}
	if v := values[1]; v.V != 0 || v.SE != 0 {
		t.Errorf("nothing = %+v", v)
	}
	if _, _, _, err := HealerCases(r, nil, []search.Candidate{trinket(healing, "Healing")}, nil); err == nil {
		t.Error("no set: measured")
	}
	r.Consumables = nil
	if _, _, _, err := HealerCases(r, set, []search.Candidate{trinket(healing, "Healing")}, nil); err == nil {
		t.Error("no consumable plan: measured on none")
	}
}
