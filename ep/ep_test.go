package ep_test

import (
	"math"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

// catSpecTs: druid/feralcat/spec.ts's EP lines at v1.0.57, with the lines around them.
const catSpecTs = `
	epRatios: [Presets.DefaultEp.getStat(Stat.StatStrength), 0, 0, 0, 0, 0],
	consumableStats: [Stat.StatHasteRating, Stat.StatMana],
	// Stats used to compute EP.
	epStats: [
		Stat.StatStrength,
		Stat.StatAgility,
		Stat.StatAttackPower,
		Stat.StatPhysicalDamage,
		Stat.StatHitRating,
		Stat.StatExpertiseRating,
		Stat.StatCritRating,
		Stat.StatHasteRating,
		Stat.StatArmorPenetration,
	],
	epPseudoStats: [PseudoStat.PseudoStatMainHandDps, PseudoStat.PseudoStatFeralCombatSkill],
	epReferenceStat: Stat.StatStrength,
	displayStats: UnitStat.createDisplayStatArray([Stat.StatHealth], [PseudoStat.PseudoStatMeleeHitPercent]),
`

func TestParseWeighReadsTheSpecsEPLists(t *testing.T) {
	w, err := ep.ParseWeigh(catSpecTs)
	if err != nil {
		t.Fatal(err)
	}
	want := []proto.Stat{proto.Stat_StatStrength, proto.Stat_StatAgility, proto.Stat_StatAttackPower, proto.Stat_StatPhysicalDamage,
		proto.Stat_StatHitRating, proto.Stat_StatExpertiseRating, proto.Stat_StatCritRating, proto.Stat_StatHasteRating,
		proto.Stat_StatArmorPenetration}
	if len(w.Stats) != len(want) {
		t.Fatalf("stats %v, want %v", w.Stats, want)
	}
	for i := range want {
		if w.Stats[i] != want[i] {
			t.Errorf("stat %d: %v, want %v", i, w.Stats[i], want[i])
		}
	}
	if len(w.Pseudo) != 2 || w.Pseudo[0] != proto.PseudoStat_PseudoStatMainHandDps || w.Pseudo[1] != proto.PseudoStat_PseudoStatFeralCombatSkill {
		t.Errorf("pseudo stats %v", w.Pseudo)
	}
	if w.Reference != proto.Stat_StatStrength {
		t.Errorf("reference %v, want Strength", w.Reference)
	}
}

func TestParseWeighFailsClosed(t *testing.T) {
	for name, src := range map[string]string{
		"no epStats":       `epReferenceStat: Stat.StatStrength,`,
		"empty epStats":    `epStats: [], epReferenceStat: Stat.StatStrength,`,
		"unknown stat":     `epStats: [Stat.StatStrength, Stat.StatMojo], epReferenceStat: Stat.StatStrength,`,
		"unknown pseudo":   `epStats: [Stat.StatStrength], epPseudoStats: [PseudoStat.PseudoStatMojo], epReferenceStat: Stat.StatStrength,`,
		"no reference":     `epStats: [Stat.StatStrength],`,
		"unknown referece": `epStats: [Stat.StatStrength], epReferenceStat: Stat.StatMojo,`,
	} {
		if _, err := ep.ParseWeigh(src); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	// A spec with no epPseudoStats (warlock/dps) weighs none.
	w, err := ep.ParseWeigh(`epStats: [Stat.StatSpellDamage], epReferenceStat: Stat.StatSpellDamage,`)
	if err != nil || len(w.Pseudo) != 0 {
		t.Errorf("no epPseudoStats: %v, %v", w.Pseudo, err)
	}
}

func base() *proto.RaidSimRequest {
	return &proto.RaidSimRequest{
		Raid: &proto.Raid{
			Parties: []*proto.Party{{Players: []*proto.Player{{Name: "Cat", Class: proto.Class_ClassDruid}},
				Buffs: &proto.PartyBuffs{ManaSpringTotem: proto.TristateEffect_TristateEffectRegular}}},
			Buffs:   &proto.RaidBuffs{MarkOfTheWild: true},
			Debuffs: &proto.Debuffs{FaerieFire: true},
			Tanks:   []*proto.UnitReference{{Type: proto.UnitReference_Player, Index: 0}},
		},
		Encounter:  &proto.Encounter{Duration: 300},
		SimOptions: &proto.SimOptions{RandomSeed: 7, IsTest: true, Precision: &proto.SimPrecision{TargetErrorPct: 0.2}},
	}
}

func TestRequestWeighsTheSpecsStatsInTheReferenceProfile(t *testing.T) {
	w, _ := ep.ParseWeigh(catSpecTs)
	b := base()
	req, err := ep.Request(b, w, ep.DPS, 12500)
	if err != nil {
		t.Fatal(err)
	}
	if req.Player.GetName() != "Cat" || !req.RaidBuffs.GetMarkOfTheWild() || !req.Debuffs.GetFaerieFire() ||
		req.PartyBuffs.GetManaSpringTotem() != proto.TristateEffect_TristateEffectRegular || req.Encounter.GetDuration() != 300 {
		t.Errorf("the request is not the reference profile's: %v", req)
	}
	if len(req.Tanks) != 1 {
		t.Errorf("tanks %v: the profile's", req.Tanks)
	}
	if len(req.StatsToWeigh) != len(w.Stats) || len(req.PseudoStatsToWeigh) != 2 {
		t.Errorf("weighs %v %v, want spec.ts's", req.StatsToWeigh, req.PseudoStatsToWeigh)
	}
	if req.EpReferenceStat != proto.Stat_StatStrength || req.HpsReferenceStat != proto.Stat_StatStrength {
		t.Errorf("reference %v / %v, want Strength", req.EpReferenceStat, req.HpsReferenceStat)
	}
	o := req.SimOptions
	if o.Iterations != 12500 || o.IsTest || o.Precision != nil || o.RandomSeed != 7 {
		t.Errorf("sim options %v: want 12500 iterations, the seed, no test cap, no precision", o)
	}
	// The base request is the caller's: left as it was.
	if !b.SimOptions.IsTest || b.SimOptions.Precision == nil {
		t.Errorf("Request changed its base request")
	}
}

func TestATMIRequestAlsoWeighsStaminaOnce(t *testing.T) {
	w, _ := ep.ParseWeigh(catSpecTs)
	req, err := ep.Request(base(), w, ep.TMI, 100)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(req.StatsToWeigh, proto.Stat_StatStamina); n != 1 {
		t.Errorf("Stamina weighed %d times, want 1", n)
	}
	w.Stats = append(w.Stats, proto.Stat_StatStamina)
	req, _ = ep.Request(base(), w, ep.TMI, 100)
	if n := count(req.StatsToWeigh, proto.Stat_StatStamina); n != 1 {
		t.Errorf("Stamina already weighed: listed %d times, want 1", n)
	}
	if ep.Reference(w, ep.TMI) != proto.Stat_StatStamina || ep.Reference(w, ep.DPS) != proto.Stat_StatStrength {
		t.Errorf("reference: TMI's is Stamina, DPS's the spec's")
	}
}

func TestRequestRefusesAnUnknownMetricOrTooFewIterations(t *testing.T) {
	w, _ := ep.ParseWeigh(catSpecTs)
	if _, err := ep.Request(base(), w, "hps", 100); err == nil {
		t.Error("metric hps accepted")
	}
	if _, err := ep.Request(base(), w, ep.DPS, 1); err == nil {
		t.Error("1 iteration accepted")
	}
}

func count(list []proto.Stat, s proto.Stat) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

// result: a StatWeightsResult with DPS weights (and their per-iteration stdevs) for the given stats and pseudo stats,
// each from 100 paired samples.
func result(st map[proto.Stat][2]float64, ps map[proto.PseudoStat][2]float64) *proto.StatWeightsResult {
	v := func() *proto.StatWeightValues {
		return &proto.StatWeightValues{
			Weights:      &proto.UnitStats{Stats: make([]float64, stats.ProtoStatsLen), PseudoStats: make([]float64, stats.PseudoStatsLen)},
			WeightsStdev: &proto.UnitStats{Stats: make([]float64, stats.ProtoStatsLen), PseudoStats: make([]float64, stats.PseudoStatsLen)},
		}
	}
	r := &proto.StatWeightsResult{Dps: v(), Tmi: v(),
		SampleCounts: &proto.UnitStats{Stats: make([]float64, stats.ProtoStatsLen), PseudoStats: make([]float64, stats.PseudoStatsLen)}}
	for i := range r.SampleCounts.Stats {
		r.SampleCounts.Stats[i] = 100
	}
	for i := range r.SampleCounts.PseudoStats {
		r.SampleCounts.PseudoStats[i] = 100
	}
	for s, x := range st {
		r.Dps.Weights.Stats[s], r.Dps.WeightsStdev.Stats[s] = x[0], x[1]
	}
	for s, x := range ps {
		r.Dps.Weights.PseudoStats[s], r.Dps.WeightsStdev.PseudoStats[s] = x[0], x[1]
	}
	return r
}

func TestFromResultIsEachWeightOverTheReferencesSigned(t *testing.T) {
	w := ep.Weigh{Stats: []proto.Stat{proto.Stat_StatAgility, proto.Stat_StatIntellect}, Pseudo: []proto.PseudoStat{proto.PseudoStat_PseudoStatMainHandDps},
		Reference: proto.Stat_StatStrength}
	res := result(map[proto.Stat][2]float64{
		proto.Stat_StatStrength:  {2, 0.1},
		proto.Stat_StatAgility:   {3, 0.2},
		proto.Stat_StatIntellect: {-0.5, 0.4}, // costs DPS: stays negative
	}, map[proto.PseudoStat][2]float64{proto.PseudoStat_PseudoStatMainHandDps: {4, 1}})
	got, sd, err := ep.FromResult(res, w, ep.DPS)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]float64{"StatStrength": 1, "StatAgility": 1.5, "StatIntellect": -0.25, "PseudoStatMainHandDps": 2} {
		if math.Abs(got[k]-want) > 1e-12 {
			t.Errorf("EP %s = %v, want %v", k, got[k], want)
		}
	}
	// The standard error: the per-iteration stdev over the root of the 100 samples, over the reference's weight.
	for k, want := range map[string]float64{"StatStrength": 0.005, "StatAgility": 0.01, "StatIntellect": 0.02, "PseudoStatMainHandDps": 0.05} {
		if math.Abs(sd[k]-want) > 1e-12 {
			t.Errorf("stdev %s = %v, want %v", k, sd[k], want)
		}
	}
	if p := ep.PointWorth(res, w, ep.DPS); p != 2 {
		t.Errorf("a point is worth %v DPS, want 2", p)
	}
	if len(got) != 4 {
		t.Errorf("%d EPs, want the 3 weighed stats and the reference: %v", len(got), got)
	}
}

// Every stat's EP is its own weight: each index of upstream's arrays holds a different weight, and each name reads the
// one at its proto number. (Protection Paladin's Agility and BlockValue EP once printed the same 3.2344.)
func TestEachNameReadsItsOwnWeight(t *testing.T) {
	res := result(nil, nil)
	for i := range res.Tmi.Weights.Stats {
		res.Tmi.Weights.Stats[i] = -float64(i + 1)
	}
	for i := range res.Tmi.Weights.PseudoStats {
		res.Tmi.Weights.PseudoStats[i] = -float64(1000 + i)
	}
	w := ep.Weigh{Reference: proto.Stat_StatStrength}
	for i := range res.Tmi.Weights.Stats {
		w.Stats = append(w.Stats, proto.Stat(i))
	}
	for i := range res.Tmi.Weights.PseudoStats {
		w.Pseudo = append(w.Pseudo, proto.PseudoStat(i))
	}
	got, _, err := ep.FromResult(res, w, ep.TMI)
	if err != nil {
		t.Fatal(err)
	}
	ref := float64(proto.Stat_StatStamina + 1)
	if p := ep.PointWorth(res, w, ep.TMI); p != ref {
		t.Errorf("a point takes %v TMI off, want %v", p, ref)
	}
	seen := map[float64]string{}
	check := func(name string, want float64) {
		if math.Abs(got[name]-want/ref) > 1e-12 {
			t.Errorf("%s = %v, want %v", name, got[name], want/ref)
		}
		if other := seen[got[name]]; other != "" {
			t.Errorf("%s and %s read the same weight %v", name, other, got[name])
		}
		seen[got[name]] = name
	}
	for i := range res.Tmi.Weights.Stats {
		check(proto.Stat_name[int32(i)], float64(i+1))
	}
	for i := range res.Tmi.Weights.PseudoStats {
		check(proto.PseudoStat_name[int32(i)], float64(1000+i))
	}
	if len(got) < 60 {
		t.Errorf("only %d stats checked", len(got))
	}
}

// A stat that does nothing for the metric reads 0, not -0 (0 over a negative TMI reference).
func TestAStatWorthNothingReadsZero(t *testing.T) {
	res := result(nil, nil)
	res.Tmi.Weights.Stats[proto.Stat_StatStamina] = -0.05
	got, _, err := ep.FromResult(res, ep.Weigh{Stats: []proto.Stat{proto.Stat_StatStrength}, Reference: proto.Stat_StatStrength}, ep.TMI)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got["StatStrength"]; !ok || v != 0 || math.Signbit(v) {
		t.Errorf("Strength %v (there %v), want 0", v, ok)
	}
}

// TMI: lower is better, so a stat that takes damage off has a negative weight, as Stamina does; its EP is positive.
func TestTMIEPIsOverStamina(t *testing.T) {
	w := ep.Weigh{Stats: []proto.Stat{proto.Stat_StatArmor, proto.Stat_StatStrength}, Reference: proto.Stat_StatStrength}
	res := result(nil, nil)
	res.Tmi.Weights.Stats[proto.Stat_StatArmor] = -0.01
	res.Tmi.Weights.Stats[proto.Stat_StatStamina] = -0.05
	res.Tmi.Weights.Stats[proto.Stat_StatStrength] = 0.001
	got, _, err := ep.FromResult(res, w, ep.TMI)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got["StatStamina"]-1) > 1e-12 || math.Abs(got["StatArmor"]-0.2) > 1e-12 || math.Abs(got["StatStrength"]+0.02) > 1e-12 {
		t.Errorf("TMI EP %v: want Stamina 1, Armor 0.2, Strength -0.02", got)
	}
}

// A tank's threat EP comes from the same runs: TPS over the spec's reference stat, beside TMI's.
func TestThreatEPIsTPSOverTheSpecsReference(t *testing.T) {
	w := ep.Weigh{Stats: []proto.Stat{proto.Stat_StatStamina, proto.Stat_StatAgility}, Reference: proto.Stat_StatStrength}
	res := result(nil, nil)
	res.Tps = &proto.StatWeightValues{
		Weights:      &proto.UnitStats{Stats: make([]float64, stats.ProtoStatsLen), PseudoStats: make([]float64, stats.PseudoStatsLen)},
		WeightsStdev: &proto.UnitStats{Stats: make([]float64, stats.ProtoStatsLen), PseudoStats: make([]float64, stats.PseudoStatsLen)},
	}
	res.Tps.Weights.Stats[proto.Stat_StatStrength] = 2
	res.Tps.Weights.Stats[proto.Stat_StatAgility] = 3
	got, _, err := ep.FromResult(res, w, ep.TPS)
	if err != nil {
		t.Fatal(err)
	}
	if got["StatStrength"] != 1 || got["StatAgility"] != 1.5 || got["StatStamina"] != 0 || len(got) != 3 {
		t.Errorf("threat EP %v: want Strength 1, Agility 1.5, Stamina 0", got)
	}
	res.Tps.Weights.Stats[proto.Stat_StatStrength] = -2
	if _, _, err := ep.FromResult(res, w, ep.TPS); err == nil {
		t.Error("a reference that costs threat accepted")
	}
}

func TestFromResultFailsClosed(t *testing.T) {
	w := ep.Weigh{Stats: []proto.Stat{proto.Stat_StatAgility}, Reference: proto.Stat_StatStrength}
	ok := func() *proto.StatWeightsResult {
		return result(map[proto.Stat][2]float64{proto.Stat_StatStrength: {2, 0.1}, proto.Stat_StatAgility: {3, 0.2}}, nil)
	}
	if _, _, err := ep.FromResult(ok(), w, ep.DPS); err != nil {
		t.Fatalf("a good result fails: %v", err)
	}
	cases := map[string]func(*proto.StatWeightsResult){
		"error":               func(r *proto.StatWeightsResult) { r.Error = &proto.ErrorOutcome{Message: "boom"} },
		"dropped metric":      func(r *proto.StatWeightsResult) { r.DroppedMetrics = []proto.StatWeightsTargetMetric{0} },
		"reference weight 0":  func(r *proto.StatWeightsResult) { r.Dps.Weights.Stats[proto.Stat_StatStrength] = 0 },
		"reference costs DPS": func(r *proto.StatWeightsResult) { r.Dps.Weights.Stats[proto.Stat_StatStrength] = -2 },
		// 100 samples: a standard error of 0.3 on a weight of 2, 15%.
		"reference is noise":       func(r *proto.StatWeightsResult) { r.Dps.WeightsStdev.Stats[proto.Stat_StatStrength] = 3 },
		"not a number":             func(r *proto.StatWeightsResult) { r.Dps.Weights.Stats[proto.Stat_StatAgility] = math.NaN() },
		"no weights at all (nil)":  func(r *proto.StatWeightsResult) { r.Dps = nil },
		"a weight from no samples": func(r *proto.StatWeightsResult) { r.SampleCounts.Stats[proto.Stat_StatAgility] = 0 },
	}
	for name, breakIt := range cases {
		r := ok()
		breakIt(r)
		if _, _, err := ep.FromResult(r, w, ep.DPS); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, err := ep.FromResult(nil, w, ep.DPS); err == nil {
		t.Error("nil result accepted")
	}
	r := ok()
	r.Tmi.Weights.Stats[proto.Stat_StatStamina] = 0.5 // Stamina adding TMI
	if _, _, err := ep.FromResult(r, w, ep.TMI); err == nil {
		t.Error("TMI: Stamina adding TMI accepted")
	}
}

// feralEpTs: druid/feral_ep.ts at v1.0.57 (its numbers; comments cut).
const feralEpTs = `
import { PseudoStat, Stat } from '@generated/proto/common';
export const CatEp = Stats.fromMap(
	{
		[Stat.StatStrength]: 0.59774328235395635,
		[Stat.StatAgility]: 0.67739837324518826,
		[Stat.StatIntellect]: 0.051207546726651565,
		[Stat.StatSpirit]: 0.021392051970248963,
		[Stat.StatAttackPower]: 0.24484098279105812,
		[Stat.StatHitRating]: 0.57506783459257915,
		[Stat.StatCritRating]: 0.53029331437688609,
		[Stat.StatHasteRating]: 0.20705187119677856,
		[Stat.StatArmorPenetration]: 0.082569483793804868,
		[Stat.StatExpertiseRating]: 0.54983836580173662,
		[Stat.StatMP5]: 0.07172401996399011,
		[Stat.StatPhysicalDamage]: 1.8839876385731529,
	},
	{
		[PseudoStat.PseudoStatMainHandDps]: 2.1684497515228793,
		[PseudoStat.PseudoStatFeralCombatSkill]: 4.8381787077522524,
	},
);
const HybridBearEp = Stats.fromMap(
	{
		[Stat.StatStrength]: 0.42180737046904571,
		[Stat.StatAgility]: 0.3421522795778138,
		[Stat.StatStamina]: 1.0195506528230021,
		[Stat.StatAttackPower]: 0.19174686753624698,
		[Stat.StatCritRating]: 0.32686593029331917,
		[Stat.StatPhysicalDamage]: 1.1856849521257626,
	},
	{
		[PseudoStat.PseudoStatMainHandDps]: 2.6844561455074536,
	},
);
export const HybridEp = CatEp.scale(0.5).add(HybridBearEp.scale(0.5));
export const BearEp = Stats.fromMap(
	{
		[Stat.StatStrength]: 0.459347,
		[Stat.StatAgility]: 0.439837,
		[Stat.StatStamina]: 1.110559,
		[Stat.StatAttackPower]: 0.208794,
		[Stat.StatCritRating]: 0.345006,
		[Stat.StatHasteRating]: 0.14917,
		[Stat.StatPhysicalDamage]: 1.046865,
	},
	{
		[PseudoStat.PseudoStatMainHandDps]: 2.923117,
		[PseudoStat.PseudoStatFeralCombatSkill]: 6.772068,
	},
);
`

func TestParsePresetReadsItsOwnMapOnly(t *testing.T) {
	cat, err := ep.ParsePreset(feralEpTs, "CatEp")
	if err != nil {
		t.Fatal(err)
	}
	if len(cat) != 14 || cat["StatAgility"] != 0.67739837324518826 || cat["PseudoStatFeralCombatSkill"] != 4.8381787077522524 {
		t.Errorf("CatEp: %d entries, %v", len(cat), cat)
	}
	if _, ok := cat["StatStamina"]; ok {
		t.Error("CatEp read past its own map (Stamina is HybridBearEp's)")
	}
	bear, err := ep.ParsePreset(feralEpTs, "BearEp")
	if err != nil || bear["StatStamina"] != 1.110559 || len(bear) != 9 {
		t.Errorf("BearEp: %v %v", bear, err)
	}
	// HybridEp is built from the others, not a map of its own: refused, not read as BearEp's.
	if v, err := ep.ParsePreset(feralEpTs, "HybridEp"); err == nil {
		t.Errorf("HybridEp read as %v", v)
	}
	if _, err := ep.ParsePreset(feralEpTs, "NoSuchEp"); err == nil {
		t.Error("a missing preset read")
	}
	if _, err := ep.ParsePreset(`export const X = Stats.fromMap({ [Stat.StatMojo]: 1 });`, "X"); err == nil {
		t.Error("an unknown stat read")
	}
}

// catGot: CatEp as our run would emit it (over Strength), each stat moved by the share in moves.
func catGot(t *testing.T, moves map[string]float64) ep.Values {
	t.Helper()
	cat, err := ep.ParsePreset(feralEpTs, "CatEp")
	if err != nil {
		t.Fatal(err)
	}
	got := ep.Values{}
	for k, v := range cat {
		got[k] = v / cat["StatStrength"] * (1 + moves[k])
	}
	return got
}

func TestDriftAllowsFifteenPercent(t *testing.T) {
	cat, _ := ep.ParsePreset(feralEpTs, "CatEp")
	got := catGot(t, map[string]float64{"StatAgility": 0.14, "StatCritRating": -0.14, "PseudoStatMainHandDps": 0.1})
	misses, err := ep.Drift(got, cat, "StatStrength", ep.Tolerance)
	if err != nil || len(misses) != 0 {
		t.Errorf("within 15%%: %v %v", misses, err)
	}
	got = catGot(t, map[string]float64{"StatAgility": 0.16})
	misses, err = ep.Drift(got, cat, "StatStrength", ep.Tolerance)
	if err != nil || len(misses) != 1 || misses[0].Stat != "StatAgility" || math.Abs(misses[0].Off-0.16) > 1e-9 {
		t.Errorf("Agility 16%% over: %v %v", misses, err)
	}
}

// Hit and expertise depend on the cap (upstream's presets measure them below it), and stats the preset values under
// MinShare of the reference are noise: neither is compared.
func TestDriftSkipsCappedAndSmallStats(t *testing.T) {
	cat, _ := ep.ParsePreset(feralEpTs, "CatEp")
	got := catGot(t, map[string]float64{"StatHitRating": -1, "StatExpertiseRating": -1, "StatSpirit": 5, "StatIntellect": -3})
	if misses, err := ep.Drift(got, cat, "StatStrength", ep.Tolerance); err != nil || len(misses) != 0 {
		t.Errorf("capped or small stats compared: %v %v", misses, err)
	}
}

// The guard against a wrong reference: Cat's EP checked against another preset (Bear's) fails.
func TestDriftCatchesTheWrongReference(t *testing.T) {
	bear, _ := ep.ParsePreset(feralEpTs, "BearEp")
	misses, err := ep.Drift(catGot(t, nil), bear, "StatStrength", ep.Tolerance)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range misses {
		names = append(names, m.Stat)
	}
	if len(misses) < 3 {
		t.Errorf("Cat's EP against Bear's preset: only %v out of tolerance", names)
	}
	t.Logf("Cat's EP against Bear's preset: %s out of tolerance", strings.Join(names, ", "))
}

// Drift is a recorded warning, not a block (owner 2026-12-14): each stat past the tolerance is kept with our EP,
// upstream's and the percent between them; none past it records nothing.
func TestDriftIsRecordedAsAWarning(t *testing.T) {
	cat, _ := ep.ParsePreset(feralEpTs, "CatEp")
	misses, err := ep.Drift(catGot(t, map[string]float64{"StatHasteRating": 0.28}), cat, "StatStrength", ep.Tolerance)
	if err != nil {
		t.Fatal(err)
	}
	w := ep.Warnings(misses)
	h, ok := w["StatHasteRating"]
	want := cat["StatHasteRating"] / cat["StatStrength"]
	if len(w) != 1 || !ok || math.Abs(h.Upstream-want) > 1e-12 || math.Abs(h.Ours-want*1.28) > 1e-12 || math.Abs(h.Pct-28) > 1e-9 {
		t.Errorf("warnings %+v: want Haste only, ours %v, upstream %v, 28%%", w, want*1.28, want)
	}
	misses, _ = ep.Drift(catGot(t, nil), cat, "StatStrength", ep.Tolerance)
	if w := ep.Warnings(misses); w != nil {
		t.Errorf("no drift recorded %v", w)
	}
}

func TestDriftNeedsBothReferences(t *testing.T) {
	cat, _ := ep.ParsePreset(feralEpTs, "CatEp")
	got := catGot(t, nil)
	if _, err := ep.Drift(got, cat, "StatSpellDamage", ep.Tolerance); err == nil {
		t.Error("no reference in either: accepted")
	}
	delete(got, "StatStrength")
	if _, err := ep.Drift(got, cat, "StatStrength", ep.Tolerance); err == nil {
		t.Error("no reference in ours: accepted")
	}
	if _, err := ep.Drift(catGot(t, nil), ep.Values{"StatStrength": 1, "StatSpirit": 0.01}, "StatStrength", ep.Tolerance); err == nil {
		t.Error("nothing compared: accepted")
	}
}
