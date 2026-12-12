package main

import (
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
)

// The run carries upstream's cap with the reference player's hit without gear: Fury's dual-wield soft cap and its
// two-hand hard cap; Protection Paladin, whose hit upstream doesn't cap, none.
func TestTheRunsHitCapIsUpstreamsWithTheReferenceBase(t *testing.T) {
	p, err := profile.SpecPlayer("Warrior FURY", upstreamDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := hitCap("Warrior FURY", p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h == nil || h.Pool != "melee" || len(h.Caps) != 2 || h.Caps[0] != 8 || h.Caps[1] != 27 || len(h.Past) != 1 {
		t.Fatalf("Fury: %+v", h)
	}
	if h.TwoHand == nil || len(h.TwoHand.Caps) != 1 || h.TwoHand.Caps[0] != 8 || len(h.TwoHand.Past) != 0 {
		t.Errorf("Fury two-hand: %+v", h.TwoHand)
	}
	if h.Base < 0 || h.Base >= 8 {
		t.Errorf("Fury base %v", h.Base)
	}
	if h, err := hitCap("Paladin PROTECTION", nil, nil); h != nil || err != nil {
		t.Errorf("Protection Paladin: %+v, %v", h, err)
	}
}
