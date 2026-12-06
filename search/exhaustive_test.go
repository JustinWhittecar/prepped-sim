package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// together: +bonus when every one of ids is worn (items that do more together than apart, without being a set).
func together(bonus float64, ids ...int) func(search.Set) float64 {
	return func(s search.Set) float64 {
		worn := map[int]bool{}
		for _, id := range s {
			worn[id] = true
		}
		for _, id := range ids {
			if !worn[id] {
				return 0
			}
		}
		return bonus
	}
}

func TestExhaustiveCheckFindsAPairNoSingleSwapReaches(t *testing.T) {
	// 102 and 202 give +10 together. Step 2 keeps the seed 101 + 201 = 80: each swap alone loses 2.
	// The exhaustive check races 102 + 202 = 48 + 28 + 10 = 86: a win by 6 > 3 SE.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 48, 201: 30, 202: 28}, pairedErr: 1, bonus: together(10, 102, 202)}

	quick := search.Run(racer, cands, search.Options{K: 5})
	full := search.Run(racer, cands, search.Options{K: 5, Exhaustive: true})

	if quick.Best["head"] != 101 || quick.Best["hands"] != 201 {
		t.Fatalf("quick best = %v, want the seed 101 + 201", quick.Best)
	}
	if full.Best["head"] != 102 || full.Best["hands"] != 202 {
		t.Fatalf("exhaustive best = %v, want 102 + 202", full.Best)
	}
}
