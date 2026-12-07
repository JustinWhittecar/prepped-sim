package emit_test

import (
	"strings"
	"testing"
)

// A healer run (milestone 5) says its role, its healing-demand profile and its metric, and gives the best set's
// effective HPS as hps, not dps. Its encounter key is the profile, so a spec holds both profiles side by side.
func TestHealerRunNamesRoleAndProfile(t *testing.T) {
	r := cat()
	r.Spec, r.Encounter = "HOLY", "tank"
	r.Role, r.Profile, r.Demand = "healer", "tank", "UBRS kills, p50: 370.4 HPS over 52.7 s"
	file := lua(t, r)
	check(t, file, "HOLY.preraid.tank", `
eq(R.role, "healer", "role")
eq(R.profile, "tank", "profile")
eq(R.metric, "hps", "metric")
eq(R.demand, "UBRS kills, p50: 370.4 HPS over 52.7 s", "demand")
eq(R.hps, 612.3, "hps")
eq(R.dps, nil, "dps")
`)
}

// A DPS run is written as before: no role, profile or metric (a missing role is DPS).
func TestDPSRunHasNoRole(t *testing.T) {
	file := lua(t, cat())
	for _, l := range strings.Split(string(file), "\n") {
		if !strings.HasPrefix(l, "--") && (strings.Contains(l, "role =") || strings.Contains(l, "hps =")) {
			t.Errorf("a DPS run names a role or hps: %s", l)
		}
	}
	check(t, file, "FERAL_CAT.preraid.single", `eq(R.dps, 612.3, "dps")`)
}
