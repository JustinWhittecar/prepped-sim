package emit_test

import (
	"bytes"
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
)

func catEP() *emit.EP {
	return &emit.EP{
		Values: map[string]float64{"StatStrength": 1, "StatAgility": 1.13324, "StatIntellect": -0.01, "PseudoStatMainHandDps": 3.62777},
		Stdev:  map[string]float64{"StatStrength": 0.0101, "StatAgility": 0.012, "StatIntellect": 0.005, "PseudoStatMainHandDps": 0.04},
		Gear:   "ui/specs/druid/feralcat/gear_sets/cat.gear.siml", Metric: "dps", Reference: "StatStrength", Upstream: "v1.0.57",
	}
}

func TestTheRunCarriesItsEP(t *testing.T) {
	r := cat()
	r.EP = catEP()
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.ep.StatStrength, 1, "reference")
eq(R.ep.StatAgility, 1.1332, "agility at 1e-4")
eq(R.ep.StatIntellect, -0.01, "a stat that costs DPS stays negative")
eq(R.ep.PseudoStatMainHandDps, 3.6278, "weapon DPS")
eq(R.epStdev.StatAgility, 0.012, "stdev")
eq(R.epStdev.PseudoStatMainHandDps, 0.04, "stdev pseudo")
eq(R.epGear, "ui/specs/druid/feralcat/gear_sets/cat.gear.siml", "gear")
eq(R.epMetric, "dps", "metric")
eq(R.epReference, "StatStrength", "reference")
eq(R.epUpstream, "v1.0.57", "upstream")
local n = 0
for _ in pairs(R.ep) do n = n + 1 end
eq(n, 4, "every weighed stat")
`)
	// The same EP gives the same bytes.
	r2 := cat()
	r2.EP = catEP()
	if !bytes.Equal(lua(t, r), lua(t, r2)) {
		t.Error("the same EP gave different bytes")
	}
}

// Drift past 15% from upstream's preset is a recorded warning (owner 2026-12-14): the EP is written with it.
func TestTheRunRecordsEPDrift(t *testing.T) {
	r := cat()
	r.EP = catEP()
	r.EP.Drift = map[string]emit.Drift{"StatAgility": {Ours: 1.13324, Upstream: 0.9, Pct: 25.916}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.ep.StatAgility, 1.1332, "EP still written")
eq(R.epDrift.StatAgility.ours, 1.1332, "ours")
eq(R.epDrift.StatAgility.upstream, 0.9, "upstream")
eq(R.epDrift.StatAgility.pct, 25.9, "pct")
local n = 0
for _ in pairs(R.epDrift) do n = n + 1 end
eq(n, 1, "only the drifting stat")
`)
	// No drift: no epDrift.
	r.EP.Drift = nil
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `eq(R.epDrift, nil, "epDrift")`)
}

// The contract with Prepped: these are the ep* fields its Sim.ep reads (test/sim_ep_test.lua checks the same set against
// a real sample). A field added or renamed here needs its reader there.
func TestTheRunsEPFieldsAreTheOnesPreppedReads(t *testing.T) {
	r := cat()
	r.EP = catEP()
	r.EP.Drift = map[string]emit.Drift{"StatAgility": {Ours: 1.13324, Upstream: 0.9, Pct: 25.916}}
	r.EP.Threat = &emit.ThreatEP{Values: map[string]float64{"StatStrength": 1}, Stdev: map[string]float64{"StatStrength": 0.01},
		Reference: "StatStrength"}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
local got = {}
for k in pairs(R) do if k:match("^ep") then got[#got + 1] = k end end
table.sort(got)
eq(table.concat(got, " "), "ep epDrift epGear epMetric epReference epStdev epThreat epThreatReference epThreatStdev epUpstream", "fields")
`)
}

// A tank's run carries threat EP beside its TMI EP; a run without it has no epThreat.
func TestATanksRunCarriesItsThreatEP(t *testing.T) {
	r := cat()
	r.EP = catEP()
	r.EP.Metric, r.EP.Reference = "tmi", "StatStamina"
	r.EP.Values["StatStamina"], r.EP.Stdev["StatStamina"] = 1, 0.03
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `eq(R.epThreat, nil, "epThreat")`)
	r.EP.Threat = &emit.ThreatEP{Values: map[string]float64{"StatStrength": 1, "StatAgility": 0.81234}, Reference: "StatStrength",
		Stdev: map[string]float64{"StatStrength": 0.01, "StatAgility": 0.02}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.epMetric, "tmi", "ep's own metric")
eq(R.epReference, "StatStamina", "ep's own reference")
eq(R.epThreat.StatAgility, 0.8123, "threat agility")
eq(R.epThreatStdev.StatAgility, 0.02, "threat stdev")
eq(R.epThreatReference, "StatStrength", "threat reference")
`)
	r.EP.Threat.Values["StatStrength"] = 2
	if _, err := emit.Lua([]emit.Run{r}); err == nil {
		t.Error("threat EP whose reference isn't 1: written")
	}
}

func TestARunWithoutEPHasNone(t *testing.T) {
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `
eq(R.ep, nil, "ep")
eq(R.epStdev, nil, "epStdev")
eq(R.epGear, nil, "epGear")
`)
}

func TestRefusesEPItCannotWrite(t *testing.T) {
	for name, breakIt := range map[string]func(*emit.EP){
		"metric":             func(e *emit.EP) { e.Metric = "hps" },
		"no gear":            func(e *emit.EP) { e.Gear = "" },
		"no upstream":        func(e *emit.EP) { e.Upstream = "" },
		"reference not 1":    func(e *emit.EP) { e.Values["StatStrength"] = 0.9 },
		"reference missing":  func(e *emit.EP) { e.Reference = "StatAttackPower" },
		"a stat's name":      func(e *emit.EP) { e.Values["agility"], e.Stdev["agility"] = 1, 0 },
		"not a number":       func(e *emit.EP) { e.Values["StatAgility"] = math.NaN() },
		"infinite":           func(e *emit.EP) { e.Values["StatAgility"] = math.Inf(1) },
		"negative stdev":     func(e *emit.EP) { e.Stdev["StatAgility"] = -1 },
		"stdev missing":      func(e *emit.EP) { delete(e.Stdev, "StatAgility") },
		"drift on no EP":     func(e *emit.EP) { e.Drift = map[string]emit.Drift{"StatHasteRating": {1, 1, 0}} },
		"drift not a number": func(e *emit.EP) { e.Drift = map[string]emit.Drift{"StatAgility": {math.NaN(), 1, 0}} },
	} {
		r := cat()
		r.EP = catEP()
		breakIt(r.EP)
		if _, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}
