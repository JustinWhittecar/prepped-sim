package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core/proto"
)

// tankMode: tank mode's player (the tank spec map's) and profile (spec §6): the ranking boss from the calibration
// at calPath, its healing and its threat floor (floor > 0 overrides the calibration's).
func tankMode(spec, upstream, calPath string, floor float64, seed int64) (*proto.Player, *tank.Profile) {
	player, healing, err := tank.Player(spec, upstream)
	must(err)
	b, err := os.ReadFile(calPath)
	must(err)
	var cal tanklog.Calibration
	must(json.Unmarshal(b, &cal))
	p, err := tank.Reference(cal, spec, player, healing, floor, seed)
	must(err)
	fmt.Printf("tank mode: %s (%d kills %s to %s); boss %+v; healing %.0f HPS; threat floor %.1f TPS\n",
		calPath, cal.Source.Kills, cal.Source.From, cal.Source.To, p.Boss, p.Healing.Hps, p.Floor)
	fmt.Printf("tank mode: every DPS figure below is the score, -TMI (higher takes less damage)\n")
	return player, p
}
