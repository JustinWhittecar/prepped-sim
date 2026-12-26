package search_test

import (
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// twoHandersFirst: n two-handers ahead of three one-handers by weights, and two off hands. A one-hander's rank leaves out
// what its off hand adds, so with enough two-handers no one-hander is in the top (Fury, 2026-12-26: 15 of 15).
func twoHandersFirst(n int) []search.Candidate {
	var cands []search.Candidate
	for i := range n {
		cands = append(cands, search.Candidate{ID: 100 + i, Slot: "main hand", WeightRank: i + 1, TwoHand: true})
	}
	for i := range 3 {
		cands = append(cands, search.Candidate{ID: 500 + i, Slot: "main hand", WeightRank: n + i + 1})
	}
	return append(cands, search.Candidate{ID: 601, Slot: "off hand", WeightRank: 1}, search.Candidate{ID: 602, Slot: "off hand", WeightRank: 2})
}

func TestBothWeaponSetupsAreTriedWhenTwoHandersFillTheTop(t *testing.T) {
	racer := fakeRacer{value: map[int]float64{100: 100, 101: 105, 500: 60, 501: 70, 502: 200, 601: 40, 602: 60}}
	out := search.Run(racer, twoHandersFirst(20), search.Options{K: 2, Rows: 4})
	if out.Best["main hand"] != 501 || out.Best["off hand"] != 602 {
		t.Fatalf("best %v, want the pair 501 + 602 (502 is past K of the one-handers)", out.Best)
	}
	var one, two int
	for _, r := range out.Rows["main hand"] {
		if r.ID >= 500 {
			one++
		} else {
			two++
		}
	}
	if one != 3 || two != 4 {
		t.Errorf("%d one-hander and %d two-hander rows, want 3 (all there are) and 4", one, two)
	}
}

func TestBothWeaponSetupsAreTriedWhenOneHandersFillTheTop(t *testing.T) {
	var cands []search.Candidate
	for i := range 20 {
		cands = append(cands, search.Candidate{ID: 500 + i, Slot: "main hand", WeightRank: i + 1})
	}
	cands = append(cands, search.Candidate{ID: 100, Slot: "main hand", WeightRank: 21, TwoHand: true},
		search.Candidate{ID: 601, Slot: "off hand", WeightRank: 1})
	out := search.Run(fakeRacer{value: map[int]float64{500: 50, 601: 20, 100: 90}}, cands, search.Options{K: 2, Rows: 4})
	if out.Best["main hand"] != 100 || out.Best["off hand"] != 0 {
		t.Fatalf("best %v, want the two-hander 100 alone", out.Best)
	}
}

// The other setup's rows past the cap are the few the search tries; the setup the best set wears fills the cap.
func TestMainHandRowsKeepAFewOfTheOtherSetup(t *testing.T) {
	out := search.Run(fakeRacer{value: map[int]float64{100: 500}}, func() []search.Candidate {
		c := twoHandersFirst(20)
		for i := range 20 {
			c = append(c, search.Candidate{ID: 510 + i, Slot: "main hand", WeightRank: 30 + i})
		}
		return c
	}(), search.Options{K: 2, Rows: 8})
	var one []int
	two := 0
	for _, r := range out.Rows["main hand"] {
		if r.ID >= 500 {
			one = append(one, r.ID)
		} else {
			two++
		}
	}
	slices.Sort(one)
	if two != 8 || !slices.Equal(one, []int{500, 501, 502, 510, 511}) {
		t.Errorf("two-handers %d, one-handers %v; want 8 and the best 5 one-handers", two, one)
	}
}

func TestNoOffHandsNoExtraMainHands(t *testing.T) {
	var cands []search.Candidate
	for _, c := range twoHandersFirst(20) {
		if c.Slot != "off hand" {
			cands = append(cands, c)
		}
	}
	out := search.Run(fakeRacer{value: map[int]float64{100: 1, 500: 50}}, cands, search.Options{K: 2, Rows: 4})
	if out.Best["main hand"] != 100 || len(out.Rows["main hand"]) != 4 {
		t.Errorf("best %v, %d rows; a one-hander with no off hand gets no place of its own", out.Best, len(out.Rows["main hand"]))
	}
}
