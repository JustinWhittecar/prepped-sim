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

// positions: the set slots an export slot fills. Rings and trinkets fill two, with different items.
func positions(slot string) []string {
	switch slot {
	case "finger", "trinket":
		return []string{slot + " 1", slot + " 2"}
	}
	return []string{slot}
}

// Run: seed each slot with its best items by weights (step 1), then improve slot by slot (step 2): race the
// slot's choices from its top K by weights in place (a ring or trinket pair as one choice), keep a swap only if
// it wins outside the tie group, until a pass changes nothing.
func Run(r Racer, cands []Candidate, opts Options) Set {
	bySlot := map[string][]Candidate{}
	for _, c := range cands {
		bySlot[c.Slot] = append(bySlot[c.Slot], c)
	}
	var slots []string
	choices := map[string][][]int{}
	for slot, list := range bySlot {
		sort.Slice(list, func(i, j int) bool { return list[i].WeightRank < list[j].WeightRank })
		var top []int
		for i, c := range list {
			if i >= opts.K {
				break
			}
			top = append(top, c.ID)
		}
		choices[slot] = combinations(top, len(positions(slot)))
		slots = append(slots, slot)
	}
	sort.Strings(slots)

	best := Set{}
	for _, slot := range slots {
		if len(choices[slot]) > 0 {
			best = with(best, positions(slot), choices[slot][0])
		}
	}
	for changed := true; changed; {
		changed = false
		for _, slot := range slots {
			pos := positions(slot)
			var challengers []Set
			for _, ids := range choices[slot] {
				if !holds(best, pos, ids) {
					challengers = append(challengers, with(best, pos, ids))
				}
			}
			if win, ok := winner(r.Race(best, challengers)); ok {
				best, changed = win, true
			}
		}
	}
	return best
}

// combinations: every choice of n different items from ids, keeping ids' order (best by weights first).
func combinations(ids []int, n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for i := range ids {
		for _, rest := range combinations(ids[i+1:], n-1) {
			out = append(out, append([]int{ids[i]}, rest...))
		}
	}
	return out
}

// holds: whether the set already wears these items in these positions, in any order.
func holds(s Set, pos []string, ids []int) bool {
	want := map[int]int{}
	for _, id := range ids {
		want[id]++
	}
	for _, p := range pos {
		want[s[p]]--
	}
	for _, n := range want {
		if n != 0 {
			return false
		}
	}
	return true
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

func with(s Set, pos []string, ids []int) Set {
	out := make(Set, len(s)+len(pos))
	for k, v := range s {
		out[k] = v
	}
	for i, p := range pos {
		out[p] = ids[i]
	}
	return out
}
