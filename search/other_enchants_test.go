package search_test

import (
	"reflect"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// kinds: 300s two-handers, 310s one-handers, 400s held items, 410s shields, 420s off-hand weapons.
func kinds(item int, offHand bool) string {
	switch {
	case item >= 300 && item < 310:
		return search.TwoHand
	case item >= 310 && item < 320 && !offHand:
		return search.OneHand
	case item >= 400 && item < 410:
		return search.Held
	case item >= 410 && item < 420:
		return search.Shield
	}
	return search.OffWeapon
}

// weaponEnchants: 1 goes on any main hand (10), 2 on two-handers only (25), 3 on held items (2), 4 on shields (7), 5
// can't be simmed. head's 9 is worn throughout.
func weaponRacer(calls *[]enchantCall) recordingRacer {
	mains, twos := []int{300, 301, 310, 311}, []int{300, 301}
	return recordingRacer{calls: calls, enchantRacer: enchantRacer{
		fakeRacer: fakeRacer{pairedErr: 0.1},
		enchant:   map[int]float64{1: 10, 2: 25, 3: 2, 4: 7, 9: 1},
		fit:       map[int][]int{1: mains, 2: twos, 3: {400, 401}, 4: {410}, 5: twos, 9: {101}},
		unsimmed:  map[int]bool{5: true}}}
}

var weaponAllowed = []search.Enchant{{ID: 9, Slot: "head"}, {ID: 1, Slot: "main hand"}, {ID: 2, Slot: "main hand"},
	{ID: 5, Slot: "main hand"}, {ID: 3, Slot: "off hand"}, {ID: 4, Slot: "off hand"}}

func TestOtherWeaponEnchantsValueTheSetupTheBestSetDoesNotUse(t *testing.T) {
	var calls []enchantCall
	r := weaponRacer(&calls)
	best := search.Set{"head": 101, "main hand": 310, "off hand": 400}
	worn := search.Enchants{"head": 9, "main hand": 1, "off hand": 3}
	setups := []search.Set{{"main hand": 311, "off hand": 401}, {"main hand": 301}, {"main hand": 300}, {"main hand": 310, "off hand": 410}}

	got := search.OtherWeaponEnchants(r, kinds, best, worn, weaponAllowed, nil, setups)

	want := []search.OtherEnchants{
		{Kind: search.Shield, Main: 310, Off: 410, Values: []search.EnchantValue{{ID: 4, Gain: 7, PairedErr: 0.1}}},
		// The first two-hander of setups, its two-hander-only enchant and the one-hander's; what upstream can't model is out.
		{Kind: search.TwoHand, Main: 301, Values: []search.EnchantValue{{ID: 2, Gain: 25, PairedErr: 0.1}, {ID: 1, Gain: 10, PairedErr: 0.1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// Each race keeps the rest of the set's enchants, and nothing in the raced slot. The two-hander has no off-hand one.
	if len(calls) != 2 || !reflect.DeepEqual(calls[0].baseline, search.Enchants{"head": 9}) ||
		!reflect.DeepEqual(calls[1].baseline, search.Enchants{"head": 9, "main hand": 1}) {
		t.Fatalf("baselines: %+v", calls)
	}
	if best["main hand"] != 310 || best["off hand"] != 400 || worn["off hand"] != 3 {
		t.Fatalf("the best set or its enchants changed: %v %v", best, worn)
	}
}

func TestOtherWeaponEnchantsOnATwoHandedBestSetValueBothHands(t *testing.T) {
	var calls []enchantCall
	got := search.OtherWeaponEnchants(weaponRacer(&calls), kinds, search.Set{"head": 101, "main hand": 300},
		search.Enchants{"head": 9, "main hand": 2}, weaponAllowed, nil, []search.Set{{"main hand": 300}, {"main hand": 311, "off hand": 400}})
	want := []search.OtherEnchants{
		{Kind: search.Held, Main: 311, Off: 400, Values: []search.EnchantValue{{ID: 3, Gain: 2, PairedErr: 0.1}}},
		{Kind: search.OneHand, Main: 311, Off: 400, Values: []search.EnchantValue{{ID: 1, Gain: 10, PairedErr: 0.1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// The held item's race wears the one-hander's default: the best set's own enchant is for two-handers only.
	if len(calls) != 2 || !reflect.DeepEqual(calls[1].baseline, search.Enchants{"head": 9, "main hand": 1}) {
		t.Fatalf("baselines %+v", calls)
	}
}

func TestNoOtherSetupNoValues(t *testing.T) {
	var calls []enchantCall
	got := search.OtherWeaponEnchants(weaponRacer(&calls), kinds, search.Set{"main hand": 300}, nil, weaponAllowed, nil,
		[]search.Set{{"main hand": 301}})
	if len(got) != 0 || len(calls) != 0 {
		t.Fatalf("got %+v after %d races, want none", got, len(calls))
	}
}

func TestWeaponSetupsRankedRowsThenCasesThenWeights(t *testing.T) {
	best := search.Set{"head": 101, "main hand": 310, "off hand": 400}
	rows := map[string][]search.Row{
		"main hand": {{ID: 310, OffHand: 400}, {ID: 311, OffHand: 401}, {ID: 300}},
		"off hand":  {{ID: 400}, {ID: 401}},
	}
	cases := []search.Set{{"head": 101, "main hand": 301}, {"main hand": 311, "off hand": 420}}
	cands := []search.Candidate{
		{ID: 410, Slot: "off hand", WeightRank: 2}, {ID: 402, Slot: "off hand", WeightRank: 1, Unique: 7},
		{ID: 411, Slot: "off hand", WeightRank: 9}, {ID: 302, Slot: "main hand", WeightRank: 1, TwoHand: true},
		{ID: 303, Slot: "main hand", WeightRank: 2, TwoHand: true, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 1, Unique: 7},
	}
	got := search.WeaponSetups(best, rows, cases, cands, map[string]bool{"pvp": true}, 2)
	want := []search.Set{
		{"main hand": 310, "off hand": 400}, {"main hand": 311, "off hand": 401}, {"main hand": 300}, // the rows, best first
		{"main hand": 310, "off hand": 400}, {"main hand": 310, "off hand": 401},
		{"main hand": 301}, {"main hand": 311, "off hand": 420}, // the cases
		{"main hand": 302},                  // then weights: not the hidden 303
		{"main hand": 310, "off hand": 410}, // not 402 (unique with the head), nor 411 (past the first 2)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestWeaponSetupsOnATwoHanderPairOffHandsWithTheFirstOneHander(t *testing.T) {
	best := search.Set{"main hand": 300}
	cands := []search.Candidate{{ID: 300, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 311, Slot: "main hand", WeightRank: 2},
		{ID: 310, Slot: "main hand", WeightRank: 3}, {ID: 400, Slot: "off hand", WeightRank: 1}}
	got := search.WeaponSetups(best, map[string][]search.Row{"main hand": {{ID: 300}}}, nil, cands, nil, 15)
	want := []search.Set{{"main hand": 300}, {"main hand": 300}, {"main hand": 311, "off hand": 400}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}
