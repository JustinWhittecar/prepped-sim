package heal

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

func init() { sim.RegisterAll() }

// Racer is a search.Racer for healer sets: each set is one upstream sim of Iterations fights at Seed (iteration i
// is reseeded with Seed + i, so iteration i of two sets is paired), scored per iteration by the model against Demand
// (Scores), and challengers are compared to the baseline by paired differences (Compare under CapThenHeadroom,
// the default). Its Delta and PairedErr are in
// effective HPS, so search's tie rule (3 paired SE and 0.05) reads them as it reads DPS.
//
// Not upstream's bulk racing: bulk ranks on raid DPS only (ranking.go), which a healer doesn't do. So every set runs
// the full Iterations, with no early culling, and the search's exhaustive check is out of reach in cost (spec §5's
// 16k combinations × Iterations fights).
type Racer struct {
	Player      *proto.Player
	Consumables []profile.Consumable // Prepped's plan, fitted to each set's main hand; nil: the build's own
	Demand      Demand
	Objective   Objective
	Seed        int64
	Iterations  int
	Sims        atomic.Int64 // sims run, for the cost report
	// Memo: each set's sim output, read before simming and written after (memo.go); nil: one of the racer's own,
	// so a set is simmed once per process. A staged run shares one across its stages through memo files.
	Memo *Memo

	once sync.Once
}

// memo: r.Memo, made on first use when none was given.
func (r *Racer) memo() *Memo {
	r.once.Do(func() {
		if r.Memo == nil {
			r.Memo = NewMemo()
		}
	})
	return r.Memo
}

// dummies: the target dummies the profile heals: the tank profile one; the group profile its members less the
// healer.
func (r *Racer) dummies() int32 {
	if r.Demand.Profile == "group" {
		return int32(max(1, r.Demand.Targets-1))
	}
	return 1
}

// Request: the sim request for set wearing enchants against the demand: the reference raid's buffs (spec §4), the
// boss's median fight length with no variation, a boss that hits nobody, and target dummies for the members the
// profile heals (the tank profile one dummy; the group profile its members less the healer).
func (r *Racer) Request(set search.Set, enchants search.Enchants) (*proto.RaidSimRequest, error) {
	req, err := profile.Build(r.Player, set, enchants, r.Seed)
	if err != nil {
		return nil, err
	}
	p := req.Raid.Parties[0].Players[0]
	if r.Consumables != nil {
		p.Consumables, _ = profile.Consumes(r.Consumables, int32(set["main hand"]), int32(set["off hand"]))
	} else {
		p.Consumables = googleProto.Clone(r.Player.Consumables).(*proto.ConsumesSpec)
	}
	dummies := int(r.dummies())
	req.Raid.TargetDummies = int32(dummies)
	for len(req.Raid.Parties)*5 < 1+dummies {
		req.Raid.Parties = append(req.Raid.Parties, &proto.Party{})
	}
	req.Encounter.Duration = r.Demand.Seconds
	req.Encounter.DurationVariation = 0
	for _, t := range req.Encounter.Targets {
		t.MinBaseDamage = 0 // nobody tanks: the healer would be hit, and its health is no part of the model
	}
	req.SimOptions = &proto.SimOptions{RandomSeed: r.Seed, Iterations: int32(r.Iterations), SaveAllValues: true}
	return req, nil
}

// Run: set's sim output, once per set and enchants: later calls, and later stages through the memo, read it back.
func (r *Racer) Run(set search.Set, enchants search.Enchants) SimOutput {
	return r.memo().do(r.key(set, enchants), func() SimOutput { return r.sim(set, enchants) })
}

// sim: set's sim output, simmed.
func (r *Racer) sim(set search.Set, enchants search.Enchants) SimOutput {
	req, err := r.Request(set, enchants)
	if err != nil {
		panic(err)
	}
	stats := core.ComputeStats(&proto.ComputeStatsRequest{Raid: req.Raid, Encounter: req.Encounter})
	if stats.ErrorResult != "" {
		panic(fmt.Sprintf("stats: %s", stats.ErrorResult))
	}
	res := core.RunRaidSim(req)
	r.Sims.Add(1)
	if res.Error != nil {
		panic(fmt.Sprintf("healer sim failed: %s", res.Error.Message))
	}
	u := res.RaidMetrics.Parties[0].Players[0]
	n := float64(r.Iterations)
	out := SimOutput{
		RawHPS:        u.Hps.Avg,
		Seconds:       r.Demand.Seconds,
		PerIteration:  u.Hps.AllValues,
		ManaAvailable: stats.RaidStats.Parties[0].Players[0].FinalStats.Stats[proto.Stat_StatMana],
	}
	for _, m := range u.Resources {
		if m.Type != proto.ResourceType_ResourceTypeMana {
			continue
		}
		if m.Gain < 0 {
			out.ManaSpent -= m.Gain / n
		} else {
			out.ManaAvailable += m.ActualGain / n
		}
	}
	if len(out.PerIteration) != r.Iterations {
		panic(fmt.Sprintf("healer sim gave %d iteration values, want %d", len(out.PerIteration), r.Iterations))
	}
	return out
}

// Race: each challenger against baseline, unenchanted, the sets run in parallel.
func (r *Racer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	var wg sync.WaitGroup
	outs := make([]SimOutput, len(challengers)+1)
	sets := append([]search.Set{baseline}, challengers...)
	for i, s := range sets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i] = r.Run(s, nil)
		}()
	}
	wg.Wait()
	res := make([]search.Result, len(challengers))
	for i, c := range challengers {
		var d, se float64
		if r.Objective == CapThenHeadroom {
			d, se = Compare(outs[0], outs[i+1], r.Demand)
		} else {
			d, se = paired(Scores(outs[0], r.Demand, r.Objective), Scores(outs[i+1], r.Demand, r.Objective))
		}
		res[i] = search.Result{Set: c, Delta: d, PairedErr: se}
	}
	return res
}

// DPS (search.Racer): the set's mean score, effective HPS here (capped at the demand under CapThenHeadroom).
func (r *Racer) DPS(set search.Set, enchants search.Enchants) float64 {
	s := Scores(r.Run(set, enchants), r.Demand, r.Objective)
	if len(s) == 0 {
		return 0
	}
	t := 0.0
	for _, x := range s {
		t += x
	}
	return t / float64(len(s))
}

// Verdict: the set against the demand.
func (r *Racer) Verdict(set search.Set, enchants search.Enchants) (SimOutput, Verdict) {
	out := r.Run(set, enchants)
	return out, Judge(out, r.Demand)
}

func setKey(set search.Set, enchants search.Enchants) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(set)) {
		fmt.Fprintf(&b, "%s=%d:%d;", k, set[k], enchants[k])
	}
	return b.String()
}
