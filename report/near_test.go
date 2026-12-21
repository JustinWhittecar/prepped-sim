package report_test

import (
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/report"
)

func TestNearAlternativesGetALineEach(t *testing.T) {
	next := run(101, []report.Row{{ID: 101, Tie: true}})
	next.Names[301], next.Names[302] = "Set Shoulders", "Set Boots"
	next.Near = []report.Near{
		{Case: "reference", Swap: map[string]int{"shoulder": 301, "feet": 302}, Delta: -1.84, PairedErr: 0.3,
			SetID: 7, SetName: "Wild Raiment", Pieces: 4},
		{Case: "reputation", Swap: map[string]int{"head": 102, "hands": 202}, Delta: 0.4, PairedErr: 0.3},
	}

	md, changelog := report.Diff(nil, []report.Run{next})

	for _, want := range []string{
		"### Near alternatives (within 0.5% of the best set's DPS)",
		"- reference: Set Boots (feet), Set Shoulders (shoulder): -1.8 DPS ± 0.3; completes Wild Raiment (4 pieces)",
		"- reputation: item 202 (hands), Helm B (head): +0.4 DPS ± 0.3\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q:\n%s", want, md)
		}
	}
	if changelog != "" {
		t.Errorf("changelog = %q, want none: near alternatives are not moves", changelog)
	}
}

func TestNoNearSectionWithoutAlternatives(t *testing.T) {
	md, _ := report.Diff(nil, []report.Run{run(101, []report.Row{{ID: 101, Tie: true}})})
	if strings.Contains(md, "Near alternatives") {
		t.Errorf("report has a near section with nothing in it:\n%s", md)
	}
}

func TestAMissedAlternativeIsAWarning(t *testing.T) {
	next := run(101, []report.Row{{ID: 101, Tie: true}})
	next.Names[301], next.Names[302] = "Set Shoulders", "Set Boots"
	next.Misses = []report.Near{{Case: "reference", Swap: map[string]int{"shoulder": 301, "feet": 302}, Delta: 3.95,
		PairedErr: 0.56, SetID: 7, SetName: "Wild Raiment", Pieces: 4}}

	md, _ := report.Diff(nil, []report.Run{next})

	for _, want := range []string{
		"**Warning: the search missed a better set.**",
		"- reference: Set Boots (feet), Set Shoulders (shoulder): +4.0 DPS ± 0.6; completes Wild Raiment (4 pieces)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "Near alternatives") {
		t.Errorf("a miss is listed as near:\n%s", md)
	}
}
