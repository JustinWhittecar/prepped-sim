// Package caps: each spec's hit cap as upstream publishes it, and the hit the reference profile has without gear, for
// Prepped's capped weights (prepped-sim#48, build step 3).
//
// Upstream (wowsims/forever) sets a spec's caps in ui/specs/<class>/<spec>/spec.ts: statCaps (hard caps) and
// softCapBreakpoints (breakpoints, each with the EP a percent of hit is worth past it). Both are TOTAL hit percent:
// talents, race and buffs included. Prepped's weights (MythicSim, Sixtysim, SimGear or Custom) are not upstream's EPs,
// so a soft cap's post-cap values go to Prepped as a share of upstream's own pre-cap hit EP for the spec, which Prepped
// applies to its own hit weight; and the cap the gear needs is the total cap less Base, the hit the reference profile
// gets from talents, race and raid buffs.
package caps

import (
	"fmt"
	"sort"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// The hit pools a cap can be on: the sheet percent it is read from.
const (
	Melee  = "melee"  // PseudoStatMeleeHitPercent
	Ranged = "ranged" // PseudoStatRangedHitPercent
	Spell  = "spell"  // PseudoStatSpellHitPercent, or the spec's school's SchoolHitPercent (School), which includes it
)

// Breaks: a hit cap's breakpoints in total hit percent, ascending, and Past[i], what a percent of hit between Caps[i]
// and Caps[i+1] is worth as a share of a percent below Caps[0]. len(Past) == len(Caps)-1: past the last breakpoint
// hit is worth nothing (owner, #48). A hard cap is one breakpoint and no Past.
type Breaks struct {
	Caps []float64
	Past []float64
}

// Hit: one spec's hit cap.
type Hit struct {
	Pool   string
	School proto.PseudoStat // Spell pools: the school the spec's spells are in (0: none, spell hit alone)
	Breaks
	// TwoHand: the breaks when the main hand is a two-hander, or nil for the same. Upstream's warrior/dps
	// reforge.updateSoftCaps turns the dual-wield soft cap into a hard cap at 8 unless both hands hold one-handers.
	TwoHand *Breaks
	// Source: where upstream sets it, for the drift check (caps_test.go) and the reader.
	Source string
	// Base: the hit the reference profile has with no gear (talents, race, raid buffs, consumables), in Pool's
	// percent; set by Base, written with the run.
	Base float64
}

// The EP upstream's spec.ts pairs with its soft caps by default (its defaults' epWeights), per percent of hit:
// HitRating's EP x 10 hit rating per percent (Mechanics.HIT_RATING_PER_HIT_PERCENT).
const (
	furyPreCap  = 2.14 * 10 // warrior/dps presets.ts BiSFuryEpWeights (the default since v1.0.95, upstream fb623a7690)
	roguePreCap = 2.42 * 10 // rogue/dps presets.ts EP_PRESET_COMBAT_SINISTER
	enhPreCap   = 7.7 * 10  // shaman/enhancement presets.ts PreBiSEpWeights
)

var (
	warriorDPS = Hit{Pool: Melee, Breaks: Breaks{Caps: []float64{8, 27}, Past: []float64{0.57 * 10 / furyPreCap}},
		TwoHand: &Breaks{Caps: []float64{8}}, Source: "warrior/dps"}
	// Rogue's past share is 1.264 (post-cap EP above pre-cap), exported as is; Prepped clamps it to 1 as a stopgap
	// until wowsims/forever#1552 is resolved.
	rogueDPS = Hit{Pool: Melee, Breaks: Breaks{Caps: []float64{8, 27}, Past: []float64{3.06 * 10 / roguePreCap}}, Source: "rogue/dps"}
	hunter   = Hit{Pool: Ranged, Breaks: Breaks{Caps: []float64{8}}, Source: "hunter/dps"}
	warlock  = Hit{Pool: Spell, Breaks: Breaks{Caps: []float64{17}}, Source: "warlock/dps"}
)

// bySpec: Prepped's spec keys (the -spec flag) to upstream's caps at the pinned tag (UPSTREAM_TAG). A spec not listed
// has none: upstream caps no hit for it (healers, Protection Paladin, and the melee Hunter: hunter/dps caps ranged
// hit only).
var bySpec = map[string]Hit{
	"Druid FERAL_CAT":      {Pool: Melee, Breaks: Breaks{Caps: []float64{8}}, Source: "druid/feralcat"},
	"Druid FERAL_BEAR":     {Pool: Melee, Breaks: Breaks{Caps: []float64{8}}, Source: "druid/feralbear"},
	"Druid BALANCE":        {Pool: Spell, Breaks: Breaks{Caps: []float64{17}}, Source: "druid/balance"},
	"Hunter BEAST_MASTERY": hunter,
	"Hunter MARKSMANSHIP":  hunter,
	"Hunter SURVIVAL":      hunter,
	// Mage: SpellHitPercent at 17 for every mage since v1.0.52 (wowsims/forever#1549; v1.0.37 capped
	// SchoolHitPercentArcane; owner, #48: treat the mage's 17% as the spell-hit cap). Read as the spec's school's hit,
	// which includes spell hit, as for the others.
	"Mage ARCANE":         {Pool: Spell, School: proto.PseudoStat_PseudoStatSchoolHitPercentArcane, Breaks: Breaks{Caps: []float64{17}}, Source: "mage/dps"},
	"Mage FIRE":           {Pool: Spell, School: proto.PseudoStat_PseudoStatSchoolHitPercentFire, Breaks: Breaks{Caps: []float64{17}}, Source: "mage/dps"},
	"Mage FROST":          {Pool: Spell, School: proto.PseudoStat_PseudoStatSchoolHitPercentFrost, Breaks: Breaks{Caps: []float64{17}}, Source: "mage/dps"},
	"Paladin RETRIBUTION": {Pool: Melee, Breaks: Breaks{Caps: []float64{8}}, Source: "paladin/retribution"},
	"Priest SHADOW":       {Pool: Spell, School: proto.PseudoStat_PseudoStatSchoolHitPercentShadow, Breaks: Breaks{Caps: []float64{17}}, Source: "priest/dps"},
	"Rogue ASSASSINATION": rogueDPS,
	"Rogue COMBAT":        rogueDPS,
	"Rogue SUBTLETY":      rogueDPS,
	"Shaman ELEMENTAL":    {Pool: Spell, School: proto.PseudoStat_PseudoStatSchoolHitPercentNature, Breaks: Breaks{Caps: []float64{17}}, Source: "shaman/elemental"},
	"Shaman ENHANCEMENT":  {Pool: Melee, Breaks: Breaks{Caps: []float64{8, 20, 27}, Past: []float64{2.24 * 10 / enhPreCap, 1.73 * 10 / enhPreCap}}, Source: "shaman/enhancement"},
	"Warlock AFFLICTION":  warlock,
	"Warlock DEMONOLOGY":  warlock,
	"Warlock DESTRUCTION": warlock,
	"Warrior ARMS":        warriorDPS,
	"Warrior FURY":        warriorDPS,
	"Warrior PROTECTION":  {Pool: Melee, Breaks: Breaks{Caps: []float64{8}}, Source: "warrior/protection"},
}

// For: the spec's hit cap (spec: the -spec flag's "Class SPEC"), and whether upstream caps its hit.
func For(spec string) (Hit, bool) {
	h, ok := bySpec[spec]
	return h, ok
}

// Specs: every spec with a cap, sorted.
func Specs() []string {
	var out []string
	for k := range bySpec {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Base: h with Base set to the hit player has wearing nothing, in the reference raid (profile.Build) with cons, the
// run's consumable plan: the sheet's final percent for h.Pool. A Spell pool with a School reads that school's
// percent, which is spell hit plus hit for that school alone (upstream's sheet: a mage's fire school hit with no
// fire talent equals its spell hit).
func Base(h Hit, player *proto.Player, cons []profile.Consumable) (Hit, error) {
	req, err := profile.Build(player, nil, nil, 1)
	if err != nil {
		return h, err
	}
	req.Raid.Parties[0].Players[0].Consumables, _ = profile.Consumes(cons, 0, 0)
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: req.Raid, Encounter: req.Encounter, SkipRotation: true})
	if res.ErrorResult != "" {
		return h, fmt.Errorf("compute stats: %s", res.ErrorResult)
	}
	ps := res.RaidStats.Parties[0].Players[0].FinalStats.PseudoStats
	switch h.Pool {
	case Melee:
		h.Base = ps[proto.PseudoStat_PseudoStatMeleeHitPercent]
	case Ranged:
		h.Base = ps[proto.PseudoStat_PseudoStatRangedHitPercent]
	case Spell:
		h.Base = ps[proto.PseudoStat_PseudoStatSpellHitPercent]
		if h.School != 0 {
			h.Base = ps[h.School]
		}
	default:
		return h, fmt.Errorf("unknown hit pool %q", h.Pool)
	}
	return h, nil
}
