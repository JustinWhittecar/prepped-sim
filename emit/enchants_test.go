package emit_test

import (
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

func TestEnchantValuesBySlotBestGainFirst(t *testing.T) {
	r := cat()
	r.EnchantValues = map[string][]search.EnchantValue{
		// Given out of order: the file lists the best gain first.
		"hands":     {{ID: 2564, Gain: 6.04, PairedErr: 0.2}, {ID: 2613, Gain: 0.02, PairedErr: 0.1, Tie: true}, {ID: 2934, Gain: 12.25, PairedErr: 0.3}},
		"finger":    {{ID: 2929, Gain: 3.1, PairedErr: 0.2}},
		"main hand": {{ID: 2646, Gain: 20, PairedErr: 0.5}, {ID: 1898, Gain: -0.04, PairedErr: 0.5, Tie: true}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
local hands = R.enchants[10]
eq(#hands, 3, "hands enchants")
eq(hands[1][1], 2934, "hands 1 id") eq(hands[1][2], 12.3, "hands 1 gain") eq(hands[1][3], nil, "hands 1 tie")
eq(hands[2][1], 2564, "hands 2 id") eq(hands[2][2], 6, "hands 2 gain")
eq(hands[3][1], 2613, "hands 3 id") eq(hands[3][2], 0, "hands 3 gain") eq(hands[3][3], true, "hands 3 tie")
eq(R.enchants[11][1][1], 2929, "rings under 11") eq(R.enchants[12], nil, "no second ring list")
eq(R.enchants[16][1][1], 2646, "main hand") eq(R.enchants[16][2][2], 0, "never -0") eq(R.enchants[16][2][3], true, "main hand 2 tie")
eq(R.enchants[1], nil, "no head values")
`)
}

func TestNoEnchantValuesIsAnEmptyTable(t *testing.T) {
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `
eq(type(R.enchants), "table", "enchants")
eq(next(R.enchants), nil, "no entries")
`)
}

func TestEnchantValuesGiveIdenticalBytes(t *testing.T) {
	full := func() emit.Run {
		r := cat()
		r.EnchantValues = map[string][]search.EnchantValue{
			"hands": {{ID: 3, Gain: 1}, {ID: 1, Gain: 1}, {ID: 2, Gain: 2}}, "feet": {{ID: 9, Gain: 1}},
			"back": {{ID: 7, Gain: 1}}, "finger": {{ID: 5, Gain: 1}}, "chest": {{ID: 6, Gain: 1}},
		}
		return r
	}
	first := string(lua(t, full()))
	for range 20 {
		if again := string(lua(t, full())); again != first {
			t.Fatalf("output changed between runs:\n%s\n---\n%s", first, again)
		}
	}
}

func TestRefusesEnchantValuesItCannotWrite(t *testing.T) {
	unknown := cat()
	unknown.EnchantValues = map[string][]search.EnchantValue{"shirt": {{ID: 1, Gain: 1}}}
	unraced := cat()
	unraced.EnchantValues = map[string][]search.EnchantValue{"hands": {{ID: 1, Gain: math.NaN()}}}
	for name, r := range map[string]emit.Run{"unknown slot": unknown, "no gain": unraced} {
		if b, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: no error; wrote\n%s", name, b)
		}
	}
}

func TestAnEnchantUpstreamCannotModelIsLeftForTheWeights(t *testing.T) {
	// Not simmed (spec §10): no row, so Prepped's reader estimates it from weights, as for an enchant upstream lacks;
	// a slot with nothing simmed has no list, and its weights decide as without sim data.
	r := cat()
	r.EnchantValues = map[string][]search.EnchantValue{
		"main hand": {{ID: 1900, Gain: 20, PairedErr: 0.5}, {ID: 912, NotSimmed: true}, {ID: 1899, NotSimmed: true}},
		"hands":     {{ID: 909, NotSimmed: true}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.enchants[16], 1, "main hand enchants") eq(R.enchants[16][1][1], 1900, "main hand simmed")
eq(R.enchants[10], nil, "hands: nothing simmed, no list")
`)
}

// A dual-wielder's off-hand weapon enchants (prepped#110) are under 17, apart from the main hand's 16, so Prepped
// stops borrowing the main hand's ranking for the off hand.
func TestOffHandEnchantValuesAreUnder17(t *testing.T) {
	r := cat()
	r.EnchantValues = map[string][]search.EnchantValue{
		"main hand": {{ID: 1900, Gain: 30, PairedErr: 0.5}, {ID: 1897, Gain: 12, PairedErr: 0.5}},
		"off hand":  {{ID: 1897, Gain: 9, PairedErr: 0.5}, {ID: 1900, Gain: 14, PairedErr: 0.5}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.enchants[16], 2, "main hand enchants") eq(R.enchants[16][1][1], 1900, "main hand best")
eq(#R.enchants[17], 2, "off hand enchants")
eq(R.enchants[17][1][1], 1900, "off hand best") eq(R.enchants[17][1][2], 14, "off hand gain")
eq(R.enchants[17][2][1], 1897, "off hand 2") eq(R.enchants[17][2][2], 9, "off hand 2 gain")
`)
}

func TestOtherWeaponEnchantsAreTheirOwnField(t *testing.T) {
	r := cat()
	r.EnchantValues = map[string][]search.EnchantValue{"main hand": {{ID: 1, Gain: 2}}}
	r.OtherEnchants = []search.OtherEnchants{
		{Kind: search.Held, Main: 311, Off: 400, Values: []search.EnchantValue{{ID: 7659, Gain: 1.96}}},
		{Kind: search.TwoHand, Main: 20069, Values: []search.EnchantValue{{ID: 7662, Gain: 21.34}, {ID: 1900, Gain: 0.01, Tie: true}}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.enchants[16], 1, "enchants unchanged") eq(R.enchants[17], nil, "no off hand in enchants")
local two, held = R.otherEnchants.twohand, R.otherEnchants.offhand
eq(two.main, 20069, "two-hander") eq(two.off, nil, "no off hand") eq(#two.values, 2, "two-hand enchants")
eq(two.values[1][1], 7662, "id") eq(two.values[1][2], 21.3, "gain") eq(two.values[1][3], nil, "no tie")
eq(two.values[2][3], true, "tie")
eq(held.main, 311, "main") eq(held.off, 400, "off") eq(held.values[1][2], 2, "held gain")
`)
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `eq(R.otherEnchants, nil, "none raced")`)
}

func TestRefusesOtherEnchantsItCannotWrite(t *testing.T) {
	ok := []search.EnchantValue{{ID: 1, Gain: 1}}
	for name, o := range map[string]search.OtherEnchants{
		"no kind": {Main: 1, Values: ok}, "no weapon": {Kind: search.TwoHand, Values: ok}, "no values": {Kind: search.TwoHand, Main: 1},
		"no gain": {Kind: search.TwoHand, Main: 1, Values: []search.EnchantValue{{ID: 1, Gain: math.Inf(1)}}},
	} {
		r := cat()
		r.OtherEnchants = []search.OtherEnchants{o}
		if _, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}
