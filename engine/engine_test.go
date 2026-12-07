package engine_test

import (
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// RaceTop (step 3's chunks) returns the top n rows alone, best first, and the same winner as racing every row.
func TestRaceTopReturnsTheTopRowsBestFirst(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	base := search.Set{"main hand": 18420}
	challengers := []search.Set{
		{"main hand": 18420, "finger 2": 13098},
		{"main hand": 18420, "head": 226792, "finger 2": 13098},
		{"main hand": 18420, "trinket 1": 11815},
		{"main hand": 18420, "head": 226792},
	}
	all := r.Race(base, challengers)
	best := 0
	for i := range all {
		if all[i].Delta > all[best].Delta {
			best = i
		}
	}

	got := r.RaceTop(base, challengers, 2)

	if len(got) != 2 {
		t.Fatalf("RaceTop(2) = %d rows, want 2", len(got))
	}
	if got[0].Delta < got[1].Delta {
		t.Fatalf("rows not best first: %+v", got)
	}
	if !same(got[0].Set, all[best].Set) {
		t.Fatalf("RaceTop's best %v, racing every row's best %v", got[0].Set, all[best].Set)
	}
}

func same(a, b search.Set) bool {
	if len(a) != len(b) {
		return false
	}
	for p, id := range a {
		if b[p] != id {
			return false
		}
	}
	return true
}

// A memo saved by one job answers the same requests in the next without racing, with the same results.
func TestMemoReplaysWithoutRacing(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	base := search.Set{"main hand": 18420}
	challengers := []search.Set{{"main hand": 18420, "finger 2": 13098}, {"main hand": 18420, "head": 226792}}
	first := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	want := first.Race(base, challengers)
	wantDPS := first.DPS(base, nil)
	path := filepath.Join(t.TempDir(), "m.memo")
	if err := first.Save(path); err != nil {
		t.Fatal(err)
	}

	next := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	if err := next.Load(path); err != nil {
		t.Fatal(err)
	}
	got := next.Race(base, challengers)
	gotDPS := next.DPS(base, nil)

	if n := next.Sims.Load(); n != 0 || next.Hits.Load() != 2 {
		t.Fatalf("replay raced %d times, %d hits; want 0 races, 2 hits", n, next.Hits.Load())
	}
	if gotDPS != wantDPS || len(got) != len(want) {
		t.Fatalf("replay DPS %v, %d rows; want %v, %d", gotDPS, len(got), wantDPS, len(want))
	}
	for i := range want {
		if got[i].Delta != want[i].Delta || got[i].PairedErr != want[i].PairedErr || !same(got[i].Set, want[i].Set) {
			t.Fatalf("row %d: replay %+v, raced %+v", i, got[i], want[i])
		}
	}
	// Another seed is another question: the memo must not answer it.
	other := engine.NewMemo(&engine.Racer{Player: player, Seed: 8, Precision: 1})
	if err := other.Load(path); err != nil {
		t.Fatal(err)
	}
	other.Race(base, challengers)
	if other.Hits.Load() != 0 {
		t.Fatal("a memo at seed 7 answered a race at seed 8")
	}
}

// Deferring (a sharded run's stage leaving a task to a shard job): the memo still answers what it holds, and a
// request it doesn't hold panics with search.Deferred instead of racing.
func TestADeferringMemoAnswersWhatItHoldsAndRacesNothing(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	base := search.Set{"main hand": 18420}
	held := []search.Set{{"main hand": 18420, "head": 226792}}
	m := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	want := m.Race(base, held)
	if m.SetDeferring(true) {
		t.Fatal("a new memo was already deferring")
	}
	if got := m.Race(base, held); got[0].Delta != want[0].Delta {
		t.Fatalf("deferring replay %+v, raced %+v", got, want)
	}
	sims := m.Sims.Load()
	func() {
		defer func() {
			if _, ok := recover().(search.Deferred); !ok {
				t.Fatal("a request the memo doesn't hold didn't panic with search.Deferred")
			}
		}()
		m.Race(base, []search.Set{{"main hand": 18420, "finger 2": 13098}})
	}()
	if m.Sims.Load() != sims {
		t.Fatal("a deferring memo raced")
	}
	if !m.SetDeferring(false) {
		t.Fatal("SetDeferring didn't report it was on")
	}
}

// Simmed: whether upstream models an enchant, read off its database and effect registry (spec §10), no hand list.
func TestSimmedIsWhatUpstreamCanModel(t *testing.T) {
	r := &engine.Racer{}
	for id, want := range map[int]bool{
		247:    true,  // Cloak - Minor Agility: stats
		1897:   true,  // Weapon - Superior Striking: weapon damage
		2543:   true,  // Arcanum of Rapidity: haste, a pseudo-stat only
		1900:   true,  // Weapon - Crusader: effect code
		912:    false, // Weapon - Demonslaying: in the database, no effect code, nothing to apply
		1899:   false, // Weapon - Unholy Weapon: likewise
		909:    false, // Gloves - Advanced Herbalism: a profession skill, nothing a sim applies
		999999: false, // not in the database at all
	} {
		if got := r.Simmed(id); got != want {
			t.Errorf("Simmed(%d) = %v, want %v", id, got, want)
		}
	}
}
