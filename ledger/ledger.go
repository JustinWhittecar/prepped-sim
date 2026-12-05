// Package ledger is the Forever facts ledger (spec §8): what Forever does, where we know it from, and a check of the
// pinned engine for each engine fact. A failing fact blocks regeneration.
package ledger

import (
	"fmt"
	"math"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

func init() { sim.RegisterAll() }

// Fact: one engine fact. Want is the number the fact states; the check measures the engine's.
type Fact struct {
	ID        string
	Statement string
	Source    string // in-game measurement, Blizzard post, log, or user statement
	Date      string
	Want      float64
	measure   func() (float64, string) // the engine's number, and how it was measured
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
		measure: func() (float64, string) {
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
}

// hitCap sweeps hit rating on a cat against the reference boss: below the cap, sheet hit plus the miss left must be
// one number (the cap); at and above it the miss left must be 0. Anything else isn't a cap, and measures as NaN.
func hitCap() (float64, string) {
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
	got, how := f.measure()
	return Result{Pass: math.Abs(got-f.Want) <= 1e-6*math.Abs(f.Want), Measured: how}
}

// catPercent: a Tauren feral cat with no gear and the reference raid's buffs, plus `amount` of `rating` as bonus
// stats; the final value of `percent`.
func catPercent(rating stats.Stat, amount float64, percent proto.PseudoStat) float64 {
	return computeCat(rating, amount, true).RaidStats.Parties[0].Players[0].FinalStats.PseudoStats[percent]
}

// computeCat: ComputeStats for the cat with `amount` of `rating` as bonus stats. The attack tables need the rotation
// set up (skipRotation false).
func computeCat(rating stats.Stat, amount float64, skipRotation bool) *proto.ComputeStatsResult {
	player := &proto.Player{
		Name: "Cat", Class: proto.Class_ClassDruid, Race: proto.Race_RaceTauren,
		TalentsString: "050021-53200032123012125001-055", Consumables: &proto.ConsumesSpec{},
		Spec: &proto.Player_FeralCatDruid{FeralCatDruid: &proto.FeralCatDruid{Options: &proto.FeralCatDruid_Options{AssumeBleedActive: true}}},
	}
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
