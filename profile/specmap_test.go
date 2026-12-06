package profile_test

import (
	"encoding/json"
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
// adaptive APL, reactions drawn between 150 and 350 ms (upstream's OtherDefaults from v1.0.30), bleeds assumed.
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
		TalentsString: "050021-53200032123012125001-055", Rotation: f.Rotation(), ReactionTimeMs: 150,
		ReactionTimeMaxMs: 350,
		Consumables:       &proto.ConsumesSpec{},
		Spec:              &proto.Player_FeralCatDruid{FeralCatDruid: &proto.FeralCatDruid{Options: &proto.FeralCatDruid_Options{AssumeBleedActive: true}}},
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

// A run fingerprints the spec map row it used: the row's own JSON, as pinned.
func TestSpecRowIsTheRowsPinnedJSON(t *testing.T) {
	b, err := profile.SpecRow("Druid FERAL_CAT")
	if err != nil {
		t.Fatal(err)
	}
	var row struct{ Prepped, APL string }
	if err := json.Unmarshal(b, &row); err != nil || row.Prepped != "Druid FERAL_CAT" || row.APL != "ui/specs/druid/feralcat/apls/adaptive.apl.siml" {
		t.Fatalf("row = %s (%v), want the cat row with its adaptive APL", b, err)
	}
	if _, err := profile.SpecRow("Druid FERAL_KITTEN"); err == nil {
		t.Fatal("no error for a spec the map doesn't hold")
	}
}
