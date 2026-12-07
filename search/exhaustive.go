package search

// exhaustive (step 3): race every combination of the top 2 per slot around the step-2 set, rings, trinkets and
// the weapon setup counting as one slot each, and keep the best combination if it wins outside the tie group.
// It also returns that best combination's race against the step-2 set (nil if no slot has a runner-up), and every
// combination in the final race (for step 5b).
// A slot's top 2 are what it wears and its runner-up in place: the move that does best raced against the set.
// The combinations race in chunks, then the chunks' best rows race together (shard.go); with opts.Checks the
// chunks' rows come from the store, raced by shard jobs, and pending is true if it has none yet.
func exhaustive(r Racer, best Set, groups []group, opts Options) (_ Set, _ *Result, finals []Set, pending bool) {
	n := 0 // slots
	var challengers []Set
	var owner []int // owner[i]: the slot challenger i is for
	for _, g := range groups {
		if !g.seed {
			continue // set groups: their pieces are covered slot by slot
		}
		if opts.ExhaustiveSlots > 0 && n == opts.ExhaustiveSlots {
			break // test-only cap: the first ExhaustiveSlots slots
		}
		for _, m := range g.moves {
			if next := apply(best, m); !same(next, best) {
				challengers = append(challengers, next)
				owner = append(owner, n)
			}
		}
		n++
	}
	second := make([]move, n)
	gain := make([]float64, n)
	for i, res := range r.Race(best, challengers) {
		if s := owner[i]; second[s] == nil || res.Delta > gain[s] {
			second[s], gain[s] = diff(best, res.Set), res.Delta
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
	if len(combos) == 1 {
		return best, nil, nil, false
	}
	chunk := opts.ExhaustiveChunk
	if chunk <= 0 {
		chunk = ChunkSize
	}
	check := newCheck(best, combos[1:], chunk)
	var parts []Partial
	if opts.Checks == nil {
		parts = Plan{Checks: []Check{check}}.Shard(r, 0, 1)
	} else {
		var ok bool
		if parts, ok = opts.Checks.lookup(check); !ok {
			return best, nil, nil, true
		}
	}
	results := raceTop(r, best, finalists(parts), ChunkTop)
	var top *Result
	for i := range results {
		if top == nil || results[i].Delta > top.Delta {
			top = &results[i]
		}
	}
	for _, res := range results {
		finals = append(finals, res.Set)
	}
	if win, ok := winner(results); ok {
		return win, top, finals, false
	}
	return best, top, finals, false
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
