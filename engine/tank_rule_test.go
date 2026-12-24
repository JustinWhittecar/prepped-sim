package engine

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Lane 1 is far behind, lane 2 a close call: 1 settles at the floor and leaves, 2 races on to the tie margin.
func TestTankRuleSettledLanesLeave(t *testing.T) {
	rule := &tankRule{score: make([][]float64, 3), tps: make([][]float64, 3), targetPct: 2}
	rng := rand.New(rand.NewSource(1))
	offset := []float64{0, -5000, 10}
	live := []int32{0, 1, 2}
	for round := int32(0); ; round++ {
		if round > 400 {
			t.Fatal("the race never ended")
		}
		blocks := make([]tankBlock, len(live))
		for i, lane := range live {
			for range 100 {
				blocks[i].score = append(blocks[i].score, -20000+offset[lane]+rng.NormFloat64()*6000)
				blocks[i].tps = append(blocks[i].tps, 1000)
			}
		}
		d := rule.Decide(round, live, blocks)
		if d.End {
			break
		}
		live = slices.DeleteFunc(slices.Clone(live), func(l int32) bool { return slices.Contains(d.Leave, l) })
		if !slices.Contains(live, 0) {
			t.Fatal("the baseline left")
		}
	}
	far, near, base := len(rule.score[1]), len(rule.score[2]), len(rule.score[0])
	if far != 1000 || near != base || near <= far {
		t.Fatalf("iterations: far %d, near %d, baseline %d; want 1000, then near level with the baseline", far, near, base)
	}
	if got := mean(rule.score[1]) - mean(rule.score[0][:far]); math.Abs(got+5000) > 1000 {
		t.Errorf("far lane's paired difference %.0f, want about -5000", got)
	}
}
