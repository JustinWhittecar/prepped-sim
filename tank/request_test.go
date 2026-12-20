package tank_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

// upstream: the checkout at the pinned tag, where go.mod's replace points: $PREPPED_SIM_UPSTREAM, or ../src/forever
// beside the repo (CI's checkout).
var upstream = func() string {
	if d := os.Getenv("PREPPED_SIM_UPSTREAM"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "src", "forever")
}()

// upstreamDB: upstream's generated database (assets/database/db.json), what its UI loads: its preset encounters,
// NPCs and zones.
type upstreamDB struct {
	Encounters []struct {
		Path         string `json:"path"`
		Targets      []struct{ Target json.RawMessage }
		HealingModel json.RawMessage `json:"healingModel"`
	} `json:"encounters"`
	Npcs  []struct{ ID, ZoneID int32 } `json:"npcs"`
	Zones []struct {
		ID        int32   `json:"id"`
		AreaTypes []int32 `json:"areaTypes"`
	} `json:"zones"`
}

func readDB(t *testing.T) upstreamDB {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(upstream, "assets", "database", "db.json"))
	if err != nil {
		t.Fatal(err)
	}
	var db upstreamDB
	if err := json.Unmarshal(b, &db); err != nil {
		t.Fatal(err)
	}
	return db
}

func tankRequest(t *testing.T, spec string) *proto.RaidSimRequest {
	t.Helper()
	player, err := tank.Player(spec, upstream)
	if err != nil {
		t.Fatal(err)
	}
	p, err := tank.Umbrinoth(589)
	if err != nil {
		t.Fatal(err)
	}
	req, err := profile.Build(player, search.Set{"main hand": 18420}, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(req); err != nil {
		t.Fatal(err)
	}
	return req
}

// The tank request is upstream's default tank encounter as its UI sends it on a fresh tank session (owner
// 2026-12-19, "match upstream"; upstream 9576f59141): the "Barrow Deeps/Umbrinoth" preset's targets (the boss and
// its adds) and healing model as upstream's database has them, the fight length of ui/sim/raid/umbrinoth.ts, the
// boss's zone and its areas, and the player tanking. Everything is read off the upstream checkout, so a change
// upstream fails this test until the constants follow it.
func TestTankRequestIsUpstreamsUmbrinoth(t *testing.T) {
	db := readDB(t)
	var targets []*proto.Target
	healing := &proto.HealingModel{}
	found := false
	for _, e := range db.Encounters {
		if e.Path != tank.PresetPath {
			continue
		}
		found = true
		for _, pt := range e.Targets {
			tg := &proto.Target{}
			if err := protojson.Unmarshal(pt.Target, tg); err != nil {
				t.Fatal(err)
			}
			targets = append(targets, tg)
		}
		if err := protojson.Unmarshal(e.HealingModel, healing); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatalf("upstream's database has no %q preset encounter", tank.PresetPath)
	}

	ts, err := os.ReadFile(filepath.Join(upstream, "ui", "sim", "raid", "umbrinoth.ts"))
	if err != nil {
		t.Fatal(err)
	}
	num := func(key string) float64 {
		m := regexp.MustCompile(key + `:\s*([0-9.]+)`).FindSubmatch(ts)
		if m == nil {
			t.Fatalf("umbrinoth.ts has no %s", key)
		}
		v, _ := strconv.ParseFloat(string(m[1]), 64)
		return v
	}
	if m := regexp.MustCompile(`presetPath:\s*'([^']+)'`).FindSubmatch(ts); m == nil || string(m[1]) != tank.PresetPath {
		t.Errorf("umbrinoth.ts presetPath %q, want %q", m, tank.PresetPath)
	}

	var zone int32
	for _, n := range db.Npcs {
		if n.ID == targets[0].Id {
			zone = n.ZoneID
		}
	}
	var areas []proto.AreaType
	for _, z := range db.Zones {
		if z.ID == zone {
			for _, a := range z.AreaTypes {
				areas = append(areas, proto.AreaType(a))
			}
		}
	}

	for _, spec := range tank.Specs() {
		req := tankRequest(t, spec)
		enc := req.Encounter
		if len(enc.Targets) != len(targets) || len(targets) < 2 {
			t.Fatalf("%s: %d targets, want upstream's %d (the boss and its adds)", spec, len(enc.Targets), len(targets))
		}
		for i := range targets {
			if !googleProto.Equal(enc.Targets[i], targets[i]) {
				t.Errorf("%s: target %d is %s, want upstream's %s", spec, i, enc.Targets[i].Name, targets[i].Name)
			}
		}
		if enc.Duration != num("duration") || enc.DurationVariation != num("durationVariation") {
			t.Errorf("%s: %v s ± %v, want umbrinoth.ts's %v ± %v", spec, enc.Duration, enc.DurationVariation, num("duration"), num("durationVariation"))
		}
		if enc.ExecuteProportion_20 != 0.2 || enc.ExecuteProportion_35 != 0.35 {
			t.Errorf("%s: execute %v / %v, want ENCOUNTER_DEFAULTS' 0.2 / 0.35", spec, enc.ExecuteProportion_20, enc.ExecuteProportion_35)
		}
		if enc.ZoneId != zone || zone == 0 || len(enc.AreaTypes) != len(areas) {
			t.Errorf("%s: zone %d areas %v, want the boss's zone %d and its areas %v", spec, enc.ZoneId, enc.AreaTypes, zone, areas)
		}
		for i := range areas {
			if i < len(enc.AreaTypes) && enc.AreaTypes[i] != areas[i] {
				t.Errorf("%s: areas %v, want %v", spec, enc.AreaTypes, areas)
			}
		}
		pl := req.Raid.Parties[0].Players[0]
		if !googleProto.Equal(pl.HealingModel, healing) || healing.Hps == 0 {
			t.Errorf("%s: healing %v, want the preset's %v", spec, pl.HealingModel, healing)
		}
		if len(req.Raid.Tanks) != 1 || req.Raid.Tanks[0].Type != proto.UnitReference_Player || req.Raid.Tanks[0].Index != 0 {
			t.Errorf("%s: tanks %v, want player 0", spec, req.Raid.Tanks)
		}
		if req.Raid.TargetDummies != 0 {
			t.Errorf("%s: %d target dummies, want 0", spec, req.Raid.TargetDummies)
		}
	}
}

// The profile is a copy: applying it twice, or changing a request it built, leaves it as it was.
func TestApplyDoesNotShareThePreset(t *testing.T) {
	p, err := tank.Umbrinoth(0)
	if err != nil {
		t.Fatal(err)
	}
	player, err := tank.Player("Druid FERAL_BEAR", upstream)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := profile.Build(player, search.Set{"main hand": 18420}, nil, 1)
	if err := p.Apply(req); err != nil {
		t.Fatal(err)
	}
	req.Encounter.Targets[0].MinBaseDamage = 1
	req.Raid.Parties[0].Players[0].HealingModel.Hps = 1
	again, _ := tank.Umbrinoth(0)
	if !googleProto.Equal(p.Encounter, again.Encounter) || !googleProto.Equal(p.Healing, again.Healing) {
		t.Errorf("changing a built request changed the profile")
	}
}

// Owner 2026-12-19: tanks get the reference raid's debuffs, the ones that cut the boss's damage or swing rate
// included (the old strip was for a log-fitted boss whose swings already carried them).
func TestTanksKeepTheRaidsDebuffs(t *testing.T) {
	for _, spec := range []string{"Druid FERAL_BEAR", "Warrior PROTECTION", "Paladin PROTECTION"} {
		player, err := tank.Player(spec, upstream)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := profile.Build(player, search.Set{"main hand": 18420}, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := googleProto.Clone(ref.Raid.Debuffs)
		if got := tankRequest(t, spec).Raid.Debuffs; !googleProto.Equal(got, want) {
			t.Errorf("%s: tank debuffs %v, want the reference raid's %v", spec, got, want)
		}
		if d := ref.Raid.Debuffs; !d.DemoralizingRoar || !d.ThunderClap {
			t.Errorf("%s: the reference raid has no Demoralizing Roar or Thunder Clap, so this test proves nothing", spec)
		}
	}
}

// Owner 2026-12-19: every tank gets Fire Resistance Aura, as upstream's Feral Bear Umbrinoth build does
// (ui/specs/druid/feralbear/presets.ts DefaultRaidBuffs); the reference raid has none.
func TestTanksGetFireResistanceAura(t *testing.T) {
	bear, err := os.ReadFile(filepath.Join(upstream, "ui/specs/druid/feralbear/presets.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bear), "fireResistanceAura: true") {
		t.Fatalf("upstream's bear presets no longer turn on Fire Resistance Aura: ask the owner again")
	}
	for _, spec := range []string{"Druid FERAL_BEAR", "Warrior PROTECTION", "Paladin PROTECTION"} {
		if !tankRequest(t, spec).Raid.Buffs.FireResistanceAura {
			t.Errorf("%s: no Fire Resistance Aura", spec)
		}
	}
}
