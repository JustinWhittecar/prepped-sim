package profile_test

import (
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
	googleProto "google.golang.org/protobuf/proto"
)

// upstream: the pinned checkout, where go.mod's replace points.
var upstream = filepath.Join("..", "..", "src", "forever")

// The cat row must give the player the command hard-coded before the spec map: Tauren, upstream's Cat talents, the
// adaptive APL, 250 ms reaction time, bleeds assumed.
func TestCatSpecMapRowIsTheReferenceCat(t *testing.T) {
	got, err := profile.SpecPlayer("Druid FERAL_CAT", upstream)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetTalentsString() != "050021-53200032123012125001-055" {
		t.Fatalf("talents = %q, want upstream's Cat preset 050021-53200032123012125001-055", got.GetTalentsString())
	}
	f, err := siml.ReadFile(filepath.Join(upstream, "ui/specs/druid/feralcat/apls/adaptive.apl.siml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rotation().GetPriorityList()) == 0 {
		t.Fatal("the adaptive APL read with no priority list")
	}
	want := &proto.Player{
		Name: "Cat", Class: proto.Class_ClassDruid, Race: proto.Race_RaceTauren,
		TalentsString: "050021-53200032123012125001-055", Rotation: f.Rotation(), ReactionTimeMs: 250,
		Consumables: &proto.ConsumesSpec{},
		Spec:        &proto.Player_FeralCatDruid{FeralCatDruid: &proto.FeralCatDruid{Options: &proto.FeralCatDruid_Options{AssumeBleedActive: true}}},
	}
	if !googleProto.Equal(got, want) {
		t.Fatalf("cat row player:\n%v\nwant:\n%v", got, want)
	}
}

// A Prepped spec the map doesn't hold is an error, not a default player.
func TestUnknownSpecIsAnError(t *testing.T) {
	if _, err := profile.SpecPlayer("Druid FERAL_KITTEN", upstream); err == nil {
		t.Fatal("no error for a spec the map doesn't hold")
	}
}
