//go:build with_db

package heal_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// read: an upstream file, from the checkout.
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(upstream(), path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// find: pattern's first group in an upstream file's text; the test fails when upstream no longer writes it so.
func find(t *testing.T, text, what, pattern string) string {
	t.Helper()
	m := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("%s: upstream no longer writes it as %s: check the map's row by hand", what, pattern)
	}
	return m[1]
}

// Restoration Shaman has no build file upstream, only presets.ts, so the map copies the page's defaults. This reads
// upstream's spec.ts and presets.ts and fails when a copy is no longer what the page starts with: the rotation
// (autoRotation's preset), talents, race, consumables, options, distance and reaction.
func TestRestorationShamanIsUpstreamsDefault(t *testing.T) {
	const dir = "ui/specs/shaman/restoration/"
	spec, presets := read(t, dir+"spec.ts"), read(t, dir+"presets.ts")
	s, err := heal.SpecFor("Shaman RESTORATION")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Player(upstream())
	if err != nil {
		t.Fatal(err)
	}

	rotation := find(t, spec, "default rotation", `(?s)autoRotation:.*?return Presets\.(\w+)\.rotation\.rotation`)
	json := find(t, presets, "rotation "+rotation, `export const `+rotation+` = PresetUtils\.makePresetAPLRotation\('[^']*', (\w+)\)`)
	if want := dir + find(t, presets, "rotation file", `import `+json+` from '\./([^']+)'`); s.APL != want {
		t.Errorf("apl %s, upstream's default is %s", s.APL, want)
	}
	if len(p.GetRotation().GetPriorityList()) == 0 {
		t.Error("the player has no rotation")
	}

	talents := find(t, spec, "default talents", `talents: Presets\.(\w+)\.data`)
	if want := find(t, presets, "talents "+talents, `export const `+talents+` = PresetUtils\.makePresetTalents\('[^']*', '([^']+)'\)`); p.TalentsString != want {
		t.Errorf("talents %s, upstream's default is %s", p.TalentsString, want)
	}

	// No race of its own: the page takes the class's first (apply_defaults.ts).
	other := find(t, presets, "OtherDefaults", `(?s)export const OtherDefaults = \{(.*?)\};`)
	if regexp.MustCompile(`\brace\b|reactionTime`).MatchString(other) {
		t.Errorf("upstream's OtherDefaults now set a race or reaction: copy them:%s", other)
	}
	if want := find(t, read(t, "ui/sim/player/classes/capabilities_auto_gen.ts"), "shaman races", `(?s)CLASS_RACES.*?\[Class\.ClassShaman\]: \[Race\.(\w+)`); p.Race.String() != want {
		t.Errorf("race %v, upstream's default is %s", p.Race, want)
	}
	if want := find(t, other, "distance", `distanceFromTarget: (\d+)`); strconv.Itoa(int(p.DistanceFromTarget)) != want {
		t.Errorf("distance %v, upstream's default is %s", p.DistanceFromTarget, want)
	}
	shared := read(t, "ui/sim/player/player.ts")
	lo := find(t, shared, "reaction", `(?s)applySharedDefaults\(\).*?setReactionTime\((\d+)\)`)
	hi := find(t, shared, "reaction top", `(?s)applySharedDefaults\(\).*?setReactionTimeMax\((\d+)\)`)
	if strconv.Itoa(int(p.ReactionTimeMs)) != lo || strconv.Itoa(int(p.ReactionTimeMaxMs)) != hi {
		t.Errorf("reaction %d-%d ms, upstream's default is %s-%s", p.ReactionTimeMs, p.ReactionTimeMaxMs, lo, hi)
	}

	options := find(t, presets, "DefaultOptions", `(?s)export const DefaultOptions = RestorationShamanOptions\.create\(\{(.*?)\}\);`)
	if got := regexp.MustCompile(`\s`).ReplaceAllString(options, ""); got != "classOptions:{}," {
		t.Errorf("upstream's DefaultOptions are now %s: copy them", got)
	}
	if o := p.GetRestorationShaman().GetOptions().GetClassOptions(); o == nil || !googleProto.Equal(o, &proto.ShamanOptions{}) {
		t.Errorf("options %v, upstream's default is empty class options", o)
	}

	// Consumables: each name's item ID, field by field.
	ids := read(t, "ui/features/settings/model/consumables_auto_gen.ts")
	id := func(name string) int32 {
		n, err := strconv.Atoi(find(t, ids, "consumable "+name, `export const `+name+` = \{ id: (\d+) \}`))
		if err != nil {
			t.Fatal(err)
		}
		return int32(n)
	}
	block := find(t, presets, "DefaultConsumables", `(?s)export const DefaultConsumables = ConsumesSpec\.create\(\{(.*?)\}\);`)
	want := &proto.ConsumesSpec{}
	fields := want.ProtoReflect().Descriptor().Fields()
	set := 0
	for _, m := range regexp.MustCompile(`(\w+): (\[[^\]]*\]|[\w.]+)`).FindAllStringSubmatch(block, -1) {
		f := fields.ByJSONName(m[1])
		if f == nil {
			t.Fatalf("upstream's DefaultConsumables have %s, which ConsumesSpec lacks", m[1])
		}
		for _, n := range regexp.MustCompile(`Consumables\.(\w+)\.id`).FindAllStringSubmatch(m[2], -1) {
			v := protoreflect.ValueOfInt32(id(n[1]))
			if f.IsList() {
				want.ProtoReflect().Mutable(f).List().Append(v)
			} else {
				want.ProtoReflect().Set(f, v)
			}
			set++
		}
	}
	if set == 0 {
		t.Fatal("read no consumables from upstream's DefaultConsumables")
	}
	if !googleProto.Equal(p.Consumables, want) {
		t.Errorf("consumables %v, upstream's default is %v", p.Consumables, want)
	}
}
