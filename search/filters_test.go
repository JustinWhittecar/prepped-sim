package search_test

import (
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

var reference = map[string]bool{"pvp": true, "profession": true}

func TestAFilterThatHidesABestSetItemReopensItsSlot(t *testing.T) {
	// Best: head 101 (reputation, 60) + hands 201. Hiding reputation items reopens head: 102 (50) beats 104 (45).
	// PvP 103 stays out, as in the reference. Hands is kept.
	cands := []search.Candidate{
		{ID: 103, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 2, Filters: []string{"reputation"}},
		{ID: 104, Slot: "head", WeightRank: 3}, {ID: 102, Slot: "head", WeightRank: 4},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 103: 90, 104: 45, 201: 30}, pairedErr: 1}
	opts := search.Options{K: 5, Exclude: reference}
	best := search.Run(racer, cands, opts).Best

	cases := search.Cases(racer, cands, best, opts)

	if len(cases) != 1 {
		t.Fatalf("cases = %+v, want one", cases)
	}
	c := cases[0]
	if !slices.Equal(c.Filters, []string{"reputation"}) || !slices.Equal(c.Removed, []int{101}) {
		t.Fatalf("case = %+v, want reputation removing 101", c)
	}
	if c.Best["head"] != 102 || c.Best["hands"] != 201 || len(c.Best) != 2 {
		t.Fatalf("case best = %v, want head 102 + hands 201", c.Best)
	}
}
