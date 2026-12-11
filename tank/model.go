// Package tank is the tank role (spec §6, milestone 4): the boss damage model calibrated from combat logs
// (calibration/*.json, cmd/calibrate), the tank spec map, and the request a tank set is simmed with. Ranking by TMI
// among sets at or above the threat floor is the engine's (engine.Racer with Tank set).
package tank

import (
	"fmt"
	"math"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

// CustomBossID: upstream's Custom Boss preset (sim/encounters/custom_boss_ai.go), whose AI reads the target inputs
// below: thrash, a cleave that replaces a swing, and a magic spell.
const CustomBossID = 100000

// Model: a boss's damage on its tank, in the Custom Boss's terms.
//
//   - Melee: each swing's damage before armor is uniform on [MinBaseDamage, MinBaseDamage × (1 + DamageSpread)], the
//     boss has no attack power (the logged swings already carry whatever debuffs the groups used), and it swings at
//     the tank every SwingSpeed seconds: the logged attempts on the tank over the kills' time, so time the boss spent
//     on others, casting or stunned is in it and parry haste is off.
//   - Physical specials (Cleave, Mortal Strike, Whirlwind, ...) are folded into the swings: as many more swings as
//     give the specials' damage per second before armor. (Upstream's own Cleave can't stand in: every magic cast
//     pushes its cooldown past the next swing, so a boss with a frequent spell never cleaves.) Their spikes are lost.
//   - Spells of every other school: one magic spell of the school that did most of that damage, every MagicCD
//     seconds or so, rolled evenly on [MagicMin, MagicMax], sized so its damage per second before resistances matches
//     the logs.
type Model struct {
	Name          string
	Level         int32
	School        int // the melee's school mask: 1 physical, 4 fire
	SwingSpeed    float64
	MinBaseDamage float64
	DamageSpread  float64
	MagicCD       int // seconds (whole); 0: no spell
	MagicSchool   int // school mask
	MagicMin      float64
	MagicMax      float64

	// What the model was fitted to, per second over the kills' time: damage before mitigation (melee includes the
	// folded specials), and attempts on the tank (Tune matches the sim's to these).
	MeleeBasePerSecond, SpecialBasePerSecond, MagicBasePerSecond float64
	MeleeRate, MagicRate                                         float64
}

// bossGCD: upstream's boss GCD (core.BossGCD): the AI looks for its magic spell once per GCD.
const bossGCD = 1.62

// parts: the pooled numbers a model is fitted to.
type parts struct {
	seconds          float64
	meleeAttempts    float64
	meleeN           float64 // landed hits with a base
	meleeSum, meleeQ float64 // sum and sum of squares of their base
	meleeSchool      map[int]float64
	physAttempts     float64
	physHits         float64
	physSum          float64 // base of the landed specials
	magAttempts      float64
	magHits          float64
	magSum, magQ     float64
	magSchool        map[int]float64 // base per school
}

func (p *parts) add(b tanklog.Boss) {
	secs := b.Seconds.Mean * float64(b.Kills)
	p.seconds += secs
	m := b.Melee
	p.meleeAttempts += float64(m.Attempts)
	n := float64(m.Base.N)
	p.meleeN += n
	p.meleeSum += m.Base.Mean * n
	p.meleeQ += sumSquares(m.Base)
	p.meleeSchool[m.School] += m.Base.Mean * n
	for _, s := range b.Spells {
		hits := float64(s.Base.N)
		if s.School == 1 {
			p.physAttempts += float64(s.Attempts)
			p.physHits += hits
			p.physSum += s.Base.Mean * hits
			continue
		}
		p.magAttempts += float64(s.Attempts)
		p.magHits += hits
		p.magSum += s.Base.Mean * hits
		p.magQ += sumSquares(s.Base)
		p.magSchool[s.School] += s.Base.Mean * hits
	}
}

// sumSquares: the sum of squares of a distribution's values, from its mean and sample stdev.
func sumSquares(d tanklog.Dist) float64 {
	n := float64(d.N)
	if n == 0 {
		return 0
	}
	return d.Stdev*d.Stdev*math.Max(n-1, 0) + n*d.Mean*d.Mean
}

// FromBoss: one boss's model at its own level.
func FromBoss(b tanklog.Boss) (Model, error) {
	return Pool(b.Name, int32(b.Level), b)
}

// Pool: one model from several bosses' logs, pooled by their time (each kill's damage and attempts count once),
// at level.
func Pool(name string, level int32, bosses ...tanklog.Boss) (Model, error) {
	p := &parts{meleeSchool: map[int]float64{}, magSchool: map[int]float64{}}
	for _, b := range bosses {
		p.add(b)
	}
	if p.seconds <= 0 || p.meleeN < 2 || p.meleeAttempts == 0 || p.meleeSum <= 0 {
		return Model{}, fmt.Errorf("%s: too few logged swings to fit (%v hits)", name, p.meleeN)
	}
	m := Model{Name: name, Level: level, School: argmax(p.meleeSchool)}
	mean := p.meleeSum / p.meleeN
	sd := math.Sqrt(math.Max(0, (p.meleeQ-p.meleeN*mean*mean)/(p.meleeN-1)))
	m.MinBaseDamage, m.DamageSpread = uniform(mean, sd)
	// The specials as extra swings: attempts at the swings' size giving the specials' damage per attempt.
	extra := 0.0
	if p.physHits > 0 {
		extra = p.physAttempts * (p.physSum / p.physHits) / mean
		m.SpecialBasePerSecond = round(p.physSum/p.physHits*p.physAttempts/p.seconds, 2)
	}
	m.MeleeRate = round((p.meleeAttempts+extra)/p.seconds, 4)
	m.SwingSpeed = round(1/m.MeleeRate, 3)
	m.MeleeBasePerSecond = round(mean*m.MeleeRate, 2)
	if p.magAttempts > 0 && p.magHits > 1 {
		// One cast about every MagicCD + half a boss GCD (the AI looks once per GCD).
		want := p.magAttempts / p.seconds
		m.MagicCD = max(1, int(math.Round(1/want-bossGCD/2)))
		got := 1 / (float64(m.MagicCD) + bossGCD/2)
		mmean := p.magSum / p.magHits
		msd := math.Sqrt(math.Max(0, (p.magQ-p.magHits*mmean*mmean)/(p.magHits-1)))
		scale := want / got
		half := msd * math.Sqrt(3)
		lo := math.Max(0, mmean-half)
		m.MagicMin, m.MagicMax = round(lo*scale, 1), round((2*mmean-lo)*scale, 1)
		m.MagicSchool = argmax(p.magSchool)
		m.MagicBasePerSecond = round(mmean*want, 2)
		m.MagicRate = round(want, 4)
	}
	return m, nil
}

// RaidHitScale: every tank run's default hit size, against the UBRS fit (owner 2026-12-08: bigger hits for all tanks,
// after run 48153554632 moved the bear's best set to +27 Defense). Upstream's level 63 Custom Boss target
// (custom_boss_ai.go: MinBaseDamage 2601, spread 0.413, AP 320) swings for about 3571 before armor; the pooled UBRS
// model's mean logged swing is 2131; 3571 / 2131 ≈ 1.68 (BWL-anchored). Re-fit 2026-12-10 on the Forever raid logs
// (owner): Hyjal bosses hit tanks about 2.6 times as hard as UBRS's. One value for every tank spec.
const RaidHitScale = 2.6

// ScaleHits: the model with every swing k times the size (-tank-hit-scale, default RaidHitScale: a raid boss's hits on the
// same swing timer and spread). The specials are folded into the swings, so they scale with them; the magic spell
// doesn't. k = 1 is the model unchanged.
func (m Model) ScaleHits(k float64) Model {
	if k == 1 {
		return m
	}
	m.Name = fmt.Sprintf("%s, hits x%g", m.Name, k)
	m.MinBaseDamage = round(m.MinBaseDamage*k, 1)
	m.MeleeBasePerSecond = round(m.MeleeBasePerSecond*k, 2)
	m.SpecialBasePerSecond = round(m.SpecialBasePerSecond*k, 2)
	return m
}

// IntakeScale: how many times the tank's intake before mitigation (melee and specials, plus the spell) scaled is of
// fitted's: what the healing on the tank scales by with the hits, so the healers keep up as they do in the logs.
func IntakeScale(fitted, scaled Model) float64 {
	before := fitted.MeleeBasePerSecond + fitted.MagicBasePerSecond
	if before <= 0 {
		return 1
	}
	return (scaled.MeleeBasePerSecond + scaled.MagicBasePerSecond) / before
}

// uniform: the even distribution [min, min × (1 + spread)] with this mean and standard deviation.
func uniform(mean, sd float64) (min, spread float64) {
	w := sd * math.Sqrt(12)
	min = math.Max(1, mean-w/2)
	return round(min, 1), round((2*mean-2*min)/min, 4)
}

func argmax(m map[int]float64) int {
	best, most := 0, -1.0
	for k, v := range m {
		if v > most || v == most && k < best {
			best, most = k, v
		}
	}
	return best
}

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}

// schools: a school mask -> upstream's SpellSchool and the Custom Boss's magic spell school (its enum input:
// Arcane, Fire, Frost, Holy, Nature, Shadow).
var schools = map[int]struct {
	school proto.SpellSchool
	magic  int32
}{
	1: {proto.SpellSchool_SpellSchoolPhysical, -1}, 2: {proto.SpellSchool_SpellSchoolHoly, 3},
	4: {proto.SpellSchool_SpellSchoolFire, 1}, 8: {proto.SpellSchool_SpellSchoolNature, 4},
	16: {proto.SpellSchool_SpellSchoolFrost, 2}, 32: {proto.SpellSchool_SpellSchoolShadow, 5},
	64: {proto.SpellSchool_SpellSchoolArcane, 0},
}

// Target: the model as upstream's Custom Boss, tanked by Raid.tanks[0].
func (m Model) Target() (*proto.Target, error) {
	melee, ok := schools[m.School]
	if !ok {
		return nil, fmt.Errorf("%s: melee school %d has no upstream school", m.Name, m.School)
	}
	magic := int32(0)
	if m.MagicCD > 0 {
		s, ok := schools[m.MagicSchool]
		if !ok || s.magic < 0 {
			return nil, fmt.Errorf("%s: spell school %d isn't a magic school", m.Name, m.MagicSchool)
		}
		magic = s.magic
	}
	num := func(label string, v float64) *proto.TargetInput {
		return &proto.TargetInput{Label: label, InputType: proto.InputType_Number, NumberValue: v}
	}
	flag := func(label string, v bool) *proto.TargetInput {
		return &proto.TargetInput{Label: label, InputType: proto.InputType_Bool, BoolValue: v}
	}
	return &proto.Target{
		Id: CustomBossID, Name: m.Name, Level: m.Level, MobType: proto.MobType_MobTypeUnknown, TankIndex: 0,
		// Upstream's Custom Boss's health and armor; no attack power (see Model).
		Stats:       stats.Stats{stats.Health: 1_428_900, stats.Armor: 3731}.ToProtoArray(),
		SpellSchool: melee.school, SwingSpeed: m.SwingSpeed, MinBaseDamage: m.MinBaseDamage, DamageSpread: m.DamageSpread,
		ParryHaste: false, CanCrush: m.Level >= 63,
		// In the order the Custom Boss's AI reads them (DefaultTankAI.Initialize).
		TargetInputs: []*proto.TargetInput{
			flag("Has Extra Attacks", false), num("Extra attack count", 1), num("Extra attack proc chance %", 25), num("Extra attack cooldown", 5),
			flag("Has Cleave", false), num("Cleave cooldown", 10), num("Cleave damage multiplier", 50),
			flag("Has Magic spell", m.MagicCD > 0), num("Magic spell cast time", 0), num("Magic spell cooldown", float64(m.MagicCD)),
			num("Magic spell min damage", m.MagicMin), num("Magic spell max damage", m.MagicMax),
			{Label: "Magic Spell School", InputType: proto.InputType_Enum, EnumValue: magic},
		},
	}, nil
}
