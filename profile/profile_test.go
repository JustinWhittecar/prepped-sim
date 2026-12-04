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
	req, err := profile.Build(cat(), search.Set{}, 7)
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
	req, err := profile.Build(cat(), set, 7)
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
