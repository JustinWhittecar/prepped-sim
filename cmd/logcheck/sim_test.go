package main

import (
	"math"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/combatlog"
)

// A made-up debug log in upstream's Unit.Log formats: a Shred, then a 3-point Ferocious Bite on a bleeding target
// (Rip up) with 45 energy left after its cost, then a second iteration whose 5-point Bite lands on a target with no
// bleed and 10 energy left. The numbers follow upstream's formula (base roll, 160 per combo point, 3.1 per extra
// energy, 0.037 attack power per combo point; ×1.15 Rend and Tear while bleeding; ×1.1 attacker mods).
var simLog = strings.Join([]string{
	`[0.00] [Cat (#1)] Gained 0.000 energy from {OtherID: 5} (100.000 --> 100.000) of 100 total.`,
	`[1.00] [Cat (#1)] Spent 42.000 energy from {SpellID: 9830} (100.000 --> 58.000) of 100 total.`,
	`[1.00] [Cat (#1)] [Target 1] {SpellID: 9830} [DEBUG] MAP: 887.0, RAP: 100.0, SP: 0.0, BaseDamage:500.0, AfterAttackerMods:550.0, AfterResistances:500.0, AfterTargetMods:500.0, AfterOutcome:500.0, AfterPostOutcome:500.0`,
	`[1.00] [Cat (#1)] [Target 1] {SpellID: 9830} Hit for 500.000 damage (SpellSchool: 1). (Threat: 1.000)`,
	`[6.50] [Target 1] Aura gained: {SpellID: 9896}`,
	`[59.00] [Cat (#1)] Gained 1.000 energy from {OtherID: 5} (79.000 --> 80.000) of 100 total.`,
	`[59.00] [Cat (#1)] Spent 35.000 energy from {SpellID: 22829} (80.000 --> 45.000) of 100 total.`,
	// (87 + 480 + 139.5 + 0.037*3*887) * 1.15 = 925.8, ×1.1 = 1018.4
	`[59.00] [Cat (#1)] [Target 1] {SpellID: 22829} [DEBUG] MAP: 887.0, RAP: 100.0, SP: 0.0, BaseDamage:925.8, AfterAttackerMods:1018.4, AfterResistances:881.3, AfterTargetMods:881.3, AfterOutcome:881.3, AfterPostOutcome:881.3`,
	`[59.00] [Cat (#1)] Spent 3 combo points from {SpellID: 22829} (3 --> 0) of 5 total.`,
	`[59.00] [Cat (#1)] [Target 1] {SpellID: 22829} Hit for 881.270 damage (SpellSchool: 1). (Threat: 625.702)`,
	// The next iteration: the clock starts over and the target has no bleed.
	`[0.00] [Cat (#1)] Gained 0.000 energy from {OtherID: 5} (100.000 --> 100.000) of 100 total.`,
	`[3.00] [Cat (#1)] Spent 35.000 energy from {SpellID: 22829} (45.000 --> 10.000) of 100 total.`,
	// 87 + 800 + 31 + 0.037*5*1000 = 1103, ×1.1 = 1213.3
	`[3.00] [Cat (#1)] [Target 1] {SpellID: 22829} [DEBUG] MAP: 1000.0, RAP: 100.0, SP: 0.0, BaseDamage:1103.0, AfterAttackerMods:1213.3, AfterResistances:1213.3, AfterTargetMods:1213.3, AfterOutcome:1213.3, AfterPostOutcome:1213.3`,
	`[3.00] [Cat (#1)] Spent 5 combo points from {SpellID: 22829} (5 --> 0) of 5 total.`,
	`[3.00] [Cat (#1)] [Target 1] {SpellID: 22829} Crit for 2000.000 damage (SpellSchool: 1). (Threat: 1.000)`,
}, "\n")

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestTheSimLogsBitesCarryTheirExtraEnergyAndItsWorth(t *testing.T) {
	hits := readSimLog(simLog, 1.15, false)
	shred := hits[combatlog.Shred]
	if len(shred) != 1 || shred[0].damage != 550 || shred[0].perEnergy != 0 {
		t.Errorf("Shred %+v, want one hit of 550 that no energy changes", shred)
	}
	bites := hits[combatlog.Bite]
	if len(bites) != 2 {
		t.Fatalf("bites %+v, want 2", bites)
	}
	b := bites[0]
	if b.damage != 1018.4 || b.crit || b.cp != 3 || b.extra != 45 || !near(b.perEnergy, 3.1*1.15*1018.4/925.8) {
		t.Errorf("bleeding Bite %+v, want 1018.4, 3 CP, 45 extra, 3.1 × 1.15 × the attacker mods per energy", b)
	}
	b = bites[1]
	if b.damage != 1213.3 || !b.crit || b.cp != 5 || b.extra != 10 || !near(b.perEnergy, 3.1*1213.3/1103) {
		t.Errorf("Bite on no bleed %+v, want 1213.3, crit, 5 CP, 10 extra, no Rend and Tear", b)
	}
	if err := checkBiteRolls(bites); err != nil {
		t.Errorf("the made-up Bites follow upstream's formula: %v", err)
	}
}

// The roll check is what says the Bite decomposition (extra energy, Rend and Tear) is right; it must fail when it
// isn't: read without Rend and Tear, the bleeding Bite's roll comes out above upstream's range.
func TestTheBiteRollCheckFailsWhenTheDecompositionIsWrong(t *testing.T) {
	if b := readSimLog(simLog, 1.15, true)[combatlog.Bite][1]; b.rt != 1.15 {
		t.Errorf("Bite on no bleed with a bleed assumed: Rend and Tear %v, want 1.15", b.rt)
	}
	if err := checkBiteRolls(readSimLog(simLog, 1, false)[combatlog.Bite]); err == nil {
		t.Errorf("no error reading the bleeding Bite without Rend and Tear")
	}
	// With a bleed assumed, Rend and Tear applies to the second Bite too, which was made without it.
	if err := checkBiteRolls(readSimLog(simLog, 1.15, true)[combatlog.Bite]); err == nil {
		t.Errorf("no error reading the Bite on no bleed with a bleed assumed")
	}
}

// Each logged Bite counts the sim's stratum mean moved to the logged Bite's own extra energy.
func TestALoggedBiteIsWeighedAtItsOwnExtraEnergy(t *testing.T) {
	sim := []simHit{
		{damage: 1000, cp: 5, extra: 20, perEnergy: 3},
		{damage: 1100, cp: 5, extra: 40, perEnergy: 4, crit: true},
		{damage: 700, cp: 4, extra: 0, perEnergy: 3},
	}
	logged := []combatlog.Hit{{Ability: combatlog.Bite, CP: 5, Extra: 50}, {Ability: combatlog.Bite, CP: 5, Extra: 0}}
	a := &acc{}
	weigh(a, combatlog.Bite, logged, sim)
	// At 50: (1000 + 3*30 + 1100 + 4*10) / 2 = 1115. At 0: (1000 - 60 + 1100 - 160) / 2 = 940.
	if a.n != 2 || !near(a.dmg, 1115+940) || !near(a.crit, 1) {
		t.Errorf("weighed %+v, want 2 hits, damage 1115 + 940, crit 0.5 + 0.5", a)
	}
}
