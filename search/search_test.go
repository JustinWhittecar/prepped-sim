package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// fakeRacer stands in for the engine: a set's DPS is the sum of its items' values, and every paired
// comparison has the same standard error. Expected results below are worked out by hand from these tables.
type fakeRacer struct {
	value     map[int]float64
	pairedErr float64
}

func (f fakeRacer) dps(s search.Set) float64 {
	total := 0.0
	for _, id := range s {
		total += f.value[id]
	}
	return total
}

func (f fakeRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	out := make([]search.Result, len(challengers))
	for i, c := range challengers {
		out[i] = search.Result{Set: c, Delta: f.dps(c) - f.dps(baseline), PairedErr: f.pairedErr}
	}
	return out
}

func TestSimBeatsWeightsWhenItWinsOutsideTheTieGroup(t *testing.T) {
	// Weights rank 101 first; the sim says 102 is 10 DPS better, far outside 3 paired SE (3).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1},
		{ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 60, 201: 30}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 5})

	if best["head"] != 102 || best["hands"] != 201 {
		t.Fatalf("best = %v, want head 102, hands 201", best)
	}
}
