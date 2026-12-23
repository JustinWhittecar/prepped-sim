package engine

import (
	"fmt"
	"math"
	"slices"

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

// RacePlans (spec §5 step 7): set with enchants under each pair's two plans, each the full consumable plan without
// some IDs. Bulk varies gear only, so this runs its own lanes on upstream's lane runner: lane 0 the full plan, then
// one lane per distinct plan, every lane at the same seeds, from 1000 iterations until each lane's 95% ± is within
// Precision percent of its mean (the single sim's rule, as bulk's shown rows finish), capped at 40000. Each pair's
// With lane is then compared to its Without lane by paired differences.
func (r *Racer) RacePlans(set search.Set, enchants search.Enchants, pairs []search.PlanPair) []search.Result {
	if len(pairs) == 0 {
		return nil
	}
	var drops [][]int
	lane := func(drop []int) int {
		if len(drop) == 0 {
			return 0
		}
		for i, d := range drops {
			if slices.Equal(d, drop) {
				return i + 1
			}
		}
		drops = append(drops, drop)
		return len(drops)
	}
	with, without := make([]int, len(pairs)), make([]int, len(pairs))
	for i, p := range pairs {
		with[i], without[i] = lane(p.With), lane(p.Without)
	}
	values := r.lanes(set, enchants, drops)
	out := make([]search.Result, len(pairs))
	for i := range pairs {
		var d rounds.Sums
		d.AddDifferences(values[with[i]], values[without[i]])
		out[i] = search.Result{Set: set, Delta: d.Mean(), PairedErr: d.Stdev() / math.Sqrt(float64(d.N))}
	}
	return out
}

// DPS: set with enchants and the full consumable plan, run alone by RacePlans's rule (its lane 0).
func (r *Racer) DPS(set search.Set, enchants search.Enchants) float64 {
	r.lanes(set, enchants, nil)
	return r.BaselineDPS
}

// lanes: each lane's per-iteration DPS (tank mode: score), lane 0 with the full plan and lane i+1 without drops[i],
// all at the same seeds; sets BaselineDPS to lane 0's mean.
func (r *Racer) lanes(set search.Set, enchants search.Enchants, drops [][]int) [][]float64 {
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
			plan = without(plan, drops[i-1])
		}
		req.Raid.Parties[0].Players[0].Consumables, _ = profile.Consumes(plan, int32(set["main hand"]), int32(set["off hand"]))
		return req
	}
	rule := &precisionRule{values: make([][]float64, len(drops)+1), targetPct: r.precision(), tank: r.Tank != nil}
	if e := core.RunLanes(core.RunLanesOptions[[]float64]{
		LaneCount: int32(len(drops) + 1), LaneRequest: lane, MaxIterations: maxIterations,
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

// without: the plan with every row of the consumables in drop taken out.
func without(plan []profile.Consumable, drop []int) []profile.Consumable {
	var out []profile.Consumable
	for _, c := range plan {
		if !slices.Contains(drop, c.ID) {
			out = append(out, c)
		}
	}
	return out
}

// precisionRule keeps every lane's per-iteration DPS and runs all lanes together until each one's 95% ± is within
// targetPct percent of its mean, and at least rounds.FloorIterations.
type precisionRule struct {
	values    [][]float64
	sums      []rounds.Sums // each lane's, folded block by block in the order kept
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
	if p.sums == nil {
		p.sums = make([]rounds.Sums, len(p.values))
	}
	done := true
	for i, lane := range live {
		p.values[lane] = append(p.values[lane], blocks[i]...)
		s := &p.sums[lane]
		for _, v := range blocks[i] {
			s.Add(v)
		}
		if s.N < rounds.FloorIterations || s.HalfWidth(rounds.Z95) > p.targetPct/100*math.Abs(s.Mean()) {
			done = false
		}
	}
	return rounds.Decision{End: done}
}
