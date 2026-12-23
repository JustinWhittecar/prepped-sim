package search_test

import (
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// trinkets: weights rank 1 and 2 first; 9 and 8 are past K 2 (9 a reputation item). Values below decide by hand.
func wideTrinkets() []search.Candidate {
	return []search.Candidate{
		{ID: 1, Slot: "trinket", WeightRank: 1}, {ID: 2, Slot: "trinket", WeightRank: 2},
		{ID: 8, Slot: "trinket", WeightRank: 3}, {ID: 9, Slot: "trinket", WeightRank: 4, Filters: []string{"reputation"}},
	}
}

func trinketsOf(s search.Set) []int {
	out := []int{s["trinket 1"], s["trinket 2"]}
	slices.Sort(out)
	return out
}

var wideValues = map[int]float64{1: 10, 2: 10, 8: 20, 9: 30}

func TestWideAdoptsItemsPastK(t *testing.T) {
	racer := fakeRacer{value: wideValues, pairedErr: 1}
	if got := trinketsOf(search.Run(racer, wideTrinkets(), search.Options{K: 2}).Best); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("without the wide check: %v, want the top K's 1 and 2", got)
	}
	out := search.Run(racer, wideTrinkets(), search.Options{K: 2, Wide: 20, Rows: 20})
	if got := trinketsOf(out.Best); !slices.Equal(got, []int{8, 9}) {
		t.Fatalf("best trinkets %v, want 8 and 9: both beat what step 2 wears", got)
	}
	for _, r := range out.Rows["trinket"] {
		if r.Delta > 0 && !r.Tie {
			t.Errorf("row %d beats the best set by %v", r.ID, r.Delta)
		}
	}
}

func TestWideStaysInsideTheRowsAndTheTieGroup(t *testing.T) {
	racer := fakeRacer{value: wideValues, pairedErr: 1}
	if got := trinketsOf(search.Run(racer, wideTrinkets(), search.Options{K: 2, Wide: 3}).Best); slices.Contains(got, 9) {
		t.Errorf("%v wears 9, ranked past Wide 3", got)
	}
	racer.pairedErr = 20 // every gain is a tie
	if got := trinketsOf(search.Run(racer, wideTrinkets(), search.Options{K: 2, Wide: 20}).Best); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("%v: a tie was adopted", got)
	}
}

func TestWideHidingCaseFindsTheNextBest(t *testing.T) {
	// The reference wears 8 and 9; hiding reputation loses 9, and 8 (past K) must stay in.
	racer := fakeRacer{value: wideValues, pairedErr: 1}
	opts := search.Options{K: 2, Wide: 20}
	best := search.Run(racer, wideTrinkets(), opts).Best
	cases := search.Cases(racer, wideTrinkets(), best, opts)
	if len(cases) != 1 || !slices.Contains(trinketsOf(cases[0].Best), 8) || slices.Contains(trinketsOf(cases[0].Best), 9) {
		t.Fatalf("cases %+v, want one wearing 8 and not 9", cases)
	}
	raid := search.RaidCases(racer, wideTrinkets(), best, opts)
	if len(raid) != 1 || !slices.Equal(raid[0].Combinations[0], []string{"barrow", "hyjal", "onyxia", "reputation"}) {
		t.Fatalf("raid cases %+v, want reputation with every raid ticked", raid)
	}
}

func TestWideNewChecksOnlyWhatACaseAdds(t *testing.T) {
	racer := fakeRacer{value: wideValues, pairedErr: 1}
	ref := search.Set{"trinket 1": 1, "trinket 2": 2}
	out := search.Raid(racer, wideTrinkets(), []int{8}, ref, search.Options{K: 2, Wide: 20, WideNew: true}).Outcome
	if got := trinketsOf(out.Best); !slices.Contains(got, 8) || slices.Contains(got, 9) {
		t.Fatalf("raid best %v, want 8 (added) and not 9 (the reference's to find)", got)
	}
}

func TestWideNeverWearsAnOffHandBesideATwoHander(t *testing.T) {
	cands := []search.Candidate{
		{ID: 1, Slot: "main hand", WeightRank: 1}, {ID: 2, Slot: "main hand", WeightRank: 2, TwoHand: true},
		{ID: 5, Slot: "off hand", WeightRank: 1}, {ID: 6, Slot: "off hand", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{1: 10, 2: 40, 5: 5, 6: 9}, pairedErr: 1}
	best := search.Run(racer, cands, search.Options{K: 1, Wide: 20}).Best
	if best["main hand"] != 2 || best["off hand"] != 0 {
		t.Fatalf("best %v, want the two-hander alone", best)
	}
}

// refiningRacer: coarse races see every difference as a tie, fine ones tell them apart.
type refiningRacer struct {
	fakeRacer
	fine *bool
}

func (r refiningRacer) SetFine(on bool) bool { was := *r.fine; *r.fine = on; return was }
func (r refiningRacer) Race(b search.Set, cs []search.Set) []search.Result {
	f := r.fakeRacer
	if !*r.fine {
		f.pairedErr = 50
	}
	return f.Race(b, cs)
}

func TestWideDecidesAndRowsRaceFinely(t *testing.T) {
	racer := refiningRacer{fakeRacer{value: wideValues, pairedErr: 1}, new(bool)}
	out := search.Run(racer, wideTrinkets(), search.Options{K: 2, Wide: 20, Rows: 20})
	if got := trinketsOf(out.Best); !slices.Equal(got, []int{8, 9}) {
		t.Fatalf("best %v, want 8 and 9 by the fine race", got)
	}
	for _, r := range out.Rows["trinket"] {
		if (r.ID == 1 || r.ID == 2) && r.Tie {
			t.Errorf("row %d is a tie: rows weren't raced finely", r.ID)
		}
	}
	if *racer.fine {
		t.Error("left racing finely")
	}
}
