package engine_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// RaceTop (step 3's chunks) returns the top n rows alone, best first, and the same winner as racing every row.
func TestRaceTopReturnsTheTopRowsBestFirst(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	base := search.Set{"main hand": 18420}
	challengers := []search.Set{
		{"main hand": 18420, "finger 2": 13098},
		{"main hand": 18420, "head": 226792, "finger 2": 13098},
		{"main hand": 18420, "trinket 1": 11815},
		{"main hand": 18420, "head": 226792},
	}
	all := r.Race(base, challengers)
	best := 0
	for i := range all {
		if all[i].Delta > all[best].Delta {
			best = i
		}
	}

	got := r.RaceTop(base, challengers, 2)

	if len(got) != 2 {
		t.Fatalf("RaceTop(2) = %d rows, want 2", len(got))
	}
	if got[0].Delta < got[1].Delta {
		t.Fatalf("rows not best first: %+v", got)
	}
	if !same(got[0].Set, all[best].Set) {
		t.Fatalf("RaceTop's best %v, racing every row's best %v", got[0].Set, all[best].Set)
	}
}

func same(a, b search.Set) bool {
	if len(a) != len(b) {
		return false
	}
	for p, id := range a {
		if b[p] != id {
			return false
		}
	}
	return true
}

// A memo saved by one job answers the same requests in the next without racing, with the same results.
func TestMemoReplaysWithoutRacing(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	base := search.Set{"main hand": 18420}
	challengers := []search.Set{{"main hand": 18420, "finger 2": 13098}, {"main hand": 18420, "head": 226792}}
	first := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	want := first.Race(base, challengers)
	wantDPS := first.DPS(base, nil)
	path := filepath.Join(t.TempDir(), "m.memo")
	if err := first.Save(path); err != nil {
		t.Fatal(err)
	}

	next := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	if err := next.Load(path); err != nil {
		t.Fatal(err)
	}
	got := next.Race(base, challengers)
	gotDPS := next.DPS(base, nil)

	if n := next.Sims.Load(); n != 0 || next.Hits.Load() != 2 {
		t.Fatalf("replay raced %d times, %d hits; want 0 races, 2 hits", n, next.Hits.Load())
	}
	if gotDPS != wantDPS || len(got) != len(want) {
		t.Fatalf("replay DPS %v, %d rows; want %v, %d", gotDPS, len(got), wantDPS, len(want))
	}
	for i := range want {
		if got[i].Delta != want[i].Delta || got[i].PairedErr != want[i].PairedErr || !same(got[i].Set, want[i].Set) {
			t.Fatalf("row %d: replay %+v, raced %+v", i, got[i], want[i])
		}
	}
	// Another seed is another question: the memo must not answer it.
	other := engine.NewMemo(&engine.Racer{Player: player, Seed: 8, Precision: 1})
	if err := other.Load(path); err != nil {
		t.Fatal(err)
	}
	other.Race(base, challengers)
	if other.Hits.Load() != 0 {
		t.Fatal("a memo at seed 7 answered a race at seed 8")
	}
}

// Deferring (a sharded run's stage leaving a task to a shard job): the memo still answers what it holds, and a
// request it doesn't hold panics with search.Deferred instead of racing.
func TestADeferringMemoAnswersWhatItHoldsAndRacesNothing(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", filepath.Join("..", "..", "src", "forever"))
	if err != nil {
		t.Fatal(err)
	}
	base := search.Set{"main hand": 18420}
	held := []search.Set{{"main hand": 18420, "head": 226792}}
	m := engine.NewMemo(&engine.Racer{Player: player, Seed: 7, Precision: 1})
	want := m.Race(base, held)
	if m.SetDeferring(true) {
		t.Fatal("a new memo was already deferring")
	}
	if got := m.Race(base, held); got[0].Delta != want[0].Delta {
		t.Fatalf("deferring replay %+v, raced %+v", got, want)
	}
	sims := m.Sims.Load()
	func() {
		defer func() {
			if _, ok := recover().(search.Deferred); !ok {
				t.Fatal("a request the memo doesn't hold didn't panic with search.Deferred")
			}
		}()
		m.Race(base, []search.Set{{"main hand": 18420, "finger 2": 13098}})
	}()
	if m.Sims.Load() != sims {
		t.Fatal("a deferring memo raced")
	}
	if !m.SetDeferring(false) {
		t.Fatal("SetDeferring didn't report it was on")
	}
}

// Simmed: whether upstream models an enchant, read off its database and effect registry (spec §10), no hand list.
func TestSimmedIsWhatUpstreamCanModel(t *testing.T) {
	r := &engine.Racer{}
	for id, want := range map[int]bool{
		247:    true,  // Cloak - Minor Agility: stats
		1897:   true,  // Weapon - Superior Striking: weapon damage
		2543:   true,  // Arcanum of Rapidity: haste, a pseudo-stat only
		1900:   true,  // Weapon - Crusader: effect code
		912:    true,  // Weapon - Demonslaying: effect code since v1.0.35 (Smite Demon on demons at 1.2 PPM, upstream #1470)
		1899:   false, // Weapon - Unholy Weapon: in the database, no effect code, nothing to apply
		909:    false, // Gloves - Advanced Herbalism: a profession skill, nothing a sim applies
		999999: false, // not in the database at all
	} {
		if got := r.Simmed(id); got != want {
			t.Errorf("Simmed(%d) = %v, want %v", id, got, want)
		}
	}
}

// An item only in upstream's leftover_db.json races like any other (its loader merges that database into the
// engine's tables): Mark of Urs'endris 263435, a druid idol only there from v1.0.37 to v1.0.75, against no idol, a finite result.
// (Idol of Shifting Tides 263411, this test's item up to v1.0.36, ships in db.json since v1.0.37.)
func TestAnItemOnlyInLeftoverDBRaces(t *testing.T) {
	player, err := profile.SpecPlayer("Druid FERAL_CAT", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	got := r.Race(search.Set{"main hand": 18420}, []search.Set{{"main hand": 18420, "ranged": 263435}})
	if len(got) != 1 || math.IsInf(got[0].Delta, 0) || math.IsNaN(got[0].Delta) {
		t.Fatalf("racing 263435: %+v", got)
	}
	t.Logf("Mark of Urs'endris vs none: %+.3f ± %.3f DPS", got[0].Delta, got[0].PairedErr)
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

// Every mapped DPS spec's player builds and races in the engine: upstream panics building a player whose spec
// options are missing (a rogue with no class options), which no profile test sees.
func TestEveryMappedDPSSpecRaces(t *testing.T) {
	for _, key := range []string{
		"Druid BALANCE", "Druid FERAL_CAT", "Hunter BEAST_MASTERY", "Hunter MARKSMANSHIP", "Hunter SURVIVAL",
		"Hunter SURVIVAL_MELEE", "Mage ARCANE", "Mage FIRE", "Mage FROST", "Paladin RETRIBUTION", "Priest SHADOW",
		"Rogue ASSASSINATION", "Rogue COMBAT", "Rogue SUBTLETY", "Shaman ELEMENTAL", "Shaman ENHANCEMENT",
		"Warlock AFFLICTION", "Warlock DEMONOLOGY", "Warlock DESTRUCTION", "Warrior ARMS", "Warrior FURY",
	} {
		t.Run(key, func(t *testing.T) {
			player, err := profile.SpecPlayer(key, upstreamDir())
			if err != nil {
				t.Fatal(err)
			}
			r := &engine.Racer{Player: player, Seed: 7, Precision: 5}
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("racing panicked: %v", fmt.Sprint(p)[:min(300, len(fmt.Sprint(p)))])
				}
			}()
			got := r.Race(search.Set{"neck": 15411}, []search.Set{{"neck": 13089}})
			if len(got) != 1 || math.IsNaN(got[0].Delta) {
				t.Fatalf("race: %+v", got)
			}
		})
	}
}

// A dual-wielder's off hand takes the Enchant Weapon recipes (prepped#110 exports them under "off hand"), and
// upstream models them there: Crusader on a Fury Warrior's off-hand dagger, with the main hand's Crusader kept, is a
// measurable gain. A shield enchant fits no dagger.
func TestCrusaderOnTheOffHandIsAGain(t *testing.T) {
	player, err := profile.SpecPlayer("Warrior FURY", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	// 12590 Felstriker, 18392 Distracting Dagger: one-handed daggers.
	if !r.Fits(1900, 18392) || !r.Fits(1897, 18392) {
		t.Fatal("Crusader or Superior Striking doesn't fit an off-hand dagger")
	}
	if r.Fits(1886, 18392) {
		t.Fatal("a shield enchant fits a dagger")
	}
	set := search.Set{"main hand": 12590, "off hand": 18392}
	got := r.RaceEnchants(set, search.Enchants{"main hand": 1900}, []search.Enchants{{"main hand": 1900, "off hand": 1900}})
	if len(got) != 1 || !(got[0].Delta > max(search.TieSE*got[0].PairedErr, search.MinWin)) {
		t.Fatalf("Crusader on the off hand: %+v, want a gain outside the tie group", got)
	}
	t.Logf("Crusader on the off hand: %+.2f ± %.2f DPS", got[0].Delta, got[0].PairedErr)
}

// The best set holds a one-hander and a held item; a two-hander's own enchants are valued on the two-hander.
func TestATwoHandersEnchantsAreValuedWhenTheBestSetHoldsAOneHander(t *testing.T) {
	player, err := profile.SpecPlayer("Druid BALANCE", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Racer{Player: player, Seed: 7, Precision: 1}
	// 2243 Hand of Edward the Odd, 19315 Therazane's Touch, 20069 Ironbark Staff, 22336 Draconian Aegis; 7662 2H Weapon -
	// Spellblasting, 2504 Weapon - Spell Power, 7664 Shield - Critical Strike.
	for _, c := range []struct {
		item int
		off  bool
		want string
	}{{2243, false, search.OneHand}, {20069, false, search.TwoHand}, {19315, true, search.Held}, {22336, true, search.Shield},
		{18392, true, search.OffWeapon}, {99999999, false, ""}} {
		if got := engine.WeaponKind(c.item, c.off); got != c.want {
			t.Errorf("%d: %q, want %q", c.item, got, c.want)
		}
	}
	allowed := []search.Enchant{{ID: 7662, Slot: "main hand"}, {ID: 2504, Slot: "main hand"}}
	got := search.OtherWeaponEnchants(r, engine.WeaponKind, search.Set{"main hand": 2243, "off hand": 19315},
		search.Enchants{"main hand": 2504}, allowed, nil, []search.Set{{"main hand": 20069}})
	if len(got) != 1 || got[0].Kind != search.TwoHand || len(got[0].Values) != 2 || got[0].Values[0].ID != 7662 ||
		got[0].Values[0].Tie || !(got[0].Values[0].Gain > got[0].Values[1].Gain) {
		t.Fatalf("%+v: want Spellblasting ahead of Spell Power on the two-hander", got)
	}
}
