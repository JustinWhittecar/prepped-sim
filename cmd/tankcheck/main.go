// Command tankcheck checks the tank boss model against the logs it was fitted to (spec §6, milestone 4): each
// boss's model, tanked by a logged tank in its logged gear, must take the damage per second the logs show.
//
//	tankcheck -calibration calibration/ubrs.json -upstream ../src/forever-1030 \
//		'Logs/WoWCombatLog-*.txt' 'Logs/RaiderIOLogsArchive/*.txt'
//
// Method:
//   - Kills: every logged kill of a calibrated boss whose tank was of -class (tanklog's class from the tank's
//     casts), deduplicated across files. Their tanks are told apart by nothing: the output is per boss.
//   - Each kill is simmed with its tank's logged gear and enchants (COMBATANT_INFO at the pull; items upstream
//     lacks are left out and counted), the tank spec map's talents, race and rotation for -class (the logs' talents
//     are in Forever's own format), no buffs, debuffs or consumables, the kill's length, the boss's model at its
//     logged level, and a healing model at the kill's logged healing per second.
//   - Compared per boss: the mean over kills of the tank's damage taken per second from the boss (absorbs in) in
//     the sim and in the logs. Tolerance (set 2026-12-07, before the first run): the sim's mean within 10% of the
//     logs' or within 2 standard errors of the logs' mean (kill to kill), whichever is wider.
//
// The output names no player: bosses, kill counts and per-second figures only.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

func init() { sim.RegisterAll() }

const (
	tolerancePct = 10.0
	toleranceSE  = 2.0
)

// slotNames: COMBATANT_INFO's inventory order -> search.Set positions; shirt and tabard aren't simmed.
var slotNames = []string{"head", "neck", "shoulder", "", "chest", "waist", "legs", "feet", "wrist", "hands",
	"finger 1", "finger 2", "trinket 1", "trinket 2", "back", "main hand", "off hand", "ranged", ""}

var specOf = map[string]string{tanklog.Bear: "Druid FERAL_BEAR", tanklog.Warrior: "Warrior PROTECTION", tanklog.Paladin: "Paladin PROTECTION"}

func main() {
	calPath := flag.String("calibration", "calibration/ubrs.json", "the calibration (cmd/calibrate)")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	class := flag.String("class", tanklog.Bear, "the logged tanks to sim: bear, warrior or paladin")
	iterations := flag.Int("iterations", 2000, "iterations per kill")
	seed := flag.Int64("seed", 20261207, "the fixed RNG seed")
	verbose := flag.Bool("v", false, "also show each boss's damage by part (melee, physical specials, magic) and attempt rates")
	flag.Parse()
	log.SetOutput(io.Discard)

	b, err := os.ReadFile(*calPath)
	must(err)
	var cal tanklog.Calibration
	must(json.Unmarshal(b, &cal))
	key, ok := specOf[*class]
	if !ok {
		must(fmt.Errorf("no tank spec for class %q", *class))
	}
	player, healing, err := tank.Player(key, *upstream)
	must(err)

	want := map[int]bool{}
	models := map[int]tank.Model{}
	for _, bo := range cal.Bosses {
		m, err := tank.FromBoss(bo)
		must(err)
		if *verbose {
			fmt.Printf("fitted: %+v\n", m)
		}
		m, err = m.Tune(player, 200, *seed)
		must(err)
		if *verbose {
			fmt.Printf("tuned:  %+v\n", m)
		}
		models[bo.Encounter] = m
		want[bo.Encounter] = true
	}
	var paths []string
	for _, g := range flag.Args() {
		m, err := filepath.Glob(g)
		must(err)
		paths = append(paths, m...)
	}
	sort.Strings(paths)
	seen := map[string]bool{}
	byBoss := map[int][]*tanklog.Kill{}
	for _, p := range paths {
		f, err := os.Open(p) // read-only
		must(err)
		ks, err := tanklog.Parse(f, want)
		f.Close()
		must(err)
		for _, k := range ks {
			if seen[k.Key] || k.TankClass != *class {
				continue
			}
			seen[k.Key] = true
			byBoss[k.Encounter] = append(byBoss[k.Encounter], k)
		}
	}
	fmt.Printf("tank check: %s tanks as %s, %d iterations per kill, seed %d; tolerance %.0f%% or %.0f SE of the logs\n",
		*class, key, *iterations, *seed, tolerancePct, toleranceSE)
	fmt.Printf("%-24s %5s %10s %8s %10s %8s  %s\n", "boss", "kills", "log DTPS", "log SE", "sim DTPS", "diff", "result")
	fails := 0
	check := func(name string, ks []*tanklog.Kill, model func(*tanklog.Kill) tank.Model) {
		if len(ks) == 0 {
			fmt.Printf("%-24s %5d  no %s-tanked kills\n", name, 0, *class)
			return
		}
		var logged, simmed []float64
		var lp, sp parts
		missing := 0
		for _, k := range ks {
			req, miss := request(player, healing, k, model(k), *iterations, *seed)
			missing += miss
			res := core.RunRaidSim(req)
			if res.Error != nil {
				must(fmt.Errorf("%s: %s", name, res.Error.Message))
			}
			simmed = append(simmed, res.RaidMetrics.Parties[0].Players[0].Dtps.Avg)
			logged = append(logged, taken(k)/k.Seconds)
			lp.addLog(k)
			sp.addSim(res, k.Seconds*float64(*iterations), *class)
		}
		lm, lse := meanSE(logged)
		sm, _ := meanSE(simmed)
		diff := 100 * (sm - lm) / lm
		ok := math.Abs(diff) <= tolerancePct || math.Abs(sm-lm) <= toleranceSE*lse
		result := "pass"
		if !ok {
			result = "FAIL"
			fails++
		}
		note := ""
		if missing > 0 {
			note = fmt.Sprintf(" (%d logged items not in upstream, left out)", missing)
		}
		fmt.Printf("%-24s %5d %10.1f %8.1f %10.1f %+7.1f%%  %s%s\n", name, len(ks), lm, lse, sm, diff, result, note)
		if *verbose {
			fmt.Printf("    melee + specials taken/s log %7.1f sim %7.1f   attempts/s log %.3f (specials %.3f) sim %.3f\n",
				(lp.taken[0]+lp.taken[1])/lp.seconds, sp.taken[0]/sp.seconds, lp.attempts[0]/lp.seconds, lp.attempts[1]/lp.seconds, sp.attempts[0]/sp.seconds)
			fmt.Printf("    magic            taken/s log %7.1f sim %7.1f   attempts/s log %.3f sim %.3f\n",
				lp.taken[2]/lp.seconds, sp.taken[2]/sp.seconds, lp.attempts[2]/lp.seconds, sp.attempts[2]/sp.seconds)
			fmt.Printf("    melee outcomes   log%s\n                     sim%s\n", lp.table(), sp.table())
			if b, ok := blockSpell[*class]; ok {
				fmt.Printf("    %-16s casts/min log %.2f sim %.2f\n", b.name, 60*lp.defensive/lp.seconds, 60*sp.defensive/sp.seconds)
			}
		}
	}
	for _, bo := range cal.Bosses {
		m := models[bo.Encounter]
		check(bo.Name, byBoss[bo.Encounter], func(*tanklog.Kill) tank.Model { return m })
	}
	// The ranking boss (tank.Reference): one model pooled from several bosses, against all their kills, each at its
	// own boss's level.
	var pooled []tanklog.Boss
	var pooledKills []*tanklog.Kill
	for _, enc := range tank.RefBosses {
		for _, bo := range cal.Bosses {
			if bo.Encounter == enc {
				pooled = append(pooled, bo)
				pooledKills = append(pooledKills, byBoss[enc]...)
			}
		}
	}
	ref, err := tank.Pool(tank.RefName, tank.RefLevel, pooled...)
	must(err)
	ref, err = ref.Tune(player, 200, *seed)
	must(err)
	if *verbose {
		fmt.Printf("tuned:  %+v\n", ref)
	}
	check(tank.RefName, pooledKills, func(k *tanklog.Kill) tank.Model { m := ref; m.Level = int32(k.BossLevel); return m })
	if fails > 0 {
		fmt.Printf("%d bosses outside the tolerance\n", fails)
		os.Exit(1)
	}
}

// request: the kill as a sim request (see the method above); also the logged items upstream lacks.
func request(pl *proto.Player, healing *proto.HealingModel, k *tanklog.Kill, m tank.Model, iterations int, seed int64) (*proto.RaidSimRequest, int) {
	set, enchants := search.Set{}, search.Enchants{}
	missing := 0
	for i, it := range k.TankGear {
		if i >= len(slotNames) || slotNames[i] == "" || it.ID == 0 {
			continue
		}
		if core.GetItemByID(int32(it.ID)) == nil {
			missing++
			continue
		}
		set[slotNames[i]] = it.ID
		if it.Enchant != 0 && core.GetEnchantByEffectID(int32(it.Enchant)) != nil {
			enchants[slotNames[i]] = it.Enchant
		}
	}
	req, err := profile.Build(pl, set, enchants, seed)
	must(err)
	req.Raid.Parties[0].Players[0].Buffs = &proto.IndividualBuffs{}
	req.Raid.Parties[0].Buffs = &proto.PartyBuffs{}
	req.Raid.Buffs = &proto.RaidBuffs{}
	req.Raid.Debuffs = &proto.Debuffs{}
	h := googleProto.Clone(healing).(*proto.HealingModel)
	h.Hps = k.Healed / k.Seconds
	m.Level = int32(k.BossLevel)
	must(tank.Profile{Boss: m, Healing: h}.Apply(req))
	req.Encounter.Duration, req.Encounter.DurationVariation = k.Seconds, 0
	req.Encounter.ExecuteProportion_20, req.Encounter.ExecuteProportion_35 = 0, 0
	req.SimOptions = &proto.SimOptions{Iterations: int32(iterations), RandomSeed: seed}
	return req, missing
}

// parts: damage taken and attempts by part (melee, physical specials, magic), summed over kills.
type parts struct {
	seconds         float64
	taken, attempts [3]float64
	outcomes        map[string]float64 // melee attempts on the tank by outcome (a partial block counts as a block)
	defensive       float64            // the tank's casts of its class's active block spell (Shield Block, Holy Shield)
}

// Outcomes in the order -v prints them.
var outcomeOrder = []string{tanklog.Miss, tanklog.Dodge, tanklog.Parry, tanklog.Block, tanklog.Crit, tanklog.Crush, tanklog.Hit}

// blockSpell: each class's active block spell, by the logs' name and upstream's spell IDs (every rank).
var blockSpell = map[string]struct {
	name string
	ids  map[int32]bool
}{
	tanklog.Warrior: {"Shield Block", map[int32]bool{2565: true}},
	tanklog.Paladin: {"Holy Shield", map[int32]bool{20925: true, 20927: true, 20928: true, 1239570: true}},
}

func (p *parts) outcome(o string, n float64) {
	if p.outcomes == nil {
		p.outcomes = map[string]float64{}
	}
	p.outcomes[o] += n
}

// table: the melee outcome shares, in outcomeOrder.
func (p *parts) table() string {
	total := 0.0
	for _, v := range p.outcomes {
		total += v
	}
	out := ""
	for _, o := range outcomeOrder {
		share := 0.0
		if total > 0 {
			share = p.outcomes[o] / total
		}
		out += fmt.Sprintf(" %s %.3f", o, share)
	}
	return out
}

func (p *parts) addLog(k *tanklog.Kill) {
	p.seconds += k.Seconds
	for _, s := range k.Swings {
		p.taken[0] += float64(s.Taken)
		p.attempts[0]++
		o := s.Outcome
		if s.Blocked > 0 && (o == tanklog.Hit || o == tanklog.Crit) {
			o = tanklog.Block
		}
		p.outcome(o, 1)
	}
	if b, ok := blockSpell[k.TankClass]; ok {
		p.defensive += float64(k.TankCasts[b.name])
	}
	for _, s := range k.Spells {
		i := 2
		if s.School == 1 {
			i = 1
		}
		p.taken[i] += float64(s.Taken)
		p.attempts[i]++
	}
}

// addSim: the boss's actions on the tank: its auto attack (the specials folded in) and upstream's Custom Boss magic
// spell (18282). Action metrics are totals over every iteration, so seconds is the kill's length × iterations.
func (p *parts) addSim(res *proto.RaidSimResult, seconds float64, class string) {
	p.seconds += seconds
	for _, a := range res.EncounterMetrics.Targets[0].Actions {
		i := 0
		if a.Id.GetSpellId() == 18282 {
			i = 2
		}
		for _, t := range a.Targets {
			p.taken[i] += t.Damage
			p.attempts[i] += float64(t.Casts)
			if i == 0 {
				blocks := float64(t.Blocks + t.BlockedCrits)
				p.outcome(tanklog.Miss, float64(t.Misses))
				p.outcome(tanklog.Dodge, float64(t.Dodges))
				p.outcome(tanklog.Parry, float64(t.Parries))
				p.outcome(tanklog.Block, blocks)
				p.outcome(tanklog.Crit, float64(t.Crits))
				p.outcome(tanklog.Crush, float64(t.Crushes))
				p.outcome(tanklog.Hit, float64(t.Casts-t.Misses-t.Dodges-t.Parries-t.Crits-t.Crushes)-blocks)
			}
		}
	}
	if b, ok := blockSpell[class]; ok {
		for _, a := range res.RaidMetrics.Parties[0].Players[0].Actions {
			if b.ids[a.Id.GetSpellId()] {
				for _, t := range a.Targets {
					p.defensive += float64(t.Casts)
				}
			}
		}
	}
}

// taken: what the tank lost to the boss over the kill (absorbs in).
func taken(k *tanklog.Kill) float64 {
	t := 0.0
	for _, s := range k.Swings {
		t += float64(s.Taken)
	}
	for _, s := range k.Spells {
		t += float64(s.Taken)
	}
	return t
}

func meanSE(v []float64) (float64, float64) {
	var sum, sq float64
	for _, x := range v {
		sum += x
	}
	mean := sum / float64(len(v))
	for _, x := range v {
		sq += (x - mean) * (x - mean)
	}
	if len(v) < 2 {
		return mean, 0
	}
	return mean, math.Sqrt(sq/float64(len(v)-1)) / math.Sqrt(float64(len(v)))
}

func must(err error) {
	if err != nil {
		log.SetOutput(os.Stderr)
		log.Fatal(err)
	}
}
