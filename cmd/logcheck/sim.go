package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/combatlog"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/spelldata"
	"github.com/wowsims/forever/sim/druid"
)

// simHit: one landed hit in the sim's debug log: its damage before armor and before the outcome (crit, glance),
// which is what the combat log's "base" amount is; whether it crit; the finisher's combo points. For Ferocious Bite
// also the energy left after its cost (the extra energy it converts), what each point of it adds to damage
// (upstream's per-energy amount × Rend and Tear while the target bleeds × the attacker mods), and, for the roll
// check, BaseDamage, the melee attack power and Rend and Tear's multiplier.
type simHit struct {
	damage    float64
	crit      bool
	cp        int
	extra     float64
	perEnergy float64
	base, ap  float64
	rt        float64
}

// at: the hit's damage had it been cast with extra energy beyond its cost (Ferocious Bite's damage is linear in
// it; other hits don't change).
func (h simHit) at(extra float64) float64 { return h.damage + h.perEnergy*(extra-h.extra) }

// The debug log's lines (upstream's Unit.Log formats, sim/core spell_result.go, energy.go and aura.go).
var (
	clock = regexp.MustCompile(`^\[([-0-9.]+)\] `)
	// calcDamage's [DEBUG] line comes before each hit's line: AfterAttackerMods is the damage before armor and outcome.
	debugLine  = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] \[Target 1\] (\{[^}]*\}) \[DEBUG\] MAP: ([0-9.]+),.* BaseDamage:([0-9.]+), AfterAttackerMods:([0-9.]+),`)
	hitLine    = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] \[Target 1\] (\{(SpellID: (\d+)|OtherID: 3)[^}]*\}) (tick )?(\w+) for ([0-9.]+) damage`)
	cpLine     = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] Spent (\d+) combo points from \{SpellID: (\d+)\}`)
	energyLine = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] (?:Gained|Spent) [0-9.]+ energy from .* \([0-9.]+ --> ([0-9.]+)\)`)
	bleedLine  = regexp.MustCompile(`^\[[-0-9.]+\] \[Target 1\] Aura (gained|faded): \{SpellID: (9896|9904)\}`)
	simDirect  = map[string]string{"9830": combatlog.Shred, biteID: combatlog.Bite, "31018": combatlog.Bite + " (book rank)"}
	simTicks   = map[string]string{"9904": combatlog.Rake, "9896": combatlog.Rip}
)

// biteID: the Ferocious Bite rank compared (the trainer's highest, which upstream's APL casts).
const biteID = "22829"

// bite: upstream's Ferocious Bite rank 5 (sim/druid/ferocious_bite.go): damage = (a roll + PointsPerResource per
// combo point + perEnergy per point of energy left after the cost + APCoeff × combo points × attack power) × Rend
// and Tear while the target bleeds.
func bite() (eff *spelldata.Effect, perEnergy float64) {
	rank := spelldata.Ranked(22829).Highest()
	return rank.DamageEffect(), rank.EffectN(2).BaseValue() / 100
}

// rendAndTear: the talent's damage multiplier on a bleeding target for the talent string (1 without it).
func rendAndTear(talents string) float64 {
	t := &proto.DruidTalents{}
	(&core.Character{}).FillTalentsProto(t.ProtoReflect(), talents, druid.TalentTreeSizes)
	if t.RendAndTear == 0 {
		return 1
	}
	return 1 + spelldata.Talent(1223246, 5).Rank(t.RendAndTear).EffectN(1).Percent()
}

// simulate runs req with debug logs and reads the compared abilities' landed hits out of them.
func simulate(req *proto.RaidSimRequest, rt float64) map[string][]simHit {
	assumed := player(req).GetFeralCatDruid().GetOptions().GetAssumeBleedActive()
	res := core.RunRaidSim(req)
	if res.Error != nil {
		must(fmt.Errorf("sim: %v", res.Error))
	}
	return readSimLog(res.Logs, rt, assumed)
}

type pending struct{ base, after, ap, energy float64 }

// readSimLog: the compared abilities' landed hits in a debug log; rt is Rend and Tear's multiplier on a bleeding
// target, and assumed says the cat's options assume a bleed is always up (upstream's assume_bleed_active, which
// the spec map sets), so Rend and Tear always applies. The energy, the bleeds on the target and the clock are followed through the log; the clock going back
// starts a new iteration.
func readSimLog(logs string, rt float64, assumed bool) map[string][]simHit {
	_, perEnergy := bite()
	out := map[string][]simHit{}
	cp := map[string]int{} // finisher -> combo points it last spent
	energy, now := 0.0, math.Inf(-1)
	bleeds := map[string]bool{}
	before := map[string]pending{} // action -> its last [DEBUG] line
	for line := range strings.Lines(logs) {
		if m := clock.FindStringSubmatch(line); m != nil {
			t, _ := strconv.ParseFloat(m[1], 64)
			if t < now {
				bleeds = map[string]bool{}
			}
			now = t
		}
		if m := debugLine.FindStringSubmatch(line); m != nil {
			var p pending
			p.ap, _ = strconv.ParseFloat(m[2], 64)
			p.base, _ = strconv.ParseFloat(m[3], 64)
			p.after, _ = strconv.ParseFloat(m[4], 64)
			p.energy = energy
			before[m[1]] = p
			continue
		}
		if m := energyLine.FindStringSubmatch(line); m != nil {
			energy, _ = strconv.ParseFloat(m[1], 64)
			continue
		}
		if m := bleedLine.FindStringSubmatch(line); m != nil {
			bleeds[m[2]] = m[1] == "gained"
			continue
		}
		if m := cpLine.FindStringSubmatch(line); m != nil {
			cp[m[2]], _ = strconv.Atoi(m[1])
			continue
		}
		m := hitLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var ability string
		switch {
		case m[3] == "":
			ability = combatlog.White
		case m[4] != "":
			ability = simTicks[m[3]]
		default:
			ability = simDirect[m[3]]
		}
		p, ok := before[m[1]]
		if ability == "" || !ok {
			continue
		}
		delete(before, m[1])
		h := simHit{damage: p.after, crit: strings.HasPrefix(m[5], "Crit"), cp: cp[m[3]]}
		if ability == combatlog.Bite {
			h.rt = 1
			if assumed || bleeds["9896"] || bleeds["9904"] {
				h.rt = rt
			}
			h.extra, h.base, h.ap = p.energy, p.base, p.ap
			h.perEnergy = perEnergy * h.rt * p.after / p.base
		}
		out[ability] = append(out[ability], h)
	}
	return out
}

// checkBiteRolls: each sim Bite's BaseDamage, taken apart by upstream's formula with the extra energy and Rend and
// Tear read from the log, must leave a roll inside the rank's range. A roll outside it means the extra energy or the
// bleed was read wrong, and the Bite comparison can't be trusted.
func checkBiteRolls(hits []simHit) error {
	eff, perEnergy := bite()
	const slack = 0.2 // the debug log rounds to 0.1
	bad := 0
	var first string
	for _, h := range hits {
		cp := float64(h.cp)
		roll := h.base/h.rt - float64(eff.PointsPerResource)*cp - perEnergy*h.extra - eff.APCoeff()*cp*h.ap
		if roll < eff.Min()-slack || roll > eff.Max()+slack {
			if bad == 0 {
				first = fmt.Sprintf("%d CP, %.0f extra energy, Rend and Tear %.2f: roll %.1f", h.cp, h.extra, h.rt, roll)
			}
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d sim Ferocious Bites leave a roll outside %.0f-%.0f (first: %s)", bad, len(hits), eff.Min(), eff.Max(), first)
	}
	return nil
}
