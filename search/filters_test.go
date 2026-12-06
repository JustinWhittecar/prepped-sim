package search_test

import (
	"slices"
	"strings"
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

func TestAllowingCasesLiftEachChoiceOfTheReferenceExclusions(t *testing.T) {
	// Reference: head 101 (60), PvP 103 (90) and profession 102 (80) left out. PvP allowed (profession still
	// ticked): 103. Profession allowed (PvP ticked): 102. Both allowed (nothing ticked): 103.
	cands := []search.Candidate{
		{ID: 103, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 102, Slot: "head", WeightRank: 2, Filters: []string{"profession"}},
		{ID: 101, Slot: "head", WeightRank: 3}, {ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 80, 103: 90, 201: 30}, pairedErr: 1}
	opts := search.Options{K: 5, Rows: 15, Exclude: reference}
	ref := search.Run(racer, cands, opts).Best

	cases := search.Allowing(racer, cands, ref, opts)

	want := []struct {
		allowed, ticked []string
		head            int
	}{{[]string{"profession"}, []string{"pvp"}, 102}, {[]string{"pvp"}, []string{"profession"}, 103}, {[]string{"profession", "pvp"}, nil, 103}}
	if len(cases) != len(want) {
		t.Fatalf("cases = %+v, want %d", cases, len(want))
	}
	for i, w := range want {
		c := cases[i]
		if !slices.Equal(c.Allowed, w.allowed) || !slices.Equal(c.Filters, w.ticked) || c.Outcome.Best["head"] != w.head || c.Outcome.Best["hands"] != 201 {
			t.Fatalf("case %d = %+v, want allowed %v, ticked %v, head %d", i, c, w.allowed, w.ticked, w.head)
		}
	}
}

func TestAllowingCasesRaceNoRows(t *testing.T) {
	// emit keeps only a case's best set, so step 5 is skipped: no rows, and no row races. Step 2 races twice:
	// 103 against the seed 101 (wins), then 101 against 103 (a pass that changes nothing). A row race would be a third.
	cands := []search.Candidate{
		{ID: 103, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 2},
	}
	racer := &baselineRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 60, 103: 90}, pairedErr: 1}}
	opts := search.Options{K: 5, Rows: 15, Exclude: map[string]bool{"pvp": true}}

	cases := search.Allowing(racer, cands, search.Set{"head": 101}, opts)

	if len(cases) != 1 || cases[0].Outcome.Best["head"] != 103 || len(cases[0].Outcome.Rows) != 0 {
		t.Fatalf("cases = %+v, want one wearing head 103 with no rows", cases)
	}
	if len(racer.baselines) != 2 {
		t.Fatalf("races against %v, want step 2's two (101, then 103)", racer.baselines)
	}
}

// baselineRacer: a fakeRacer that records every non-empty race's baseline.
type baselineRacer struct {
	fakeRacer
	baselines []search.Set
}

func (c *baselineRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	if len(challengers) > 0 {
		c.baselines = append(c.baselines, baseline)
	}
	return c.fakeRacer.Race(baseline, challengers)
}

func TestAnAllowingCaseStartsFromTheReferenceBestSet(t *testing.T) {
	// K 1: the PvP case tries only its top by weights, 103 (40), which loses to the reference's 101 (60). Seeded
	// from the reference it keeps 101; seeded by weights it would be stuck with 103.
	cands := []search.Candidate{
		{ID: 103, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 103: 40}, pairedErr: 1}
	opts := search.Options{K: 1, Exclude: map[string]bool{"pvp": true}}

	cases := search.Allowing(racer, cands, search.Set{"head": 101}, opts)

	if len(cases) != 1 || cases[0].Outcome.Best["head"] != 101 {
		t.Fatalf("cases = %+v, want one keeping head 101", cases)
	}
}

// joined: filter combinations as sorted "+"-joined strings, as emit keys them.
func joined(combos [][]string) []string {
	var out []string
	for _, c := range combos {
		c = slices.Clone(c)
		slices.Sort(c)
		out = append(out, strings.Join(c, "+"))
	}
	slices.Sort(out)
	return out
}

func TestEachCaseListsTheFilterCombinationsItServes(t *testing.T) {
	// Reputation hides the worn 101; darkmoon hides only 105, not worn. The reference serves its own exclusions
	// with or without darkmoon; the reputation case serves reputation with or without darkmoon, exclusions included.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"reputation"}},
		{ID: 105, Slot: "head", WeightRank: 2, Filters: []string{"darkmoon"}},
		{ID: 102, Slot: "head", WeightRank: 3},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 105: 55, 201: 30}, pairedErr: 1}
	opts := search.Options{K: 5, Exclude: reference}
	best := search.Run(racer, cands, opts).Best

	ref := search.ReferenceCombinations(cands, best, opts)
	cases := search.Cases(racer, cands, best, opts)

	if got, want := joined(ref), []string{"darkmoon+profession+pvp", "profession+pvp"}; !slices.Equal(got, want) {
		t.Fatalf("reference combinations = %v, want %v", got, want)
	}
	if got, want := joined(cases[0].Combinations), []string{"darkmoon+profession+pvp+reputation", "profession+pvp+reputation"}; len(cases) != 1 || !slices.Equal(got, want) {
		t.Fatalf("case combinations = %v, want %v", got, want)
	}
}
