package tanklog_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
)

func TestCalibrateDedupesAndAggregates(t *testing.T) {
	a, _ := tanklog.Parse(strings.NewReader(kill), nil)
	b, _ := tanklog.Parse(strings.NewReader(kill), nil) // the same log copied to the archive
	c := tanklog.Calibrate(append(a, b...), []int{3069}, 2, "test")
	if c.Source.Kills != 1 || len(c.Bosses) != 1 || c.Source.From != "2026-12-04" {
		t.Fatalf("calibration %+v, want one kill from 2026-12-04", c.Source)
	}
	boss := c.Bosses[0]
	if boss.Kills != 1 || boss.Level != 62 || boss.TankClasses[tanklog.Bear] != 1 {
		t.Errorf("boss %+v, want one kill of a level 62 boss tanked by a bear", boss)
	}
	m := boss.Melee
	if m.Attempts != 3 || m.SwingSeconds != 3.333 || m.Outcomes[tanklog.Parry] != 0.3333 {
		t.Errorf("melee %+v, want 3 attempts in 10 s, a third parried", m)
	}
	if m.Base.N != 2 || m.Base.Mean != 2000 || m.TakenPerSecond != 250 {
		t.Errorf("melee base %+v, taken/s %.1f; want two landed hits of base 2000 and (900 + 1600) / 10 s", m.Base, m.TakenPerSecond)
	}
	if len(boss.Spells) != 1 || boss.Spells[0].Attempts != 2 || boss.Spells[0].Hits != 1 || boss.Spells[0].TakenPerSecond != 30 {
		t.Errorf("spells %+v, want Conflagration: 2 attempts, 1 hit, 300 / 10 s", boss.Spells)
	}
	// The mage's 300 DPS at range needs 300 / 1.3 threat per second; the rogue's 200 in melee 200 / 1.1.
	want := 300 / 1.3
	if math.Abs(boss.Floor.Max-math.Round(want*100)/100) > 1e-9 || math.Abs(c.Threat.Floor-math.Round(want*10)/10) > 1e-9 {
		t.Errorf("floor %+v (overall %.1f), want %.2f", boss.Floor, c.Threat.Floor, want)
	}
	if ck := boss.TankByClass[tanklog.Bear].ArmorCheck; ck == nil || ck.Hits != 1 || ck.Formula != math.Round(tanklog.ArmorReduction(12250, 62)*1e4)/1e4 {
		t.Errorf("armor check %+v, want the one plain physical hit at the kill's median armor", ck)
	}
	out, _ := json.Marshal(c)
	for _, bad := range []string{"Player-", "Creature-", "-Realm"} {
		if strings.Contains(string(out), bad) {
			t.Errorf("calibration JSON holds %q: %s", bad, out)
		}
	}
}

func TestArmorReductionCap(t *testing.T) {
	if r := tanklog.ArmorReduction(1e6, 63); r != 0.75 {
		t.Errorf("reduction %.3f, want the 75%% cap", r)
	}
	// 12573 armor against level 63: 12573 / (12573 + 400 + 85*63) = 12573 / 18328, upstream's formula.
	if r := tanklog.ArmorReduction(12573, 63); math.Abs(r-12573.0/18328) > 1e-12 {
		t.Errorf("reduction %.4f, want %.4f", r, 12573.0/18328)
	}
}
