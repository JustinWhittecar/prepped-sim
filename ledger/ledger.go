// Package ledger is the Forever facts ledger (spec §8): what Forever does, where we know it from, and a check of the
// pinned engine for each engine fact. A failing fact blocks regeneration.
package ledger

import (
	"fmt"
	"math"

	"path/filepath"
	"sync/atomic"

	"github.com/JustinWhittecar/prepped-sim/engine" // registers the classes
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
	"github.com/wowsims/forever/sim/siml"
)

// Fact: one engine fact. Want is the number the fact states; the check measures the engine's.
type Fact struct {
	ID        string
	Statement string
	Source    string // in-game measurement, Blizzard post, log, or user statement
	Date      string
	Want      float64
	// measure: the engine's number, and how it was measured. A fact the engine can't put a number on alone (a paired
	// race) measures how far Want is off instead, in Want's units, and returns 0 when it is within the race's error.
	measure func(want float64) (float64, string)
}

// Result: whether the engine agrees, and what was measured.
type Result struct {
	Pass     bool
	Measured string
}

// ratingFact: Want rating per 1% of percent, measured by adding 140 rating to a cat and reading how far the percent
// moves in ComputeStats' final stats.
func ratingFact(id, statement string, rating stats.Stat, percent proto.PseudoStat, want float64) Fact {
	return Fact{ID: id, Statement: statement, Source: "spec §8 (Forever's rating table)", Date: "2026-12-04", Want: want,
		measure: func(float64) (float64, string) {
			const added = 140
			before, after := catPercent(rating, 0, percent), catPercent(rating, added, percent)
			per := added / (after - before)
			return per, fmt.Sprintf("+%d %s moves %s %.4f -> %.4f: %.4f rating per 1%%", added, rating.StatName(), percent, before, after, per)
		}}
}

var EngineFacts = []Fact{
	ratingFact("hit-rating", "10 hit rating = 1% melee hit", stats.HitRating, proto.PseudoStat_PseudoStatMeleeHitPercent, 10),
	ratingFact("crit-rating", "14 crit rating = 1% melee crit", stats.CritRating, proto.PseudoStat_PseudoStatMeleeCritPercent, 14),
	ratingFact("haste-rating", "10 haste rating = 1% melee haste", stats.HasteRating, proto.PseudoStat_PseudoStatMeleeHastePercent, 10),
	ratingFact("expertise-rating", "10 expertise rating = 1% expertise", stats.ExpertiseRating, proto.PseudoStat_PseudoStatExpertisePercent, 10),
	{ID: "hit-cap", Statement: "melee hit caps at 8% against a level-63 boss", Source: "spec §8", Date: "2026-12-04", Want: 8,
		measure: hitCap},
	{ID: "weapon-dps", Statement: "1 weapon DPS is worth 15 cat attack power", Source: "logs, EV-0259 (wowsims/forever#1399)", Date: "2026-12-04", Want: 15,
		measure: weaponDPS},
	{ID: "bear-enchant-armor", Statement: "Dire Bear Form multiplies armor from enchants by 4.6", Source: "in game, spec §8",
		Date: "2026-12-02", Want: 4.6, measure: bearEnchantArmor},
}

// bearEnchantArmor: a Tauren bear wearing Cape of the Black Baron (13340), with and without Enchant Cloak - Superior
// Defense (effect 1889, +70 bonus armor in upstream's records): how many times 70 the bear's armor rises.
func bearEnchantArmor(float64) (float64, string) {
	const enchant, added = 1889, 70.0
	armor := func(e int32) float64 {
		p := &proto.Player{Name: "Bear", Class: proto.Class_ClassDruid, Race: proto.Race_RaceTauren,
			TalentsString: "050021-53200032123012125001-055", Consumables: &proto.ConsumesSpec{},
			Spec: &proto.Player_FeralBearDruid{FeralBearDruid: &proto.FeralBearDruid{Options: &proto.FeralBearDruid_Options{}}}}
		req, err := profile.Build(p, search.Set{"back": 13340}, 1)
		if err != nil {
			panic(err)
		}
		req.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotBack].Enchant = e
		res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: req.Raid, Encounter: req.Encounter, SkipRotation: true})
		if res.ErrorResult != "" {
			panic(res.ErrorResult)
		}
		return res.RaidStats.Parties[0].Players[0].FinalStats.Stats[stats.Armor]
	}
	without, with := armor(0), armor(enchant)
	return (with - without) / added, fmt.Sprintf("bear armor %.1f -> %.1f with +%.0f enchant armor: x%.3f", without, with, added, (with-without)/added)
}

// UpstreamDir: the pinned engine's checkout, for the cat's rotation (ui/specs/druid/feralcat/apls/adaptive.apl.siml).
var UpstreamDir = "../src/forever"

// Precision of the paired races, in percent of the mean (upstream's SimPrecision.target_error_pct).
var Precision = 0.05

var testItemID atomic.Int32

// weaponDPS races, same seed and paired, a cat with a plain 101 DPS two-hand mace against the same mace at 100 DPS
// carrying `want` attack power. They must tie by the search's rule (search.TieSE paired errors); the result is the
// difference converted to attack power at the measured rate, so a fact that holds measures exactly `want`.
func weaponDPS(want float64) (float64, string) {
	base := int32(990000) + testItemID.Add(3)
	core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{
		testMace(base, 100, want), testMace(base+1, 101, 0), testMace(base+2, 100, 0),
	}})
	r := &engine.Racer{Player: ratedCat(), Seed: 20261204, Precision: Precision}
	res := r.Race(search.Set{"main hand": int(base)}, []search.Set{{"main hand": int(base + 1)}, {"main hand": int(base + 2)}})
	dps, bare := res[0], res[1]
	// bare: the mace without the attack power, so -bare.Delta is what `want` attack power is worth.
	perAP := -bare.Delta / want
	how := fmt.Sprintf("at %.1f DPS: +1 weapon DPS vs +%g AP %+.3f ± %.3f; +%g AP = %.3f DPS", r.BaselineDPS, want, dps.Delta,
		dps.PairedErr, want, -bare.Delta)
	if math.Abs(dps.Delta) <= search.TieSE*dps.PairedErr {
		return want, how + " (tie)"
	}
	return want + dps.Delta/perAP, how + fmt.Sprintf(" -> 1 weapon DPS = %.2f AP", want+dps.Delta/perAP)
}

// testMace: a two-hand mace with nothing but its damage (speed 3.0) and `ap` attack power, the engine's own record shape.
func testMace(id int32, dps, ap float64) *proto.SimItem {
	st := map[int32]float64{}
	if ap != 0 {
		st[int32(stats.AttackPower)] = ap
	}
	return &proto.SimItem{Id: id, Name: fmt.Sprintf("Ledger Mace %.0f DPS +%g AP", dps, ap),
		Type: proto.ItemType_ItemTypeWeapon, WeaponType: proto.WeaponType_WeaponTypeMace, HandType: proto.HandType_HandTypeTwoHand,
		WeaponSpeed: 3, ScalingOptions: map[int32]*proto.ScalingItemProperties{0: {
			WeaponDamageMin: dps*3 - 50, WeaponDamageMax: dps*3 + 50, UnroundedDps: float32(dps), Stats: st,
		}}}
}

// ratedCat: the reference cat with its rotation, for races.
func ratedCat() *proto.Player {
	f, err := siml.ReadFile(filepath.Join(UpstreamDir, "ui/specs/druid/feralcat/apls/adaptive.apl.siml"))
	if err != nil {
		panic(err)
	}
	p := cat()
	p.Rotation, p.ReactionTimeMs = f.Rotation(), 250
	return p
}

// hitCap sweeps hit rating on a cat against the reference boss: below the cap, sheet hit plus the miss left must be
// one number (the cap); at and above it the miss left must be 0. Anything else isn't a cap, and measures as NaN.
func hitCap(float64) (float64, string) {
	cap, steps := math.NaN(), ""
	for rating := 0.0; rating <= 120; rating += 10 {
		hit, left := catHit(rating)
		steps += fmt.Sprintf(" %.0f%%+%.2f", hit, left)
		switch {
		case left > 0 && math.IsNaN(cap):
			cap = hit + left
		case left > 0 && math.Abs(hit+left-cap) > 1e-9:
			return math.NaN(), "hit plus miss left isn't constant:" + steps
		case left == 0 && hit+1e-9 < cap:
			return math.NaN(), "no miss left below the cap:" + steps
		}
	}
	return cap, fmt.Sprintf("sheet hit + miss left, by +10 hit rating:%s -> cap %.2f%%", steps, cap)
}

// catHit: the cat's sheet melee hit and the miss left against the reference boss, with `rating` hit rating added.
func catHit(rating float64) (hit, left float64) {
	res := computeCat(stats.HitRating, rating, false)
	p := res.RaidStats.Parties[0].Players[0]
	if p.MeleeCritCap == nil {
		panic("no attack table: MeleeCritCapInfo unset")
	}
	return p.FinalStats.PseudoStats[proto.PseudoStat_PseudoStatMeleeHitPercent], p.MeleeCritCap.RemainingHit
}

// Check measures the fact on the pinned engine. Equal to 1e-6 relative: the engine's numbers are exact ratios.
func Check(f Fact) Result {
	got, how := f.measure(f.Want)
	return Result{Pass: math.Abs(got-f.Want) <= 1e-6*math.Abs(f.Want), Measured: how}
}

// cat: the reference feral cat (spec §4): Tauren, upstream's default talents, bleeds assumed.
func cat() *proto.Player {
	return &proto.Player{
		Name: "Cat", Class: proto.Class_ClassDruid, Race: proto.Race_RaceTauren,
		TalentsString: "050021-53200032123012125001-055", Consumables: &proto.ConsumesSpec{},
		Spec: &proto.Player_FeralCatDruid{FeralCatDruid: &proto.FeralCatDruid{Options: &proto.FeralCatDruid_Options{AssumeBleedActive: true}}},
	}
}

// catPercent: a Tauren feral cat with no gear and the reference raid's buffs, plus `amount` of `rating` as bonus
// stats; the final value of `percent`.
func catPercent(rating stats.Stat, amount float64, percent proto.PseudoStat) float64 {
	return computeCat(rating, amount, true).RaidStats.Parties[0].Players[0].FinalStats.PseudoStats[percent]
}

// computeCat: ComputeStats for the cat with `amount` of `rating` as bonus stats. The attack tables need the rotation
// set up (skipRotation false).
func computeCat(rating stats.Stat, amount float64, skipRotation bool) *proto.ComputeStatsResult {
	player := cat()
	var bonus stats.Stats
	bonus[rating] = amount
	player.BonusStats = &proto.UnitStats{Stats: bonus.ToProtoArray()}
	req, err := profile.Build(player, nil, 1)
	if err != nil {
		panic(err)
	}
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: req.Raid, Encounter: req.Encounter, SkipRotation: skipRotation})
	if res.ErrorResult != "" {
		panic(res.ErrorResult)
	}
	return res
}
