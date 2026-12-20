package tanklog

import (
	"math"
	"sort"
	"time"
)

// Pull margins (owner, 2026-12-07): a player pulls the boss off its tank past 110% of the tank's threat in melee
// range and 130% at range. The threat a tank needs to hold the boss is each player's threat over their margin.
const (
	MeleeMargin  = 1.1
	RangedMargin = 1.3
)

// Calibration: what calibration/*.json holds. Aggregates only, by design: kill counts, dates, per-boss
// distributions over kills or hits. Nothing in it names or singles out a player.
type Calibration struct {
	Source Source `json:"source"`
	Threat Threat `json:"threat"`
	Bosses []Boss `json:"bosses"`
}

type Source struct {
	Logs  string `json:"logs"`
	Files int    `json:"files"` // log files that held at least one of the kills (copies included)
	Kills int    `json:"kills"` // distinct kills (a pull logged in two files counts once)
	From  string `json:"from"`  // the first kill's date
	To    string `json:"to"`    // the last kill's date
	Tool  string `json:"tool"`
}

// Dist: a distribution's summary.
type Dist struct {
	N     int     `json:"n"`
	Mean  float64 `json:"mean"`
	Stdev float64 `json:"stdev"`
	P10   float64 `json:"p10"`
	P50   float64 `json:"p50"`
	P90   float64 `json:"p90"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

// Threat: the threat floor (spec §6, owner 2026-12-07): the threat per second a tank needs to stay ahead of the top
// DPS in the logs, at the pull margins, counting one threat per point of damage (no class threat modifiers, which
// only lower a DPS's threat: the floor is on the safe side).
type Threat struct {
	Rule         string  `json:"rule"`
	MeleeMargin  float64 `json:"melee_margin"`
	RangedMargin float64 `json:"ranged_margin"`
	PerKill      Dist    `json:"per_kill"` // each kill's floor: max over its other players of their DPS on the boss over their margin
	Floor        float64 `json:"floor_tps"`
}

type Boss struct {
	Encounter   int                `json:"encounter"`
	Name        string             `json:"name"`
	Level       int                `json:"level"`
	Kills       int                `json:"kills"`
	Seconds     Dist               `json:"kill_seconds"`
	TankClasses map[string]int     `json:"tank_classes"` // kills by the tank's class
	TankShare   Dist               `json:"tank_share"`   // per kill: the tank's share of the boss's melee attempts
	Melee       Melee              `json:"melee"`
	Spells      []SpellAgg         `json:"spells"` // on the tank, most damage first
	Tank        TankAgg            `json:"tank"`   // every kill's tank
	TankByClass map[string]TankAgg `json:"tank_by_class"`
	TopDPS      Dist               `json:"top_dps"`        // per kill: the highest other player's DPS on the boss
	TopMelee    float64            `json:"top_dps_melee"`  // share of kills whose top DPS was melee
	Floor       Dist               `json:"floor_per_kill"` // per kill: the threat floor (Threat.PerKill for this boss)
}

// Melee: the boss's melee attempts on its tank, pooled over kills.
type Melee struct {
	Attempts          int                `json:"attempts"`
	AttemptsPerSecond float64            `json:"attempts_per_second"` // attempts on the tank over the kills' total time
	SwingSeconds      float64            `json:"swing_seconds"`       // 1 / attempts_per_second: the effective swing timer on the tank
	GapP50            float64            `json:"gap_p50_seconds"`     // the median time between two attempts on the tank
	School            int                `json:"school"`              // the landed hits' school (1 physical, 4 fire, ...)
	Outcomes          map[string]float64 `json:"outcomes"`            // share of attempts
	Base              Dist               `json:"base"`                // landed hits' damage before armor, block and the outcome
	BossAP            Dist               `json:"boss_ap"`             // the boss's attack power at its landed hits (debuffs in)
	TakenPerSecond    float64            `json:"taken_per_second"`    // what the tank lost to it (absorbs in), over total time
	BasePerSecond     float64            `json:"base_per_second"`     // landed hits' base, over total time
}

// SpellAgg: one boss spell on the tank, pooled over kills.
type SpellAgg struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	School         int     `json:"school"`
	Attempts       int     `json:"attempts"`
	Hits           int     `json:"hits"`
	Base           Dist    `json:"base"` // landed hits' damage before mitigation
	TakenPerSecond float64 `json:"taken_per_second"`
	BasePerSecond  float64 `json:"base_per_second"`
}

// TankAgg: the tanks of one class, per kill.
type TankAgg struct {
	Kills           int  `json:"kills"`
	Armor           Dist `json:"armor"`             // per kill, the median logged armor
	TakenPerSecond  Dist `json:"taken_per_second"`  // per kill, the tank's damage taken from the boss (absorbs in)
	HealedPerSecond Dist `json:"healed_per_second"` // per kill, the healing it took (overheal out, absorbs in)
	// ArmorCheck: on the boss's plain physical hits (no crit, crush or block), the reduction the log shows (1 -
	// taken/base) against the armor formula at the kill's median armor (ArmorReduction). Means over hits.
	ArmorCheck *ArmorCheck `json:"armor_check,omitempty"`
}

type ArmorCheck struct {
	Hits    int     `json:"hits"`
	Logged  float64 `json:"logged_reduction"`
	Formula float64 `json:"formula_reduction"`
}

// ArmorReduction: physical damage reduction from armor against an attacker of level, as upstream computes it
// (sim/core/spell_resistances.go: A / (A + 400 + 85 L) at every level, at most 75%). Classic's own formula above
// level 59 (A / (A + 467.5 L - 22167.5)) reduces less; the UBRS logs side with upstream's (calibration armor_check).
func ArmorReduction(armor float64, level int) float64 {
	k := 400 + 85*float64(level)
	return min(0.75, max(0, armor/(armor+k)))
}

// Calibrate aggregates kills (deduplicated by Key; the first copy wins) by boss, in the order of order, with the
// floor rule applied over every kill. files: the log files read that held kills.
func Calibrate(kills []*Kill, order []int, files int, logs string) Calibration {
	seen := map[string]bool{}
	byEnc := map[int][]*Kill{}
	var all []*Kill
	for _, k := range kills {
		if seen[k.Key] {
			continue
		}
		seen[k.Key] = true
		byEnc[k.Encounter] = append(byEnc[k.Encounter], k)
		all = append(all, k)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	c := Calibration{Source: Source{Logs: logs, Files: files, Kills: len(all), Tool: "cmd/calibrate"}}
	if len(all) > 0 {
		c.Source.From = all[0].Start.Format(time.DateOnly)
		c.Source.To = all[len(all)-1].Start.Format(time.DateOnly)
	}
	var floors []float64
	for _, enc := range order {
		ks := byEnc[enc]
		if len(ks) == 0 {
			continue
		}
		b := boss(ks)
		c.Bosses = append(c.Bosses, b)
		for _, k := range ks {
			floors = append(floors, floor(k))
		}
	}
	c.Threat = ThreatFrom(floors)
	return c
}

// ThreatFrom: the threat block for these per-kill floors: their distribution, and the floor at its 90th percentile.
func ThreatFrom(floors []float64) Threat {
	t := Threat{
		Rule: "each kill's floor is the most threat per second any other player made on the boss (1 threat per damage) over " +
			"their pull margin (110% melee, 130% ranged); floor_tps is the 90th percentile of the kills' floors",
		MeleeMargin: MeleeMargin, RangedMargin: RangedMargin, PerKill: dist(floors),
	}
	t.Floor = round(t.PerKill.P90, 1)
	return t
}

// Margin: a player's pull margin.
func Margin(melee bool) float64 {
	if melee {
		return MeleeMargin
	}
	return RangedMargin
}

// floor: the threat per second the kill's tank needed to keep every other player under their pull margin.
func floor(k *Kill) float64 {
	f := 0.0
	for _, d := range k.DPS {
		f = max(f, d.PerSecond/Margin(d.Melee))
	}
	return f
}

func boss(ks []*Kill) Boss {
	b := Boss{Encounter: ks[0].Encounter, Name: ks[0].Boss, Kills: len(ks), TankClasses: map[string]int{}}
	var secs, shares, top, floors []float64
	type tanks struct {
		armor, taken, healed []float64
		chk                  ArmorCheck
	}
	byClass := map[string]*tanks{}
	all := &tanks{}
	var total float64
	m := Melee{Outcomes: map[string]float64{}}
	var base, ap, gaps []float64
	var mTaken, mBase float64
	schools := map[int]int{}
	spells := map[int]*SpellAgg{}
	spellBase := map[int][]float64{}
	melee := 0
	for _, k := range ks {
		b.Level = max(b.Level, k.BossLevel)
		secs = append(secs, k.Seconds)
		shares = append(shares, k.TankShare)
		total += k.Seconds
		b.TankClasses[k.TankClass]++
		if len(k.DPS) > 0 {
			top = append(top, k.DPS[0].PerSecond)
			if k.DPS[0].Melee {
				melee++
			}
		}
		floors = append(floors, floor(k))
		cl := byClass[k.TankClass]
		if cl == nil {
			cl = &tanks{}
			byClass[k.TankClass] = cl
		}
		killTaken := 0.0
		medArmor := 0.0
		if len(k.TankArmor) > 0 {
			a := make([]float64, len(k.TankArmor))
			for i, v := range k.TankArmor {
				a[i] = float64(v)
			}
			medArmor = quantile(a, 0.5)
			cl.armor = append(cl.armor, medArmor)
			all.armor = append(all.armor, medArmor)
		}
		for _, s := range k.Swings {
			m.Attempts++
			m.Outcomes[s.Outcome]++
			switch s.Outcome {
			case Hit, Crit, Crush:
				base = append(base, float64(s.Base))
				ap = append(ap, float64(s.BossAP))
				mBase += float64(s.Base)
				schools[s.School]++
				if s.Outcome == Hit && s.School == 1 && s.Blocked == 0 && s.Base > 0 && medArmor > 0 {
					for _, t := range []*tanks{cl, all} {
						t.chk.Hits++
						t.chk.Logged += 1 - float64(s.Taken)/float64(s.Base)
						t.chk.Formula += ArmorReduction(medArmor, k.BossLevel)
					}
				}
			}
			mTaken += float64(s.Taken)
			killTaken += float64(s.Taken)
		}
		gaps = append(gaps, k.SwingGaps...)
		for _, s := range k.Spells {
			a, ok := spells[s.ID]
			if !ok {
				a = &SpellAgg{ID: s.ID, Name: s.Name, School: s.School}
				spells[s.ID] = a
			}
			a.Attempts++
			if s.Hit {
				a.Hits++
				spellBase[s.ID] = append(spellBase[s.ID], float64(s.Base))
				a.BasePerSecond += float64(s.Base)
				a.TakenPerSecond += float64(s.Taken)
				killTaken += float64(s.Taken)
			}
		}
		for _, t := range []*tanks{cl, all} {
			t.taken = append(t.taken, killTaken/k.Seconds)
			t.healed = append(t.healed, k.Healed/k.Seconds)
		}
	}
	b.Seconds, b.TankShare, b.TopDPS, b.Floor = dist(secs), dist(shares), dist(top), dist(floors)
	b.TopMelee = round(float64(melee)/float64(len(ks)), 3)
	for o, n := range m.Outcomes {
		m.Outcomes[o] = round(n/float64(m.Attempts), 4)
	}
	m.AttemptsPerSecond = round(float64(m.Attempts)/total, 4)
	if m.Attempts > 0 {
		m.SwingSeconds = round(total/float64(m.Attempts), 3)
	}
	m.GapP50 = round(quantile(gaps, 0.5), 3)
	m.Base, m.BossAP = dist(base), dist(ap)
	m.TakenPerSecond, m.BasePerSecond = round(mTaken/total, 1), round(mBase/total, 1)
	most := 0
	for s, n := range schools {
		if n > most || n == most && s < m.School {
			m.School, most = s, n
		}
	}
	b.Melee = m
	for id, a := range spells {
		a.Base = dist(spellBase[id])
		a.TakenPerSecond = round(a.TakenPerSecond/total, 1)
		a.BasePerSecond = round(a.BasePerSecond/total, 1)
		b.Spells = append(b.Spells, *a)
	}
	sort.Slice(b.Spells, func(i, j int) bool {
		if b.Spells[i].TakenPerSecond != b.Spells[j].TakenPerSecond {
			return b.Spells[i].TakenPerSecond > b.Spells[j].TakenPerSecond
		}
		return b.Spells[i].ID < b.Spells[j].ID
	})
	agg := func(t *tanks) TankAgg {
		a := TankAgg{Kills: len(t.taken), Armor: dist(t.armor), TakenPerSecond: dist(t.taken), HealedPerSecond: dist(t.healed)}
		if t.chk.Hits > 0 {
			a.ArmorCheck = &ArmorCheck{Hits: t.chk.Hits, Logged: round(t.chk.Logged/float64(t.chk.Hits), 4), Formula: round(t.chk.Formula/float64(t.chk.Hits), 4)}
		}
		return a
	}
	b.Tank = agg(all)
	b.TankByClass = map[string]TankAgg{}
	for name, t := range byClass {
		b.TankByClass[name] = agg(t)
	}
	return b
}

func dist(v []float64) Dist {
	if len(v) == 0 {
		return Dist{}
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	var sum, sq float64
	for _, x := range s {
		sum += x
	}
	mean := sum / float64(len(s))
	for _, x := range s {
		sq += (x - mean) * (x - mean)
	}
	sd := 0.0
	if len(s) > 1 {
		sd = math.Sqrt(sq / float64(len(s)-1))
	}
	return Dist{N: len(s), Mean: round(mean, 2), Stdev: round(sd, 2), P10: round(quantile(s, 0.1), 2),
		P50: round(quantile(s, 0.5), 2), P90: round(quantile(s, 0.9), 2), Min: round(s[0], 2), Max: round(s[len(s)-1], 2)}
}

// quantile: linear interpolation between order statistics (type 7).
func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	h := q * float64(len(s)-1)
	lo := math.Floor(h)
	if int(lo)+1 >= len(s) {
		return s[len(s)-1]
	}
	return s[int(lo)] + (h-lo)*(s[int(lo)+1]-s[int(lo)])
}

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}
