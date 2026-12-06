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

func TestFiltersThatHideTheSameBestSetItemsAreOneCase(t *testing.T) {
	// Darkmoon hides only 105, which the best set doesn't wear: alone it is no case, and reputation with or
	// without darkmoon is one case. That case races without 105 too, so its head is 102 (50), not 105 (55).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"reputation"}},
		{ID: 105, Slot: "head", WeightRank: 2, Filters: []string{"darkmoon"}},
		{ID: 102, Slot: "head", WeightRank: 3},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 105: 55, 201: 30}, pairedErr: 1}
	opts := search.Options{K: 5, Exclude: reference}

	cases := search.Cases(racer, cands, search.Run(racer, cands, opts).Best, opts)

	if len(cases) != 1 || !slices.Equal(cases[0].Filters, []string{"darkmoon", "reputation"}) || !slices.Equal(cases[0].Removed, []int{101}) {
		t.Fatalf("cases = %+v, want one: darkmoon + reputation removing 101", cases)
	}
	if cases[0].Best["head"] != 102 {
		t.Fatalf("case best = %v, want head 102", cases[0].Best)
	}
}

func TestEachDistinctRemovalIsACase(t *testing.T) {
	// Reputation hides head 101, darkmoon hides hands 201: hiding one, the other, or both are 3 cases.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"reputation"}}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1, Filters: []string{"darkmoon"}}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 201: 30, 202: 20}, pairedErr: 1}
	opts := search.Options{K: 5, Exclude: reference}

	cases := search.Cases(racer, cands, search.Run(racer, cands, opts).Best, opts)

	want := []struct {
		removed     []int
		head, hands int
	}{{[]int{101}, 102, 201}, {[]int{101, 201}, 102, 202}, {[]int{201}, 101, 202}}
	if len(cases) != len(want) {
		t.Fatalf("cases = %+v, want %d", cases, len(want))
	}
	for i, w := range want {
		if c := cases[i]; !slices.Equal(c.Removed, w.removed) || c.Best["head"] != w.head || c.Best["hands"] != w.hands {
			t.Fatalf("case %d = %+v, want removed %v, head %d, hands %d", i, c, w.removed, w.head, w.hands)
		}
	}
}

func TestLosingASetPieceReopensTheOtherPieces(t *testing.T) {
	// Set 7 (head 102 + hands 202) gives +20 together: best = 45 + 25 + 20 = 90 against 101 + 201 = 80.
	// Hiding reputation takes hands 202, and with it the bonus: head 102 has to reopen too, or the case keeps
	// 102 + 201 = 75 when 101 + 201 = 80 is 5 better.
	set7 := map[int]bool{102: true, 202: true}
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2, SetID: 7, Filters: []string{"reputation"}},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 45, 201: 30, 202: 25}, pairedErr: 1,
		bonus: func(s search.Set) float64 {
			n := 0
			for _, id := range s {
				if set7[id] {
					n++
				}
			}
			if n >= 2 {
				return 20
			}
			return 0
		}}
	opts := search.Options{K: 5, Exclude: reference}
	best := search.Run(racer, cands, opts).Best
	if best["head"] != 102 || best["hands"] != 202 {
		t.Fatalf("reference best = %v, want set 7", best)
	}

	cases := search.Cases(racer, cands, best, opts)

	if len(cases) != 1 || cases[0].Best["head"] != 101 || cases[0].Best["hands"] != 201 {
		t.Fatalf("cases = %+v, want one: head 101 + hands 201", cases)
	}
}
