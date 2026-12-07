package tank

import (
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// Profile: what a tank sim changes in the reference profile (spec §4, §6): the boss is the calibrated model, the
// player tanks it, a healing model heals it (TMI counts healing against damage), and the threat floor its TPS must
// reach to be ranked.
type Profile struct {
	Boss    Model
	Healing *proto.HealingModel
	Floor   float64 // TPS; 0: no floor
}

// Apply turns a reference request (profile.Build) into the tank one. The raid keeps its buffs, but loses the
// debuffs that cut the boss's damage or swing rate (Demoralizing Roar and Shout, Thunder Clap, Curse of
// Recklessness's attack power, Insect Swarm and Scorpid Sting's misses, Hex of Weakness, Demoralizing Screech,
// Vindication): the logged swings and rates already carry whatever the groups used, and the model has no attack
// power for them to cut.
func (p Profile) Apply(req *proto.RaidSimRequest) error {
	t, err := p.Boss.Target()
	if err != nil {
		return err
	}
	req.Encounter.Targets = []*proto.Target{t}
	req.Raid.Tanks = []*proto.UnitReference{{Type: proto.UnitReference_Player, Index: 0}}
	if req.Raid.Debuffs != nil {
		d := req.Raid.Debuffs
		d.DemoralizingRoar, d.DemoralizingShout, d.ThunderClap, d.CurseOfRecklessness = false, false, false, false
		d.InsectSwarm, d.ScorpidSting, d.HexOfWeakness, d.DemoralizingScreech, d.Vindication = false, false, false, false, false
	}
	pl := req.Raid.Parties[0].Players[0]
	pl.InFrontOfTarget = true
	if p.Healing != nil {
		pl.HealingModel = googleProto.Clone(p.Healing).(*proto.HealingModel)
	}
	return nil
}
