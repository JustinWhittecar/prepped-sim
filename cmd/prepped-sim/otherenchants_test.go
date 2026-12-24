package main

import (
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// weaponEnchantRacer: enchant 7662 on a staff gains 49; broken: every race panics, as engine's do on an upstream error.
type weaponEnchantRacer struct {
	broken bool
	gain   float64 // 0: 49
	races  *int
}

func (r weaponEnchantRacer) RaceEnchants(set search.Set, _ search.Enchants, challengers []search.Enchants) []search.Result {
	*r.races++
	if r.broken {
		panic("bulk sim failed")
	}
	gain := r.gain
	if gain == 0 {
		gain = 49
	}
	out := make([]search.Result, len(challengers))
	for i := range out {
		out[i] = search.Result{Set: set, Delta: gain, PairedErr: 1}
	}
	return out
}
func (weaponEnchantRacer) RaceEnchanted(search.Set, search.Enchants, []search.Set, []search.Enchants) []search.Result {
	panic("not raced")
}
func (weaponEnchantRacer) Fits(_, item int) bool { return item == 20069 }
func (weaponEnchantRacer) Simmed(int) bool       { return true }

func TestOtherEnchantsNeverCostTheRun(t *testing.T) {
	// 2243 a one-hander, 19315 held; another case's best set holds the staff 20069.
	out := search.Outcome{Best: search.Set{"main hand": 2243, "off hand": 19315}}
	cases := []emit.Case{{Best: search.Set{"main hand": 20069}}}
	known := []search.Enchant{{ID: 7662, Slot: "main hand"}}
	races := 0
	got := otherEnchants(weaponEnchantRacer{races: &races}, out, cases, nil, known, nil, 15)
	if len(got) != 1 || got[0].Main != 20069 || got[0].Values[0].Gain != 49 {
		t.Fatalf("got %+v, want the staff's", got)
	}
	for _, bad := range []float64{math.NaN(), search.BelowFloor, -search.BelowFloor} {
		if got := otherEnchants(weaponEnchantRacer{gain: bad, races: &races}, out, cases, nil, known, nil, 15); len(got) != 0 {
			t.Fatalf("a gain of %v: %+v, want none", bad, got)
		}
	}
	races = 0
	if got := otherEnchants(weaponEnchantRacer{broken: true, races: &races}, out, cases, nil, known, nil, 15); got != nil || races != 1 {
		t.Fatalf("a failing race: %+v after %d races, want none after 1", got, races)
	}
	if got := otherEnchants(weaponEnchantRacer{broken: true, races: &races}, out, cases, nil, nil, nil, 15); got != nil || races != 1 {
		t.Fatalf("no enchants exported: %+v, %d races", got, races)
	}
}
