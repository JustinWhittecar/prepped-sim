package search

import (
	"slices"
)

// RaidFilters: Prepped's raid loot filters (owner 2026-12-10), one per raid that opened 2026-12-09: The Barrow
// Deeps, Hyjal Summit and Onyxia's Lair, sorted. Unlike the hiding filters (pvp, profession, reputation, darkmoon), a
// ticked raid filter lets its raid's loot in. The sim ranks one raid case per spec: every raid ticked on top of the
// reference's filter states; any other raid state stays on weights in the addon.
var RaidFilters = []string{"barrow", "hyjal", "onyxia"}

// isRaidFilter: whether f is one of RaidFilters.
func isRaidFilter(f string) bool { return slices.Contains(RaidFilters, f) }

// SplitRaid: the reference's candidates and the raid case's pool, from Prepped's reference export (ref) and its
// export with every raid filter ticked (raid; nil when the Prepped ref has no raid export). An item a raid filter
// tags is never a pre-raid candidate: it leaves the reference's list, whichever export it came in. The pool is raid's
// candidates (ref's when raid is nil), raid tags dropped, so the raid filters never count as hiding ones (their
// state is the case's, not a combination). added: the pool's IDs the reference no longer has, sorted; none means
// the Prepped ref has no raid loot to add, and there is no raid case.
func SplitRaid(ref, raid []Candidate) (refOut, pool []Candidate, added []int) {
	have := map[int]bool{}
	for _, c := range ref {
		if slices.ContainsFunc(c.Filters, isRaidFilter) {
			continue
		}
		refOut = append(refOut, c)
		have[c.ID] = true
	}
	if raid == nil {
		raid = ref
	}
	for _, c := range raid {
		if slices.ContainsFunc(c.Filters, isRaidFilter) {
			c.Filters = slices.DeleteFunc(slices.Clone(c.Filters), isRaidFilter)
			if len(c.Filters) == 0 {
				c.Filters = nil
			}
		}
		pool = append(pool, c)
		if !have[c.ID] && !slices.Contains(added, c.ID) {
			added = append(added, c.ID)
		}
	}
	slices.Sort(added)
	return refOut, pool, added
}

// RaidCase is the one raid case (owner 2026-12-10): the best set with every raid's loot let in, on top of the
// reference's exclusions.
type RaidCase struct {
	Added []int // the raid items the pool adds (SplitRaid)
	// Filters: the filter states it serves: each choice of the hiding filters that hides none of its best set's
	// items, with the reference's exclusions and every raid filter ticked (each sorted). Nil while Outcome is pending
	// or deferred.
	Filters [][]string
	Outcome Outcome
}

// Raid: the raid case, as an allowing case's search (steps 1, 2, 3 if asked, 4 and 5b) over pool, seeded from the
// reference best set ref, with the reference's exclusions (opts.Exclude) and its own task names ("raid"), plus rows
// as the reference ranks them (opts.Rows, opts.RowItems; #48: raid trinkets and the like get a sim value). It adopts
// a missed alternative at step 5b, as the allowing cases do, and ranks its rows in that task, against the set it ends
// on.
func Raid(r Racer, pool []Candidate, added []int, ref Set, opts Options) RaidCase {
	o := opts
	o.Start, o.Case = ref, "raid"
	o.wideNew = func(c Candidate) bool { return slices.Contains(added, c.ID) }
	out := Run(r, pool, o)
	c := RaidCase{Added: added, Outcome: out}
	if !out.Pending && !out.Deferred {
		c.Filters = RaidCombinations(pool, out.Best, opts)
	}
	return c
}

// RaidCombinations: the raid case's filter states for its best set: ReferenceCombinations over the pool, each with
// every raid filter added, sorted. Prepped's key for one is its ticked filters sorted and joined by "+"
// ("barrow+darkmoon+hyjal+onyxia+profession+pvp").
func RaidCombinations(pool []Candidate, best Set, opts Options) [][]string {
	combos := ReferenceCombinations(pool, best, opts)
	for i, c := range combos {
		c = append(slices.Clone(c), RaidFilters...)
		slices.Sort(c)
		combos[i] = c
	}
	return combos
}

// RaidCases: the raid case's own hiding cases (Cases around its best set best): a player with every raid ticked who also
// hides reputation or darkmoon items gets a raced set, not weights in the slots those filters empty. Task names are
// apart from the reference's by the items removed and opts.Case.
func RaidCases(r Racer, pool []Candidate, best Set, opts Options) []Case {
	opts.Case = "raid"
	out := Cases(r, pool, best, opts)
	for i := range out {
		for j, c := range out[i].Combinations {
			c = append(slices.Clone(c), RaidFilters...)
			slices.Sort(c)
			out[i].Combinations[j] = c
		}
	}
	return out
}
