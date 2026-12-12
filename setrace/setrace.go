// Package setrace races a spec's weights-only BiS against the sim's best set, whole, at common seeds (issue #40,
// SPEC §7's 1% rule): a DPS spec keeps its sim only while weights-only BiS costs more than 1% of the sim's best set
// on the reference or the raid case. Summing single-swap rows double-counts set bonuses; a whole-set race doesn't.
package setrace

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// Threshold: the gap, in percent of the sim's best set, above which a DPS spec keeps its sim (owner 2026-12-10).
const Threshold = 1.0

// Export is Prepped's setrace export (`luajit tools/sim_export.lua <Class> <SPEC> setrace`): per case of the spec's
// sim run, Bis.pick's weights-only set with the case's filters ticked and the case's best set.
type Export struct {
	Spec     string            `json:"spec"`
	Upstream string            `json:"upstream"` // the sim run's upstream tag
	Run      string            `json:"run"`      // the sim run's date
	DPS      float64           `json:"dps"`      // the run's reference best set DPS, as Prepped holds it
	Cases    []Case            `json:"cases"`
	Names    map[string]string `json:"names"` // item ID -> name, for every item in either set
}

// Case is one filter case: "reference" (cases[1]) or "raid" (every raid ticked).
type Case struct {
	Name    string     `json:"name"`
	Filters string     `json:"filters"` // the case's filter combination, "darkmoon+profession+pvp"
	Weights search.Set `json:"weights"`
	Sim     search.Set `json:"sim"`
}

// Diff is one slot where the sets differ: a ring or trinket pair counts as one slot ("finger", "trinket"), whichever
// position each item is in; 0 is an empty slot.
type Diff struct {
	Position string `json:"position"`
	Weights  int    `json:"weights"`
	Sim      int    `json:"sim"`
}

// Row is one spec's case: both sets' DPS, wearing their own enchants (search.EnchantPass) and the full consumable plan,
// and the gap, the sim's best set minus the weights' set (positive: the sim's set is ahead).
type Row struct {
	Spec       string  `json:"spec"`
	Case       string  `json:"case"`
	Filters    string  `json:"filters"`
	SimDPS     float64 `json:"simDPS"`
	WeightsDPS float64 `json:"weightsDPS"`
	Gap        float64 `json:"gap"`
	GapPct     float64 `json:"gapPct"`
	PairedSE   float64 `json:"pairedSE"`
	Diffs      []Diff  `json:"diffs"`
	// Substituted: the weights' items the engine lacks (they can't be raced); the sim's item in that slot was worn in
	// their place, so the gap leaves their slots out.
	Substituted []int `json:"substituted,omitempty"`
	// StatsOnly: the weights' trinkets whose effect upstream has no code for, raced on their stats alone.
	StatsOnly []int                      `json:"statsOnly,omitempty"`
	Enchants  map[string]search.Enchants `json:"enchants"` // "weights" and "sim": each set's enchants
	Names     map[string]string          `json:"names,omitempty"`
	Sets      map[string]search.Set      `json:"sets,omitempty"` // "weights" (as raced) and "sim"
}

// pairs: the positions raced as an unordered pair.
var pairs = map[string][2]string{"finger": {"finger 1", "finger 2"}, "trinket": {"trinket 1", "trinket 2"}}

func pairOf(pos string) (string, bool) {
	for name, p := range pairs {
		if pos == p[0] || pos == p[1] {
			return name, true
		}
	}
	return "", false
}

// Diffs: the slots where w and s differ, by position name; a ring or trinket pair compared as a pair.
func Diffs(w, s search.Set) []Diff {
	var out []Diff
	seen := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(union(w, s))) {
		if name, ok := pairOf(p); ok {
			if seen[name] {
				continue
			}
			seen[name] = true
			pw, ps := pairItems(w, name), pairItems(s, name)
			ew, es := minus(pw, ps), minus(ps, pw)
			for i := range max(len(ew), len(es)) {
				out = append(out, Diff{name, at(ew, i), at(es, i)})
			}
			continue
		}
		if w[p] != s[p] {
			out = append(out, Diff{p, w[p], s[p]})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Position < out[b].Position })
	return out
}

func union(a, b search.Set) map[string]bool {
	out := map[string]bool{}
	for p := range a {
		out[p] = true
	}
	for p := range b {
		out[p] = true
	}
	return out
}

func pairItems(s search.Set, name string) []int {
	var out []int
	for _, p := range pairs[name] {
		if id, ok := s[p]; ok && id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// minus: a's items not in b, counting duplicates.
func minus(a, b []int) []int {
	left := slices.Clone(b)
	var out []int
	for _, x := range a {
		if i := slices.Index(left, x); i >= 0 {
			left = slices.Delete(left, i, i+1)
			continue
		}
		out = append(out, x)
	}
	return out
}

func at(xs []int, i int) int {
	if i < len(xs) {
		return xs[i]
	}
	return 0
}

// Substitute: w with every item known says the engine lacks replaced by the sim's item in its slot (a ring or trinket
// by the sim's pair item w doesn't wear; a weapon by the sim's whole weapon setup), and the IDs replaced, sorted.
// w is not changed.
func Substitute(w, s search.Set, known func(int) bool) (search.Set, []int) {
	out := maps.Clone(w)
	var subs []int
	weapons := false
	for _, p := range slices.Sorted(maps.Keys(w)) {
		id := w[p]
		if id == 0 || known(id) {
			continue
		}
		subs = append(subs, id)
		if name, ok := pairOf(p); ok {
			delete(out, p)
			if left := minus(pairItems(s, name), pairItems(out, name)); len(left) > 0 {
				out[p] = left[0]
			}
			continue
		}
		if p == "main hand" || p == "off hand" {
			weapons = true
			continue
		}
		delete(out, p)
		if sid, ok := s[p]; ok {
			out[p] = sid
		}
	}
	if weapons {
		for _, p := range []string{"main hand", "off hand"} {
			delete(out, p)
			if sid, ok := s[p]; ok {
				out[p] = sid
			}
		}
	}
	slices.Sort(subs)
	return out, subs
}

// Inputs: what Compare races with.
type Inputs struct {
	Racer    search.EnchantRacer // engine.Racer: races sets wearing enchants, and the enchant pass
	Baseline func() float64      // the last race's baseline DPS (engine.Racer.BaselineDPS)
	Enchants []search.Enchant    // Prepped's allowed enchants (sim_export.lua enchants); none: both sets unenchanted
	Exclude  map[string]bool     // the enchant filters the sim's runs leave out (search.ReferenceFilters)
	// Known: whether the engine has the item; StatsOnly: why a trinket's effect is not modelled, "" if it is.
	Known     func(int) bool
	StatsOnly func(int) string
}

// Compare races case c's weights-only set against its sim best set, each wearing the enchants the sim's enchant pass
// gives it (search.EnchantPass, as the sim's run enchants its best set), at the racer's seed and precision.
func Compare(in Inputs, spec string, c Case) Row {
	w, subs := Substitute(c.Weights, c.Sim, in.Known)
	simEnch := search.EnchantPass(in.Racer, c.Sim, in.Enchants, in.Exclude)
	diffs := Diffs(c.Weights, c.Sim)
	wEnch := simEnch
	if len(Diffs(w, c.Sim)) > 0 {
		wEnch = search.EnchantPass(in.Racer, w, in.Enchants, in.Exclude)
	}
	res := in.Racer.RaceEnchanted(c.Sim, simEnch, []search.Set{w}, []search.Enchants{wEnch})[0]
	simDPS := in.Baseline()
	var statsOnly []int
	for _, p := range slices.Sorted(maps.Keys(w)) {
		if id := w[p]; in.StatsOnly(id) != "" {
			statsOnly = append(statsOnly, id)
		}
	}
	r := Row{Spec: spec, Case: c.Name, Filters: c.Filters, SimDPS: simDPS, WeightsDPS: simDPS + res.Delta,
		Gap: -res.Delta, PairedSE: res.PairedErr, Diffs: diffs, Substituted: subs, StatsOnly: statsOnly,
		Enchants: map[string]search.Enchants{"weights": wEnch, "sim": simEnch},
		Sets:     map[string]search.Set{"weights": w, "sim": c.Sim}}
	if simDPS != 0 {
		r.GapPct = 100 * r.Gap / simDPS
	}
	return r
}

// Verdict: one spec's rule outcome. Keep: a case's gap is over Threshold. Missing: the cases it has no row for.
type Verdict struct {
	Keep    bool
	Missing []string
}

// Verdicts by spec, from its rows.
func Verdicts(rows []Row) map[string]Verdict {
	have := map[string]map[string]bool{}
	out := map[string]Verdict{}
	for _, r := range rows {
		if have[r.Spec] == nil {
			have[r.Spec] = map[string]bool{}
		}
		have[r.Spec][r.Case] = true
		v := out[r.Spec]
		v.Keep = v.Keep || r.GapPct > Threshold
		out[r.Spec] = v
	}
	for spec, h := range have {
		v := out[spec]
		for _, c := range []string{"reference", "raid"} {
			if !h[c] {
				v.Missing = append(v.Missing, c)
			}
		}
		out[spec] = v
	}
	return out
}

// Markdown: the rows as a table, each row's differing slots, and the rule's verdict per spec. names: item names by ID
// for items a row's own Names lacks.
func Markdown(rows []Row, names map[string]string) string {
	var b strings.Builder
	b.WriteString("| Spec | Case | Weights DPS | Sim DPS | Gap | Gap % | SE |\n|---|---|---:|---:|---:|---:|---:|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %.1f | %.1f | %.1f | %.2f%% | %.1f |\n", r.Spec, r.Case, r.WeightsDPS, r.SimDPS, r.Gap, r.GapPct, r.PairedSE)
	}
	name := func(r Row, id int) string {
		if id == 0 {
			return "empty"
		}
		k := fmt.Sprint(id)
		n := r.Names[k]
		if n == "" {
			n = names[k]
		}
		if n == "" {
			n = "?"
		}
		return fmt.Sprintf("%s (%d)", n, id)
	}
	b.WriteString("\nSlots that differ (weights -> sim):\n\n")
	for _, r := range rows {
		var parts []string
		for _, d := range r.Diffs {
			parts = append(parts, fmt.Sprintf("%s: %s -> %s", d.Position, name(r, d.Weights), name(r, d.Sim)))
		}
		if len(parts) == 0 {
			parts = []string{"none (same set)"}
		}
		line := fmt.Sprintf("- %s, %s: %s", r.Spec, r.Case, strings.Join(parts, "; "))
		if len(r.Substituted) > 0 {
			line += fmt.Sprintf(" [not raced, the sim's item worn instead: %v]", r.Substituted)
		}
		if len(r.StatsOnly) > 0 {
			line += fmt.Sprintf(" [raced on stats alone, effect not modelled: %v]", r.StatsOnly)
		}
		b.WriteString(line + "\n")
	}
	v := Verdicts(rows)
	var drop, keep, partial []string
	for _, spec := range slices.Sorted(maps.Keys(v)) {
		switch {
		case v[spec].Keep:
			keep = append(keep, spec)
		case len(v[spec].Missing) > 0:
			partial = append(partial, fmt.Sprintf("%s (no %s case)", spec, strings.Join(v[spec].Missing, ", ")))
		default:
			drop = append(drop, spec)
		}
	}
	fmt.Fprintf(&b, "\nOver %.0f%% in either case (keeps its sim): %s\n\n", Threshold, list(keep))
	fmt.Fprintf(&b, "Under %.0f%% in both cases (can drop the sim): %s\n", Threshold, list(drop))
	if len(partial) > 0 {
		fmt.Fprintf(&b, "\nUnder %.0f%% but a case is missing: %s\n", Threshold, list(partial))
	}
	return b.String()
}

func list(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}
