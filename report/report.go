// Package report compares two runs' rankings: a markdown change report for the Prepped PR and a player changelog
// line for the release notes (spec §9).
package report

import (
	"fmt"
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

// moves: each set position whose item changed, in position order.
func moves(o, n Run) []move {
	var pos []string
	for p := range n.Best {
		pos = append(pos, p)
	}
	sort.Strings(pos)
	var out []move
	for _, p := range pos {
		if o.Best[p] == n.Best[p] {
			continue
		}
		m := move{from: o.Best[p], to: n.Best[p]}
		was, _ := row(o.Rows[p], m.to)
		now, _ := row(n.Rows[p], m.from)
		if was.Tie && now.Tie {
			continue // within the noise both times: the two items tie, whichever is worn
		}
		m.gain, m.tie = -now.Delta, now.Tie
		m.percent = 100 * m.gain / n.BestDPS
		out = append(out, m)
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
