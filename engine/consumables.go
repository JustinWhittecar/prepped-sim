package engine

import (
	"fmt"
	"math"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/rounds"
	"github.com/wowsims/forever/sim/core/simsignals"
	googleProto "google.golang.org/protobuf/proto"
)

// maxIterations: the cap per lane, as upstream's bulk ranking (BulkRankingMaxIterations).
const maxIterations = 40000

// RaceWithout (spec §5 step 7): set with enchants and the full consumable plan (lane 0) against the same set without
// each of drop's consumables (lane i+1 without drop[i]). Bulk varies gear only, so this runs its own lanes on
// upstream's lane runner: every lane at the same seeds, from 1000 iterations until each lane's 95% ± is within
// Precision percent of its mean (the single sim's rule, as bulk's shown rows finish), capped at 40000. Each is then
// compared to lane 0 by paired differences.
func (r *Racer) RaceWithout(set search.Set, enchants search.Enchants, drop []int) []search.Result {
	if len(drop) == 0 {
		return nil
	}
	values := r.lanes(set, enchants, drop)
	out := make([]search.Result, len(drop))
	for i := range drop {
		var d rounds.Sums
		d.AddDifferences(values[i+1], values[0])
		out[i] = search.Result{Set: set, Delta: d.Mean(), PairedErr: d.Stdev() / math.Sqrt(float64(d.N))}
	}
	return out
}

// DPS: set with enchants and the full consumable plan, run alone by RaceWithout's rule (its lane 0).
func (r *Racer) DPS(set search.Set, enchants search.Enchants) float64 {
	r.lanes(set, enchants, nil)
	return r.BaselineDPS
}

// lanes: each lane's per-iteration DPS, lane 0 with the full plan and lane i+1 without drop[i], all at the same
// seeds; sets BaselineDPS to lane 0's mean.
func (r *Racer) lanes(set search.Set, enchants search.Enchants, drop []int) [][]float64 {
	base, err := profile.Build(r.Player, set, enchants, r.Seed)
	if err != nil {
		panic(err)
	}
	base.SimOptions.SaveAllValues = true
	if r.Tank != nil {
		if err := r.Tank.Apply(base); err != nil {
			panic(err)
		}
	}
	lane := func(i int32) *proto.RaidSimRequest {
		req := googleProto.Clone(base).(*proto.RaidSimRequest)
		plan := r.Consumables
		if i > 0 {
			plan = without(plan, drop[i-1])
		}
		req.Raid.Parties[0].Players[0].Consumables, _ = profile.Consumes(plan, int32(set["main hand"]))
		return req
	}
	rule := &precisionRule{values: make([][]float64, len(drop)+1), targetPct: r.Precision, tank: r.Tank != nil}
	if e := core.RunLanes(core.RunLanesOptions[[]float64]{
		LaneCount: int32(len(drop) + 1), LaneRequest: lane, MaxIterations: maxIterations,
		Workers: core.SimWorkers(base.SimOptions), Rule: rule, Signals: simsignals.CreateSignals(),
	}); e != nil {
		panic(fmt.Sprintf("consumable race failed: %s", e.Message))
	}
	r.Sims.Add(1)
	var b rounds.Sums
	for _, v := range rule.values[0] {
		b.Add(v)
	}
	r.BaselineDPS = b.Mean()
	return rule.values
}

// without: the plan with every row of the consumable taken out.
func without(plan []profile.Consumable, id int) []profile.Consumable {
	var out []profile.Consumable
	for _, c := range plan {
		if c.ID != id {
			out = append(out, c)
		}
	}
	return out
}

// precisionRule keeps every lane's per-iteration DPS and runs all lanes together until each one's 95% ± is within
// targetPct percent of its mean, and at least rounds.FloorIterations.
type precisionRule struct {
	values    [][]float64
	targetPct float64
	tank      bool // read the tank's score, -TMI on TMIScale (tank.go), instead of DPS
}

func (p *precisionRule) Extract(_ int32, result *proto.RaidSimResult) []float64 {
	if p.tank {
		tmi := result.RaidMetrics.Parties[0].Players[0].Tmi.AllValues
		score := make([]float64, len(tmi))
		for i, v := range tmi {
			score[i] = -v * TMIScale
		}
		return score
	}
	return result.RaidMetrics.Dps.AllValues
}

func (p *precisionRule) Decide(_ int32, live []int32, blocks [][]float64) rounds.Decision {
	done := true
	for i, lane := range live {
		p.values[lane] = append(p.values[lane], blocks[i]...)
		var s rounds.Sums
		for _, v := range p.values[lane] {
			s.Add(v)
		}
		if s.N < rounds.FloorIterations || s.HalfWidth(rounds.Z95) > p.targetPct/100*math.Abs(s.Mean()) {
			done = false
		}
	}
	return rounds.Decision{End: done}
}
