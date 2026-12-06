package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// consumableRacer: each consumable in the plan is worth a fixed DPS, so the set without one is that much lower.
type consumableRacer struct {
	pairedErr float64
	consume   map[int]float64
}

func (f consumableRacer) RaceWithout(set search.Set, _ search.Enchants, drop []int) []search.Result {
	out := make([]search.Result, len(drop))
	for i, id := range drop {
		out[i] = search.Result{Set: set, Delta: -f.consume[id], PairedErr: f.pairedErr}
	}
	return out
}

func TestEachConsumableIsWorthWhatTakingItAwayCosts(t *testing.T) {
	// Full plan on the best set: 100 + flask 20 + food 3 + potion 0 = 123. Without the flask 103 (-20), without the
	// food 120 (-3), without the potion 123 (0). Values in plan order, each with its paired error.
	plan := []int{5001, 5002, 5003}
	racer := consumableRacer{pairedErr: 0.5, consume: map[int]float64{5001: 20, 5002: 3, 5003: 0}}

	got := search.ConsumableValues(racer, search.Set{"head": 101}, nil, plan)

	want := []search.ConsumableValue{{ID: 5001, Value: 20, PairedErr: 0.5}, {ID: 5002, Value: 3, PairedErr: 0.5}, {ID: 5003, Value: 0, PairedErr: 0.5}}
	if len(got) != len(want) {
		t.Fatalf("values = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("values = %+v, want %+v", got, want)
		}
	}
}
