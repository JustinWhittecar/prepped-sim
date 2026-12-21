//go:build with_db

package ep_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's classes (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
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

func isTank(spec string) bool {
	for _, k := range tank.Specs() {
		if k == spec {
			return true
		}
	}
	return false
}

func player(t *testing.T, spec string) *proto.Player {
	t.Helper()
	if isTank(spec) {
		p, err := tank.Player(spec, upstream)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p, err := profile.SpecPlayer(spec, upstream)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Every line of .github/sim-specs.txt (the weekly run) has EP or a reason it has none, and every spec with EP is one
// the weekly run runs. Tanks get TMI EP, and only tanks do.
func TestEverySimSpecHasEPOrIsSkipped(t *testing.T) {
	f, err := os.Open(filepath.Join("..", ".github", "sim-specs.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	run := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		spec, _, _ := strings.Cut(line, "|")
		run[spec] = true
		s, ok := ep.For(spec)
		_, skipped := ep.Skipped[spec]
		switch {
		case ok && skipped:
			t.Errorf("%s: has EP and is skipped", spec)
		case !ok && !skipped:
			t.Errorf("%s: the weekly run runs it, but it has no EP and no reason why", spec)
		case ok && s.Tank != isTank(spec):
			t.Errorf("%s: Tank %v, but tank/specs.json says %v", spec, s.Tank, isTank(spec))
		}
	}
	for _, spec := range ep.Specs() {
		if !run[spec] {
			t.Errorf("%s has EP but isn't in .github/sim-specs.txt", spec)
		}
	}
}

// Each spec's spec.ts parses at the pinned tag, its reference stat is one it weighs, and Cat's lists are pinned.
func TestEverySpecWeighsItsSpecTs(t *testing.T) {
	for _, spec := range ep.Specs() {
		s, _ := ep.For(spec)
		w, err := ep.ReadWeigh(upstream, s.Source)
		if err != nil {
			t.Errorf("%s: %v", spec, err)
			continue
		}
		weighed := false
		for _, x := range w.Stats {
			weighed = weighed || x == w.Reference
		}
		if !weighed {
			t.Errorf("%s: reference %v is not in epStats %v", spec, w.Reference, w.Stats)
		}
		t.Logf("%-22s ref %-14v %d stats, %d pseudo", spec, w.Reference, len(w.Stats), len(w.Pseudo))
	}
	w, err := ep.ReadWeigh(upstream, "druid/feralcat")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ep.ParseWeigh(catSpecTs)
	if !same(w.Stats, want.Stats) || w.Reference != want.Reference || len(w.Pseudo) != len(want.Pseudo) {
		t.Errorf("feralcat/spec.ts weighs %v %v ref %v; the pinned lists are %v %v ref %v", w.Stats, w.Pseudo, w.Reference,
			want.Stats, want.Pseudo, want.Reference)
	}
}

func same(a, b []proto.Stat) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Every spec's reference gear loads, a whole set; where the spec map row takes its player options from an upstream
// setup that wears gear, the reference gear is that setup's.
func TestEverySpecsGearIsUpstreamsPreset(t *testing.T) {
	settings := specMapSettings(t)
	for _, spec := range ep.Specs() {
		s, _ := ep.For(spec)
		gear, err := ep.LoadGear(upstream, s.Gear)
		if err != nil {
			t.Errorf("%s: %v", spec, err)
			continue
		}
		n := 0
		for _, it := range gear.Items {
			if it.GetId() != 0 {
				n++
			}
		}
		if n < 14 {
			t.Errorf("%s: %s has %d items, want a whole set", spec, s.Gear, n)
		}
		path := settings[spec]
		if path == "" {
			continue
		}
		var setup *proto.EquipmentSpec
		if strings.HasSuffix(path, ".build.json") {
			b, err := os.ReadFile(filepath.Join(upstream, path))
			if err != nil {
				t.Fatal(err)
			}
			st := &proto.IndividualSimSettings{}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, st); err != nil {
				t.Fatal(err)
			}
			setup = st.GetPlayer().GetEquipment()
		} else {
			f, err := siml.ReadFile(filepath.Join(upstream, path))
			if err != nil {
				t.Fatal(err)
			}
			setup = f.Equipment()
		}
		if len(setup.GetItems()) > 0 && !googleProto.Equal(setup, gear) {
			t.Errorf("%s: gear %s is not its setup %s's", spec, s.Gear, path)
		}
	}
}

// specMapSettings: profile/specmap.json's settings setup per spec key.
func specMapSettings(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "profile", "specmap.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Specs []struct{ Prepped, Settings string }
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range m.Specs {
		out[r.Prepped] = r.Settings
	}
	return out
}

// Every preset the drift check reads parses and values the spec's reference stat.
func TestEveryPresetParses(t *testing.T) {
	n := 0
	for _, spec := range ep.Specs() {
		s, _ := ep.For(spec)
		if s.Preset == "" {
			continue
		}
		n++
		p, err := ep.ReadPreset(upstream, s.Preset)
		if err != nil {
			t.Errorf("%s: %v", spec, err)
			continue
		}
		w, err := ep.ReadWeigh(upstream, s.Source)
		if err != nil {
			t.Fatal(err)
		}
		if p[w.Reference.String()] == 0 {
			t.Errorf("%s: preset %s doesn't value %v", spec, s.Preset, w.Reference)
		}
	}
	t.Logf("%d specs have a preset to check against", n)
}

// The request cmd/ep runs for every spec (ep.SpecRequest): the spec map's player wearing the reference gear in the
// reference profile, weighing spec.ts's stats over its reference. A tank's is the run's ranking encounter: the same
// boss and adds, fight, healing model, raid buffs and debuffs as the engine's tank races (tank.Umbrinoth), the player
// tanking.
func TestEverySpecsRequestIsTheRunsReference(t *testing.T) {
	cons := []profile.Consumable{}
	tanks := 0
	for _, spec := range ep.Specs() {
		s, _ := ep.For(spec)
		gear, err := ep.LoadGear(upstream, s.Gear)
		if err != nil {
			t.Fatal(err)
		}
		req, w, metric, err := ep.SpecRequest(spec, upstream, cons, 1, 12500)
		if err != nil {
			t.Errorf("%s: %v", spec, err)
			continue
		}
		if !googleProto.Equal(req.Player.Equipment, gear) {
			t.Errorf("%s: the request doesn't wear %s", spec, s.Gear)
		}
		if req.Player.GetRotation() == nil {
			t.Errorf("%s: no rotation", spec)
		}
		if req.EpReferenceStat != w.Reference {
			t.Errorf("%s: reference %v, want %v", spec, req.EpReferenceStat, w.Reference)
		}
		want, err := profile.Build(player(t, spec), nil, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		if isTank(spec) {
			tanks++
			tp, err := tank.Umbrinoth(0)
			if err != nil {
				t.Fatal(err)
			}
			if err := tp.Apply(want); err != nil {
				t.Fatal(err)
			}
			if metric != ep.TMI || len(req.Tanks) != 1 || !req.Player.InFrontOfTarget || req.Player.GetHealingModel().GetHps() <= 0 {
				t.Errorf("%s: metric %s, tanks %v, in front %v, healing %v: want TMI, tanking, healed", spec, metric, req.Tanks,
					req.Player.InFrontOfTarget, req.Player.GetHealingModel())
			}
		} else if metric != ep.DPS {
			t.Errorf("%s: metric %s, want dps", spec, metric)
		}
		wp := want.Raid.Parties[0].Players[0]
		if !googleProto.Equal(req.Encounter, want.Encounter) || !googleProto.Equal(req.RaidBuffs, want.Raid.Buffs) ||
			!googleProto.Equal(req.Debuffs, want.Raid.Debuffs) || !googleProto.Equal(req.PartyBuffs, want.Raid.Parties[0].Buffs) ||
			!googleProto.Equal(req.Player.GetHealingModel(), wp.GetHealingModel()) || req.Player.InFrontOfTarget != wp.InFrontOfTarget {
			t.Errorf("%s: not the run's reference encounter, raid or healing", spec)
		}
	}
	if tanks != len(tank.Specs()) {
		t.Errorf("%d tanks have EP, tank/specs.json has %d", tanks, len(tank.Specs()))
	}
}
