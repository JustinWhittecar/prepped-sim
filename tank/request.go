package tank

import (
	"fmt"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	_ "github.com/wowsims/forever/sim/encounters" // registers upstream's preset encounters (core.PresetEncounters)
	googleProto "google.golang.org/protobuf/proto"
)

// The ranking encounter (spec §4, §6; owner 2026-12-19, "match upstream"): upstream's default tank encounter since
// 9576f59141 (v1.0.104), the one a fresh Protection Warrior, Protection Paladin or Feral Bear session loads.
// PresetPath names the preset (sim/encounters/umbrinoth_ai.go): the boss, its adds and its healing model. The rest is
// what upstream's UI adds when it applies it (ui/sim/raid/umbrinoth.ts, ui/features/settings/model/apply_build.ts):
// the fight length (the midpoint and half-range of the logged kill times, EV-0317), ENCOUNTER_DEFAULTS' execute
// proportions, and the boss's zone and its areas from the database (presetChanges). TestTankRequestIsUpstreamsUmbrinoth
// reads each off the upstream checkout.
const (
	PresetPath        = "Barrow Deeps/Umbrinoth"
	Duration          = 493
	DurationVariation = 22
	BarrowDeepsZone   = 16871 // The Barrow Deeps: Umbrinoth's zone (npc 259913)
)

// BarrowDeepsAreas: The Barrow Deeps' area types.
var BarrowDeepsAreas = []proto.AreaType{proto.AreaType_AreaTypeHaunted, proto.AreaType_AreaTypeCavernous}

// Profile: what a tank sim changes in the reference profile (spec §4, §6): the encounter (upstream's preset, the
// player tanking its boss), the healing model on the tank (TMI counts healing against damage), and the threat floor
// its TPS must reach to be ranked.
type Profile struct {
	Preset    string // upstream's preset encounter path
	Encounter *proto.Encounter
	Healing   *proto.HealingModel
	Floor     float64 // TPS; 0: no floor
}

// Umbrinoth: the ranking profile, upstream's Umbrinoth preset with its own healing model, at the threat floor floor.
func Umbrinoth(floor float64) (*Profile, error) {
	var preset *proto.PresetEncounter
	for _, e := range core.PresetEncounters {
		if e.Path == PresetPath {
			preset = e
		}
	}
	if preset == nil {
		return nil, fmt.Errorf("upstream has no %q preset encounter", PresetPath)
	}
	if preset.HealingModel == nil {
		return nil, fmt.Errorf("upstream's %q preset has no healing model", PresetPath)
	}
	enc := &proto.Encounter{
		Duration: Duration, DurationVariation: DurationVariation, ExecuteProportion_20: 0.2, ExecuteProportion_35: 0.35,
		ZoneId: BarrowDeepsZone, AreaTypes: append([]proto.AreaType(nil), BarrowDeepsAreas...),
	}
	for _, t := range preset.Targets {
		enc.Targets = append(enc.Targets, googleProto.Clone(t.Target).(*proto.Target))
	}
	return &Profile{Preset: PresetPath, Encounter: enc, Healing: googleProto.Clone(preset.HealingModel).(*proto.HealingModel),
		Floor: floor}, nil
}

// Boss: the encounter's boss (its first target).
func (p Profile) Boss() string {
	if p.Encounter == nil || len(p.Encounter.Targets) == 0 {
		return p.Preset
	}
	return p.Encounter.Targets[0].Name
}

// Apply turns a reference request (profile.Build) into the tank one: the profile's encounter in place of the
// reference's (its boss's zone, not Hyjal), the player tanking it in front of the boss, healed by the profile's
// healing model. The raid keeps its buffs, but loses the debuffs that cut the boss's damage or swing rate
// (Demoralizing Roar and Shout, Thunder Clap, Curse of Recklessness's attack power, Insect Swarm and Scorpid Sting's
// misses, Hex of Weakness, Demoralizing Screech, Vindication), as tank mode always has: the tank's own Demoralizing
// Roar or Shout and Thunder Clap come from its rotation. Upstream's tank defaults differ by spec here (Insect Swarm,
// Vindication, Curse of Recklessness on for some); see docs/SPEC.md §6 "Tanks".
func (p Profile) Apply(req *proto.RaidSimRequest) error {
	if p.Encounter == nil || len(p.Encounter.Targets) == 0 {
		return fmt.Errorf("tank profile has no encounter")
	}
	req.Encounter = googleProto.Clone(p.Encounter).(*proto.Encounter)
	req.Raid.Tanks = []*proto.UnitReference{{Type: proto.UnitReference_Player, Index: 0}}
	req.Raid.TargetDummies = 0
	if req.Raid.Debuffs != nil {
		d := req.Raid.Debuffs
		d.DemoralizingRoar, d.DemoralizingShout, d.ThunderClap, d.CurseOfRecklessness = false, false, false, false
		d.InsectSwarm, d.ScorpidSting, d.HexOfWeakness, d.DemoralizingScreech, d.Vindication = false, false, false, false, false
	}
	pl := req.Raid.Parties[0].Players[0]
	pl.InFrontOfTarget = true
	if p.Healing != nil {
		pl.HealingModel = googleProto.Clone(p.Healing).(*proto.HealingModel)
	}
	return nil
}
