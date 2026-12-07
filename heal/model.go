// Package heal ranks healer sets (spec §6, milestone 5): effective healing per second against a healing-demand
// profile measured from logs (calibration.HealDemand), among sets that last the fight on mana.
//
// Upstream (wowsims/forever v1.0.30) can't sim healing against demand: its healing targets are target dummies with
// no health bar, which take no damage, so every heal lands in full and HPS is raw healing (overhealing can't
// exist), and sim/core/bulk ranks on raid DPS only. So the demand is applied here, after the sim, by a model:
//   - the sim casts upstream's healing rotation for the fight's length and reports raw HPS, mana spent and mana
//     gained; raw healing per mana is raw healing over mana spent;
//   - a set lasts when the mana it has over the fight (maximum mana plus everything it gained) pays for the
//     demand's effective healing at the profile's observed overhealing;
//   - its effective HPS is the demand, or what it casts at that overhealing if that is less.
//
// The rotation is upstream's fixed one (it does not downrank to the demand), so healing per mana is the rotation's,
// not a real healer's.
package heal

import "math"

// SimOutput: what one set's sim measured, per iteration on average.
type SimOutput struct {
	RawHPS        float64   // healing done over the fight, raw (upstream has no overhealing)
	ManaSpent     float64   // per iteration
	ManaAvailable float64   // maximum mana plus every mana gain, per iteration
	Seconds       float64   // fight length
	PerIteration  []float64 // raw HPS of each iteration, in seed order (paired across sets)
}

// Demand: one profile's healing need on one boss (or pooled).
type Demand struct {
	Boss     string
	Profile  string
	HPS      float64 // effective healing needed per second: the profile's intake (DTPS)
	Seconds  float64 // fight length
	Overheal float64 // observed overhealing fraction on the profile
	Targets  int     // members the profile heals
	Pct      float64 // which percentile of kills HPS is
}

// Verdict: a set against a demand.
type Verdict struct {
	Lasts      bool
	Effective  float64 // HPS that counts: min(demand, raw × (1 − overheal))
	ManaNeeded float64 // to heal the demand for the whole fight
	ManaLeft   float64 // fraction of the available mana left at the end when healing the demand (negative: short)
	HPM        float64 // raw healing per mana
}

// Judge: whether out's set lasts the fight at d, and its effective HPS.
func Judge(out SimOutput, d Demand) Verdict {
	v := Verdict{Effective: math.Min(d.HPS, out.RawHPS*(1-d.Overheal))}
	if out.ManaSpent > 0 {
		v.HPM = out.RawHPS * out.Seconds / out.ManaSpent
	}
	if v.HPM <= 0 || d.Overheal >= 1 {
		return v
	}
	v.ManaNeeded = d.HPS * d.Seconds / (v.HPM * (1 - d.Overheal))
	if out.ManaAvailable > 0 {
		v.ManaLeft = (out.ManaAvailable - v.ManaNeeded) / out.ManaAvailable
	}
	v.Lasts = v.ManaNeeded <= out.ManaAvailable
	return v
}

// Objective: what a set is ranked on.
type Objective int

const (
	// CapThenHeadroom: spec §6's rule (user 2026-12-07). Sets that last and cover the demand come first, ordered by
	// headroom; the rest after, ordered by capped effective HPS (Compare).
	CapThenHeadroom Objective = iota
	// Effective: effective HPS capped at the demand alone. Two sets that both cover it tie.
	Effective
	// Headroom: effective HPS uncapped, raw × (1 − overheal), alone: how much more a set could heal.
	Headroom
)

// Scores: each iteration's score of out's set at d, in seed order. A set that doesn't last scores what its mana
// pays for in every iteration (below the demand by Judge's rule), so it loses to any set that lasts.
func Scores(out SimOutput, d Demand, obj Objective) []float64 {
	v := Judge(out, d)
	s := make([]float64, len(out.PerIteration))
	for i, raw := range out.PerIteration {
		e := raw * (1 - d.Overheal)
		if obj != Headroom {
			e = math.Min(d.HPS, e)
		}
		if !v.Lasts && v.ManaNeeded > 0 {
			// Mana pays for this share of the demand.
			e = math.Min(e, d.HPS*out.ManaAvailable/v.ManaNeeded)
		}
		s[i] = e
	}
	return s
}

// Covers: whether out's set lasts the fight at d and covers its demand: its mean uncapped effective HPS reaches it.
func Covers(out SimOutput, d Demand) bool {
	return Judge(out, d).Lasts && out.RawHPS*(1-d.Overheal) >= d.HPS
}

// Compare (cap, then headroom; user 2026-12-07): challenger against baseline, seed by seed. When both cover the
// demand, headroom decides; otherwise capped effective HPS does, so a set that covers it beats one that doesn't by
// what the other falls short. The result is the deciding measure's paired difference and its standard error, which
// the search's tie rule (3 paired SE and 0.05) reads as it reads DPS.
func Compare(baseline, challenger SimOutput, d Demand) (delta, se float64) {
	obj := Effective
	if Covers(baseline, d) && Covers(challenger, d) {
		obj = Headroom
	}
	return paired(Scores(baseline, d, obj), Scores(challenger, d, obj))
}

// paired: the mean of b − a, seed by seed, and its standard error.
func paired(a, b []float64) (mean, se float64) {
	n := min(len(a), len(b))
	if n == 0 {
		return 0, 0
	}
	for i := 0; i < n; i++ {
		mean += b[i] - a[i]
	}
	mean /= float64(n)
	if n < 2 {
		return mean, 0
	}
	ss := 0.0
	for i := 0; i < n; i++ {
		x := b[i] - a[i] - mean
		ss += x * x
	}
	return mean, math.Sqrt(ss / float64(n-1) / float64(n))
}
