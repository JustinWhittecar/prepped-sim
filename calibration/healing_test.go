package calibration

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

// Synthetic log lines in COMBAT_LOG_VERSION 22's layout (every name and GUID below is made up). adv is the advanced
// block of 19 fields: info GUID, owner, current and max health, AP, SP, armor, absorb, 2 unknown, power type, current
// and max power, cost, x, y, map, facing, level.
const (
	tankG   = "Player-1-0000000A"
	dpsG    = "Player-1-0000000B"
	healG   = "Player-1-0000000C"
	bossG   = "Creature-0-1-229-1-10363-00000000AA"
	tankN   = `"Tankname-Realm"`
	dpsN    = `"Dpsname-Realm"`
	healN   = `"Healname-Realm"`
	bossN   = `"General Fakesath"`
	pflags  = "0x511,0x80000000"
	bflags  = "0xa48,0x80000000"
	day     = "12/6/2026 13:"
	noSrcN  = "nil,0x80000000,0x80000000"
	healAdv = healG + ",0000000000000000,4000,4000,0,500,1000,0,0,0,0,%d,5000,%d,0,0,0,0,60"
)

func adv(guid string, cur, max int) string {
	return fmt.Sprintf("%s,0000000000000000,%d,%d,0,0,0,0,0,0,1,0,100,0,0,0,0,0,60", guid, cur, max)
}

func at(sec float64) string {
	m := int(sec) / 60
	s := sec - float64(m*60)
	return fmt.Sprintf("%s%02d:%06.3f-8  ", day, 30+m, s)
}

func swing(sec float64, dst, dstN string, amount, absorbed int) string {
	return at(sec) + fmt.Sprintf("SWING_DAMAGE,%s,%s,%s,%s,%s,%s,%s,%d,%d,-1,1,0,0,%d,nil,nil,nil",
		bossG, bossN, bflags, dst, dstN, pflags, adv(bossG, 50000, 50000), amount, amount, absorbed)
}

func spellHit(sec float64, dst, dstN string, amount, overkill int) string {
	return at(sec) + fmt.Sprintf("SPELL_DAMAGE,%s,%s,%s,%s,%s,%s,16789,\"Fake Nova\",0x4,%s,%d,%d,%d,4,0,0,0,nil,nil,nil",
		bossG, bossN, bflags, dst, dstN, pflags, adv(dst, 1000, 5000), amount, amount, overkill)
}

func heal(sec float64, dst, dstN string, amount, over int) string {
	return at(sec) + fmt.Sprintf("SPELL_HEAL,%s,%s,%s,%s,%s,%s,10917,\"Flash Heal\",0x2,%s,%d,%d,%d,0,nil",
		healG, healN, pflags, dst, dstN, pflags, adv(dst, 4000, 5000), amount, amount, over)
}

func cast(sec float64, mana, cost int) string {
	return at(sec) + fmt.Sprintf("SPELL_CAST_SUCCESS,%s,%s,%s,%s,%s,%s,10917,\"Flash Heal\",0x2,"+healAdv,
		healG, healN, pflags, tankG, tankN, pflags, mana, cost)
}

func fight(id int, name string, success int, lines ...string) string {
	head := []string{
		at(0) + fmt.Sprintf(`ENCOUNTER_START,%d,"%s",1,5,229`, id, name),
		at(0) + "COMBATANT_INFO," + tankG + ",1,100,100,100,100,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,5000,0,[],(0,0,0,0),[],[],[]",
		at(0) + "COMBATANT_INFO," + dpsG + ",1,100,100,100,100,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,5000,0,[],(0,0,0,0),[],[],[]",
		at(0) + "COMBATANT_INFO," + healG + ",1,100,100,100,100,100,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,5000,0,[],(0,0,0,0),[],[],[]",
	}
	tail := at(20) + fmt.Sprintf(`ENCOUNTER_END,%d,"%s",1,5,%d,20000`, id, name, success)
	return strings.Join(append(append(head, lines...), tail), "\n") + "\n"
}

// drak: a 20 s kill. The boss swings the tank for 1,000 every 2 s from 0 (10 swings, one of them 200 absorbed);
// a nova hits the DPS for 600 (100 of it overkill) at 10 s; the healer heals the tank 800 (200 overheal) three
// times and itself once, and casts four heals that cost 300 each from 5,000 mana down to 3,800.
func drak(success int) string {
	var l []string
	for i := 0; i < 10; i++ {
		absorbed := 0
		if i == 3 {
			absorbed = 200
		}
		l = append(l, swing(float64(2*i), tankG, tankN, 1000, absorbed))
	}
	l = append(l, spellHit(10, dpsG, dpsN, 600, 100))
	for i, s := range []float64{1, 5, 9} {
		l = append(l, cast(s, 5000-300*i, 300), heal(s, tankG, tankN, 800, 200))
	}
	l = append(l, cast(15, 4100, 300), heal(15, healG, healN, 500, 0))
	l = append(l, cast(19.5, 3800, 0))
	return fight(3069, "General Drakkisath", success, l...)
}

func TestParseHealingFight(t *testing.T) {
	fights, err := ParseHealing(strings.NewReader(drak(1)), "f1", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	if len(fights) != 1 {
		t.Fatalf("fights = %d, want 1", len(fights))
	}
	f := fights[0]
	if f.EncounterID != 3069 || !f.Success || f.Seconds != 20 || f.Members != 3 {
		t.Fatalf("fight = %+v", f)
	}
	tank := f.Profiles[ProfileTank]
	if tank.Members != 1 || tank.Taken() != 10200 { // 10 × 1,000 plus 200 absorbed
		t.Errorf("tank: members %d, taken %v; want 1, 10200", tank.Members, tank.Taken())
	}
	group := f.Profiles[ProfileGroup]
	if group.Members != 2 || group.Taken() != 500 { // the nova less its overkill
		t.Errorf("group: members %d, taken %v; want 2, 500", group.Members, group.Taken())
	}
	if tank.Effective != 1800 || tank.Overheal != 600 || tank.FromHealers != 1800 {
		t.Errorf("tank healing = %v effective, %v overheal, %v from healers", tank.Effective, tank.Overheal, tank.FromHealers)
	}
	if len(f.Healers) != 1 {
		t.Fatalf("healers = %d, want 1", len(f.Healers))
	}
	h := f.Healers[0]
	if h.ManaSpent != 1200 || h.ManaStart != 1 || math.Abs(h.ManaEnd-0.76) > 1e-9 || math.Abs(h.ManaMin-0.76) > 1e-9 {
		t.Errorf("healer mana = %+v", h)
	}
	if h.Effective[ProfileTank] != 1800 || h.Effective[ProfileGroup] != 500 {
		t.Errorf("healer effective = %v", h.Effective)
	}
}

// The DPS takes no melee: the tank is the member the enemies' melee hits hardest, whoever heals.
func TestParseHealingWipeAndDuplicate(t *testing.T) {
	fights, err := ParseHealing(strings.NewReader(drak(0)+drak(1)+drak(1)), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	kills := Kills(fights)
	if len(fights) != 3 || len(kills) != 1 {
		t.Fatalf("fights %d, kills after dedupe %d; want 3, 1", len(fights), len(kills))
	}
}

func TestParseHealingSkipsOtherEncounters(t *testing.T) {
	fights, err := ParseHealing(strings.NewReader(strings.ReplaceAll(drak(1), "3069", "2805")), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	if len(fights) != 0 {
		t.Fatalf("fights = %d, want 0", len(fights))
	}
}

func TestPercentile(t *testing.T) {
	v := []float64{4, 1, 3, 2, 5}
	for _, c := range []struct{ p, want float64 }{{0, 1}, {50, 3}, {90, 4.6}, {100, 5}} {
		if got := percentile(v, c.p); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("p%v = %v, want %v", c.p, got, c.want)
		}
	}
}

func TestAggregateHealing(t *testing.T) {
	fights, err := ParseHealing(strings.NewReader(drak(1)), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	d := AggregateHealing(fights, Provenance{Logs: 1})
	if len(d.Bosses) != 1 || d.Bosses[0].Kills != 1 {
		t.Fatalf("bosses = %+v", d.Bosses)
	}
	b := d.Bosses[0]
	tank := b.Profiles["tank"]
	if tank.DTPS.P50 != 510 { // 10,200 over 20 s
		t.Errorf("tank DTPS p50 = %v, want 510", tank.DTPS.P50)
	}
	if tank.DTPSPerHealer.P50 != 510 {
		t.Errorf("tank DTPS per healer = %v, want 510", tank.DTPSPerHealer.P50)
	}
	// Deciles of 2 s: one swing each, the fourth with its absorb.
	want := []float64{500, 500, 500, 600, 500, 500, 500, 500, 500, 500}
	for i, w := range want {
		if tank.Curve[i] != w {
			t.Errorf("curve = %v, want %v", tank.Curve, want)
			break
		}
	}
	if tank.BiggestHit.Max != 1200 {
		t.Errorf("biggest hit = %v, want 1200", tank.BiggestHit.Max)
	}
	if math.Abs(tank.OverhealFrac-0.25) > 1e-9 { // 600 of 2,400
		t.Errorf("overheal = %v, want 0.25", tank.OverhealFrac)
	}
	if b.Healers.Count != 1 || b.Healers.ManaSpentPerSec.P50 != 60 {
		t.Errorf("healers = %+v", b.Healers)
	}
	if d.Pooled.Kills != 1 {
		t.Errorf("pooled kills = %d", d.Pooled.Kills)
	}
}

// The committed file holds no names, GUIDs or raw lines (owner rule, 2026-12-07).
func TestAggregateHealingNamesNothing(t *testing.T) {
	fights, err := ParseHealing(strings.NewReader(drak(1)), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(AggregateHealing(fights, Provenance{Logs: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Player-", "Creature-", "Tankname", "Dpsname", "Healname", "Realm", "SWING_DAMAGE,", "f1"} {
		if strings.Contains(string(b), s) {
			t.Errorf("aggregate contains %q", s)
		}
	}
}

// A shield that takes a whole swing: the miss's amount is intake, and the absorb is the shield caster's healing.
func TestParseHealingFullAbsorb(t *testing.T) {
	miss := at(3) + fmt.Sprintf("SWING_MISSED,%s,%s,%s,%s,%s,%s,ABSORB,nil,300,900,nil", bossG, bossN, bflags, tankG, tankN, pflags)
	absorbed := at(3) + fmt.Sprintf(`SPELL_ABSORBED,%s,%s,%s,%s,%s,%s,%s,%s,%s,10901,"Power Word: Shield",0x2,300,900,nil`,
		bossG, bossN, bflags, tankG, tankN, pflags, healG, healN, pflags)
	plain, err := ParseHealing(strings.NewReader(drak(1)), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	log := strings.Replace(drak(1), "\n"+at(20)+"ENCOUNTER_END", "\n"+miss+"\n"+absorbed+"\n"+at(20)+"ENCOUNTER_END", 1)
	fights, err := ParseHealing(strings.NewReader(log), "f", UBRS)
	if err != nil {
		t.Fatal(err)
	}
	a, b := plain[0].Profiles[ProfileTank], fights[0].Profiles[ProfileTank]
	if b.Taken()-a.Taken() != 300 || b.Effective-a.Effective != 300 || fights[0].Healers[0].Effective[ProfileTank] != 2100 {
		t.Errorf("taken +%v, effective +%v, healer to tank %v; want +300, +300, 2100", b.Taken()-a.Taken(),
			b.Effective-a.Effective, fights[0].Healers[0].Effective[ProfileTank])
	}
}
