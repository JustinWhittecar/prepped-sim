package heal

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"

	"github.com/JustinWhittecar/prepped-sim/calibration"
)

// demand_ubrs.json: the healing-demand profiles measured from the maintainer's UBRS kills (cmd/healcalib).
//
//go:embed demand_ubrs.json
var demandJSON []byte

// DemandFile: the committed aggregate.
func DemandFile() (calibration.HealDemand, error) {
	var d calibration.HealDemand
	err := json.Unmarshal(demandJSON, &d)
	return d, err
}

// DemandFor: profile ("tank" or "group") on boss ("all" for every boss pooled), its intake at percentile pct of
// the kills (10, 50 or 90), over the boss's median fight length.
func DemandFor(boss, profile string, pct float64) (Demand, error) {
	f, err := DemandFile()
	if err != nil {
		return Demand{}, err
	}
	var b *calibration.HealBoss
	if boss == "all" {
		b = &f.Pooled
	}
	for i := range f.Bosses {
		if f.Bosses[i].Boss == boss {
			b = &f.Bosses[i]
		}
	}
	if b == nil {
		return Demand{}, fmt.Errorf("no demand measured for %q", boss)
	}
	p, ok := b.Profiles[profile]
	if !ok {
		return Demand{}, fmt.Errorf("no %q profile for %q", profile, boss)
	}
	var hps float64
	switch pct {
	case 10:
		hps = p.DTPS.P10
	case 50:
		hps = p.DTPS.P50
	case 90:
		hps = p.DTPS.P90
	default:
		return Demand{}, fmt.Errorf("percentile %v not measured (10, 50 or 90)", pct)
	}
	return Demand{Boss: boss, Profile: profile, HPS: hps, Seconds: b.FightSeconds.P50, Overheal: p.OverhealFrac,
		Targets: int(math.Round(p.Members.P50)), Pct: pct}, nil
}
