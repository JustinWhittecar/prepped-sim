package engine_test

import (
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// RaceTop (step 3's chunks) returns the top n rows alone, best first, and the same winner as racing every row.
func TestRaceTopReturnsTheTopRowsBestFirst(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	base := search.Set{"main hand": 18420}
	challengers := []search.Set{
		{"main hand": 18420, "finger 2": 13098},
		{"main hand": 18420, "head": 226792, "finger 2": 13098},
		{"main hand": 18420, "trinket 1": 11815},
		{"main hand": 18420, "head": 226792},
	}
	all := r.Race(base, challengers)
	best := 0
	for i := range all {
		if all[i].Delta > all[best].Delta {
			best = i
		}
	}

	got := r.RaceTop(base, challengers, 2)

	if len(got) != 2 {
		t.Fatalf("RaceTop(2) = %d rows, want 2", len(got))
	}
	if got[0].Delta < got[1].Delta {
		t.Fatalf("rows not best first: %+v", got)
	}
	if !same(got[0].Set, all[best].Set) {
		t.Fatalf("RaceTop's best %v, racing every row's best %v", got[0].Set, all[best].Set)
	}
}

func same(a, b search.Set) bool {
	if len(a) != len(b) {
		return false
	}
	for p, id := range a {
		if b[p] != id {
			return false
		}
	}
	return true
}
