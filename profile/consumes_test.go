//go:build with_db

package profile_test

import (
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
)

// Prepped's feral cat plan with default settings (2026-12-04), in plan order: family by Prepped, IDs by item.
var catPlan = []profile.Consumable{
	{ID: 250072, Name: "Swiftstrike Steak", Family: "food"},
	{ID: 12217, Name: "Dragonbreath Chili", Family: "extra"},
	{ID: 12404, Name: "Dense Sharpening Stone", Family: "weapon"},
	{ID: 12643, Name: "Dense Weightstone", Family: "weapon"},
	{ID: 250351, Name: "Elixir of the Grizzly", Family: "buff"},
	{ID: 250328, Name: "Elixir of Cunning", Family: "buff"},
	{ID: 12820, Name: "Winterfall Firewater", Family: "buff"},
	{ID: 3826, Name: "Troll's Blood Elixir", Family: "buff"},
	{ID: 13446, Name: "Major Healing Potion", Family: "potion"},
	{ID: 13444, Name: "Major Mana Potion", Family: "potion"},
	{ID: 5634, Name: "Free Action Potion", Family: "potion"},
	{ID: 250943, Name: "Major Frenzy Potion", Family: "potion"},
	{ID: 12662, Name: "Demonic Rune", Family: "potion"},
}

func TestPreppedsPlanFillsUpstreamsConsumableSlots(t *testing.T) {
	// 19323 The Unstoppable Force, a two-handed mace: the weightstone takes it (mask 9264), the sharpening stone doesn't.
	spec, skipped := profile.Consumes(catPlan, 19323, 0)

	if spec.GetFoodId() != 250072 || !slices.Equal(spec.GetExtraIds(), []int32{12217}) {
		t.Errorf("food %d, extras %v; want steak 250072 and chili 12217 as an extra", spec.GetFoodId(), spec.GetExtraIds())
	}
	if !slices.Equal(spec.GetElixirIds(), []int32{250351, 250328, 12820, 3826}) {
		t.Errorf("elixirs %v, want Grizzly, Cunning, Firewater, Troll's Blood", spec.GetElixirIds())
	}
	if spec.GetMhImbueId() != 12643 {
		t.Errorf("main hand imbue %d, want Dense Weightstone 12643 on a mace", spec.GetMhImbueId())
	}
	// Upstream's potion classes: Frenzy offensive, Mana resource, Healing defensive; runes are conjured.
	if spec.GetOffensivePotId() != 250943 || spec.GetResourcePotId() != 13444 || spec.GetDefensivePotId() != 13446 || spec.GetConjuredId() != 12662 {
		t.Errorf("potions: offensive %d resource %d defensive %d conjured %d; want 250943 13444 13446 12662",
			spec.GetOffensivePotId(), spec.GetResourcePotId(), spec.GetDefensivePotId(), spec.GetConjuredId())
	}
	if len(skipped) != 1 || skipped[0].ID != 5634 {
		t.Errorf("skipped %v, want only Free Action Potion 5634 (not in upstream)", skipped)
	}
}

func TestTheStoneFollowsTheMainHand(t *testing.T) {
	// 19106 Ice Barbed Spear, a polearm: the sharpening stone takes it (mask 33219).
	spec, _ := profile.Consumes(catPlan, 19106, 0)
	if spec.GetMhImbueId() != 12404 {
		t.Fatalf("main hand imbue %d, want Dense Sharpening Stone 12404 on a polearm", spec.GetMhImbueId())
	}
}

// Prepped's Feral bear plan's potions (2026-12-07), in plan order.
var bearPotions = []profile.Consumable{
	{ID: 13446, Name: "Major Healing Potion", Family: "potion"},
	{ID: 5634, Name: "Free Action Potion", Family: "potion"},
	{ID: 13442, Name: "Mighty Rage Potion", Family: "potion"},
	{ID: 13455, Name: "Greater Stoneshield Potion", Family: "potion"},
}

// Two defensive potions fill one slot, so only the first is drunk: they're one exclusive group (spec §5 step 7).
// Mighty Rage (offensive) has its own slot, unless potions share (tank mode). Free Action isn't upstream's.
func TestPotionsSharingASlotAreExclusive(t *testing.T) {
	got := profile.Exclusive(bearPotions, 0, 0, false)
	if len(got) != 1 || !slices.Equal(got[0], []int{13446, 13455}) {
		t.Errorf("exclusive %v, want [[13446 13455]] (the defensive potions)", got)
	}
	got = profile.Exclusive(bearPotions, 0, 0, true)
	if len(got) != 1 || !slices.Equal(got[0], []int{13446, 13442, 13455}) {
		t.Errorf("exclusive, potions sharing, %v, want [[13446 13442 13455]]", got)
	}
}

// Cat's plan has one consumable per slot, and its elixirs are of different kinds: nothing exclusive, so its values
// are raced as before. On a mace only the weightstone takes the main hand.
func TestCatsPlanHasNoExclusiveGroups(t *testing.T) {
	for _, mh := range []int32{19323, 19106} {
		if got := profile.Exclusive(catPlan, mh, 0, false); len(got) != 0 {
			t.Errorf("main hand %d: exclusive %v, want none", mh, got)
		}
	}
}

// A Rogue plan as the run sees it: Prepped's two stones, then the spec map's poisons (upstream's default Rogue
// consumables: Instant Poison VI on the main hand, Deadly Poison IV on the off hand).
var roguePlan = []profile.Consumable{
	{ID: 12404, Name: "Dense Sharpening Stone", Family: "weapon"},
	{ID: 12643, Name: "Dense Weightstone", Family: "weapon"},
	{ID: 8928, Name: "Instant Poison VI", Family: "weapon"},
	{ID: 8985, Name: "Deadly Poison IV", Family: "weapon"},
}

// prepped-sim#19: the off hand had no stone and no poison. Each hand takes the first stone that fits it, and the
// poisons go one to a hand in plan order, as upstream's default Rogue consumables put them.
func TestBothHandsGetAStoneAndAPoison(t *testing.T) {
	// 12590 Felstriker and 18392 Distracting Dagger (upstream's muti gear set): the sharpening stone fits both.
	spec, _ := profile.Consumes(roguePlan, 12590, 18392)
	if spec.GetMhImbueId() != 12404 || spec.GetOhImbueId() != 12404 {
		t.Errorf("stones: main hand %d, off hand %d; want Dense Sharpening Stone 12404 on both daggers",
			spec.GetMhImbueId(), spec.GetOhImbueId())
	}
	if spec.GetMhWeaponImbueId() != 8928 || spec.GetOhWeaponImbueId() != 8985 {
		t.Errorf("poisons: main hand %d, off hand %d; want Instant Poison VI 8928, Deadly Poison IV 8985",
			spec.GetMhWeaponImbueId(), spec.GetOhWeaponImbueId())
	}
	// 22384 Persuader, a mace, in both hands: the weightstone on each.
	spec, _ = profile.Consumes(roguePlan, 22384, 22384)
	if spec.GetMhImbueId() != 12643 || spec.GetOhImbueId() != 12643 {
		t.Errorf("stones on maces: %d, %d; want Dense Weightstone 12643 on both", spec.GetMhImbueId(), spec.GetOhImbueId())
	}
}

// With both hands filled, the two poisons are both used: neither is exclusive of the other.
func TestTwoPoisonsOnTwoHandsAreNotExclusive(t *testing.T) {
	if got := profile.Exclusive(roguePlan, 12590, 18392, false); len(got) != 0 {
		t.Errorf("exclusive %v, want none", got)
	}
}
