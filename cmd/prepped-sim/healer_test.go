//go:build with_db

package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core/proto"
)

// upstreamDir: the checkout at the pinned tag (CI's ../src/forever; PREPPED_UPSTREAM overrides it).
func upstreamDir() string {
	if u := os.Getenv("PREPPED_UPSTREAM"); u != "" {
		return u
	}
	return filepath.Join("..", "..", "..", "src", "forever")
}

// holyCands: a few Holy Priest candidates from Prepped's export: three rings (one behind the reputation filter) and
// three trinkets, so the pairs have a row each beyond the two the best set wears.
func holyCands() []search.Candidate {
	return []search.Candidate{
		{ID: 14140, Name: "Mooncloth Circlet", Slot: "head", WeightRank: 1},
		{ID: 18510, Name: "Hide of the Wild", Slot: "back", WeightRank: 1},
		{ID: 812, Name: "Glowing Brightwood Staff", Slot: "main hand", WeightRank: 1, TwoHand: true},
		{ID: 16058, Name: "Fordring's Seal", Slot: "finger", WeightRank: 1},
		{ID: 275983, Name: "Warden's Signet of Resolve", Slot: "finger", WeightRank: 2, Filters: []string{"reputation"}},
		{ID: 275979, Name: "Watcher's Signet of Resolve", Slot: "finger", WeightRank: 3, Filters: []string{"reputation"}},
		{ID: 272439, Name: "Serenity Field", Slot: "trinket", WeightRank: 1},
		{ID: 18469, Name: "Royal Seal of Eldre'Thalas", Slot: "trinket", WeightRank: 2},
		{ID: 272438, Name: "Weakness Analyzer", Slot: "trinket", WeightRank: 3},
	}
}

func holyInputs(t *testing.T, memo *heal.Memo) healerInputs {
	t.Helper()
	spec, err := heal.SpecFor("Priest HOLY")
	if err != nil {
		t.Fatal(err)
	}
	return healerInputs{Spec: spec, Cands: holyCands(), Upstream: upstreamDir(), UpstreamTag: "v1.0.30",
		Date: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), Seed: 7, Iterations: 60, K: 2, Rows: 15, Pct: 50, Memo: memo}
}

// Issues #4 and #5: a healer spec's run ranks against both demand profiles into one spec file (role, profile,
// metric "hps", demand, class), rings and trinkets with rows like every other slot; a later stage replays every
// sim from the earlier stage's memo and writes the same bytes.
func TestAHealerRunRanksBothProfilesIntoOneFile(t *testing.T) {
	first := heal.NewMemo()
	res, err := healerRuns(holyInputs(t, first))
	if err != nil {
		t.Fatal(err)
	}
	if res.Sims == 0 {
		t.Fatal("no sims")
	}
	if len(res.Runs) != 2 || res.Runs[0].Encounter != "tank" || res.Runs[1].Encounter != "group" {
		t.Fatalf("runs: %d, want tank then group", len(res.Runs))
	}
	for _, r := range res.Runs {
		if r.Spec != "HOLY" || r.Tier != "preraid" || r.Role != "healer" || r.Profile != r.Encounter || r.Class != "PRIEST" ||
			r.EncounterName != r.Profile+" healer" || !strings.Contains(r.Demand, map[string]string{heal.UBRS: "UBRS", heal.Raid: "raid"}[heal.Reference]+" boss kills") || !strings.Contains(r.Demand, " HPS") {
			t.Errorf("%s: provenance %+v", r.Encounter, r.Provenance)
		}
		for _, slot := range []string{"finger", "trinket", "head", "back", "main hand"} {
			if len(r.Outcome.Rows[slot]) == 0 {
				t.Errorf("%s: no %s rows", r.Encounter, slot)
			}
		}
		if n := len(r.Outcome.Rows["finger"]); n != 3 {
			t.Errorf("%s: %d ring rows, want 3", r.Encounter, n)
		}
		if n := len(r.Outcome.Rows["trinket"]); n != 3 {
			t.Errorf("%s: %d trinket rows, want 3", r.Encounter, n)
		}
		if r.Outcome.BestDPS <= 0 {
			t.Errorf("%s: best set %v HPS", r.Encounter, r.Outcome.BestDPS)
		}
	}
	file, err := emit.Lua(res.Runs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`metric = "hps"`, `class = "PRIEST"`, "group = {", "tank = {", "[11] = {", "[13] = {"} {
		if !bytes.Contains(file, []byte(want)) {
			t.Errorf("the file has no %q:\n%s", want, file)
		}
	}

	path := filepath.Join(t.TempDir(), "prepare.memo")
	if err := first.Save(path); err != nil {
		t.Fatal(err)
	}
	next := heal.NewMemo()
	if err := next.Load(path); err != nil {
		t.Fatal(err)
	}
	again, err := healerRuns(holyInputs(t, next))
	if err != nil {
		t.Fatal(err)
	}
	if again.Sims != 0 {
		t.Errorf("the next stage simmed %d sets, want 0 (all replayed)", again.Sims)
	}
	file2, err := emit.Lua(again.Runs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, file2) {
		t.Errorf("a replayed run wrote other bytes")
	}
}

// Quick mode only (spec §6): the healer racer has no early culling, so the exhaustive check is refused, as are
// shard jobs (a healer run never plans any), and a healer spec upstream can't sim.
func TestAHealerRunRefusesWhatItCannotDo(t *testing.T) {
	in := holyInputs(t, nil)
	in.Exhaustive = true
	if _, err := healerRuns(in); err == nil || !strings.Contains(err.Error(), "quick mode") {
		t.Errorf("exhaustive: %v", err)
	}
	druid, err := heal.SpecFor("Druid RESTORATION")
	if err != nil {
		t.Fatal(err)
	}
	in = holyInputs(t, nil)
	in.Spec = druid
	if _, err := healerRuns(in); err == nil || !strings.Contains(err.Error(), "can't sim") {
		t.Errorf("Druid RESTORATION: %v", err)
	}
}

// A Holy Paladin run (owner 2026-12-14) is filed under PALADIN_HOLY for the class PALADIN, so it never lands in the
// Priest's HOLY file.
func TestAHolyPaladinRunIsFiledUnderItsOwnKey(t *testing.T) {
	pal, err := heal.SpecFor("Paladin HOLY")
	if err != nil {
		t.Fatal(err)
	}
	in := holyInputs(t, nil)
	in.Spec = pal
	res, err := healerRuns(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Runs) != 2 {
		t.Fatalf("runs: %d, want 2", len(res.Runs))
	}
	for _, r := range res.Runs {
		if r.Spec != "PALADIN_HOLY" || r.Provenance.Class != "PALADIN" {
			t.Errorf("%s run: spec %q class %q, want PALADIN_HOLY and PALADIN", r.Encounter, r.Spec, r.Provenance.Class)
		}
	}
}

// shamanCands: a few Restoration Shaman candidates from Prepped's export, weights' order: enough slots for a set, and
// more than one item where the rows are checked.
func shamanCands() []search.Candidate {
	return []search.Candidate{
		{ID: 252561, Name: "Living Crown", Slot: "head", WeightRank: 1},
		{ID: 14140, Name: "Mooncloth Circlet", Slot: "head", WeightRank: 2},
		{ID: 18510, Name: "Hide of the Wild", Slot: "back", WeightRank: 1},
		{ID: 14139, Name: "Mooncloth Shoulders", Slot: "shoulder", WeightRank: 1},
		{ID: 18527, Name: "Harmonious Gauntlets", Slot: "hands", WeightRank: 1},
		{ID: 16058, Name: "Fordring's Seal", Slot: "finger", WeightRank: 1},
		{ID: 272439, Name: "Serenity Field", Slot: "trinket", WeightRank: 1},
		{ID: 812, Name: "Glowing Brightwood Staff", Slot: "main hand", WeightRank: 1, TwoHand: true},
		{ID: 272431, Name: "Tidal Totem", Slot: "ranged", WeightRank: 1},
	}
}

// A Restoration Shaman run (#37) is filed under SHAMAN_RESTORATION for the class SHAMAN, and ranks against the group
// demand only: on the tank demand's one target Chain Heal can't bounce.
func TestARestorationShamanRunIsGroupOnlyUnderItsOwnKey(t *testing.T) {
	sham, err := heal.SpecFor("Shaman RESTORATION")
	if err != nil {
		t.Fatal(err)
	}
	in := holyInputs(t, nil)
	in.Spec, in.Cands = sham, shamanCands()
	res, err := healerRuns(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Runs) != 1 || len(res.Verdicts) != 1 {
		t.Fatalf("runs: %d, want 1 (group)", len(res.Runs))
	}
	r := res.Runs[0]
	if r.Spec != "SHAMAN_RESTORATION" || r.Provenance.Class != "SHAMAN" || r.Encounter != "group" || r.Profile != "group" {
		t.Errorf("run: spec %q class %q encounter %q profile %q", r.Spec, r.Provenance.Class, r.Encounter, r.Profile)
	}
	if len(r.Outcome.Rows["head"]) != 2 || r.Outcome.BestDPS <= 0 {
		t.Errorf("head rows %v, best %v", r.Outcome.Rows["head"], r.Outcome.BestDPS)
	}
	file, err := emit.Lua(res.Runs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(file, []byte("SHAMAN_RESTORATION")) || !bytes.Contains(file, []byte("group = {")) || bytes.Contains(file, []byte("tank = {")) {
		t.Errorf("the file should set SHAMAN_RESTORATION with a group run alone:\n%s", file)
	}
}

// A run's weights come from its own rows; rows too few to fit cost it the weights and nothing else.
func TestAHealerRunsWeights(t *testing.T) {
	rows := map[string][]search.Row{}
	// Plain rings and cloth by ID, as if each point of healing power were worth 0.3 HPS and of Intellect 0.6.
	var odd []int
	for slot, ids := range map[string][]int{
		"head":  {14140, 13102, 260212, 254137, 22267, 18727, 279931, 10041, 254135, 13986, 10033, 13866, 10630, 10751, 14130},
		"legs":  {11841, 18386, 254125, 14137, 22752, 13170, 13206, 14144, 12965, 280066, 18346, 9484, 11123, 18745, 13865},
		"waist": {19047, 18405, 18327, 254077, 274605, 275827, 12466, 20097, 19094, 254073, 12083, 13403, 18475, 18740, 20098},
	} {
		for _, id := range ids {
			s, ok := heal.PlainStats(id)
			if !ok {
				odd = append(odd, id)
			}
			rows[slot] = append(rows[slot], search.Row{ID: id, Delta: 0.3*s[proto.Stat_StatHealingPower] + 0.6*s[proto.Stat_StatIntellect] - 20})
		}
	}
	if len(odd) > 0 {
		t.Fatalf("not plain items: %v", odd)
	}
	e := healerEP("Priest HOLY tank", rows, "v1.0.111")
	if e == nil || math.Abs(e.Values["StatIntellect"]-2) > 1e-6 || math.Abs(e.Fit.PerEP-0.3) > 1e-6 || e.Upstream != "v1.0.111" || e.Fit.Rows != 45 {
		t.Fatalf("%+v", e)
	}
	delete(rows, "head")
	if e := healerEP("Priest HOLY tank", rows, "v1.0.111"); e != nil {
		t.Errorf("30 rows gave weights: %+v", e)
	}
}
