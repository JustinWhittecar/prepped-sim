package engine_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/assets/database"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/simsignals"
)

// Tier 1 (prepped#201): ItemSets 2098-2115, every class's. Each set has 4 crafted pieces (ilvl 60) and 6 raid pieces
// (ilvl 65, raised to 68-72 for most by hotfix push 114977 on 2026-12-14, in v1.0.57); wowsims/forever v1.0.37's
// database had 6 of the 10, v1.0.52's has all 180.
const tier1First, tier1Last, tier1PerSet = 2098, 2115, 10

// tier1Slots: Prepped's slot name for each armor slot a tier 1 piece goes in.
var tier1Slots = map[proto.ItemType]string{
	proto.ItemType_ItemTypeHead: "head", proto.ItemType_ItemTypeShoulder: "shoulder",
	proto.ItemType_ItemTypeChest: "chest", proto.ItemType_ItemTypeWrist: "wrist", proto.ItemType_ItemTypeHands: "hands",
	proto.ItemType_ItemTypeWaist: "waist", proto.ItemType_ItemTypeLegs: "legs", proto.ItemType_ItemTypeFeet: "feet",
	proto.ItemType_ItemTypeBack: "back",
}

// tier1Specs: the mapped specs (DPS and tank) of each class, every one a player that might rank its class's set.
var tier1Specs = map[proto.Class][]string{
	proto.Class_ClassDruid:   {"Druid FERAL_CAT", "Druid BALANCE", "Druid FERAL_BEAR"},
	proto.Class_ClassHunter:  {"Hunter BEAST_MASTERY", "Hunter MARKSMANSHIP", "Hunter SURVIVAL", "Hunter SURVIVAL_MELEE"},
	proto.Class_ClassMage:    {"Mage ARCANE", "Mage FIRE", "Mage FROST"},
	proto.Class_ClassPaladin: {"Paladin RETRIBUTION", "Paladin PROTECTION"},
	proto.Class_ClassPriest:  {"Priest SHADOW"},
	proto.Class_ClassRogue:   {"Rogue ASSASSINATION", "Rogue COMBAT", "Rogue SUBTLETY"},
	proto.Class_ClassShaman:  {"Shaman ELEMENTAL", "Shaman ENHANCEMENT"},
	proto.Class_ClassWarlock: {"Warlock AFFLICTION", "Warlock DEMONOLOGY", "Warlock DESTRUCTION"},
	proto.Class_ClassWarrior: {"Warrior ARMS", "Warrior FURY", "Warrior PROTECTION"},
}

func tier1Player(t *testing.T, key string) *proto.Player {
	t.Helper()
	if slices.Contains(tank.Specs(), key) {
		p, _, err := tank.Player(key, upstreamDir())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p, err := profile.SpecPlayer(key, upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// tier1Sets: the pinned database's tier 1 pieces by set ID.
func tier1Sets() map[int32][]*proto.UIItem {
	sets := map[int32][]*proto.UIItem{}
	for _, it := range database.Load().Items {
		if it.SetId >= tier1First && it.SetId <= tier1Last {
			sets[it.SetId] = append(sets[it.SetId], it)
		}
	}
	return sets
}

// The pinned engine holds every tier 1 piece, and every set has a bonus table the engine applies.
func TestTierOnePiecesAreInTheEngine(t *testing.T) {
	sets := tier1Sets()
	total := 0
	for id := int32(tier1First); id <= tier1Last; id++ {
		items := sets[id]
		total += len(items)
		crafted, raid := 0, 0
		for _, it := range items {
			if core.GetItemByID(it.Id) == nil {
				t.Errorf("set %d: item %d %s is in db.json but not in the engine's items", id, it.Id, it.Name)
			}
			if _, ok := tier1Slots[it.Type]; !ok {
				t.Errorf("set %d: item %d %s has slot type %v", id, it.Id, it.Name, it.Type)
			}
			switch l := ilvl(it); {
			case l == 60:
				crafted++
			case l >= 65 && l <= 72:
				raid++
			}
		}
		if len(items) != tier1PerSet || crafted != 4 || raid != 6 {
			t.Errorf("set %d: %d pieces (%d ilvl 60, %d ilvl 65-72), want 10 (4 and 6)", id, len(items), crafted, raid)
		}
		if tier1ItemSet(id, items) == nil {
			t.Errorf("set %d: no item set in the engine", id)
		}
	}
	if total != (tier1Last-tier1First+1)*tier1PerSet {
		t.Errorf("%d tier 1 pieces, want %d", total, (tier1Last-tier1First+1)*tier1PerSet)
	}
}

// tier1ItemSet: the engine's set for the pieces, found as the engine finds it (by ID, then by name).
func tier1ItemSet(id int32, items []*proto.UIItem) *core.ItemSet {
	for _, s := range core.ItemSets() {
		if s.ID == id {
			return s
		}
	}
	for _, s := range core.ItemSets() {
		if len(items) > 0 && (s.Name == items[0].SetName || s.AlternativeName == items[0].SetName) {
			return s
		}
	}
	return nil
}

// pieces: n of the set's pieces, one to a slot, the raid ones (ilvl 65-72) first (raidFirst) or the ilvl 60 ones first.
func pieces(items []*proto.UIItem, n int, raidFirst bool) search.Set {
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b *proto.UIItem) int {
		if raidFirst {
			return int(ilvl(b) - ilvl(a))
		}
		return int(ilvl(a) - ilvl(b))
	})
	set := search.Set{}
	for _, it := range sorted {
		if len(set) == n {
			break
		}
		if slot := tier1Slots[it.Type]; set[slot] == 0 {
			set[slot] = int(it.Id)
		}
	}
	return set
}

// Every tier 1 set's bonuses go up on every mapped spec of its class at their piece counts, from the raid pieces and
// from the crafted ones, and not one piece short.
func TestTierOneSetBonusesAreActive(t *testing.T) {
	sets := tier1Sets()
	for id := int32(tier1First); id <= tier1Last; id++ {
		items := sets[id]
		set := tier1ItemSet(id, items)
		if set == nil || len(items) == 0 || len(items[0].ClassAllowlist) != 1 {
			t.Errorf("set %d: no engine set, pieces or single class", id)
			continue
		}
		class := items[0].ClassAllowlist[0]
		counts := make([]int32, 0, len(set.Bonuses))
		for n := range set.Bonuses {
			counts = append(counts, n)
		}
		slices.Sort(counts)
		for _, key := range tier1Specs[class] {
			player := tier1Player(t, key)
			for _, n := range counts {
				for _, raidFirst := range []bool{true, false} {
					worn := pieces(items, int(n), raidFirst)
					if len(worn) < int(n) {
						continue // the crafted pieces alone don't reach n
					}
					label := fmt.Sprintf("%s %dP", set.Name, n)
					if !tier1AuraActive(t, player, worn, label) {
						t.Errorf("%s, %s: %d pieces %v, %q is not active", key, set.Name, n, worn, label)
					}
					short := search.Set{}
					for slot, it := range worn {
						if len(short) < int(n)-1 {
							short[slot] = it
						}
					}
					if tier1AuraActive(t, player, short, label) {
						t.Errorf("%s, %s: %q is active on %d pieces", key, set.Name, label, n-1)
					}
				}
			}
		}
		t.Logf("set %d %-28s %-14s bonuses %v on %v", id, set.Name, class, counts, tier1Specs[class])
	}
}

func tier1AuraActive(t *testing.T, player *proto.Player, worn search.Set, label string) bool {
	t.Helper()
	req, err := profile.Build(player, worn, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	sim := core.NewSim(req, simsignals.CreateSignals())
	sim.Reset()
	aura := sim.Raid.Parties[0].Players[0].GetCharacter().GetAura(label)
	return aura != nil && aura.IsActive()
}

// ilvl: the piece's base item level (db.json keeps it in the base scaling option).
func ilvl(it *proto.UIItem) int32 { return it.ScalingOptions[0].GetIlvl() }
