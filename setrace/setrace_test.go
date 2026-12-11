package setrace

import (
	"math"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// fakeRacer: a set's DPS is the sum of its items' values plus its enchants' (each enchant is worth its ID / 1000),
// every race exact (paired SE 0.1).
type fakeRacer struct {
	value    map[int]float64
	races    int
	baseline float64
}

func (f *fakeRacer) dps(s search.Set, e search.Enchants) float64 {
	v := 0.0
	for _, id := range s {
		v += f.value[id]
	}
	for _, id := range e {
		v += float64(id) / 1000
	}
	return v
}

func (f *fakeRacer) RaceEnchanted(b search.Set, be search.Enchants, cs []search.Set, es []search.Enchants) []search.Result {
	f.races++
	f.baseline = f.dps(b, be)
	out := make([]search.Result, len(cs))
	for i, c := range cs {
		out[i] = search.Result{Set: c, Delta: f.dps(c, es[i]) - f.baseline, PairedErr: 0.1}
	}
	return out
}

func (f *fakeRacer) RaceEnchants(s search.Set, b search.Enchants, cs []search.Enchants) []search.Result {
	sets := make([]search.Set, len(cs))
	for i := range sets {
		sets[i] = s
	}
	return f.RaceEnchanted(s, b, sets, cs)
}

func (f *fakeRacer) Fits(enchant, item int) bool { return true }
func (f *fakeRacer) Simmed(enchant int) bool     { return true }

func TestDiffsPairRingsAndTrinketsWhicheverSlotTheyAreIn(t *testing.T) {
	w := search.Set{"head": 1, "finger 1": 11, "finger 2": 12, "trinket 1": 21, "trinket 2": 22, "main hand": 31}
	s := search.Set{"head": 1, "finger 1": 12, "finger 2": 13, "trinket 1": 22, "trinket 2": 21, "main hand": 32, "off hand": 33}
	got := Diffs(w, s)
	want := []Diff{{"finger", 11, 13}, {"main hand", 31, 32}, {"off hand", 0, 33}}
	if len(got) != len(want) {
		t.Fatalf("diffs %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("diff %d: %v, want %v", i, got[i], want[i])
		}
	}
}

func TestAnItemTheEngineLacksTakesTheSimsItemInItsPlace(t *testing.T) {
	known := func(id int) bool { return id != 11 && id != 31 && id != 5 }
	w := search.Set{"head": 5, "finger 1": 11, "finger 2": 12, "main hand": 31}
	s := search.Set{"head": 6, "finger 1": 12, "finger 2": 13, "main hand": 32, "off hand": 33}
	got, subs := Substitute(w, s, known)
	want := search.Set{"head": 6, "finger 1": 13, "finger 2": 12, "main hand": 32, "off hand": 33}
	for p, id := range want {
		if got[p] != id {
			t.Errorf("%s: %d, want %d", p, got[p], id)
		}
	}
	if len(got) != len(want) {
		t.Errorf("set %v, want %v", got, want)
	}
	if len(subs) != 3 || subs[0] != 5 || subs[1] != 11 || subs[2] != 31 {
		t.Errorf("substituted %v, want [5 11 31]", subs)
	}
	if w["head"] != 5 {
		t.Errorf("Substitute changed its input")
	}
}

func TestCompareRacesTheWeightsSetEnchantedAgainstTheSimsBest(t *testing.T) {
	f := &fakeRacer{value: map[int]float64{1: 500, 2: 480, 11: 100, 12: 100, 13: 95}}
	c := Case{Name: "reference", Filters: "darkmoon+profession+pvp",
		Weights: search.Set{"head": 2, "finger 1": 11, "finger 2": 13},
		Sim:     search.Set{"head": 1, "finger 1": 12, "finger 2": 11}}
	allowed := []search.Enchant{{ID: 100, Slot: "head"}, {ID: 2000, Slot: "head"}, {ID: 3000, Slot: "head", Filters: []string{"pvp"}}}
	in := Inputs{Racer: f, Baseline: func() float64 { return f.baseline }, Enchants: allowed, Exclude: map[string]bool{"pvp": true},
		Known: func(int) bool { return true }, StatsOnly: func(int) string { return "" }}
	r := Compare(in, "Priest SHADOW", c)
	// Both wear the head enchant 2000 (the pass keeps it over 100; 3000 is PvP): the sim's set 702, the weights' 677.
	if math.Abs(r.SimDPS-702) > 1e-9 || math.Abs(r.WeightsDPS-677) > 1e-9 {
		t.Fatalf("sim %.3f weights %.3f, want 702 and 677", r.SimDPS, r.WeightsDPS)
	}
	if math.Abs(r.Gap-25) > 1e-9 || math.Abs(r.GapPct-100*25/702.0) > 1e-9 || r.PairedSE != 0.1 {
		t.Errorf("gap %.3f (%.4f%%) SE %.3f", r.Gap, r.GapPct, r.PairedSE)
	}
	if r.Enchants["weights"]["head"] != 2000 || r.Enchants["sim"]["head"] != 2000 {
		t.Errorf("enchants %v", r.Enchants)
	}
	if len(r.Diffs) != 2 || r.Diffs[0].Position != "finger" || r.Diffs[1].Position != "head" {
		t.Errorf("diffs %v", r.Diffs)
	}
	if r.Spec != "Priest SHADOW" || r.Case != "reference" || r.Filters != c.Filters {
		t.Errorf("row names %q %q %q", r.Spec, r.Case, r.Filters)
	}
}

func TestIdenticalSetsRaceOnceAndGapZero(t *testing.T) {
	f := &fakeRacer{value: map[int]float64{1: 500}}
	c := Case{Name: "raid", Weights: search.Set{"head": 1}, Sim: search.Set{"head": 1}}
	in := Inputs{Racer: f, Baseline: func() float64 { return f.baseline }, Known: func(int) bool { return true },
		StatsOnly: func(int) string { return "" }}
	r := Compare(in, "Warlock DEMONOLOGY", c)
	if r.Gap != 0 || len(r.Diffs) != 0 || r.SimDPS != 500 || f.races != 1 {
		t.Errorf("gap %v diffs %v sim %v races %d", r.Gap, r.Diffs, r.SimDPS, f.races)
	}
}

func TestCompareFlagsStatsOnlyTrinketsAndSubstitutions(t *testing.T) {
	f := &fakeRacer{value: map[int]float64{1: 500, 2: 480, 21: 10, 22: 10}}
	c := Case{Name: "reference", Weights: search.Set{"head": 9, "trinket 1": 21}, Sim: search.Set{"head": 1, "trinket 1": 22}}
	in := Inputs{Racer: f, Baseline: func() float64 { return f.baseline }, Known: func(id int) bool { return id != 9 },
		StatsOnly: func(id int) string {
			if id == 21 {
				return "on use"
			}
			return ""
		}}
	r := Compare(in, "X Y", c)
	if len(r.Substituted) != 1 || r.Substituted[0] != 9 || len(r.StatsOnly) != 1 || r.StatsOnly[0] != 21 {
		t.Errorf("substituted %v stats only %v", r.Substituted, r.StatsOnly)
	}
	// The diff still lists the weights' own pick in the head.
	if len(r.Diffs) != 2 || r.Diffs[0] != (Diff{"head", 9, 1}) {
		t.Errorf("diffs %v", r.Diffs)
	}
}

func TestVerdictKeepsASimOverOnePercentInEitherCase(t *testing.T) {
	rows := []Row{
		{Spec: "A", Case: "reference", GapPct: 0.4}, {Spec: "A", Case: "raid", GapPct: 1.3},
		{Spec: "B", Case: "reference", GapPct: 0.6}, {Spec: "B", Case: "raid", GapPct: 0.9},
		{Spec: "C", Case: "reference", GapPct: 2.0},
	}
	v := Verdicts(rows)
	if !v["A"].Keep || v["B"].Keep || !v["C"].Keep {
		t.Errorf("verdicts %v", v)
	}
	if v["C"].Missing == nil || v["C"].Missing[0] != "raid" {
		t.Errorf("C's raid case missing: %v", v["C"].Missing)
	}
}

func TestTheTableHasARowPerCaseAndTheVerdict(t *testing.T) {
	rows := []Row{
		{Spec: "Priest SHADOW", Case: "reference", SimDPS: 910.7, WeightsDPS: 903.5, Gap: 7.2, GapPct: 0.79, PairedSE: 0.4,
			Diffs: []Diff{{"trinket", 22268, 12930}}},
		{Spec: "Priest SHADOW", Case: "raid", SimDPS: 990, WeightsDPS: 985, Gap: 5, GapPct: 0.505, PairedSE: 0.5},
	}
	md := Markdown(rows, map[string]string{"22268": "Draconic Infused Emblem", "12930": "Briarwood Reed"})
	for _, want := range []string{
		"| Priest SHADOW | reference | 903.5 | 910.7 | 7.2 | 0.79% | 0.4 |",
		"| Priest SHADOW | raid | 985.0 | 990.0 | 5.0 | 0.51% | 0.5 |",
		"trinket: Draconic Infused Emblem (22268) -> Briarwood Reed (12930)",
		"Under 1% in both cases (can drop the sim): Priest SHADOW",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("table lacks %q:\n%s", want, md)
		}
	}
}
