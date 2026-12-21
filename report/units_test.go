package report_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/report"
)

// moved: an old and a new run at 500 of metric (a tank's score is -TMI, so -500) whose head moves from 101 to 102, 4
// ahead of it, with an enchant value, a near alternative 1.8 behind and a raid case 40 ahead.
func moved(metric string) (old, next report.Run) {
	old = run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -4, PairedErr: 0.5}})
	next = run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -4, PairedErr: 0.5}})
	next.Metric = metric
	if metric == report.TMI {
		old.BestDPS, next.BestDPS = -500, -500
	}
	next.Enchants = map[string][]report.Row{"hands": {{ID: 1, Delta: 6, PairedErr: 0.5}}}
	old.Enchants = map[string][]report.Row{"hands": {{ID: 1, Delta: 3, PairedErr: 0.5}}}
	next.Near = []report.Near{{Case: "reference", Swap: map[string]int{"head": 101}, Delta: -1.8, PairedErr: 0.3}}
	next.Raid = &report.Raid{Filters: "onyxia", Best: next.Best, BestDPS: next.BestDPS + 40, Added: 3}
	return old, next
}

// Every figure is in the run's own metric (prepped-sim#21): a healer's HPS.
func TestAHealersReportIsInHPS(t *testing.T) {
	old, next := moved(report.HPS)
	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})
	contains(t, md, "Helm B replaces Helm A: +4.0 HPS (+0.8%)",
		"### Near alternatives (within 0.5% of the best set's HPS)", "-1.8 HPS ± 0.3",
		"540.0 HPS, +40.0 against the reference's", "enchant 1 +3.0 → +6.0 HPS")
	lacks(t, md, "DPS")
	contains(t, changelog, "(+0.8%)")
}

// A tank's figures are the TMI itself, where lower is better: the search's score is -TMI, so 4 ahead is 4 less TMI.
func TestATanksReportIsInTMILowerIsBetter(t *testing.T) {
	old, next := moved(report.TMI)
	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})
	contains(t, md, "TMI: lower is better", "Helm B replaces Helm A: -4.0 TMI (-0.8%)",
		"### Near alternatives (within 0.5% of the best set's TMI)", "+1.8 TMI ± 0.3",
		"460.0 TMI, -40.0 against the reference's", "enchant 1 -3.0 → -6.0 TMI")
	lacks(t, md, "DPS")
	// The changelog says how much better the pick is, as for every role.
	contains(t, changelog, "(+0.8%)")
	lacks(t, changelog, "+-")
}

// The heading states the search's window, for DPS too.
func TestTheNearHeadingIsTheSearchsWindow(t *testing.T) {
	old, next := moved("")
	md, _ := report.Diff([]report.Run{old}, []report.Run{next})
	contains(t, md, "### Near alternatives (within 0.5% of the best set's DPS)", "+4.0 DPS (+0.8%)", "-1.8 DPS ± 0.3")
	lacks(t, md, "2 DPS)", "lower is better")
}
