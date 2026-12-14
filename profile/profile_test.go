package profile_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core/proto"
)

func cat() *proto.Player {
	return &proto.Player{Name: "Cat", Class: proto.Class_ClassDruid, Race: proto.Race_RaceTauren,
		Spec: &proto.Player_FeralCatDruid{FeralCatDruid: &proto.FeralCatDruid{}}}
}

func TestSingleTargetIsOneLevel63BossForFiveMinutesPlusOrMinus20Percent(t *testing.T) {
	req, err := profile.Build(cat(), search.Set{}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	enc := req.GetEncounter()
	if len(enc.GetTargets()) != 1 || enc.Targets[0].GetLevel() != 63 {
		t.Fatalf("targets = %v, want one level-63 boss", enc.GetTargets())
	}
	if enc.GetDuration() != 300 || enc.GetDurationVariation() != 60 {
		t.Fatalf("duration %v ± %v, want 300 ± 60", enc.GetDuration(), enc.GetDurationVariation())
	}
	if req.GetSimOptions().GetRandomSeed() != 7 {
		t.Fatalf("seed = %d, want 7 (every run uses a fixed seed)", req.GetSimOptions().GetRandomSeed())
	}
}

func TestTheSetIsWornInUpstreamsSlotOrder(t *testing.T) {
	set := search.Set{"head": 226792, "finger 2": 13098, "main hand": 18420, "trinket 1": 11815}
	req, err := profile.Build(cat(), set, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	items := req.GetRaid().GetParties()[0].GetPlayers()[0].GetEquipment().GetItems()
	want := map[proto.ItemSlot]int32{
		proto.ItemSlot_ItemSlotHead: 226792, proto.ItemSlot_ItemSlotFinger2: 13098,
		proto.ItemSlot_ItemSlotMainHand: 18420, proto.ItemSlot_ItemSlotTrinket1: 11815,
	}
	if len(items) != 17 {
		t.Fatalf("%d equipment slots, want 17", len(items))
	}
	for slot, it := range items {
		if it.GetId() != want[proto.ItemSlot(slot)] {
			t.Fatalf("slot %v = %d, want %d", proto.ItemSlot(slot), it.GetId(), want[proto.ItemSlot(slot)])
		}
	}
}

func TestBloodElfIsNeverTheReferenceRace(t *testing.T) {
	// Forever has no Blood Elves; upstream's Race enum still has one.
	elf := cat()
	elf.Race = proto.Race_RaceBloodElf
	if _, err := profile.Build(elf, search.Set{}, nil, 7); err == nil {
		t.Fatal("a Blood Elf reference race must be refused")
	}
}

func TestTheRaidHasBlessingsAndTotems(t *testing.T) {
	// Paladins and shamans are on both factions in Forever: one raid gets both.
	req, err := profile.Build(cat(), search.Set{}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	party := req.GetRaid().GetParties()[0]
	me := party.GetPlayers()[0].GetBuffs()
	raid := req.GetRaid().GetBuffs()
	if !me.GetGreaterBlessingOfKings() || me.GetGreaterBlessingOfMight() == 0 {
		t.Fatalf("individual buffs = %v, want Greater Blessings of Kings and Might", me)
	}
	if !raid.GetWindfuryTotem() || raid.GetStrengthOfEarthTotem() == 0 || raid.GetGraceOfAirTotem() == 0 {
		t.Fatalf("raid buffs = %v, want Windfury, Strength of Earth and Grace of Air totems", raid)
	}
}

func TestTheRaidMatchesTheForeverRaidLogs(t *testing.T) {
	// Owner, 2026-12-10, from the raid logs: no Moonkin Aura or Blood Pact; boss armor from Sunder and Faerie Fire only.
	req, err := profile.Build(cat(), search.Set{}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	raid := req.GetRaid()
	if raid.GetBuffs().GetMoonkinAura() || raid.GetParties()[0].GetBuffs().GetBloodPact() {
		t.Fatalf("raid buffs = %v, party = %v: want no Moonkin Aura or Blood Pact", raid.GetBuffs(), raid.GetParties()[0].GetBuffs())
	}
	d := raid.GetDebuffs()
	if !d.GetSunderArmor() || !d.GetFaerieFire() || d.GetExposeArmor() || d.GetCurseOfRecklessness() {
		t.Fatalf("debuffs = %v, want Sunder Armor and Faerie Fire, no Expose Armor or Curse of Recklessness", d)
	}
	if !raid.GetBuffs().GetTrueshotAura() || !d.GetCurseOfElements() {
		t.Fatalf("the rest of the full raid must stay: buffs %v, debuffs %v", raid.GetBuffs(), d)
	}
}

func TestNoRaidLootBuffsInThePreRaidProfile(t *testing.T) {
	// Atiesh is Naxxramas loot: no Pre-raid raid has one.
	req, err := profile.Build(cat(), search.Set{}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	pb := req.GetRaid().GetParties()[0].GetBuffs()
	if pb.GetAtieshDruid()+pb.GetAtieshMage()+pb.GetAtieshPriest()+pb.GetAtieshWarlock() != 0 {
		t.Fatalf("party buffs = %v, want no Atiesh", pb)
	}
}

func TestEnchantsAreWornOnTheirItems(t *testing.T) {
	// Crusader (effect 1900) on the main hand, +3 Agility (849) on the back; the head has none.
	set := search.Set{"head": 226792, "back": 13340, "main hand": 18420}
	req, err := profile.Build(cat(), set, search.Enchants{"main hand": 1900, "back": 849}, 7)
	if err != nil {
		t.Fatal(err)
	}
	items := req.GetRaid().GetParties()[0].GetPlayers()[0].GetEquipment().GetItems()
	if items[proto.ItemSlot_ItemSlotMainHand].GetEnchant() != 1900 || items[proto.ItemSlot_ItemSlotBack].GetEnchant() != 849 ||
		items[proto.ItemSlot_ItemSlotHead].GetEnchant() != 0 {
		t.Fatalf("enchants: main hand %d, back %d, head %d; want 1900, 849, 0", items[proto.ItemSlot_ItemSlotMainHand].GetEnchant(),
			items[proto.ItemSlot_ItemSlotBack].GetEnchant(), items[proto.ItemSlot_ItemSlotHead].GetEnchant())
	}
}

func TestAnEnchantWithoutAnItemIsRefused(t *testing.T) {
	// An enchant on an empty position would be dropped silently by upstream: refuse it.
	if _, err := profile.Build(cat(), search.Set{"head": 226792}, search.Enchants{"back": 849}, 7); err == nil {
		t.Fatal("an enchant on an empty back must be refused")
	}
}

// Upstream's site fights in Hyjal Summit (ui/sim/raid/encounter.ts), so zone-gated bonuses such as the Natural
// flasks' +2% count (owner 2026-12-14).
func TestTheFightIsInHyjalSummitLikeUpstreamsSite(t *testing.T) {
	req, err := profile.Build(cat(), search.Set{}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	enc := req.GetEncounter()
	if enc.GetZoneId() != 16597 {
		t.Fatalf("zone = %d, want 16597 (Hyjal Summit)", enc.GetZoneId())
	}
	want := []proto.AreaType{proto.AreaType_AreaTypeForestGrassland, proto.AreaType_AreaTypeMountainous}
	if got := enc.GetAreaTypes(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("area types = %v, want %v", got, want)
	}
}
