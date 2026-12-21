package ep

import "sort"

// Spec: where a spec's EP comes from in the upstream checkout.
type Spec struct {
	// Source: the upstream spec directory (ui/specs/<Source>/spec.ts) whose epStats, epPseudoStats and
	// epReferenceStat are weighed.
	Source string
	// Gear: the reference gear, a file under the upstream checkout: a .gear.siml or .gear.json set, or a full setup
	// (.siml or .build.json) whose player's equipment is taken. Upstream's own preset gear for the build the spec map
	// takes (profile/specmap.json's source and settings; tank/specs.json for tanks), else its spec.ts default.
	Gear string
	// Tank: rank by TMI, as the tank runs do (spec §6 "Tanks"): the EP is the TMI weights over
	// Stamina's (Reference). Otherwise DPS over the spec.ts reference stat.
	Tank bool
	// Preset: upstream's own EP preset for the drift check (Drift), "<file under ui/specs>:<export name>"; empty:
	// none (no preset, or one measured in another unit, such as Bear's DPS + TMI + EHP score).
	Preset string
}

// bySpec: every spec prepped-sim runs that gets EP, by its spec map key. The healers are in Skipped.
var bySpec = map[string]Spec{
	"Druid FERAL_CAT": {Source: "druid/feralcat", Gear: "ui/specs/druid/feralcat/gear_sets/cat.gear.siml",
		Preset: "druid/feral_ep.ts:CatEp"},
	// Bear's preset (feral_ep.ts BearEp) adds DPS, TMI and EHP in one score: not comparable with TMI EP.
	"Druid FERAL_BEAR": {Source: "druid/feralbear", Gear: "ui/specs/druid/feralbear/gear_sets/bear.gear.siml", Tank: true},
	"Druid BALANCE": {Source: "druid/balance", Gear: "ui/specs/druid/balance/defaults.siml",
		Preset: "druid/balance/presets.ts:DefaultEpWeights"},
	// Hunters: each build's setup carries its gear (builds/*.siml use ../gear_sets/...); the turret builds' preset
	// EP is Turret's, the melee build's Melee's.
	"Hunter BEAST_MASTERY": {Source: "hunter/dps", Gear: "ui/specs/hunter/dps/builds/bm.siml",
		Preset: "hunter/dps/presets.ts:TurretEpWeights"},
	"Hunter MARKSMANSHIP": {Source: "hunter/dps", Gear: "ui/specs/hunter/dps/builds/mm.siml",
		Preset: "hunter/dps/presets.ts:TurretEpWeights"},
	"Hunter SURVIVAL": {Source: "hunter/dps", Gear: "ui/specs/hunter/dps/builds/sv.siml",
		Preset: "hunter/dps/presets.ts:TurretEpWeights"},
	"Hunter SURVIVAL_MELEE": {Source: "hunter/dps", Gear: "ui/specs/hunter/dps/builds/sv_melee.siml",
		Preset: "hunter/dps/presets.ts:MeleeEpWeights"},
	// Mage: the builds the spec map takes (ArcaneBuild, FireBuild, FrostIncinBuild) wear the Raid sets. No EP preset.
	"Mage ARCANE": {Source: "mage/dps", Gear: "ui/specs/mage/dps/gear_sets/raidArcane.gear.json"},
	"Mage FIRE":   {Source: "mage/dps", Gear: "ui/specs/mage/dps/gear_sets/raidFire.gear.json"},
	"Mage FROST":  {Source: "mage/dps", Gear: "ui/specs/mage/dps/gear_sets/raidFrost.gear.json"},
	"Paladin RETRIBUTION": {Source: "paladin/retribution", Gear: "ui/specs/paladin/retribution/builds/unsealed_wrath.siml",
		Preset: "paladin/retribution/presets.ts:UnsealedWrathEpWeights"},
	// No EP preset (spec.ts epWeights is empty).
	"Paladin PROTECTION": {Source: "paladin/protection", Gear: "ui/specs/paladin/protection/defaults.siml", Tank: true},
	"Priest SHADOW": {Source: "priest/dps", Gear: "ui/specs/priest/dps/defaults.siml",
		Preset: "priest/dps/presets.ts:ShadowEpWeights"},
	// Rogue: the Pre-raid build each talent set belongs to (presets.ts PRESET_BUILD_*): Asn Muti, Combat SS, Subtlety
	// Death Mark.
	"Rogue ASSASSINATION": {Source: "rogue/dps", Gear: "ui/specs/rogue/dps/gear_sets/muti/muti_preraid.gear.json",
		Preset: "rogue/dps/presets.ts:EP_PRESET_ASSASSINATION"},
	"Rogue COMBAT": {Source: "rogue/dps", Gear: "ui/specs/rogue/dps/gear_sets/sinister/sinister_preraid.gear.json",
		Preset: "rogue/dps/presets.ts:EP_PRESET_COMBAT_SINISTER"},
	"Rogue SUBTLETY": {Source: "rogue/dps", Gear: "ui/specs/rogue/dps/gear_sets/hemo/hemo_preraid.gear.json",
		Preset: "rogue/dps/presets.ts:EP_PRESET_SUBTLETY"},
	"Shaman ELEMENTAL": {Source: "shaman/elemental", Gear: "ui/specs/shaman/elemental/defaults.siml",
		Preset: "shaman/elemental/presets.ts:DefaultEpWeights"},
	"Shaman ENHANCEMENT": {Source: "shaman/enhancement", Gear: "ui/specs/shaman/enhancement/defaults.siml",
		Preset: "shaman/enhancement/presets.ts:PreRaidEpWeights"},
	// Warlock: each build's own setup carries its gear. No EP preset.
	"Warlock AFFLICTION":  {Source: "warlock/dps", Gear: "ui/specs/warlock/dps/builds/aff_wrack.build.json"},
	"Warlock DEMONOLOGY":  {Source: "warlock/dps", Gear: "ui/specs/warlock/dps/builds/demo_fire_brand.build.json"},
	"Warlock DESTRUCTION": {Source: "warlock/dps", Gear: "ui/specs/warlock/dps/builds/destro.build.json"},
	"Warrior ARMS": {Source: "warrior/dps", Gear: "ui/specs/warrior/dps/gear_sets/prebis_arms.gear.json",
		Preset: "warrior/dps/presets.ts:PreBiSArmsEpWeights"},
	"Warrior FURY": {Source: "warrior/dps", Gear: "ui/specs/warrior/dps/gear_sets/prebis_fury.gear.json",
		Preset: "warrior/dps/presets.ts:PreBiSFuryEpWeights"},
	// Warrior Protection's presets weigh threat and survival together: not comparable with TMI EP.
	"Warrior PROTECTION": {Source: "warrior/protection", Gear: "ui/specs/warrior/protection/gear_sets/prebis_balanced.gear.json", Tank: true},
}

// Skipped: the specs prepped-sim runs that get no EP in Phase 1 (prepped#271), and why. They keep Prepped's curated
// weights.
var Skipped = map[string]string{
	"Priest HOLY":        "healer: ranked on prepped-sim's own healing-demand model (heal/), which StatWeights' HPS does not measure",
	"Priest DISCIPLINE":  "healer: ranked on prepped-sim's own healing-demand model (heal/), which StatWeights' HPS does not measure",
	"Paladin HOLY":       "healer: ranked on prepped-sim's own healing-demand model (heal/), which StatWeights' HPS does not measure",
	"Druid RESTORATION":  "healer: no upstream rotation at the pinned tag",
	"Shaman RESTORATION": "healer: no upstream rotation at the pinned tag",
	"Priest SMITE":       "no upstream Smite build or APL (profile/specmap.json leaves it unmapped)",
}

// For: the spec's EP source, and whether it has one.
func For(spec string) (Spec, bool) {
	s, ok := bySpec[spec]
	return s, ok
}

// Specs: every spec with EP, sorted.
func Specs() []string {
	var out []string
	for k := range bySpec {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
