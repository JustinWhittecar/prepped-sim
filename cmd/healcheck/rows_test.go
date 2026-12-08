package main

import (
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// Issue #5: the search keys a ring's or trinket's rows by its export slot ("finger", "trinket"), not by the
// position the best set fills ("finger 1"), so they print once, under the pair's slot.
func TestRingAndTrinketRowsPrint(t *testing.T) {
	out := search.Outcome{
		Best: search.Set{"head": 1, "finger 1": 11, "finger 2": 12, "trinket 1": 13, "trinket 2": 14},
		Rows: map[string][]search.Row{
			"head":    {{ID: 1, Tie: true}},
			"finger":  {{ID: 11, Tie: true}, {ID: 12, Tie: true}, {ID: 15, Delta: -2.5, PairedErr: 0.3}},
			"trinket": {{ID: 13, Tie: true}, {ID: 14, Tie: true}, {ID: 16, Delta: -4, PairedErr: 0.5}},
		},
	}
	var b strings.Builder
	printRows(&b, out)
	got := b.String()
	for _, want := range []string{
		"finger      11, 12   rows 3, 2 of them ≈ best:  11 +0.0±0.0 ≈  12 +0.0±0.0 ≈  15 -2.5±0.3",
		"trinket     13, 14   rows 3, 2 of them ≈ best:  13 +0.0±0.0 ≈  14 +0.0±0.0 ≈  16 -4.0±0.5",
		"head             1   rows 1, 1 of them ≈ best:  1 +0.0±0.0 ≈",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "finger 1") || strings.Contains(got, "rows 0") {
		t.Errorf("a pair printed by position, without rows:\n%s", got)
	}
}
