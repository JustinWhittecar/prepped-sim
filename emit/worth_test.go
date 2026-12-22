package emit_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
)

func catWorth() *emit.Worth {
	return &emit.Worth{
		Metric: "dps", Gear: "ui/specs/druid/feralcat/gear_sets/cat.gear.siml", Upstream: "v1.0.57", PerEP: 0.81236,
		Sets:    map[int]map[int]emit.WorthValue{1667: {4: {V: 11.6149, SE: 0.4712}, 5: {}}, 142: {3: {V: 25.126, SE: 0.4666}}},
		Effects: map[int]emit.WorthValue{11815: {V: 3.604, SE: 0.44}, 18370: {}, 9: {V: -1.5, SE: 0.2}},
	}
}

func TestTheRunCarriesItsWorths(t *testing.T) {
	r := cat()
	r.Worth = catWorth()
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.setValues[1667][4].v, 11.61, "a bonus at 0.01")
eq(R.setValues[1667][4].se, 0.47, "its standard error")
eq(R.setValues[1667][5].v, 0, "one that does nothing is there, at 0")
eq(R.setValues[142][3].v, 25.13, "another set")
eq(R.effects[11815].v, 3.6, "an item")
eq(R.effects[9].v, -1.5, "one that costs DPS stays negative")
eq(R.effects[11815].threat, nil, "no threat for DPS")
eq(R.worthMetric, "dps", "metric")
eq(R.worthGear, "ui/specs/druid/feralcat/gear_sets/cat.gear.siml", "gear")
eq(R.worthUpstream, "v1.0.57", "upstream")
eq(R.worthPerEP, 0.8124, "per EP")
eq(R.worthPerThreatEP, nil, "no threat EP")
`)
	r.Worth.PerEP = 0
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `eq(R.worthPerEP, nil, "unknown without the run's EP")`)
}

func TestATanksWorthsCarryThreat(t *testing.T) {
	r := cat()
	r.Worth = catWorth()
	r.Worth.Metric, r.Worth.ThreatPerEP = "tmi", 1.5
	r.Worth.Sets = nil
	r.Worth.Effects = map[int]emit.WorthValue{11815: {V: 0, SE: 0, Threat: &emit.WorthValue{V: 6.456, SE: 0.3}}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.effects[11815].v, 0, "TMI")
eq(R.effects[11815].threat.v, 6.46, "threat")
eq(R.effects[11815].threat.se, 0.3, "its standard error")
eq(R.worthPerThreatEP, 1.5, "per threat EP")
eq(next(R.setValues), nil, "no sets: an empty table")
`)
}

// The contract with Prepped: these are the fields its Sim.worth reads (test/sim_worth_test.lua). A field added or
// renamed here needs its reader there.
func TestTheRunsWorthFieldsAreTheOnesPreppedReads(t *testing.T) {
	plain, r := cat(), cat()
	r.Worth = catWorth()
	r.Worth.Metric, r.Worth.ThreatPerEP = "tmi", 1.5
	threat := &emit.WorthValue{V: 1, SE: 1}
	r.Worth.Sets = map[int]map[int]emit.WorthValue{1: {2: {V: 1, SE: 1, Threat: threat}}}
	r.Worth.Effects = map[int]emit.WorthValue{1: {V: 1, SE: 1, Threat: threat}}
	fields := `
local got = {}
for k in pairs(R) do if k:match("^worth") or k == "effects" or k == "setValues" then got[#got + 1] = k end end
table.sort(got)
eq(table.concat(got, " "), "%s", "fields")
`
	check(t, lua(t, r), "FERAL_CAT.preraid.single", fmt.Sprintf(fields, "effects setValues worthGear worthMetric worthPerEP worthPerThreatEP worthUpstream"))
	check(t, lua(t, plain), "FERAL_CAT.preraid.single", fmt.Sprintf(fields, ""))
}

func TestRefusesWorthsItCannotWrite(t *testing.T) {
	nan := math.NaN()
	for name, breakIt := range map[string]func(*emit.Worth){
		"metric":              func(w *emit.Worth) { w.Metric = "heal" },
		"no gear":             func(w *emit.Worth) { w.Gear = "" },
		"no tag":              func(w *emit.Worth) { w.Upstream = "" },
		"none":                func(w *emit.Worth) { w.Sets, w.Effects = nil, nil },
		"a NaN":               func(w *emit.Worth) { w.Effects[11815] = emit.WorthValue{V: nan} },
		"an infinite error":   func(w *emit.Worth) { w.Sets[142][3] = emit.WorthValue{SE: math.Inf(1)} },
		"a negative error":    func(w *emit.Worth) { w.Effects[11815] = emit.WorthValue{SE: -1} },
		"item 0":              func(w *emit.Worth) { w.Effects[0] = emit.WorthValue{} },
		"a 0-piece bonus":     func(w *emit.Worth) { w.Sets[142][0] = emit.WorthValue{} },
		"a set with no bonus": func(w *emit.Worth) { w.Sets[142] = nil },
		"threat for DPS":      func(w *emit.Worth) { w.Effects[11815] = emit.WorthValue{Threat: &emit.WorthValue{}} },
		"threat for HPS": func(w *emit.Worth) {
			w.Metric = "hps"
			w.Effects[1] = emit.WorthValue{V: 1, Threat: &emit.WorthValue{}}
		},
		"no threat for TMI": func(w *emit.Worth) { w.Metric = "tmi" },
		"per EP":            func(w *emit.Worth) { w.PerEP = nan },
	} {
		r := cat()
		r.Worth = catWorth()
		breakIt(r.Worth)
		if _, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: written", name)
		}
		if err := r.Worth.Check(); err == nil {
			t.Errorf("%s: passes Check", name)
		}
	}
}

// A healer's: in HPS, on the run's best set.
func TestAHealersWorths(t *testing.T) {
	r := cat()
	r.Worth = &emit.Worth{Metric: "hps", Gear: "the run's best set", Upstream: "v1.0.111", PerEP: 0.195,
		Effects: map[int]emit.WorthValue{249398: {V: 17.18, SE: 0.39}}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.worthMetric, "hps", "metric") eq(R.effects[249398].v, 17.18, "v") eq(R.effects[249398].se, 0.39, "se") eq(R.worthPerEP, 0.195, "HPS a point")
`)
}
