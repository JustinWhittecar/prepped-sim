package heal

import (
	"math"
	"testing"
)

// A set that heals 1,000 raw HPS for 60 s on 6,000 mana spent (10 raw healing per mana), with 8,000 mana to spend
// over the fight, at 25% overhealing: 750 effective HPS at most, and 60,000 effective healing from its mana.
var out = SimOutput{RawHPS: 1000, ManaSpent: 6000, ManaAvailable: 8000, Seconds: 60, PerIteration: []float64{900, 1000, 1100}}

func TestVerdictLasts(t *testing.T) {
	v := Judge(out, Demand{HPS: 500, Seconds: 60, Overheal: 0.25})
	if !v.Lasts || v.Effective != 500 {
		t.Fatalf("verdict = %+v, want lasting at the demand, 500", v)
	}
	// 500 × 60 effective needs 30,000 / (10 × 0.75) = 4,000 mana of the 8,000.
	if math.Abs(v.ManaNeeded-4000) > 1e-9 || math.Abs(v.ManaLeft-0.5) > 1e-9 {
		t.Errorf("mana needed %v, left %v; want 4000, 0.5", v.ManaNeeded, v.ManaLeft)
	}
}

func TestVerdictRunsDry(t *testing.T) {
	// 1,100 effective HPS × 60 s needs 66,000 / 7.5 = 8,800 mana: more than the 8,000 there is.
	v := Judge(out, Demand{HPS: 1100, Seconds: 60, Overheal: 0.25})
	if v.Lasts {
		t.Fatalf("verdict = %+v, want not lasting", v)
	}
	if v.Effective != 750 { // what it can cast, 1,000 raw at 75%
		t.Errorf("effective = %v, want 750", v.Effective)
	}
}

func TestScoresCapAtDemand(t *testing.T) {
	got := Scores(out, Demand{HPS: 700, Seconds: 60, Overheal: 0.25}, Effective)
	want := []float64{675, 700, 700} // 900, 1,000 and 1,100 raw at 75%, capped at 700
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("scores = %v, want %v", got, want)
		}
	}
	got = Scores(out, Demand{HPS: 700, Seconds: 60, Overheal: 0.25}, Headroom)
	if got[2] != 825 {
		t.Errorf("headroom scores = %v, want uncapped 825 last", got)
	}
}

func TestPaired(t *testing.T) {
	d, se := paired([]float64{10, 12, 14}, []float64{11, 13, 15})
	if d != 1 || se != 0 {
		t.Errorf("paired = %v ± %v, want 1 ± 0", d, se)
	}
	d, se = paired([]float64{10, 10, 10, 10}, []float64{11, 9, 11, 9})
	if d != 0 || math.Abs(se-math.Sqrt(4.0/3/4)) > 1e-9 {
		t.Errorf("paired = %v ± %v", d, se)
	}
}

func TestDemandFromFile(t *testing.T) {
	d, err := DemandFor(UBRS, "General Drakkisath", "tank", 50)
	if err != nil {
		t.Fatal(err)
	}
	if d.HPS <= 0 || d.Seconds <= 0 || d.Overheal <= 0 || d.Overheal >= 1 || d.Targets != 1 {
		t.Errorf("demand = %+v", d)
	}
	g, err := DemandFor(UBRS, "all", "group", 90)
	if err != nil {
		t.Fatal(err)
	}
	if g.Targets < 2 {
		t.Errorf("group targets = %d", g.Targets)
	}
	if _, err := DemandFor(UBRS, "Ragnaros", "tank", 50); err == nil {
		t.Error("an unmeasured boss gave a demand")
	}
	if _, err := DemandFor(UBRS, "all", "tank", 75); err == nil {
		t.Error("an unmeasured percentile gave a demand")
	}
}

// Cap, then headroom (user 2026-12-07): two sets that both last and cover the demand are decided by headroom
// (uncapped effective HPS); otherwise by capped effective HPS, so a set that covers beats one that doesn't.
func TestCompareCapThenHeadroom(t *testing.T) {
	d := Demand{HPS: 600, Seconds: 60, Overheal: 0.25}
	set := func(raws ...float64) SimOutput {
		mean := 0.0
		for _, r := range raws {
			mean += r
		}
		mean /= float64(len(raws))
		return SimOutput{RawHPS: mean, ManaSpent: 6000, ManaAvailable: 8000, Seconds: 60, PerIteration: raws}
	}
	// Both cover (750 and 900 effective uncapped): headroom decides, +150.
	if delta, se := Compare(set(1000, 1000), set(1200, 1200), d); delta != 150 || se != 0 {
		t.Errorf("both cover: %v ± %v, want 150 ± 0", delta, se)
	}
	// Neither covers (450 and 525 effective): capped decides, +75.
	if delta, _ := Compare(set(600, 600), set(700, 700), d); delta != 75 {
		t.Errorf("neither covers: %v, want 75", delta)
	}
	// One covers (600 capped), the other doesn't (525): capped decides, the covering set ahead by 75.
	if delta, _ := Compare(set(700, 700), set(1200, 1200), d); delta != 75 {
		t.Errorf("one covers: %v, want 75", delta)
	}
	if delta, _ := Compare(set(1200, 1200), set(700, 700), d); delta != -75 {
		t.Errorf("one covers, reversed: %v, want -75", delta)
	}
	// Covering the demand on raw HPS but not lasting on mana is not covering: capped decides (held to its mana).
	dry := set(1200, 1200)
	dry.ManaAvailable = 3000 // 600 × 60 / (12 × 0.75) = 4,000 needed
	if delta, _ := Compare(dry, set(1000, 1000), d); delta != 150 {
		t.Errorf("one runs dry: %v, want 150 (600 against 450)", delta)
	}
}
