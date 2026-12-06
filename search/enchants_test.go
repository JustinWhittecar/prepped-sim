package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// enchantRacer: fakeRacer's items plus enchant values; an enchant fits only the items its fit table lists.
type enchantRacer struct {
	fakeRacer
	enchant map[int]float64
	fit     map[int][]int // enchant -> the items it goes on
}

func (f enchantRacer) dpsWith(s search.Set, e search.Enchants) float64 {
	total := f.dps(s)
	for _, id := range e {
		total += f.enchant[id]
	}
	return total
}

func (f enchantRacer) RaceEnchants(set search.Set, baseline search.Enchants, challengers []search.Enchants) []search.Result {
	out := make([]search.Result, len(challengers))
	for i, c := range challengers {
		out[i] = search.Result{Set: set, Delta: f.dpsWith(set, c) - f.dpsWith(set, baseline), PairedErr: f.pairedErr}
	}
	return out
}

func (f enchantRacer) Fits(enchant, item int) bool {
	for _, id := range f.fit[enchant] {
		if id == item {
			return true
		}
	}
	return false
}

func TestEnchantPassKeepsAnEnchantThatWinsOutsideTheTieGroup(t *testing.T) {
	// Prepped's order seeds the head with 1001 (5); 1002 (12) wins by 7 > 3 SE. Hands: 2001 (4) is the seed,
	// 2002 (6) wins by only 2, inside 3 SE: the seed stays.
	best := search.Set{"head": 101, "hands": 201}
	allowed := []search.Enchant{
		{ID: 1001, Slot: "head"}, {ID: 1002, Slot: "head"},
		{ID: 2001, Slot: "hands"}, {ID: 2002, Slot: "hands"},
	}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 50, 201: 30}, pairedErr: 1},
		enchant: map[int]float64{1001: 5, 1002: 12, 2001: 4, 2002: 6},
		fit:     map[int][]int{1001: {101}, 1002: {101}, 2001: {201}, 2002: {201}}}

	got := search.EnchantPass(racer, best, allowed, nil)

	if got["head"] != 1002 || got["hands"] != 2001 || len(got) != 2 {
		t.Fatalf("enchants = %v, want head 1002, hands 2001", got)
	}
}
