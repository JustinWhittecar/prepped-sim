package profile

import (
	"slices"
	"sync"

	"github.com/wowsims/forever/assets/database"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// Consumable is one row of Prepped's consumable plan for the spec (tools/sim_export.lua), in plan order.
type Consumable struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Family string `json:"family"` // Prepped's: flask, food, extra, weapon, buff, potion
}

// potionClasses: upstream's class for each potion (offensive, resource, defensive), from its item database.
var potionClasses = sync.OnceValue(func() map[int32][]proto.PotionClass {
	out := map[int32][]proto.PotionClass{}
	for _, c := range database.Load().Consumables {
		out[c.Id] = c.PotionClasses
	}
	return out
})

// Consumes: Prepped's plan (spec §4: its role, floor and Jujus rules decided what is in it) as upstream's
// ConsumesSpec, for a set wielding mainHand and offHand (0: none). Each row goes where its Prepped family and
// upstream's own data put it: a buff is an elixir or an extra by upstream's type; a weapon buff goes on each hand it
// takes, the first stone or oil that fits a hand on it, and the weapon imbues (poisons, firestones...) one to a hand
// in plan order, main hand first (upstream's default Rogue consumables: Instant Poison on the main hand, Deadly
// Poison on the off hand; prepped-sim#19); a potion goes by upstream's potion class; the first of each kind wins.
// Rows upstream doesn't have are returned, not dropped quietly.
func Consumes(picks []Consumable, mainHand, offHand int32) (*proto.ConsumesSpec, []Consumable) {
	spec := &proto.ConsumesSpec{}
	var skipped []Consumable
	hands := wielded(mainHand, offHand)
	for _, p := range picks {
		id := int32(p.ID)
		switch slot(p, hands) {
		case "":
			skipped = append(skipped, p)
		case "flask":
			first(&spec.FlaskId, id)
		case "food":
			first(&spec.FoodId, id)
		case "elixir":
			spec.ElixirIds = append(spec.ElixirIds, id)
		case "extra":
			spec.ExtraIds = append(spec.ExtraIds, id)
		case "weapon":
			c := core.GetConsumableByID(id)
			if c.Type == proto.ConsumableType_ConsumableTypeWeaponImbue {
				// One to a hand: the next hand it takes that has none yet.
				if takes(c, hands.mh, proto.ItemSlot_ItemSlotMainHand) && spec.MhWeaponImbueId == 0 {
					spec.MhWeaponImbueId = id
				} else if takes(c, hands.oh, proto.ItemSlot_ItemSlotOffHand) {
					first(&spec.OhWeaponImbueId, id)
				}
			} else {
				if takes(c, hands.mh, proto.ItemSlot_ItemSlotMainHand) {
					first(&spec.MhImbueId, id)
				}
				if takes(c, hands.oh, proto.ItemSlot_ItemSlotOffHand) {
					first(&spec.OhImbueId, id)
				}
			}
		case "conjured":
			first(&spec.ConjuredId, id)
		case "offensive potion":
			first(&spec.OffensivePotId, id)
		case "resource potion":
			first(&spec.ResourcePotId, id)
		case "defensive potion":
			first(&spec.DefensivePotId, id)
		}
	}
	return spec, skipped
}

// notTaken: slot's answer for a weapon buff neither hand takes: left out, not skipped.
const notTaken = "-"

// weapons: the set's main and off hand items, nil for none.
type weapons struct{ mh, oh *core.Item }

func wielded(mainHand, offHand int32) weapons {
	var w weapons
	if mainHand != 0 {
		w.mh = core.GetItemByID(mainHand)
	}
	if offHand != 0 {
		w.oh = core.GetItemByID(offHand)
	}
	return w
}

// takes: whether the consumable's imbue goes on the weapon in that hand (upstream's own rule).
func takes(c core.Consumable, weapon *core.Item, hand proto.ItemSlot) bool {
	return weapon != nil && c.TakesItem(hand, *weapon)
}

// slot: where Consumes puts p for a set wielding hands: a ConsumesSpec field's name ("flask", "defensive potion"...;
// "elixir" and "extra" are lists), "weapon" for a weapon buff a hand takes, notTaken, or "" for a row upstream
// doesn't have.
func slot(p Consumable, hands weapons) string {
	id := int32(p.ID)
	c := core.GetConsumableByID(id)
	if c.Id == 0 {
		return ""
	}
	switch p.Family {
	case "flask", "food", "extra":
		return p.Family
	case "buff":
		if c.Type == proto.ConsumableType_ConsumableTypeElixir {
			return "elixir"
		}
		return "extra"
	case "weapon":
		if !takes(c, hands.mh, proto.ItemSlot_ItemSlotMainHand) && !takes(c, hands.oh, proto.ItemSlot_ItemSlotOffHand) {
			return notTaken
		}
		return "weapon"
	case "potion":
		classes := potionClasses()[id]
		switch {
		case c.Type == proto.ConsumableType_ConsumableTypeConjured:
			return "conjured"
		case slices.Contains(classes, proto.PotionClass_PotionClassOffensive):
			return "offensive potion"
		case slices.Contains(classes, proto.PotionClass_PotionClassResource):
			return "resource potion"
		case slices.Contains(classes, proto.PotionClass_PotionClassDefensive):
			return "defensive potion"
		}
	}
	return ""
}

// Exclusive: the groups of picks (two or more each, IDs in plan order) of which a set wielding mainHand and offHand uses only
// one, the first: rows that fill the same single slot of the ConsumesSpec (two defensive potions, two foods...),
// and rows upstream keeps only the first of by its group key (elixirs of one kind). With potionsShare, every potion
// slot is one group (tank mode: the tank APLs drink an offensive potion only when no defensive potion is picked,
// and every potion shares one cooldown). Spec §5 step 7 values each member of a group against the group empty.
func Exclusive(picks []Consumable, mainHand, offHand int32, potionsShare bool) [][]int {
	hands := wielded(mainHand, offHand)
	var keys []string
	byKey := map[string][]int{}
	for _, p := range picks {
		key := slot(p, hands)
		switch key {
		case "", notTaken:
			continue
		case "weapon":
			// A stone or oil holds its first hand; two that fit the same hand first crowd each other out. Weapon
			// imbues go one to a hand: one group of them all, kept only below when there are more than hands.
			c := core.GetConsumableByID(int32(p.ID))
			switch {
			case c.Type == proto.ConsumableType_ConsumableTypeWeaponImbue:
				key = "weapon imbue"
			case takes(c, hands.mh, proto.ItemSlot_ItemSlotMainHand):
				key = "mh stone"
			default:
				key = "oh stone"
			}
		case "elixir", "extra":
			g := core.GetConsumableByID(int32(p.ID)).GroupKey
			if g == "" {
				continue
			}
			key = "group " + g
		case "offensive potion", "resource potion", "defensive potion":
			if potionsShare {
				key = "potion"
			}
		}
		if !slices.Contains(byKey[key], p.ID) {
			if byKey[key] == nil {
				keys = append(keys, key)
			}
			byKey[key] = append(byKey[key], p.ID)
		}
	}
	var out [][]int
	nHands := 0
	for _, w := range []*core.Item{hands.mh, hands.oh} {
		if w != nil {
			nHands++
		}
	}
	for _, k := range keys {
		if k == "weapon imbue" && len(byKey[k]) <= nHands {
			continue
		}
		if len(byKey[k]) > 1 {
			out = append(out, byKey[k])
		}
	}
	return out
}

func first(field *int32, id int32) {
	if *field == 0 {
		*field = id
	}
}
