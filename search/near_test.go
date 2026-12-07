package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// setBonus: +bonus when a set wears at least n of pieces.
func setBonus(pieces []int, n int, bonus float64) func(search.Set) float64 {
	return func(s search.Set) float64 {
		have := 0
		for _, id := range s {
			for _, p := range pieces {
				if id == p {
					have++
				}
			}
		}
		if have >= n {
			return bonus
		}
		return 0
	}
}

func TestANearTieSetCompletionIsOffered(t *testing.T) {
	// Set 7: head 101 (worn), shoulder 302, feet 802, wrist 902. Each piece loses 2 in place; 4 pieces earn +4.5.
	// Best (no set beyond the head): 101, 301, 801, 901. 2pc (+302): -2, but one slot: a row, not a near
	// alternative; 3pc (+302 +802): -4 (dropped); 4pc: -6 + 4.5 = -1.5 (kept).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, SetID: 7},
		{ID: 301, Slot: "shoulder", WeightRank: 1}, {ID: 302, Slot: "shoulder", WeightRank: 2, SetID: 7},
		{ID: 801, Slot: "feet", WeightRank: 1}, {ID: 802, Slot: "feet", WeightRank: 2, SetID: 7},
		{ID: 901, Slot: "wrist", WeightRank: 1}, {ID: 902, Slot: "wrist", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 301: 30, 302: 28, 801: 30, 802: 28, 901: 30, 902: 28},
		pairedErr: 0.1, bonus: setBonus([]int{101, 302, 802, 902}, 4, 4.5)}

	out := search.Run(racer, cands, search.Options{K: 1, Near: true})

	if len(out.Near) != 1 {
		t.Fatalf("near = %+v, want the 4pc alone", out.Near)
	}
	four := out.Near[0]
	if four.Delta != -1.5 || four.SetID != 7 || four.Pieces != 4 ||
		four.Set["shoulder"] != 302 || four.Set["feet"] != 802 || four.Set["wrist"] != 902 || four.Set["head"] != 101 {
		t.Errorf("near = %+v, want the 4pc at -1.5", four)
	}
}

func TestSetCompletionsTakeThePiecesThatLoseLeast(t *testing.T) {
	// Set 7 has a piece in head, hands and feet, none worn. Raced in place head 102 loses 1, hands 202 loses 3,
	// feet 302 loses 0.5; two pieces earn +3. The 2pc is feet + head: -1.5 + 3 = +1.5. The 3pc: -4.5 + 3 = -1.5.
	// Best first. A second head piece of the set (103, losing 5) is never taken.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 103, Slot: "head", WeightRank: 3, SetID: 7},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2, SetID: 7},
		{ID: 301, Slot: "feet", WeightRank: 1}, {ID: 302, Slot: "feet", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 49, 103: 45, 201: 30, 202: 27, 301: 30, 302: 29.5},
		pairedErr: 0.1, bonus: setBonus([]int{102, 103, 202, 302}, 2, 3)}

	out := search.Run(racer, cands, search.Options{K: 1, Near: true})

	if len(out.Near) != 2 {
		t.Fatalf("near = %+v, want the 2pc and the 3pc", out.Near)
	}
	two, three := out.Near[0], out.Near[1]
	if two.Delta != 1.5 || two.Pieces != 2 || two.Set["head"] != 102 || two.Set["feet"] != 302 || two.Set["hands"] != 201 {
		t.Errorf("first = %+v, want the 2pc head 102 + feet 302 at +1.5", two)
	}
	if three.Delta != -1.5 || three.Pieces != 3 || three.Set["hands"] != 202 {
		t.Errorf("second = %+v, want the 3pc at -1.5", three)
	}
}

func TestStepThreesNearCombinationsAreOffered(t *testing.T) {
	// 102 and 202 give +2.5 together: 48 + 28 + 2.5 = 78.5 against 80, -1.5. Step 3 races it and keeps step 2's
	// set; its single swaps (-2 each) are rows, not near alternatives.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 48, 201: 30, 202: 28}, pairedErr: 1, bonus: together(2.5, 102, 202)}

	out := search.Run(racer, cands, search.Options{K: 5, Exhaustive: true, Near: true})

	if len(out.Near) != 1 || out.Near[0].Delta != -1.5 || out.Near[0].Set["head"] != 102 || out.Near[0].Set["hands"] != 202 || out.Near[0].SetID != 0 {
		t.Fatalf("near = %+v, want 102 + 202 at -1.5, no item set", out.Near)
	}
}

func TestAtMostThreeNearAlternatives(t *testing.T) {
	// Four sets, each two pieces in head and hands (none worn), each 2pc a near tie: -0.5, -1, -1.5, -1.8.
	var cands []search.Candidate
	value := map[int]float64{101: 50, 201: 30}
	cands = append(cands, search.Candidate{ID: 101, Slot: "head", WeightRank: 1}, search.Candidate{ID: 201, Slot: "hands", WeightRank: 1})
	loss := []float64{0.5, 1, 1.5, 1.8}
	for i, l := range loss {
		set := i + 1
		head, hands := 110+i, 210+i
		cands = append(cands, search.Candidate{ID: head, Slot: "head", WeightRank: 2 + i, SetID: set},
			search.Candidate{ID: hands, Slot: "hands", WeightRank: 2 + i, SetID: set})
		value[head], value[hands] = 50-l, 30
	}
	racer := fakeRacer{value: value, pairedErr: 0.1}

	out := search.Run(racer, cands, search.Options{K: 1, Near: true})

	var got []float64
	for _, n := range out.Near {
		got = append(got, n.Delta)
	}
	if len(got) != 3 || got[0] != -0.5 || got[1] != -1 || got[2] != -1.5 {
		t.Fatalf("near deltas = %v, want [-0.5 -1 -1.5]", got)
	}
}

func TestNoNearAlternativesUnlessAsked(t *testing.T) {
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, SetID: 7},
		{ID: 301, Slot: "shoulder", WeightRank: 1}, {ID: 302, Slot: "shoulder", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 301: 30, 302: 29}, pairedErr: 0.1}

	if out := search.Run(racer, cands, search.Options{K: 1}); out.Near != nil {
		t.Fatalf("near = %+v, want none", out.Near)
	}
}

func TestAFilterCaseOffersItsOwnNearAlternatives(t *testing.T) {
	// Best: head 101 (reputation) + hands 201. Hiding reputation reopens head: 102 wins (50). Set 7's 2pc, head 103
	// + hands 202, is 49 + 29 + 0.5 = 78.5 against 80: -1.5, kept, and only drawn from what the case leaves in:
	// 104 is also set 7's but PvP, hidden in every case.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"reputation"}},
		{ID: 104, Slot: "head", WeightRank: 2, SetID: 7, Filters: []string{"pvp"}},
		{ID: 102, Slot: "head", WeightRank: 3}, {ID: 103, Slot: "head", WeightRank: 4, SetID: 7},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 103: 49, 104: 70, 201: 30, 202: 29}, pairedErr: 0.1,
		bonus: setBonus([]int{103, 104, 202}, 2, 0.5)}
	opts := search.Options{K: 5, Exclude: reference, Near: true}

	cases := search.Cases(racer, cands, search.Run(racer, cands, opts).Best, opts)

	if len(cases) != 1 || cases[0].Best["head"] != 102 {
		t.Fatalf("cases = %+v, want one with head 102", cases)
	}
	if n := cases[0].Near; len(n) != 1 || n[0].Delta != -1.5 || n[0].Set["head"] != 103 || n[0].Set["hands"] != 202 {
		t.Fatalf("near = %+v, want head 103 + hands 202 at -1.5", n)
	}
}

func TestASetRingReplacesWhicheverRingCostsLeast(t *testing.T) {
	// Best wears rings 501 (20) and 502 (10). Set 7: ring 503 (9) + head 102 (49), +2.5 together. 503 in place of
	// 502 loses 1, of 501 loses 11: the 2pc is head 102 + 503 for 502, -2 + 2.5 = +0.5 (a tie: 1 SE is 1).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 501, Slot: "finger", WeightRank: 1}, {ID: 502, Slot: "finger", WeightRank: 2},
		{ID: 503, Slot: "finger", WeightRank: 3, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 49, 501: 20, 502: 10, 503: 9}, pairedErr: 1,
		bonus: setBonus([]int{102, 503}, 2, 2.5)}

	out := search.Run(racer, cands, search.Options{K: 2, Near: true})

	if len(out.Near) != 1 {
		t.Fatalf("near = %+v, want one", out.Near)
	}
	n := out.Near[0]
	if n.Delta != 0.5 || n.Set["head"] != 102 || n.Set[ringOf(out.Best, 501)] != 501 || n.Set[ringOf(out.Best, 502)] != 503 {
		t.Fatalf("near = %+v (best %v), want head 102 and 503 in 502's place at +0.5", n, out.Best)
	}
}

func ringOf(s search.Set, id int) string {
	for p, v := range s {
		if v == id {
			return p
		}
	}
	return ""
}

func TestNoSetOffHandBesideATwoHander(t *testing.T) {
	// Best wields two-hander 601. Set 7: head 102 + off hand 702; with no one-handed main hand of the set, the off
	// hand can't be worn, so set 7 has no completion at all (and head alone is a row).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 601, Slot: "main hand", WeightRank: 1, TwoHand: true},
		{ID: 702, Slot: "off hand", WeightRank: 1, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 50, 601: 100, 702: 40}, pairedErr: 0.1}

	out := search.Run(racer, cands, search.Options{K: 1, Near: true})

	if _, ok := out.Best["off hand"]; ok || out.Near != nil {
		t.Fatalf("best %v, near %+v: want a two-hander alone and no near alternatives", out.Best, out.Near)
	}
}

func TestSwapListsThePositionsThatDiffer(t *testing.T) {
	best := search.Set{"head": 1, "main hand": 2, "off hand": 3, "feet": 4}
	alt := search.Set{"head": 5, "main hand": 6, "feet": 4, "wrist": 7}

	got := search.Swap(best, alt)

	if len(got) != 4 || got["head"] != 5 || got["main hand"] != 6 || got["off hand"] != 0 || got["wrist"] != 7 {
		t.Fatalf("swap = %v, want head 5, main hand 6, off hand 0 (emptied), wrist 7", got)
	}
	if _, ok := got["off hand"]; !ok {
		t.Fatal("an emptied position must be listed, as 0")
	}
}
