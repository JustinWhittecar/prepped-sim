package search

import (
	"slices"
	"sort"
)

// Refiner is a Racer that can race at a finer precision (engine.Racer's FinePrecision). A tank's search races
// coarsely to fit a job; its rows, and the wide check's deciding races, race finely.
type Refiner interface {
	// SetFine turns the finer precision on or off and returns whether it was on. Without one it changes nothing.
	SetFine(on bool) bool
}

// fine: f with r racing at its finer precision, if it has one.
func fine(r Racer, f func()) {
	if fr, ok := r.(Refiner); ok {
		was := fr.SetFine(true)
		defer fr.SetFine(was) // also when f panics Deferred
	}
	f()
}

// WideFinal: the wide check's shortlist, best first.
const WideFinal = 24

// wide (step 2b, prepped 0.18.7's bear trinkets): step 2 tries only each slot's top K by weights, and weights can't
// score an effect, so an item ranked past K could beat the best set in its own row and still never be worn. Here the
// items the rows rank (opts.Wide per slot, opts.RowItems) are raced in place once; those ahead of best are shortlisted
// and raced together, finely, and the winner is adopted, until none wins outside the tie group. A shortlisted item is
// tried again on each new best set, so two can be adopted in turn. keep (nil: all): the candidates it may adopt. The
// first races are tasks, one a slot (or RowBatch of its challengers): pending, best unchanged, while shards have any
// left to race. Inside a case's own task they race there.
func wide(r Racer, best Set, cands []Candidate, opts Options, keep func(Candidate) bool) (_ Set, pending bool) {
	if opts.Wide <= 0 {
		return best, false
	}
	var pool []Candidate
	for _, c := range cands {
		if keep == nil || keep(c) {
			pool = append(pool, c)
		}
	}
	valid := validSet(cands)

	var ahead []Result
	bySlot, _ := rowCands(pool, opts.RowItems, 0, best)
	for _, slot := range slotRows(best, bySlot, nil, opts.Wide, opts.RowItems != nil, uniqueOf(cands)) {
		batches := slot.batches(opts.RowBatch)
		for i, batch := range batches {
			ok := opts.Tasks.Do(r, batchTask("wide "+slot.slot, i, len(batches)), rowsCost(len(batch), 0), func() {
				for _, res := range r.Race(best, batch) {
					if res.Delta > MinWin && valid(res.Set) {
						ahead = append(ahead, res)
					}
				}
			})
			pending = pending || !ok
		}
	}
	if pending {
		return best, true
	}
	// In a shard job a race its stage hadn't made waits for the next stage (Tasks.replayed).
	ok := opts.Tasks.replayed(func() { best = adoptAhead(r, r.Race, best, ahead, cands) })
	return best, !ok
}

// adoptAhead: best with the items of ahead (results that beat it) that win outside the tie group: its WideFinal best,
// raced together, finely, with race, the winner adopted, until none wins. Each is tried again on every new best set.
func adoptAhead(r Racer, race func(Set, []Set) []Result, best Set, ahead []Result, cands []Candidate) Set {
	valid := validSet(cands)
	twoHand := twoHanders(cands)
	ahead = slices.Clone(ahead)
	sort.SliceStable(ahead, func(i, j int) bool { return ahead[i].Delta > ahead[j].Delta })
	var moves []move
	for _, res := range ahead[:min(len(ahead), WideFinal)] {
		m := diff(best, res.Set)
		if id := m["main hand"]; twoHand[id] {
			m["off hand"] = 0 // best may gain an off hand before this one is tried again
		}
		moves = append(moves, m)
	}

	for range moves { // each adoption uses one up, so this many at most
		var challengers []Set
		for _, m := range moves {
			next := apply(best, m)
			if !same(next, best) && valid(next) && !slices.ContainsFunc(challengers, func(s Set) bool { return same(s, next) }) {
				challengers = append(challengers, next)
			}
		}
		if len(challengers) == 0 {
			break
		}
		var win Set
		var ok bool
		fine(r, func() { win, ok = winner(race(best, challengers)) })
		if !ok {
			break
		}
		best = win
	}
	return best
}

// twoHanders: cands' two-handers, by ID.
func twoHanders(cands []Candidate) map[int]bool {
	out := map[int]bool{}
	for _, c := range cands {
		if c.TwoHand {
			out[c.ID] = true
		}
	}
	return out
}

// validSet: whether a set can be worn: no off hand beside a two-hander, no two of a unique-equipped group, no ring or
// trinket twice.
func validSet(cands []Candidate) func(Set) bool {
	unique, twoHand := uniqueOf(cands), twoHanders(cands)
	return func(s Set) bool {
		_, off := s["off hand"]
		if (off && twoHand[s["main hand"]]) || !wearable(s, unique) {
			return false
		}
		for _, slot := range []string{"finger", "trinket"} {
			if a := s[slot+" 1"]; a != 0 && a == s[slot+" 2"] {
				return false
			}
		}
		return true
	}
}
