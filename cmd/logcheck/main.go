// Command logcheck runs the combat-log check (spec §8, §13 criterion 2): the maintainer's cat damage in the logs
// against upstream's sim of the same gear, talents and buffs, per ability, at the owner's tolerance.
//
//	logcheck -guid Player-... -talents 050012-... -race RaceHighOrderSkyborne 'Logs/WoWCombatLog-*.txt' 'Logs/RaiderIOLogsArchive/*.txt'
//
// Method:
//   - Fights: every encounter with the player's COMBATANT_INFO whose talent list is the newest one in the logs (the
//     build -talents was exported from), deduplicated across files. Each fight's auras on the player are read from
//     COMBATANT_INFO and followed through the file (combatlog.Aura). A fight is dropped when an aura is neither
//     known not to change damage or crit (inert below) nor a buff or consumable upstream models that is up from the
//     pull to the end (within maxDown). Unknown auras drop the fight: the check fails closed.
//   - Hits: the player's landed cat hits against creatures of level -min-level and up, grouped by fight and target
//     level. Each group is simmed with the fight's gear and enchants, its buffs and consumables and nothing else,
//     the fight's length, and one target of that level.
//   - Damage is compared before armor and before the outcome: the log's "base" amount leaves out armor, the crit
//     multiplier and the glancing penalty, which matches the sim's AfterAttackerMods (its debug log). Crit rate is
//     compared on its own. The crit and glancing multipliers are not checked.
//   - Rip ticks and Ferocious Bite depend on combo points, so both sides are split by the finisher's combo points
//     and the sim's are weighted to the log's mix.
//   - Ferocious Bite also turns the energy left after its cost into damage (upstream: 3.1 per point at rank 5,
//     scaled by Rend and Tear and the attacker mods like the rest of it). Each logged Bite counts the sim's mean for
//     its combo points moved to the logged Bite's own extra energy (the cast's logged energy, which is before the
//     cost, less its cost: combatlog.Hit). Every sim Bite is taken apart by upstream's formula and must leave a
//     roll inside the rank's range, or the run stops: that checks the sim side's extra energy and bleed reading.
//     The spec map assumes a bleed is always up, so the sim's Rend and Tear always applies; whether the target
//     bled at each logged Bite or Shred is not matched.
//   - Never the logged attack power (spec §8, weapon DPS fact). As a check that gear and buffs were read right, each
//     fight prints the sim's Strength and Agility beside COMBATANT_INFO's at the pull.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/combatlog"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/assets/database"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

func init() { sim.RegisterAll() }

// The owner's tolerance (spec §8, set 2026-12-06 before this check existed): mean damage within ±3% of the logs,
// crit rate within ±1 percentage point or (revised by the owner after the first run) within 2 standard errors of the
// logged rate.
const (
	damageTolerancePct = 3.0
	critTolerancePP    = 1.0
	critToleranceSE    = 2.0
)

var compared = []string{combatlog.White, combatlog.Shred, combatlog.Rake, combatlog.Rip, combatlog.Bite}

// byCP: abilities whose damage depends on the finisher's combo points.
var byCP = map[string]bool{combatlog.Rip: true, combatlog.Bite: true}

// inert: auras seen on the player that change neither the compared damage (before armor and crit) nor crit
// chance, with why. Talent passives and procs are modelled by the talent string. Any other aura must be a buff or
// consumable modelled below, up from the pull to the end; otherwise the fight is dropped.
var inert = map[int]string{
	1223081: "talent", 1223082: "talent", 1223242: "talent", 1223246: "talent", 1328613: "talent",
	16870: "Clearcasting (talent proc, cost only)", 24932: "Leader of the Pack (talent, in the sim)",
	1328827: "Poised (talent, in the sim)", 768: "Cat Form", 9634: "Dire Bear Form", 9913: "Prowl", 9821: "Dash",
	22812: "Barkskin", 17402: "Hurricane", 29166: "Innervate (mana)", 27784: "Nature's Bounty (energy)",
	1262307: "The Quick and the Dead (legacy points; out of combat only, owner 2026-12-06)",
	1270842: "Energized (Skyborne racial, mana)", 1302707: "Wild Heart (movement speed)", 18141: "Blessed Sunfruit Juice (spirit)",
	3223: "Troll's Blood Elixir (health regen)", 1250920: "Elixir of the Phalanx (health, armor)",
	17548: "Shadow Protection", 27683: "Prayer of Shadow Protection", 10958: "Shadow Protection",
	21564: "Prayer of Fortitude (stamina)", 10938: "Power Word: Fortitude (stamina)", 10937: "Power Word: Fortitude (stamina)",
	27681: "Prayer of Spirit", 14819: "Divine Spirit", 27841: "Divine Spirit",
	10156: "Arcane Intellect", 10157: "Arcane Intellect", 23028: "Arcane Brilliance", 9910: "Thorns",
	19854: "Blessing of Wisdom (mana)", 25894: "Greater Blessing of Wisdom (mana)", 25918: "Greater Blessing of Wisdom (mana)",
	10929: "Renew", 9841: "Rejuvenation", 1240849: "Prayer of Mending", 1238215: "Wild Growth", 1239243: "Riptide",
	10900: "Power Word: Shield", 10901: "Power Word: Shield", 6788: "Weakened Soul", 552: "Abolish Disease",
	10301: "Retribution Aura", 19896: "resistance aura", 19898: "resistance aura", 19899: "resistance aura",
	19900: "resistance aura", 10292: "Devotion Aura", 10293: "Devotion Aura",
	16177: "Ancestral Fortitude (armor)", 14893: "Inspiration (armor)",
	// Enemy effects that slow, root, fear, stun or hurt but change no outgoing damage per hit or crit.
	14100: "fear", 8245: "armor", 16359: "armor", 27177: "damage", 22924: "root", 18270: "disease", 18101: "slow",
	18099: "root", 15063: "root", 17145: "slow", 16469: "stun", 1604: "slow", 16727: "stun", 15593: "stun",
	11597: "Sunder Armor (armor)", 12528: "silence", 17820: "Veil of Shadow (healing taken)", 13747: "Slow (swing speed, not per-hit damage)",
	15244: "Cone of Cold (slow)",
}

// buffs: group buffs upstream models, by the aura's spell ID. Ranks: Battle Shout rank 6 and Blessing of Might
// rank 6 are upstream's state 1 (its rank 6 and Greater rank 1, the same 155 AP). Whose talents improve a buff
// cast by another player isn't in the log: none is assumed.
var buffs = map[int]func(*proto.RaidSimRequest){
	21850: markOfTheWild, 21849: markOfTheWild, 9885: markOfTheWild,
	20217: kings, 25898: kings,
	19838: func(r *proto.RaidSimRequest) { player(r).Buffs.GreaterBlessingOfMight = 1 },
	25782: func(r *proto.RaidSimRequest) { player(r).Buffs.GreaterBlessingOfMight = 1 },
	25291: func(r *proto.RaidSimRequest) { player(r).Buffs.GreaterBlessingOfMight = 2 },
	25916: func(r *proto.RaidSimRequest) { player(r).Buffs.GreaterBlessingOfMight = 2 },
	11551: func(r *proto.RaidSimRequest) { r.Raid.Buffs.BattleShout = 1 },
	25289: func(r *proto.RaidSimRequest) { r.Raid.Buffs.BattleShout = 2 },
	20906: func(r *proto.RaidSimRequest) { r.Raid.Buffs.TrueshotAura = true },
}

func markOfTheWild(r *proto.RaidSimRequest) { r.Raid.Buffs.MarkOfTheWild = true }
func kings(r *proto.RaidSimRequest)         { player(r).Buffs.GreaterBlessingOfKings = true }
func player(r *proto.RaidSimRequest) *proto.Player {
	return r.Raid.Parties[0].Players[0]
}

var (
	guid       = flag.String("guid", "", "the druid's player GUID")
	talents    = flag.String("talents", "", "the build's talent string (the logs carry talent node IDs only); empty: the spec map's")
	race       = flag.String("race", "", "the character's race, an upstream Race name; empty: the spec map's")
	upstream   = flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag (for the APL)")
	minLevel   = flag.Int("min-level", 60, "count hits on creatures of this level and up")
	iterations = flag.Int("iterations", 400, "sim iterations per fight and target level")
	seed       = flag.Int64("seed", 20261206, "the fixed RNG seed")
	assume     = flag.String("assume-inert", "", "comma-separated aura IDs to treat as inert (a labelled what-if, not the check)")
)

func main() {
	flag.Parse()
	log.SetOutput(io.Discard)
	for _, id := range strings.Split(*assume, ",") {
		if n, err := strconv.Atoi(id); err == nil {
			assumed[n] = true
		}
	}
	fights := read(flag.Args())
	ref := fights[len(fights)-1].Traits
	player, err := profile.SpecPlayer("Druid FERAL_CAT", *upstream)
	must(err)
	if *talents != "" {
		player.TalentsString = *talents
	}
	if *race != "" {
		r, ok := proto.Race_value[*race]
		if !ok {
			must(fmt.Errorf("no race %q upstream", *race))
		}
		player.Race = proto.Race(r)
	}
	fmt.Printf("combat-log check: %d encounters with %s's COMBATANT_INFO; reference talents: the newest list (%s), simmed as %q\n",
		len(fights), *guid, fights[len(fights)-1].Key, player.TalentsString)
	fmt.Printf("player: spec map Druid FERAL_CAT, race %v; targets level %d+; %d iterations, seed %d; tolerance ±%.0f%% damage, ±%.0f pp or %.0f SE crit\n",
		player.Race, *minLevel, *iterations, *seed, damageTolerancePct, critTolerancePP, critToleranceSE)
	if *assume != "" {
		fmt.Printf("WHAT-IF, not the check: auras %s treated as inert\n", *assume)
	}
	fmt.Println()

	logHits := map[string][]combatlog.Hit{}
	var biteExtra [2]float64 // the sim's Ferocious Bites and the extra energy they converted
	rt := rendAndTear(player.TalentsString)
	simSum := map[string]*acc{}
	for _, a := range compared {
		simSum[a] = &acc{}
	}
	for _, f := range fights {
		if f.Traits != ref {
			continue
		}
		groups := byLevel(f)
		if len(groups) == 0 {
			continue
		}
		apply, why := model(f)
		if why != "" {
			fmt.Printf("skip  %s %s: %s\n", f.Key, f.Boss, why)
			continue
		}
		for _, lvl := range sortedKeys(groups) {
			hits := groups[lvl]
			req, err := request(player, f, apply, lvl)
			must(err)
			samples := simulate(req, rt)
			must(checkBiteRolls(samples[combatlog.Bite]))
			fmt.Printf("fight %s %-26s level %d, %3.0fs: %s; sim: %s\n", f.Key, f.Boss, lvl, float64(f.DurationMs)/1000,
				counts(hits), sheet(req, f))
			for _, a := range compared {
				var mine []combatlog.Hit
				for _, h := range hits {
					if h.Ability == a {
						mine = append(mine, h)
					}
				}
				logHits[a] = append(logHits[a], mine...)
				weigh(simSum[a], a, mine, samples[a])
				if a == combatlog.Bite {
					for _, s := range samples[a] {
						biteExtra[0]++
						biteExtra[1] += s.extra
					}
				}
			}
		}
	}
	fmt.Println()
	report(logHits, simSum)
	if biteExtra[0] > 0 {
		var n, sum float64
		for _, h := range logHits[combatlog.Bite] {
			n++
			sum += float64(h.Extra)
		}
		fmt.Printf("\nFerocious Bite extra energy: log mean %.1f over all %.0f logged bites; sim mean %.1f over %.0f bites, each moved to the logged bite's (see the method); every sim bite's roll in range\n",
			sum/max(n, 1), n, biteExtra[1]/biteExtra[0], biteExtra[0])
	}
}

// read: every encounter in the files with the player's COMBATANT_INFO, once each (the archive copies logs), oldest
// first.
func read(globs []string) []*combatlog.Fight {
	var files []string
	for _, g := range globs {
		m, err := filepath.Glob(g)
		must(err)
		files = append(files, m...)
	}
	seen := map[string]bool{}
	var out []*combatlog.Fight
	for _, path := range files {
		r, err := os.Open(path)
		must(err)
		fs, err := combatlog.Parse(r, filepath.Base(path), *guid)
		r.Close()
		must(err)
		for _, f := range fs {
			if !seen[f.Key] {
				seen[f.Key] = true
				out = append(out, f)
			}
		}
	}
	if len(out) == 0 {
		must(fmt.Errorf("no encounters with %s's COMBATANT_INFO", *guid))
	}
	sort.SliceStable(out, func(i, j int) bool { return fightTime(out[i]) < fightTime(out[j]) })
	return out
}

var stamp = regexp.MustCompile(`^(\d+)/(\d+)/(\d+) (\d+):(\d+):(\d+)\.(\d+)`)

// fightTime: the start as a sortable string (the log writes M/D/YYYY).
func fightTime(f *combatlog.Fight) string {
	m := stamp.FindStringSubmatch(f.Key)
	if m == nil {
		return f.Key
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	return fmt.Sprintf("%04d%02d%02d%02d%02d%02d%03s", n(m[3]), n(m[1]), n(m[2]), n(m[4]), n(m[5]), n(m[6]), m[7])
}

// byLevel: the fight's compared hits on creatures of known level at or above -min-level, by level.
func byLevel(f *combatlog.Fight) map[int][]combatlog.Hit {
	out := map[int][]combatlog.Hit{}
	for _, h := range f.Hits {
		if lvl := f.Levels[h.Target]; lvl >= *minLevel && slices.Contains(compared, h.Ability) {
			out[lvl] = append(out[lvl], h)
		}
	}
	return out
}

// model: what the fight's auras put on the sim request (group buffs, elixirs, food, scrolls, and the weapon stone
// by its temporary enchant), or why the fight can't be simmed as logged.
func model(f *combatlog.Fight) (func(*proto.RaidSimRequest), string) {
	var steps []func(*proto.RaidSimRequest)
	cons := &proto.ConsumesSpec{}
	for _, a := range f.Auras {
		if _, ok := inert[a.ID]; ok || assumed[a.ID] {
			continue
		}
		buff, isBuff := buffs[a.ID]
		c, isCons := consumableByBuff()[int32(a.ID)]
		switch {
		case !isBuff && !isCons:
			return nil, fmt.Sprintf("aura %d (%s) is not modelled", a.ID, orUnnamed(a.Name))
		case a.Down > maxDown:
			return nil, fmt.Sprintf("aura %d (%s) is down %.1fs of the fight", a.ID, orUnnamed(a.Name), a.Down.Seconds())
		case isBuff:
			steps = append(steps, buff)
		case c.Type == proto.ConsumableType_ConsumableTypeElixir:
			cons.ElixirIds = append(cons.ElixirIds, c.Id)
		case c.Type == proto.ConsumableType_ConsumableTypeFood:
			cons.FoodId = c.Id
		case c.Type == proto.ConsumableType_ConsumableTypeFlask:
			cons.FlaskId = c.Id
		default:
			cons.ExtraIds = append(cons.ExtraIds, c.Id)
		}
	}
	if t := f.Gear[15].Temp; t != 0 {
		c, ok := consumableByEnchant()[int32(t)]
		if !ok {
			return nil, fmt.Sprintf("main hand temporary enchant %d is not in upstream", t)
		}
		if c.Type == proto.ConsumableType_ConsumableTypeWeaponImbue {
			cons.MhWeaponImbueId = c.Id
		} else {
			cons.MhImbueId = c.Id
		}
	}
	return func(r *proto.RaidSimRequest) {
		player(r).Consumables = cons
		for _, s := range steps {
			s(r)
		}
	}, ""
}

func orUnnamed(name string) string {
	if name == "" {
		return "unnamed in the logs"
	}
	return name
}

var assumed = map[int]bool{}

// maxDown: a modelled buff may be down this long in a fight (a recast that removes and reapplies it).
const maxDown = time.Second

var consumableByBuff = sync1(func() map[int32]*proto.Consumable {
	out := map[int32]*proto.Consumable{}
	for _, c := range database.Load().Consumables {
		for _, e := range c.ItemEffects {
			if _, ok := out[e.BuffId]; !ok && e.BuffId != 0 {
				out[e.BuffId] = c
			}
		}
	}
	return out
})

var consumableByEnchant = sync1(func() map[int32]*proto.Consumable {
	out := map[int32]*proto.Consumable{}
	for _, c := range database.Load().Consumables {
		if e := c.GetTemporaryEnchant().GetEffectId(); e != 0 {
			if _, ok := out[e]; !ok {
				out[e] = c
			}
		}
	}
	return out
})

func sync1[T any](f func() T) func() T {
	var v T
	done := false
	return func() T {
		if !done {
			v, done = f(), true
		}
		return v
	}
}

// slotNames: COMBATANT_INFO's inventory order -> search.Set positions; shirt and tabard aren't simmed.
var slotNames = []string{"head", "neck", "shoulder", "", "chest", "waist", "legs", "feet", "wrist", "hands",
	"finger 1", "finger 2", "trinket 1", "trinket 2", "back", "main hand", "off hand", "ranged", ""}

// request: the fight as a sim request: its gear, and the buffs and consumables apply puts on (no others, no
// debuffs), its length, and one target of level lvl with no armor.
func request(pl *proto.Player, f *combatlog.Fight, apply func(*proto.RaidSimRequest), lvl int) (*proto.RaidSimRequest, error) {
	set, enchants := search.Set{}, search.Enchants{}
	for i, it := range f.Gear {
		if i >= len(slotNames) || slotNames[i] == "" || it.ID == 0 {
			continue
		}
		set[slotNames[i]] = it.ID
		if it.Enchant != 0 {
			enchants[slotNames[i]] = it.Enchant
		}
	}
	req, err := profile.Build(pl, set, enchants, *seed)
	if err != nil {
		return nil, err
	}
	player(req).Buffs = &proto.IndividualBuffs{}
	req.Raid.Parties[0].Buffs = &proto.PartyBuffs{}
	req.Raid.Buffs = &proto.RaidBuffs{}
	req.Raid.Debuffs = &proto.Debuffs{}
	apply(req)
	target := core.FreshDefaultTargetConfig()
	target.Level = int32(lvl)
	target.Stats[stats.Armor] = 0
	req.Encounter = &proto.Encounter{Duration: float64(f.DurationMs) / 1000, Targets: []*proto.Target{target}}
	req.SimOptions = &proto.SimOptions{Iterations: int32(*iterations), RandomSeed: *seed, Debug: true}
	return req, nil
}

// sheet: the sim's Strength and Agility for the request (character sheet, before the fight) beside COMBATANT_INFO's
// at the pull, which carries whatever form and buffs were up then: a coarse check that the gear was read right.
func sheet(req *proto.RaidSimRequest, f *combatlog.Fight) string {
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: req.Raid, Encounter: req.Encounter})
	st := res.GetRaidStats().GetParties()[0].GetPlayers()[0].GetFinalStats().GetStats()
	return fmt.Sprintf("Str %.0f Agi %.0f (log at pull %d, %d)", st[stats.Strength], st[stats.Agility], f.Strength, f.Agility)
}

func counts(hits []combatlog.Hit) string {
	n := map[string]int{}
	for _, h := range hits {
		n[h.Ability]++
	}
	var parts []string
	for _, a := range compared {
		if n[a] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", a, n[a]))
		}
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[int]V) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

// acc: the sim's means, weighted by the log's hit counts.
type acc struct {
	n, dmg, crit float64
	missing      []string // strata the sim never produced
}

// weigh adds one group: each log hit counts the sim's mean (and crit rate) for its stratum (combo points, for
// finishers) in the same fight and target level, each sim hit moved to the log hit's extra energy (simHit.at; only
// Ferocious Bite's damage depends on it).
func weigh(a *acc, ability string, hits []combatlog.Hit, sim []simHit) {
	strata := map[int][2]float64{} // cp -> mean damage at 0 extra energy, crit rate
	perEnergy := map[int]float64{} // cp -> mean damage per extra energy
	for _, h := range hits {
		cp := 0
		if byCP[ability] {
			cp = h.CP
		}
		m, ok := strata[cp]
		if !ok {
			var n, d, c, pe float64
			for _, s := range sim {
				if !byCP[ability] || s.cp == cp {
					n++
					d += s.at(0)
					pe += s.perEnergy
					if s.crit {
						c++
					}
				}
			}
			if n == 0 {
				a.missing = append(a.missing, fmt.Sprintf("%d CP", cp))
				strata[cp] = [2]float64{math.NaN(), math.NaN()}
				continue
			}
			m = [2]float64{d / n, c / n}
			strata[cp] = m
			perEnergy[cp] = pe / n
		}
		if math.IsNaN(m[0]) {
			continue
		}
		a.n++
		a.dmg += m[0] + perEnergy[cp]*float64(h.Extra)
		a.crit += m[1]
	}
}

func report(logHits map[string][]combatlog.Hit, simSum map[string]*acc) {
	fmt.Println("damage: before armor and crit (log \"base\", sim AfterAttackerMods); SE: the log's standard error (sampling)")
	fmt.Printf("%-16s %5s %9s %6s %9s %7s %5s | %8s %6s %8s %7s %5s | %s\n", "ability", "n", "log mean", "±SE", "sim mean", "diff", "", "log crit", "±SE pp", "sim crit", "diff pp", "", "overall")
	for _, a := range compared {
		hits, s := logHits[a], simSum[a]
		if len(hits) == 0 || s.n == 0 {
			fmt.Printf("%-16s %6d  no comparable hits\n", a, len(hits))
			continue
		}
		var sum, sq, crits float64
		used := 0
		for _, h := range hits {
			if byCP[a] && slices.Contains(s.missing, fmt.Sprintf("%d CP", h.CP)) {
				continue
			}
			used++
			sum += float64(h.Base)
			sq += float64(h.Base) * float64(h.Base)
			if h.Crit {
				crits++
			}
		}
		n := float64(used)
		mean := sum / n
		se := math.Sqrt((sq/n-mean*mean)/(n-1)) / mean * 100
		simMean, simCrit := s.dmg/s.n, s.crit/s.n*100
		logCrit := crits / n * 100
		dDiff := (simMean - mean) / mean * 100
		cDiff := simCrit - logCrit
		critSE := math.Sqrt(logCrit * (100 - logCrit) / n)
		dOK, cOK := math.Abs(dDiff) <= damageTolerancePct, math.Abs(cDiff) <= max(critTolerancePP, critToleranceSE*critSE)
		fmt.Printf("%-16s %5d %9.1f %5.1f%% %9.1f %+6.1f%% %5s | %7.1f%% %6.1f %7.1f%% %+7.1f %5s | %s\n", a, used, mean, se, simMean, dDiff, verdict(dOK),
			logCrit, critSE, simCrit, cDiff, verdict(cOK), verdict(dOK && cOK))
		if byCP[a] {
			fmt.Printf("%16s log hits by combo points: %s\n", "", cpMix(hits))
		}
		if len(s.missing) > 0 {
			fmt.Printf("%16s dropped (the sim never cast at): %s\n", "", strings.Join(dedupe(s.missing), ", "))
		}
	}
}

func verdict(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func cpMix(hits []combatlog.Hit) string {
	n := map[int]int{}
	for _, h := range hits {
		n[h.CP]++
	}
	var parts []string
	for _, cp := range sortedKeys(n) {
		parts = append(parts, fmt.Sprintf("%d CP %d", cp, n[cp]))
	}
	return strings.Join(parts, ", ")
}

func dedupe(s []string) []string {
	slices.Sort(s)
	return slices.Compact(s)
}
