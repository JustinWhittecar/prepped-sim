package search

import "slices"

// PlanPair: two versions of the consumable plan, each the full plan without the IDs listed.
type PlanPair struct{ With, Without []int }

// ConsumableRacer races a set wearing its enchants under pairs of consumable plans at common seeds: result i is
// pair i's With plan against its Without plan (Delta = With - Without).
type ConsumableRacer interface {
	RacePlans(set Set, enchants Enchants, pairs []PlanPair) []Result
}

// ConsumableValue: what one consumable adds to the best set, the rest of the plan in use (spec §5 step 7).
type ConsumableValue struct {
	ID        int
	Value     float64 // DPS lost without it
	PairedErr float64 // standard error of that paired difference
}

// ConsumableValues: each of plan's consumables valued by one paired race of the best set with it against without
// it, the rest of the plan in use, in plan order. A member of an exclusive group (profile.Exclusive: rows of which
// upstream uses only the first) races with the group's other members out, against the whole group out: taking
// only it away would let the next member in, or change nothing for one that is never used.
func ConsumableValues(r ConsumableRacer, best Set, enchants Enchants, plan []int, exclusive [][]int) []ConsumableValue {
	pairs := make([]PlanPair, len(plan))
	for i, id := range plan {
		pairs[i] = PlanPair{Without: []int{id}}
		for _, g := range exclusive {
			if slices.Contains(g, id) {
				pairs[i] = PlanPair{With: slices.DeleteFunc(slices.Clone(g), func(o int) bool { return o == id }), Without: g}
			}
		}
	}
	out := make([]ConsumableValue, len(plan))
	for i, res := range r.RacePlans(best, enchants, pairs) {
		out[i] = ConsumableValue{ID: plan[i], Value: res.Delta, PairedErr: res.PairedErr}
	}
	return out
}

// BestFirst: plan with each exclusive group's members reordered by ConsumableValues on set, most valuable first, in
// the places the group's members held (upstream uses a group's first member). Other rows keep their places.
func BestFirst(r ConsumableRacer, set Set, enchants Enchants, plan []int, exclusive [][]int) []int {
	out := slices.Clone(plan)
	if len(exclusive) == 0 {
		return out
	}
	var members []int
	for _, g := range exclusive {
		members = append(members, g...)
	}
	value := map[int]float64{}
	for _, v := range ConsumableValues(r, set, enchants, members, exclusive) {
		value[v.ID] = v.Value
	}
	for _, g := range exclusive {
		var places []int
		for i, id := range out {
			if slices.Contains(g, id) {
				places = append(places, i)
			}
		}
		sorted := slices.Clone(g)
		slices.SortStableFunc(sorted, func(a, b int) int {
			switch {
			case value[a] > value[b]:
				return -1
			case value[a] < value[b]:
				return 1
			}
			return 0
		})
		for i, p := range places {
			out[p] = sorted[i]
		}
	}
	return out
}
