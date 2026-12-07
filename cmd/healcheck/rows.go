package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// printRows: a line per export slot of the best set, its items and the slot's rows with their ties. The search keys
// rows by export slot, so a ring or trinket pair ("finger 1", "finger 2") is one line, "finger", with both its items
// (issue #5: looked up by position, the pairs printed no rows).
func printRows(w io.Writer, outcome search.Outcome) {
	items := map[string][]string{}
	for _, pos := range slices.Sorted(maps.Keys(outcome.Best)) {
		slot := strings.TrimSuffix(strings.TrimSuffix(pos, " 1"), " 2")
		if slot != "finger" && slot != "trinket" {
			slot = pos
		}
		items[slot] = append(items[slot], fmt.Sprint(outcome.Best[pos]))
	}
	for _, slot := range slices.Sorted(maps.Keys(items)) {
		rows := outcome.Rows[slot]
		ties := 0
		for _, row := range rows {
			if row.Tie {
				ties++
			}
		}
		fmt.Fprintf(w, "    %-10s %7s   rows %d, %d of them ≈ best:", slot, strings.Join(items[slot], ", "), len(rows), ties)
		for _, row := range rows {
			tie := ""
			if row.Tie {
				tie = " ≈"
			}
			fmt.Fprintf(w, "  %d %+.1f±%.1f%s", row.ID, row.Delta, row.PairedErr, tie)
		}
		fmt.Fprintln(w)
	}
}
