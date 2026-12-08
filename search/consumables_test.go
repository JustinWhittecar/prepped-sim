package search_test

import (
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// consumableRacer: the set's score under a plan is the sum of its consumables' worth, where of each exclusive
// group only the first in the plan counts (upstream's "first of each kind wins").
type consumableRacer struct {
	pairedErr float64
	plan      []int
	worth     map[int]float64
	exclusive [][]int
}

func (f consumableRacer) score(drop []int) float64 {
	used := map[int]bool{}
	s := 100.0
	for _, id := range f.plan {
		if slices.Contains(drop, id) {
			continue
		}
		shadowed := false
		for _, g := range f.exclusive {
			if slices.Contains(g, id) && slices.ContainsFunc(g, func(o int) bool { return used[o] }) {
				shadowed = true
			}
		}
		if !shadowed {
			used[id] = true
			s += f.worth[id]
		}
	}
	return s
}

func (f consumableRacer) RacePlans(set search.Set, _ search.Enchants, pairs []search.PlanPair) []search.Result {
	out := make([]search.Result, len(pairs))
	for i, p := range pairs {
		out[i] = search.Result{Set: set, Delta: f.score(p.With) - f.score(p.Without), PairedErr: f.pairedErr}
	}
	return out
}

func TestEachConsumableIsWorthWhatTakingItAwayCosts(t *testing.T) {
	// Full plan on the best set: 100 + flask 20 + food 3 + potion 0 = 123. Without the flask 103 (-20), without the
	// food 120 (-3), without the potion 123 (0). Values in plan order, each with its paired error.
	plan := []int{5001, 5002, 5003}
	racer := consumableRacer{pairedErr: 0.5, plan: plan, worth: map[int]float64{5001: 20, 5002: 3, 5003: 0}}

	got := search.ConsumableValues(racer, search.Set{"head": 101}, nil, plan, nil)

	want := []search.ConsumableValue{{ID: 5001, Value: 20, PairedErr: 0.5}, {ID: 5002, Value: 3, PairedErr: 0.5}, {ID: 5003, Value: 0, PairedErr: 0.5}}
	if !slices.Equal(got, want) {
		t.Fatalf("values = %+v, want %+v", got, want)
	}
}

// Two potions in one slot (tank mode, 2026-12-07: Major Healing Potion read as a loss, Greater Stoneshield as 0):
// taking the first out let the second in, and taking the second out changed nothing. Each member of an exclusive
// group is worth what it adds against the group empty, the rest of the plan in use.
func TestAnExclusiveGroupsMembersAreEachValuedAgainstTheGroupEmpty(t *testing.T) {
	plan := []int{5001, 7001, 7002, 7003}
	racer := consumableRacer{pairedErr: 0.5, plan: plan, worth: map[int]float64{5001: 20, 7001: 6, 7002: 80, 7003: 0},
		exclusive: [][]int{{7001, 7002, 7003}}}

	got := search.ConsumableValues(racer, search.Set{"head": 101}, nil, plan, racer.exclusive)

	want := []search.ConsumableValue{{ID: 5001, Value: 20, PairedErr: 0.5}, {ID: 7001, Value: 6, PairedErr: 0.5},
		{ID: 7002, Value: 80, PairedErr: 0.5}, {ID: 7003, Value: 0, PairedErr: 0.5}}
	if !slices.Equal(got, want) {
		t.Fatalf("values = %+v, want %+v", got, want)
	}
}

// Upstream drinks an exclusive group's first member, so the search's plan puts the one worth most first, in the
// group's first place; the other rows keep their order.
func TestBestFirstPutsAGroupsMostValuableMemberFirst(t *testing.T) {
	plan := []int{7001, 5001, 7002, 7003}
	racer := consumableRacer{pairedErr: 0.5, plan: plan, worth: map[int]float64{5001: 20, 7001: 6, 7002: 80, 7003: 0},
		exclusive: [][]int{{7001, 7002, 7003}}}

	got := search.BestFirst(racer, search.Set{"head": 101}, nil, plan, racer.exclusive)

	if want := []int{7002, 5001, 7001, 7003}; !slices.Equal(got, want) {
		t.Fatalf("plan = %v, want %v", got, want)
	}
	if got := search.BestFirst(racer, search.Set{"head": 101}, nil, plan, nil); !slices.Equal(got, plan) {
		t.Fatalf("no groups: plan = %v, want it unchanged", got)
	}
}
