package search

// ConsumableRacer races a set wearing its enchants and the full consumable plan against the same set without each
// of drop's consumables in turn, at common seeds: result i is the set without drop[i].
type ConsumableRacer interface {
	RaceWithout(set Set, enchants Enchants, drop []int) []Result
}

// ConsumableValue: what one consumable adds to the best set, the rest of the plan in use (spec §5 step 7).
type ConsumableValue struct {
	ID        int
	Value     float64 // DPS lost without it
	PairedErr float64 // standard error of that paired difference
}

// ConsumableValues: each of plan's consumables valued by one paired race of the best set with the full plan
// against it without that consumable, in plan order.
func ConsumableValues(r ConsumableRacer, best Set, enchants Enchants, plan []int) []ConsumableValue {
	out := make([]ConsumableValue, len(plan))
	for i, res := range r.RaceWithout(best, enchants, plan) {
		out[i] = ConsumableValue{ID: plan[i], Value: -res.Delta, PairedErr: res.PairedErr}
	}
	return out
}
