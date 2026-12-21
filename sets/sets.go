// Package sets reads upstream's item sets (core.ItemSets()): each set's items and, per bonus, the stats it gives, or
// that it is an effect stats can't state (prepped#271 Phase 4). db.json has no set bonuses: upstream writes them as Go.
// A bonus is measured, not parsed: it is applied to a player with nothing else changing, and what it added is read back.
package sets

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
	googleProto "google.golang.org/protobuf/proto"
)

// Set is one of upstream's item sets.
type Set struct {
	ID      int
	Name    string
	Items   []int // sorted
	Bonuses []Bonus
}

// Bonus is what a set gives at Pieces pieces, on top of its smaller bonuses.
type Bonus struct {
	Pieces int
	// Stats it adds, by upstream proto name (StatAttackPower, PseudoStatSpellHitPercent), as the bonus states them: before
	// the player's own multipliers and conversions. Empty: none.
	Stats map[string]float64
	// Effect: it does something Stats doesn't hold (a proc, a change to a spell, a multiplier), so only a sim can value it.
	// Neither Stats nor Effect: upstream has the bonus and models nothing for it (a totem's radius). A bonus upstream
	// has no code for at all is missing from the set.
	Effect bool
	// Why: what showed the effect, for the log.
	Why []string
}

// Load: every item set upstream registered, by ID. players: one per class (any spec's), to apply the bonuses to. A set
// is measured on each class that can wear it, since a bonus may act on one class's spells: Effect if any class shows
// one. Stats that differ between classes are an error, as is a set without an ID, items or a class to wear it.
func Load(players map[proto.Class]*proto.Player) ([]Set, error) {
	registered := core.ItemSets()
	if len(registered) == 0 {
		return nil, fmt.Errorf("upstream registered no item sets (built without with_db, or sim.RegisterAll not called)")
	}
	var out []Set
	seen := map[int]string{}
	for _, s := range registered {
		items := s.Items()
		id := int(s.ID)
		if id == 0 && len(items) > 0 {
			id = int(items[0].SetID)
		}
		switch {
		case id == 0:
			return nil, fmt.Errorf("set %q has no ID", s.Name)
		case len(items) == 0:
			return nil, fmt.Errorf("set %d %s has no items", id, s.Name)
		case seen[id] != "":
			return nil, fmt.Errorf("set %d is both %s and %s", id, seen[id], s.Name)
		}
		seen[id] = s.Name
		set := Set{ID: id, Name: s.Name}
		for _, it := range items {
			set.Items = append(set.Items, int(it.ID))
		}
		classes := wearers(items, players)
		if len(classes) == 0 {
			return nil, fmt.Errorf("set %d %s: no player of a class that can wear it", id, s.Name)
		}
		for _, n := range pieces(s) {
			b, err := measureAll(s, n, items[0].ID, classes, players)
			if err != nil {
				return nil, fmt.Errorf("set %d %s, %d pieces: %w", id, s.Name, n, err)
			}
			set.Bonuses = append(set.Bonuses, b)
		}
		out = append(out, set)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func pieces(s *core.ItemSet) []int32 {
	var out []int32
	for n := range s.Bonuses {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// wearers: the classes in players that some piece allows, sorted.
func wearers(items []core.Item, players map[proto.Class]*proto.Player) []proto.Class {
	var out []proto.Class
	for class := range players {
		if slices.ContainsFunc(items, func(it core.Item) bool { return it.UsableBy(class) }) {
			out = append(out, class)
		}
	}
	slices.Sort(out)
	return out
}

// Measure: the n-piece bonus of s on one player. The player must be of a class that can wear the set.
func Measure(s *core.ItemSet, n int32, player *proto.Player) (Bonus, error) {
	if _, ok := s.Bonuses[n]; !ok {
		return Bonus{}, fmt.Errorf("%s has no %d-piece bonus", s.Name, n)
	}
	items := s.Items()
	i := slices.IndexFunc(items, func(it core.Item) bool { return it.UsableBy(player.GetClass()) })
	if i < 0 {
		return Bonus{}, fmt.Errorf("no piece of %s is for a %v", s.Name, player.GetClass())
	}
	return measure(s, n, items[i].ID, player)
}

func measureAll(s *core.ItemSet, n, item int32, classes []proto.Class, players map[proto.Class]*proto.Player) (Bonus, error) {
	var out Bonus
	for i, class := range classes {
		b, err := measure(s, n, item, players[class])
		if err != nil {
			return out, fmt.Errorf("%v: %w", class, err)
		}
		if i == 0 {
			out = b
			continue
		}
		if !reflect.DeepEqual(out.Stats, b.Stats) {
			return out, fmt.Errorf("gives %v %v but %v %v", classes[0], out.Stats, class, b.Stats)
		}
		out.Effect = out.Effect || b.Effect
		for _, w := range b.Why {
			if !slices.Contains(out.Why, w) {
				out.Why = append(out.Why, w)
			}
		}
	}
	return out, nil
}

// measure: the n-piece bonus of s on player, wearing only item (to carry the virtual enchant).
func measure(s *core.ItemSet, n, item int32, player *proto.Player) (out Bonus, err error) {
	out.Pieces = int(n)
	bonus := s.Bonuses[n]
	ran := false
	enchant, err := Virtual(fmt.Sprintf("%s %dP (measured)", s.Name, n), func(agent core.Agent) {
		ran = true
		probe(agent, bonus, &out)
	})
	if err != nil {
		return out, err
	}
	p := googleProto.Clone(player).(*proto.Player)
	p.Equipment = &proto.EquipmentSpec{Items: []*proto.ItemSpec{{Id: item, Enchant: enchant}}}
	p.Rotation, p.Consumables = nil, &proto.ConsumesSpec{}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("upstream panicked: %v", r)
		}
	}()
	core.ComputeStats(&proto.ComputeStatsRequest{
		Raid:         &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{p}, Buffs: &proto.PartyBuffs{}}}, Buffs: &proto.RaidBuffs{}, Debuffs: &proto.Debuffs{}},
		Encounter:    &proto.Encounter{Duration: 60, Targets: []*proto.Target{core.FreshDefaultTargetConfig()}},
		SkipRotation: true,
	})
	if !ran {
		return out, fmt.Errorf("the bonus was never applied")
	}
	return out, nil
}

// probe applies bonus to agent and reads what changed, while the player is being built: before upstream resolves stat
// dependencies, so the stats are the bonus's own.
func probe(agent core.Agent, bonus core.ApplySetBonus, out *Bonus) {
	c := agent.GetCharacter()
	aura := statusAura(agent, "set bonus (measured)")
	// The attack tables exist only once every unit does, and without them upstream drops a bonus against a mob type
	// (Unit.changeVersus): an empty list has it kept, where state sees it.
	tables := c.AttackTables
	if tables == nil {
		c.AttackTables = []*core.AttackTable{}
	}
	was, before := c.GetStats(), state(agent)
	bonus(agent, aura)
	out.Why = append(out.Why, listens(aura)...)
	// The gear build phase, as core.applyBuildPhaseAuras turns it on.
	measuring := c.Env.MeasuringStats
	c.Env.MeasuringStats = true
	aura.Activate(&core.Simulation{})
	c.Env.MeasuringStats = measuring
	after := state(agent)
	c.AttackTables = tables
	for _, k := range sortedKeys(after) {
		if after[k] != before[k] {
			out.Why = append(out.Why, "changes "+k)
		}
	}
	out.Stats = map[string]float64{}
	for i, v := range c.GetStats() {
		if d := v - was[i]; math.Abs(d) > 1e-9 {
			out.Stats[StatName(stats.Stat(i))] = math.Round(d*1e6) / 1e6
		}
	}
	out.Effect = len(out.Why) > 0
}

// state: everything agent holds, by field path, but its stats: each number, switch and text, whether each pointer and
// function is set, and how long each list and map is. A bonus that isn't stats has to leave a mark here or in its own
// aura (listens): a proc, a spell, a spell mod, a multiplier, a number of its class's own. Upstream has no way to ask,
// and keeps most of these unexported, so any field counts, whatever it is called at this tag.
func state(agent core.Agent) map[string]string {
	out := map[string]string{}
	var walk func(path string, v reflect.Value, depth int)
	walk = func(path string, v reflect.Value, depth int) {
		if v.Type() == reflect.TypeFor[stats.Stats]() {
			return
		}
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Type().Field(i)
				name, fv := strings.TrimPrefix(path+"."+f.Name, "."), v.Field(i)
				if f.Name == "Unit" && f.Anonymous || f.Name == "Character" && f.Anonymous {
					name = "" // the same whatever class wraps it
				}
				if f.Anonymous && fv.Kind() == reflect.Pointer && !fv.IsNil() { // a spec's agent holds its class's
					fv = fv.Elem()
				}
				if depth < 8 {
					walk(name, fv, depth+1)
				}
			}
		case reflect.Array:
			for i := range v.Len() {
				walk(fmt.Sprintf("%s[%d]", path, i), v.Index(i), depth+1)
			}
		case reflect.Slice, reflect.Map:
			out[path] = fmt.Sprintf("%d entries", v.Len())
		case reflect.Func, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.UnsafePointer:
			out[path] = fmt.Sprintf("set: %v", !v.IsNil())
		default:
			out[path] = fmt.Sprint(v)
		}
	}
	walk("", reflect.ValueOf(agent).Elem(), 0)
	return out
}

// passive: the callbacks a bonus of stats alone uses: to add them, take them off, and stay up.
var passive = map[string]bool{"OnGain": true, "OnExpire": true, "OnReset": true}

// listens: the events the bonus's own aura acts on.
func listens(aura *core.Aura) []string {
	var out []string
	v := reflect.ValueOf(aura).Elem()
	for i := range v.NumField() {
		name := v.Type().Field(i).Name
		if v.Field(i).Kind() == reflect.Func && !v.Field(i).IsNil() && !passive[name] {
			out = append(out, "acts "+name)
		}
	}
	return out
}

// StatName: a stat's upstream proto name, as ep keys it: a percent the character sheet shows as a pseudo stat by that
// name, except the ranged ones, which here are what the bonus adds beyond the melee share.
func StatName(s stats.Stat) string {
	if int(s) < stats.ProtoStatsLen {
		return proto.Stat(s).String()
	}
	for _, p := range stats.PercentPseudoStats {
		if p.Stat == s {
			return p.PseudoStat.String()
		}
	}
	return s.StatName()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
