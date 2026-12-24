// Package ep: each spec's stat weights (EP) from upstream's StatWeights API (proto/api.proto StatWeightsRequest,
// sim/core/api.go StatWeights) on the run's reference profile wearing upstream's own preset gear for the spec
// (prepped#271 Phase 1). The stats weighed and the reference stat are upstream's spec.ts epStats, epPseudoStats
// and epReferenceStat at the pinned tag; DPS specs weigh DPS, tanks TMI (over Stamina: Reference).
// Prepped receives the EP with each run (emit's ep, epStdev, epGear) and does not use it yet.
package ep

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
	"google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

// The metrics a run weighs.
const (
	DPS = "dps"
	TMI = "tmi"
	// TPS: a tank's threat, read from its TMI run (upstream measures every metric in one run). Not a run's own metric.
	TPS = "tps"
)

// Weigh: what a spec weighs, from its spec.ts.
type Weigh struct {
	Stats     []proto.Stat
	Pseudo    []proto.PseudoStat
	Reference proto.Stat
}

var (
	epStats  = regexp.MustCompile(`(?s)\bepStats:\s*\[(.*?)\]`)
	epPseudo = regexp.MustCompile(`(?s)\bepPseudoStats:\s*\[(.*?)\]`)
	epRef    = regexp.MustCompile(`\bepReferenceStat:\s*Stat\.(Stat\w+)`)
	statRef  = regexp.MustCompile(`\bStat\.(Stat\w+)`)
	pseudoRe = regexp.MustCompile(`\bPseudoStat\.(PseudoStat\w+)`)
)

// ParseWeigh: a spec.ts's epStats, epPseudoStats (none when it has no list) and epReferenceStat. A name upstream's
// proto doesn't have, or a missing epStats or reference, is an error: a renamed field would otherwise weigh nothing.
func ParseWeigh(src string) (Weigh, error) {
	var w Weigh
	m := epStats.FindStringSubmatch(src)
	if m == nil {
		return w, fmt.Errorf("no epStats")
	}
	for _, s := range statRef.FindAllStringSubmatch(m[1], -1) {
		v, ok := proto.Stat_value[s[1]]
		if !ok {
			return w, fmt.Errorf("epStats: unknown stat %s", s[1])
		}
		w.Stats = append(w.Stats, proto.Stat(v))
	}
	if len(w.Stats) == 0 {
		return w, fmt.Errorf("epStats is empty")
	}
	if m := epPseudo.FindStringSubmatch(src); m != nil {
		for _, s := range pseudoRe.FindAllStringSubmatch(m[1], -1) {
			v, ok := proto.PseudoStat_value[s[1]]
			if !ok {
				return w, fmt.Errorf("epPseudoStats: unknown pseudo stat %s", s[1])
			}
			w.Pseudo = append(w.Pseudo, proto.PseudoStat(v))
		}
	}
	r := epRef.FindStringSubmatch(src)
	if r == nil {
		return w, fmt.Errorf("no epReferenceStat")
	}
	v, ok := proto.Stat_value[r[1]]
	if !ok {
		return w, fmt.Errorf("epReferenceStat: unknown stat %s", r[1])
	}
	w.Reference = proto.Stat(v)
	return w, nil
}

// ReadWeigh: ParseWeigh of ui/specs/<source>/spec.ts in the upstream checkout.
func ReadWeigh(upstream, source string) (Weigh, error) {
	b, err := os.ReadFile(filepath.Join(upstream, "ui", "specs", source, "spec.ts"))
	if err != nil {
		return Weigh{}, err
	}
	w, err := ParseWeigh(string(b))
	if err != nil {
		return w, fmt.Errorf("%s/spec.ts: %w", source, err)
	}
	return w, nil
}

// LoadGear: the equipment in an upstream file (Spec.Gear): a .gear.siml or .gear.json set, or a full .siml or
// .build.json setup's player equipment. None is an error.
func LoadGear(upstream, path string) (*proto.EquipmentSpec, error) {
	full := filepath.Join(upstream, path)
	var gear *proto.EquipmentSpec
	switch {
	case strings.HasSuffix(path, ".gear.json"):
		b, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		gear = &proto.EquipmentSpec{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, gear); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	case strings.HasSuffix(path, ".build.json"):
		b, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		s := &proto.IndividualSimSettings{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		gear = s.GetPlayer().GetEquipment()
	case strings.HasSuffix(path, ".siml"):
		f, err := siml.ReadFile(full)
		if err != nil {
			return nil, err
		}
		gear = f.Equipment()
	default:
		return nil, fmt.Errorf("%s: not a gear file upstream writes (.gear.siml, .gear.json, .siml or .build.json)", path)
	}
	n := 0
	for _, it := range gear.GetItems() {
		if it.GetId() != 0 {
			n++
		}
	}
	if n == 0 {
		return nil, fmt.Errorf("%s: no equipment", path)
	}
	return googleProto.Clone(gear).(*proto.EquipmentSpec), nil
}

// Base: the reference request (profile.Build: the spec map's player in the reference raid and fight, at seed) wearing
// gear, with the run's consumable plan fitted to its weapons as the runs fit it (profile.Consumes).
func Base(player *proto.Player, gear *proto.EquipmentSpec, cons []profile.Consumable, seed int64) (*proto.RaidSimRequest, error) {
	req, err := profile.Build(player, nil, nil, seed)
	if err != nil {
		return nil, err
	}
	p := req.Raid.Parties[0].Players[0]
	p.Equipment = googleProto.Clone(gear).(*proto.EquipmentSpec)
	items := p.Equipment.GetItems()
	hand := func(slot proto.ItemSlot) int32 {
		if int(slot) < len(items) {
			return items[slot].GetId()
		}
		return 0
	}
	p.Consumables, _ = profile.Consumes(cons, hand(proto.ItemSlot_ItemSlotMainHand), hand(proto.ItemSlot_ItemSlotOffHand))
	return req, nil
}

// Request: the StatWeights request for base (Base, then a tank profile's Apply for a tank) weighing w, every lane
// at iterations (split above and below the baseline by upstream). A TMI run also weighs Stamina, which TMI
// EP is divided by.
func Request(base *proto.RaidSimRequest, w Weigh, metric string, iterations int32) (*proto.StatWeightsRequest, error) {
	switch metric {
	case DPS, TMI:
	default:
		return nil, fmt.Errorf("metric %q: dps or tmi", metric)
	}
	if iterations < 2 {
		return nil, fmt.Errorf("iterations %d: at least 2 (half run above the baseline, half below)", iterations)
	}
	req := googleProto.Clone(base).(*proto.RaidSimRequest)
	party := req.Raid.Parties[0]
	statsList := append([]proto.Stat(nil), w.Stats...)
	if metric == TMI && !containsStat(statsList, proto.Stat_StatStamina) {
		statsList = append(statsList, proto.Stat_StatStamina)
	}
	opts := req.SimOptions
	opts.Iterations = iterations
	// IsTest caps the sim at 3 workers; stat weights turn labeled RNG on themselves.
	opts.IsTest = false
	opts.Precision = nil
	return &proto.StatWeightsRequest{
		Player:             party.Players[0],
		RaidBuffs:          req.Raid.Buffs,
		PartyBuffs:         party.Buffs,
		Debuffs:            req.Raid.Debuffs,
		Encounter:          req.Encounter,
		SimOptions:         opts,
		Tanks:              req.Raid.Tanks,
		StatsToWeigh:       statsList,
		PseudoStatsToWeigh: append([]proto.PseudoStat(nil), w.Pseudo...),
		EpReferenceStat:    w.Reference,
		HpsReferenceStat:   w.Reference,
	}, nil
}

func containsStat(list []proto.Stat, s proto.Stat) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// File: what cmd/ep writes and the run reads (prepped-sim -ep) to emit with its rankings.
type File struct {
	Spec       string `json:"spec"`
	Upstream   string `json:"upstream"` // the upstream checkout's tag
	Gear       string `json:"gear"`     // Spec.Gear
	Metric     string `json:"metric"`   // DPS or TMI
	Reference  string `json:"reference"`
	Iterations int32  `json:"iterations"`
	Seed       int64  `json:"seed"`
	EP         Values `json:"ep"`
	Stdev      Values `json:"stdev"`
	// Weight: what 1 EP is worth in the metric (PointWorth), which puts a worth (package worth) in EP points.
	Weight float64 `json:"weight,omitempty"`
	// Threat: a tank's TPS weights from the same runs, over the spec.ts reference stat; nil for DPS specs.
	Threat *Threat `json:"threat,omitempty"`
	Preset string  `json:"preset,omitempty"` // the preset the drift check compared against; empty: none
	// Drift: the stats more than the tolerance from Preset (owner 2026-12-14: a recorded warning, not a block);
	// empty when none.
	Drift map[string]DriftValue `json:"drift,omitempty"`
}

// Threat: a tank's threat EP beside its TMI EP. TMI alone reads 0 for the stats that only make threat (Strength, attack
// power, weapon DPS).
type Threat struct {
	Reference string  `json:"reference"`
	EP        Values  `json:"ep"`
	Stdev     Values  `json:"stdev"`
	Weight    float64 `json:"weight,omitempty"` // as File.Weight, in TPS
}

// DriftValue: one stat past the drift check's tolerance: our EP and upstream's preset EP, both over the same
// reference stat, and how far ours is from upstream's in percent of upstream's.
type DriftValue struct {
	Ours     float64 `json:"ours"`
	Upstream float64 `json:"upstream"`
	Pct      float64 `json:"pct"`
}

// Warnings: the drift check's misses as the warnings a run records (File.Drift); nil for none.
func Warnings(misses []Miss) map[string]DriftValue {
	if len(misses) == 0 {
		return nil
	}
	out := map[string]DriftValue{}
	for _, m := range misses {
		out[m.Stat] = DriftValue{Ours: m.Got, Upstream: m.Preset, Pct: 100 * m.Off}
	}
	return out
}

// Values: EP by upstream proto name (StatStrength, PseudoStatMainHandDps).
type Values map[string]float64

// Reference: the stat a metric's EP is divided by: the spec's for DPS and TPS, Stamina for TMI, as upstream's Protection Warrior
// presets have it (warrior/protection ep_test.go: "TMI weights (Stamina = 1)"). Not Armor, upstream's DTPSReferenceStat:
// against Umbrinoth a point of Armor takes too little off a bear's TMI to be told from noise, and every EP is divided
// by the reference.
func Reference(w Weigh, metric string) proto.Stat {
	if metric == TMI {
		return proto.Stat_StatStamina
	}
	return w.Reference
}

// MaxReferenceError: the largest standard error the reference's weight may have, as a share of the weight. Every EP is
// divided by it, so its error is an error in all of them that their own standard errors don't show.
const MaxReferenceError = 0.1

// FromResult: each weighed stat's EP in metric and that EP's standard error: its weight over the reference stat's,
// signed, so a stat that costs DPS (or adds TMI) reads negative (upstream's own EpValues drop the sign); the error is
// upstream's WeightsStdev, the stdev of one iteration's paired difference, over the square root of the stat's paired
// samples (SampleCounts), over the reference's weight. Fails closed: an error result, a dropped metric, a reference
// weight of 0 (or one that moves the metric the wrong way: less DPS, more TMI, or one whose standard error is over
// MaxReferenceError of it), a weight with no samples behind it, or
// a value that isn't a number.
func FromResult(res *proto.StatWeightsResult, w Weigh, metric string) (Values, Values, error) {
	if res == nil {
		return nil, nil, fmt.Errorf("no result")
	}
	if res.GetError() != nil {
		return nil, nil, fmt.Errorf("stat weights: %s", res.GetError().GetMessage())
	}
	if len(res.GetDroppedMetrics()) > 0 {
		return nil, nil, fmt.Errorf("stat weights dropped %v: the reference weight could not be told from 0", res.GetDroppedMetrics())
	}
	values := res.GetDps()
	switch metric {
	case TMI:
		values = res.GetTmi()
	case TPS:
		values = res.GetTps()
	}
	weights, stdev, samples := values.GetWeights(), values.GetWeightsStdev(), res.GetSampleCounts()
	ref := Reference(w, metric)
	refW := at(weights.GetStats(), int(ref))
	switch {
	case math.IsNaN(refW) || refW == 0:
		return nil, nil, fmt.Errorf("reference %s has weight %v", ref, refW)
	case metric != TMI && refW < 0:
		return nil, nil, fmt.Errorf("reference %s costs %s (%v per point)", ref, strings.ToUpper(metric), refW)
	case metric == TMI && refW > 0:
		return nil, nil, fmt.Errorf("reference %s adds TMI (%v per point)", ref, refW)
	}
	if n := at(samples.GetStats(), int(ref)); n > 0 {
		if e := at(stdev.GetStats(), int(ref)) / math.Sqrt(n) / math.Abs(refW); !(e <= MaxReferenceError) {
			return nil, nil, fmt.Errorf("reference %s is noise: %v per point ± %.0f%%, over %.0f%%", ref, refW, 100*e, 100*MaxReferenceError)
		}
	}
	ep, sd := Values{}, Values{}
	add := func(name string, wt, s, n float64) error {
		var se float64
		switch {
		case n > 0:
			se = s / math.Sqrt(n)
		case wt != 0:
			return fmt.Errorf("%s: weight %v from no samples", name, wt)
		}
		e, d := wt/refW, se/math.Abs(refW)
		if math.IsNaN(e) || math.IsInf(e, 0) || math.IsNaN(d) || math.IsInf(d, 0) || d < 0 {
			return fmt.Errorf("%s: EP %v ± %v", name, e, d)
		}
		if e == 0 {
			e = 0 // not -0: nothing over a negative (TMI) reference
		}
		ep[name], sd[name] = e, d
		return nil
	}
	seen := map[proto.Stat]bool{}
	for _, s := range append(append([]proto.Stat(nil), w.Stats...), ref) {
		if seen[s] {
			continue
		}
		seen[s] = true
		if err := add(s.String(), at(weights.GetStats(), int(s)), at(stdev.GetStats(), int(s)), at(samples.GetStats(), int(s))); err != nil {
			return nil, nil, err
		}
	}
	for _, s := range w.Pseudo {
		if err := add(s.String(), at(weights.GetPseudoStats(), int(s)), at(stdev.GetPseudoStats(), int(s)), at(samples.GetPseudoStats(), int(s))); err != nil {
			return nil, nil, err
		}
	}
	return ep, sd, nil
}

// PointWorth: how much of metric one point of its reference stat gives in res, which FromResult divided by: DPS or TPS
// more, or TMI less, in upstream's own units.
func PointWorth(res *proto.StatWeightsResult, w Weigh, metric string) float64 {
	values := res.GetDps()
	switch metric {
	case TMI:
		values = res.GetTmi()
	case TPS:
		values = res.GetTps()
	}
	return math.Abs(at(values.GetWeights().GetStats(), int(Reference(w, metric))))
}

func at(xs []float64, i int) float64 {
	if i < 0 || i >= len(xs) {
		return 0
	}
	return xs[i]
}

// Drift check (prepped#271): upstream's preset EP for the spec, as its presets.ts (or feral_ep.ts) writes it.

var (
	presetEntry = regexp.MustCompile(`\[(Stat|PseudoStat)\.((?:Stat|PseudoStat)\w+)\]:\s*(-?[0-9.]+(?:[eE]-?[0-9]+)?)`)
)

// ParsePreset: the EP map export name builds: the first Stats.fromMap( after `export const <name> =`, up to its
// closing parenthesis. A preset with no entries, or a name upstream's proto doesn't have, is an error.
func ParsePreset(src, name string) (Values, error) {
	decl := regexp.MustCompile(`export const ` + regexp.QuoteMeta(name) + `\s*=`)
	loc := decl.FindStringIndex(src)
	if loc == nil {
		return nil, fmt.Errorf("no export const %s", name)
	}
	rest := src[loc[1]:]
	start := strings.Index(rest, "Stats.fromMap(")
	if start < 0 {
		return nil, fmt.Errorf("%s: no Stats.fromMap", name)
	}
	if next := strings.Index(rest, "export const "); next >= 0 && next < start {
		return nil, fmt.Errorf("%s: no Stats.fromMap of its own (it is built from other presets)", name)
	}
	body := rest[start+len("Stats.fromMap("):]
	depth := 1
	end := -1
	for i, c := range body {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, fmt.Errorf("%s: Stats.fromMap( not closed", name)
	}
	out := Values{}
	for _, m := range presetEntry.FindAllStringSubmatch(body[:end], -1) {
		var ok bool
		if m[1] == "Stat" {
			_, ok = proto.Stat_value[m[2]]
		} else {
			_, ok = proto.PseudoStat_value[m[2]]
		}
		if !ok {
			return nil, fmt.Errorf("%s: unknown %s %s", name, m[1], m[2])
		}
		v, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", name, m[2], err)
		}
		out[m[2]] = v
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no entries", name)
	}
	return out, nil
}

// ReadPreset: ParsePreset of "<file under ui/specs>:<export name>" (Spec.Preset) in the upstream checkout.
func ReadPreset(upstream, preset string) (Values, error) {
	file, name, ok := strings.Cut(preset, ":")
	if !ok || file == "" || name == "" {
		return nil, fmt.Errorf("preset %q: want <file>:<export name>", preset)
	}
	b, err := os.ReadFile(filepath.Join(upstream, "ui", "specs", file))
	if err != nil {
		return nil, err
	}
	v, err := ParsePreset(string(b), name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return v, nil
}

// The drift check's rules.
const (
	// Tolerance: how far a stat's EP may be from the preset's, as a share of the preset's (prepped#271: ±15%).
	Tolerance = 0.15
	// MinShare: stats the preset values under this share of its reference stat are not compared: their EP is mostly
	// noise and the preset's two-decimal rounding.
	MinShare = 0.1
)

// notCompared: stats whose EP depends on how far the gear is from a cap, which upstream's presets measure below the
// cap (hunter/dps presets.ts: "hit is measured with 20 hit rating taken off") and the reference gear may be at or past
// it. Prepped takes hit caps from the run's hit (caps).
var notCompared = map[string]bool{
	"StatHitRating": true, "StatExpertiseRating": true, "StatSpellPiercing": true,
	"PseudoStatMeleeHitPercent": true, "PseudoStatSpellHitPercent": true, "PseudoStatRangedHitPercent": true,
	"PseudoStatSchoolHitPercentArcane": true, "PseudoStatSchoolHitPercentFire": true, "PseudoStatSchoolHitPercentFrost": true,
	"PseudoStatSchoolHitPercentHoly": true, "PseudoStatSchoolHitPercentNature": true, "PseudoStatSchoolHitPercentShadow": true,
}

// Miss: one stat out of tolerance.
type Miss struct {
	Stat        string
	Got, Preset float64 // both over their own reference stat
	Off         float64 // (Got - Preset) / |Preset|
}

// Drift: the stats where got's EP over its reference stat is more than tol (a share) from preset's over the same
// stat. Compared: every stat the preset values at MinShare of its reference or more, but hit, expertise and spell
// penetration (notCompared), and those got doesn't weigh. The preset must value the reference stat, and at least one
// other stat must be compared.
func Drift(got, preset Values, ref string, tol float64) ([]Miss, error) {
	gRef, pRef := got[ref], preset[ref]
	if gRef == 0 || math.IsNaN(gRef) {
		return nil, fmt.Errorf("our EP has no %s", ref)
	}
	if pRef == 0 || math.IsNaN(pRef) {
		return nil, fmt.Errorf("the preset has no %s", ref)
	}
	var names []string
	for k := range preset {
		names = append(names, k)
	}
	sort.Strings(names)
	var misses []Miss
	compared := 0
	for _, k := range names {
		p := preset[k] / pRef
		if notCompared[k] || k == ref || math.Abs(p) < MinShare {
			continue
		}
		g, ok := got[k]
		if !ok {
			continue // a stat the spec's epStats don't weigh (Cat's preset values MP5)
		}
		compared++
		g /= gRef
		off := (g - p) / math.Abs(p)
		if math.Abs(off) > tol {
			misses = append(misses, Miss{Stat: k, Got: g, Preset: p, Off: off})
		}
	}
	if compared == 0 {
		return nil, fmt.Errorf("the preset has no stat to compare besides %s", ref)
	}
	return misses, nil
}
