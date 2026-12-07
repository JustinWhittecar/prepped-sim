package emit_test

import (
	"strings"
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// holy: a small Holy Priest healer run against one demand profile, values made up for the tests.
func holy(profile string) emit.Run {
	return emit.Run{
		Spec: "HOLY", Tier: "preraid", Encounter: profile,
		Provenance: emit.Provenance{
			Upstream: "v1.0.30", Date: time.Date(2026, 12, 7, 21, 30, 0, 0, time.UTC), Seed: 20261207,
			TierName: "Pre-raid", EncounterName: profile + " healer",
			Role: "healer", Profile: profile, Demand: "370 HPS, median of 46 UBRS boss kills", Class: "PRIEST",
		},
		Outcome: search.Outcome{
			BestDPS: 370.04,
			Best:    search.Set{"head": 101, "finger 1": 301, "finger 2": 302, "trinket 1": 401, "trinket 2": 402},
			Rows: map[string][]search.Row{
				"finger":  {{ID: 301, Tie: true}, {ID: 302, Tie: true}, {ID: 303, Delta: -4.04, PairedErr: 0.5}},
				"trinket": {{ID: 401, Tie: true}, {ID: 402, Tie: true}, {ID: 403, Delta: -6.1, PairedErr: 0.7}},
			},
		},
	}
}

// A healer spec's file holds both demand profiles, each its own encounter, with role, profile, metric, demand, the
// class (HOLY and RESTORATION are two classes' spec keys) and hps in place of dps; rings and trinkets have rows.
func TestAHealerFileHoldsBothProfiles(t *testing.T) {
	file := lua(t, holy("tank"), holy("group"))
	if strings.Contains(string(file), "dps =") {
		t.Errorf("a healer run writes dps:\n%s", file)
	}
	for _, p := range []string{"tank", "group"} {
		check(t, file, "HOLY.preraid."+p, `
eq(R.role, "healer", "role")
eq(R.profile, "`+p+`", "profile")
eq(R.metric, "hps", "metric")
eq(R.demand, "370 HPS, median of 46 UBRS boss kills", "demand")
eq(R.class, "PRIEST", "class")
eq(R.encounter, "`+p+` healer", "encounter")
eq(R.hps, 370, "hps")
eq(R.dps, nil, "dps")
eq(R.slots[11][3][1], 303, "ring row") eq(R.slots[11][3][2], -4, "ring row's HPS")
eq(R.slots[13][3][1], 403, "trinket row") eq(R.slots[13][3][2], -6.1, "trinket row's HPS")
`)
	}
}

// A DPS run names no class, as before.
func TestADPSRunNamesNoClass(t *testing.T) {
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `eq(R.class, nil, "class") eq(R.role, nil, "role")`)
}
