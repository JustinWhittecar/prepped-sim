package search_test

import (
	"slices"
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

func TestExhaustiveRunnerUpIsTheSimsNotTheWeights(t *testing.T) {
	// Weights rank 103 second in head, but raced in place 102 (48) beats 103 (40): 102 is head's runner-up,
	// so 102 + 202 (+10 together) = 86 is raced and beats 80.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 103, Slot: "head", WeightRank: 2}, {ID: 102, Slot: "head", WeightRank: 3},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 48, 103: 40, 201: 30, 202: 28}, pairedErr: 1, bonus: together(10, 102, 202)}

	best := search.Run(racer, cands, search.Options{K: 5, Exhaustive: true}).Best

	if best["head"] != 102 || best["hands"] != 202 {
		t.Fatalf("best = %v, want 102 + 202", best)
	}
}

func TestExhaustiveWinInsideTheTieGroupKeepsStepTwosSet(t *testing.T) {
	// Together 102 + 202 = 48 + 28 + 6 = 82, 2 more than 80: inside 3 SE, so the step-2 set stays.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 48, 201: 30, 202: 28}, pairedErr: 1, bonus: together(6, 102, 202)}

	best := search.Run(racer, cands, search.Options{K: 5, Exhaustive: true}).Best

	if best["head"] != 101 || best["hands"] != 201 {
		t.Fatalf("best = %v, want step 2's 101 + 201", best)
	}
}

// countingRacer records how many challengers each race call had.
type countingRacer struct {
	fakeRacer
	calls *[]int
}

func (c countingRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	*c.calls = append(*c.calls, len(challengers))
	return c.fakeRacer.Race(baseline, challengers)
}

func TestExhaustiveCountsRingsTrinketsAndWeaponsAsOneSlotEach(t *testing.T) {
	// Head, rings, trinkets and weapons: 4 slots with a runner-up each, so 2^4 - 1 = 15 combinations against
	// the step-2 set, not 2^7 - 1 over the 7 positions.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 301, Slot: "finger", WeightRank: 1}, {ID: 302, Slot: "finger", WeightRank: 2}, {ID: 303, Slot: "finger", WeightRank: 3},
		{ID: 351, Slot: "trinket", WeightRank: 1}, {ID: 352, Slot: "trinket", WeightRank: 2}, {ID: 353, Slot: "trinket", WeightRank: 3},
		{ID: 401, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1},
	}
	value := map[int]float64{101: 50, 102: 40, 301: 40, 302: 30, 303: 20, 351: 40, 352: 30, 353: 20, 401: 100, 402: 30, 501: 40}
	var calls []int
	racer := countingRacer{fakeRacer{value: value, pairedErr: 1}, &calls}

	search.Run(racer, cands, search.Options{K: 5, Exhaustive: true})

	if !slices.Contains(calls, 15) || slices.Max(calls) != 15 {
		t.Fatalf("race calls had %v challengers, want one of 15 and none bigger", calls)
	}
}

func TestExhaustiveReportsItsBestCombinationAgainstQuickMode(t *testing.T) {
	// The milestone-1 question: by how much does step 3 beat quick mode? Here 102 + 202 = 82 against 80: +2, a
	// tie, so the set stays but the check still reports the gap. Quick mode runs no check.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 48, 201: 30, 202: 28}, pairedErr: 1, bonus: together(6, 102, 202)}

	full := search.Run(racer, cands, search.Options{K: 5, Exhaustive: true})
	quick := search.Run(racer, cands, search.Options{K: 5})

	if c := full.Check; c == nil || c.Delta != 2 || c.PairedErr != 1 || c.Set["head"] != 102 || c.Set["hands"] != 202 {
		t.Fatalf("check = %+v, want 102 + 202 at +2 ± 1", c)
	}
	if quick.Check != nil {
		t.Fatalf("quick mode check = %+v, want none", quick.Check)
	}
}
