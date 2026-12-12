package main

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/caps"
	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core/proto"
)

// hitCap (prepped-sim#48): the spec's hit cap as upstream publishes it (caps.For), with the hit player, the run's
// reference player, has without gear in the reference raid with the run's consumables, for emit. nil for a spec
// upstream caps no hit for.
func hitCap(spec string, player *proto.Player, cons []profile.Consumable) (*emit.HitCap, error) {
	h, ok := caps.For(spec)
	if !ok {
		return nil, nil
	}
	h, err := caps.Base(h, player, cons)
	if err != nil {
		return nil, fmt.Errorf("hit cap for %s: %w", spec, err)
	}
	out := &emit.HitCap{Pool: h.Pool, Base: h.Base, HitBreaks: emit.HitBreaks{Caps: h.Caps, Past: h.Past}}
	if h.TwoHand != nil {
		out.TwoHand = &emit.HitBreaks{Caps: h.TwoHand.Caps, Past: h.TwoHand.Past}
	}
	return out, nil
}
