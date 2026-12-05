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
		c := core.GetConsumableByID(id)
		if c.Id == 0 {
			skipped = append(skipped, p)
			continue
		}
		switch p.Family {
		case "flask":
			first(&spec.FlaskId, id)
		case "food":
			first(&spec.FoodId, id)
		case "extra":
			spec.ExtraIds = append(spec.ExtraIds, id)
		case "buff":
			if c.Type == proto.ConsumableType_ConsumableTypeElixir {
				spec.ElixirIds = append(spec.ElixirIds, id)
			} else {
				spec.ExtraIds = append(spec.ExtraIds, id)
			}
		case "weapon":
			if weapon == nil || !c.TakesItem(proto.ItemSlot_ItemSlotMainHand, *weapon) {
				continue
			}
			if c.Type == proto.ConsumableType_ConsumableTypeWeaponImbue {
				first(&spec.MhWeaponImbueId, id)
			} else {
				first(&spec.MhImbueId, id)
			}
		case "potion":
			classes := potionClasses()[id]
			switch {
			case c.Type == proto.ConsumableType_ConsumableTypeConjured:
				first(&spec.ConjuredId, id)
			case slices.Contains(classes, proto.PotionClass_PotionClassOffensive):
				first(&spec.OffensivePotId, id)
			case slices.Contains(classes, proto.PotionClass_PotionClassResource):
				first(&spec.ResourcePotId, id)
			case slices.Contains(classes, proto.PotionClass_PotionClassDefensive):
				first(&spec.DefensivePotId, id)
			default:
				skipped = append(skipped, p)
			}
		default:
			skipped = append(skipped, p)
		}
	}
	return spec, skipped
}

func first(field *int32, id int32) {
	if *field == 0 {
		*field = id
	}
}
