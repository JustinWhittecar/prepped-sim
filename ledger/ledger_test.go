//go:build with_db

package ledger_test

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/ledger"
)

func init() { ledger.UpstreamDir = "../../src/forever" }

// Every engine fact holds on the pinned engine. Each result names what it measured.
func TestEveryEngineFactHoldsOnThePinnedEngine(t *testing.T) {
	for _, f := range ledger.EngineFacts {
		r := ledger.Check(f)
		t.Logf("%s: %s", f.ID, r.Measured)
		if !r.Pass {
			t.Errorf("%s (%s, %s) fails: %s", f.ID, f.Source, f.Date, r.Measured)
		}
	}
}

// A gate only ever seen passing is a claim: the same fact with a wrong number must fail.
func TestAFactWithAWrongNumberFails(t *testing.T) {
	for _, f := range ledger.EngineFacts {
		wrong := f
		wrong.Want = f.Want * 1.1
		if r := ledger.Check(wrong); r.Pass {
			t.Errorf("%s with %v in place of %v still passes (%s): the check can't fail", f.ID, wrong.Want, f.Want, r.Measured)
		}
	}
}

func TestTheRatingFactsAreInTheLedger(t *testing.T) {
	want := map[string]bool{"crit-rating": true, "hit-rating": true, "haste-rating": true, "expertise-rating": true, "hit-cap": true, "weapon-dps": true, "bear-enchant-armor": true}
	for _, f := range ledger.EngineFacts {
		delete(want, f.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing facts: %v", want)
	}
}
