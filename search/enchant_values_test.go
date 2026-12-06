package search_test

import (
	"maps"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// recordingRacer: enchantRacer that keeps each RaceEnchants call's baseline and challengers.
type recordingRacer struct {
	enchantRacer
	calls *[]enchantCall
}

type enchantCall struct {
	baseline    search.Enchants
	challengers []search.Enchants
}

func (r recordingRacer) RaceEnchants(set search.Set, baseline search.Enchants, challengers []search.Enchants) []search.Result {
	*r.calls = append(*r.calls, enchantCall{baseline, challengers})
	return r.enchantRacer.RaceEnchants(set, baseline, challengers)
}

func valuesEqual(t *testing.T, slot string, got, want []search.EnchantValue) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s values = %+v, want %+v", slot, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s value %d = %+v, want %+v (all: %+v)", slot, i, got[i], want[i], got)
		}
	}
}

func TestEnchantValuesRaceEachFittingEnchantAgainstNoEnchantThere(t *testing.T) {
	// The best set wears head 1002 and hands 2001. Head: 1001 (5) and 1002 (12), each raced against no head enchant
	// with the hands keeping 2001; best gain first. Hands: 2002 (6), 2001 (4), with the head keeping 1002.
	best := search.Set{"head": 101, "hands": 201}
	worn := search.Enchants{"head": 1002, "hands": 2001}
	allowed := []search.Enchant{
		{ID: 1001, Slot: "head"}, {ID: 1002, Slot: "head"},
		{ID: 2001, Slot: "hands"}, {ID: 2002, Slot: "hands"},
	}
	var calls []enchantCall
	racer := recordingRacer{calls: &calls, enchantRacer: enchantRacer{
		fakeRacer: fakeRacer{value: map[int]float64{101: 50, 201: 30}, pairedErr: 0.5},
		enchant:   map[int]float64{1001: 5, 1002: 12, 2001: 4, 2002: 6},
		fit:       map[int][]int{1001: {101}, 1002: {101}, 2001: {201}, 2002: {201}}}}

	got := search.EnchantValues(racer, best, worn, allowed)

	valuesEqual(t, "head", got["head"], []search.EnchantValue{{ID: 1002, Gain: 12, PairedErr: 0.5}, {ID: 1001, Gain: 5, PairedErr: 0.5}})
	valuesEqual(t, "hands", got["hands"], []search.EnchantValue{{ID: 2002, Gain: 6, PairedErr: 0.5}, {ID: 2001, Gain: 4, PairedErr: 0.5}})
	if len(got) != 2 {
		t.Fatalf("values for %d slots, want 2: %v", len(got), got)
	}
	// One race per position: its baseline is the best set's enchants without that position's.
	if len(calls) != 2 {
		t.Fatalf("%d races, want 2", len(calls))
	}
	for _, c := range calls {
		if len(c.baseline) != 1 {
			t.Fatalf("baseline %v: want the other position's enchant only", c.baseline)
		}
		for p, id := range c.baseline {
			if worn[p] != id {
				t.Fatalf("baseline %v: %s should keep %d", c.baseline, p, worn[p])
			}
			for _, ch := range c.challengers {
				if ch[p] != id || len(ch) != 2 {
					t.Fatalf("challenger %v: %s should keep %d", ch, p, worn[p])
				}
			}
		}
	}
}

func TestEnchantValuesIncludeEveryFilteredEnchant(t *testing.T) {
	// Values are facts about enchants: Prepped hides what a player's filters say, so a Nexus Crystal, profession or
	// reputation enchant is valued too (the enchant pass leaves out what the reference profile's filters hide).
	best := search.Set{"hands": 201}
	allowed := []search.Enchant{
		{ID: 2001, Slot: "hands", Filters: []string{"nexus"}}, {ID: 2002, Slot: "hands", Filters: []string{"profession"}},
		{ID: 2003, Slot: "hands", Filters: []string{"reputation"}}, {ID: 2004, Slot: "hands"},
	}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{201: 30}, pairedErr: 0.1},
		enchant: map[int]float64{2001: 9, 2002: 7, 2003: 3, 2004: 1},
		fit:     map[int][]int{2001: {201}, 2002: {201}, 2003: {201}, 2004: {201}}}

	got := search.EnchantValues(racer, best, search.Enchants{"hands": 2004}, allowed)

	valuesEqual(t, "hands", got["hands"], []search.EnchantValue{
		{ID: 2001, Gain: 9, PairedErr: 0.1}, {ID: 2002, Gain: 7, PairedErr: 0.1},
		{ID: 2003, Gain: 3, PairedErr: 0.1}, {ID: 2004, Gain: 1, PairedErr: 0.1}})
}

func TestEnchantValuesOnlyWhereTheEnchantFitsTheBestSetsItem(t *testing.T) {
	// The main hand is the one-hander 402: the two-hand 3001 doesn't fit it, so it has no value (Prepped falls back to
	// its weights). No off hand in the best set: no off hand values. Rings: valued on the first ring, keyed "finger".
	best := search.Set{"main hand": 402, "finger 1": 301, "finger 2": 303}
	allowed := []search.Enchant{
		{ID: 3001, Slot: "main hand"}, {ID: 3002, Slot: "main hand"}, {ID: 3003, Slot: "off hand"},
		{ID: 4001, Slot: "finger"}, {ID: 4002, Slot: "finger"},
	}
	var calls []enchantCall
	racer := recordingRacer{calls: &calls, enchantRacer: enchantRacer{
		fakeRacer: fakeRacer{value: map[int]float64{402: 65, 301: 40, 303: 35}, pairedErr: 1},
		enchant:   map[int]float64{3001: 50, 3002: 8, 3003: 9, 4001: 4, 4002: 6},
		fit:       map[int][]int{3001: {401}, 3002: {401, 402}, 3003: {501}, 4001: {301, 303}, 4002: {301}}}}

	got := search.EnchantValues(racer, best, search.Enchants{"main hand": 3002}, allowed)

	valuesEqual(t, "main hand", got["main hand"], []search.EnchantValue{{ID: 3002, Gain: 8, PairedErr: 1}})
	valuesEqual(t, "finger", got["finger"], []search.EnchantValue{{ID: 4002, Gain: 6, PairedErr: 1}, {ID: 4001, Gain: 4, PairedErr: 1}})
	if _, ok := got["off hand"]; ok || len(got) != 2 {
		t.Fatalf("values = %v, want main hand and finger only", got)
	}
	for _, c := range calls {
		for _, ch := range c.challengers {
			if _, ok := ch["finger 2"]; ok {
				t.Fatalf("challenger %v enchants the second ring", ch)
			}
		}
	}
}

func TestAnEnchantsGainCountsOnlyOutsideTheTieGroup(t *testing.T) {
	// Gear's rule (owner 2026-12-06): a gain counts only past max(3 paired SE, 0.05 DPS); else it is "≈" no gain.
	// Paired error 1: 4 counts, 3 and -2 don't. 0.03 at paired error 0 is under the floor.
	best := search.Set{"head": 101}
	allowed := []search.Enchant{{ID: 1, Slot: "head"}, {ID: 2, Slot: "head"}, {ID: 3, Slot: "head"}, {ID: 4, Slot: "head"}}
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 64}, pairedErr: 1},
		enchant: map[int]float64{1: 4, 2: 3, 3: -2, 4: 0.03125},
		fit:     map[int][]int{1: {101}, 2: {101}, 3: {101}, 4: {101}}}

	got := search.EnchantValues(racer, best, nil, allowed)

	valuesEqual(t, "head", got["head"], []search.EnchantValue{
		{ID: 1, Gain: 4, PairedErr: 1}, {ID: 2, Gain: 3, PairedErr: 1, Tie: true},
		{ID: 4, Gain: 0.03125, PairedErr: 1, Tie: true}, {ID: 3, Gain: -2, PairedErr: 1, Tie: true}})

	racer.pairedErr = 0
	if v := search.EnchantValues(racer, best, nil, allowed[3:])["head"]; len(v) != 1 || !v[0].Tie {
		t.Fatalf("0.03 at paired error 0 = %+v, want a tie (under the 0.05 floor)", v)
	}
}

func TestEnchantValuesLeaveTheWornEnchantsAlone(t *testing.T) {
	worn := search.Enchants{"head": 1}
	keep := maps.Clone(worn)
	racer := enchantRacer{fakeRacer: fakeRacer{value: map[int]float64{101: 50}}, enchant: map[int]float64{1: 4},
		fit: map[int][]int{1: {101}}}
	search.EnchantValues(racer, search.Set{"head": 101}, worn, []search.Enchant{{ID: 1, Slot: "head"}})
	if !maps.Equal(worn, keep) {
		t.Fatalf("worn = %v, want %v unchanged", worn, keep)
	}
}

func TestEnchantValuesMarkWhatUpstreamCannotModelWithoutRacingIt(t *testing.T) {
	// Upstream has 2003 and 2004 but nothing to model them with: racing them would show a confident "≈ 0". They're
	// listed after the valued ones as not simmed, unraced, in Prepped's order; 2005 (unmodelled, doesn't fit) isn't listed at all.
	best := search.Set{"hands": 201}
	allowed := []search.Enchant{{ID: 2004, Slot: "hands"}, {ID: 2001, Slot: "hands"}, {ID: 2003, Slot: "hands"},
		{ID: 2002, Slot: "hands"}, {ID: 2005, Slot: "hands"}}
	var calls []enchantCall
	racer := recordingRacer{calls: &calls, enchantRacer: enchantRacer{
		fakeRacer: fakeRacer{value: map[int]float64{201: 30}, pairedErr: 0.5},
		enchant:   map[int]float64{2001: 4, 2002: 6},
		fit:       map[int][]int{2001: {201}, 2002: {201}, 2003: {201}, 2004: {201}, 2005: {999}},
		unsimmed:  map[int]bool{2003: true, 2004: true, 2005: true}}}

	got := search.EnchantValues(racer, best, search.Enchants{"hands": 2002}, allowed)

	valuesEqual(t, "hands", got["hands"], []search.EnchantValue{
		{ID: 2002, Gain: 6, PairedErr: 0.5}, {ID: 2001, Gain: 4, PairedErr: 0.5},
		{ID: 2004, NotSimmed: true}, {ID: 2003, NotSimmed: true}})
	for _, c := range calls {
		for _, ch := range c.challengers {
			if ch["hands"] == 2003 || ch["hands"] == 2004 {
				t.Fatalf("raced the unmodelled %v", ch)
			}
		}
	}

	// A slot whose fitting enchants are all unmodelled races nothing and lists them all as not simmed.
	calls = nil
	got = search.EnchantValues(racer, best, nil, allowed[2:3])
	valuesEqual(t, "hands", got["hands"], []search.EnchantValue{{ID: 2003, NotSimmed: true}})
	if len(calls) != 0 {
		t.Fatalf("%d races for a slot with nothing to sim", len(calls))
	}
}
