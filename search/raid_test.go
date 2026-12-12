package search_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// ids: the candidates' IDs in order.
func ids(cs []search.Candidate) []int {
	var out []int
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

// keys: each combination as Prepped keys a filter state: sorted, joined by "+".
func keys(combos [][]string) []string {
	var out []string
	for _, c := range combos {
		out = append(out, strings.Join(c, "+"))
	}
	return out
}

func TestRaidExportAddsItsNewItems(t *testing.T) {
	// The raid export (every raid filter ticked) has the reference's items and the raid ones, 901 tagged with its
	// raid and 902 not tagged at all: both are added; the tag goes, the item's other filters stay.
	ref := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, Filters: []string{"reputation"}}}
	raid := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1, Filters: []string{"hyjal", "profession"}},
		{ID: 101, Slot: "head", WeightRank: 2}, {ID: 102, Slot: "head", WeightRank: 3, Filters: []string{"reputation"}},
		{ID: 902, Slot: "hands", WeightRank: 1},
	}

	refOut, pool, added := search.SplitRaid(ref, raid)

	if !slices.Equal(ids(refOut), []int{101, 102}) {
		t.Fatalf("reference = %v, want 101 102", ids(refOut))
	}
	if !slices.Equal(ids(pool), []int{901, 101, 102, 902}) || !slices.Equal(added, []int{901, 902}) {
		t.Fatalf("pool = %v, added %v; want the raid export's order, 901 and 902 added", ids(pool), added)
	}
	if !slices.Equal(pool[0].Filters, []string{"profession"}) || !slices.Equal(pool[2].Filters, []string{"reputation"}) {
		t.Fatalf("pool filters = %v, %v; want the raid tag gone, the rest kept", pool[0].Filters, pool[2].Filters)
	}
	if !slices.Equal(raid[0].Filters, []string{"hyjal", "profession"}) {
		t.Fatalf("the raid export's own candidate changed: %v", raid[0].Filters)
	}
}

func TestNoRaidExportAndNoRaidItemsIsNoRaidCase(t *testing.T) {
	// A Prepped ref without raid loot: no raid export, or one with nothing new (an exporter that doesn't know the
	// mode writes the reference's list again). Nothing is added, so the run has no raid case.
	ref := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 201, Slot: "hands", WeightRank: 1, Filters: []string{"pvp"}}}
	for name, raid := range map[string][]search.Candidate{"no export": nil, "same list": slices.Clone(ref)} {
		refOut, pool, added := search.SplitRaid(ref, raid)
		if len(added) != 0 || !slices.Equal(ids(refOut), []int{101, 201}) || !slices.Equal(ids(pool), []int{101, 201}) {
			t.Fatalf("%s: reference %v, pool %v, added %v; want both the reference, none added", name, ids(refOut), ids(pool), added)
		}
	}
}

func TestRaidTaggedItemsInTheReferenceExportAreOnlyTheRaidCases(t *testing.T) {
	// A Prepped whose reference export tags raid items (as it tags PvP ones) and writes no raid export: the tagged
	// items leave the reference and make the raid case.
	ref := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1, Filters: []string{"onyxia"}},
		{ID: 101, Slot: "head", WeightRank: 2},
	}
	refOut, pool, added := search.SplitRaid(ref, nil)
	if !slices.Equal(ids(refOut), []int{101}) || !slices.Equal(ids(pool), []int{901, 101}) || !slices.Equal(added, []int{901}) {
		t.Fatalf("reference %v, pool %v, added %v; want 101 | 901 101 | 901", ids(refOut), ids(pool), added)
	}
	if pool[0].Filters != nil {
		t.Fatalf("901's filters = %v, want none", pool[0].Filters)
	}
}

func TestTheRaidCaseIsTheBestSetWithRaidLootIn(t *testing.T) {
	// Reference best: head 101 + hands 201. The raid pool adds head 901 (80) and hands 902 (20, worse than 201);
	// PvP 903 (99) stays out, as in the reference. The case wears 901 and keeps 201, and ranks its rows against that set.
	ref := []search.Candidate{
		{ID: 903, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 2}, {ID: 201, Slot: "hands", WeightRank: 1},
	}
	raid := []search.Candidate{
		{ID: 903, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 901, Slot: "head", WeightRank: 2, Filters: []string{"onyxia"}},
		{ID: 101, Slot: "head", WeightRank: 3},
		{ID: 902, Slot: "hands", WeightRank: 1, Filters: []string{"barrow"}}, {ID: 201, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 201: 30, 901: 80, 902: 20, 903: 99}, pairedErr: 1}
	opts := search.Options{K: 5, Exclude: reference, Rows: 15, Near: true}
	refOut, pool, added := search.SplitRaid(ref, raid)
	best := search.Run(racer, refOut, opts).Best

	c := search.Raid(racer, pool, added, best, opts)

	if c.Outcome.Best["head"] != 901 || c.Outcome.Best["hands"] != 201 || len(c.Outcome.Best) != 2 {
		t.Fatalf("raid best = %v, want head 901 + hands 201", c.Outcome.Best)
	}
	// Its rows are raced against its own best set: 901 is the head's 0, 101 behind it by 20.
	if h := c.Outcome.Rows["head"]; len(h) != 2 || h[0].ID != 901 || h[0].Delta != 0 || h[1].ID != 101 || h[1].Delta != -20 {
		t.Fatalf("raid head rows = %+v, want 901 at 0, 101 at -20", h)
	}
	if c.Outcome.BestDPS != 110 {
		t.Fatalf("raid best DPS = %v, want 110", c.Outcome.BestDPS)
	}
	if !slices.Equal(c.Added, []int{901, 902}) {
		t.Fatalf("added = %v, want 901 902", c.Added)
	}
	if got := keys(c.Filters); !slices.Equal(got, []string{"barrow+hyjal+onyxia+profession+pvp"}) {
		t.Fatalf("raid case keys = %v, want barrow+hyjal+onyxia+profession+pvp", got)
	}
}

func TestTheRaidCaseServesEveryHidingStateItsBestSetSurvives(t *testing.T) {
	// Darkmoon hides only 105, which the raid best set doesn't wear: the case holds with darkmoon ticked or not.
	// Reputation hides 102, which it wears (the raid loot fills only the head): states with reputation ticked are not
	// the raid case's, and stay on weights.
	pool := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1},
		{ID: 105, Slot: "hands", WeightRank: 1, Filters: []string{"darkmoon"}},
		{ID: 102, Slot: "hands", WeightRank: 2, Filters: []string{"reputation"}},
	}
	best := search.Set{"head": 901, "hands": 102}

	got := keys(search.RaidCombinations(pool, best, search.Options{Exclude: reference}))

	want := []string{"barrow+hyjal+onyxia+profession+pvp", "barrow+darkmoon+hyjal+onyxia+profession+pvp"}
	if !slices.Equal(got, want) {
		t.Fatalf("raid case keys = %v, want %v", got, want)
	}
}

func TestTheRaidCaseKeysAreTheReferencesPlusEveryRaid(t *testing.T) {
	// With the same hiding picture, each raid key is a reference key with barrow, hyjal and onyxia added.
	pool := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1},
		{ID: 105, Slot: "hands", WeightRank: 1, Filters: []string{"darkmoon"}},
		{ID: 106, Slot: "hands", WeightRank: 2, Filters: []string{"reputation"}},
		{ID: 201, Slot: "hands", WeightRank: 3},
	}
	best := search.Set{"head": 101, "hands": 201}
	opts := search.Options{Exclude: reference}

	refKeys := keys(search.ReferenceCombinations(pool, best, opts))
	raidKeys := keys(search.RaidCombinations(pool, best, opts))

	if len(refKeys) != 4 || len(raidKeys) != len(refKeys) {
		t.Fatalf("reference keys %v, raid keys %v: want 4 each", refKeys, raidKeys)
	}
	for i, k := range refKeys {
		parts := append(strings.Split(k, "+"), search.RaidFilters...)
		slices.Sort(parts)
		if want := strings.Join(parts, "+"); raidKeys[i] != want {
			t.Fatalf("raid key %d = %q, want %q (reference %q plus every raid)", i, raidKeys[i], want, k)
		}
	}
}

func TestTheRaidCaseAdoptsAMissThenRanksItsRowsAgainstIt(t *testing.T) {
	// Raid set 7: head 902 and feet 912 each lose 1 in place to 901 and 911, together +3. Step 2 tries one slot at a
	// time, so it misses the pair; step 5b finds it. The raid case adopts it (the reference would keep its set and
	// report the miss), and its rows are raced against the adopted set: 902 is the head's 0, 901 at -2.
	ref := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 301, Slot: "feet", WeightRank: 1}}
	raid := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1, Filters: []string{"hyjal"}},
		{ID: 902, Slot: "head", WeightRank: 2, SetID: 7, Filters: []string{"hyjal"}},
		{ID: 101, Slot: "head", WeightRank: 3},
		{ID: 911, Slot: "feet", WeightRank: 1, Filters: []string{"hyjal"}},
		{ID: 912, Slot: "feet", WeightRank: 2, SetID: 7, Filters: []string{"hyjal"}},
		{ID: 301, Slot: "feet", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{101: 40, 301: 20, 901: 50, 902: 49, 911: 30, 912: 29}, pairedErr: 0.1,
		bonus: setBonus([]int{902, 912}, 2, 3)}
	opts := search.Options{K: 1, Exclude: reference, Rows: 15, Near: true}
	refOut, pool, added := search.SplitRaid(ref, raid)
	best := search.Run(racer, refOut, opts).Best

	c := search.Raid(racer, pool, added, best, opts)

	if c.Outcome.Best["head"] != 902 || c.Outcome.Best["feet"] != 912 {
		t.Fatalf("raid best = %v, want the adopted set 902 + 912", c.Outcome.Best)
	}
	if h := c.Outcome.Rows["head"]; len(h) != 3 || h[0].ID != 902 || h[0].Delta != 0 || h[1].ID != 901 || h[1].Delta != -2 {
		t.Fatalf("raid head rows = %+v, want 902 at 0, then 901 at -2", h)
	}
}

func TestNarrowedRaidRowsRankOnlyTheirItems(t *testing.T) {
	// Narrowed rows (a DPS spec): the raid head 901 is no row item, so the head ranks only what the raid best set
	// wears there; hands rank both of theirs.
	pool := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1}, {ID: 101, Slot: "head", WeightRank: 2},
		{ID: 902, Slot: "hands", WeightRank: 1}, {ID: 201, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 901: 80, 201: 30, 902: 20}, pairedErr: 1}
	opts := search.Options{K: 5, Rows: 15, Near: true, RowItems: map[int]bool{101: true, 902: true, 201: true}}

	c := search.Raid(racer, pool, []int{901, 902}, search.Set{"head": 101, "hands": 201}, opts)

	if h := c.Outcome.Rows["head"]; len(h) != 2 || h[0].ID != 901 || h[1].ID != 101 {
		t.Fatalf("head rows = %+v, want worn 901 then row item 101", h)
	}
	if h := c.Outcome.Rows["hands"]; len(h) != 2 || h[0].ID != 201 || h[1].ID != 902 {
		t.Fatalf("hands rows = %+v, want 201 then 902", h)
	}
}

func TestNarrowedRaidRowsAddCalibrationRows(t *testing.T) {
	// The raid case ranks calibration rows too: its head's top plain-stat item 903 (no row item, not worn) beside
	// the worn 901 and the row item 101; 904, the second plain one, is past Calibration 1.
	pool := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1}, {ID: 903, Slot: "head", WeightRank: 2},
		{ID: 101, Slot: "head", WeightRank: 3}, {ID: 904, Slot: "head", WeightRank: 4},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 901: 80, 903: 70, 904: 65}, pairedErr: 1}
	opts := search.Options{K: 5, Rows: 15, Near: true, RowItems: map[int]bool{101: true}, Calibration: 1}

	c := search.Raid(racer, pool, []int{901, 903, 904}, search.Set{"head": 101}, opts)

	var got []int
	for _, r := range c.Outcome.Rows["head"] {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, []int{901, 903, 101}) {
		t.Fatalf("raid head rows = %v, want worn 901, calibration 903, row item 101", got)
	}
}
