package crosscheck_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
)

// Cape of the Black Baron as wowsims/forever v1.0.25 assets/database/db.json has it:
// Agility 15, Attack Power 20, Ranged Attack Power 20, Armor 45.
const capeDB = `{"items":[{"id":13340,"name":"Cape of the Black Baron","type":4,
 "scalingOptions":{"0":{"randPropPoints":20,"stats":{"1":15,"14":20,"15":20,"27":45},"ilvl":63}}}]}`

func load(t *testing.T, db string) crosscheck.Upstream {
	t.Helper()
	up, err := crosscheck.LoadUpstream(strings.NewReader(db))
	if err != nil {
		t.Fatalf("LoadUpstream: %v", err)
	}
	return up
}

func TestStatMismatchFailsTheRun(t *testing.T) {
	cape := crosscheck.Candidate{ID: 13340, Name: "Cape of the Black Baron", Slot: "back", WeightRank: 1,
		Stats: map[string]float64{"StatAgility": 14, "StatAttackPower": 20, "StatRangedAttackPower": 20, "StatArmor": 45}}

	rep := crosscheck.Run([]crosscheck.Candidate{cape}, load(t, capeDB), 5)

	if rep.OK() {
		t.Fatal("a stat mismatch must fail the run")
	}
	want := crosscheck.Mismatch{ItemID: 13340, Stat: "StatAgility", Prepped: 14, Upstream: 15}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0] != want {
		t.Fatalf("mismatches = %+v, want [%+v]", rep.Mismatches, want)
	}
}

func TestStatOnlyUpstreamHasIsAMismatch(t *testing.T) {
	// The export forgot that upstream stores "+20 Attack Power" as ranged attack power too.
	cape := crosscheck.Candidate{ID: 13340, Name: "Cape of the Black Baron", Slot: "back", WeightRank: 1,
		Stats: map[string]float64{"StatAgility": 15, "StatAttackPower": 20, "StatArmor": 45}}

	rep := crosscheck.Run([]crosscheck.Candidate{cape}, load(t, capeDB), 5)

	want := crosscheck.Mismatch{ItemID: 13340, Stat: "StatRangedAttackPower", Prepped: 0, Upstream: 20}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0] != want {
		t.Fatalf("mismatches = %+v, want [%+v]", rep.Mismatches, want)
	}
}

func TestStatNameUpstreamDoesNotKnowIsReportedByName(t *testing.T) {
	cape := crosscheck.Candidate{ID: 13340, Name: "Cape of the Black Baron", Slot: "back", WeightRank: 1,
		Stats: map[string]float64{"StatAgilty": 15, "StatAttackPower": 20, "StatRangedAttackPower": 20, "StatArmor": 45}}

	rep := crosscheck.Run([]crosscheck.Candidate{cape}, load(t, capeDB), 5)

	want := []crosscheck.Mismatch{
		{ItemID: 13340, Stat: "StatAgility", Prepped: 0, Upstream: 15},
		{ItemID: 13340, Stat: "StatAgilty", Prepped: 15, Upstream: 0},
	}
	if len(rep.Mismatches) != 2 || rep.Mismatches[0] != want[0] || rep.Mismatches[1] != want[1] {
		t.Fatalf("mismatches = %+v, want %+v", rep.Mismatches, want)
	}
}

// 226815 is a Forever Feralheart piece; wowsims/forever v1.0.25's db.json doesn't have it.
var feralheart = func(rank int) crosscheck.Candidate {
	return crosscheck.Candidate{ID: 226815, Name: "Feralheart", Slot: "head", WeightRank: rank,
		Stats: map[string]float64{"StatAgility": 16, "StatArmor": 120}}
}

func TestMissingItemOutsideTopKIsEstimatedAndPasses(t *testing.T) {
	rep := crosscheck.Run([]crosscheck.Candidate{feralheart(6)}, load(t, capeDB), 5)

	if !rep.OK() {
		t.Fatalf("a missing item outside the top 5 must not fail the run: %+v", rep)
	}
	if len(rep.Estimated) != 1 || rep.Estimated[0] != 226815 {
		t.Fatalf("estimated = %v, want [226815]", rep.Estimated)
	}
}

func TestMissingItemInTopKFailsTheRun(t *testing.T) {
	rep := crosscheck.Run([]crosscheck.Candidate{feralheart(5)}, load(t, capeDB), 5)

	if rep.OK() {
		t.Fatal("a missing item ranked 5th with K=5 must fail the run")
	}
	if len(rep.Missing) != 1 || rep.Missing[0] != 226815 || len(rep.Estimated) != 0 {
		t.Fatalf("missing = %v, estimated = %v; want missing [226815], none estimated", rep.Missing, rep.Estimated)
	}
}

// Real v1.0.25 records whose extra upstream stats Prepped can't express (spec §3: compare only the stats both
// sides have words for; upstream stays authoritative for the rest, which is what gets simmed).
const sharedDB = `{"items":[
 {"id":872,"name":"Rockslicer","scalingOptions":{"0":{"stats":{"0":7,"35":7}}}},
 {"id":868,"name":"Ardent Custodian","scalingOptions":{"0":{"stats":{"22":5,"28":100}}}},
 {"id":862,"name":"Runed Ring","scalingOptions":{"0":{"stats":{"4":7,"5":7}}}}]}`

func TestStatsPreppedCannotExpressAreNotCompared(t *testing.T) {
	rockslicer := crosscheck.Candidate{ID: 872, Name: "Rockslicer", Slot: "main hand", WeightRank: 1,
		Stats: map[string]float64{"StatStrength": 7}}

	rep := crosscheck.Run([]crosscheck.Candidate{rockslicer}, load(t, sharedDB), 5)

	if !rep.OK() {
		t.Fatalf("upstream's Nature Resistance must not fail the run: %+v", rep.Mismatches)
	}
}

func TestArmorComparesAsTheTotalOfArmorAndBonusArmor(t *testing.T) {
	custodian := crosscheck.Candidate{ID: 868, Name: "Ardent Custodian", Slot: "main hand", WeightRank: 1,
		Stats: map[string]float64{"StatDefenseRating": 5, "StatArmor": 100}}
	short := custodian
	short.Stats = map[string]float64{"StatDefenseRating": 5, "StatArmor": 90}

	if rep := crosscheck.Run([]crosscheck.Candidate{custodian}, load(t, sharedDB), 5); !rep.OK() {
		t.Fatalf("100 armor = upstream's 0 armor + 100 bonus armor: %+v", rep.Mismatches)
	}
	rep := crosscheck.Run([]crosscheck.Candidate{short}, load(t, sharedDB), 5)
	want := crosscheck.Mismatch{ItemID: 868, Stat: "StatArmor", Prepped: 90, Upstream: 100}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0] != want {
		t.Fatalf("mismatches = %+v, want [%+v]", rep.Mismatches, want)
	}
}

func TestHealingPowerIsNotCompared(t *testing.T) {
	// Prepped's one spell power number can't say whether the item heals too; upstream has 7 of each.
	ring := crosscheck.Candidate{ID: 862, Name: "Runed Ring", Slot: "finger", WeightRank: 1,
		Stats: map[string]float64{"StatSpellDamage": 7}}

	if rep := crosscheck.Run([]crosscheck.Candidate{ring}, load(t, sharedDB), 5); !rep.OK() {
		t.Fatalf("upstream's healing power must not fail the run: %+v", rep.Mismatches)
	}
}

func TestNatureSpellDamageIsNotCompared(t *testing.T) {
	// Prepped (SimGear) has no nature spell damage stat; v1.0.25 has 18289 as Stamina 7, Intellect 6, Nature 21.
	db := `{"items":[{"id":18289,"name":"Barbed Thorn Necklace","scalingOptions":{"0":{"stats":{"2":7,"3":6,"10":21}}}}]}`
	necklace := crosscheck.Candidate{ID: 18289, Name: "Barbed Thorn Necklace", Slot: "neck", WeightRank: 89,
		Stats: map[string]float64{"StatStamina": 7, "StatIntellect": 6}}

	if rep := crosscheck.Run([]crosscheck.Candidate{necklace}, load(t, db), 5); !rep.OK() {
		t.Fatalf("upstream's nature damage must not fail the run: %+v", rep.Mismatches)
	}
}

func TestSetNamesByID(t *testing.T) {
	db := `{"items": [
		{"id": 226792, "name": "Feralheart Cap", "setName": "Feralheart Raiment", "setId": 1667},
		{"id": 226790, "name": "Feralheart Epaulets", "setName": "Feralheart Raiment", "setId": 1667},
		{"id": 13340, "name": "Cape of the Black Baron"}
	]}`
	names, err := crosscheck.LoadSetNames(strings.NewReader(db))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[1667] != "Feralheart Raiment" {
		t.Fatalf("set names = %v, want 1667 Feralheart Raiment alone", names)
	}
}

// Upstream keeps a second item database, leftover_db.json, of items its "simmable" filters leave out of db.json; its
// loader (assets/database/loader.go) merges it in, so the engine races them. An item only there is upstream's, not
// missing: Idol of Shifting Tides 263411, as v1.0.30 has it.
func TestAnItemOnlyInLeftoverDBIsUpstreams(t *testing.T) {
	dir := t.TempDir()
	idol := `{"items":[{"id":263411,"name":"Idol of Shifting Tides","type":14,"rangedWeaponType":6,"setId":0,
 "scalingOptions":{"0":{"randPropPoints":2,"ilvl":16}}}]}`
	for name, db := range map[string]string{"db.json": capeDB, "leftover_db.json": idol} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(db), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	up, names, err := crosscheck.LoadUpstreamDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := up[263411]; !ok {
		t.Fatal("263411, only in leftover_db.json, counts as missing upstream")
	}
	if _, ok := up[13340]; !ok {
		t.Fatal("db.json's own item is gone")
	}
	if names == nil {
		t.Fatal("no set names map")
	}
	// No leftover_db.json (an older tag): db.json alone.
	if err := os.Remove(filepath.Join(dir, "leftover_db.json")); err != nil {
		t.Fatal(err)
	}
	if up, _, err = crosscheck.LoadUpstreamDir(dir); err != nil || len(up) != 1 {
		t.Fatalf("db.json alone: %d items, %v", len(up), err)
	}
}

// The pinned checkout's own files: the idol is in leftover_db.json only, and LoadUpstreamDir has it.
func TestPinnedUpstreamHasTheIdolOfShiftingTides(t *testing.T) {
	up, _, err := crosscheck.LoadUpstreamDir(filepath.Join(upstreamDir(), "assets", "database"))
	if err != nil {
		t.Fatalf("the pinned upstream checkout: %v", err)
	}
	if _, ok := up[263411]; !ok {
		t.Fatal("263411 missing from the pinned upstream's databases")
	}
}

// upstreamDir: the upstream checkout the tests read upstream's files from: $PREPPED_SIM_UPSTREAM, or ../src/forever
// beside the repo, where CI checks out the pinned tag (go.mod's replace). Set it when the build's upstream (go.work's
// replace) is another checkout, so the files match the engine.
func upstreamDir() string {
	if d := os.Getenv("PREPPED_SIM_UPSTREAM"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "src", "forever")
}
