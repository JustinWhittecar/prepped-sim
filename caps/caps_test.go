package caps_test

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/caps"
	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's classes (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim/core/proto"
)

// upstream: the checkout at the pinned tag, where go.mod's replace points: $PREPPED_SIM_UPSTREAM, or ../src/forever
// beside the repo (CI's checkout).
var upstream = func() string {
	if d := os.Getenv("PREPPED_SIM_UPSTREAM"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "src", "forever")
}()

func player(t *testing.T, spec string) *proto.Player {
	t.Helper()
	for _, k := range tank.Specs() {
		if k == spec {
			p, err := tank.Player(spec, upstream)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	p, err := profile.SpecPlayer(spec, upstream)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Every capped spec's base is the engine's sheet with no gear: at least 0 and under its first breakpoint.
func TestBaseIsTheReferenceSheetWithoutGear(t *testing.T) {
	for _, spec := range caps.Specs() {
		h, _ := caps.For(spec)
		got, err := caps.Base(h, player(t, spec), nil)
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		t.Logf("%-22s %-6s base %.2f%%, caps %v past %v", spec, got.Pool, got.Base, got.Caps, got.Past)
		if got.Base < 0 || got.Base >= got.Caps[0] {
			t.Errorf("%s: base %.2f%% outside [0, %v)", spec, got.Base, got.Caps[0])
		}
	}
}

// A spell pool reads its school's hit, which includes spell hit: never less than spell hit alone.
func TestSpellBaseAddsTheSchool(t *testing.T) {
	h, _ := caps.For("Mage FIRE")
	with, err := caps.Base(h, player(t, "Mage FIRE"), nil)
	if err != nil {
		t.Fatal(err)
	}
	h.School = 0
	without, err := caps.Base(h, player(t, "Mage FIRE"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if with.Base < without.Base {
		t.Errorf("fire school hit %.2f%% under spell hit %.2f%%", with.Base, without.Base)
	}
	t.Logf("Fire Mage: spell %.2f%%, fire %.2f%%", without.Base, with.Base)
}

// Every Past share is between breakpoints only: one fewer than the breakpoints, which ascend.
func TestBreaksAreWellFormed(t *testing.T) {
	for _, spec := range caps.Specs() {
		h, _ := caps.For(spec)
		for _, b := range []*caps.Breaks{&h.Breaks, h.TwoHand} {
			if b == nil {
				continue
			}
			if len(b.Caps) == 0 || len(b.Past) != len(b.Caps)-1 {
				t.Errorf("%s: %d caps, %d past shares", spec, len(b.Caps), len(b.Past))
			}
			for i := 1; i < len(b.Caps); i++ {
				if b.Caps[i] <= b.Caps[i-1] {
					t.Errorf("%s: caps %v not ascending", spec, b.Caps)
				}
			}
		}
	}
}

// Drift check: the table is upstream's spec.ts at the pinned tag. Each source file's statCaps hit cap or hit
// softCapBreakpoints (breakpoints and postCapEPs, x HIT_RATING_PER_HIT_PERCENT) must give the table's numbers, with
// the last postCapEP 0 (nothing past the last breakpoint), and the pre-cap EP the table divides by must be the HitRating
// EP of the preset the spec's defaults use.
func TestTableIsUpstreams(t *testing.T) {
	// statCaps: Stats.fromMap({}, { [PseudoStat.PseudoStatMeleeHitPercent]: 8, ... }): group 1 is the pseudo stats' map.
	hard := regexp.MustCompile(`(?s)statCaps:\s*Stats\.fromMap\(\s*\{[^{}]*\},\s*\{([^{}]*)\}`)
	hardHit := regexp.MustCompile(`\[PseudoStat\.PseudoStat(?:MeleeHit|RangedHit|SpellHit|SchoolHit)Percent\w*\]:\s*([\d.]+)`)
	soft := regexp.MustCompile(`(?s)StatCap\.fromPseudoStat\(PseudoStat\.PseudoStat(MeleeHit|RangedHit|SpellHit)Percent,\s*\{\s*breakpoints:\s*\[([^\]]*)\],.*?postCapEPs:\s*\[([^\]]*)\]`)
	for _, spec := range caps.Specs() {
		h, _ := caps.For(spec)
		b, err := os.ReadFile(filepath.Join(upstream, "ui", "specs", h.Source, "spec.ts"))
		if err != nil {
			t.Fatal(err)
		}
		src := uncomment(string(b))
		var breaks, posts []float64
		if m := soft.FindStringSubmatch(src); m != nil {
			breaks = nums(t, m[2])
			posts = nums(t, m[3])
		} else if m := hard.FindStringSubmatch(src); m != nil && hardHit.MatchString(m[1]) {
			hits := hardHit.FindAllStringSubmatch(m[1], -1)
			breaks = nums(t, hits[0][1])
			posts = []float64{0}
			// A spec capping several schools (priest/dps) caps them alike; the table holds one number.
			for _, x := range hits[1:] {
				if !same(nums(t, x[1]), breaks) {
					t.Errorf("%s: upstream's hit caps differ by school: %s", spec, m[1])
				}
			}
		} else {
			t.Errorf("%s: no hit cap in %s/spec.ts", spec, h.Source)
			continue
		}
		if !same(breaks, h.Caps) {
			t.Errorf("%s: upstream breakpoints %v, table %v", spec, breaks, h.Caps)
		}
		if len(posts) != len(breaks) || posts[len(posts)-1] != 0 {
			t.Errorf("%s: upstream postCapEPs %v: want one per breakpoint, the last 0", spec, posts)
			continue
		}
		if len(posts) > 1 {
			pre := preCapEP(t, h.Source)
			for i, p := range posts[:len(posts)-1] {
				if want := p / pre; math.Abs(want-h.Past[i]) > 1e-9 {
					t.Errorf("%s: past share %d: upstream %v / %v = %v, table %v", spec, i, p, pre, want, h.Past[i])
				}
			}
		}
	}
}

// uncomment: TypeScript source without its comments, so a cap upstream commented out doesn't count as set.
func uncomment(src string) string {
	src = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(src, "")
	return regexp.MustCompile(`(?m)(^|\s)//.*$`).ReplaceAllString(src, "")
}

// preCapEP: the HitRating EP x 10 of the preset upstream's spec.ts defaults use (epWeights: Presets.X.epWeights).
func preCapEP(t *testing.T, source string) float64 {
	t.Helper()
	dir := filepath.Join(upstream, "ui", "specs", source)
	spec, err := os.ReadFile(filepath.Join(dir, "spec.ts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`epWeights:\s*Presets\.(\w+)\.epWeights`).FindSubmatch(spec)
	if m == nil {
		t.Fatalf("%s: no default epWeights preset", source)
	}
	presets, err := os.ReadFile(filepath.Join(dir, "presets.ts"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?s)export const ` + string(m[1]) + ` = .*?\[Stat\.StatHitRating\]:\s*([\d.]+)`)
	p := re.FindSubmatch(presets)
	if p == nil {
		t.Fatalf("%s: preset %s has no HitRating EP", source, m[1])
	}
	v, _ := strconv.ParseFloat(string(p[1]), 64)
	return v * 10
}

// nums: "8, 27" or "0.57 * Mechanics.HIT_RATING_PER_HIT_PERCENT, 0" as numbers (the rating factor is 10).
func nums(t *testing.T, s string) []float64 {
	t.Helper()
	var out []float64
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		f := 1.0
		if strings.Contains(part, "HIT_RATING_PER_HIT_PERCENT") {
			part = strings.TrimSpace(strings.Split(part, "*")[0])
			f = 10
		}
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		out = append(out, v*f)
	}
	return out
}

func same(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-9 {
			return false
		}
	}
	return true
}
