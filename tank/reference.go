package tank

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// The ranking boss (spec §4, §6; 2026-12-07, until raid logs exist): one model pooled from UBRS's level 62-63
// bosses with physical melee (Rend, The Beast, Drakkisath, Valthalak; not Pyroguard Emberseer, a level 60 boss
// whose melee is fire), at the reference profile's level 63, where it can crush.
var (
	RefBosses = []int{3063, 3068, 3069, 3070}
	RefName   = "UBRS pooled"
)

const RefLevel = 63

// classOf: the logs' tank class for a tank spec map key.
var classOf = map[string]string{"Druid FERAL_BEAR": tanklog.Bear, "Warrior PROTECTION": tanklog.Warrior, "Paladin PROTECTION": tanklog.Paladin}

// Reference: spec's tank profile against the ranking boss: the pooled model tuned against player, healing at
// the logged healing per second on that class's tanks of those bosses (every tank's when the class has none), the
// spec's healing model otherwise, and the calibration's threat floor (floor > 0 overrides it). hitScale (an
// experiment; 1: the fitted boss) makes every swing that many times the size (Model.ScaleHits) and the healing on the
// tank follow its intake (IntakeScale).
func Reference(cal tanklog.Calibration, spec string, player *proto.Player, healing *proto.HealingModel, floor, hitScale float64, seed int64) (*Profile, error) {
	var bosses []tanklog.Boss
	for _, enc := range RefBosses {
		for _, b := range cal.Bosses {
			if b.Encounter == enc {
				bosses = append(bosses, b)
			}
		}
	}
	if len(bosses) == 0 {
		return nil, fmt.Errorf("the calibration has none of the ranking boss's encounters %v", RefBosses)
	}
	m, err := Pool(RefName, RefLevel, bosses...)
	if err != nil {
		return nil, err
	}
	if m, err = m.Tune(player, 200, seed); err != nil {
		return nil, err
	}
	if hitScale <= 0 {
		return nil, fmt.Errorf("hit scale %v: want more than 0 (1: the fitted boss)", hitScale)
	}
	scaled := m.ScaleHits(hitScale)
	h := googleProto.Clone(healing).(*proto.HealingModel)
	h.Hps = healed(bosses, classOf[spec])
	if h.Hps == 0 {
		h.Hps = healed(bosses, "")
	}
	if hitScale != 1 {
		h.Hps *= IntakeScale(m, scaled)
	}
	m = scaled
	if floor <= 0 {
		floor = cal.Threat.Floor
	}
	return &Profile{Boss: m, Healing: h, Floor: floor}, nil
}

// healed: the logged healing per second on class's tanks ("": every tank) of bosses, weighted by kills.
func healed(bosses []tanklog.Boss, class string) float64 {
	var sum, n float64
	for _, b := range bosses {
		t := b.Tank
		if class != "" {
			t = b.TankByClass[class]
		}
		sum += t.HealedPerSecond.Mean * float64(t.Kills)
		n += float64(t.Kills)
	}
	if n == 0 {
		return 0
	}
	return sum / n
}
