package search

// exhaustive (step 3): race every combination of the top 2 per slot around the step-2 set, rings, trinkets and
// the weapon setup counting as one slot each, and keep the best combination if it wins outside the tie group.
// A slot's top 2 are what it wears and its runner-up in place: the move that does best raced against the set.
func exhaustive(r Racer, best Set, groups []group) Set {
	var slots []group
	var challengers []Set
	var owner []int // owner[i]: the slot challenger i is for
	for _, g := range groups {
		if !g.seed {
			continue // set groups: their pieces are covered slot by slot
		}
		for _, m := range g.moves {
			if next := apply(best, m); !same(next, best) {
				challengers = append(challengers, next)
				owner = append(owner, len(slots))
			}
		}
		slots = append(slots, g)
	}
	second := make([]move, len(slots))
	top := make([]float64, len(slots))
	for i, res := range r.Race(best, challengers) {
		if s := owner[i]; second[s] == nil || res.Delta > top[s] {
			second[s], top[s] = diff(best, res.Set), res.Delta
		}
	}

	combos := []Set{best}
	for _, m := range second {
		if m == nil {
			continue
		}
		for _, c := range combos {
			combos = append(combos, apply(c, m))
		}
	}
	if win, ok := winner(r.Race(best, combos[1:])); ok {
		return win
	}
	return best
}

// diff: the move that turns a into b.
func diff(a, b Set) move {
	m := move{}
	for p, id := range b {
		if a[p] != id {
			m[p] = id
		}
	}
	for p := range a {
		if _, ok := b[p]; !ok {
			m[p] = 0
		}
	}
	return m
}
