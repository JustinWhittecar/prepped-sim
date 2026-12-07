package tank_test

import (
	"math"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core/proto"
)

// A made-up boss: 10 kills of 60 s; 200 swings on the tank (150 landed, base 2000 ± 300); 20 physical specials of
// base 4000 (all landed); 120 fire spells (100 landed, base 600 ± 100) and 30 nature ones (base 300).
func madeUp() tanklog.Boss {
	return tanklog.Boss{Encounter: 1, Name: "Made Up", Level: 62, Kills: 10, Seconds: tanklog.Dist{N: 10, Mean: 60},
		Melee: tanklog.Melee{Attempts: 200, School: 1, Base: tanklog.Dist{N: 150, Mean: 2000, Stdev: 300}},
		Spells: []tanklog.SpellAgg{
			{ID: 1, School: 1, Attempts: 20, Hits: 20, Base: tanklog.Dist{N: 20, Mean: 4000}},
			{ID: 2, School: 4, Attempts: 120, Hits: 100, Base: tanklog.Dist{N: 100, Mean: 600, Stdev: 100}},
			{ID: 3, School: 8, Attempts: 30, Hits: 30, Base: tanklog.Dist{N: 30, Mean: 300}},
		}}
}

func TestPoolFoldsSpecialsAndKeepsTheMeans(t *testing.T) {
	m, err := tank.FromBoss(madeUp())
	if err != nil {
		t.Fatal(err)
	}
	// 200 swings + 20 specials at twice a swing's size = 240 swing-sized attempts in 600 s.
	if m.MeleeRate != 0.4 || m.SwingSpeed != 2.5 {
		t.Errorf("melee rate %.4f/s, swing %.3fs; want 0.4 and 2.5 (the specials folded in as swings)", m.MeleeRate, m.SwingSpeed)
	}
	if mean := m.MinBaseDamage * (1 + m.DamageSpread/2); math.Abs(mean-2000) > 1 {
		t.Errorf("swing mean %.1f, want 2000", mean)
	}
	if sd := m.MinBaseDamage * m.DamageSpread / math.Sqrt(12); math.Abs(sd-300) > 1 {
		t.Errorf("swing stdev %.1f, want 300 (an even spread with the logs' stdev)", sd)
	}
	if m.MagicSchool != 4 || m.MagicRate != 0.25 {
		t.Errorf("magic school %d rate %.4f, want fire (most of the damage) at 150 / 600 s", m.MagicSchool, m.MagicRate)
	}
	if math.Abs(m.SpecialBasePerSecond-133.33) > 0.01 {
		t.Errorf("specials %.2f/s, want 133.33", m.SpecialBasePerSecond)
	}
}

func TestTargetIsTheCustomBossWithItsInputsInOrder(t *testing.T) {
	m, _ := tank.FromBoss(madeUp())
	tg, err := m.Target()
	if err != nil {
		t.Fatal(err)
	}
	if tg.Id != tank.CustomBossID || tg.Level != 62 || tg.ParryHaste || tg.CanCrush || tg.SpellSchool != proto.SpellSchool_SpellSchoolPhysical {
		t.Errorf("target %+v, want the Custom Boss at 62, no parry haste, no crushing", tg)
	}
	if len(tg.TargetInputs) != 13 || tg.TargetInputs[7].Label != "Has Magic spell" || !tg.TargetInputs[7].BoolValue ||
		tg.TargetInputs[12].EnumValue != 1 || tg.TargetInputs[4].BoolValue {
		t.Errorf("inputs %+v, want 13 with the magic spell on, school Fire (1), no cleave", tg.TargetInputs)
	}
	m.Level = 63
	if tg, _ := m.Target(); !tg.CanCrush {
		t.Errorf("a level 63 model can't crush")
	}
}

func TestEverySpecLoads(t *testing.T) {
	for _, key := range tank.Specs() {
		p, h, err := tank.Player(key, "../../src/forever")
		if err != nil {
			t.Errorf("%s: %v", key, err)
			continue
		}
		if p.Rotation == nil || h.BurstWindow != 6 || p.Race == proto.Race_RaceUnknown || p.Race == proto.Race_RaceBloodElf {
			t.Errorf("%s: player %v healing %v, want a rotation, a race and the TMI window", key, p.Race, h)
		}
	}
}
