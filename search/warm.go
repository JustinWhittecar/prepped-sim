package search

import "slices"

// WarmStart (prepped-sim#84): the set the reference search starts from (Options.Start) in place of the weights' picks:
// prev, the best set this spec last shipped, by position. An item that is no longer a candidate for its slot, that
// exclude hides, or that can't be worn beside the ones already taken (a unique-equipped group, the same ring twice, an
// off hand with a two-hander) is dropped, and the positions left empty are filled from the weights: a slot's best
// that can be worn. kept: how many of prev's items it starts with; 0 is the cold start's own seed.
func WarmStart(cands []Candidate, prev Set, exclude map[string]bool) (start Set, kept int) {
	pool := slices.DeleteFunc(slices.Clone(cands), func(c Candidate) bool {
		return slices.ContainsFunc(c.Filters, func(f string) bool { return exclude[f] })
	})
	twoHand := map[int]bool{}
	for _, c := range pool {
		twoHand[c.ID] = c.TwoHand
	}
	unique := uniqueOf(pool)
	start = Set{}
	wearing := func(id int) bool {
		for _, w := range start {
			if w == id {
				return true
			}
		}
		return false
	}
	// put: id worn at p, unless it can't be. An off hand item may also be a main hand one (the same dagger twice).
	put := func(p string, id int) bool {
		next := apply(start, move{p: id})
		pair := len(positions(pairName(p))) > 1
		if (pair && wearing(id)) || !wearable(next, unique) || (p == "off hand" && twoHand[next["main hand"]]) {
			return false
		}
		start = next
		return true
	}
	fits := map[string]map[int]bool{} // export slot -> its candidates: one item can be both hands' candidate
	for _, c := range pool {
		if fits[c.Slot] == nil {
			fits[c.Slot] = map[int]bool{}
		}
		fits[c.Slot][c.ID] = true
	}
	// Main hand before off hand, by name.
	for _, p := range sortedSlots(prev) {
		if p == "off hand" && start["main hand"] == 0 {
			continue // the main hand is lost: the weapons are seeded together below
		}
		if fits[pairName(p)][prev[p]] && put(p, prev[p]) {
			kept++
		}
	}
	if kept == 0 {
		return seedOf(pool), 0
	}
	bySlot := ranked(pool)
	if start["main hand"] == 0 {
		// The weights' weapon setup, as the cold seed's.
		for p, id := range seedOf(pool) {
			if p == "main hand" || p == "off hand" {
				start[p] = id
			}
		}
	}
	for _, slot := range sortedSlots(bySlot) {
		if slot == "main hand" {
			continue
		}
		for _, p := range positions(slot) {
			for _, c := range bySlot[slot] {
				if start[p] != 0 || (slot == "off hand" && start["main hand"] == 0) {
					break
				}
				put(p, c.ID)
			}
		}
	}
	return start, kept
}

// seedOf: the weights' own picks, step 1's seed.
func seedOf(pool []Candidate) Set {
	s := Set{}
	for _, g := range groupsOf(pool, 1) {
		if g.seed {
			s = apply(s, g.moves[0])
		}
	}
	return s
}
