//go:build with_db

package heal_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// upstream: the checkout at the pinned tag (CI's ../src/forever; PREPPED_UPSTREAM overrides it for a local run).
func upstream() string {
	if u := os.Getenv("PREPPED_UPSTREAM"); u != "" {
		return u
	}
	return filepath.Join("..", "..", "src", "forever")
}

func priestRacer(t *testing.T, key, profile string, obj heal.Objective) (*heal.Racer, search.Set) {
	t.Helper()
	return healerRacer(t, key, profile, obj, "ui/specs/priest/healer/gear_sets/preraid.gear.json")
}

// healerRacer: the spec's racer on a Drakkisath demand profile, and upstream's gear file (under the checkout) as the set.
func healerRacer(t *testing.T, key, profile string, obj heal.Objective, gear string) (*heal.Racer, search.Set) {
	t.Helper()
	set, err := heal.GearSet(filepath.Join(upstream(), gear))
	if err != nil {
		t.Fatal(err)
	}
	return specRacer(t, key, profile, obj), set
}

// specRacer: the spec's racer on a Drakkisath demand profile.
func specRacer(t *testing.T, key, profile string, obj heal.Objective) *heal.Racer {
	t.Helper()
	spec, err := heal.SpecFor(key)
	if err != nil {
		t.Fatal(err)
	}
	player, err := spec.Player(upstream())
	if err != nil {
		t.Fatal(err)
	}
	d, err := heal.DemandFor(heal.UBRS, "General Drakkisath", profile, 50)
	if err != nil {
		t.Fatal(err)
	}
	return &heal.Racer{Player: player, Demand: d, Objective: obj, Seed: 7, Iterations: 200}
}

// A priest set heals, spends mana, and its own race against itself is a tie at 0 ± 0.
func TestPriestHeals(t *testing.T) {
	for _, key := range []string{"Priest HOLY", "Priest DISCIPLINE"} {
		for _, profile := range []string{"tank", "group"} {
			r, set := priestRacer(t, key, profile, heal.Effective)
			out, v := r.Verdict(set, nil)
			if out.RawHPS <= 0 || out.ManaSpent <= 0 || out.ManaAvailable <= out.ManaSpent/10 || v.HPM <= 0 {
				t.Errorf("%s %s: out %+v verdict %+v", key, profile, out, v)
			}
			res := r.Race(set, []search.Set{set})
			if res[0].Delta != 0 || res[0].PairedErr != 0 {
				t.Errorf("%s %s: a set against itself = %+v", key, profile, res[0])
			}
		}
	}
}

// Without its main hand and trinkets the set heals less: under Headroom it loses outside the tie group. The same
// race twice gives the same answer (fixed seed).
func TestPriestRaceIsPairedAndRepeatable(t *testing.T) {
	r, set := priestRacer(t, "Priest HOLY", "group", heal.Headroom)
	worse := search.Set{}
	for k, v := range set {
		if k != "main hand" && k != "trinket 1" && k != "trinket 2" {
			worse[k] = v
		}
	}
	a := r.Race(set, []search.Set{worse})[0]
	if a.Delta >= -3*a.PairedErr || a.Delta >= -0.05 {
		t.Errorf("a set without its main hand and trinkets: %+v, want a clear loss", a)
	}
	r2, _ := priestRacer(t, "Priest HOLY", "group", heal.Headroom)
	if b := r2.Race(set, []search.Set{worse})[0]; b.Delta != a.Delta || b.PairedErr != a.PairedErr {
		t.Errorf("repeat = %+v, first %+v", b, a)
	}
}

// Holy Paladin heals with upstream's raid-healing rotation (wowsims/forever 7720fb1, owner 2026-12-14), on upstream's
// Holy gear set, and is filed under its own key: HOLY is the Priest's.
func TestPaladinHeals(t *testing.T) {
	s, err := heal.SpecFor("Paladin HOLY")
	if err != nil {
		t.Fatal(err)
	}
	if s.Key() != "PALADIN_HOLY" {
		t.Errorf("key = %q, want PALADIN_HOLY", s.Key())
	}
	for _, profile := range []string{"tank", "group"} {
		r, set := healerRacer(t, "Paladin HOLY", profile, heal.Effective, "ui/specs/paladin/holy/gear_sets/default.gear.json")
		out, v := r.Verdict(set, nil)
		if out.RawHPS <= 0 || out.ManaSpent <= 0 || v.HPM <= 0 {
			t.Errorf("Paladin HOLY %s: out %+v verdict %+v", profile, out, v)
		}
	}
}

// shamanSet: a pre-raid Restoration Shaman set, the top picks by weights in Prepped's export (upstream has no gear set for
// the spec).
var shamanSet = search.Set{"head": 252561, "neck": 18723, "shoulder": 14139, "back": 18510, "chest": 10020, "wrist": 13969,
	"hands": 18527, "waist": 14553, "legs": 12945, "feet": 275609, "finger 1": 16058, "trinket 1": 272439,
	"trinket 2": 272438, "main hand": 812, "ranged": 272431}

// Restoration Shaman heals with upstream's default rotation (Chain Heal, #37), is filed under its own key (RESTORATION is
// the Druid's too), and ranks against the group demand only: Chain Heal can't bounce on the tank demand's one target.
func TestRestorationShamanHeals(t *testing.T) {
	s, err := heal.SpecFor("Shaman RESTORATION")
	if err != nil {
		t.Fatal(err)
	}
	if s.Key() != "SHAMAN_RESTORATION" {
		t.Errorf("key = %q, want SHAMAN_RESTORATION", s.Key())
	}
	if !slices.Equal(s.DemandProfiles(), []string{"group"}) {
		t.Errorf("profiles = %v, want group only", s.DemandProfiles())
	}
	r, set := specRacer(t, "Shaman RESTORATION", "group", heal.Effective), shamanSet
	out, v := r.Verdict(set, nil)
	if out.RawHPS <= 0 || out.ManaSpent <= 0 || v.HPM <= 0 {
		t.Fatalf("out %+v verdict %+v", out, v)
	}
	// Chain Heal bounces: it heals three of the group's dummies a cast, and the tank demand's one target only once.
	one := specRacer(t, "Shaman RESTORATION", "tank", heal.Effective)
	if alone := one.Run(set, nil); out.RawHPS < 1.3*alone.RawHPS {
		t.Errorf("group %.0f raw HPS, one target %.0f: Chain Heal isn't bouncing", out.RawHPS, alone.RawHPS)
	}
}

// A healer spec ranks against both demand profiles unless its row names its own.
func TestDemandProfiles(t *testing.T) {
	for _, key := range []string{"Priest HOLY", "Priest DISCIPLINE", "Paladin HOLY"} {
		s, err := heal.SpecFor(key)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(s.DemandProfiles(), []string{"tank", "group"}) {
			t.Errorf("%s: profiles %v, want tank and group", key, s.DemandProfiles())
		}
	}
}

// The Priest's keys stay the spec's last word.
func TestPriestKeys(t *testing.T) {
	for key, want := range map[string]string{"Priest HOLY": "HOLY", "Priest DISCIPLINE": "DISCIPLINE"} {
		s, err := heal.SpecFor(key)
		if err != nil {
			t.Fatal(err)
		}
		if s.Key() != want {
			t.Errorf("%s: key %q, want %q", key, s.Key(), want)
		}
	}
}

// Druid healers have no healing sim upstream: no player, and a reason.
func TestUnsupportedHealers(t *testing.T) {
	for _, key := range []string{"Druid RESTORATION"} {
		s, err := heal.SpecFor(key)
		if err != nil {
			t.Fatal(err)
		}
		if s.Simmed() || s.Reason == "" {
			t.Errorf("%s: %+v", key, s)
		}
		if _, err := s.Player(upstream()); err == nil {
			t.Errorf("%s gave a player", key)
		}
	}
}

// Cap, then headroom: on Drakkisath's tank demand both sets cover it, so headroom tells a set from the same set
// without its trinkets, where the capped rule alone would tie them.
func TestCapThenHeadroomSeparatesCoveringSets(t *testing.T) {
	r, set := priestRacer(t, "Priest HOLY", "tank", heal.CapThenHeadroom)
	worse := search.Set{}
	for k, v := range set {
		if k != "trinket 1" && k != "trinket 2" {
			worse[k] = v
		}
	}
	if !heal.Covers(r.Run(set, nil), r.Demand) || !heal.Covers(r.Run(worse, nil), r.Demand) {
		t.Fatal("the test needs both sets to cover the demand")
	}
	a := r.Race(set, []search.Set{worse})[0]
	if a.Delta >= -3*a.PairedErr || a.Delta >= -0.05 {
		t.Errorf("without trinkets: %+v, want a clear loss", a)
	}
	capped, _ := priestRacer(t, "Priest HOLY", "tank", heal.Effective)
	if c := capped.Race(set, []search.Set{worse})[0]; c.Delta != 0 {
		t.Errorf("capped alone: %+v, want a tie at 0", c)
	}
}
