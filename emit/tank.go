package emit

import (
	"bytes"
	"fmt"
	"sort"
)

// RoleTank: Provenance.Role for a tank run (spec §6 "Tanks"). DPS runs leave Role empty; healer runs use "healer".
const RoleTank = "tank"

// Tank: a tank run's figures. Its rows, near diffs and consumable values are TMI differences: the best set's TMI
// minus the row's (negative: the row takes more damage), as engine's tank mode measures them.
type Tank struct {
	TPS   float64 // the best set's threat per second
	Floor float64 // the threat floor its rows were held to (TPS)
	Boss  string  // the ranking encounter's boss ("Umbrinoth", upstream's Barrow Deeps/Umbrinoth preset)
}

// writeTank: a tank run's head: role, the best set's TMI (BestDPS holds its score, -TMI), TPS, the floor and boss.
func writeTank(w *bytes.Buffer, r Run) error {
	if r.Tank == nil {
		return fmt.Errorf("a tank run without its tank figures")
	}
	w.WriteString("        -- Tank (prepped-sim SPEC §6): ranked by TMI among sets at or above the threat floor. tmi is the best set's;\n" +
		"        -- every slots, near and consumables figure is a TMI difference against it (best's TMI minus the row's: negative\n" +
		"        -- takes more damage; Prepped shows it as % more or less damage taken). belowFloor: items whose set falls under the\n" +
		"        -- floor, never ranked. near lists alternatives within 0.5% of its TMI (search.NearShare). Rounded to 0.1.\n")
	fmt.Fprintf(w, "        role = %s, metric = \"tmi\", tmi = %s, tps = %s, floor = %s, boss = %s,\n",
		str(RoleTank), num(-r.Outcome.BestDPS), num(r.Tank.TPS), num(r.Tank.Floor), str(r.Tank.Boss))
	return nil
}

// writeBelowFloor: the items left out of the rows for falling under the floor, if any.
func writeBelowFloor(w *bytes.Buffer, ids []int) {
	if len(ids) == 0 {
		return
	}
	sort.Ints(ids)
	w.WriteString("        belowFloor = {")
	last := 0
	for _, id := range ids {
		if id != last {
			fmt.Fprintf(w, " [%d] = true,", id)
		}
		last = id
	}
	w.WriteString(" },\n")
}
