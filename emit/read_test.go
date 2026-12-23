package emit_test

import (
	"maps"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
)

// What Lua writes, ReferenceBest reads back: the reference's best set, not a later case's.
func TestReferenceBestReadsWhatLuaWrites(t *testing.T) {
	run := cat()
	got, err := emit.ReferenceBest(lua(t, run))
	if err != nil {
		t.Fatal(err)
	}
	if want := run.Outcome.Best; !maps.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	for _, bad := range []string{"", "ns.SimRankings = {}", "\n cases = {\n { best = { } } }", "\n cases = {\n { best = { [99] = 5, } } }"} {
		if got, err := emit.ReferenceBest([]byte(bad)); err == nil {
			t.Errorf("%q read as %v, want an error", bad, got)
		}
	}
}
