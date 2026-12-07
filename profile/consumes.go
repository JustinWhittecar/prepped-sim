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
// ConsumesSpec, for a set wielding mainHand. Each row goes where its Prepped family and upstream's own data put it:
// a buff is an elixir or an extra by upstream's type, a weapon buff is the first that takes the main hand (upstream's
// own rule), a potion goes by upstream's potion class, the first of each kind wins. Rows upstream doesn't have are
// returned, not dropped quietly.
func Consumes(picks []Consumable, mainHand int32) (*proto.ConsumesSpec, []Consumable) {
	spec := &proto.ConsumesSpec{}
	var skipped []Consumable
	weapon := core.GetItemByID(mainHand)
	for _, p := range picks {
		id := int32(p.ID)
		switch slot(p, weapon) {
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
		case "mh weapon imbue":
			first(&spec.MhWeaponImbueId, id)
		case "mh imbue":
			first(&spec.MhImbueId, id)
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

// notTaken: slot's answer for a weapon buff the main hand doesn't take: left out, not skipped.
const notTaken = "-"

// slot: where Consumes puts p for a set wielding weapon: a ConsumesSpec field's name ("flask", "mh imbue",
// "defensive potion"...; "elixir" and "extra" are lists), notTaken, or "" for a row upstream doesn't have.
func slot(p Consumable, weapon *core.Item) string {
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
		if weapon == nil || !c.TakesItem(proto.ItemSlot_ItemSlotMainHand, *weapon) {
			return notTaken
		}
		if c.Type == proto.ConsumableType_ConsumableTypeWeaponImbue {
			return "mh weapon imbue"
		}
		return "mh imbue"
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

// Exclusive: the groups of picks (two or more each, IDs in plan order) of which a set wielding mainHand uses only
// one, the first: rows that fill the same single slot of the ConsumesSpec (two defensive potions, two foods...),
// and rows upstream keeps only the first of by its group key (elixirs of one kind). With potionsShare, every potion
// slot is one group (tank mode: the tank APLs drink an offensive potion only when no defensive potion is picked,
// and every potion shares one cooldown). Spec §5 step 7 values each member of a group against the group empty.
func Exclusive(picks []Consumable, mainHand int32, potionsShare bool) [][]int {
	weapon := core.GetItemByID(mainHand)
	var keys []string
	byKey := map[string][]int{}
	for _, p := range picks {
		key := slot(p, weapon)
		switch key {
		case "", notTaken:
			continue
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
	for _, k := range keys {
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
