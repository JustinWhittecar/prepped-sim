package search_test

import (
	"maps"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

func warmCands() []search.Candidate {
	return []search.Candidate{
		{ID: 1, Slot: "head", WeightRank: 1}, {ID: 2, Slot: "head", WeightRank: 2}, {ID: 3, Slot: "head", WeightRank: 3, Filters: []string{"pvp"}},
		{ID: 11, Slot: "finger", WeightRank: 1}, {ID: 12, Slot: "finger", WeightRank: 2, Unique: 7}, {ID: 13, Slot: "finger", WeightRank: 3, Unique: 7}, {ID: 14, Slot: "finger", WeightRank: 4},
		{ID: 21, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 22, Slot: "main hand", WeightRank: 2},
		{ID: 31, Slot: "off hand", WeightRank: 1}, {ID: 32, Slot: "off hand", WeightRank: 2},
	}
}

func TestWarmStart(t *testing.T) {
	pvp := map[string]bool{"pvp": true}
	for name, c := range map[string]struct {
		prev, want search.Set
		kept       int
	}{
		"kept whole": {
			search.Set{"head": 2, "finger 1": 14, "finger 2": 12, "main hand": 22, "off hand": 32},
			search.Set{"head": 2, "finger 1": 14, "finger 2": 12, "main hand": 22, "off hand": 32}, 5},
		"gone and hidden items refilled": {
			search.Set{"head": 3, "finger 1": 14, "finger 2": 99, "main hand": 22, "off hand": 32},
			search.Set{"head": 1, "finger 1": 14, "finger 2": 11, "main hand": 22, "off hand": 32}, 3},
		"unique group and doubles": {
			search.Set{"head": 2, "finger 1": 12, "finger 2": 13, "main hand": 22, "off hand": 32},
			search.Set{"head": 2, "finger 1": 12, "finger 2": 11, "main hand": 22, "off hand": 32}, 4},
		"the same ring twice": {
			search.Set{"head": 2, "finger 1": 14, "finger 2": 14, "main hand": 22, "off hand": 32},
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 22, "off hand": 32}, 4},
		"no off hand beside a two-hander": {
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 21, "off hand": 32},
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 21}, 4},
		"a lost main hand reseeds the weapons": {
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 99, "off hand": 32},
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 21}, 3},
		"a lost off hand is refilled": {
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 22, "off hand": 99},
			search.Set{"head": 2, "finger 1": 14, "finger 2": 11, "main hand": 22, "off hand": 31}, 4},
		"nothing left: the cold seed": {
			search.Set{"head": 99}, search.Set{"head": 1, "finger 1": 11, "finger 2": 12, "main hand": 21}, 0},
	} {
		got, kept := search.WarmStart(warmCands(), c.prev, pvp)
		if !maps.Equal(got, c.want) || kept != c.kept {
			t.Errorf("%s: %v kept %d, want %v kept %d", name, got, kept, c.want, c.kept)
		}
	}
}

// From last run's answer the search needs one pass, to confirm it; an upgrade since is still found.
func TestWarmStartStillFindsAnUpgrade(t *testing.T) {
	racer := fakeRacer{value: map[int]float64{1: 5, 2: 9, 11: 3, 12: 3, 14: 9, 21: 10, 22: 1, 31: 1}, pairedErr: 0.1}
	start, _ := search.WarmStart(warmCands(), search.Set{"head": 1, "finger 1": 14, "finger 2": 11, "main hand": 21}, nil)
	if best := search.Run(racer, warmCands(), search.Options{K: 5, Start: start}).Best; best["head"] != 2 {
		t.Errorf("best %v, want head 2", best)
	}
}
