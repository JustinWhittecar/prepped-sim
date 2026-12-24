package sets

import (
	"fmt"
	"sync"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// firstVirtual: the first effect ID Virtual gives an enchant of its own, far past any the game files use (the client's
// SpellItemEnchantment IDs are under 10,000).
const firstVirtual = 900_000_000

var (
	virtualMu sync.Mutex
	nextID    int32 = firstVirtual
)

// Virtual registers an enchant that applies effect to whoever wears it and returns its effect ID. It fits any item, has
// no stats of its own, and lets one lane of a run have an effect the others lack in the same gear.
func Virtual(name string, effect core.ApplyEffect) (int32, error) {
	virtualMu.Lock()
	defer virtualMu.Unlock()
	id := nextID
	nextID++
	core.AddToDatabase(&proto.SimDatabase{Enchants: []*proto.SimEnchant{{EffectId: id, Name: name}}})
	core.NewEnchantEffect(id, effect)
	if !core.HasEnchantEffect(id) {
		return 0, fmt.Errorf("virtual enchant %d (%s): upstream didn't register it", id, name)
	}
	return id, nil
}

// apply: a set bonus on agent as upstream applies an active one (core.applyItemSetBonusEffects): under a permanent
// status aura of the gear build phase.
func apply(agent core.Agent, label string, bonus core.ApplySetBonus) *core.Aura {
	aura := statusAura(agent, label)
	bonus(agent, aura)
	return aura
}

func statusAura(agent core.Agent, label string) *core.Aura {
	return core.MakePermanent(agent.GetCharacter().GetOrRegisterAura(core.Aura{
		Label: label, BuildPhase: core.CharacterBuildPhaseGear, Duration: core.NeverExpires,
	}))
}

// VirtualBonus: Virtual for one set bonus: its wearer has it with no piece of the set on.
func VirtualBonus(set *core.ItemSet, pieces int32) (int32, error) {
	bonus, ok := set.Bonuses[pieces]
	if !ok {
		return 0, fmt.Errorf("%s has no %d-piece bonus", set.Name, pieces)
	}
	label := fmt.Sprintf("%s %dP (virtual)", set.Name, pieces)
	return Virtual(label, func(agent core.Agent) { apply(agent, label, bonus) })
}
