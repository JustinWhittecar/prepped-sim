package combatlog_test

import (
	"strings"
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/combatlog"
)

// A made-up fight in Forever's advanced log format (COMBAT_LOG_VERSION 22): the player (cat), a group buff cast
// before the pull and recast in the fight, one cat swing that crit, a 5-point Rip and one of its ticks.
var fight = strings.Join([]string{
	`12/4/2026 23:20:00.000-8  SPELL_AURA_APPLIED,Player-1-0000000B,"Pal-Realm",0x512,0x80000000,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,20217,"Blessing of Kings",0x2,BUFF`,
	`12/4/2026 23:29:07.430-8  ENCOUNTER_START,3063,"Boss",1,5,229`,
	`12/4/2026 23:29:07.430-8  COMBATANT_INFO,Player-1-0000000A,1,278,291,367,166,133,12,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1200,1484,` +
		`[(113563,141188,1),(104922,129582,5)],(0,0,0,0),[` + strings.Repeat(`(1,60,(),(),()),`, 15) +
		`(18420,63,(1896,1703,0),(),()),(0,0,(),(),()),(22397,57,(),(),()),(5976,1,(),(),())],[Player-1-0000000A,1328613,1],1,0,0,0`,
	`12/4/2026 23:29:10.000-8  SWING_DAMAGE,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,Player-1-0000000A,0000000000000000,5673,5673,2132,23,2223,0,0,0,3,59,100,0,-544.19,-157.22,1459,1.8667,61,198,155,-1,1,0,0,0,1,nil,nil`,
	`12/4/2026 23:29:11.000-8  SWING_DAMAGE,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,Player-1-0000000A,0000000000000000,5673,5673,2132,23,2223,0,0,0,1,59,100,0,-544.19,-157.22,1459,1.8667,61,198,155,-1,1,0,0,0,nil,nil,nil`,
	`12/4/2026 23:29:12.000-8  SPELL_CAST_SUCCESS,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,9896,"Rip",0x1,Player-1-0000000A,0000000000000000,5673,5673,2132,23,2223,0,0,0,3|4,56|5,100|5,30|5,-544.19,-157.22,1459,1.8667,61`,
	`12/4/2026 23:29:15.000-8  SPELL_PERIODIC_DAMAGE,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,9896,"Rip",0x1,Creature-0-1-229-1-10429-0000000001,0000000000000000,90000,100000,0,0,3731,0,0,0,1,0,0,0,-544.19,-157.22,1459,1.8667,62,310,310,-1,1,0,0,0,1,nil,nil,ST`,
	`12/4/2026 23:29:17.000-8  SPELL_AURA_REMOVED,Player-1-0000000B,"Pal-Realm",0x512,0x80000000,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,20217,"Blessing of Kings",0x2,BUFF`,
	`12/4/2026 23:29:20.000-8  SPELL_AURA_APPLIED,Player-1-0000000B,"Pal-Realm",0x512,0x80000000,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,20217,"Blessing of Kings",0x2,BUFF`,
	`12/4/2026 23:29:54.623-8  ENCOUNTER_END,3063,"Boss",1,5,1,47193`,
}, "\n")

func TestAFightsGearHitsAndAuras(t *testing.T) {
	fights, err := combatlog.Parse(strings.NewReader(fight), "test", "Player-1-0000000A")
	if err != nil || len(fights) != 1 {
		t.Fatalf("%d fights, err %v; want 1", len(fights), err)
	}
	f := fights[0]
	if f.DurationMs != 47193 || !f.Success || f.Strength != 278 || f.Agility != 291 {
		t.Errorf("fight %d ms, success %v, Str %d Agi %d; want 47193, true, 278, 291", f.DurationMs, f.Success, f.Strength, f.Agility)
	}
	if f.Traits != "(104922,129582,5),(113563,141188,1)" {
		t.Errorf("traits %q, want the two nodes in sorted order", f.Traits)
	}
	if mh := f.Gear[15]; mh != (combatlog.Item{ID: 18420, Enchant: 1896, Temp: 1703}) {
		t.Errorf("main hand %+v, want 18420 with enchant 1896 and stone 1703", mh)
	}
	want := []combatlog.Hit{
		{Ability: combatlog.White, Target: "Creature-0-1-229-1-10429-0000000001", Base: 155, Crit: true},
		{Ability: combatlog.Rip, Target: "Creature-0-1-229-1-10429-0000000001", Base: 310, Crit: true, CP: 5},
	}
	if len(f.Hits) != len(want) || f.Hits[0] != want[0] || f.Hits[1] != want[1] {
		t.Errorf("hits %+v, want the cat swing (not the bear one) and the 5-point Rip tick: %+v", f.Hits, want)
	}
	if lvl := f.Levels["Creature-0-1-229-1-10429-0000000001"]; lvl != 62 {
		t.Errorf("boss level %d, want 62", lvl)
	}
	if len(f.Auras) != 2 {
		t.Fatalf("auras %+v, want Predatory Discipline (listed) and Kings (followed)", f.Auras)
	}
	if a := f.Auras[1]; a.ID != 1328613 || !a.AtPull || a.Down != 0 {
		t.Errorf("listed aura %+v, want 1328613 up from the pull", a)
	}
	if a := f.Auras[0]; a.ID != 20217 || !a.AtPull || a.Down != 3*time.Second {
		t.Errorf("Kings %+v, want up at the pull and down 3s", a)
	}
}

// A made-up fight with two Ferocious Bites: a 4-point Bite cast at 62 energy (cost 35: 27 extra) and a
// Clearcasting Bite (cost 0) cast at 20 energy, which turns all 20 into damage. The log's power on
// SPELL_CAST_SUCCESS is the caster's before the cast's cost.
var bites = strings.Join([]string{
	`12/4/2026 23:29:07.430-8  ENCOUNTER_START,3063,"Boss",1,5,229`,
	`12/4/2026 23:29:07.430-8  COMBATANT_INFO,Player-1-0000000A,1,278,291,367,166,133,12,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1200,1484,` +
		`[(113563,141188,1)],(0,0,0,0),[` + strings.Repeat(`(1,60,(),(),()),`, 18) + `(1,60,(),(),())],[],1,0,0,0`,
	`12/4/2026 23:29:12.000-8  SPELL_CAST_SUCCESS,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,22829,"Ferocious Bite",0x1,Player-1-0000000A,0000000000000000,5673,5673,2132,23,2223,0,0,0,3|4,62|4,100|5,35|4,-544.19,-157.22,1459,1.8667,61`,
	`12/4/2026 23:29:12.000-8  SPELL_DAMAGE,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,22829,"Ferocious Bite",0x1,Creature-0-1-229-1-10429-0000000001,0000000000000000,90000,100000,0,0,3731,0,0,0,1,0,0,0,-544.19,-157.22,1459,1.8667,62,900,1200,-1,1,0,0,0,nil,nil,nil`,
	`12/4/2026 23:29:20.000-8  SPELL_CAST_SUCCESS,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,22829,"Ferocious Bite",0x1,Player-1-0000000A,0000000000000000,5673,5673,2132,23,2223,0,0,0,3|4,20|5,100|5,0|5,-544.19,-157.22,1459,1.8667,61`,
	`12/4/2026 23:29:20.000-8  SPELL_DAMAGE,Player-1-0000000A,"Cat-Realm",0x511,0x80000000,Creature-0-1-229-1-10429-0000000001,"Boss",0x10a48,0x80000000,22829,"Ferocious Bite",0x1,Creature-0-1-229-1-10429-0000000001,0000000000000000,90000,100000,0,0,3731,0,0,0,1,0,0,0,-544.19,-157.22,1459,1.8667,62,1100,1100,-1,1,0,0,0,1,nil,nil`,
	`12/4/2026 23:29:54.623-8  ENCOUNTER_END,3063,"Boss",1,5,1,47193`,
}, "\n")

func TestFerociousBiteCarriesItsComboPointsAndExtraEnergy(t *testing.T) {
	fights, err := combatlog.Parse(strings.NewReader(bites), "test", "Player-1-0000000A")
	if err != nil || len(fights) != 1 {
		t.Fatalf("%d fights, err %v; want 1", len(fights), err)
	}
	boss := "Creature-0-1-229-1-10429-0000000001"
	want := []combatlog.Hit{
		{Ability: combatlog.Bite, Target: boss, Base: 1200, CP: 4, Extra: 27},
		{Ability: combatlog.Bite, Target: boss, Base: 1100, Crit: true, CP: 5, Extra: 20},
	}
	got := fights[0].Hits
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("hits %+v, want %+v", got, want)
	}
}
