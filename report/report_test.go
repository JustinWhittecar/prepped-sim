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
			RunnerImage: "ubuntu-24.04", LedgerVersion: "abc123", RunID: "100", ItemData: "p1", Profile: "r1", Overrides: "o1",
			Consumables: "c1", Enchants: "e1",
			Settings: &report.Settings{K: 5, Exhaustive: true, ExhaustiveChunk: 1024}},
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

func TestATwoHanderReplacesTheWholeWeaponSetup(t *testing.T) {
	// Old: main hand 401 + off hand 402. New: two-hander 403. The main hand row for 401 is its whole setup, 6 DPS
	// behind (1.2% of 500); there is no off hand row beside a two-hander.
	old := run(101, nil)
	old.Best["main hand"], old.Best["off hand"] = 401, 402
	next := run(101, nil)
	next.Best["main hand"] = 403
	next.Rows["main hand"] = []report.Row{{ID: 403, Tie: true}, {ID: 401, Delta: -6, PairedErr: 0.5}}
	next.Names[401], next.Names[402], next.Names[403] = "Mace", "Dagger", "Staff"
	old.Names = next.Names

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if want := "Cat: Staff replaces Mace + Dagger (+1.2%)"; changelog != want {
		t.Errorf("changelog = %q, want %q\n%s", changelog, want, md)
	}

	// And back: Mace + Dagger replaces the Staff, which now races 6 DPS behind them.
	staff, maces := next, old
	staff.Rows = map[string][]report.Row{"main hand": {{ID: 403, Tie: true}, {ID: 401, Delta: -6, PairedErr: 0.5}}}
	maces.Rows = map[string][]report.Row{"main hand": {{ID: 401, Tie: true}, {ID: 403, Delta: -6, PairedErr: 0.5}}}
	if _, changelog := report.Diff([]report.Run{staff}, []report.Run{maces}); changelog != "Cat: Mace + Dagger replaces Staff (+1.2%)" {
		t.Errorf("changelog = %q, want Mace + Dagger replacing Staff", changelog)
	}
}

func TestTheCauseIsWhicheverInputsDiffer(t *testing.T) {
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -1, PairedErr: 0.5}})
	next := run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -4, PairedErr: 0.5}})
	cases := []struct {
		name   string
		change func(*report.Provenance)
		want   string
	}{
		{"upstream", func(p *report.Provenance) { p.UpstreamTag = "v1.0.26" }, "cause: upstream tag v1.0.25 → v1.0.26"},
		{"items", func(p *report.Provenance) { p.ItemData = "p2" }, "cause: Prepped item data p1 → p2"},
		{"profile", func(p *report.Provenance) { p.Profile = "r2" }, "cause: reference profile r1 → r2"},
		{"overrides", func(p *report.Provenance) { p.Overrides = "o2" }, "cause: overrides o1 → o2"},
		{"ledger", func(p *report.Provenance) { p.LedgerVersion = "def456" }, "cause: ledger abc123 → def456"},
		{"consumables", func(p *report.Provenance) { p.Consumables = "c2" }, "cause: consumable plan c1 → c2"},
		{"enchants", func(p *report.Provenance) { p.Enchants = "e2" }, "cause: allowed enchants e1 → e2"},
		{"two", func(p *report.Provenance) { p.UpstreamTag, p.ItemData = "v1.0.26", "p2" },
			"cause: upstream tag v1.0.25 → v1.0.26, or Prepped item data p1 → p2"},
		// The seed, Go version, runner image and run ID don't change results (spec §2), so they are no cause.
		{"none", func(p *report.Provenance) { p.Seed, p.RunID, p.GoVersion = 1, "101", "go1.28" }, "cause: unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := next
			c.change(&n.Provenance)
			md, _ := report.Diff([]report.Run{old}, []report.Run{n})
			if !strings.Contains(md, "Helm B replaces Helm A: +4.0 DPS (+0.8%); "+c.want+"\n") {
				t.Errorf("want %q in\n%s", c.want, md)
			}
		})
	}
}

func TestItemsMissingUpstreamAreListedAsEstimated(t *testing.T) {
	r := run(101, []report.Row{{ID: 101, Tie: true}})
	r.Estimated = []int{226815, 226816}
	r.Names[226815] = "Feralheart Cowl"

	md, _ := report.Diff([]report.Run{r}, []report.Run{r})

	if want := "Estimated (missing upstream, or a trinket effect it has no code for): Feralheart Cowl (226815), item 226816\n"; !strings.Contains(md, want) {
		t.Errorf("want %q in\n%s", want, md)
	}
}

func TestOnlyEstimatedItemsAPlayerCouldBeShownAreListed(t *testing.T) {
	// A slot shows its top 15 by weights: ranks 3 and 15 are listed, ranks 16 and 40 only counted.
	r := run(101, []report.Row{{ID: 101, Tie: true}})
	r.Estimated = []int{301, 302, 303, 304}
	r.WeightRanks = map[int]int{301: 3, 302: 16, 303: 15, 304: 40}
	r.Names[301], r.Names[303] = "Cowl", "Mask"

	md, _ := report.Diff([]report.Run{r}, []report.Run{r})

	if want := "Estimated (missing upstream, or a trinket effect it has no code for): Cowl (301), Mask (303); +2 more lower-ranked items\n"; !strings.Contains(md, want) {
		t.Errorf("want %q in\n%s", want, md)
	}
}

func TestTheReportStampsBothRunsProvenance(t *testing.T) {
	old := run(101, []report.Row{{ID: 101, Tie: true}})
	next := old
	next.Provenance.UpstreamTag, next.Provenance.RunID = "v1.0.26", "101"

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	for _, want := range []string{
		"| | Old | New |\n|---|---|---|\n",
		"| Upstream tag | v1.0.25 | v1.0.26 |\n",
		"| Seed | 20261204 | 20261204 |\n",
		"| Go version | go1.27.3 | go1.27.3 |\n",
		"| Runner image | ubuntu-24.04 | ubuntu-24.04 |\n",
		"| Ledger version | abc123 | abc123 |\n",
		"| Run ID | 100 | 101 |\n",
		"| Prepped item data | p1 | p1 |\n",
		"| Reference profile | r1 | r1 |\n",
		"| Overrides | o1 | o1 |\n",
		"| Consumable plan | c1 | c1 |\n",
		"| Allowed enchants | e1 | e1 |\n",
		"| K | 5 | 5 |\n",
		"| Exhaustive | yes | yes |\n",
		"| Exhaustive chunk | 1024 | 1024 |\n",
		"| Exhaustive slots | all | all |\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("want %q in\n%s", want, md)
		}
	}
}

func TestAnOldPickTheNewRunDidNotRankHasNoAmount(t *testing.T) {
	// 101 left the candidates (or the top rows): nothing measured how far it is behind.
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -1, PairedErr: 0.5}})
	next := run(102, []report.Row{{ID: 102, Tie: true}})

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if want := "Cat: Helm B replaces Helm A"; changelog != want {
		t.Errorf("changelog = %q, want %q", changelog, want)
	}
	if want := "- Helm B replaces Helm A: Helm A not ranked in the new run; cause:"; !strings.Contains(md, want) {
		t.Errorf("want %q in\n%s", want, md)
	}
}

func TestAFirstRunHasNothingToCompare(t *testing.T) {
	next := run(102, []report.Row{{ID: 102, Tie: true}})

	md, changelog := report.Diff(nil, []report.Run{next})

	if changelog != "" {
		t.Errorf("changelog = %q, want none", changelog)
	}
	if !strings.Contains(md, "First run: no previous rankings to compare.\n") || strings.Contains(md, "replaces") {
		t.Errorf("want a first-run note and no moves in\n%s", md)
	}
}

func TestEachRunWithAMoveGetsItsOwnChangelogLine(t *testing.T) {
	// Cat has two encounters, so each line names its own; Bear has one, so it doesn't.
	old := run(101, []report.Row{{ID: 101, Tie: true}, {ID: 102, Delta: -1, PairedErr: 0.5}})
	next := run(102, []report.Row{{ID: 102, Tie: true}, {ID: 101, Delta: -4, PairedErr: 0.5}})
	oldAoE, nextAoE := old, next
	oldAoE.Encounter, nextAoE.Encounter = "AoE", "AoE"
	oldBear, nextBear := old, next
	oldBear.Spec, nextBear.Spec = "Bear", "Bear"

	_, changelog := report.Diff([]report.Run{old, oldAoE, oldBear}, []report.Run{next, nextAoE, nextBear})

	want := "Cat (Pre-raid, single target): Helm B replaces Helm A (+0.8%)\n" +
		"Cat (Pre-raid, AoE): Helm B replaces Helm A (+0.8%)\n" +
		"Bear: Helm B replaces Helm A (+0.8%)"
	if changelog != want {
		t.Errorf("changelog =\n%s\nwant\n%s", changelog, want)
	}
}

func TestARunWithNoMovesSaysSo(t *testing.T) {
	r := run(101, []report.Row{{ID: 101, Tie: true}})

	if md, _ := report.Diff([]report.Run{r}, []report.Run{r}); !strings.Contains(md, "No picks moved.\n") {
		t.Errorf("want a no-moves note in\n%s", md)
	}
}

func TestALikeForLikeRunHasNoWarning(t *testing.T) {
	// Same upstream tag and search settings; the inputs (item data here) may differ: that is what a run compares.
	old := run(101, []report.Row{{ID: 101, Tie: true}})
	next := old
	next.Provenance.ItemData, next.Provenance.RunID = "p2", "101"

	if md, _ := report.Diff([]report.Run{old}, []report.Run{next}); strings.Contains(md, "Not like-for-like") {
		t.Errorf("want no like-for-like warning in\n%s", md)
	}
}

func TestARunUnlikeThePreviousOneSaysHowAtTheTop(t *testing.T) {
	old := run(101, []report.Row{{ID: 101, Tie: true}})
	next := old
	next.Provenance.UpstreamTag = "v1.0.30"
	next.Provenance.Settings = &report.Settings{K: 1, Exhaustive: true, ExhaustiveChunk: 512, ExhaustiveSlots: 3}

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	want := "## Cat, Pre-raid, single target\n\n" +
		"> [!WARNING]\n" +
		"> Not like-for-like: the previous run differs in upstream tag v1.0.25 → v1.0.30, K 5 → 1, " +
		"exhaustive chunk 1024 → 512, exhaustive slots all → 3. A move below may come from these.\n\n" +
		"| | Old | New |\n"
	if !strings.HasPrefix(md, want) {
		t.Errorf("want the report to start\n%s\ngot\n%s", want, md)
	}
	if !strings.Contains(md, "| Exhaustive slots | all | 3 |\n") {
		t.Errorf("want the slots cap in the table:\n%s", md)
	}

	quick := old
	quick.Provenance.Settings = &report.Settings{K: 5, ExhaustiveChunk: 1024}
	if md, _ := report.Diff([]report.Run{old}, []report.Run{quick}); !strings.Contains(md, "differs in exhaustive yes → no.") {
		t.Errorf("want the exhaustive switch named in\n%s", md)
	}
}

func TestAPreviousRunThatRecordedNoSettingsIsNotAssumedLikeForLike(t *testing.T) {
	// Runs before the settings were recorded: their run.json has no Settings.
	old := run(101, []report.Row{{ID: 101, Tie: true}})
	old.Provenance.Settings = nil
	next := run(101, []report.Row{{ID: 101, Tie: true}})

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	if want := "> Not like-for-like: the previous run did not record its search settings (K, exhaustive, chunk, slots). " +
		"A move below may come from these.\n"; !strings.Contains(md, want) {
		t.Errorf("want %q in\n%s", want, md)
	}
	if !strings.Contains(md, "| K | not recorded | 5 |\n") {
		t.Errorf("want the old K as not recorded in\n%s", md)
	}
}

func TestTheRaidCaseIsReportedApartFromTheMoves(t *testing.T) {
	// The raid case wears Raid Helm 901 for head 101 and keeps the gloves, 40 DPS ahead of the reference. It is no
	// pick move: the changelog stays empty.
	old := run(101, []report.Row{{ID: 101, Tie: true}})
	next := run(101, []report.Row{{ID: 101, Tie: true}})
	next.Names[901] = "Raid Helm"
	next.Raid = &report.Raid{Filters: "barrow+hyjal+onyxia+profession+pvp", Best: map[string]int{"head": 901, "hands": 201},
		BestDPS: 540, Added: 37}

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	if changelog != "" {
		t.Errorf("changelog = %q, want none", changelog)
	}
	for _, want := range []string{
		"### Raid case (barrow+hyjal+onyxia+profession+pvp)",
		"(37 items) let in: 540.0 DPS, +40.0 against the reference's.",
		"- head: Raid Helm (reference: Helm A)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "hands: ") {
		t.Errorf("report lists the unchanged hands:\n%s", md)
	}
	if md2, _ := report.Diff([]report.Run{old}, []report.Run{old}); strings.Contains(md2, "Raid case") {
		t.Errorf("a run without a raid case reports one:\n%s", md2)
	}
}
