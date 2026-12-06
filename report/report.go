// Package report compares two runs' rankings: a markdown change report for the Prepped PR and a player changelog
// line for the release notes (spec §9).
package report

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Provenance: what a run was built from. The first six are the stamp the report prints; the last three are
// fingerprints of the inputs (a commit or a hash), compared to find the cause of a move.
type Provenance struct {
	UpstreamTag   string
	Seed          int64
	GoVersion     string
	RunnerImage   string
	LedgerVersion string
	RunID         string
	ItemData      string // Prepped's candidate export
	Profile       string // the reference profile
	Overrides     string
}

// Row is one item in a slot's ranking against the best set: search.Row, field for field.
type Row struct {
	ID        int
	Delta     float64
	PairedErr float64
	Tie       bool
}

// Run is one spec, tier and encounter's result. From search: Best = Outcome.Best, Rows = Outcome.Rows (each
// search.Row copied), Names = each search.Candidate's ID -> Name. BestDPS is the best set's absolute DPS,
// Estimated the IDs of candidates missing upstream.
type Run struct {
	Spec, Tier, Encounter string
	Provenance            Provenance
	Best                  map[string]int // set position -> item ID
	BestDPS               float64
	Rows                  map[string][]Row // export slot -> ranking
	Names                 map[int]string
	Estimated             []int
}

// Diff: the change report from old to new, and the player changelog line ("" when no pick moved).
func Diff(old, new []Run) (markdown, changelog string) {
	var md, log strings.Builder
	for _, n := range new {
		o, _ := find(old, n)
		fmt.Fprintf(&md, "## %s, %s, %s\n\n", n.Spec, n.Tier, n.Encounter)
		var lines []string
		for _, m := range moves(o, n) {
			fmt.Fprintf(&md, "- %s replaces %s: +%.1f DPS (+%.1f%%)", n.name(m.to), o.name(m.from), m.gain, m.percent)
			if m.tie {
				md.WriteString(", ≈ within the noise\n")
				continue // players see both as "≈ BiS"
			}
			md.WriteString("\n")
			lines = append(lines, fmt.Sprintf("%s replaces %s (+%.1f%%)", n.name(m.to), o.name(m.from), m.percent))
		}
		if len(lines) > 0 {
			fmt.Fprintf(&log, "%s: %s", n.Spec, strings.Join(lines, "; "))
		}
	}
	return md.String(), log.String()
}

// find: the run in runs for r's spec, tier and encounter.
func find(runs []Run, r Run) (Run, bool) {
	for _, o := range runs {
		if o.Spec == r.Spec && o.Tier == r.Tier && o.Encounter == r.Encounter {
			return o, true
		}
	}
	return Run{}, false
}

// move: a pick that changed between the runs, and how far the old pick now races behind the new best set.
type move struct {
	from, to      int
	gain, percent float64
	tie           bool // the new run ties the old pick with the new one
}

// moves: in each export slot, each item the new set wears that the old didn't, against one the old set wore that
// the new doesn't, in slot order. A ring or trinket pair compares as a pair, whichever positions its items fill.
func moves(o, n Run) []move {
	was, now := bySlot(o.Best), bySlot(n.Best)
	var slots []string
	for s := range now {
		slots = append(slots, s)
	}
	sort.Strings(slots)
	var out []move
	for _, s := range slots {
		left, came := without(was[s], now[s]), without(now[s], was[s])
		for i := range min(len(left), len(came)) {
			m := move{from: left[i], to: came[i]}
			before, _ := row(o.Rows[s], m.to)
			after, _ := row(n.Rows[s], m.from)
			if before.Tie && after.Tie {
				continue // within the noise both times: the two items tie, whichever is worn
			}
			m.gain, m.tie = -after.Delta, after.Tie
			m.percent = 100 * m.gain / n.BestDPS
			out = append(out, m)
		}
	}
	return out
}

// bySlot: the set's items by export slot ("finger 1" and "finger 2" are "finger"), lowest ID first.
func bySlot(set map[string]int) map[string][]int {
	out := map[string][]int{}
	for p, id := range set {
		s := strings.TrimSuffix(strings.TrimSuffix(p, " 1"), " 2")
		out[s] = append(out[s], id)
	}
	for _, ids := range out {
		sort.Ints(ids)
	}
	return out
}

// without: the items of a not in b.
func without(a, b []int) []int {
	var out []int
	for _, id := range a {
		if !slices.Contains(b, id) {
			out = append(out, id)
		}
	}
	return out
}

// row: id's row in a slot's ranking.
func row(rows []Row, id int) (Row, bool) {
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return Row{}, false
}

func (r Run) name(id int) string {
	if n, ok := r.Names[id]; ok {
		return n
	}
	return fmt.Sprintf("item %d", id)
}
