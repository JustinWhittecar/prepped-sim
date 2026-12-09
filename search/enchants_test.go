package search_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// enchantRacer: fakeRacer's items plus enchant values; an enchant fits only the items its fit table lists.
type enchantRacer struct {
	fakeRacer
	enchant  map[int]float64
	fit      map[int][]int // enchant -> the items it goes on
	unsimmed map[int]bool  // enchants upstream can't model
}

func (f enchantRacer) Simmed(enchant int) bool { return !f.unsimmed[enchant] }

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

func (f enchantRacer) DPS(s search.Set, e search.Enchants) float64 { return f.dpsWith(s, e) }

// RaceEnchanted: challenger i wearing enchants[i] against baseline wearing baseEnchants.
func (f enchantRacer) RaceEnchanted(baseline search.Set, baseEnchants search.Enchants, challengers []search.Set, enchants []search.Enchants) []search.Result {
	out := make([]search.Result, len(challengers))
	for i, c := range challengers {
		out[i] = search.Result{Set: c, Delta: f.dpsWith(c, enchants[i]) - f.dpsWith(baseline, baseEnchants), PairedErr: f.pairedErr}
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

func TestAnEnchantIsRacedOnlyOnItemsItFits(t *testing.T) {
	// Prepped lists the two-hand 3001 (worth 50) first, but the main hand is the one-hander 402: 3001 doesn't fit,
	// so the seed is 3002 (8), and 3001 is never raced. The off hand 501 takes no enchant: no entry.
	best := search.Set{"main hand": 402, "off hand": 501}
	allowed := []search.Enchant{{ID: 3001, Slot: "main hand"}, {ID: 3002, Slot: "main hand"}, {ID: 3003, Slot: "off hand"}}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{402: 65, 501: 40}, pairedErr: 1},
		enchant: map[int]float64{3001: 50, 3002: 8, 3003: 9},
		fit:     map[int][]int{3001: {401}, 3002: {401, 402}, 3003: {502}}}

	got := search.EnchantPass(racer, best, allowed, nil)

	if got["main hand"] != 3002 || len(got) != 1 {
		t.Fatalf("enchants = %v, want only main hand 3002", got)
	}
}

func TestBothRingsTakeTheFingerSlotsEnchants(t *testing.T) {
	// "finger" lists 4001 (2) then 4002 (9): each ring is seeded with 4001 and swaps to 4002 (+7 > 3 SE).
	best := search.Set{"finger 1": 301, "finger 2": 303}
	allowed := []search.Enchant{{ID: 4001, Slot: "finger"}, {ID: 4002, Slot: "finger"}}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{301: 40, 303: 35}, pairedErr: 1},
		enchant: map[int]float64{4001: 2, 4002: 9},
		fit:     map[int][]int{4001: {301, 303}, 4002: {301, 303}}}

	got := search.EnchantPass(racer, best, allowed, nil)

	if got["finger 1"] != 4002 || got["finger 2"] != 4002 {
		t.Fatalf("enchants = %v, want 4002 on both rings", got)
	}
}

func TestExcludedFiltersLeaveTheirEnchantsOut(t *testing.T) {
	// 1001 (30) needs a profession the reference doesn't have; 1002 (20) needs reputation, which the reference has.
	best := search.Set{"head": 101}
	allowed := []search.Enchant{
		{ID: 1001, Slot: "head", Filters: []string{"profession"}}, {ID: 1002, Slot: "head", Filters: []string{"reputation"}},
		{ID: 1003, Slot: "head"},
	}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 50}, pairedErr: 1},
		enchant: map[int]float64{1001: 30, 1002: 20, 1003: 10},
		fit:     map[int][]int{1001: {101}, 1002: {101}, 1003: {101}}}

	got := search.EnchantPass(racer, best, allowed, map[string]bool{"pvp": true, "profession": true})

	if got["head"] != 1002 {
		t.Fatalf("head enchant = %d, want 1002 (1001 needs a profession)", got["head"])
	}
}

func TestRunRacesRowsOnTheEnchantedBestSet(t *testing.T) {
	// Best head 102 (60); the enchant pass seeds 1001 (5) and swaps to 1002 (12, +7): the best set is 72.
	// 1000 (profession) is left out. Rows: 101 keeps 1002 (it fits): 62, -10. 1002 doesn't fit 103, so it takes the
	// head's first fitting allowed enchant, 1001: 64, -8.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}, {ID: 103, Slot: "head", WeightRank: 3},
	}
	allowed := []search.Enchant{
		{ID: 1000, Slot: "head", Filters: []string{"profession"}}, {ID: 1001, Slot: "head"}, {ID: 1002, Slot: "head"},
	}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 50, 102: 60, 103: 59}, pairedErr: 1},
		enchant: map[int]float64{1000: 1, 1001: 5, 1002: 12},
		fit:     map[int][]int{1000: {101, 102, 103}, 1001: {101, 102, 103}, 1002: {101, 102}}}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15, Enchants: allowed, Exclude: reference})

	if out.Enchants["head"] != 1002 || out.BestDPS != 72 {
		t.Fatalf("enchants = %v, best DPS %v; want head 1002, 72", out.Enchants, out.BestDPS)
	}
	rowsEqual(t, "head", out.Rows["head"], []search.Row{
		{ID: 102, Tie: true}, {ID: 103, Delta: -8, PairedErr: 1}, {ID: 101, Delta: -10, PairedErr: 1}})
}

func TestAnEnchantWinMustAlsoClearTheDPSFloor(t *testing.T) {
	// Paired error 0: 1002 is only 0.0007 better than the seed 1001, a tie, so Prepped's default stays.
	best := search.Set{"head": 101}
	allowed := []search.Enchant{{ID: 1001, Slot: "head"}, {ID: 1002, Slot: "head"}}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 50}, pairedErr: 0},
		enchant: map[int]float64{1001: 5, 1002: 5.0007}, fit: map[int][]int{1001: {101}, 1002: {101}}}

	if got := search.EnchantPass(racer, best, allowed, nil); got["head"] != 1001 {
		t.Fatalf("head enchant = %d, want the default 1001", got["head"])
	}
}

func TestAnEnchantUpstreamCannotModelIsNeverWornOrRaced(t *testing.T) {
	// 1001 comes first in Prepped's order, so it would seed the head, but upstream can't model it: it would race as
	// no enchant. The head takes 1002 instead, and no race wears 1001, the pass's or a row's refit.
	best := search.Set{"head": 101}
	allowed := []search.Enchant{{ID: 1001, Slot: "head"}, {ID: 1002, Slot: "head"}}
	var calls []enchantCall
	racer := recordingRacer{calls: &calls, enchantRacer: enchantRacer{
		fakeRacer: fakeRacer{value: map[int]float64{101: 50, 102: 40}, pairedErr: 1},
		enchant:   map[int]float64{1001: 0, 1002: 3},
		fit:       map[int][]int{1001: {101, 102}, 1002: {101, 102}}, unsimmed: map[int]bool{1001: true}}}

	if got := search.EnchantPass(racer, best, allowed, nil); got["head"] != 1002 || len(got) != 1 {
		t.Fatalf("enchants = %v, want head 1002", got)
	}
	for _, c := range calls {
		for _, e := range append([]search.Enchants{c.baseline}, c.challengers...) {
			if e["head"] == 1001 {
				t.Fatalf("race wears the unmodelled 1001: %v", e)
			}
		}
	}
}

// A dual-wielder's off hand (prepped#110 exports the Enchant Weapon recipes under "off hand" too): enchanted and
// valued on its own weapon, its own choice, whatever the main hand wears.
func TestADualWieldersOffHandIsEnchantedAndValuedOnItsOwn(t *testing.T) {
	// Main hand 402 and off hand 403, both one-handers. The fake adds an enchant's worth wherever it is worn, so each
	// hand's best is Crusader 1900 (20) over Superior Striking 1897 (8), seeded in Prepped's order (1897 first).
	// The shield enchant 1886 is under "off hand" as well, and fits neither weapon.
	best := search.Set{"main hand": 402, "off hand": 403}
	allowed := []search.Enchant{
		{ID: 1897, Slot: "main hand"}, {ID: 1900, Slot: "main hand"},
		{ID: 1897, Slot: "off hand"}, {ID: 1900, Slot: "off hand"}, {ID: 1886, Slot: "off hand"},
	}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{402: 60, 403: 40}, pairedErr: 1},
		enchant: map[int]float64{1897: 8, 1900: 20, 1886: 5},
		fit:     map[int][]int{1897: {402, 403}, 1900: {402, 403}, 1886: {501}}}

	worn := search.EnchantPass(racer, best, allowed, nil)
	if worn["main hand"] != 1900 || worn["off hand"] != 1900 || len(worn) != 2 {
		t.Fatalf("enchants = %v, want Crusader 1900 on each hand", worn)
	}

	values := search.EnchantValues(racer, best, worn, allowed)
	valuesEqual(t, "off hand", values["off hand"], []search.EnchantValue{{ID: 1900, Gain: 20, PairedErr: 1}, {ID: 1897, Gain: 8, PairedErr: 1}})
	valuesEqual(t, "main hand", values["main hand"], []search.EnchantValue{{ID: 1900, Gain: 20, PairedErr: 1}, {ID: 1897, Gain: 8, PairedErr: 1}})
}
