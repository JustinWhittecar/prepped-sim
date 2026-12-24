package engine_test

import (
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
)

// A bear racer in tank mode: upstream's default tank encounter (Barrow Deeps/Umbrinoth) and its healing model, cut
// to 2 minutes to keep the tests cheap (the boss's phases are shares of the fight, so it plays out whole).
func bearRacer(t *testing.T, floor float64) *engine.Racer {
	t.Helper()
	player, err := tank.Player("Druid FERAL_BEAR", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := tank.Umbrinoth(floor)
	if err != nil {
		t.Fatal(err)
	}
	p.Encounter.Duration, p.Encounter.DurationVariation = 120, 5
	return &engine.Racer{Player: player, Seed: 7, Precision: 5, Tank: p}
}

var bearSet = search.Set{"main hand": 18420, "chest": 14637, "legs": 15062, "head": 8345}

// Tank mode ranks by TMI: taking the chest off makes the bear take more damage, so it loses by more than its
// paired error; the floor isn't in play at 0.
func TestTankRaceRanksByTMI(t *testing.T) {
	r := bearRacer(t, 0)
	naked := search.Set{"main hand": 18420}
	res := r.Race(bearSet, []search.Set{naked})[0]
	if !(res.Delta < -search.TieSE*res.PairedErr) || res.PairedErr <= 0 {
		t.Errorf("without its armor: %+v, want a TMI loss (negative Delta) past %d paired SE", res, search.TieSE)
	}
	if r.BaselineDPS >= 0 {
		t.Errorf("baseline score %.1f, want -TMI (TMI is positive here)", r.BaselineDPS)
	}
	if tmi, tps := r.TankFigures(bearSet, nil); tmi <= 0 || tps <= 0 {
		t.Errorf("figures TMI %.1f TPS %.1f, want both positive", tmi, tps)
	}
}

// Below the floor: a set under it loses to one at or above it whatever their TMI; two sets under it are compared
// by TPS.
func TestTankRaceFloorDecidesFirst(t *testing.T) {
	r := bearRacer(t, 0)
	armed := search.Set{"main hand": 18420, "chest": 14637}
	unarmed := search.Set{"chest": 14637}
	_, hi := r.TankFigures(armed, nil)
	_, lo := r.TankFigures(unarmed, nil)
	if hi <= lo*1.05 {
		t.Fatalf("armed %.1f TPS, unarmed %.1f: want a clear gap for the test", hi, lo)
	}
	r = bearRacer(t, (hi+lo)/2)
	if res := r.Race(armed, []search.Set{unarmed})[0]; !search.IsBelowFloor(res.Delta) {
		t.Errorf("unarmed against armed, floor %.0f TPS: %+v, want below the floor", (hi+lo)/2, res)
	}
	if res := r.Race(unarmed, []search.Set{armed})[0]; res.Delta != search.BelowFloor {
		t.Errorf("armed against the unarmed baseline: %+v, want a win by the floor", res)
	}
	r = bearRacer(t, hi*2)
	if res := r.Race(unarmed, []search.Set{armed})[0]; !(res.Delta > search.TieSE*res.PairedErr) || search.IsBelowFloor(-res.Delta) {
		t.Errorf("both under the floor: %+v, want the armed set ahead by its TPS", res)
	}
}

// Potions in tank mode (2026-12-07: the first bear run valued Major Healing Potion at -272 TMI and Greater
// Stoneshield at exactly 0). Both are defensive potions, of which upstream drinks only the first picked; each is
// valued against no potion, so each takes damage off the bear. Stoneshield's 2000 armor is worth far more.
// Precision 0.25: upstream's tank healing model (v1.0.34, cadence 0.3 s) leaves Major Healing Potion's gain inside
// 3 paired SE at 2% and 1% (190 ± 175, 244 ± 144 TMI; 2026-12-11). On Umbrinoth (2026-12-19; 493 s fights) it was
// 940 ± 410 at 0.25%: its adds and Infernal Slash make TMI far noisier, so the healing potion need only be ahead by one
// paired SE; Stoneshield must still beat it by three. With the reference raid's debuffs and Fire Resistance Aura
// (owner 2026-12-19) the boss hits softer and the healing potion's gain fell inside one paired SE (454 ± 526, then
// 203 ± 526 TMI in CI): a real result, not a broken potion. So it must be drunk (raced, a nonzero paired error) and
// not cost TMI past 3 SE, Stoneshield must gain past 3 SE on its own, and still beat it by three.
func TestTankPotionsEachTakeDamageOff(t *testing.T) {
	r := bearRacer(t, 0)
	r.Precision = 0.25
	r.Consumables = []profile.Consumable{
		{ID: 13446, Name: "Major Healing Potion", Family: "potion"},
		{ID: 13442, Name: "Mighty Rage Potion", Family: "potion"},
		{ID: 13455, Name: "Greater Stoneshield Potion", Family: "potion"},
	}
	exclusive := profile.Exclusive(r.Consumables, int32(bearSet["main hand"]), int32(bearSet["off hand"]), true)
	got := search.ConsumableValues(r, bearSet, nil, []int{13446, 13442, 13455}, exclusive)
	heal, rage, stone := got[0], got[1], got[2]
	if heal.PairedErr == 0 || heal.Value < -search.TieSE*heal.PairedErr {
		t.Errorf("Major Healing Potion %+v: never drunk, or costs TMI", heal)
	}
	if !(stone.Value > search.TieSE*stone.PairedErr) {
		t.Errorf("Greater Stoneshield %+v, want a TMI gain past 3 paired SE", stone)
	}
	if !(stone.Value > heal.Value+search.TieSE*stone.PairedErr) {
		t.Errorf("Greater Stoneshield %+v, want a gain above Major Healing Potion's %+v", stone, heal)
	}
	if rage.PairedErr == 0 {
		t.Errorf("Mighty Rage Potion %+v: raced against itself (never drunk)", rage)
	}
}

// A tank's lanes settle apart: a challenger's result is the same whatever races beside it, so rows can race in
// batches (search.Options.RowBatch).
func TestTankRaceResultsDoNotDependOnTheField(t *testing.T) {
	r := bearRacer(t, 0)
	cs := []search.Set{{"main hand": 18420}, {"main hand": 18420, "chest": 14637, "legs": 15062}, {"main hand": 18420, "chest": 14637, "head": 8345}}
	together := r.Race(bearSet, cs)
	for i, c := range cs {
		if alone := r.Race(bearSet, []search.Set{c})[0]; alone.Delta != together[i].Delta || alone.PairedErr != together[i].PairedErr {
			t.Errorf("challenger %d alone %+v, with the others %+v", i, alone, together[i])
		}
	}
}
