package worth

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// HPS: a healer's metric: healing less the demand's overhealing, per second and not capped at the demand. The cap is
// for ranking sets (heal.Compare); an effect's worth across it would depend on how far past it the reference happens to be.
const HPS = "hps"

// HealerCases: the cases for a healer: every set bonus stats can't state (of all, StripSetBonuses) and every item effect
// among candidates, on set against r's demand, and the Score that Measure takes them with.
func HealerCases(r *heal.Racer, set search.Set, candidates []search.Candidate, all map[int]*core.ItemSet) (cases []Case,
	skipped map[string]string, score func(*proto.RaidSimResult) []float64, err error) {
	if len(set) == 0 || len(candidates) == 0 {
		return nil, nil, nil, fmt.Errorf("a set of %d items and %d candidates", len(set), len(candidates))
	}
	if r.Consumables == nil {
		return nil, nil, nil, fmt.Errorf("no consumable plan") // clone would take the build's own off
	}
	req, err := r.Request(set, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	ref := Reference{Request: req, Consumables: r.Consumables}
	cases, skipped, err = SetCases(ref, candidates, all)
	if err != nil {
		return nil, nil, nil, err
	}
	items, skippedItems := ItemCases(ref, candidates)
	for k, v := range skippedItems {
		skipped[k] = v
	}
	kept := 1 - r.Demand.Overheal
	return append(cases, items...), skipped, func(res *proto.RaidSimResult) []float64 {
		raw := res.RaidMetrics.Parties[0].Players[0].Hps.AllValues
		out := make([]float64, len(raw))
		for i, v := range raw {
			out[i] = v * kept
		}
		return out
	}, nil
}
