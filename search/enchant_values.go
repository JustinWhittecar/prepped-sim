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
	NotSimmed bool // upstream can't model it (EnchantRacer.Simmed): not raced, no Gain; Prepped estimates it
}

// EnchantValues (Prepped's Enchants tab, owner 2026-12-06): for each export slot, every allowed enchant that fits the
// best set's item there, raced against no enchant there in one race at common seeds, best gain first. Every enchant
// is valued, whatever filters hide it (Nexus Crystal, profession, reputation): Prepped hides them by the player's own
// filters. A ring or trinket slot is valued on its first position, keyed by the export slot ("finger"); a slot the
// best set leaves empty, or whose item no enchant fits, has no entry. An enchant that fits but upstream can't model
// isn't raced: it is listed after the valued ones, NotSimmed, in Prepped's order.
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
		if _, ok := best[p]; !ok {
			continue
		}
		values, notSimmed := slotValues(r, best, worn, p, bySlot[slot])
		if len(values)+len(notSimmed) > 0 {
			out[slot] = append(values, notSimmed...)
		}
	}
	return out
}

// slotValues: of ids, each enchant that fits set's item at position p, raced against no enchant there in one race, the
// other positions keeping worn's; best gain first. notSimmed: the ones that fit but upstream can't model, unraced.
func slotValues(r EnchantRacer, set Set, worn Enchants, p string, all []int) (values, notSimmed []EnchantValue) {
	var ids []int
	seen := map[int]bool{}
	for _, id := range all {
		if seen[id] || !r.Fits(id, set[p]) {
			continue
		}
		seen[id] = true
		if r.Simmed(id) {
			ids = append(ids, id)
		} else {
			notSimmed = append(notSimmed, EnchantValue{ID: id, NotSimmed: true})
		}
	}
	if len(ids) == 0 {
		return nil, notSimmed
	}
	bare := copyEnchants(worn)
	delete(bare, p)
	challengers := make([]Enchants, len(ids))
	for i, id := range ids {
		challengers[i] = copyEnchants(bare)
		challengers[i][p] = id
	}
	for i, res := range r.RaceEnchants(set, bare, challengers) {
		values = append(values, EnchantValue{ID: ids[i], Gain: res.Delta, PairedErr: res.PairedErr,
			Tie: !wins(math.Abs(res.Delta), res.PairedErr)})
	}
	sort.SliceStable(values, func(i, j int) bool {
		if values[i].Gain != values[j].Gain {
			return values[i].Gain > values[j].Gain
		}
		return values[i].ID < values[j].ID
	})
	return values, notSimmed
}
