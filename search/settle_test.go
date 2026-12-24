package search_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// lateRacer: the searches (coarse) see the late items as worth nothing; only the rows (fine) see their value, as a
// tank's 1-3% wins showed only there.
type lateRacer struct {
	fakeRacer
	late map[int]bool
	fine *bool
}

func (r lateRacer) SetFine(on bool) bool { was := *r.fine; *r.fine = on; return was }
func (r lateRacer) Race(b search.Set, cs []search.Set) []search.Result {
	f := r.fakeRacer
	if !*r.fine {
		f.value = map[int]float64{}
		for id, v := range r.value {
			if !r.late[id] {
				f.value[id] = v
			}
		}
	}
	return f.Race(b, cs)
}

func beating(rows map[string][]search.Row) (n int) {
	for _, rs := range rows {
		for _, r := range rs {
			if r.Delta > 0 && !r.Tie {
				n++
			}
		}
	}
	return n
}

func TestSettleWearsWhatOnlyTheRowsSee(t *testing.T) {
	racer := lateRacer{fakeRacer{value: wideValues, pairedErr: 1}, map[int]bool{8: true, 9: true}, new(bool)}
	o := search.Options{K: 2, Wide: 20, Rows: 20}
	if out := search.Run(racer, wideTrinkets(), o); beating(out.Rows) != 2 {
		t.Fatalf("without Settle %d rows beat the best set, want 2 (8 and 9): the world tests nothing", beating(out.Rows))
	}
	o.Settle = 1
	out := search.Run(racer, wideTrinkets(), o)
	if got := trinketsOf(out.Best); !reflect.DeepEqual(got, []int{8, 9}) || beating(out.Rows) != 0 {
		t.Fatalf("best %v with %d rows beating it, want 8 and 9 and none", got, beating(out.Rows))
	}
	// A raid case settles too, on items it doesn't add.
	ref := search.Set{"trinket 1": 1, "trinket 2": 2}
	o.WideNew = true
	raid := search.Raid(racer, wideTrinkets(), []int{8}, ref, o).Outcome
	if got := trinketsOf(raid.Best); !reflect.DeepEqual(got, []int{8, 9}) || beating(raid.Rows) != 0 {
		t.Fatalf("raid best %v with %d rows beating it, want 8 and 9 and none", got, beating(raid.Rows))
	}
}

func TestSettleStopsAtItsCap(t *testing.T) {
	// 8 is worth wearing only once 5 is, so it takes a second pass.
	cands := []search.Candidate{{ID: 1, Slot: "head", WeightRank: 1}, {ID: 5, Slot: "head", WeightRank: 2},
		{ID: 2, Slot: "neck", WeightRank: 1}, {ID: 8, Slot: "neck", WeightRank: 2}}
	racer := lateRacer{fakeRacer{value: map[int]float64{1: 10, 5: 20, 2: 10, 8: 5}, pairedErr: 1,
		bonus: setBonus([]int{5, 8}, 2, 20)}, map[int]bool{5: true}, new(bool)}
	for settle, want := range map[int]int{0: 1, 1: 1, 2: 0} {
		// K 1: 8 never raced beside 5 by the search. 5's own pass tries only what won before it.
		out := search.Run(racer, cands, search.Options{K: 1, Wide: 20, Rows: 20, Settle: settle})
		if got := beating(out.Rows); got != want {
			t.Errorf("Settle %d: %d rows beat the best set %v, want %d", settle, got, out.Best, want)
		}
	}
}

// lateBatch: only the enchanted races (the rows') see the late items' worth, and that 902 and 912 go together.
type lateBatch struct {
	batchEnchantRacer
	late map[int]float64
}

func (r lateBatch) RaceEnchanted(b search.Set, be search.Enchants, cs []search.Set, es []search.Enchants) []search.Result {
	out := r.batchEnchantRacer.RaceEnchanted(b, be, cs, es)
	worth := func(s search.Set) (v float64) {
		for _, id := range s {
			v += r.late[id]
		}
		if s["tabard"] == 902 && s["shirt"] == 912 {
			v += 25
		}
		return v
	}
	for i := range out {
		out[i].Delta += worth(cs[i]) - worth(b)
	}
	return out
}

func TestShardedSettleGivesTheUnshardedRun(t *testing.T) {
	// taskWorld with late items: 902 in the reference, 912 only beside it (a second pass), and the raid's 922.
	cands, br := taskWorld()
	for id, slot := range map[int]string{901: "tabard", 902: "tabard", 911: "shirt", 912: "shirt"} {
		cands = append(cands, search.Candidate{ID: id, Slot: slot, WeightRank: id % 10})
		br.value[id] = 25 // a tie to the searches
	}
	cands = append(cands, search.Candidate{ID: 921, Slot: "ammo", WeightRank: 1},
		search.Candidate{ID: 922, Slot: "ammo", WeightRank: 9, Filters: []string{"onyxia"}})
	br.value[921], br.value[922] = 30, 20
	r := lateBatch{br, map[int]float64{902: 20, 912: -5, 922: 40}}
	o := taskOpts()
	o.Exhaustive, o.RowItems = false, nil
	o.Wide, o.WideNew, o.RowBatch, o.RowWork, o.Rows, o.Settle = 5, true, 2, 1.7, 20, 2
	want := flow(r, cands, o)
	ref, raid := want.Ref, want.Raid.Outcome
	if ref.Best["tabard"] != 902 || ref.Best["shirt"] != 912 || raid.Best["ammo"] != 922 {
		t.Fatalf("nothing settled: reference %v, raid %v", ref.Best, raid.Best)
	}
	if a, b := beating(ref.Rows), beating(raid.Rows); a != 0 || b != 0 {
		t.Fatalf("%d reference and %d raid rows still beat their best set", a, b)
	}
	for _, a := range want.Allow {
		if a.Outcome.Best["tabard"] != 902 {
			t.Fatalf("the allowing case started before the reference settled: %v", a.Outcome.Best)
		}
	}
	for _, shards := range []int{1, 2, 3, 8, 40} {
		t.Run(fmt.Sprint(shards, " shards"), func(t *testing.T) {
			got, _ := pipeline(t, cands, r, o, shards)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("sharded:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}
