package search

import (
	"slices"
	"sort"
)

// NearDPS: an alternative within this many DPS of the best set is a near tie, offered beside it (spec §5 step 5b;
// user, 2026-12-06: treat a near tie like a tie, within 2 DPS). Prepped's tie rule then lets a worn one win.
const NearDPS = 2.0

// MaxNear: the near alternatives kept per filter case, best first.
const MaxNear = 3

// NearDepth: each slot's top candidates by weights that set completions draw pieces from (emit's Rows: the items a
// player sees ranked).
const NearDepth = 15

// Near is one multi-slot alternative to the best set that loses by NearDPS or less (step 5b).
type Near struct {
	Set       Set     // the whole alternative set: the best set with some slots swapped
	Delta     float64 // its DPS against the best set (>= -NearDPS)
	PairedErr float64
	SetID     int // the item set it completes; 0 for one of step 3's combinations
	Pieces    int // how many of SetID's pieces it wears
}

// near (step 5b): the best set's near alternatives, raced against it with race: set completions, then others
// (step 3's finalists), each once, and only those that swap in two or more items: one swapped item is a row. A set completion takes, for each n from 2 up to
// the set's pieces in distinct slots among cands' top NearDepth per slot, the n pieces that lose least raced in
// place, keeping the pieces best already wears. Kept: Delta >= -NearDPS, best first, at most MaxNear.
func near(race func(Set, []Set) []Result, cands []Candidate, best Set, others []Set) []Near {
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
		return nil
	}
	challengers := make([]Set, len(alts))
	for i, a := range alts {
		challengers[i] = a.set
	}
	var out []Near
	for i, res := range race(best, challengers) {
		if res.Delta >= -NearDPS {
			out = append(out, Near{Set: alts[i].set, Delta: res.Delta, PairedErr: res.PairedErr, SetID: alts[i].setID, Pieces: alts[i].pieces})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Delta > out[j].Delta })
	return out[:min(len(out), MaxNear)]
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
	valid := func(s Set) bool { _, off := s["off hand"]; return !(off && twoHand[s["main hand"]]) }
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

	// Every unworn piece of a set with two or more slots, raced in place (a ring or trinket in either position).
	var challengers []Set
	var owner []int // owner[i]: the piece challenger i is for
	for _, bySlot := range pieces {
		if len(bySlot) < 2 {
			continue
		}
		for slot, list := range bySlot {
			for _, c := range list {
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
		// Each slot's piece: the one worn, else the unworn one that loses least in place.
		type pick struct {
			move  move // nil: worn
			delta float64
		}
		var picks []pick
		for _, slot := range sortedSlots(pieces[id]) {
			var p *pick
			for _, c := range pieces[id][slot] {
				if worn[c.ID] {
					p = &pick{}
					break
				}
				if ip, ok := place[c.ID]; ok && (p == nil || ip.delta > p.delta) {
					p = &pick{ip.move, ip.delta}
				}
			}
			if p != nil {
				picks = append(picks, *p)
			}
		}
		if len(picks) < 2 {
			continue
		}
		sort.SliceStable(picks, func(i, j int) bool {
			if (picks[i].move == nil) != (picks[j].move == nil) {
				return picks[i].move == nil
			}
			return picks[i].delta > picks[j].delta
		})
		for n := 2; n <= len(picks); n++ {
			s := best
			for _, p := range picks[:n] {
				if p.move != nil {
					s = apply(s, p.move)
				}
			}
			if !same(s, best) && valid(s) {
				out = append(out, completion{s, id, n})
			}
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
