package search

import (
	"maps"
	"math"
	"slices"
	"sort"
)

// NearShare: an alternative within this share of the best set's figure is a near tie, offered beside it (spec §5
// step 5b; owner 2026-12-07: 0.5%, shared by every role: about 4.8 DPS on cat, 7 TMI on bear). Prepped's tie rule
// then lets a worn one win. It replaced a flat 2 DPS (user 2026-12-06) and the tank's provisional 20 TMI.
const NearShare = 0.005

// NearDPS: the window when no NearBase is set (tests, and runs from before NearShare): a flat 2.
const NearDPS = 2.0

// NearBase: the best set's figure the window is NearShare of (DPS, a healer's HPS, a tank's score -TMI: its size
// counts), asked after near's race against best. A run sets it for its racer before the search; nil: NearDPS.
var NearBase func(best Set) float64

// nearWindow: how far behind best a near alternative may be, in the run's unit.
func nearWindow(best Set) float64 {
	if NearBase == nil {
		return NearDPS
	}
	return NearShare * math.Abs(NearBase(best))
}

// MaxNear: the near alternatives kept per filter case, best first (coordinator, 2026-12-06: 8).
const MaxNear = 8

// MaxSubsets: the set completions raced per item set: its subsets of two or more unworn pieces whose in-place
// losses sum least. Feralheart on cat has about 2,000 subsets; the one a player wears ranks about 17th.
const MaxSubsets = 64

// SlotOptions: the unworn pieces of one set a slot offers, least loss in place first. It bounds the subsets
// enumerated to (SlotOptions+1)^slots.
const SlotOptions = 3

// NearDepth: each slot's top candidates by weights that set completions draw pieces from (emit's default Rows: the items a
// player sees ranked).
const NearDepth = 15

// Near is one multi-slot alternative to the best set that loses by nearWindow or less (step 5b).
type Near struct {
	Set       Set     // the whole alternative set: the best set with some slots swapped
	Delta     float64 // its DPS (tank: score) against the best set (>= -nearWindow)
	PairedErr float64
	SetID     int // the item set it completes; 0 for one of step 3's combinations
	Pieces    int // how many of SetID's pieces it wears
}

// near (step 5b): the best set's near alternatives, raced against it with race: set completions, then others
// (step 3's finalists), each once, and only those that swap in two or more items (one swapped item is a row). A
// set completion is a subset of two or more of an item set's unworn pieces, one per slot, from cands' top NearDepth
// per slot, with the pieces best already wears kept (see completions). An alternative that wins outside the tie
// group is a miss of the search, returned apart; the rest with Delta >= -nearWindow(best) are near, best first, at most
// MaxNear. Misses are best first.
func near(race func(Set, []Set) []Result, cands []Candidate, best Set, others []Set) (nears, misses []Near) {
	type alt struct {
		set           Set
		setID, pieces int
	}
	var alts []alt
	add := func(a alt) {
		if swapped(best, a.set) < 2 || slices.ContainsFunc(alts, func(b alt) bool { return same(a.set, b.set) }) {
			return
		}
		alts = append(alts, a)
	}
	for _, c := range completions(race, cands, best) {
		add(alt{c.set, c.setID, c.pieces})
	}
	for _, o := range others {
		add(alt{set: align(o, best)})
	}
	if len(alts) == 0 {
		return nil, nil
	}
	challengers := make([]Set, len(alts))
	for i, a := range alts {
		challengers[i] = a.set
	}
	results := race(best, challengers)
	window := nearWindow(best)
	for i, res := range results {
		n := Near{Set: alts[i].set, Delta: res.Delta, PairedErr: res.PairedErr, SetID: alts[i].setID, Pieces: alts[i].pieces}
		switch {
		case wins(res.Delta, res.PairedErr):
			misses = append(misses, n)
		case res.Delta >= -window:
			nears = append(nears, n)
		}
	}
	byDelta := func(l []Near) {
		sort.SliceStable(l, func(i, j int) bool { return l[i].Delta > l[j].Delta })
	}
	byDelta(nears)
	byDelta(misses)
	return nears[:min(len(nears), MaxNear)], misses
}

// MaxAdopt: how many times a case without rows takes a missed alternative as its best set before it stops and
// keeps the rest as misses.
const MaxAdopt = 5

// nearOrAdopt (step 5b): best's near alternatives; with adopt (a case without rows), a winning alternative becomes
// the best set (re-raced with racing(best)) and near is raced again around it, at most MaxAdopt times.
func nearOrAdopt(racing func(Set) func(Set, []Set) []Result, cands []Candidate, best Set, others []Set, adopt bool) (Set, []Near, []Near) {
	for i := 0; ; i++ {
		nears, misses := near(racing(best), cands, best, others)
		if !adopt || len(misses) == 0 || i == MaxAdopt {
			return best, nears, misses
		}
		best = misses[0].Set
	}
}

type completion struct {
	set           Set
	setID, pieces int
}

// completions: each item set's completions around best (see near), sets by ID, fewest pieces first.
func completions(race func(Set, []Set) []Result, cands []Candidate, best Set) []completion {
	twoHand := map[int]bool{}
	for _, c := range cands {
		twoHand[c.ID] = c.TwoHand
	}
	unique := uniqueOf(cands)
	valid := func(s Set) bool {
		_, off := s["off hand"]
		return !(off && twoHand[s["main hand"]]) && wearable(s, unique)
	}
	worn := map[int]bool{}
	for _, id := range best {
		worn[id] = true
	}

	// Each set's pieces by export slot, from each slot's top NearDepth.
	pieces := map[int]map[string][]Candidate{}
	for slot, list := range ranked(cands) {
		for _, c := range list[:min(len(list), NearDepth)] {
			if c.SetID == 0 {
				continue
			}
			if pieces[c.SetID] == nil {
				pieces[c.SetID] = map[string][]Candidate{}
			}
			pieces[c.SetID][slot] = append(pieces[c.SetID][slot], c)
		}
	}

	// Every unworn piece of a set with two or more slots, raced in place (a ring or trinket in either position),
	// sets by ID and slots by name: the same request every run, so a later job replays it from the memo.
	var challengers []Set
	var owner []int // owner[i]: the piece challenger i is for
	for _, id := range slices.Sorted(maps.Keys(pieces)) {
		bySlot := pieces[id]
		if len(bySlot) < 2 {
			continue
		}
		for _, slot := range sortedSlots(bySlot) {
			for _, c := range bySlot[slot] {
				if worn[c.ID] {
					continue
				}
				for _, m := range pieceMoves(c, slot) {
					if s := apply(best, m); valid(s) {
						challengers = append(challengers, s)
						owner = append(owner, c.ID)
					}
				}
			}
		}
	}
	type inPlace struct {
		move  move
		delta float64
	}
	place := map[int]inPlace{} // piece -> its best move in place
	if len(challengers) > 0 {
		for i, res := range race(best, challengers) {
			if p, ok := place[owner[i]]; !ok || res.Delta > p.delta {
				place[owner[i]] = inPlace{diff(best, challengers[i]), res.Delta}
			}
		}
	}

	ids := make([]int, 0, len(pieces))
	for id := range pieces {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var out []completion
	for _, id := range ids {
		// Each slot the set wears no piece in offers its unworn pieces, least loss in place first, at most
		// SlotOptions of them.
		type option struct {
			move  move
			delta float64
		}
		wornPieces := 0
		var choices [][]option
		for _, slot := range sortedSlots(pieces[id]) {
			var opts []option
			wears := false
			for _, c := range pieces[id][slot] {
				if worn[c.ID] {
					wears = true
				} else if ip, ok := place[c.ID]; ok {
					opts = append(opts, option{ip.move, ip.delta})
				}
			}
			if wears {
				wornPieces++
				continue
			}
			sort.SliceStable(opts, func(i, j int) bool { return opts[i].delta > opts[j].delta })
			if len(opts) > 0 {
				choices = append(choices, opts[:min(len(opts), SlotOptions)])
			}
		}
		// Every subset of two or more of those slots, one piece each, by its estimated loss (the in-place
		// losses summed), least first; the first MaxSubsets valid ones.
		type subset struct {
			set      Set
			estimate float64
			n        int
		}
		var subs []subset
		var walk func(i int, s Set, est float64, n int)
		walk = func(i int, s Set, est float64, n int) {
			if i == len(choices) {
				if n >= 2 && valid(s) {
					subs = append(subs, subset{s, est, n})
				}
				return
			}
			walk(i+1, s, est, n)
			for _, o := range choices[i] {
				walk(i+1, apply(s, o.move), est+o.delta, n+1)
			}
		}
		walk(0, best, 0, 0)
		sort.SliceStable(subs, func(i, j int) bool { return subs[i].estimate > subs[j].estimate })
		for _, sub := range subs[:min(len(subs), MaxSubsets)] {
			out = append(out, completion{sub.set, id, wornPieces + sub.n})
		}
	}
	return out
}

// pieceMoves: the moves that put c, an export slot's item, in place: either position of a pair slot; a two-hander
// empties the off hand.
func pieceMoves(c Candidate, slot string) []move {
	if slot == "main hand" && c.TwoHand {
		return []move{{"main hand": c.ID, "off hand": 0}}
	}
	var out []move
	for _, p := range positions(slot) {
		out = append(out, move{p: c.ID})
	}
	return out
}

func sortedSlots[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// align: s with each ring and trinket pair ordered to match best's positions where they share an item, so the
// slots that differ are only the ones swapped.
func align(s, best Set) Set {
	out := apply(s, move{})
	for _, slot := range []string{"finger", "trinket"} {
		p1, p2 := slot+" 1", slot+" 2"
		a1, a2 := s[p1], s[p2]
		if (a1 == best[p1] && a1 != 0) || (a2 == best[p2] && a2 != 0) {
			continue
		}
		if (a1 != 0 && a1 == best[p2]) || (a2 != 0 && a2 == best[p1]) {
			delete(out, p1)
			delete(out, p2)
			if a2 != 0 {
				out[p1] = a2
			}
			if a1 != 0 {
				out[p2] = a1
			}
		}
	}
	return out
}

// swapped: how many items s wears that best doesn't (an emptied position counts none).
func swapped(best, s Set) int {
	n := 0
	for _, id := range diff(best, align(s, best)) {
		if id != 0 {
			n++
		}
	}
	return n
}

// Swap: the positions alt fills differently from best, with what it wears there (0: left empty).
func Swap(best, alt Set) map[string]int { return diff(best, alt) }
