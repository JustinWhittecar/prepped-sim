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

// EnchantRacer races one set's enchants at common seeds; Fits says whether an enchant goes on an item (upstream's
// rule, so a two-hand enchant is never raced on a one-hander).
type EnchantRacer interface {
	RaceEnchants(set Set, baseline Enchants, challengers []Enchants) []Result
	Fits(enchant, item int) bool
}

// EnchantPass (spec §5 step 4): seed each position of best with its slot's first allowed enchant that fits the
// item there, then race the slot's other fitting enchants in place, keeping a swap only if it wins outside the tie
// group. Enchants hidden by exclude's filters are left out.
func EnchantPass(r EnchantRacer, best Set, allowed []Enchant, exclude map[string]bool) Enchants {
	bySlot := map[string][]int{}
	for _, e := range allowed {
		if !slices.ContainsFunc(e.Filters, func(f string) bool { return exclude[f] }) {
			bySlot[e.Slot] = append(bySlot[e.Slot], e.ID)
		}
	}
	fitting := map[string][]int{} // position -> the enchants that fit its item, in Prepped's order
	var order []string
	for slot, ids := range bySlot {
		for _, p := range positions(slot) {
			item, ok := best[p]
			if !ok {
				continue
			}
			for _, id := range ids {
				if r.Fits(id, item) {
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

// enchantWinner: the index of the challenger with the biggest gain, if it wins outside the tie group.
func enchantWinner(results []Result) (int, bool) {
	top := -1
	for i, res := range results {
		if res.Delta > TieSE*res.PairedErr && (top < 0 || res.Delta > results[top].Delta) {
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
