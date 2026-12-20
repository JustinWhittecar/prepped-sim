package main

import (
	"math"
	"testing"
	"time"
)

func rk(startMs, durMs int64) Ranking { return Ranking{Start: startMs, Duration: durMs} }

func TestSelectKeepsTheFastestShareSinceTheHotfix(t *testing.T) {
	since := time.UnixMilli(1000)
	rs := []Ranking{rk(999, 1), rk(1000, 50), rk(2000, 10), rk(3000, 40), rk(4000, 30), rk(5000, 20)}
	got := Select(rs, since, 0.8) // 5 since, ceil(4) = 4 kept
	want := []int64{10, 20, 30, 40}
	if len(got) != len(want) {
		t.Fatalf("kept %d kills, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Duration != w {
			t.Errorf("kill %d: duration %d, want %d (the kill before the hotfix and the slowest are out)", i, got[i].Duration, w)
		}
	}
}

func TestKillFloorTakesTheTopNonTankOverItsMargin(t *testing.T) {
	es := []Entry{
		{Name: "tank", Class: "Warrior", Icon: "Warrior-Protection", Total: 900_000},
		{Name: "rogue", Class: "Rogue", Icon: "Rogue-Subtlety", Total: 440_000},
		{Name: "lock", Class: "Warlock", Icon: "Warlock-Destruction", Total: 600_000},
		{Name: "shaman", Class: "Shaman", Icon: "Shaman-Enhancement", Total: 560_000},
	}
	es[3].Pets = append(es[3].Pets, struct {
		Total float64 `json:"total"`
	}{Total: 120_000})
	got := KillFloor(es, map[string]bool{"tank": true}, 400)
	// rogue 1100/1.1 = 1000; warlock 1500/1.3 = 1153.8; shaman (440k own) 1100/1.1 = 1000
	if want := 1500 / 1.3; math.Abs(got-want) > 1e-9 {
		t.Errorf("floor %.2f, want %.2f", got, want)
	}
}

func TestBalanceAndElementalAreRanged(t *testing.T) {
	for _, e := range []Entry{{Class: "Druid", Icon: "Druid-Balance"}, {Class: "Shaman", Icon: "Shaman-Elemental"}, {Class: "Hunter", Icon: "Hunter-Marksmanship"}} {
		if e.Melee() {
			t.Errorf("%s counted as melee", e.Icon)
		}
	}
	for _, e := range []Entry{{Class: "Druid", Icon: "Druid-Feral"}, {Class: "Shaman", Icon: "Shaman-Enhancement"}, {Class: "Paladin", Icon: "Paladin-Retribution"}} {
		if !e.Melee() {
			t.Errorf("%s counted as ranged", e.Icon)
		}
	}
}
