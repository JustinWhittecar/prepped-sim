package main

import (
	"fmt"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// otherEnchants: the enchant values of the kinds of weapon the best set doesn't hold (search.OtherWeaponEnchants), on the
// setups the run ranked, its other cases' and the first rows by weights. The rankings don't need them: if a race fails,
// the run goes on without them, with a warning.
func otherEnchants(r search.EnchantRacer, out search.Outcome, cases []emit.Case, cands []search.Candidate, known []search.Enchant,
	exclude map[string]bool, rows int) (others []search.OtherEnchants) {
	if len(known) == 0 {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			fmt.Printf("::warning::no enchant values for the weapons the best set doesn't hold: %v\n", p)
			others = nil
		}
	}()
	start := time.Now()
	var sets []search.Set
	for _, c := range cases {
		sets = append(sets, c.Best)
	}
	setups := search.WeaponSetups(out.Best, out.Rows, sets, cands, exclude, rows)
	others = search.OtherWeaponEnchants(r, engine.WeaponKind, out.Best, out.Enchants, known, exclude, setups)
	fmt.Printf("enchant values for other weapons: %d kinds, %s\n", len(others), time.Since(start).Round(time.Second))
	return others
}
