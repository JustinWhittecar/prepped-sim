package heal

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"

	"github.com/JustinWhittecar/prepped-sim/calibration"
)

// The measured healing-demand files a healer can be ranked against.
const (
	// UBRS: the maintainer's Upper Blackrock Spire kills (cmd/healcalib): 10 players, about 53 s, one healer given a
	// profile's whole intake.
	UBRS = "ubrs"
	// Raid: public Hyjal Summit, Barrow Deeps and Onyxia kills since the 2026-12-16 hotfixes (cmd/wclheal): the raid's fight
	// length, and the load one healer carried.
	Raid = "raid"
)

// Reference: the demand every healer spec is ranked against (cmd/prepped-sim). Changing it changes every healer's
// rankings at their next run.
const Reference = UBRS

var (
	//go:embed demand_ubrs.json
	ubrsJSON []byte
	//go:embed demand_raid.json
	raidJSON []byte
)

// DemandFile: a reference's committed aggregate.
func DemandFile(reference string) (calibration.HealDemand, error) {
	var d calibration.HealDemand
	b, ok := map[string][]byte{UBRS: ubrsJSON, Raid: raidJSON}[reference]
	if !ok {
		return d, fmt.Errorf("no healing demand %q (%s or %s)", reference, UBRS, Raid)
	}
	err := json.Unmarshal(b, &d)
	return d, err
}

// DemandFor: a reference's profile ("tank" or "group") on boss ("all" for every boss pooled) at percentile pct (10, 50 or
// 90), over the boss's median fight length: one healer's measured load where the file has it (raids), else the profile's
// whole intake (UBRS).
func DemandFor(reference, boss, profile string, pct float64) (Demand, error) {
	f, err := DemandFile(reference)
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
	load, overheal := p.DTPS, p.OverhealFrac
	if o := p.OneHealer; o != nil {
		load, overheal = o.HPS, o.OverhealFrac
	} else if reference == Raid {
		return Demand{}, fmt.Errorf("%s has no %s healer measured", boss, profile)
	}
	var hps float64
	switch pct {
	case 10:
		hps = load.P10
	case 50:
		hps = load.P50
	case 90:
		hps = load.P90
	default:
		return Demand{}, fmt.Errorf("percentile %v not measured (10, 50 or 90)", pct)
	}
	return Demand{Boss: boss, Profile: profile, HPS: hps, Seconds: b.FightSeconds.P50, Overheal: overheal,
		Targets: int(math.Round(p.Members.P50)), Pct: pct}, nil
}
