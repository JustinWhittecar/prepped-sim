//go:build with_db

package sets

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's sets (sim.RegisterAll)
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

const upstream = "../../src/forever"

func players(t *testing.T) map[proto.Class]*proto.Player {
	t.Helper()
	ps, err := Players(upstream)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 9 {
		t.Fatalf("%d classes, want 9", len(ps))
	}
	return ps
}

// anItem: one of upstream's set items the class can wear, to carry the virtual enchant.
func anItem(t *testing.T, class proto.Class) int32 {
	t.Helper()
	for _, s := range core.ItemSets() {
		for _, it := range s.Items() {
			if it.UsableBy(class) {
				return it.ID
			}
		}
	}
	t.Fatalf("no set item for %v", class)
	return 0
}

// What measure reads off bonuses made here, whose answer is known, so upstream changing its sets can't move it.
func TestMeasure(t *testing.T) {
	ps := players(t)
	tests := []struct {
		name   string
		bonus  core.ApplySetBonus
		stats  map[string]float64
		effect bool
	}{
		{"attack power", func(_ core.Agent, a *core.Aura) { a.AttachStatBuff(stats.AttackPower, 40) },
			map[string]float64{"StatAttackPower": 40}, false},
		{"stats another converts are the bonus's own", func(_ core.Agent, a *core.Aura) { a.AttachStatBuff(stats.Stamina, 20) },
			map[string]float64{"StatStamina": 20}, false},
		{"hit percents", func(_ core.Agent, a *core.Aura) {
			a.AttachStatsBuff(stats.Stats{stats.PhysicalHitPercent: 2, stats.SpellHitPercent: 1})
		}, map[string]float64{"PseudoStatMeleeHitPercent": 2, "PseudoStatSpellHitPercent": 1}, false},
		{"nothing", func(core.Agent, *core.Aura) {}, map[string]float64{}, false},
		{"attack speed", func(_ core.Agent, a *core.Aura) { a.AttachMultiplyAttackSpeed(1.01) }, map[string]float64{}, true},
		{"a listener", func(_ core.Agent, a *core.Aura) {
			a.OnSpellHitDealt = func(*core.Aura, *core.Simulation, *core.Spell, *core.SpellResult) {}
		}, map[string]float64{}, true},
		{"a second aura", func(agent core.Agent, _ *core.Aura) {
			agent.GetCharacter().RegisterAura(core.Aura{Label: "proc", Duration: 10})
		}, map[string]float64{}, true},
		{"stats and more against one mob type", func(_ core.Agent, a *core.Aura) {
			a.AttachStatBuff(stats.AttackPower, 24)
			a.AttachMobTypeBonusStats(core.ActionID{SpellID: 1}, stats.Stats{stats.AttackPower: 36}, proto.MobType_MobTypeDemon)
		}, map[string]float64{"StatAttackPower": 24}, true},
	}
	for _, class := range []proto.Class{proto.Class_ClassDruid, proto.Class_ClassWarlock, proto.Class_ClassPaladin} {
		item := anItem(t, class)
		for _, tt := range tests {
			t.Run(class.String()+"/"+tt.name, func(t *testing.T) {
				set := &core.ItemSet{Name: tt.name, Bonuses: map[int32]core.ApplySetBonus{2: tt.bonus}}
				b, err := measure(set, 2, item, ps[class])
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(b.Stats, tt.stats) || b.Effect != tt.effect || b.Pieces != 2 {
					t.Errorf("got %v effect %v (%v), want %v effect %v", b.Stats, b.Effect, b.Why, tt.stats, tt.effect)
				}
			})
		}
	}
}

// A bonus that panics is an error, not a bonus of nothing.
func TestMeasurePanic(t *testing.T) {
	set := &core.ItemSet{Name: "x", Bonuses: map[int32]core.ApplySetBonus{2: func(core.Agent, *core.Aura) { panic("boom") }}}
	_, err := measure(set, 2, anItem(t, proto.Class_ClassDruid), players(t)[proto.Class_ClassDruid])
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v, want the panic", err)
	}
}

// Every set upstream registers comes out whole, and the file loads in Lua as it was measured.
func TestLoadAndLua(t *testing.T) {
	all, err := Load(players(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(core.ItemSets()) || len(all) < 100 {
		t.Fatalf("%d sets from upstream's %d (at least 100)", len(all), len(core.ItemSets()))
	}
	static, effect := 0, 0
	for _, s := range all {
		if s.Name == "" || !slices.IsSorted(s.Items) || len(s.Bonuses) == 0 {
			t.Errorf("set %d: %+v", s.ID, s)
		}
		for _, b := range s.Bonuses {
			if b.Effect {
				effect++
			} else if len(b.Stats) > 0 {
				static++
			}
		}
	}
	if static < 50 || effect < 50 {
		t.Errorf("%d bonuses of stats, %d effects, want at least 50 of each", static, effect)
	}
	out, err := Lua(all, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ItemSets.lua")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	script := `local ns = {}; assert(loadfile(arg[1]))("Prepped", ns)
local sets, stats, effects = 0, 0, 0
for id, s in pairs(ns.ItemSets.sets) do
  sets = sets + 1
  assert(type(id) == "number" and #s.items > 0 and #s.bonuses > 0, s.name)
  for _, b in ipairs(s.bonuses) do
    if b.effect then effects = effects + 1 elseif b.stats then stats = stats + 1 end
  end
end
io.write(ns.ItemSets.upstream, " ", sets, " ", stats, " ", effects)`
	sp := filepath.Join(t.TempDir(), "read.lua")
	if err := os.WriteFile(sp, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command("luajit", sp, path).CombinedOutput()
	if err != nil {
		t.Fatalf("luajit: %v\n%s", err, got)
	}
	want := strings.Join([]string{"v1.2.3", strconv.Itoa(len(all)), strconv.Itoa(static), strconv.Itoa(effect)}, " ")
	if string(got) != want {
		t.Errorf("Lua reads %q, want %q", got, want)
	}
}

func TestLuaRefusesNothing(t *testing.T) {
	if _, err := Lua(nil, "v1"); err == nil {
		t.Error("no sets: no error")
	}
	if _, err := Lua([]Set{{ID: 1}}, ""); err == nil {
		t.Error("no tag: no error")
	}
}
