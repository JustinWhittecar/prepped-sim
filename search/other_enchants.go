package search

import (
	"cmp"
	"slices"
	"sort"
)

// The kinds of weapon-slot item an enchant can depend on, by the names of Prepped's enchant slot rows.
const (
	OneHand   = "weapon"    // a one-hander in the main hand
	TwoHand   = "twohand"   // a two-hander
	Shield    = "shield"    // off hand
	Held      = "offhand"   // held in the off hand
	OffWeapon = "offweapon" // a weapon in the off hand
)

// OtherEnchants: the enchant values of a kind of weapon the best set doesn't wear, on the weapons they were raced with.
type OtherEnchants struct {
	Kind      string
	Main, Off int // the weapon setup; Off 0 for none
	Values    []EnchantValue
}

// OtherWeaponEnchants: EnchantValues has only the best set's own weapons (a caster holding a one-hander gets no
// two-hander's enchants), but a player may choose another setup, and another filter case's best set may hold one. For
// each kind of weapon the best set doesn't wear, the first of setups that has it goes on the best set, the rest of it
// and its enchants kept, and that slot's enchants race there against no enchant, as EnchantValues races them. An enchant
// upstream can't model is left out. kind: an item's, in the main hand or the off hand. By kind.
func OtherWeaponEnchants(r EnchantRacer, kind func(item int, offHand bool) string, best Set, worn Enchants, allowed []Enchant,
	exclude map[string]bool, setups []Set) []OtherEnchants {
	bySlot, seeds := allowedBySlot(allowed, nil), allowedBySlot(allowed, exclude)
	have := map[string]bool{}
	hands := func(s Set, f func(kind, position string)) {
		for _, p := range []string{"main hand", "off hand"} {
			if k := kind(s[p], p == "off hand"); s[p] != 0 && k != "" {
				f(k, p)
			}
		}
	}
	hands(best, func(k, _ string) { have[k] = true })
	var out []OtherEnchants
	for _, setup := range setups {
		hands(setup, func(k, p string) {
			if have[k] {
				return
			}
			have[k] = true
			set := withWeapons(best, setup)
			values, _ := slotValues(r, set, refit(r, worn, set, seeds), p, bySlot[p])
			if len(values) > 0 {
				out = append(out, OtherEnchants{Kind: k, Main: setup["main hand"], Off: setup["off hand"], Values: values})
			}
		})
	}
	slices.SortFunc(out, func(a, b OtherEnchants) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

// WeaponSetups: the weapon setups a player of best is likely to hold instead of its own, best first, for
// OtherWeaponEnchants: the main hand's rows, the off hand's with best's main hand, the other cases' best sets', then
// each hand's top n candidates by weights not hidden by exclude (off hands with best's one-hander, else the first here).
// Only ones best can wear by the unique-equipped rule.
func WeaponSetups(best Set, rows map[string][]Row, cases []Set, cands []Candidate, exclude map[string]bool, n int) []Set {
	unique := uniqueOf(cands)
	var out []Set
	oneHander := 0
	add := func(main, off int) {
		s := Set{"main hand": main}
		if off != 0 {
			s["off hand"] = off
		}
		if main == 0 || !wearable(withWeapons(best, s), unique) {
			return
		}
		out = append(out, s)
		if off != 0 && oneHander == 0 {
			oneHander = main
		}
	}
	if best["off hand"] != 0 {
		oneHander = best["main hand"]
	}
	for _, r := range rows["main hand"] {
		add(r.ID, r.OffHand)
	}
	if best["off hand"] != 0 {
		for _, r := range rows["off hand"] {
			add(best["main hand"], r.ID)
		}
	}
	for _, c := range cases {
		add(c["main hand"], c["off hand"])
	}
	top := func(slot string) []Candidate {
		var list []Candidate
		for _, c := range cands {
			if c.Slot == slot && !slices.ContainsFunc(c.Filters, func(f string) bool { return exclude[f] }) {
				list = append(list, c)
			}
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].WeightRank < list[j].WeightRank })
		return list[:min(n, len(list))]
	}
	for _, c := range top("main hand") {
		if c.TwoHand {
			add(c.ID, 0)
		} else if oneHander == 0 {
			oneHander = c.ID
		}
	}
	if oneHander != 0 {
		for _, c := range top("off hand") {
			add(oneHander, c.ID)
		}
	}
	return out
}

// withWeapons: best holding setup's weapons and nothing else in either hand.
func withWeapons(best, setup Set) Set {
	return apply(best, move{"main hand": setup["main hand"], "off hand": setup["off hand"]})
}
