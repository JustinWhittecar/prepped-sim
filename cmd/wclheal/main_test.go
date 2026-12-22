package main

import "testing"

// A kill two people logged counts once; another boss, another time or another length is another kill.
func TestDistinct(t *testing.T) {
	a := Kill{Encounter: 3486, Start: 1e12, Duration: 200000, Report: "a", Fight: 1}
	twin := Kill{3486, 1e12 + 4000, 200300, "b", 9}
	boss, later, longer := a, a, a
	boss.Encounter, later.Start, longer.Duration = 3487, 1e12+60000, 210000
	if got := Distinct([]Kill{a, twin, boss, later, longer}); len(got) != 4 {
		t.Errorf("kept %d of 5, want 4: %+v", len(got), got)
	}
}

// The pick doesn't follow the input's order (the API lists newest first) or the kills' length.
func TestPickIsFixed(t *testing.T) {
	var ks, back []Kill
	for i := 0; i < 20; i++ {
		ks = append(ks, Kill{Encounter: 3486, Duration: float64(i), Report: "r", Fight: i})
	}
	for i := range ks {
		back = append(back, ks[len(ks)-1-i])
	}
	a, b := Pick(ks, 5), Pick(back, 5)
	if len(a) != 5 || len(Pick(ks[:3], 5)) != 3 {
		t.Fatalf("picked %d", len(a))
	}
	first := 0
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("pick %d: %v and %v", i, a[i], b[i])
		}
		if a[i].Fight < 5 {
			first++
		}
	}
	if first == 5 {
		t.Error("the pick is the input's first five")
	}
}
