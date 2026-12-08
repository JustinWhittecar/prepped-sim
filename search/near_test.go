package search_test

import (
	"fmt"
	"math"
	"slices"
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

func TestEverySubsetOfASetsPiecesIsRaced(t *testing.T) {
	// Set 7: head 101 (worn), shoulder 302 (loses 2 in place), feet 802 (loses 1), wrist 902 (loses 1.5); three
	// pieces earn +2. Each pair of unworn pieces makes a 3pc: feet + wrist -0.5, shoulder + feet -1, shoulder + wrist
	// -1.5, and all three -4.5 + 2 = -2.5 (dropped). A player may wear any of them, so all three are offered.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, SetID: 7},
		{ID: 301, Slot: "shoulder", WeightRank: 1}, {ID: 302, Slot: "shoulder", WeightRank: 2, SetID: 7},
		{ID: 801, Slot: "feet", WeightRank: 1}, {ID: 802, Slot: "feet", WeightRank: 2, SetID: 7},
		{ID: 901, Slot: "wrist", WeightRank: 1}, {ID: 902, Slot: "wrist", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 301: 30, 302: 28, 801: 30, 802: 29, 901: 30, 902: 28.5},
		pairedErr: 0.1, bonus: setBonus([]int{101, 302, 802, 902}, 3, 2)}

	out := search.Run(racer, cands, search.Options{K: 1, Rows: 1, Near: true})

	type pick struct {
		shoulder, feet, wrist int
		delta                 float64
	}
	var got []pick
	for _, n := range out.Near {
		got = append(got, pick{n.Set["shoulder"], n.Set["feet"], n.Set["wrist"], n.Delta})
		if n.SetID != 7 || n.Pieces != 3 {
			t.Errorf("near %+v: want set 7, 3 pieces", n)
		}
	}
	want := []pick{{301, 802, 902, -0.5}, {302, 802, 901, -1}, {302, 801, 902, -1.5}}
	if !slices.Equal(got, want) {
		t.Fatalf("near = %+v, want %+v", got, want)
	}
}

func TestSubsetsPerSetAreCappedLeastEstimatedLossFirst(t *testing.T) {
	// Set 7 has one unworn piece in each of 8 slots: 2^8 - 1 - 8 = 247 subsets of two or more. Only MaxSubsets are
	// raced: those whose in-place losses sum least. Pieces lose 0.5 to 4; the pair losing least (0.5 + 1) is offered.
	slots := []string{"back", "chest", "feet", "hands", "head", "legs", "shoulder", "wrist"}
	var cands []search.Candidate
	value := map[int]float64{}
	for i, slot := range slots {
		base, piece := 100*(i+1), 100*(i+1)+1
		cands = append(cands, search.Candidate{ID: base, Slot: slot, WeightRank: 1},
			search.Candidate{ID: piece, Slot: slot, WeightRank: 2, SetID: 7})
		value[base], value[piece] = 50, 50-float64(i+1)/2
	}
	var calls []int
	racer := countingRacer{fakeRacer{value: value, pairedErr: 0.1}, &calls}

	out := search.Run(racer, cands, search.Options{K: 1, Rows: 1, Near: true})

	if !slices.Contains(calls, search.MaxSubsets) || slices.Max(calls) > search.MaxSubsets {
		t.Fatalf("race calls had %v challengers, want one of %d and none bigger", calls, search.MaxSubsets)
	}
	if len(out.Near) == 0 || out.Near[0].Delta != -1.5 || out.Near[0].Set["back"] != 101 || out.Near[0].Set["chest"] != 201 {
		t.Fatalf("near = %+v, want back 101 + chest 201 at -1.5 first", out.Near)
	}
}

func TestAWinningAlternativeBecomesTheBestOfACaseWithoutRows(t *testing.T) {
	// Set 7: head 102 and feet 302 each lose 1 in place; together +3: +1, outside 3 x 0.1. Without rows (an
	// allowing or hiding case) the search missed it, so it becomes the best set and near is raced around it: the
	// old pair 101 + 301 is now -1, but that is no set completion and nothing else is near.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 301, Slot: "feet", WeightRank: 1}, {ID: 302, Slot: "feet", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 49, 301: 30, 302: 29}, pairedErr: 0.1,
		bonus: setBonus([]int{102, 302}, 2, 3)}

	out := search.Run(racer, cands, search.Options{K: 1, Near: true})

	if out.Best["head"] != 102 || out.Best["feet"] != 302 || out.BestDPS != 81 {
		t.Fatalf("best = %v at %v, want the set 102 + 302 at 81", out.Best, out.BestDPS)
	}
	if out.Near != nil || out.Misses != nil {
		t.Fatalf("near %+v, misses %+v: want none", out.Near, out.Misses)
	}
}

func TestTheReferenceKeepsItsBestAndReportsAWinningAlternative(t *testing.T) {
	// As above, with rows: the reference keeps its best set and its rows; the winner is a miss, never near.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 301, Slot: "feet", WeightRank: 1}, {ID: 302, Slot: "feet", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 49, 301: 30, 302: 29}, pairedErr: 0.1,
		bonus: setBonus([]int{102, 302}, 2, 3)}

	out := search.Run(racer, cands, search.Options{K: 1, Rows: 2, Near: true})

	if out.Best["head"] != 101 || out.Best["feet"] != 301 {
		t.Fatalf("best = %v, want 101 + 301 kept", out.Best)
	}
	if out.Near != nil {
		t.Fatalf("near = %+v, want none: a win is not near", out.Near)
	}
	if len(out.Misses) != 1 || out.Misses[0].Delta != 1 || out.Misses[0].Set["head"] != 102 {
		t.Fatalf("misses = %+v, want 102 + 302 at +1", out.Misses)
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

func TestAtMostEightNearAlternatives(t *testing.T) {
	// Nine sets, each two pieces in head and hands (none worn), each 2pc a near tie: -0.1, -0.2, ... -0.9.
	var cands []search.Candidate
	value := map[int]float64{101: 50, 201: 30}
	cands = append(cands, search.Candidate{ID: 101, Slot: "head", WeightRank: 1}, search.Candidate{ID: 201, Slot: "hands", WeightRank: 1})
	for i := range 9 {
		set := i + 1
		head, hands := 110+i, 210+i
		cands = append(cands, search.Candidate{ID: head, Slot: "head", WeightRank: 2 + i, SetID: set},
			search.Candidate{ID: hands, Slot: "hands", WeightRank: 2 + i, SetID: set})
		value[head], value[hands] = 50-float64(i+1)/10, 30
	}
	racer := fakeRacer{value: value, pairedErr: 0.1}

	out := search.Run(racer, cands, search.Options{K: 1, Rows: 1, Near: true})

	var got []float64
	for _, n := range out.Near {
		got = append(got, math.Round(n.Delta*10)/10)
	}
	if want := []float64{-0.1, -0.2, -0.3, -0.4, -0.5, -0.6, -0.7, -0.8}; !slices.Equal(got, want) {
		t.Fatalf("near deltas = %v, want %v", got, want)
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

func TestAHidingCaseAdoptsAWinningAlternative(t *testing.T) {
	// Best: head 101 (reputation) + feet 301. Hiding reputation reopens head: 102 (50) beats 103 (49). Set 7, head
	// 103 + feet 302, is 49 + 29 + 4 = 82 against 80: a win its reopen missed (feet stays fixed), so it becomes the
	// case's best set.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"reputation"}},
		{ID: 102, Slot: "head", WeightRank: 2}, {ID: 103, Slot: "head", WeightRank: 3, SetID: 7},
		{ID: 301, Slot: "feet", WeightRank: 1}, {ID: 302, Slot: "feet", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 103: 49, 301: 30, 302: 29}, pairedErr: 0.1,
		bonus: setBonus([]int{103, 302}, 2, 4)}
	opts := search.Options{K: 1, Exclude: reference, Near: true}

	cases := search.Cases(racer, cands, search.Run(racer, cands, opts).Best, opts)

	if len(cases) != 1 || cases[0].Best["head"] != 103 || cases[0].Best["feet"] != 302 {
		t.Fatalf("cases = %+v, want one wearing 103 + 302", cases)
	}
	if cases[0].Near != nil || cases[0].Misses != nil {
		t.Fatalf("near %+v, misses %+v: want none", cases[0].Near, cases[0].Misses)
	}
}

// requestRecorder: fakeRacer that records every race's challengers, in order.
type requestRecorder struct {
	fakeRacer
	calls *[]string
}

func (r requestRecorder) Race(baseline search.Set, challengers []search.Set) []search.Result {
	*r.calls = append(*r.calls, fmt.Sprint(baseline, challengers))
	return r.fakeRacer.Race(baseline, challengers)
}

func TestStepFiveBRacesTheSameRequestsEveryTime(t *testing.T) {
	// A sharded run replays step 5b from the memo, keyed by the request: its challengers must come in the same
	// order on every run, not in Go's map order, or the next job races it again.
	var cands []search.Candidate
	value := map[int]float64{}
	for i, slot := range []string{"head", "shoulder", "chest", "hands", "legs", "feet", "wrist", "waist"} {
		id := 100 * (i + 1)
		cands = append(cands, search.Candidate{ID: id + 1, Slot: slot, WeightRank: 1},
			search.Candidate{ID: id + 2, Slot: slot, WeightRank: 2, SetID: 7 + i%3},
			search.Candidate{ID: id + 3, Slot: slot, WeightRank: 3, SetID: 7 + (i+1)%3})
		value[id+1], value[id+2], value[id+3] = 30, 29, 28.5
	}
	var first []string
	for range 20 {
		var calls []string
		r := requestRecorder{fakeRacer{value: value, pairedErr: 0.1}, &calls}
		search.Run(r, cands, search.Options{K: 3, Near: true})
		if first == nil {
			first = calls
			continue
		}
		if !slices.Equal(calls, first) {
			t.Fatal("step 5b raced different requests on two runs of the same search")
		}
	}
}

// The window is a share of the best set's figure, the same for every role (owner 2026-12-07: 0.5% shared): the 4pc
// that loses 6 is a near tie on a best set of 1200 (window 6), not on 1000 (5), whatever the unit; a tank's figure
// is -TMI, so its size counts. Without NearBase, the flat NearDPS (2).
func TestTheNearWindowIsAShareOfTheBestSet(t *testing.T) {
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, SetID: 7},
		{ID: 301, Slot: "shoulder", WeightRank: 1}, {ID: 302, Slot: "shoulder", WeightRank: 2, SetID: 7},
		{ID: 801, Slot: "feet", WeightRank: 1}, {ID: 802, Slot: "feet", WeightRank: 2, SetID: 7},
		{ID: 901, Slot: "wrist", WeightRank: 1}, {ID: 902, Slot: "wrist", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 301: 30, 302: 26, 801: 30, 802: 26, 901: 30, 902: 26},
		pairedErr: 0.1, bonus: setBonus([]int{101, 302, 802, 902}, 4, 6)}
	defer func() { search.NearBase = nil }()

	if out := search.Run(racer, cands, search.Options{K: 1, Near: true}); len(out.Near) != 0 {
		t.Fatalf("no NearBase (2): near = %+v, want none (the 4pc loses 6)", out.Near)
	}
	for _, c := range []struct {
		base float64
		near bool
	}{{1200, true}, {-1200, true}, {1000, false}} {
		search.NearBase = func(search.Set) float64 { return c.base }
		out := search.Run(racer, cands, search.Options{K: 1, Near: true})
		if got := len(out.Near) == 1 && out.Near[0].Delta == -6 && out.Near[0].Pieces == 4; got != c.near {
			t.Errorf("best set's figure %g (window %g): near = %+v, want the 4pc near: %v", c.base, search.NearShare*math.Abs(c.base), out.Near, c.near)
		}
	}
}
