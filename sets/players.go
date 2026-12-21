package sets

import (
	"fmt"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core/proto"
)

// one spec per class whose player the bonuses are measured on; which one doesn't matter (its talents, rotation and
// gear play no part).
var playerSpecs = []string{"Druid FERAL_CAT", "Hunter BEAST_MASTERY", "Mage FROST", "Paladin RETRIBUTION", "Priest SHADOW",
	"Rogue COMBAT", "Shaman ENHANCEMENT", "Warlock DESTRUCTION", "Warrior FURY"}

// Players: a player of each class, from the spec map and the upstream checkout.
func Players(upstream string) (map[proto.Class]*proto.Player, error) {
	out := map[proto.Class]*proto.Player{}
	for _, spec := range playerSpecs {
		p, err := profile.SpecPlayer(spec, upstream)
		if err != nil {
			return nil, err
		}
		if out[p.GetClass()] != nil {
			return nil, fmt.Errorf("two players for %v", p.GetClass())
		}
		out[p.GetClass()] = p
	}
	return out, nil
}
