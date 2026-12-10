package tanklog_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
)

// A made-up kill in Forever's advanced log format (COMBAT_LOG_VERSION 22). Players: T (a bear tank), R (a rogue,
// melee) and M (a mage, ranged). The boss swings at T three times (a hit with 100 absorbed, a crit, a parry) and once
// at R, casts a fire spell on T (hit) and misses one on T, and T is healed for 500 with 200 overhealing.
const (
	tGUID = "Player-1-0000000T"
	rGUID = "Player-1-0000000R"
	mGUID = "Player-1-0000000M"
	boss  = "Creature-0-1-229-1-10363-0000000001"
)

func swing(at, dst, dstName string, amount, base, absorbed int, crit string) string {
	return at + `  SWING_DAMAGE,` + boss + `,"Big Boss",0x10a48,0x80000000,` + dst + `,"` + dstName + `",0x511,0x80000000,` +
		boss + `,0000000000000000,170000,173574,521,0,3677,0,0,0,1,0,0,0,31.15,-323.73,0,6.0928,62,` +
		itoa(amount) + `,` + itoa(base) + `,-1,1,0,0,` + itoa(absorbed) + `,` + crit + `,nil,nil`
}

func landed(at string, armor int) string {
	return at + `  SWING_DAMAGE_LANDED,` + boss + `,"Big Boss",0x10a48,0x80000000,` + tGUID + `,"Tank-Realm",0x511,0x80000000,` +
		tGUID + `,0000000000000000,8000,8488,1647,23,` + itoa(armor) + `,0,0,0,1,416,1000,0,37.42,-323.87,0,3.5251,62,800,2000,-1,1,0,0,0,nil,nil,nil`
}

func itoa(n int) string { return strconv.Itoa(n) }

var kill = strings.Join([]string{
	`12/4/2026 21:00:00.000-8  ENCOUNTER_START,3069,"Big Boss",1,5,229`,
	`12/4/2026 21:00:00.000-8  COMBATANT_INFO,` + tGUID + `,1,278,291,367,166,133,12,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1200,1484,` +
		`[(113563,141188,1)],(0,0,0,0),[(13404,63,(1508,0,0),(),()),(15062,63,(),(),())],[` + tGUID + `,1328613,1],1,0,0,0`,
	`12/4/2026 21:00:01.000-8  SPELL_CAST_SUCCESS,` + tGUID + `,"Tank-Realm",0x511,0x80000000,` + boss + `,"Big Boss",0x10a48,0x80000000,9881,"Maul",0x1,` +
		tGUID + `,0000000000000000,8488,8488,1647,23,12573,0,0,0,1,416,1000,100,37.42,-323.87,0,3.5251,62`,
	swing(`12/4/2026 21:00:02.000-8`, tGUID, "Tank-Realm", 800, 2000, 100, "nil"),
	landed(`12/4/2026 21:00:02.001-8`, 12000),
	swing(`12/4/2026 21:00:04.000-8`, tGUID, "Tank-Realm", 1600, 2000, 0, "1"),
	`12/4/2026 21:00:06.000-8  SWING_MISSED,` + boss + `,"Big Boss",0x10a48,0x80000000,` + tGUID + `,"Tank-Realm",0x511,0x80000000,PARRY,nil`,
	swing(`12/4/2026 21:00:07.000-8`, rGUID, "Rogue-Realm", 1500, 2200, 0, "nil"),
	`12/4/2026 21:00:08.000-8  SPELL_DAMAGE,` + boss + `,"Big Boss",0x10a48,0x80000000,` + tGUID + `,"Tank-Realm",0x511,0x80000000,16805,"Conflagration",0x4,` +
		tGUID + `,0000000000000000,6638,8488,1647,0,12000,0,0,0,1,250,1000,0,146.56,-261.12,0,0.1165,57,300,400,-1,4,100,0,0,nil,nil,nil`,
	`12/4/2026 21:00:09.000-8  SPELL_MISSED,` + boss + `,"Big Boss",0x10a48,0x80000000,` + tGUID + `,"Tank-Realm",0x511,0x80000000,16805,"Conflagration",0x4,RESIST,nil`,
	`12/4/2026 21:00:09.500-8  SPELL_HEAL,Player-1-0000000H,"Healer-Realm",0x512,0x80000000,` + tGUID + `,"Tank-Realm",0x511,0x80000000,10917,"Flash Heal",0x2,` +
		tGUID + `,0000000000000000,8488,8488,1647,0,12000,0,0,0,1,250,1000,0,146.56,-261.12,0,0.1165,57,500,500,200,0,nil`,
	// R: 2000 melee (1500 swing + 500 spell) on the boss; M: 3000 from spells; T's own damage is not DPS.
	`12/4/2026 21:00:03.000-8  SWING_DAMAGE,` + rGUID + `,"Rogue-Realm",0x511,0x80000000,` + boss + `,"Big Boss",0x10a48,0x80000000,` +
		rGUID + `,0000000000000000,5673,5673,2132,23,2223,0,0,0,3,59,100,0,-544.19,-157.22,1459,1.8667,61,1500,1600,-1,1,0,0,0,nil,nil,nil`,
	`12/4/2026 21:00:05.000-8  SPELL_DAMAGE,` + rGUID + `,"Rogue-Realm",0x511,0x80000000,` + boss + `,"Big Boss",0x10a48,0x80000000,11300,"Eviscerate",0x1,` +
		boss + `,0000000000000000,90000,173574,0,0,3677,0,0,0,1,0,0,0,-544.19,-157.22,1459,1.8667,62,500,520,-1,1,0,0,0,nil,nil,nil`,
	`12/4/2026 21:00:05.000-8  SPELL_DAMAGE,` + mGUID + `,"Mage-Realm",0x511,0x80000000,` + boss + `,"Big Boss",0x10a48,0x80000000,10151,"Fireball",0x4,` +
		boss + `,0000000000000000,90000,173574,0,0,3677,0,0,0,1,0,0,0,-544.19,-157.22,1459,1.8667,62,3000,3000,-1,4,0,0,0,nil,nil,nil`,
	`12/4/2026 21:00:05.000-8  SWING_DAMAGE,` + tGUID + `,"Tank-Realm",0x511,0x80000000,` + boss + `,"Big Boss",0x10a48,0x80000000,` +
		tGUID + `,0000000000000000,8488,8488,1647,23,12500,0,0,0,1,416,1000,0,37.42,-323.87,0,3.5251,62,9000,9000,-1,1,0,0,0,nil,nil,nil`,
	`12/4/2026 21:00:10.000-8  ENCOUNTER_END,3069,"Big Boss",1,5,1,10000`,
	// A wipe is not a kill.
	`12/4/2026 21:10:00.000-8  ENCOUNTER_START,3069,"Big Boss",1,5,229`,
	swing(`12/4/2026 21:10:02.000-8`, tGUID, "Tank-Realm", 800, 2000, 0, "nil"),
	`12/4/2026 21:10:10.000-8  ENCOUNTER_END,3069,"Big Boss",1,5,0,10000`,
}, "\n")

func TestAKillsTankBossProfileAndTopDPS(t *testing.T) {
	kills, err := tanklog.Parse(strings.NewReader(kill), nil)
	if err != nil || len(kills) != 1 {
		t.Fatalf("%d kills, err %v; want 1 (the wipe left out)", len(kills), err)
	}
	k := kills[0]
	if k.Encounter != 3069 || k.Boss != "Big Boss" || k.Seconds != 10 || k.BossLevel != 62 {
		t.Errorf("kill %d %q %.1fs level %d, want 3069 Big Boss 10s 62", k.Encounter, k.Boss, k.Seconds, k.BossLevel)
	}
	if k.TankClass != tanklog.Bear {
		t.Errorf("tank class %q, want bear (it cast Maul)", k.TankClass)
	}
	if len(k.Swings) != 3 || k.TankShare != 0.75 {
		t.Fatalf("swings on the tank %+v share %.2f, want 3 of the boss's 4", k.Swings, k.TankShare)
	}
	if s := k.Swings[0]; s.Outcome != tanklog.Hit || s.Base != 2000 || s.Taken != 900 || s.School != 1 {
		t.Errorf("first swing %+v, want a hit, base 2000, 900 taken (800 + 100 absorbed)", s)
	}
	if k.Swings[1].Outcome != tanklog.Crit || k.Swings[2].Outcome != tanklog.Parry {
		t.Errorf("outcomes %v %v, want crit then parry", k.Swings[1].Outcome, k.Swings[2].Outcome)
	}
	if len(k.SwingGaps) != 2 || k.SwingGaps[0] != 2 || k.SwingGaps[1] != 2 {
		t.Errorf("gaps %v, want [2 2] between the tank's three", k.SwingGaps)
	}
	if len(k.Spells) != 2 || k.Spells[0].Taken != 300 || k.Spells[0].Base != 400 || k.Spells[0].School != 4 || k.Spells[1].Hit {
		t.Errorf("spells %+v, want the fire hit (300 taken of 400) and the resist", k.Spells)
	}
	if len(k.TankArmor) != 4 {
		t.Errorf("armor samples %v, want 4: the Maul cast, the landed swing, the spell hit and its own swing", k.TankArmor)
	}
	if k.Healed != 300+100 {
		t.Errorf("healed %.0f, want 400: 300 effective heal and 100 absorbed", k.Healed)
	}
	if want := []tanklog.Item{{ID: 13404, Enchant: 1508}, {ID: 15062}}; len(k.TankGear) != 2 || k.TankGear[0] != want[0] || k.TankGear[1] != want[1] {
		t.Errorf("tank gear %+v, want %+v from its COMBATANT_INFO", k.TankGear, want)
	}
	if len(k.TankCasts) != 1 || k.TankCasts["Maul"] != 1 {
		t.Errorf("tank casts %v, want Maul once", k.TankCasts)
	}
	if len(k.DPS) != 2 || k.DPS[0].PerSecond != 300 || k.DPS[0].Melee || k.DPS[1].PerSecond != 200 || !k.DPS[1].Melee {
		t.Errorf("DPS %+v, want the mage 300 (ranged) then the rogue 200 (melee); not the tank", k.DPS)
	}
}

func TestNoNamesOrGUIDsKept(t *testing.T) {
	kills, _ := tanklog.Parse(strings.NewReader(kill), nil)
	s := tanklog.Describe(kills)
	for _, bad := range []string{"Player-", "Creature-", "Tank-Realm", "Rogue-Realm", "Mage-Realm"} {
		if strings.Contains(s, bad) {
			t.Errorf("a kill's description holds %q:\n%s", bad, s)
		}
	}
}
