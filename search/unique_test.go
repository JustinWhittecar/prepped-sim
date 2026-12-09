package search_test

import (
	"encoding/json"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// Unique-equipped groups (Prepped issue #83): all sixteen Watchers signets share the client's limitCategory 710, so
// a set wears at most one. Candidate.Unique is the group Prepped's export gives (0: none).

func TestASetWearsOneItemOfAUniqueGroup(t *testing.T) {
	// Warden's (301, 50) and Watcher's (302, 45) are the two best rings, but share group 710: the best set is
	// Warden's plus the best ring outside the group, 303 (20). Without the rule it would wear 301 + 302 = 95.
	cands := []search.Candidate{
		{ID: 301, Slot: "finger", WeightRank: 1, Unique: 710}, {ID: 302, Slot: "finger", WeightRank: 2, Unique: 710},
		{ID: 303, Slot: "finger", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{301: 50, 302: 45, 303: 20}, pairedErr: 1}

	for _, opts := range []search.Options{{K: 5}, {K: 1}, {K: 5, Exhaustive: true}} {
		best := search.Run(racer, cands, opts).Best
		if got := pair(best, "finger 1", "finger 2"); got != [2]int{301, 303} {
			t.Fatalf("K %d exhaustive %v: rings = %v (set %v), want 301 and 303", opts.K, opts.Exhaustive, got, best)
		}
	}
}

func TestARingRowNeverSitsBesideItsGroup(t *testing.T) {
	// Best: 301 (50, group 710) + 303 (20). Watcher's (302, 45) can only replace Warden's: -5. Beside it, in place
	// of 303, it would read +25, a set nobody can wear.
	cands := []search.Candidate{
		{ID: 301, Slot: "finger", WeightRank: 1, Unique: 710}, {ID: 302, Slot: "finger", WeightRank: 2, Unique: 710},
		{ID: 303, Slot: "finger", WeightRank: 3},
	}
	racer := fakeRacer{value: map[int]float64{301: 50, 302: 45, 303: 20}, pairedErr: 1}

	out := search.Run(racer, cands, search.Options{K: 5, Rows: 15})

	rowsEqual(t, "finger", out.Rows["finger"], []search.Row{
		{ID: 301, Tie: true}, {ID: 303, Tie: true}, {ID: 302, Delta: -5, PairedErr: 1},
	})
}

func TestReadsTheUniqueGroup(t *testing.T) {
	export := `[{"id":275981,"name":"Warden's Signet of Ferocity","slot":"finger","unique":710,"weightRank":1},
{"id":18821,"name":"Quick Strike Ring","slot":"finger","weightRank":2}]`
	var got []search.Candidate
	if err := json.Unmarshal([]byte(export), &got); err != nil {
		t.Fatal(err)
	}
	if got[0].Unique != 710 || got[1].Unique != 0 {
		t.Fatalf("unique = %d, %d; want 710, 0", got[0].Unique, got[1].Unique)
	}
}
