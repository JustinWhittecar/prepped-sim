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

func TestARunWithoutEPHasNone(t *testing.T) {
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `
eq(R.ep, nil, "ep")
eq(R.epStdev, nil, "epStdev")
eq(R.epGear, nil, "epGear")
`)
}

func TestRefusesEPItCannotWrite(t *testing.T) {
	for name, breakIt := range map[string]func(*emit.EP){
		"metric":            func(e *emit.EP) { e.Metric = "hps" },
		"no gear":           func(e *emit.EP) { e.Gear = "" },
		"no upstream":       func(e *emit.EP) { e.Upstream = "" },
		"reference not 1":   func(e *emit.EP) { e.Values["StatStrength"] = 0.9 },
		"reference missing": func(e *emit.EP) { e.Reference = "StatAttackPower" },
		"a stat's name":     func(e *emit.EP) { e.Values["agility"], e.Stdev["agility"] = 1, 0 },
		"not a number":      func(e *emit.EP) { e.Values["StatAgility"] = math.NaN() },
		"infinite":          func(e *emit.EP) { e.Values["StatAgility"] = math.Inf(1) },
		"negative stdev":    func(e *emit.EP) { e.Stdev["StatAgility"] = -1 },
		"stdev missing":     func(e *emit.EP) { delete(e.Stdev, "StatAgility") },
	} {
		r := cat()
		r.EP = catEP()
		breakIt(r.EP)
		if _, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}
