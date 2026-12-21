package ep

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim/core/proto"
)

// SpecRequest: the StatWeights request cmd/ep runs for spec, what it weighs and the metric. A DPS spec's is the
// reference profile (profile.Build); a tank's is the encounter its runs rank on, upstream's default tank encounter
// with its healing model (tank.Umbrinoth; the threat floor plays no part in a weight). Both wear Spec.Gear with the
// run's consumable plan.
func SpecRequest(spec, upstream string, cons []profile.Consumable, seed int64, iterations int32) (*proto.StatWeightsRequest, Weigh, string, error) {
	none := func(err error) (*proto.StatWeightsRequest, Weigh, string, error) {
		return nil, Weigh{}, "", fmt.Errorf("%s: %w", spec, err)
	}
	s, ok := For(spec)
	if !ok {
		return none(fmt.Errorf("not in package ep's table"))
	}
	w, err := ReadWeigh(upstream, s.Source)
	if err != nil {
		return none(err)
	}
	gear, err := LoadGear(upstream, s.Gear)
	if err != nil {
		return none(err)
	}
	metric, specPlayer := DPS, profile.SpecPlayer
	if s.Tank {
		metric, specPlayer = TMI, tank.Player
	}
	player, err := specPlayer(spec, upstream)
	if err != nil {
		return none(err)
	}
	base, err := Base(player, gear, cons, seed)
	if err != nil {
		return none(err)
	}
	if s.Tank {
		tp, err := tank.Umbrinoth(0)
		if err != nil {
			return none(err)
		}
		if err := tp.Apply(base); err != nil {
			return none(err)
		}
	}
	req, err := Request(base, w, metric, iterations)
	if err != nil {
		return none(err)
	}
	return req, w, metric, nil
}
