package emit_test

import (
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// A tank run carries its role, TMI (BestDPS holds -TMI), TPS, floor and boss, and leaves rows under the threat
// floor out of slots, listing them in belowFloor.
func TestATankRunsRoleTMIAndFloor(t *testing.T) {
	r := cat()
	r.Spec = "FERAL_BEAR"
	r.Role = emit.RoleTank
	r.Tank = &emit.Tank{TPS: 812.44, Floor: 589, Boss: "UBRS pooled"}
	r.Outcome.BestDPS = -1234.56
	r.Outcome.Rows = map[string][]search.Row{"head": {
		{ID: 101}, {ID: 102, Delta: -12.34, PairedErr: 1}, {ID: 103, Delta: -search.BelowFloor},
	}}
	b := lua(t, r)
	check(t, b, "FERAL_BEAR.preraid.single", `
eq(R.role, "tank", "role"); eq(R.metric, "tmi", "metric"); eq(R.tmi, 1234.6, "tmi"); eq(R.tps, 812.4, "tps"); eq(R.floor, 589, "floor")
eq(R.boss, "UBRS pooled", "boss"); eq(R.dps, nil, "dps")
eq(#R.slots[1], 2, "head rows"); eq(R.slots[1][2][2], -12.3, "row 102")
eq(R.belowFloor[103], true, "103 below the floor"); eq(R.belowFloor[102], nil, "102 ranked")
`)
	if strings.Contains(string(lua(t, cat())), "belowFloor") || strings.Contains(string(lua(t, cat())), `role = "tank"`) {
		t.Errorf("a DPS run writes tank fields")
	}
	r.Tank = nil
	if _, err := emit.Lua([]emit.Run{r}); err == nil {
		t.Errorf("a tank run without its figures: no error")
	}
}
