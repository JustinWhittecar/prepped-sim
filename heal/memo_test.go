//go:build with_db

package heal_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// A later stage of a staged run replays a set's sim from an earlier stage's memo file instead of simming it again,
// and gets the same output; a racer with other settings (here the seed) doesn't take that answer.
func TestMemoReplaysAnEarlierStagesSims(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prepare.memo")
	first, set := priestRacer(t, "Priest HOLY", "tank", heal.CapThenHeadroom)
	first.Memo = heal.NewMemo()
	want := first.Run(set, nil)
	if first.Sims.Load() != 1 {
		t.Fatalf("first stage: %d sims, want 1", first.Sims.Load())
	}
	if err := first.Memo.Save(path); err != nil {
		t.Fatal(err)
	}

	next, _ := priestRacer(t, "Priest HOLY", "tank", heal.CapThenHeadroom)
	next.Memo = heal.NewMemo()
	if err := next.Memo.Load(path); err != nil {
		t.Fatal(err)
	}
	got := next.Run(set, nil)
	if next.Sims.Load() != 0 || next.Memo.Hits.Load() != 1 {
		t.Errorf("next stage: %d sims, %d replayed; want 0 and 1", next.Sims.Load(), next.Memo.Hits.Load())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("replayed output differs:\n got %+v\nwant %+v", got, want)
	}
	if a, b := next.Race(set, nil), first.Race(set, nil); !reflect.DeepEqual(a, b) {
		t.Errorf("races differ: %+v, %+v", a, b)
	}

	other, _ := priestRacer(t, "Priest HOLY", "tank", heal.CapThenHeadroom)
	other.Seed++
	other.Memo = heal.NewMemo()
	if err := other.Memo.Load(path); err != nil {
		t.Fatal(err)
	}
	other.Run(set, nil)
	if other.Sims.Load() != 1 {
		t.Errorf("another seed: %d sims, want 1 (the memo's answer is for another seed)", other.Sims.Load())
	}

	group, _ := priestRacer(t, "Priest HOLY", "group", heal.CapThenHeadroom)
	group.Memo = heal.NewMemo()
	if err := group.Memo.Load(path); err != nil {
		t.Fatal(err)
	}
	group.Run(set, nil)
	if group.Sims.Load() != 1 {
		t.Errorf("the group profile: %d sims, want 1 (its fight has more dummies)", group.Sims.Load())
	}
}

// A set raced twice at once (the baseline among its own challengers, or one set in two goroutines) is simmed once.
func TestASetRacedTwiceAtOnceIsSimmedOnce(t *testing.T) {
	r, set := priestRacer(t, "Priest HOLY", "tank", heal.CapThenHeadroom)
	r.Race(set, []search.Set{set, set, set})
	if r.Sims.Load() != 1 {
		t.Errorf("%d sims, want 1", r.Sims.Load())
	}
}
