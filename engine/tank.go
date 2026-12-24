package engine

import (
	"fmt"
	"math"
	"sort"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/rounds"
	"github.com/wowsims/forever/sim/core/simsignals"
)

// Tank mode (spec §6, milestone 4): with Racer.Tank set, every race ranks by TMI among sets at or above the threat
// floor. Upstream's bulk ranks on raid DPS only (ranking.go's Extract), so tank races run their own lanes on
// upstream's lane runner, every lane at the same seeds, and compare each challenger with the baseline by paired
// differences of the tank's per-iteration TMI, as the bulk ranking does with DPS.
//
// The search reads every Delta as "higher is better", so in tank mode a set's score is -TMI: Delta is the
// baseline's TMI minus the challenger's (positive: the challenger takes less damage), PairedErr that difference's
// standard error, and the search's tie rule (TieSE paired SE, MinWin) applies to it unchanged. BaselineDPS and DPS
// hold the score too: the set's TMI is its negative.
//
// The floor: a set whose mean TPS is under Tank.Floor is below it. A challenger below it against a baseline at or
// above it loses by search.BelowFloor; one at or above it against a baseline below it wins by as much. Two sets
// both below it are compared by TPS (paired, threat first) until one clears it.

// TMIScale: TMI is read on SimulationCraft's scale, upstream's ×1000 (upstream's calculateTMI returns 10 ln(mean
// e^(10 x)) over 6-second windows of net damage x as a share of max health, where SimulationCraft's is 10000 ln(...)).
// About 1000 per 1% of max health lost net in a bad window. Upstream's own figures (around 2) would put every
// difference inside the search's MinWin and emit's 0.1 rounding.
const TMIScale = 1000

// tankBlock: one lane's block: per-iteration score (-TMI) and TPS.
type tankBlock struct{ score, tps []float64 }

// tankRule runs the lanes from rounds.FloorIterations until each challenger's paired difference from the baseline is
// settled (TieSE paired SE apart) or measured to the tie margin (its 95% ± within the precision's share of the
// baseline's TMI, or MinWin), or the cap. A challenger leaves the race when its own is (owner 2026-12-22: until then
// every lane ran as long as the closest one), so it holds fewer iterations than the baseline: its first ones, paired.
type tankRule struct {
	score, tps [][]float64
	targetPct  float64
	// base: the baseline's score sums; diffs: each challenger's paired difference sums. Folded block by block, in the
	// order the values are kept, so they are the sums over all of them to the bit.
	base  rounds.Sums
	diffs []rounds.Sums
}

func (t *tankRule) Extract(_ int32, result *proto.RaidSimResult) tankBlock {
	p := result.RaidMetrics.Parties[0].Players[0]
	score := make([]float64, len(p.Tmi.AllValues))
	for i, v := range p.Tmi.AllValues {
		score[i] = -v * TMIScale
	}
	return tankBlock{score: score, tps: p.Threat.AllValues}
}

func (t *tankRule) Decide(_ int32, live []int32, blocks []tankBlock) rounds.Decision {
	var leave []int32
	if t.diffs == nil {
		t.diffs = make([]rounds.Sums, len(t.score))
	}
	for i, lane := range live { // blocks[0] is the baseline's: it never leaves
		if lane == 0 {
			for _, v := range blocks[i].score {
				t.base.Add(v)
			}
		} else {
			t.diffs[lane].AddDifferences(blocks[i].score, blocks[0].score)
		}
		t.score[lane] = append(t.score[lane], blocks[i].score...)
		t.tps[lane] = append(t.tps[lane], blocks[i].tps...)
	}
	n := len(t.score[0])
	if n < rounds.FloorIterations {
		return rounds.Decision{}
	}
	margin := max(t.targetPct/100*math.Abs(t.base.Mean()), search.MinWin)
	challengers := 0
	for _, lane := range live { // ascending, as Leave must be
		if lane == 0 {
			continue
		}
		challengers++
		d := t.diffs[lane]
		se := d.Stdev() / math.Sqrt(float64(d.N))
		if math.Abs(d.Mean()) > search.TieSE*se || rounds.Z95*se <= margin {
			leave = append(leave, lane)
		}
	}
	if len(leave) == challengers {
		return rounds.Decision{End: true}
	}
	return rounds.Decision{Leave: leave}
}

// tankLanes: every lane's per-iteration score and TPS, lane 0 the baseline; reqs[i] builds lane i's request.
func (r *Racer) tankLanes(reqs func(lane int32) *proto.RaidSimRequest, lanes int) ([][]float64, [][]float64) {
	rule := &tankRule{score: make([][]float64, lanes), tps: make([][]float64, lanes), targetPct: r.precision()}
	first := reqs(0)
	if e := core.RunLanes(core.RunLanesOptions[tankBlock]{
		LaneCount: int32(lanes), LaneRequest: reqs, MaxIterations: maxIterations,
		Workers: core.SimWorkers(first.SimOptions), Rule: rule, Signals: simsignals.CreateSignals(),
	}); e != nil {
		panic(fmt.Sprintf("tank race failed: %s", e.Message))
	}
	r.Sims.Add(1)
	return rule.score, rule.tps
}

// tankRequest: set wearing enchants as the tank profile's request.
func (r *Racer) tankRequest(set search.Set, enchants search.Enchants) *proto.RaidSimRequest {
	req, err := profile.Build(r.Player, set, enchants, r.Seed)
	if err != nil {
		panic(err)
	}
	if err := r.Tank.Apply(req); err != nil {
		panic(err)
	}
	req.SimOptions.SaveAllValues = true
	req.Raid.Parties[0].Players[0].Consumables, _ = profile.Consumes(r.Consumables, int32(set["main hand"]), int32(set["off hand"]))
	return req
}

// raceTank: race's tank mode (see above).
func (r *Racer) raceTank(baseline search.Set, baseEnchants search.Enchants, challengers []search.Set, enchants []search.Enchants, top int) []search.Result {
	reqs := func(lane int32) *proto.RaidSimRequest {
		if lane == 0 {
			return r.tankRequest(baseline, baseEnchants)
		}
		return r.tankRequest(challengers[lane-1], enchants[lane-1])
	}
	score, tps := r.tankLanes(reqs, len(challengers)+1)
	var b rounds.Sums
	for _, v := range score[0] {
		b.Add(v)
	}
	r.BaselineDPS = b.Mean()
	r.BaselineTPS = mean(tps[0])
	out := make([]search.Result, len(challengers))
	for i := range challengers {
		out[i] = r.tankResult(challengers[i], score[0], score[i+1], tps[0], tps[i+1])
	}
	if top > 0 {
		sort.SliceStable(out, func(a, b int) bool { return out[a].Delta > out[b].Delta })
		return out[:min(top, len(out))]
	}
	return out
}

// tankResult: one challenger against the baseline, with the floor (see above), over the iterations the challenger ran.
func (r *Racer) tankResult(set search.Set, baseScore, score, baseTPS, tps []float64) search.Result {
	baseScore, baseTPS = baseScore[:len(score)], baseTPS[:len(tps)]
	paired := func(a, b []float64) (float64, float64) {
		var d rounds.Sums
		d.AddDifferences(a, b)
		return d.Mean(), d.Stdev() / math.Sqrt(float64(d.N))
	}
	baseOK, ok := mean(baseTPS) >= r.Tank.Floor, mean(tps) >= r.Tank.Floor
	switch {
	case baseOK && !ok:
		return search.Result{Set: set, Delta: -search.BelowFloor}
	case !baseOK && ok:
		return search.Result{Set: set, Delta: search.BelowFloor}
	case !baseOK && !ok:
		d, se := paired(tps, baseTPS)
		return search.Result{Set: set, Delta: d, PairedErr: se}
	}
	d, se := paired(score, baseScore)
	return search.Result{Set: set, Delta: d, PairedErr: se}
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// TankFigures: set wearing enchants alone, in tank mode: its mean TMI and TPS.
func (r *Racer) TankFigures(set search.Set, enchants search.Enchants) (tmi, tps float64) {
	score, t := r.tankLanes(func(int32) *proto.RaidSimRequest { return r.tankRequest(set, enchants) }, 1)
	return -mean(score[0]), mean(t[0])
}
