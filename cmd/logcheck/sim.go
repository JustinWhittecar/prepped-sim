package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/combatlog"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// simHit: one landed hit in the sim's debug log: its damage before armor and before the outcome (crit, glance),
// which is what the combat log's "base" amount is; whether it crit; the finisher's combo points; and for Ferocious
// Bite the energy left after its cost (the extra energy it converts).
type simHit struct {
	damage float64
	crit   bool
	cp     int
	extra  float64
}

// The debug log's lines for the player (upstream's Unit.Log formats, sim/core spell_result.go and energy.go).
var (
	// calcDamage's [DEBUG] line comes before each hit's line: AfterAttackerMods is the damage before armor and outcome.
	debugLine = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] \[Target 1\] (\{[^}]*\}) \[DEBUG\] .*AfterAttackerMods:([0-9.]+),`)
	hitLine   = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] \[Target 1\] (\{(SpellID: (\d+)|OtherID: 3)[^}]*\}) (tick )?(\w+) for ([0-9.]+) damage`)
	cpLine    = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] Spent (\d+) combo points from \{SpellID: (\d+)\}`)
	costLine  = regexp.MustCompile(`^\[[-0-9.]+\] \[Cat \(#1\)\] Spent [0-9.]+ energy from \{SpellID: 22829\} \([0-9.]+ --> ([0-9.]+)\)`)
	simDirect = map[string]string{"9830": combatlog.Shred, "22829": combatlog.Bite, "31018": combatlog.Bite + " (book rank)"}
	simTicks  = map[string]string{"9904": combatlog.Rake, "9896": combatlog.Rip}
)

// simulate runs req with debug logs and reads the compared abilities' landed hits out of them.
func simulate(req *proto.RaidSimRequest) map[string][]simHit {
	res := core.RunRaidSim(req)
	if res.Error != nil {
		must(fmt.Errorf("sim: %v", res.Error))
	}
	out := map[string][]simHit{}
	cp := map[string]int{} // finisher -> combo points it last spent
	extra := 0.0
	before := map[string]float64{} // action -> its last [DEBUG] AfterAttackerMods
	for line := range strings.Lines(res.Logs) {
		if m := debugLine.FindStringSubmatch(line); m != nil {
			before[m[1]], _ = strconv.ParseFloat(m[2], 64)
			continue
		}
		if m := cpLine.FindStringSubmatch(line); m != nil {
			cp[m[2]], _ = strconv.Atoi(m[1])
			continue
		}
		if m := costLine.FindStringSubmatch(line); m != nil {
			extra, _ = strconv.ParseFloat(m[1], 64)
			continue
		}
		m := hitLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var ability string
		switch {
		case m[3] == "":
			ability = combatlog.White
		case m[4] != "":
			ability = simTicks[m[3]]
		default:
			ability = simDirect[m[3]]
		}
		d, ok := before[m[1]]
		if ability == "" || !ok {
			continue
		}
		delete(before, m[1])
		h := simHit{damage: d, crit: strings.HasPrefix(m[5], "Crit"), cp: cp[m[3]]}
		if ability == combatlog.Bite {
			h.extra = extra
		}
		out[ability] = append(out[ability], h)
	}
	return out
}
