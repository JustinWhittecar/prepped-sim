//go:build with_db

package worth

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

var upstream = filepath.Join("..", "..", "src", "forever")

// Trinkets and a set of this test's own, so upstream changing an item can't move an answer. Each trinket has 10 Stamina;
// power's effect is attack and spell power, nothing's does nothing, broken's panics, bare has no effect code.
const (
	power = 800_000_000 + iota
	nothing
	broken
	bare
	piece1
	piece2
	testSet = 800_000
)

func init() {
	item := func(id int32, name string, typ proto.ItemType, set int32) *proto.SimItem {
		return &proto.SimItem{Id: id, Name: name, Type: typ, SetId: set, SetName: setName(set),
			ScalingOptions: map[int32]*proto.ScalingItemProperties{0: {Stats: map[int32]float64{int32(proto.Stat_StatStamina): 10}}}}
	}
	core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{
		item(power, "Power", proto.ItemType_ItemTypeTrinket, 0), item(nothing, "Nothing", proto.ItemType_ItemTypeTrinket, 0),
		item(broken, "Broken", proto.ItemType_ItemTypeTrinket, 0), item(bare, "Bare", proto.ItemType_ItemTypeTrinket, 0),
		item(piece1, "Piece 1", proto.ItemType_ItemTypeHead, testSet), item(piece2, "Piece 2", proto.ItemType_ItemTypeChest, testSet),
	}})
	core.NewItemEffect(power, func(agent core.Agent) { agent.GetCharacter().AddStats(lots) })
	core.NewItemEffect(nothing, func(core.Agent) {})
	core.NewItemEffect(broken, func(core.Agent) { panic("boom") })
}

var lots = stats.Stats{stats.AttackPower: 300, stats.RangedAttackPower: 300, stats.SpellDamage: 150}

func trinket(id int, name string) search.Candidate {
	return search.Candidate{ID: id, Name: name, Slot: "trinket"}
}

func reference(t *testing.T, spec string) Reference {
	t.Helper()
	req, _, _, err := ep.SpecRequest(spec, upstream, nil, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	return FromStatWeights(req, nil)
}

var quick = Options{TargetPct: 0.05, Max: 1000, Workers: 3}

// Every spec with EP: its reference sims, a useful effect is worth something and one that does nothing exactly 0 (the
// two sims draw the same random numbers). Logs each spec's speed, which the step's time is estimated from.
func TestEverySpec(t *testing.T) {
	for _, spec := range ep.Specs() {
		t.Run(spec, func(t *testing.T) {
			r := reference(t, spec)
			_, tank, err := Metric(spec)
			if err != nil {
				t.Fatal(err)
			}
			cases, skipped := ItemCases(r, []search.Candidate{trinket(power, "Power"), trinket(nothing, "Nothing"), trinket(bare, "Bare")})
			if len(cases) != 2 || len(skipped) != 0 {
				t.Fatalf("%d cases, skipped %v, want the 2 with an effect", len(cases), skipped)
			}
			begin := time.Now()
			v, n, failed, err := Measure(cases, tank, quick)
			if err != nil || len(failed) != 0 {
				t.Fatal(err, failed)
			}
			t.Logf("%s: %.0f iterations/s; power %+v", spec, float64(4*n)/time.Since(begin).Seconds(), v[0])
			gain := v[0]
			if tank {
				if gain.Threat == nil {
					t.Fatal("a tank's worth has no threat")
				}
				gain = *gain.Threat
			} else if gain.Threat != nil {
				t.Error("a DPS spec's worth has threat")
			}
			if gain.V <= 2*gain.SE || gain.SE <= 0 {
				t.Errorf("300 attack power and 150 spell damage: %+v", gain)
			}
			if v[1].V != 0 || v[1].SE != 0 {
				t.Errorf("an effect that does nothing: %+v, want exactly 0", v[1])
			}
		})
	}
}

// One effect that breaks the sim is left out by name; the rest are measured.
func TestABrokenEffectCostsOnlyItself(t *testing.T) {
	r := reference(t, "Rogue COMBAT")
	cases, _ := ItemCases(r, []search.Candidate{trinket(broken, "Broken"), trinket(power, "Power")})
	v, _, failed, err := Measure(cases, false, quick)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 1 || !strings.Contains(failed[0], "boom") {
		t.Errorf("failed %v, want the first, with its panic", failed)
	}
	if v[1].V <= 0 {
		t.Errorf("the other: %+v", v[1])
	}
}

// Past its time a measurement ends with what it has: nothing under the floor counts as measured.
func TestOutOfTime(t *testing.T) {
	cases, _ := ItemCases(reference(t, "Rogue COMBAT"), []search.Candidate{trinket(power, "Power")})
	o := quick
	o.Until = time.Now().Add(-time.Second)
	_, _, failed, err := Measure(cases, false, o)
	if err != nil || !strings.Contains(failed[0], "out of time") {
		t.Errorf("err %v, failed %v", err, failed)
	}
}

// A set's bonuses: those the candidates have the pieces for and stats can't state, measured with no piece worn. The same
// attack power as a bonus and as an item effect is worth the same.
func TestSetCases(t *testing.T) {
	r := reference(t, "Rogue COMBAT")
	set := &core.ItemSet{ID: testSet, Name: "Test Set", Bonuses: map[int32]core.ApplySetBonus{
		1: func(_ core.Agent, a *core.Aura) { a.AttachStatBuff(stats.AttackPower, 10) },
		2: func(agent core.Agent, a *core.Aura) {
			agent.GetCharacter().RegisterAura(core.Aura{Label: "not stats alone", Duration: time.Second})
			a.AttachStatsBuff(lots)
		},
		3: func(_ core.Agent, a *core.Aura) { a.AttachMultiplyAttackSpeed(2) },
	}}
	if n := len(set.Items()); n != 2 {
		t.Fatalf("the test's set has %d items", n)
	}
	piece := func(id int, slot string) search.Candidate {
		return search.Candidate{ID: id, Slot: slot, SetID: testSet}
	}
	unknown := search.Candidate{ID: 1, Slot: "head", SetID: 799_999}
	all := map[int]*core.ItemSet{testSet: set}
	cases, skipped, err := SetCases(r, []search.Candidate{piece(piece1, "head"), piece(piece2, "chest"), unknown}, all)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Set != testSet || cases[0].Pieces != 2 {
		t.Fatalf("cases %+v, want the 2-piece only (1 is stats, 3 needs a third piece)", cases)
	}
	if len(skipped) != 1 || skipped["set 799999"] == "" {
		t.Errorf("skipped %v, want the set upstream has no code for", skipped)
	}
	item, _ := ItemCases(r, []search.Candidate{trinket(power, "Power")})
	v, _, failed, err := Measure(append(cases, item...), false, quick)
	if err != nil || len(failed) != 0 {
		t.Fatal(err, failed)
	}
	// Not the same to the last: the item takes a trinket's place.
	if r := v[0].V / v[1].V; v[0].V <= 0 || r < 0.9 || r > 1.1 {
		t.Errorf("as a bonus %+v, as an item effect %+v", v[0], v[1])
	}
	one, _, err := SetCases(r, []search.Candidate{piece(piece1, "head")}, all)
	if err != nil || len(one) != 0 {
		t.Errorf("one piece: %d cases, %v", len(one), err)
	}
}

// StripSetBonuses hands back every bonus and leaves none working. Last in the file: it is for good.
func TestZStripSetBonuses(t *testing.T) {
	registered := core.ItemSets()
	want := map[int]int{}
	for _, s := range registered {
		want[int(s.ID)] = len(s.Bonuses)
	}
	all := StripSetBonuses()
	if len(all) != len(registered) {
		t.Fatalf("%d sets of %d (two with one ID, or none)", len(all), len(registered))
	}
	for id, s := range all {
		if len(s.Bonuses) != want[id] || len(s.Items()) == 0 {
			t.Errorf("set %d: %d bonuses of %d, %d items", id, len(s.Bonuses), want[id], len(s.Items()))
		}
	}
	for _, s := range registered {
		for n, b := range s.Bonuses {
			b(nil, nil) // a working one would use its arguments and panic
			if reflect.ValueOf(all[int(s.ID)].Bonuses[n]).Pointer() == reflect.ValueOf(b).Pointer() {
				t.Errorf("%s %d: still its own", s.Name, n)
			}
		}
	}
}

// The plain copy is the item in everything but its ID and effects.
func TestPlainCopy(t *testing.T) {
	n := 0
	for _, s := range core.ItemSets() {
		for _, it := range s.Items() {
			// NewItem fills these from the scaling options; the database's own row has neither.
			if got := core.ItemFromProto(simItem(it)); !reflect.DeepEqual(got, it) {
				t.Errorf("%d %s: copied as %+v, is %+v", it.ID, it.Name, got, it)
			}
			n++
		}
	}
	if n < 500 {
		t.Errorf("%d items checked, want at least 500", n)
	}
	id, err := plainCopy(power)
	if err != nil {
		t.Fatal(err)
	}
	a, b := core.NewItem(core.ItemSpec{ID: power}), core.NewItem(core.ItemSpec{ID: id})
	if a.Stats != b.Stats || core.HasItemEffect(id) || !core.HasItemEffect(power) {
		t.Errorf("copy %+v of %+v", b, a)
	}
	if _, err := plainCopy(1); err == nil {
		t.Error("an item upstream doesn't have: copied")
	}
}

func setName(id int32) string {
	if id == 0 {
		return ""
	}
	return "Test Set"
}
