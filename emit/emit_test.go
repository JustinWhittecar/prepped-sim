package emit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// check loads the generated file in luajit the way the addon's loader does (addon name and namespace as the
// chunk's arguments), binds R to the run at spec, tier and encounter, and runs the Lua assertions in body.
func check(t *testing.T, file []byte, path, body string) {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "SimRankings.lua")
	if err := os.WriteFile(data, file, 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
local ns = {}
assert(loadfile(arg[1]))("Prepped", ns)
local function eq(got, want, what)
  if got ~= want then error(string.format("%s = %s, want %s", what or "?", tostring(got), tostring(want)), 2) end
end
local R = ns.SimRankings.` + path + `
` + body
	sf := filepath.Join(dir, "check.lua")
	if err := os.WriteFile(sf, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("luajit", sf, data).CombinedOutput(); err != nil {
		t.Fatalf("luajit: %v\n%s\n--- generated:\n%s", err, out, file)
	}
}

// cat: a small feral cat run, values made up for the tests.
func cat() emit.Run {
	return emit.Run{
		Spec: "FERAL_CAT", Tier: "preraid", Encounter: "single",
		Provenance: emit.Provenance{
			Upstream: "v1.0.25", Date: time.Date(2026, 12, 6, 21, 30, 0, 0, time.UTC), Seed: 20261204,
			TierName: "Pre-raid", EncounterName: "single target",
		},
		DPS: 612.345,
		Outcome: search.Outcome{
			Best: search.Set{"head": 101, "finger 1": 301, "finger 2": 302, "trinket 1": 401, "trinket 2": 402,
				"main hand": 501, "ranged": 601},
		},
	}
}

func lua(t *testing.T, runs ...emit.Run) []byte {
	t.Helper()
	b, err := emit.Lua(runs)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProvenanceAndBestSetByInventorySlot(t *testing.T) {
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `
eq(R.upstream, "v1.0.25", "upstream")
eq(R.run, "2026-12-06", "run")
eq(R.seed, 20261204, "seed")
eq(R.tier, "Pre-raid", "tier")
eq(R.encounter, "single target", "encounter")
eq(R.dps, 612.3, "dps")
local best = R.cases[1].best
eq(best[1], 101, "head") eq(best[11], 301, "ring 1") eq(best[12], 302, "ring 2")
eq(best[13], 401, "trinket 1") eq(best[14], 402, "trinket 2") eq(best[16], 501, "main hand")
eq(best[18], 601, "ranged") eq(best[17], nil, "off hand")
`)
}
