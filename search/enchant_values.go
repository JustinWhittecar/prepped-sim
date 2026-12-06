package search

import (
	"math"
	"sort"
)

// EnchantValue is one enchant's simmed value in a slot: the best set wearing it against the same set with no enchant
// in that slot, every other position keeping the best set's enchant.
type EnchantValue struct {
	ID        int // the enchant effect ID, as the export gives it (Enchant.ID)
	Gain      float64
	PairedErr float64
	Tie       bool // |Gain| <= max(TieSE x PairedErr, MinWin): gear's rule, so "≈" no measurable gain
}

// EnchantValues (Prepped's Enchants tab, owner 2026-12-06): for each export slot, every allowed enchant that fits the
// best set's item there, raced against no enchant there in one race at common seeds, best gain first. Every enchant
// is valued, whatever filters hide it (Nexus Crystal, profession, reputation): Prepped hides them by the player's own
// filters. A ring or trinket slot is valued on its first position, keyed by the export slot ("finger"); a slot the
// best set leaves empty, or whose item no enchant fits, has no entry.
func EnchantValues(r EnchantRacer, best Set, worn Enchants, allowed []Enchant) map[string][]EnchantValue {
	bySlot := allowedBySlot(allowed, nil)
	slots := make([]string, 0, len(bySlot))
	for slot := range bySlot {
		slots = append(slots, slot)
	}
	sort.Strings(slots)

	out := map[string][]EnchantValue{}
	for _, slot := range slots {
		p := positions(slot)[0]
		item, ok := best[p]
		if !ok {
			continue
		}
		var ids []int
		seen := map[int]bool{}
		for _, id := range bySlot[slot] {
			if !seen[id] && r.Fits(id, item) {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		bare := copyEnchants(worn)
		delete(bare, p)
		challengers := make([]Enchants, len(ids))
		for i, id := range ids {
			challengers[i] = copyEnchants(bare)
			challengers[i][p] = id
		}
		var values []EnchantValue
		for i, res := range r.RaceEnchants(best, bare, challengers) {
			values = append(values, EnchantValue{ID: ids[i], Gain: res.Delta, PairedErr: res.PairedErr,
				Tie: !wins(math.Abs(res.Delta), res.PairedErr)})
		}
		sort.SliceStable(values, func(i, j int) bool {
			if values[i].Gain != values[j].Gain {
				return values[i].Gain > values[j].Gain
			}
			return values[i].ID < values[j].ID
		})
		out[slot] = values
	}
	return out
}
