package search

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Case is one filter case (step 6): the best set when a player's filters hide some of the reference best set's items.
type Case struct {
	Filters []string // the filters it stands for: each one hides only items in Removed (sorted)
	Removed []int    // the best-set items hidden (sorted); any choice of Filters that hides exactly these is this case
	Best    Set
	// Combinations: every filter state the case serves: each choice of Filters that hides exactly Removed, with the
	// reference's exclusions, as Prepped's ticked filters (each sorted).
	Combinations [][]string
	Near         []Near // step 5b's near alternatives to Best (with Options.Near), raced unenchanted, best first
	Misses       []Near // winning alternatives left after MaxAdopt adoptions (normally none)
}

// Cases (step 6): group every combination of the filters the reference keeps by which of best's items it hides,
// and for each group that hides any (in order of the items hidden), reopen the slots that lost an item, keep the rest of best, and race them.
// A case races without anything any of its filters hides, so its set suits every combination in the group.
// Each case is one task (opts.Tasks): one left to a shard job is missing from the result, and the run waits for it.
func Cases(r Racer, cands []Candidate, best Set, opts Options) []Case {
	setOf := map[int]int{}
	for _, c := range cands {
		setOf[c.ID] = c.SetID
	}
	hides, names := hiding(cands, best, opts.Exclude)

	// Every combination's removals are a union of single filters' removals: build them up one filter at a time.
	removals := map[string][]int{"": nil}
	for _, f := range names {
		for _, ids := range slices.Collect(maps.Values(removals)) {
			u := union(ids, hides[f])
			removals[fmt.Sprint(u)] = u
		}
	}
	all := slices.SortedFunc(maps.Values(removals), slices.Compare)
	var out []Case
	for _, removed := range all {
		if len(removed) == 0 {
			continue // the reference itself
		}
		hidden := maps.Clone(opts.Exclude)
		if hidden == nil {
			hidden = map[string]bool{}
		}
		var filters []string
		for _, f := range names {
			if !slices.ContainsFunc(hides[f], func(id int) bool { return !slices.Contains(removed, id) }) {
				filters = append(filters, f)
				hidden[f] = true
			}
		}
		var pool []Candidate
		for _, c := range cands {
			if !slices.ContainsFunc(c.Filters, func(f string) bool { return hidden[f] }) {
				pool = append(pool, c)
			}
		}
		c := Case{Filters: filters, Removed: removed, Combinations: served(hides, names, removed, opts.Exclude)}
		// One task: its reopen, then step 5b (a hiding case has no rows: a missed alternative becomes its best set).
		if !opts.Tasks.Do(r, caseTask(opts.Case, removed), caseCost(len(removed)), func() {
			c.Best = reopen(r, pool, best, removed, setOf, opts.K)
			lost := map[string]bool{}
			for p, id := range best {
				if slices.Contains(removed, id) {
					lost[pairName(p)] = true
				}
			}
			c.Best, _ = wide(r, c.Best, pool, opts, func(c Candidate) bool { return lost[c.Slot] })
			if opts.Near {
				c.Best, c.Near, c.Misses = nearOrAdopt(func(Set) func(Set, []Set) []Result { return r.Race }, pool, c.Best, nil, true)
			}
		}) {
			continue // left to a shard job: the run waits for it (Options.Tasks)
		}
		out = append(out, c)
	}
	return out
}

// caseTask: a hiding case's task name; of names the case it hides from ("" the reference).
func caseTask(of string, removed []int) string {
	if of != "" {
		of += " "
	}
	return fmt.Sprint(of+"case ", removed)
}

// ReferenceCombinations: every filter state the reference best set serves: each choice of the filters the
// reference keeps that hides none of best's items, with the reference's exclusions (each sorted).
func ReferenceCombinations(cands []Candidate, best Set, opts Options) [][]string {
	hides, names := hiding(cands, best, opts.Exclude)
	return served(hides, names, nil, opts.Exclude)
}

// hiding: each filter the reference keeps (sorted), with the best-set items it hides.
func hiding(cands []Candidate, best Set, exclude map[string]bool) (map[string][]int, []string) {
	worn := map[int]bool{}
	for _, id := range best {
		worn[id] = true
	}
	hides := map[string][]int{} // filter -> the best-set items it hides
	for _, c := range cands {
		for _, f := range c.Filters {
			if exclude[f] {
				continue
			}
			if worn[c.ID] && !slices.Contains(hides[f], c.ID) {
				hides[f] = append(hides[f], c.ID)
			} else if _, ok := hides[f]; !ok {
				hides[f] = nil
			}
		}
	}
	return hides, slices.Sorted(maps.Keys(hides))
}

// served: each choice of names whose hidden items are exactly removed, with exclude's filters added, sorted.
func served(hides map[string][]int, names []string, removed []int, exclude map[string]bool) [][]string {
	var out [][]string
	for n := 0; n <= len(names); n++ {
		for _, idx := range combinations(indexes(len(names)), n) {
			var ids []int
			var combo []string
			for _, i := range idx {
				ids = union(ids, hides[names[i]])
				combo = append(combo, names[i])
			}
			if !slices.Equal(ids, removed) {
				continue
			}
			for f, on := range exclude {
				if on {
					combo = append(combo, f)
				}
			}
			slices.Sort(combo)
			out = append(out, combo)
		}
	}
	return out
}

// reopen: best with the slots that lost an item, and those wearing another piece of a lost item's set, cleared, then seeded and improved as in steps 1 and 2 from the
// pool, everything else fixed. A slot is a whole group's positions: losing one ring reopens both, a main hand
// the off hand. A set's group races only when all its pieces' slots are open.
func reopen(r Racer, pool []Candidate, best Set, removed []int, setOf map[int]int, k int) Set {
	lostSets := map[int]bool{}
	for _, id := range removed {
		if setOf[id] != 0 {
			lostSets[setOf[id]] = true
		}
	}
	open := map[string]bool{}
	for p, id := range best {
		if slices.Contains(removed, id) || lostSets[setOf[id]] {
			open[p] = true
		}
	}
	all := groupsOf(pool, k)
	for _, g := range all {
		if pos := positionsOf(g); g.seed && slices.ContainsFunc(pos, func(p string) bool { return open[p] }) {
			for _, p := range pos {
				open[p] = true
			}
		}
	}
	next := Set{}
	for p, id := range best {
		if !open[p] {
			next[p] = id
		}
	}
	var groups []group
	for _, g := range all {
		if !slices.ContainsFunc(positionsOf(g), func(p string) bool { return !open[p] }) {
			groups = append(groups, g)
			if g.seed {
				next = apply(next, g.moves[0])
			}
		}
	}
	return improve(r, next, groups)
}

// positionsOf: every position a group's moves fill.
func positionsOf(g group) []string {
	var out []string
	for _, m := range g.moves {
		for p := range m {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// improve: step 2 over groups: race each group's moves in place, keep a swap only if it wins outside the tie
// group, until a pass changes nothing.
func improve(r Racer, best Set, groups []group) Set {
	for changed := true; changed; {
		changed = false
		for _, g := range groups {
			var challengers []Set
			for _, m := range g.moves {
				if next := apply(best, m); !same(next, best) {
					challengers = append(challengers, next)
				}
			}
			if win, ok := winner(r.Race(best, challengers)); ok {
				best, changed = win, true
			}
		}
	}
	return best
}

// AllowCase is a filter case that lets in items the reference leaves out (owner, 2026-12-06): PvP, profession
// or both allowed.
type AllowCase struct {
	Allowed []string // the reference's exclusions lifted (sorted)
	Filters []string // the filter state it serves: the reference's exclusions still ticked (sorted)
	Outcome Outcome
}

// Allowing: for each non-empty choice of the reference's exclusions (fewest first, then by name), a full search
// (steps 1, 2 and 4, and 3 if asked) with them lifted, seeded from the reference best set ref. No rows: emit keeps
// only a case's best set. Hiding filters (reputation,
// darkmoon) combined with an allowing choice are not cases yet.
func Allowing(r Racer, cands []Candidate, ref Set, opts Options) []AllowCase {
	var excluded []string
	for f, on := range opts.Exclude {
		if on {
			excluded = append(excluded, f)
		}
	}
	slices.Sort(excluded)
	var choices [][]string
	for n := 1; n <= len(excluded); n++ {
		for _, idx := range combinations(indexes(len(excluded)), n) {
			var c []string
			for _, i := range idx {
				c = append(c, excluded[i])
			}
			choices = append(choices, c)
		}
	}
	var out []AllowCase
	for _, allowed := range choices {
		o := opts
		o.Start, o.Exclude, o.Rows, o.Case = ref, map[string]bool{}, 0, "allow "+strings.Join(allowed, "+")
		lifted := allowed
		o.wideNew = func(c Candidate) bool {
			return slices.ContainsFunc(c.Filters, func(f string) bool { return slices.Contains(lifted, f) })
		}
		var ticked []string
		for _, f := range excluded {
			if !slices.Contains(allowed, f) {
				o.Exclude[f] = true
				ticked = append(ticked, f)
			}
		}
		out = append(out, AllowCase{Allowed: allowed, Filters: ticked, Outcome: Run(r, cands, o)})
	}
	return out
}

// union: a and b's items, sorted, once each.
func union(a, b []int) []int {
	out := slices.Clone(a)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// ReferenceFilters (spec §4, owner 2026-12-04): the filters the reference profile ticks, so no PvP and no
// profession-locked items or enchants; every run's search and enchant pass leaves out what they hide.
func ReferenceFilters() map[string]bool { return map[string]bool{"pvp": true, "profession": true} }
