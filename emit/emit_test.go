package emit_test

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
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
		Outcome: search.Outcome{
			BestDPS: 612.345,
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

func TestRowsBySlotWithDeltaAndTie(t *testing.T) {
	r := cat()
	r.Outcome.Rows = map[string][]search.Row{
		"head": {
			{ID: 101, Delta: 0, Tie: true},
			{ID: 102, Delta: -0.04, PairedErr: 0.5, Tie: true},
			{ID: 103, Delta: -3.249, PairedErr: 0.5},
		},
		"finger":    {{ID: 301, Tie: true}, {ID: 303, Delta: -12.35, PairedErr: 0.4}},
		"main hand": {{ID: 501, Tie: true}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
local head = R.slots[1]
eq(#head, 3, "head rows")
eq(head[1][1], 101, "head 1 id") eq(head[1][2], 0, "head 1 delta") eq(head[1][3], true, "head 1 tie")
eq(head[2][1], 102, "head 2 id") eq(head[2][2], 0, "head 2 delta") eq(head[2][3], true, "head 2 tie")
eq(head[3][1], 103, "head 3 id") eq(head[3][2], -3.2, "head 3 delta") eq(head[3][3], nil, "head 3 tie")
eq(R.slots[11][2][1], 303, "ring 2 id") eq(R.slots[11][2][2], -12.4, "ring 2 delta")
eq(R.slots[12], nil, "no second ring list")
eq(R.slots[16][1][1], 501, "main hand")
`)
}

func TestAMainHandRowNamesItsOffHand(t *testing.T) {
	r := cat()
	r.Outcome.Rows = map[string][]search.Row{"main hand": {
		{ID: 501, Tie: true, OffHand: 551}, {ID: 502, Delta: -2, PairedErr: 0.3, OffHand: 552}, {ID: 503, Delta: -4, PairedErr: 0.3},
	}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
local mh = R.slots[16]
eq(mh[1][1], 501, "1 id") eq(mh[1][3], true, "1 tie") eq(mh[1][4], 551, "1 off hand")
eq(mh[2][1], 502, "2 id") eq(mh[2][2], -2, "2 delta") eq(mh[2][3], nil, "2 tie") eq(mh[2][4], 552, "2 off hand")
eq(mh[3][1], 503, "two-hander") eq(mh[3][4], nil, "two-hander off hand")
`)
}

func TestWritesEveryRowTheSearchRanked(t *testing.T) {
	// The search caps the rows (-rows: 15 by default, more for tanks and healers); emit writes them all.
	r := cat()
	for id := 1; id <= 20; id++ {
		r.Outcome.Rows = map[string][]search.Row{"neck": append(r.Outcome.Rows["neck"], search.Row{ID: 200 + id, Delta: -float64(id)})}
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.slots[2], 20, "neck rows")
eq(R.slots[2][20][1], 220, "last kept")
`)
}

func TestTheRaidCaseCarriesItsOwnRows(t *testing.T) {
	// #48: the raid case's rows, raced against its own best set, under the case; the run's slots stay the
	// reference's. Other cases have none.
	r := cat()
	r.Outcome.Rows = map[string][]search.Row{"head": {{ID: 101, Tie: true}}}
	r.Reference = [][]string{{"profession", "pvp"}}
	r.Cases = []emit.Case{
		{Filters: [][]string{{"profession", "pvp", "reputation"}}, Best: search.Set{"head": 102}},
		{Filters: [][]string{{"barrow", "hyjal", "onyxia", "profession", "pvp"}}, Best: search.Set{"head": 901, "trinket 1": 902},
			Rows: map[string][]search.Row{
				"head":      {{ID: 901, Tie: true}, {ID: 101, Delta: -12.34}},
				"trinket":   {{ID: 902, Tie: true}, {ID: 401, Delta: -3.21, Tie: true}},
				"main hand": {{ID: 501, Delta: -1, OffHand: 503}},
			}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.slots[1], 1, "reference head rows")
eq(R.cases[2].slots, nil, "a hiding case's rows")
local raid = R.cases[3]
eq(raid.filters[1], "barrow+hyjal+onyxia+profession+pvp", "raid key")
eq(raid.slots[1][1][1], 901, "raid head first") eq(raid.slots[1][1][2], 0, "its DPS") eq(raid.slots[1][1][3], true, "tie")
eq(raid.slots[1][2][1], 101, "raid head second") eq(raid.slots[1][2][2], -12.3, "its DPS") eq(raid.slots[1][2][3], nil, "no tie")
eq(raid.slots[13][2][1], 401, "trinket under 13") eq(raid.slots[13][2][3], true, "trinket tie")
eq(raid.slots[16][1][4], 503, "main hand off hand")
`)
}

func TestConsumableValuesAndEstimatedItems(t *testing.T) {
	r := cat()
	r.Consumables = []emit.Consumable{{ID: 13452, DPS: 24.06}, {ID: 9206, DPS: 9.95}}
	r.Estimated = []int{226822, 226772}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.consumables[13452], 24.1, "Elixir of the Mongoose")
eq(R.consumables[9206], 10, "Elixir of Giants")
eq(R.estimated[226772], true, "Feralheart Sash")
eq(R.estimated[226822], true, "another Feralheart piece")
eq(R.estimated[101], nil, "a ranked item")
`)
}

func TestFilterCases(t *testing.T) {
	r := cat()
	r.Reference = [][]string{{"pvp", "profession"}, {"pvp", "profession", "darkmoon"}}
	r.Cases = []emit.Case{
		{Filters: [][]string{{"reputation", "pvp", "profession"}}, Best: search.Set{"head": 102, "main hand": 501}},
		{Filters: [][]string{{"profession"}, {}}, Best: search.Set{"head": 101, "main hand": 502}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.cases, 3, "cases")
eq(#R.cases[1].filters, 2, "reference combinations")
eq(R.cases[1].filters[1], "darkmoon+profession+pvp", "reference 1")
eq(R.cases[1].filters[2], "profession+pvp", "reference 2")
eq(R.cases[1].best[1], 101, "reference head")
eq(R.cases[2].filters[1], "profession+pvp+reputation", "rep case")
eq(R.cases[2].best[1], 102, "rep case head") eq(R.cases[2].best[16], 501, "rep case main hand")
eq(R.cases[2].best[11], nil, "a case lists its whole best set")
eq(R.cases[3].filters[1], "", "no filters")
eq(R.cases[3].filters[2], "profession", "profession only")
eq(R.cases[3].best[16], 502, "pvp case main hand")
`)
}

func TestTheRaidCaseIsKeyedByTheReferencesFiltersPlusEveryRaid(t *testing.T) {
	// The raid case as main makes it: search.RaidCombinations over its pool (darkmoon hides only an item its best set
	// doesn't wear, so it holds with darkmoon ticked or not), appended after the other cases. Prepped finds a case by
	// the player's key; a key with only some raids ticked is no case (weights).
	pool := []search.Candidate{
		{ID: 901, Slot: "head", WeightRank: 1},
		{ID: 105, Slot: "hands", WeightRank: 1, Filters: []string{"darkmoon"}},
		{ID: 201, Slot: "hands", WeightRank: 2},
	}
	raidBest := search.Set{"head": 901, "hands": 201, "main hand": 501}
	r := cat()
	r.Reference = [][]string{{"pvp", "profession"}, {"pvp", "profession", "darkmoon"}}
	r.Cases = []emit.Case{
		{Filters: [][]string{{"reputation", "pvp", "profession"}}, Best: search.Set{"head": 102, "main hand": 501}},
		{Filters: search.RaidCombinations(pool, raidBest, search.Options{Exclude: map[string]bool{"pvp": true, "profession": true}}),
			Best: raidBest, Near: []search.Near{{Set: search.Set{"head": 902, "hands": 201, "main hand": 501}, Delta: -1.84}}},
	}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(#R.cases, 3, "cases")
eq(#R.cases[3].filters, 2, "raid combinations")
eq(R.cases[3].filters[1], "barrow+darkmoon+hyjal+onyxia+profession+pvp", "raid 1")
eq(R.cases[3].filters[2], "barrow+hyjal+onyxia+profession+pvp", "raid 2")
eq(R.cases[3].best[1], 901, "raid head") eq(R.cases[3].best[10], 201, "raid hands") eq(R.cases[3].best[16], 501, "raid main hand")
eq(R.cases[3].near[1].diff, -1.8, "raid near diff") eq(R.cases[3].near[1].swap[1], 902, "raid near head")
local function find(key)
  for i, c in ipairs(R.cases) do
    for _, f in ipairs(c.filters) do if f == key then return i end end
  end
end
eq(find("barrow+hyjal+onyxia+profession+pvp"), 3, "all raids")
eq(find("barrow+darkmoon+hyjal+onyxia+profession+pvp"), 3, "all raids, darkmoon")
eq(find("profession+pvp"), 1, "no raids: the reference")
eq(find("hyjal+profession+pvp"), nil, "one raid: no case")
eq(R.slots[1], nil, "the raid case adds no rows")
`)
}

func TestNestsRunsByTierAndEncounter(t *testing.T) {
	aoe := cat()
	aoe.Encounter, aoe.EncounterName = "aoe", "4 targets"
	check(t, lua(t, cat(), aoe), "FERAL_CAT.preraid", `
eq(R.single.encounter, "single target", "single")
eq(R.aoe.encounter, "4 targets", "aoe")
`)
}

// One file per spec (owner, 2026-12-07): a spec's run regenerates only data/sim/<SPEC>.lua, which adds its spec to
// ns.SimRankings beside the others' files, as the addon loads them (its index first, then each spec's file).
func TestEachSpecIsItsOwnFileThatAddsToTheOthers(t *testing.T) {
	if got := emit.Path("FERAL_CAT"); got != "data/sim/FERAL_CAT.lua" {
		t.Fatalf("Path = %q, want data/sim/FERAL_CAT.lua", got)
	}
	bear := cat()
	bear.Spec, bear.Outcome.BestDPS = "FERAL_BEAR", 300
	dir := t.TempDir()
	for name, b := range map[string][]byte{"cat.lua": lua(t, cat()), "bear.lua": lua(t, bear)} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(dir, "check.lua")
	src := `
local ns = { SimRankings = { OTHER = { kept = true } } }
assert(loadfile(arg[1]))("Prepped", ns)
assert(loadfile(arg[2]))("Prepped", ns)
assert(ns.SimRankings.OTHER.kept, "another spec's data is kept")
assert(ns.SimRankings.FERAL_CAT.preraid.single.dps == 612.3, "cat")
assert(ns.SimRankings.FERAL_BEAR.preraid.single.dps == 300, "bear")
local fresh = {}
assert(loadfile(arg[1]))("Prepped", fresh)
assert(fresh.SimRankings.FERAL_CAT, "loaded alone, it makes the table")
`
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("luajit", script, filepath.Join(dir, "cat.lua"), filepath.Join(dir, "bear.lua")).CombinedOutput(); err != nil {
		t.Fatalf("luajit: %v\n%s", err, out)
	}
	if b, err := emit.Lua([]emit.Run{cat(), bear}); err == nil {
		t.Fatalf("two specs in one file: no error; wrote\n%s", b)
	}
}

func TestSameResultsGiveIdenticalBytes(t *testing.T) {
	full := func() emit.Run {
		r := cat()
		r.Outcome.Rows = map[string][]search.Row{
			"head": {{ID: 101, Tie: true}, {ID: 102, Delta: -1.25}}, "neck": {{ID: 201, Tie: true}},
			"finger": {{ID: 301, Tie: true}}, "trinket": {{ID: 401, Tie: true}}, "main hand": {{ID: 501, Tie: true}},
		}
		r.Consumables = []emit.Consumable{{ID: 3, DPS: 1}, {ID: 1, DPS: 2}, {ID: 2, DPS: 3}}
		r.Estimated = []int{9, 7, 8}
		r.Reference = [][]string{{"pvp", "profession"}, {"darkmoon", "profession", "pvp"}}
		return r
	}
	aoe := full()
	aoe.Encounter = "aoe"
	first := string(lua(t, full(), aoe))
	for range 20 {
		if again := string(lua(t, aoe, full())); again != first {
			t.Fatalf("output changed between runs:\n%s\n---\n%s", first, again)
		}
	}
}

func TestRefusesWhatItCannotWrite(t *testing.T) {
	unknown := cat()
	unknown.Outcome.Best["shirt"] = 1
	unraced := cat()
	unraced.Outcome.Rows = map[string][]search.Row{"head": {{ID: 103, Delta: math.Inf(-1)}}}
	badKey := cat()
	badKey.Tier = "pre-raid"
	nearItself := cat()
	nearItself.Outcome.Near = []search.Near{{Set: nearItself.Outcome.Best, Delta: -1}}
	for name, runs := range map[string][]emit.Run{
		"unknown position": {unknown},
		"unraced row":      {unraced},
		"same run twice":   {cat(), cat()},
		"key not a name":   {badKey},
		"near is best":     {nearItself},
	} {
		if b, err := emit.Lua(runs); err == nil {
			t.Errorf("%s: no error; wrote\n%s", name, b)
		}
	}
}

func TestNearAlternativesListOnlyTheSlotsThatDiffer(t *testing.T) {
	r := cat()
	r.Outcome.Best["shoulder"], r.Outcome.Best["feet"], r.Outcome.Best["wrist"] = 271955, 12553, 270124
	r.Outcome.Near = []search.Near{{
		Set: search.Set{"head": 101, "finger 1": 301, "finger 2": 302, "trinket 1": 401, "trinket 2": 402,
			"main hand": 501, "ranged": 601, "shoulder": 226790, "feet": 226794, "wrist": 226788},
		Delta: -1.84, PairedErr: 0.3, SetID: 1667, Pieces: 4,
	}}
	r.Cases = []emit.Case{
		{Filters: [][]string{{"reputation"}}, Best: search.Set{"head": 102, "main hand": 501}},
		{Filters: [][]string{{"darkmoon"}}, Best: search.Set{"head": 102, "main hand": 501}, Near: []search.Near{
			{Set: search.Set{"head": 103, "main hand": 502, "off hand": 552}, Delta: 0.04},
			{Set: search.Set{"head": 104, "main hand": 503}, Delta: -2},
			{Set: search.Set{"head": 105, "main hand": 504}, Delta: 1.4, PairedErr: 0.6},
		}},
	}
	file := lua(t, r)
	check(t, file, "FERAL_CAT.preraid.single", `
local near = R.cases[1].near
eq(#near, 1, "reference near")
eq(near[1].diff, -1.8, "diff")
local n = 0 for _ in pairs(near[1].swap) do n = n + 1 end
eq(n, 3, "slots swapped")
eq(near[1].swap[3], 226790, "shoulder") eq(near[1].swap[8], 226794, "feet") eq(near[1].swap[9], 226788, "wrist")
eq(R.cases[2].near, nil, "no near: no key")
local c = R.cases[3].near
eq(#c, 3, "case near")
eq(c[3].diff, 0, "a positive tie is listed at 0: near never beats best") eq(c[3].swap[1], 105, "third head")
eq(c[1].diff, 0, "rounded, never -0") eq(c[1].swap[1], 103, "head") eq(c[1].swap[16], 502, "main hand")
eq(c[1].swap[17], 552, "off hand")
eq(c[2].diff, -2, "second") eq(c[2].swap[16], 503, "second main hand")
`)
	want := "{ filters = {...}, best = {...}, near = { { diff = -1.8, swap = { [3] = 226790, [8] = 226794, [9] = 226788 } }, }, },"
	for _, line := range strings.Split(string(file), "\n") {
		if strings.Contains(line, "226790") {
			got := regexp.MustCompile(`filters = \{[^}]*\}, best = \{[^}]*\}`).ReplaceAllString(strings.TrimSpace(line), "filters = {...}, best = {...}")
			if got != want {
				t.Fatalf("reference case line:\n got %s\nwant %s", got, want)
			}
			return
		}
	}
	t.Fatalf("no line with the near swap:\n%s", file)
}

// A run names the faction its candidates were exported for (spec §4: the reference profile's, Alliance): Prepped tells a
// player of the other side that side's items fall back to weights. Empty: not written (runs from before).
func TestARunNamesItsFaction(t *testing.T) {
	r := cat()
	r.Faction = "Alliance"
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `eq(R.faction, "Alliance", "faction")`)
	if b := lua(t, cat()); strings.Contains(string(b), "faction = ") {
		t.Errorf("a run without a faction writes one")
	}
}

// prepped-sim#26: each run names the prepped-sim commit that made it, so a file from an older pipeline can be told
// from a current one. A run without one (a local build with no commit) writes none.
func TestTheRunNamesThePipelineCommit(t *testing.T) {
	r := cat()
	r.Pipeline = "9ab4cb5f0e1d2c3b4a5968778695a4b3c2d1e0f9"
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
eq(R.pipeline, "9ab4cb5f0e1d2c3b4a5968778695a4b3c2d1e0f9", "pipeline")
eq(R.upstream, "v1.0.25", "upstream")
`)
	check(t, lua(t, cat()), "FERAL_CAT.preraid.single", `eq(R.pipeline, nil, "no pipeline")`)
}

// prepped-sim#48: a capped spec's run carries its hit cap; Prepped reads it back as written. A run without one (an
// uncapped spec, or a run from before) writes none, so older readers see the same file.
func TestTheRunCarriesItsHitCap(t *testing.T) {
	r := cat()
	r.Hit = &emit.HitCap{Pool: "melee", Base: 2, HitBreaks: emit.HitBreaks{Caps: []float64{8, 27}, Past: []float64{0.33727810650887574}},
		TwoHand: &emit.HitBreaks{Caps: []float64{8}}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `
local h = R.hit
eq(h.pool, "melee", "pool") eq(h.base, 2, "base")
eq(#h.caps, 2, "caps") eq(h.caps[1], 8, "first cap") eq(h.caps[2], 27, "last cap")
eq(#h.past, 1, "past shares") eq(h.past[1], 0.3373, "past share at 1e-4")
eq(#h.twoHand.caps, 1, "two-hand caps") eq(h.twoHand.caps[1], 8, "two-hand cap") eq(#h.twoHand.past, 0, "two-hand past")
eq(R.dps, 612.3, "the rest of the run")
`)
	r.Hit = &emit.HitCap{Pool: "spell", Base: 6, HitBreaks: emit.HitBreaks{Caps: []float64{17}}}
	check(t, lua(t, r), "FERAL_CAT.preraid.single", `eq(R.hit.pool, "spell", "pool") eq(R.hit.caps[1], 17, "cap") eq(R.hit.twoHand, nil, "no two-hand breaks")`)
	if b := lua(t, cat()); strings.Contains(string(b), "hit = ") {
		t.Errorf("a run without a hit cap writes one")
	}
}

func TestRefusesAMalformedHitCap(t *testing.T) {
	for name, h := range map[string]emit.HitCap{
		"pool":          {Pool: "melee hit", HitBreaks: emit.HitBreaks{Caps: []float64{8}}},
		"no caps":       {Pool: "melee"},
		"past count":    {Pool: "melee", HitBreaks: emit.HitBreaks{Caps: []float64{8, 27}}},
		"descending":    {Pool: "melee", HitBreaks: emit.HitBreaks{Caps: []float64{27, 8}, Past: []float64{0.5}}},
		"negative base": {Pool: "melee", Base: -1, HitBreaks: emit.HitBreaks{Caps: []float64{8}}},
		"NaN past":      {Pool: "melee", HitBreaks: emit.HitBreaks{Caps: []float64{8, 27}, Past: []float64{math.NaN()}}},
	} {
		r := cat()
		h := h
		r.Hit = &h
		if _, err := emit.Lua([]emit.Run{r}); err == nil {
			t.Errorf("%s: wrote %+v", name, h)
		}
	}
}
