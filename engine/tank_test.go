package engine_test

import (
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
)

// A bear racer against a made-up boss (melee only), for tank mode.
func bearRacer(t *testing.T, floor float64) *engine.Racer {
	t.Helper()
	player, healing, err := tank.Player("Druid FERAL_BEAR", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	healing.Hps = 300
	boss := tank.Model{Name: "test", Level: 63, School: 1, SwingSpeed: 2, MinBaseDamage: 1500, DamageSpread: 0.5}
	return &engine.Racer{Player: player, Seed: 7, Precision: 5,
		Tank: &tank.Profile{Boss: boss, Healing: healing, Floor: floor}}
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
