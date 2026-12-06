package report_test

import (
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/report"
)

// run: a cat Pre-raid single-target run wearing head 101 and hands 201, at 500 DPS. Tests change what they need.
func run(head int, rows []report.Row) report.Run {
	return report.Run{
		Spec: "Cat", Tier: "Pre-raid", Encounter: "single target",
		Provenance: report.Provenance{UpstreamTag: "v1.0.25", Seed: 20261204, GoVersion: "go1.27.3",
			RunnerImage: "ubuntu-24.04", LedgerVersion: "abc123", RunID: "100", ItemData: "p1", Profile: "r1", Overrides: "o1"},
		Best:    map[string]int{"head": head, "hands": 201},
		BestDPS: 500,
		Rows:    map[string][]report.Row{"head": rows, "hands": {{ID: 201, Tie: true}}},
		Names:   map[int]string{101: "Helm A", 102: "Helm B", 201: "Gloves"},
	}
}

func TestAMovedPickShowsItsGainAsPercentOfTheBestSet(t *testing.T) {
	// The new run wears 102; 101 now races 4 DPS behind it, well outside 3 x 0.5: 4 / 500 = 0.8%.
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -1, PairedErr: 0.5}})
	next := run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -4, PairedErr: 0.5}})

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if want := "Cat: Helm B replaces Helm A (+0.8%)"; changelog != want {
		t.Errorf("changelog = %q, want %q", changelog, want)
	}
	if !strings.Contains(md, "Helm B replaces Helm A: +4.0 DPS (+0.8%)") {
		t.Errorf("report lacks the move:\n%s", md)
	}
	if strings.Contains(md, "Gloves") {
		t.Errorf("report names an unmoved pick:\n%s", md)
	}
}

func TestAFlipBetweenTwoItemsThatTieInBothRunsIsNotAChange(t *testing.T) {
	// Old: 102 races 1 DPS behind 101, inside 3 x 0.5. New: 101 races 1.2 behind 102, also inside. Noise both times.
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -1, PairedErr: 0.5, Tie: true}})
	next := run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -1.2, PairedErr: 0.5, Tie: true}})

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if changelog != "" {
		t.Errorf("changelog = %q, want none", changelog)
	}
	if strings.Contains(md, "replaces") {
		t.Errorf("report shows a move inside the noise:\n%s", md)
	}
}

func TestAMoveTheNewRunCallsATieIsReportedButNotToPlayers(t *testing.T) {
	// Old: 102 was 5 DPS behind, outside 3 x 0.5. New: 102 is worn and 101 is 1 DPS behind, inside: players see
	// both as "≈ BiS", so the changelog says nothing, but the BiS pick did change.
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -5, PairedErr: 0.5}})
	next := run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -1, PairedErr: 0.5, Tie: true}})

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if changelog != "" {
		t.Errorf("changelog = %q, want none", changelog)
	}
	if !strings.Contains(md, "Helm B replaces Helm A: +1.0 DPS (+0.2%), ≈ within the noise") {
		t.Errorf("report lacks the tied move:\n%s", md)
	}
}

func TestRingsMoveAsAPairWhicheverPositionTheyFill(t *testing.T) {
	// Old wears rings 301 + 302; new wears 302 + 303, in swapped positions. Only 301 left: 303 replaces it, and 301
	// now races 3 DPS behind (0.6% of 500).
	old := run(101, nil)
	old.Best["finger 1"], old.Best["finger 2"] = 301, 302
	next := run(101, nil)
	next.Best["finger 1"], next.Best["finger 2"] = 302, 303
	next.Rows["finger"] = []report.Row{{ID: 303, Tie: true}, {ID: 302, Tie: true}, {ID: 301, Delta: -3, PairedErr: 0.5}}
	next.Names[301], next.Names[302], next.Names[303] = "Ring A", "Ring B", "Blackstone Ring"
	old.Names = next.Names

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if want := "Cat: Blackstone Ring replaces Ring A (+0.6%)"; changelog != want {
		t.Errorf("changelog = %q, want %q\n%s", changelog, want, md)
	}
}
