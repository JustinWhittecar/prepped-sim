package profile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
	googleProto "google.golang.org/protobuf/proto"
)

// upstream: the pinned checkout, where go.mod's replace points (upstreamDir).
var upstream = upstreamDir()

// upstreamDir: the upstream checkout the tests read upstream's files from: $PREPPED_SIM_UPSTREAM, or ../src/forever
// beside the repo, where CI checks out the pinned tag (go.mod's replace). Set it when the build's upstream (go.work's
// replace) is another checkout, so the files match the engine.
func upstreamDir() string {
	if d := os.Getenv("PREPPED_SIM_UPSTREAM"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "src", "forever")
}

// The cat row must give the player the reference cat: Night Elf (upstream's preset since v1.0.186), upstream's Cat talents, the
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
		Name: "Cat", Class: proto.Class_ClassDruid, Race: proto.Race_RaceNightElf,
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

// dpsSpecs: every Prepped DPS spec the spec map holds.
var dpsSpecs = []string{
	"Druid BALANCE", "Druid FERAL_CAT",
	"Hunter BEAST_MASTERY", "Hunter MARKSMANSHIP", "Hunter SURVIVAL", "Hunter SURVIVAL_MELEE",
	"Mage ARCANE", "Mage FIRE", "Mage FROST", "Paladin RETRIBUTION", "Priest SHADOW",
	"Rogue ASSASSINATION", "Rogue COMBAT", "Rogue SUBTLETY", "Shaman ELEMENTAL", "Shaman ENHANCEMENT",
	"Warlock AFFLICTION", "Warlock DEMONOLOGY", "Warlock DESTRUCTION", "Warrior ARMS", "Warrior FURY",
}

// Milestone 2: every Prepped DPS spec (SPEC §6, §11) is mapped, with a race, except Priest SMITE, which upstream has
// no build or APL for. Each player reads: its class matches its spec, it has upstream's talents and a rotation with a
// priority list, and the spec's options come through from the setup it names.
func TestEveryDPSSpecIsMapped(t *testing.T) {
	for _, key := range dpsSpecs {
		p, err := profile.SpecPlayer(key, upstream)
		if err != nil {
			t.Errorf("%s: %v", key, err)
			continue
		}
		if p.GetSpec() == nil {
			t.Errorf("%s: no spec", key)
		}
		if len(p.GetRotation().GetPriorityList()) == 0 {
			t.Errorf("%s: rotation has no priority list", key)
		}
		if p.GetTalentsString() == "" || p.GetReactionTimeMs() == 0 {
			t.Errorf("%s: talents %q, reaction %d ms", key, p.GetTalentsString(), p.GetReactionTimeMs())
		}
		if p.GetEquipment() != nil || p.GetProfession1() != proto.Profession_ProfessionUnknown || p.GetEnableItemSwap() {
			t.Errorf("%s: carries the setup's gear, professions or item swap", key)
		}
	}
	if _, err := profile.SpecPlayer("Priest SMITE", upstream); err == nil {
		t.Error("Priest SMITE mapped, but upstream has no Smite build")
	}
}

// The spec options a run depends on come from upstream's setups: a hunter's pet and ammo, a warlock's demon and
// armor, a mage's armor, a shadow priest's Inner Fire, a fury warrior's stance.
func TestSpecOptionsComeFromUpstreamsSetups(t *testing.T) {
	get := func(key string) *proto.Player {
		p, err := profile.SpecPlayer(key, upstream)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		return p
	}
	h := get("Hunter BEAST_MASTERY").GetHunter().GetOptions().GetClassOptions()
	if h.GetPetType() == proto.HunterOptions_PetNone || h.GetAmmo() == 0 {
		t.Errorf("BM hunter: pet %v, ammo %d", h.GetPetType(), h.GetAmmo())
	}
	if w := get("Warlock DESTRUCTION").GetWarlock().GetOptions().GetClassOptions(); w.GetSummon() == proto.WarlockOptions_NoSummon || w.GetArmor() == proto.WarlockOptions_NoArmor {
		t.Errorf("destruction warlock: summon %v, armor %v", w.GetSummon(), w.GetArmor())
	}
	if m := get("Mage FIRE").GetMage().GetOptions().GetClassOptions(); m.GetDefaultMageArmor() == proto.MageArmor_MageArmorNone {
		t.Error("fire mage: no armor")
	}
	if pr := get("Priest SHADOW").GetDpsPriest().GetOptions().GetClassOptions(); pr.GetArmor() != proto.PriestOptions_InnerFire {
		t.Errorf("shadow priest: armor %v", pr.GetArmor())
	}
	if w := get("Warrior FURY").GetDpsWarrior().GetOptions().GetClassOptions(); w.GetDefaultStance() != proto.WarriorStance_WarriorStanceBerserker {
		t.Errorf("fury warrior: stance %v", w.GetDefaultStance())
	}
}
