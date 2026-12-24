package calibration

import (
	"math"
	"sort"
)

// HealDemand: a committed aggregate file (heal/demand_ubrs.json, heal/demand_raid.json). Every number is over kills; nothing names a
// player, and no row belongs to one player.
type HealDemand struct {
	Schema     int        `json:"schema"`
	Provenance Provenance `json:"provenance"`
	Rules      []string   `json:"rules"`
	Bosses     []HealBoss `json:"bosses"`
	Pooled     HealBoss   `json:"pooled"` // every boss's kills together
}

// Provenance: where the numbers came from, without the logs' contents.
type Provenance struct {
	Generator  string `json:"generator"`
	Generated  string `json:"generated"`
	Logs       int    `json:"logs"`       // log files read (live folder and archive; archived copies deduplicated by fight)
	FirstKill  string `json:"firstKill"`  // date of the earliest kill counted
	LastKill   string `json:"lastKill"`   // and the latest
	Encounters string `json:"encounters"` // which encounter set
	Wipes      int    `json:"wipes"`      // fights of the set left out because they were not kills
}

// HealBoss: one boss's kills (or every boss's, pooled).
type HealBoss struct {
	EncounterID    int                    `json:"encounterID,omitempty"`
	Boss           string                 `json:"boss"`
	Kills          int                    `json:"kills"`
	FightSeconds   Dist                   `json:"fightSeconds"`
	HealersPerKill map[int]int            `json:"healersPerKill"` // healers found -> kills
	Profiles       map[string]HealProfile `json:"profiles"`
	Healers        HealerStats            `json:"healers"`
}

// HealProfile: one profile's demand over a boss's kills.
type HealProfile struct {
	Members       Dist      `json:"members"`
	DTPS          Dist      `json:"dtps"`          // per kill: intake over fight length (all the profile's members together)
	DTPSPerHealer Dist      `json:"dtpsPerHealer"` // per kill: DTPS over the kill's healer count (kills with a healer)
	Window5s      Dist      `json:"window5s"`      // intake per second in every 5 s window (1 s steps), all kills pooled
	BiggestHit    Dist      `json:"biggestHit"`    // per kill: its largest single hit on a member
	Curve         []float64 `json:"curve"`         // DTPS in each tenth of the fight, averaged over kills
	MaxHealth     Dist      `json:"maxHealth"`     // per member and kill: largest logged maximum health
	EffectiveHPS  Dist      `json:"effectiveHPS"`  // per kill: healing received from players over fight length, overhealing excluded
	OverhealFrac  float64   `json:"overhealFrac"`  // overhealing / (effective + overhealing), all kills' sums
	HealersFrac   float64   `json:"healersFrac"`   // share of the effective healing that came from the kills' healers
	// OneHealer: raid files only (raid.go): the load one healer carried. A file without it gives one healer the profile's
	// whole intake (heal.DemandFor).
	OneHealer *OneHealer `json:"oneHealer,omitempty"`
}

// HealerStats: the kills' healers, pooled (one sample per healer and kill).
type HealerStats struct {
	Count           int     `json:"count"` // healer-kills
	EffectiveHPS    Dist    `json:"effectiveHPS"`
	TankShare       float64 `json:"tankShare"` // share of the healers' effective healing that went to the tank
	OverhealFrac    float64 `json:"overhealFrac"`
	ManaStart       Dist    `json:"manaStart"` // fraction of maximum mana at the first reading
	ManaEnd         Dist    `json:"manaEnd"`
	ManaMin         Dist    `json:"manaMin"`
	ManaMax         Dist    `json:"manaMax"`         // maximum mana
	ManaSpentPerSec Dist    `json:"manaSpentPerSec"` // logged cast costs over fight length
	HealingPerMana  Dist    `json:"healingPerMana"`  // effective healing over mana spent (healers that spent any)
	EndedBelow10Pct int     `json:"endedBelow10Pct"` // healer-kills whose last mana reading was under 10%
	NoManaReading   int     `json:"noManaReading"`   // healer-kills with no mana in the log
}

// Dist: a sample's size and spread.
type Dist struct {
	N    int     `json:"n"`
	Mean float64 `json:"mean"`
	P10  float64 `json:"p10"`
	P50  float64 `json:"p50"`
	P90  float64 `json:"p90"`
	P99  float64 `json:"p99,omitempty"`
	Max  float64 `json:"max"`
}

func dist(v []float64) Dist {
	if len(v) == 0 {
		return Dist{}
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	d := Dist{N: len(v), Mean: r1(s / float64(len(v))), P10: r1(percentile(v, 10)), P50: r1(percentile(v, 50)),
		P90: r1(percentile(v, 90)), Max: r1(percentile(v, 100))}
	if len(v) >= 100 {
		d.P99 = r1(percentile(v, 99))
	}
	return d
}

// fracDist: like dist, to 3 places (fractions).
func fracDist(v []float64) Dist {
	d := dist(v)
	if d.N == 0 {
		return d
	}
	sort.Float64s(v)
	s := 0.0
	for _, x := range v {
		s += x
	}
	d.Mean, d.P10, d.P50, d.P90, d.Max = r3(s/float64(len(v))), r3(percentile(v, 10)), r3(percentile(v, 50)), r3(percentile(v, 90)), r3(v[len(v)-1])
	if d.P99 != 0 {
		d.P99 = r3(percentile(v, 99))
	}
	return d
}

func r1(x float64) float64 { return math.Round(x*10) / 10 }
func r3(x float64) float64 { return math.Round(x*1000) / 1000 }

// percentile: linear between closest ranks (p in 0..100).
func percentile(v []float64, p float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s) == 1 {
		return s[0]
	}
	x := p / 100 * float64(len(s)-1)
	i := int(math.Floor(x))
	if i >= len(s)-1 {
		return s[len(s)-1]
	}
	return s[i] + (x-float64(i))*(s[i+1]-s[i])
}

// HealRules: how the numbers were made, written into the file.
var HealRules = []string{
	"Kills only (ENCOUNTER_END success 1); a fight in both the live folder and the archive is counted once (start time + encounter ID).",
	"Members: the encounter's COMBATANT_INFO players. Tank: the member enemy melee (SWING_DAMAGE) hit hardest; group: every other member.",
	"Intake: damage from creatures (swing, ranged, spell, periodic, damage shield, split) and the world (environmental) to members: amount less overkill plus the absorbed part; a full absorb (MISSED ABSORB) counts its amount.",
	"Healing received: SPELL_HEAL and SPELL_PERIODIC_HEAL amount less overhealing, plus SPELL_ABSORBED amounts credited to the shield's caster.",
	"Healers: members whose effective healing on other members is at least 20% of all members' effective healing on others.",
	"Mana: a healer's power type 0 in any advanced block that describes the healer; spent = the logged cost of its SPELL_CAST_SUCCESS events.",
	"Fight length: ENCOUNTER_END's fight time. Windows: 1 s bins, every 5 s window at 1 s steps. Curve: ten equal parts of each kill.",
}

// AggregateHealing: the kills among fights (deduplicated) per boss, in encounter ID order, and pooled.
func AggregateHealing(fights []*HealFight, prov Provenance) HealDemand {
	kills := Kills(fights)
	byBoss := map[int][]*HealFight{}
	var ids []int
	for _, f := range kills {
		if byBoss[f.EncounterID] == nil {
			ids = append(ids, f.EncounterID)
		}
		byBoss[f.EncounterID] = append(byBoss[f.EncounterID], f)
	}
	sort.Ints(ids)
	d := HealDemand{Schema: 1, Provenance: prov, Rules: HealRules}
	for _, id := range ids {
		b := healBoss(byBoss[id])
		b.EncounterID, b.Boss = id, byBoss[id][0].Boss
		d.Bosses = append(d.Bosses, b)
	}
	d.Pooled = healBoss(kills)
	d.Pooled.Boss = "all"
	return d
}

func healBoss(kills []*HealFight) HealBoss {
	b := HealBoss{Kills: len(kills), HealersPerKill: map[int]int{}, Profiles: map[string]HealProfile{}}
	var secs []float64
	for _, f := range kills {
		secs = append(secs, f.Seconds)
		b.HealersPerKill[len(f.Healers)]++
	}
	b.FightSeconds = dist(secs)
	for p, name := range ProfileNames {
		b.Profiles[name] = healProfile(kills, p)
	}
	b.Healers = healerStats(kills)
	return b
}

func healProfile(kills []*HealFight, p int) HealProfile {
	var members, dtps, perHealer, windows, biggest, maxHP, eff []float64
	curve := make([]float64, 10)
	var effSum, overSum, fromHealers float64
	n := 0
	for _, f := range kills {
		pf := f.Profiles[p]
		if f.Seconds <= 0 {
			continue
		}
		n++
		members = append(members, float64(pf.Members))
		taken := pf.Taken()
		dtps = append(dtps, taken/f.Seconds)
		if len(f.Healers) > 0 {
			perHealer = append(perHealer, taken/f.Seconds/float64(len(f.Healers)))
		}
		bins := make([]float64, int(math.Ceil(f.Seconds)))
		big := 0.0
		for _, h := range pf.Hits {
			i := min(max(int(h.T), 0), len(bins)-1)
			bins[i] += h.Amount
			big = max(big, h.Amount)
			c := min(max(int(h.T/f.Seconds*10), 0), 9)
			curve[c] += h.Amount / (f.Seconds / 10)
		}
		biggest = append(biggest, big)
		for i := 0; i+5 <= len(bins); i++ {
			s := 0.0
			for _, x := range bins[i : i+5] {
				s += x
			}
			windows = append(windows, s/5)
		}
		for _, hp := range pf.MaxHealth {
			if hp > 0 {
				maxHP = append(maxHP, hp)
			}
		}
		eff = append(eff, pf.Effective/f.Seconds)
		effSum += pf.Effective
		overSum += pf.Overheal
		fromHealers += pf.FromHealers
	}
	out := HealProfile{Members: dist(members), DTPS: dist(dtps), DTPSPerHealer: dist(perHealer), Window5s: dist(windows),
		BiggestHit: dist(biggest), MaxHealth: dist(maxHP), EffectiveHPS: dist(eff)}
	if n > 0 {
		for i := range curve {
			curve[i] = r1(curve[i] / float64(n))
		}
		out.Curve = curve
	}
	if effSum+overSum > 0 {
		out.OverhealFrac = r3(overSum / (effSum + overSum))
	}
	if effSum > 0 {
		out.HealersFrac = r3(fromHealers / effSum)
	}
	return out
}

func healerStats(kills []*HealFight) HealerStats {
	var s HealerStats
	var eff, start, end, low, mx, spent, hpm []float64
	var tank, all, over float64
	for _, f := range kills {
		for _, h := range f.Healers {
			s.Count++
			e := h.Effective[ProfileTank] + h.Effective[ProfileGroup]
			tank += h.Effective[ProfileTank]
			all += e
			over += h.Overheal[ProfileTank] + h.Overheal[ProfileGroup]
			if f.Seconds > 0 {
				eff = append(eff, e/f.Seconds)
			}
			if !h.manaSeen && h.ManaMax == 0 {
				s.NoManaReading++
				continue
			}
			start, end, low, mx = append(start, h.ManaStart), append(end, h.ManaEnd), append(low, h.ManaMin), append(mx, h.ManaMax)
			if h.ManaEnd < 0.1 {
				s.EndedBelow10Pct++
			}
			if f.Seconds > 0 {
				spent = append(spent, h.ManaSpent/f.Seconds)
			}
			if h.ManaSpent > 0 {
				hpm = append(hpm, e/h.ManaSpent)
			}
		}
	}
	s.EffectiveHPS, s.ManaSpentPerSec, s.HealingPerMana, s.ManaMax = dist(eff), dist(spent), fracDist(hpm), dist(mx)
	s.ManaStart, s.ManaEnd, s.ManaMin = fracDist(start), fracDist(end), fracDist(low)
	if all > 0 {
		s.TankShare = r3(tank / all)
	}
	if all+over > 0 {
		s.OverhealFrac = r3(over / (all + over))
	}
	return s
}
