// Package search finds a spec's best set by racing real gear options (spec §5), seeded by Prepped's weights.
package search

import "sort"

// Set is a full gear set: slot -> item ID.
type Set map[string]int

// Result is one challenger raced against the baseline at common seeds.
type Result struct {
	Set       Set
	Delta     float64 // challenger DPS - baseline DPS
	PairedErr float64 // standard error of that paired difference
}

// Racer compares sets at common seeds: upstream's sim/core/bulk in production.
type Racer interface {
	Race(baseline Set, challengers []Set) []Result
}

// Candidate is one item from Prepped's export, as the search needs it.
type Candidate struct {
	ID         int
	Name       string
	Slot       string
	WeightRank int
}

type Options struct {
	K int // candidates tried per slot: the top K of those given (already filtered), best by weights first
}

// TieSE: a challenger replaces the baseline only when it wins by more than this many paired standard errors
// (upstream ranking.go's tie group).
const TieSE = 3

// Run: seed each slot with its best item by weights (step 1), then improve slot by slot (step 2): race the
// slot's top K by weights in place, keep a swap only if it wins outside the tie group, until a pass changes nothing.
func Run(r Racer, cands []Candidate, opts Options) Set {
	bySlot := map[string][]Candidate{}
	for _, c := range cands {
		bySlot[c.Slot] = append(bySlot[c.Slot], c)
	}
	var slots []string
	for slot, list := range bySlot {
		sort.Slice(list, func(i, j int) bool { return list[i].WeightRank < list[j].WeightRank })
		slots = append(slots, slot)
	}
	sort.Strings(slots)

	best := Set{}
	for _, slot := range slots {
		best[slot] = bySlot[slot][0].ID
	}
	for changed := true; changed; {
		changed = false
		for _, slot := range slots {
			var challengers []Set
			for i, c := range bySlot[slot] {
				if i >= opts.K {
					break
				}
				if c.ID != best[slot] {
					challengers = append(challengers, with(best, slot, c.ID))
				}
			}
			if win, ok := winner(r.Race(best, challengers)); ok {
				best, changed = win, true
			}
		}
	}
	return best
}

// winner: the challenger with the biggest gain, if it wins outside the tie group.
func winner(results []Result) (Set, bool) {
	var top *Result
	for i := range results {
		if res := &results[i]; res.Delta > TieSE*res.PairedErr && (top == nil || res.Delta > top.Delta) {
			top = res
		}
	}
	if top == nil {
		return nil, false
	}
	return top.Set, true
}

func with(s Set, slot string, id int) Set {
	out := make(Set, len(s))
	for k, v := range s {
		out[k] = v
	}
	out[slot] = id
	return out
}
