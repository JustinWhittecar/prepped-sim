// Package profile builds the reference profile's sim request (spec §4): the shared fight, raid and buffs every
// ranking is made against, with one gear set worn.
package profile

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// slots: search.Set positions -> upstream's equipment slots.
var slots = map[string]proto.ItemSlot{
	"head": proto.ItemSlot_ItemSlotHead, "neck": proto.ItemSlot_ItemSlotNeck, "shoulder": proto.ItemSlot_ItemSlotShoulder,
	"back": proto.ItemSlot_ItemSlotBack, "chest": proto.ItemSlot_ItemSlotChest, "wrist": proto.ItemSlot_ItemSlotWrist,
	"hands": proto.ItemSlot_ItemSlotHands, "waist": proto.ItemSlot_ItemSlotWaist, "legs": proto.ItemSlot_ItemSlotLegs,
	"feet": proto.ItemSlot_ItemSlotFeet, "finger 1": proto.ItemSlot_ItemSlotFinger1, "finger 2": proto.ItemSlot_ItemSlotFinger2,
	"trinket 1": proto.ItemSlot_ItemSlotTrinket1, "trinket 2": proto.ItemSlot_ItemSlotTrinket2,
	"main hand": proto.ItemSlot_ItemSlotMainHand, "off hand": proto.ItemSlot_ItemSlotOffHand, "ranged": proto.ItemSlot_ItemSlotRanged,
}

// Slot: upstream's equipment slot for a search.Set position.
func Slot(pos string) (proto.ItemSlot, bool) {
	s, ok := slots[pos]
	return s, ok
}

// Build: the request for player (the spec map's template: class, race, talents, rotation, consumables) wearing set
// with enchants on its items, at a fixed seed. Single target: one level-63 raid boss, 5 min ± 20%.
func Build(player *proto.Player, set search.Set, enchants search.Enchants, seed int64) (*proto.RaidSimRequest, error) {
	if player.GetRace() == proto.Race_RaceBloodElf {
		return nil, fmt.Errorf("Blood Elf can't be the reference race: Forever has no Blood Elves")
	}
	p := googleProto.Clone(player).(*proto.Player)
	p.Buffs = clone(core.FullIndividualBuffs)
	gear := &proto.EquipmentSpec{Items: make([]*proto.ItemSpec, len(slots))}
	for i := range gear.Items {
		gear.Items[i] = &proto.ItemSpec{}
	}
	for pos, id := range set {
		slot, ok := slots[pos]
		if !ok {
			return nil, fmt.Errorf("no equipment slot for %q", pos)
		}
		gear.Items[slot].Id = int32(id)
	}
	for pos, e := range enchants {
		if _, ok := set[pos]; !ok {
			return nil, fmt.Errorf("enchant %d on %q, which has no item", e, pos)
		}
		gear.Items[slots[pos]].Enchant = int32(e)
	}
	p.Equipment = gear
	return &proto.RaidSimRequest{
		Raid: &proto.Raid{
			Parties: []*proto.Party{{Players: []*proto.Player{p}, Buffs: partyBuffs()}},
			Buffs:   raidBuffs(),
			Debuffs: debuffs(),
		},
		Encounter: &proto.Encounter{
			Duration: 300, DurationVariation: 60, ExecuteProportion_20: 0.2, ExecuteProportion_35: 0.35,
			// Hyjal Summit and its areas, as upstream's site fights (ui/sim/raid/encounter.ts), so zone-gated bonuses
			// such as the Natural flasks' count (owner 2026-12-14).
			ZoneId:    16597,
			AreaTypes: []proto.AreaType{proto.AreaType_AreaTypeForestGrassland, proto.AreaType_AreaTypeMountainous},
			Targets:   []*proto.Target{core.FreshDefaultTargetConfig()},
		},
		SimOptions: &proto.SimOptions{RandomSeed: seed},
	}, nil
}

// The raid (spec §4): upstream's full 40-player buffs and debuffs, blessings and totems both (paladins and shamans
// are on both factions in Forever), less what the Forever raid logs show is rarely there (owner, 2026-12-10: 2 own
// and 105 public kills). Upstream has no world buff fields, so none can be set. Pre-raid: no Atiesh.
// Blood Pact was up in under 20% of kills.
func partyBuffs() *proto.PartyBuffs {
	b := clone(core.FullPartyBuffs)
	b.AtieshDruid, b.AtieshMage, b.AtieshPriest, b.AtieshWarlock = 0, 0, 0, 0
	b.BloodPact = false
	return b
}

// raidBuffs: Moonkin Aura was up in 20-40% of 20-player kills and neither of the maintainer's.
func raidBuffs() *proto.RaidBuffs {
	b := clone(core.FullRaidBuffs)
	b.MoonkinAura = false
	return b
}

// debuffs: the boss's armor comes from Sunder Armor and Faerie Fire only. Expose Armor was up in no kill and Curse of
// Recklessness in almost none.
func debuffs() *proto.Debuffs {
	d := clone(core.FullDebuffs)
	d.ExposeArmor, d.CurseOfRecklessness = false, false
	return d
}

func clone[T googleProto.Message](m T) T { return googleProto.Clone(m).(T) }
