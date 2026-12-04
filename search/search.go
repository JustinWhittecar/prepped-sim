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
	TwoHand    bool // a two-hander: fills main hand and off hand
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
	groups := groupsOf(cands, opts.K)

	best := Set{}
	for _, g := range groups {
		best = with(best, g.pos, g.choices[0])
	}
	for changed := true; changed; {
		changed = false
		for _, g := range groups {
			var challengers []Set
			for _, ids := range g.choices {
				if !holds(best, g.pos, ids) {
					challengers = append(challengers, with(best, g.pos, ids))
				}
			}
			if win, ok := winner(r.Race(best, challengers)); ok {
				best, changed = win, true
			}
		}
	}
	return best
}

// group: set positions that change together, and the choices for them (item IDs by position; 0 = empty).
type group struct {
	pos     []string
	choices [][]int
}

// groupsOf: one group per export slot, with its top K by weights; the main and off hand are one group, so a
// two-hander races a main hand + off hand pair. Choices keep weights' order, so the first is the seed.
func groupsOf(cands []Candidate, k int) []group {
	bySlot := map[string][]Candidate{}
	for _, c := range cands {
		bySlot[c.Slot] = append(bySlot[c.Slot], c)
	}
	top := map[string][]Candidate{}
	var slots []string
	for slot, list := range bySlot {
		sort.Slice(list, func(i, j int) bool { return list[i].WeightRank < list[j].WeightRank })
		if len(list) > k {
			list = list[:k]
		}
		top[slot] = list
		if slot != "main hand" && slot != "off hand" {
			slots = append(slots, slot)
		}
	}
	sort.Strings(slots)

	var out []group
	for _, slot := range slots {
		var ids []int
		for _, c := range top[slot] {
			ids = append(ids, c.ID)
		}
		pos := positions(slot)
		if ch := combinations(ids, len(pos)); len(ch) > 0 {
			out = append(out, group{pos: pos, choices: ch})
		}
	}
	if w := weapons(top["main hand"], top["off hand"]); len(w.choices) > 0 {
		out = append(out, w)
	}
	return out
}

// weapons: each two-hander alone, and each one-handed main hand with each off hand (alone if there is none).
func weapons(mains, offs []Candidate) group {
	g := group{pos: []string{"main hand", "off hand"}}
	for _, m := range mains {
		switch {
		case m.TwoHand || len(offs) == 0:
			g.choices = append(g.choices, []int{m.ID, 0})
		default:
			for _, o := range offs {
				g.choices = append(g.choices, []int{m.ID, o.ID})
			}
		}
	}
	return g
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
		if ids[i] == 0 {
			delete(out, p)
		} else {
			out[p] = ids[i]
		}
	}
	return out
}
