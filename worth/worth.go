// Package worth measures what stats can't state: a set bonus's and an item effect's worth to a spec, in the spec's
// metric (prepped#271 Phase 4: what Prepped takes from SimGear's setBonusSims and effects).
//
// Each is a paired difference between two sims that differ in that one thing and nothing else:
//
//   - a set bonus: the reference gear with the bonus on against the same gear without it, no piece of the set needed
//     (package sets' virtual enchant). A bonus's worth is its own, on top of the set's smaller ones.
//   - an item's effect: the reference gear with the item in its slot against the same gear with a copy of the item
//     that has the same stats and weapon damage and no effect.
//
// The reference is the one the spec's stat weights are measured on (ep.SpecRequest), so a worth over the reference
// stat's weight is in EP points. It never touches a run's search or rankings.
package worth

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/sets"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/rounds"
	"github.com/wowsims/forever/sim/core/simsignals"
	googleProto "google.golang.org/protobuf/proto"
)

// Value is a worth: V in the metric per fight (DPS; for a tank TMI taken off, so more is better in both), and its
// standard error.
type Value struct {
	V  float64 `json:"v"`
	SE float64 `json:"se"`
	// Threat: a tank's, in TPS from the same sims; nil for DPS specs.
	Threat *Value `json:"threat,omitempty"`
}

// File: what cmd/worth writes and the run reads (prepped-sim -worth).
type File struct {
	Spec       string `json:"spec"`
	Upstream   string `json:"upstream"`
	Gear       string `json:"gear"`   // the reference gear, ep.Spec.Gear
	Metric     string `json:"metric"` // ep.DPS or ep.TMI
	Seed       int64  `json:"seed"`
	Iterations int    `json:"iterations"` // the most any comparison ran
	// Sets: [set ID][pieces], the bonuses stats can't state. Items: by item ID.
	Sets  map[int]map[int]Value `json:"sets"`
	Items map[int]Value         `json:"items"`
	// Skipped: what couldn't be measured, and why, by name.
	Skipped map[string]string `json:"skipped,omitempty"`
}

// Case: one worth to measure: its two requests.
type Case struct {
	Name          string
	Set, Pieces   int // a set bonus
	Item          int // or an item's effect
	With, Without *proto.RaidSimRequest
}

// Reference: the spec's stat weights request as a raid sim.
type Reference struct {
	Request     *proto.RaidSimRequest
	Consumables []profile.Consumable
}

// FromStatWeights: the raid sim ep's StatWeights request runs its baseline on.
func FromStatWeights(req *proto.StatWeightsRequest, cons []profile.Consumable) Reference {
	return Reference{Consumables: cons, Request: &proto.RaidSimRequest{
		Raid: &proto.Raid{
			Parties: []*proto.Party{{Players: []*proto.Player{req.Player}, Buffs: req.PartyBuffs}},
			Buffs:   req.RaidBuffs, Debuffs: req.Debuffs, Tanks: req.Tanks,
		},
		Encounter: req.Encounter, SimOptions: req.SimOptions,
	}}
}

func (r Reference) player() *proto.Player { return r.Request.Raid.Parties[0].Players[0] }

// clone: the reference's request with its gear changed by edit, and the consumable plan fitted to the hands' weapons,
// main and off (the items a copy stands in for, so both sides of a case drink and oil the same).
func (r Reference) clone(mainHand, offHand int32, edit func([]*proto.ItemSpec)) *proto.RaidSimRequest {
	req := googleProto.Clone(r.Request).(*proto.RaidSimRequest)
	p := req.Raid.Parties[0].Players[0]
	gear := p.Equipment
	for len(gear.Items) < int(proto.ItemSlot_ItemSlotRanged)+1 {
		gear.Items = append(gear.Items, &proto.ItemSpec{})
	}
	edit(gear.Items)
	p.Consumables, _ = profile.Consumes(r.Consumables, mainHand, offHand)
	// The same random numbers for the same events in both sims, as upstream's own stat weights draw them.
	req.SimOptions.UseLabeledRands = true
	req.SimOptions.SaveAllValues = true
	req.SimOptions.IsTest = false
	return req
}

func (r Reference) worn(slot proto.ItemSlot) int32 {
	items := r.player().GetEquipment().GetItems()
	if int(slot) < len(items) {
		return items[slot].GetId()
	}
	return 0
}

// StripSetBonuses takes every set bonus off every set in this process, for good, and returns what each was. The
// reference gear's own sets would otherwise count one twice, or hold a bonus in both sides of its case.
func StripSetBonuses() map[int]*core.ItemSet {
	out := map[int]*core.ItemSet{}
	for _, s := range core.ItemSets() {
		kept := *s
		kept.Bonuses = map[int32]core.ApplySetBonus{}
		for n, b := range s.Bonuses {
			kept.Bonuses[n] = b
			s.Bonuses[n] = func(core.Agent, *core.Aura) {}
		}
		out[int(s.ID)] = &kept
	}
	return out
}

// SetCases: a case for every bonus the candidates have the pieces for that stats can't state (package sets measures
// which), of the sets all (StripSetBonuses). Sets upstream has no code for are in skipped.
func SetCases(r Reference, candidates []search.Candidate, all map[int]*core.ItemSet) (cases []Case, skipped map[string]string, err error) {
	skipped = map[string]string{}
	slots := map[int]map[string]int{} // set -> slot -> pieces
	for _, c := range candidates {
		if c.SetID == 0 {
			continue
		}
		if slots[c.SetID] == nil {
			slots[c.SetID] = map[string]int{}
		}
		slots[c.SetID][c.Slot]++
	}
	carrier, err := r.unenchanted()
	if err != nil {
		return nil, nil, err
	}
	without := r.clone(r.worn(proto.ItemSlot_ItemSlotMainHand), r.worn(proto.ItemSlot_ItemSlotOffHand), func([]*proto.ItemSpec) {})
	for _, id := range sortedInts(slots) {
		set := all[id]
		if set == nil {
			skipped[fmt.Sprintf("set %d", id)] = "upstream has no code for it"
			continue
		}
		wearable := 0
		for slot, n := range slots[id] {
			if slot == "finger" || slot == "trinket" {
				wearable += min(n, 2)
			} else {
				wearable++
			}
		}
		for _, n := range sortedInts(set.Bonuses) {
			if int(n) > wearable {
				continue
			}
			name := fmt.Sprintf("%s (%d), %d pieces", set.Name, id, n)
			b, err := sets.Measure(set, n, r.player())
			if err != nil {
				skipped[name] = err.Error()
				continue
			}
			if !b.Effect {
				continue
			}
			enchant, err := sets.VirtualBonus(set, n)
			if err != nil {
				return nil, nil, err
			}
			with := googleProto.Clone(without).(*proto.RaidSimRequest)
			with.Raid.Parties[0].Players[0].Equipment.Items[carrier].Enchant = enchant
			cases = append(cases, Case{Name: name, Set: id, Pieces: int(n), With: with, Without: without})
		}
	}
	return cases, skipped, nil
}

// unenchanted: a slot of the reference gear with an item and no enchant, to carry a set bonus's.
func (r Reference) unenchanted() (int, error) {
	for i, it := range r.player().GetEquipment().GetItems() {
		// Not a weapon: an enchant there can matter to an imbue.
		if it.GetId() != 0 && it.GetEnchant() == 0 && i < int(proto.ItemSlot_ItemSlotMainHand) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("the reference gear has no unenchanted item to carry a set bonus")
}

// slotOf: where a candidate goes. A ring or trinket takes the first of its two slots, unless it is worn in the second.
func (r Reference) slotOf(c search.Candidate) (proto.ItemSlot, error) {
	two := func(a, b proto.ItemSlot) proto.ItemSlot {
		if int(r.worn(b)) == c.ID {
			return b
		}
		return a
	}
	switch c.Slot {
	case "finger":
		return two(proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotFinger2), nil
	case "trinket":
		return two(proto.ItemSlot_ItemSlotTrinket1, proto.ItemSlot_ItemSlotTrinket2), nil
	}
	if s, ok := profile.Slot(c.Slot); ok {
		return s, nil
	}
	return 0, fmt.Errorf("no equipment slot for %q", c.Slot)
}

// ItemCases: a case for every candidate upstream has effect code for, each once, in its first slot (a one-hander in
// the main hand): trinkets and relics first, whose worth is mostly their effect, then by Prepped's rank for them in their
// slot, so a run out of time misses the least. Those it has none for are the run's own unmodelled list, not this one's.
func ItemCases(r Reference, candidates []search.Candidate) (cases []Case, skipped map[string]string) {
	skipped = map[string]string{}
	oneHander := int32(0) // the best-ranked, for an off-hand item when the reference wields a two-hander
	for _, c := range candidates {
		if c.Slot == "main hand" && !c.TwoHand && !core.HasItemEffect(int32(c.ID)) {
			oneHander = int32(c.ID)
			break
		}
	}
	first := func(c search.Candidate) int {
		if c.Slot == "trinket" || c.Slot == "ranged" {
			return 0
		}
		return 1
	}
	candidates = slices.Clone(candidates)
	slices.SortStableFunc(candidates, func(a, b search.Candidate) int {
		return cmp.Or(first(a)-first(b), a.WeightRank-b.WeightRank)
	})
	mh := core.GetItemByID(r.worn(proto.ItemSlot_ItemSlotMainHand))
	seen := map[int]bool{}
	for _, c := range candidates {
		if seen[c.ID] || !core.HasItemEffect(int32(c.ID)) {
			continue
		}
		seen[c.ID] = true
		name := fmt.Sprintf("%s (%d)", c.Name, c.ID)
		slot, err := r.slotOf(c)
		if err != nil {
			skipped[name] = err.Error()
			continue
		}
		plain, err := plainCopy(int32(c.ID))
		if err != nil {
			skipped[name] = err.Error()
			continue
		}
		mainHand, offHand := r.worn(proto.ItemSlot_ItemSlotMainHand), r.worn(proto.ItemSlot_ItemSlotOffHand)
		switch slot {
		case proto.ItemSlot_ItemSlotMainHand:
			mainHand = int32(c.ID)
			if c.TwoHand {
				offHand = 0
			}
		case proto.ItemSlot_ItemSlotOffHand:
			offHand = int32(c.ID)
			if mh != nil && mh.HandType == proto.HandType_HandTypeTwoHand {
				if oneHander == 0 {
					skipped[name] = "the reference wields a two-hander and there is no one-hander to wear it with"
					continue
				}
				mainHand = oneHander
			}
		}
		wearing := func(id int32) *proto.RaidSimRequest {
			return r.clone(mainHand, offHand, func(items []*proto.ItemSpec) {
				hand := func(slot proto.ItemSlot, id int32) {
					if items[slot].GetId() != id {
						items[slot] = &proto.ItemSpec{Id: id}
					}
				}
				hand(proto.ItemSlot_ItemSlotMainHand, mainHand)
				hand(proto.ItemSlot_ItemSlotOffHand, offHand)
				// Its slot's enchant stays; a random suffix is the replaced item's.
				items[slot] = &proto.ItemSpec{Id: id, Enchant: items[slot].GetEnchant()}
			})
		}
		cases = append(cases, Case{Name: name, Item: c.ID, With: wearing(int32(c.ID)), Without: wearing(plain)})
	}
	return cases, skipped
}

// firstCopy: plainCopy's IDs start here, far past the game's.
const firstCopy = 900_000_000

// plainCopy: an item with id's stats, weapon and armor and none of its effects, added to upstream's database: its ID.
func plainCopy(id int32) (int32, error) {
	it := core.GetItemByID(id)
	if it == nil {
		return 0, fmt.Errorf("not in upstream's database")
	}
	if id >= firstCopy {
		return 0, fmt.Errorf("item %d is past the game's IDs", id)
	}
	c := simItem(*it)
	c.Id += firstCopy
	c.ItemEffects = nil
	core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{c}})
	if core.GetItemByID(c.Id) == nil || core.HasItemEffect(c.Id) {
		return 0, fmt.Errorf("couldn't make a plain copy")
	}
	return c.Id, nil
}

// simItem: core.ItemFromProto's inverse.
func simItem(it core.Item) *proto.SimItem {
	return &proto.SimItem{
		Id: it.ID, Name: it.Name, Type: it.Type, ArmorType: it.ArmorType, WeaponType: it.WeaponType, HandType: it.HandType,
		RangedWeaponType: it.RangedWeaponType, WeaponSpeed: it.SwingSpeed, QualityModifier: it.QualityModifier,
		SpellSchool: it.SpellSchool, PseudoStats: it.PseudoStats, Unique: it.Unique, LimitCategory: it.LimitCategory,
		LimitQuantity: it.LimitQuantity, SetName: it.SetName, SetId: it.SetID, ClassAllowlist: it.ClassAllowlist,
		ScalingOptions: it.ScalingOptions, ItemEffects: it.ItemEffects,
	}
}

// Options: when a comparison is settled.
type Options struct {
	// TargetPct: a case leaves once its worth's standard error is under this percent of the reference's metric.
	TargetPct float64
	// Max: the iterations a case may take.
	Max int32
	// Until: measuring stops here, each case with the iterations it has. Zero: no limit.
	Until time.Time
	// Workers: 0 for upstream's own choice (every core).
	Workers int
	// Score: a sim's score per fight, where that isn't the raid's DPS or a tank's TMI (a healer's, Healer).
	Score func(*proto.RaidSimResult) []float64
}

// batch: how many cases run side by side. Few enough that a run out of time has most of its cases measured whole and the
// last ones not at all, instead of every case half done; enough to keep every core busy.
const batch = 16

// idle: a case whose two sims never differed in this many fights is worth 0 and leaves early.
const idle = 300

// Measure: each case's worth, in cases' order, and the most iterations one took. tank: rank by TMI, and measure
// threat too. A case whose sim fails, or that o.Until came before, is in failed, by its index, and doesn't fail the rest.
func Measure(cases []Case, tank bool, o Options) (values []Value, iterations int, failed map[int]string, err error) {
	failed = map[int]string{}
	values = make([]Value, len(cases))
	for from := 0; from < len(cases); from += batch {
		var live []int
		for i := from; i < min(from+batch, len(cases)); i++ {
			if o.late() {
				failed[i] = "out of time"
			} else if msg := trial(cases[i]); msg != "" {
				failed[i] = msg
			} else {
				live = append(live, i)
			}
		}
		if len(live) == 0 {
			continue
		}
		n, err := measureBatch(cases, live, tank, o, values, failed)
		if err != nil {
			return nil, 0, nil, err
		}
		iterations = max(iterations, n)
	}
	return values, iterations, failed, nil
}

func measureBatch(cases []Case, live []int, tank bool, o Options, values []Value, failed map[int]string) (iterations int, err error) {
	rule := &pairRule{tank: tank, o: o, lanes: make([]lane, 2*len(live)), done: make([]bool, len(live))}
	request := func(l int32) *proto.RaidSimRequest {
		c := cases[live[l/2]]
		req := c.With
		if l%2 == 1 {
			req = c.Without
		}
		return googleProto.Clone(req).(*proto.RaidSimRequest)
	}
	workers := o.Workers
	if workers == 0 {
		workers = core.SimWorkers(request(0).SimOptions)
	}
	if e := core.RunLanes(core.RunLanesOptions[lane]{
		LaneCount: int32(len(rule.lanes)), LaneRequest: request, MaxIterations: o.Max, Workers: workers, Rule: rule,
		Signals: simsignals.CreateSignals(),
	}); e != nil {
		return 0, fmt.Errorf("upstream: %s", e.Message)
	}
	for p, i := range live {
		with, without := rule.lanes[2*p], rule.lanes[2*p+1]
		n := len(with.score)
		if n == 0 || n != len(without.score) || tank && n != len(with.threat) {
			return 0, fmt.Errorf("%s: %d fights with and %d without", cases[i].Name, n, len(without.score))
		}
		if !rule.done[p] && n < rounds.FloorIterations {
			failed[i] = fmt.Sprintf("out of time after %d iterations", n)
			continue
		}
		iterations = max(iterations, n)
		values[i] = paired(with.score, without.score)
		if tank {
			t := paired(with.threat, without.threat)
			values[i].Threat = &t
		}
	}
	return iterations, nil
}

func (o Options) late() bool { return !o.Until.IsZero() && time.Now().After(o.Until) }

// trial: one iteration of each of c's sims; what upstream says if one fails.
func trial(c Case) string {
	for _, r := range []*proto.RaidSimRequest{c.With, c.Without} {
		req := googleProto.Clone(r).(*proto.RaidSimRequest)
		req.SimOptions.Iterations = 1
		if res := core.RunRaidSim(req); res.GetError() != nil {
			return res.GetError().GetMessage()
		}
	}
	return ""
}

func paired(a, b []float64) Value {
	var d rounds.Sums
	d.AddDifferences(a, b)
	return Value{V: d.Mean(), SE: d.Stdev() / math.Sqrt(float64(d.N))}
}

// lane: one sim's per-iteration score (DPS, or TMI off a tank) and threat.
type lane struct{ score, threat []float64 }

// pairRule runs every case's two lanes in step until the case is settled (Options).
type pairRule struct {
	tank  bool
	o     Options
	lanes []lane
	done  []bool
}

func (r *pairRule) Extract(_ int32, res *proto.RaidSimResult) lane {
	if r.o.Score != nil {
		return lane{score: r.o.Score(res)}
	}
	if !r.tank {
		return lane{score: res.RaidMetrics.Dps.AllValues} // the raid's, pets in it, as the runs rank
	}
	p := res.RaidMetrics.Parties[0].Players[0]
	score := make([]float64, len(p.Tmi.AllValues))
	for i, v := range p.Tmi.AllValues {
		score[i] = -v * engine.TMIScale
	}
	return lane{score: score, threat: p.Threat.AllValues}
}

func (r *pairRule) Decide(_ int32, live []int32, blocks []lane) rounds.Decision {
	for i, l := range live {
		r.lanes[l].score = append(r.lanes[l].score, blocks[i].score...)
		r.lanes[l].threat = append(r.lanes[l].threat, blocks[i].threat...)
	}
	if r.o.late() {
		return rounds.Decision{End: true}
	}
	var d rounds.Decision
	left := false
	for p := range r.done {
		if r.done[p] {
			continue
		}
		with, without := r.lanes[2*p], r.lanes[2*p+1]
		n := len(with.score)
		if !(n >= idle && slices.Equal(with.score, without.score) && slices.Equal(with.threat, without.threat)) &&
			(n < rounds.FloorIterations || !r.settled(with, without)) {
			left = true
			continue
		}
		r.done[p] = true
		d.Leave = append(d.Leave, int32(2*p), int32(2*p+1))
	}
	if !left {
		return rounds.Decision{End: true}
	}
	return d
}

func (r *pairRule) settled(with, without lane) bool {
	ok := func(a, b []float64) bool {
		var base rounds.Sums
		for _, v := range b {
			base.Add(v)
		}
		return paired(a, b).SE <= r.o.TargetPct/100*math.Abs(base.Mean())
	}
	return ok(with.score, without.score) && (!r.tank || ok(with.threat, without.threat))
}

// Metric: the metric a spec's worths are in.
func Metric(spec string) (metric string, tank bool, err error) {
	s, ok := ep.For(spec)
	if !ok {
		return "", false, fmt.Errorf("%s: not in package ep's table", spec)
	}
	if s.Tank {
		return ep.TMI, true, nil
	}
	return ep.DPS, false, nil
}

func sortedInts[K ~int | ~int32, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Names: skipped's keys, sorted, for a log.
func Names(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
