package tank

import (
	"fmt"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// magicSpellID: upstream's Custom Boss's magic spell (sim/encounters/custom_boss_ai.go).
const magicSpellID = 18282

// Rates: the boss's attempts per second on the tank in the sim: melee swings and magic casts.
type Rates struct{ Melee, Magic float64 }

// Measure sims the model against player (any tank; its gear doesn't change when the boss acts) for 5 minutes and
// reads the boss's attempts per second off its action metrics.
func (m Model) Measure(player *proto.Player, iterations int32, seed int64) (Rates, error) {
	t, err := m.Target()
	if err != nil {
		return Rates{}, err
	}
	p := googleProto.Clone(player).(*proto.Player)
	p.HealingModel = &proto.HealingModel{Hps: 1e6, CadenceSeconds: 0.5, BurstWindow: 6}
	p.InFrontOfTarget = true
	p.Equipment = &proto.EquipmentSpec{}
	for range 17 {
		p.Equipment.Items = append(p.Equipment.Items, &proto.ItemSpec{})
	}
	const seconds = 300.0
	req := &proto.RaidSimRequest{
		Raid: &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{p}}},
			Tanks: []*proto.UnitReference{{Type: proto.UnitReference_Player, Index: 0}}},
		Encounter:  &proto.Encounter{Duration: seconds, Targets: []*proto.Target{t}},
		SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: seed},
	}
	res := core.RunRaidSim(req)
	if res.Error != nil {
		return Rates{}, fmt.Errorf("%s: %s", m.Name, res.Error.Message)
	}
	var r Rates
	n := float64(iterations) * seconds
	for _, a := range res.EncounterMetrics.Targets[0].Actions {
		casts := 0.0
		for _, tg := range a.Targets {
			casts += float64(tg.Casts)
		}
		switch a.Id.GetSpellId() {
		case magicSpellID:
			r.Magic += casts / n
		default:
			if a.Id.GetOtherId() == proto.OtherAction_OtherActionAttack {
				r.Melee += casts / n
			}
		}
	}
	return r, nil
}

// Tune: the model with its swing timer and spell size adjusted so the sim's attempts per second, and so its damage
// per second before mitigation, match the logs (Model's rates). Upstream reads cooldowns in whole seconds and the
// boss looks for its spell once per GCD, so a cooldown alone can't hit a logged rate; the size makes up the
// difference. Two rounds, the second to confirm.
func (m Model) Tune(player *proto.Player, iterations int32, seed int64) (Model, error) {
	lo, hi := m.MagicMin, m.MagicMax // the fitted size, at the rate Pool assumed
	for range 2 {
		r, err := m.Measure(player, iterations, seed)
		if err != nil {
			return m, err
		}
		if r.Melee > 0 && m.MeleeRate > 0 {
			m.SwingSpeed = round(m.SwingSpeed*r.Melee/m.MeleeRate, 3)
		}
		if m.MagicCD > 0 {
			if r.Magic == 0 {
				return m, fmt.Errorf("%s: the sim's boss never cast its spell", m.Name)
			}
			// The cast rate doesn't move with size: scale the fitted size by the rate the sim actually casts at, against the
			// rate Pool assumed (its cooldown plus half a GCD).
			f := (1 / (float64(m.MagicCD) + bossGCD/2)) / r.Magic
			m.MagicMin, m.MagicMax = round(lo*f, 1), round(hi*f, 1)
		}
	}
	return m, nil
}
