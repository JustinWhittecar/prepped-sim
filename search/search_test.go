package search_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// fakeRacer stands in for the engine: a set's DPS is the sum of its items' values, and every paired
// comparison has the same standard error. Expected results below are worked out by hand from these tables.
type fakeRacer struct {
	value     map[int]float64
	pairedErr float64
	bonus     func(search.Set) float64 // what the items do together (a hit cap, a set bonus); nil for none
}

func (f fakeRacer) dps(s search.Set) float64 {
	total := 0.0
	for _, p := range slices.Sorted(maps.Keys(s)) { // in a fixed order: float sums depend on it
		total += f.value[s[p]]
	}
	if f.bonus != nil {
		total += f.bonus(s)
	}
	return total
}

func (f fakeRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	out := make([]search.Result, len(challengers))
	for i, c := range challengers {
		out[i] = search.Result{Set: c, Delta: f.dps(c) - f.dps(baseline), PairedErr: f.pairedErr}
	}
	return out
}

// DPS: the set's absolute DPS, enchants ignored (fakeRacer's items carry none).
func (f fakeRacer) DPS(s search.Set, _ search.Enchants) float64 { return f.dps(s) }

func TestOutcomeCarriesTheBestSetsDPS(t *testing.T) {
	// Best: head 102 (60) + hands 201 (30) = 90, the number emit and the report both read.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 60, 201: 30}, pairedErr: 1}

	if out := search.Run(racer, cands, search.Options{K: 5}); out.BestDPS != 90 {
		t.Fatalf("best DPS = %v, want 90", out.BestDPS)
	}
}

func TestSimBeatsWeightsWhenItWinsOutsideTheTieGroup(t *testing.T) {
	// Weights rank 101 first; the sim says 102 is 10 DPS better, far outside 3 paired SE (3).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1},
		{ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 60, 201: 30}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if best["head"] != 102 || best["hands"] != 201 {
		t.Fatalf("best = %v, want head 102, hands 201", best)
	}
}

func TestAWinInsideTheTieGroupKeepsTheSeed(t *testing.T) {
	// 102 is 2.5 DPS better, inside 3 paired SE (3): a tie, so the weights' pick stays.
	cands := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 52.5}, pairedErr: 1}

	if best := search.Run(racer, cands, search.Options{K: 5}).Best; best["head"] != 101 {
		t.Fatalf("head = %d, want the seed 101", best["head"])
	}
}

func TestPassesRepeatUntilNothingChanges(t *testing.T) {
	// One hit item reaches the cap (+20); a second adds nothing. Hands is raced before head.
	// Seed: head 101 (hit) + hands 201 = 50+30+20 = 100. Pass 1: hands 202 = 95, no; head 102 = 75+30 = 105, yes.
	// Pass 2: with the hit gone from the head, hands 202 = 75+25+20 = 120, yes. Pass 3: nothing.
	hit := map[int]bool{101: true, 202: true}
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 75, 201: 30, 202: 25}, pairedErr: 1,
		bonus: func(s search.Set) float64 {
			for _, id := range s {
				if hit[id] {
					return 20
				}
			}
			return 0
		}}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if best["head"] != 102 || best["hands"] != 202 {
		t.Fatalf("best = %v, want head 102, hands 202", best)
	}
}

func TestOnlyTheTopKByWeightsAreTried(t *testing.T) {
	// K counts the candidates the search is given (already filtered), best by weights first. 106 would win by a
	// mile, but it is the 6th of them and K is 5: the search never tries it.
	var cands []search.Candidate
	value := map[int]float64{}
	for i := 1; i <= 6; i++ {
		cands = append(cands, search.Candidate{ID: 100 + i, Slot: "head", WeightRank: i})
		value[100+i] = 50
	}
	value[106] = 500
	racer := fakeRacer{value: value, pairedErr: 1}

	if best := search.Run(racer, cands, search.Options{K: 5}).Best; best["head"] != 101 {
		t.Fatalf("head = %d, want 101 (106 is outside the top 5)", best["head"])
	}
}

func pair(s search.Set, a, b string) [2]int {
	x, y := s[a], s[b]
	if x > y {
		x, y = y, x
	}
	return [2]int{x, y}
}

func TestRingsAreRacedAsAPair(t *testing.T) {
	// Seed: the weights' top two, 301 + 302 = 70. The pair 301 + 303 = 75 wins by 5 > 3 SE.
	cands := []search.Candidate{
		{ID: 301, Slot: "finger", WeightRank: 1}, {ID: 302, Slot: "finger", WeightRank: 2}, {ID: 303, Slot: "finger", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{301: 40, 302: 30, 303: 35}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if got := pair(best, "finger 1", "finger 2"); got != [2]int{301, 303} {
		t.Fatalf("rings = %v (set %v), want 301 and 303", got, best)
	}
}

func TestMainHandAndOffHandAreRacedAgainstATwoHanderAsOneMove(t *testing.T) {
	// Seed: the weights' two-hander 401 = 100, no off hand. Swapping one hand at a time can't leave it: 402 alone
	// is 65, and nothing goes in the off hand beside a two-hander. 402 + 501 = 105 wins by 5 > 3 SE.
	cands := []search.Candidate{
		{ID: 401, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{401: 100, 402: 65, 501: 40}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if best["main hand"] != 402 || best["off hand"] != 501 {
		t.Fatalf("best = %v, want main hand 402 + off hand 501", best)
	}
}

func TestATwoHanderLeavesTheOffHandEmpty(t *testing.T) {
	cands := []search.Candidate{
		{ID: 401, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{401: 100, 402: 30, 501: 40}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if off, ok := best["off hand"]; best["main hand"] != 401 || ok {
		t.Fatalf("best = %v, want two-hander 401 and no off hand (got off hand %d)", best, off)
	}
}

func TestSetPiecesAreTriedTogether(t *testing.T) {
	// Set 7's two pieces give +20 together. Seed 101 + 201 = 80. One piece at a time loses (75 and 75);
	// both together = 45 + 25 + 20 = 90, a win by 10.
	set7 := map[int]bool{102: true, 202: true}
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2, SetID: 7},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2, SetID: 7},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 45, 201: 30, 202: 25}, pairedErr: 1,
		bonus: func(s search.Set) float64 {
			n := 0
			for _, id := range s {
				if set7[id] {
					n++
				}
			}
			if n >= 2 {
				return 20
			}
			return 0
		}}

	best := search.Run(racer, cands, search.Options{K: 5}).Best

	if best["head"] != 102 || best["hands"] != 202 {
		t.Fatalf("best = %v, want set 7: head 102 + hands 202", best)
	}
}

func TestSlotRowsRankAlternativesAgainstTheBestSet(t *testing.T) {
	// Best head is 102 (60). 103 is 1 DPS behind: inside 3 SE, so "≈". 101 is 10 behind. Rows best first;
	// each against the best set with only that slot changed.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}, {ID: 103, Slot: "head", WeightRank: 3},
		{ID: 201, Slot: "hands", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 60, 103: 59, 201: 30}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	want := []search.Row{
		{ID: 102, Delta: 0, PairedErr: 0, Tie: true},
		{ID: 103, Delta: -1, PairedErr: 1, Tie: true},
		{ID: 101, Delta: -10, PairedErr: 1, Tie: false},
	}
	got := out.Rows["head"]
	if len(got) != len(want) {
		t.Fatalf("head rows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("head rows = %+v, want %+v", got, want)
		}
	}
}

func TestRingRowsReplaceWhicheverWornRingCostsLeast(t *testing.T) {
	// Best rings 301 (40) + 303 (35) = 75. 302 (30) in place of 303 = 70, of 301 = 65: its row is -5.
	// 304 (20) in place of 303 = 60: -15. Both worn rings are 0, in weights' order.
	cands := []search.Candidate{
		{ID: 301, Slot: "finger", WeightRank: 1}, {ID: 302, Slot: "finger", WeightRank: 2},
		{ID: 303, Slot: "finger", WeightRank: 3}, {ID: 304, Slot: "finger", WeightRank: 4},
	}
	racer := fakeRacer{value: map[int]float64{301: 40, 302: 30, 303: 35, 304: 20}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	want := []search.Row{
		{ID: 301, Tie: true}, {ID: 303, Tie: true},
		{ID: 302, Delta: -5, PairedErr: 1}, {ID: 304, Delta: -15, PairedErr: 1},
	}
	got := out.Rows["finger"]
	if len(got) != len(want) {
		t.Fatalf("finger rows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("finger rows = %+v, want %+v", got, want)
		}
	}
}

func rowsEqual(t *testing.T, name string, got, want []search.Row) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s rows = %+v, want %+v", name, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s rows = %+v, want %+v", name, got, want)
		}
	}
}

func TestMainHandRowsCompareWholeWeaponSetups(t *testing.T) {
	// Best: 402 + 501 = 105 (beats two-hander 401 = 100 by 5). Main hand rows: 401 alone = -5; 403 with its best
	// off hand 501 = 90, -15. Off hand rows beside main hand 402: 502 = 95, -10.
	cands := []search.Candidate{
		{ID: 401, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 403, Slot: "main hand", WeightRank: 3},
		{ID: 501, Slot: "off hand", WeightRank: 1}, {ID: 502, Slot: "off hand", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{401: 100, 402: 65, 403: 50, 501: 40, 502: 30}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	rowsEqual(t, "main hand", out.Rows["main hand"], []search.Row{
		{ID: 402, Tie: true, OffHand: 501}, {ID: 401, Delta: -5, PairedErr: 1}, {ID: 403, Delta: -15, PairedErr: 1, OffHand: 501}})
	rowsEqual(t, "off hand", out.Rows["off hand"], []search.Row{
		{ID: 501, Tie: true}, {ID: 502, Delta: -10, PairedErr: 1}})
}

func TestAMainHandRowRecordsItsBestOffHand(t *testing.T) {
	// Best: 402 + 501 = 105. 403 does best beside 502 (50 + 30 + 15 together = 95, against 90 with 501): its row is
	// -10 with off hand 502. The worn 402's row names the worn 501.
	cands := []search.Candidate{
		{ID: 402, Slot: "main hand", WeightRank: 1}, {ID: 403, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1}, {ID: 502, Slot: "off hand", WeightRank: 2},
	}
	racer := fakeRacer{value: map[int]float64{402: 65, 403: 50, 501: 40, 502: 30}, pairedErr: 1, bonus: together(15, 403, 502)}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	rowsEqual(t, "main hand", out.Rows["main hand"], []search.Row{
		{ID: 402, Tie: true, OffHand: 501}, {ID: 403, Delta: -10, PairedErr: 1, OffHand: 502}})
}

func TestNoOffHandRowsBesideATwoHander(t *testing.T) {
	cands := []search.Candidate{
		{ID: 401, Slot: "main hand", WeightRank: 1, TwoHand: true}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{401: 100, 402: 30, 501: 40}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	if rows, ok := out.Rows["off hand"]; ok {
		t.Fatalf("off hand rows = %+v, want none (the best set wields a two-hander)", rows)
	}
	rowsEqual(t, "main hand", out.Rows["main hand"], []search.Row{{ID: 401, Tie: true}, {ID: 402, Delta: -30, PairedErr: 1, OffHand: 501}})
}

func TestReadsPreppedsExport(t *testing.T) {
	// Lines as tools/sim_export.lua writes them (keys sorted).
	export := `[
{"id":226792,"name":"Feralheart Cap","setID":1667,"slot":"head","stats":{"StatAgility":16},"weightRank":2},
{"id":18420,"name":"Bonecrusher","slot":"main hand","stats":{"StatStrength":26},"twoHand":true,"weightRank":1}
]`
	var got []search.Candidate
	if err := json.Unmarshal([]byte(export), &got); err != nil {
		t.Fatal(err)
	}
	want := []search.Candidate{
		{ID: 226792, Name: "Feralheart Cap", Slot: "head", WeightRank: 2, SetID: 1667},
		{ID: 18420, Name: "Bonecrusher", Slot: "main hand", WeightRank: 1, TwoHand: true},
	}
	if len(got) != 2 || got[0].ID != want[0].ID || got[0].SetID != want[0].SetID || got[1].TwoHand != want[1].TwoHand ||
		got[0].WeightRank != want[0].WeightRank || got[1].Slot != want[1].Slot {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestIdenticalDPSIsATie(t *testing.T) {
	// Two items with the same stats give the same DPS every iteration: a 0 difference with no spread is a tie
	// (upstream's rule: tied unless past 3 paired SE; with no spread, unless the difference isn't 0).
	cands := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 50}, pairedErr: 0}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	rowsEqual(t, "head", out.Rows["head"], []search.Row{{ID: 101, Tie: true}, {ID: 102, Tie: true}})
}

func TestPairsAreFilledWhateverK(t *testing.T) {
	// K 1 still seeds both rings with the weights' top two; a slot with one trinket wears it.
	cands := []search.Candidate{
		{ID: 301, Slot: "finger", WeightRank: 1}, {ID: 302, Slot: "finger", WeightRank: 2}, {ID: 303, Slot: "finger", WeightRank: 3},
		{ID: 401, Slot: "trinket", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{301: 40, 302: 30, 303: 20, 401: 10}, pairedErr: 1}

	best := search.Run(racer, cands, search.Options{K: 1}).Best

	if got := pair(best, "finger 1", "finger 2"); got != [2]int{301, 302} {
		t.Fatalf("rings = %v, want the weights' top two 301 and 302", got)
	}
	if best["trinket 1"] != 401 {
		t.Fatalf("trinkets = %v / %v, want 401 worn", best["trinket 1"], best["trinket 2"])
	}
}

func TestExcludedFiltersLeaveTheirItemsOut(t *testing.T) {
	// The reference leaves out PvP and profession-locked items; a reputation item stays in.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 102, Slot: "head", WeightRank: 2, Filters: []string{"profession"}},
		{ID: 105, Slot: "head", WeightRank: 3, Filters: []string{"reputation", "profession"}}, // a BoP rep recipe, in any order
		{ID: 103, Slot: "head", WeightRank: 4, Filters: []string{"reputation"}},
		{ID: 104, Slot: "head", WeightRank: 5},
	}
	racer := fakeRacer{value: map[int]float64{101: 90, 102: 80, 105: 70, 103: 60, 104: 50}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15, Exclude: map[string]bool{"pvp": true, "profession": true}})

	if out.Best["head"] != 103 {
		t.Fatalf("head = %d, want 103 (101 is PvP, 102 and 105 need a profession)", out.Best["head"])
	}
	rowsEqual(t, "head", out.Rows["head"], []search.Row{{ID: 103, Tie: true}, {ID: 104, Delta: -10, PairedErr: 1}})
}

func TestASlotGroupWithNoCandidates(t *testing.T) {
	// Prepped's exporter lists no off hand for a spec without Dual Wield, and the reference can filter a slot
	// empty: one-handers are raced alone. Best 402 (65); 403 (50) alone is -15. No off hand, no off hand rows.
	cands := []search.Candidate{
		{ID: 402, Slot: "main hand", WeightRank: 1}, {ID: 403, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1, Filters: []string{"pvp"}},
		{ID: 101, Slot: "head", WeightRank: 1},
	}
	racer := fakeRacer{value: map[int]float64{402: 65, 403: 50, 501: 40, 101: 50}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15, Exhaustive: true, Exclude: map[string]bool{"pvp": true}})

	if off, ok := out.Best["off hand"]; out.Best["main hand"] != 402 || ok || out.BestDPS != 115 {
		t.Fatalf("best = %v (off hand %d), DPS %v; want main hand 402 alone, 115", out.Best, off, out.BestDPS)
	}
	if rows, ok := out.Rows["off hand"]; ok {
		t.Fatalf("off hand rows = %+v, want none", rows)
	}
	rowsEqual(t, "main hand", out.Rows["main hand"], []search.Row{{ID: 402, Tie: true}, {ID: 403, Delta: -15, PairedErr: 1}})
}

func TestAWinMustAlsoClearTheDPSFloor(t *testing.T) {
	// Items differing only in flat stats follow identical random paths: paired error 0. A 0.0007 DPS edge is a tie
	// (the seed stays, its row "≈"); a 0.06 edge clears the 0.05 floor and wins.
	cands := []search.Candidate{{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}}
	tiny := fakeRacer{value: map[int]float64{101: 50, 102: 50.0007}, pairedErr: 0}

	out := search.Run(tiny, cands, search.Options{K: 5, Rows: 15})

	if out.Best["head"] != 101 || len(out.Rows["head"]) != 2 || !out.Rows["head"][1].Tie {
		t.Fatalf("best = %v, rows %+v; want the seed 101 kept and 102 a tie", out.Best, out.Rows["head"])
	}
	clear := fakeRacer{value: map[int]float64{101: 50, 102: 50.06}, pairedErr: 0}
	if best := search.Run(clear, cands, search.Options{K: 5}).Best; best["head"] != 102 {
		t.Fatalf("head = %d, want 102 (+0.06 clears the floor)", best["head"])
	}
}

func TestTiesSortTogetherWornFirst(t *testing.T) {
	// K 1: the set wears head 101 (50). Rows against it: 105 (60) +10 wins outright, so it leads; 102 (52) +2 and
	// 104 (51) +1 are inside 3 SE, ties, so they sort after the worn 101 (0), never above it; 103 (40) -10 is last.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 103, Slot: "head", WeightRank: 3}, {ID: 104, Slot: "head", WeightRank: 4},
		{ID: 105, Slot: "head", WeightRank: 5},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 52, 103: 40, 104: 51, 105: 60}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 1, Rows: 15})

	rowsEqual(t, "head", out.Rows["head"], []search.Row{
		{ID: 105, Delta: 10, PairedErr: 1},
		{ID: 101, Tie: true},
		{ID: 102, Delta: 2, PairedErr: 1, Tie: true},
		{ID: 104, Delta: 1, PairedErr: 1, Tie: true},
		{ID: 103, Delta: -10, PairedErr: 1},
	})
}

func TestNarrowedRowsRankOnlyTheirItemsAndWhatTheBestSetWears(t *testing.T) {
	// Narrowed rows (#48, DPS specs): only RowItems are ranked, Rows of them by weights, beside each slot's worn
	// item at 0. Head: 101 and 103 are row items (an effect, a set piece), 102 is worn, 104 is plain stats. Trinkets:
	// every one is a row item and every one is ranked, past the cap of 2 (owner, #48: all trinkets). Hands: nothing but the worn item, which is
	// raced against nothing.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 103, Slot: "head", WeightRank: 3}, {ID: 104, Slot: "head", WeightRank: 4},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
		{ID: 351, Slot: "trinket", WeightRank: 1}, {ID: 352, Slot: "trinket", WeightRank: 2}, {ID: 353, Slot: "trinket", WeightRank: 3},
	}
	value := map[int]float64{101: 50, 102: 60, 103: 55, 104: 58, 201: 30, 202: 20, 351: 40, 352: 30, 353: 20}
	var calls []int
	racer := countingRacer{fakeRacer{value: value, pairedErr: 1}, &calls}
	only := map[int]bool{101: true, 103: true, 351: true, 352: true, 353: true}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 2, RowItems: only})

	ids := func(rs []search.Row) []int {
		var out []int
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	if out.Best["head"] != 102 || out.Best["hands"] != 201 {
		t.Fatalf("best = %v, want head 102, hands 201", out.Best)
	}
	for slot, want := range map[string][]int{"head": {102, 103, 101}, "hands": {201}, "trinket": {351, 352, 353}} {
		if got := ids(out.Rows[slot]); !slices.Equal(got, want) {
			t.Errorf("%s rows = %v, want %v", slot, got, want)
		}
	}
	// The rows' races: head (2 challengers) and trinket 353 (2 positions); nothing for hands; never an empty race.
	if slices.Contains(calls, 0) {
		t.Fatalf("a race with no challengers: %v", calls)
	}
}

func TestNarrowedRowsKeepTheWornItemPastTheCap(t *testing.T) {
	// The worn head 103 is a row item but third by weights: with Rows 1 the head ranks 101 and 103, not 101 alone.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}, {ID: 103, Slot: "head", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{101: 50, 102: 55, 103: 60}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 1, RowItems: map[int]bool{101: true, 102: true, 103: true}})

	if got := out.Rows["head"]; len(got) != 2 || got[0].ID != 103 || got[1].ID != 101 {
		t.Fatalf("head rows = %+v, want 103 (worn, 0) then 101", got)
	}
}

func TestNarrowedRowsAddEachSlotsTopPlainStatItemsAsCalibrationRows(t *testing.T) {
	// Calibration rows (owner, #48 perPoint option 1): beside the row items, each slot's top Calibration plain-stat
	// items by weights (not RowItems, not worn) are ranked too, past the Rows cap, so Prepped's DPS-per-point fit
	// sees plain stats. Head: 101 is the only row item, 102 worn; 103, 104 and 105 are plain, 106 plain but 4th.
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2},
		{ID: 103, Slot: "head", WeightRank: 3}, {ID: 104, Slot: "head", WeightRank: 4},
		{ID: 105, Slot: "head", WeightRank: 5}, {ID: 106, Slot: "head", WeightRank: 6},
		{ID: 201, Slot: "hands", WeightRank: 1}, {ID: 202, Slot: "hands", WeightRank: 2},
	}
	value := map[int]float64{101: 50, 102: 60, 103: 55, 104: 54, 105: 53, 106: 52, 201: 30, 202: 20}
	racer := fakeRacer{value: value, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 6, Rows: 1, RowItems: map[int]bool{101: true}, Calibration: 3})

	ids := func(rs []search.Row) []int {
		var out []int
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	for slot, want := range map[string][]int{"head": {102, 103, 104, 105, 101}, "hands": {201, 202}} {
		if got := ids(out.Rows[slot]); !slices.Equal(got, want) {
			t.Errorf("%s rows = %v, want %v", slot, got, want)
		}
	}
}

func TestCalibrationRowsAreForNarrowedRunsOnly(t *testing.T) {
	// Full rows already rank plain-stat items: Calibration changes nothing there (Rows 1: the worn head alone).
	cands := []search.Candidate{
		{ID: 101, Slot: "head", WeightRank: 1}, {ID: 102, Slot: "head", WeightRank: 2}, {ID: 103, Slot: "head", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{101: 60, 102: 50, 103: 40}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 1, Calibration: 3})

	if got := out.Rows["head"]; len(got) != 1 || got[0].ID != 101 {
		t.Fatalf("head rows = %+v, want 101 alone", got)
	}
}

func TestCalibrationOffHandsStayOutOfMainHandSetups(t *testing.T) {
	// A plain off hand ranked for calibration gets its own off-hand row, but main-hand setups pair only with the
	// off hands the Rows cap picks (row items): calibration adds one challenger (502 in the off hand), not weapon
	// setups.
	cands := []search.Candidate{
		{ID: 401, Slot: "main hand", WeightRank: 1}, {ID: 402, Slot: "main hand", WeightRank: 2},
		{ID: 501, Slot: "off hand", WeightRank: 1}, {ID: 502, Slot: "off hand", WeightRank: 2},
	}
	value := map[int]float64{401: 50, 402: 40, 501: 30, 502: 20}
	challengers := func(calibration int) (int, search.Outcome) {
		var calls []int
		racer := countingRacer{fakeRacer{value: value, pairedErr: 1}, &calls}
		out := search.Run(racer, cands, search.Options{K: 5, Rows: 5, RowItems: map[int]bool{401: true, 402: true, 501: true}, Calibration: calibration})
		total := 0
		for _, n := range calls {
			total += n
		}
		return total, out
	}
	without, _ := challengers(0)
	with, out := challengers(3)
	if with-without != 1 {
		t.Fatalf("calibration raced %d more challengers, want 1 (502 in the off hand alone)", with-without)
	}
	var off []int
	for _, r := range out.Rows["off hand"] {
		off = append(off, r.ID)
	}
	if !slices.Equal(off, []int{501, 502}) {
		t.Fatalf("off hand rows = %v, want 501 then calibration 502", off)
	}
}
