package search

import (
	"slices"
	"sort"
)

// Enchants: the enchant worn in each set position (position -> upstream's enchant effect ID, ItemSpec.enchant).
type Enchants map[string]int

// Enchant is one enchant Prepped's rules make available (no Nexus enchants; rep and pattern checks as filters),
// from its export, in Prepped's order: a slot's first that fits is its default.
type Enchant struct {
	ID      int      `json:"id"` // the enchant effect ID (SpellItemEnchantment), not the scroll's item or the recipe's spell
	Name    string   `json:"name"`
	Slot    string   `json:"slot"`    // an export slot, as Candidate.Slot: "finger" covers both rings
	Filters []string `json:"filters"` // every Prepped filter that hides it ("reputation", "profession", ...)
}

// EnchantRacer races one set's enchants at common seeds, and sets wearing enchants (RaceEnchanted: challenger i
// wearing enchants[i] against baseline wearing baseEnchants); Fits says whether an enchant goes on an item
// (upstream's rule, so a two-hand enchant is never raced on a one-hander); Simmed says whether upstream can model
// an enchant at all: one it can't would race as no enchant, a confident "≈ 0" for an enchant it never applied, so
// it is never worn or raced (spec §10).
type EnchantRacer interface {
	RaceEnchants(set Set, baseline Enchants, challengers []Enchants) []Result
	RaceEnchanted(baseline Set, baseEnchants Enchants, challengers []Set, enchants []Enchants) []Result
	Fits(enchant, item int) bool
	Simmed(enchant int) bool
}

// usable: the enchant goes on the item and upstream models it, so it may be worn and raced there.
func usable(r EnchantRacer, enchant, item int) bool {
	return r.Simmed(enchant) && r.Fits(enchant, item)
}

// EnchantPass (spec §5 step 4): seed each position of best with its slot's first allowed enchant that fits the
// item there, then race the slot's other fitting enchants in place, keeping a swap only if it wins outside the tie
// group. Enchants hidden by exclude's filters are left out.
func EnchantPass(r EnchantRacer, best Set, allowed []Enchant, exclude map[string]bool) Enchants {
	bySlot := allowedBySlot(allowed, exclude)
	fitting := map[string][]int{} // position -> the enchants that fit its item, in Prepped's order
	var order []string
	for slot, ids := range bySlot {
		for _, p := range positions(slot) {
			item, ok := best[p]
			if !ok {
				continue
			}
			for _, id := range ids {
				if usable(r, id, item) {
					fitting[p] = append(fitting[p], id)
				}
			}
			if len(fitting[p]) > 0 {
				order = append(order, p)
			}
		}
	}
	sort.Strings(order)

	worn := Enchants{}
	for _, p := range order {
		worn[p] = fitting[p][0]
	}
	for _, p := range order {
		var challengers []Enchants
		for _, id := range fitting[p][1:] {
			c := copyEnchants(worn)
			c[p] = id
			challengers = append(challengers, c)
		}
		if i, ok := enchantWinner(r.RaceEnchants(best, worn, challengers)); ok {
			worn = challengers[i]
		}
	}
	return worn
}

// allowedBySlot: each export slot's enchants not hidden by exclude's filters, in Prepped's order.
func allowedBySlot(allowed []Enchant, exclude map[string]bool) map[string][]int {
	bySlot := map[string][]int{}
	for _, e := range allowed {
		if !slices.ContainsFunc(e.Filters, func(f string) bool { return exclude[f] }) {
			bySlot[e.Slot] = append(bySlot[e.Slot], e.ID)
		}
	}
	return bySlot
}

// refit: the enchants set wears when it is the best set with some items swapped: each position keeps the best
// set's enchant if it fits the item there, else takes its slot's first allowed enchant that fits (none if none does),
// skipping what upstream can't model.
func refit(r EnchantRacer, worn Enchants, set Set, bySlot map[string][]int) Enchants {
	out := Enchants{}
	for p, item := range set {
		if e, ok := worn[p]; ok && usable(r, e, item) {
			out[p] = e
			continue
		}
		for _, e := range bySlot[pairName(p)] {
			if usable(r, e, item) {
				out[p] = e
				break
			}
		}
	}
	return out
}

// enchantWinner: the index of the challenger with the biggest gain, if it wins outside the tie group.
func enchantWinner(results []Result) (int, bool) {
	top := -1
	for i, res := range results {
		if wins(res.Delta, res.PairedErr) && (top < 0 || res.Delta > results[top].Delta) {
			top = i
		}
	}
	return top, top >= 0
}

func copyEnchants(e Enchants) Enchants {
	out := make(Enchants, len(e))
	for k, v := range e {
		out[k] = v
	}
	return out
}
