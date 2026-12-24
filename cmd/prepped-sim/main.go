// Command prepped-sim runs the search (spec §5) for one spec on upstream's engine.
//
//	prepped-sim -candidates feral_cat.json -consumables feral_cat_consumables.json -enchants feral_cat_enchants.json \
//		-upstream ../src/forever -out out -previous last/run.json
//
// Its last line is "total: <n> sims in <duration>", every bulk and lane run the whole run made.
//
// Sharded (spec §5 steps 3 and 5b): with -plan-out the run stops where step 3 needs combinations raced, writes them
// there, and exits 0; with -defer-tasks too it first runs everything else it can and leaves each task it can't replay
// (step 5b, the rows, the hiding cases, the values; search/tasks.go) to the same plan. Shard jobs race the plan's
// chunks and tasks (-plan, -shard, -shards, -partial-out, and for tasks -memo-in, -memo-out, -partials); the next job
// reads their files (-partials, -memo-in) and goes on. A run that needs nothing raced writes an empty plan and
// finishes.
//
//	prepped-sim <inputs> -exhaustive -plan-out plan.json -defer-tasks -memo-out m0.memo   # round 1: prepare
//	prepped-sim <inputs> -plan plan.json -shard 0 -shards 8 -partial-out p0.json \
//		-memo-in memo/ -memo-out s0.memo                                              # each shard
//	prepped-sim <inputs> -exhaustive -partials parts/ -memo-in memo/ -plan-out plan.json -out out  # the end
//
// Milestone 1 tracer: feral cat only; the player (race, talents, rotation) comes from the spec map, the consumables
// from Prepped's plan.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/ledger"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/report"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

func main() {
	candPath := flag.String("candidates", "", "Prepped's candidate export (tools/sim_export.lua)")
	raidPath := flag.String("raid-candidates", "", "Prepped's candidate export with every raid filter ticked (tools/sim_export.lua <Class> <SPEC> raids): the raid case's pool; none: the raid case only from raid-tagged items in -candidates, if any")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables)")
	enchPath := flag.String("enchants", "", "Prepped's allowed enchants per slot (§5 step 4); none: no enchant pass")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of the spec map (profile/specmap.json)")
	k := flag.Int("k", 5, "candidates tried per slot")
	rows := flag.Int("rows", emit.Rows, "items ranked per slot (row items, with -row-items narrow)")
	rowItems := flag.String("row-items", "full", "which items get per-slot rows: full (every candidate: tanks, healers) or narrow (#48, DPS: only what weights can't score, crosscheck.RowClass: set pieces, weapons, relics, trinkets, on-use/proc items; plus the best set's own item)")
	calibration := flag.Int("calibration-rows", 3, "with -row-items narrow: each slot also ranks its top N plain-stat items by weights, past -rows, for Prepped's DPS-per-point fit (#48 perPoint option 1); 0: none")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	precision := flag.Float64("precision", 0.2, "target error, percent of the mean")
	exhaustive := flag.Bool("exhaustive", false, "run §5 step 3, the exhaustive check around step 2's set")
	outDir := flag.String("out", "", "write data/sim/<SPEC>.lua, report.md, changelog.txt and run.json here")
	previous := flag.String("previous", "", "the previous run's run.json, for the change report; none: first run")
	warmStart := flag.String("warm-start", "", "start the reference search from the best set of this data/sim/<SPEC>.lua (the one Prepped last shipped) instead of the weights' picks (search.WarmStart); every job of a run must agree; none: the weights' picks")
	planOut := flag.String("plan-out", "", "sharded: write step 3's pending combinations here and stop (an empty plan: the run finished)")
	partials := flag.String("partials", "", "sharded: a directory of shard files (*.json) earlier shard jobs wrote")
	planIn := flag.String("plan", "", "shard job: the plan to race a shard of (with -shard, -shards, -partial-out)")
	shard := flag.Int("shard", 0, "shard job: this shard, 0-based")
	shards := flag.Int("shards", 1, "shard job: how many shards share the plan")
	partialOut := flag.String("partial-out", "", "shard job: write this shard's results here")
	chunk := flag.Int("exhaustive-chunk", search.ChunkSize, "combinations per chunk race in step 3 (every job of a run must agree)")
	memoIn := flag.String("memo-in", "", "sharded: a directory of memo files (*.memo) earlier stages wrote: their races are replayed, not raced")
	memoOut := flag.String("memo-out", "", "sharded: write every race's answer here, for the next stage")
	slotsCap := flag.Int("exhaustive-slots", 0, "TEST ONLY: give only the first n slots a runner-up in step 3 (2^n - 1 combinations); 0: all")
	deferTasks := flag.Bool("defer-tasks", false, "sharded: leave every task this stage can't replay to the next shard round (every stage but the last)")
	tankCal := flag.String("tank", "", "tank mode (spec §6): rank by TMI among sets at or above the threat floor, against upstream's default tank encounter (Barrow Deeps/Umbrinoth); the floor from this calibration (calibration/umbrinoth.json); -spec is a tank spec map key (tank/specs.json)")
	tankFloor := flag.Float64("tank-floor", 0, "tank mode: the threat floor in TPS; 0: the calibration's")
	epPath := flag.String("ep", "", "the spec's stat weights (cmd/ep's -out, prepped#271), emitted with the run; none: the run has no ep")
	worthPath := flag.String("worth", "", "the spec's set bonuses' and item effects' worths (cmd/worth's -out, prepped#271), emitted with the run; none, or a healer: the run has none")
	faction := flag.String("faction", "Alliance", "the faction Prepped's export left the other side's items out for (spec §4: Alliance, the owner's); written as each run's faction")
	flag.Parse()

	begin := time.Now()
	var racer *engine.Racer
	// The last line, which the Run workflow reads for throughput: every bulk and lane run (gear search, enchant
	// pass, cases, consumable values) and the wall time.
	defer func() {
		sims := healerSims.Load()
		if racer != nil {
			sims = racer.Sims.Load()
		}
		fmt.Printf("total: %d sims in %s\n", sims, time.Since(begin).Round(time.Second))
	}()
	log.SetOutput(io.Discard) // upstream logs every race
	gate()
	candBytes, err := os.ReadFile(*candPath)
	must(err)
	var all []search.Candidate
	must(json.Unmarshal(candBytes, &all))
	// The raid case (owner 2026-12-10): one more filter case, every raid's loot let in (search.SplitRaid). A raid item
	// is never a reference candidate.
	var raidAll []search.Candidate
	if *raidPath != "" {
		b, err := os.ReadFile(*raidPath)
		must(err)
		must(json.Unmarshal(b, &raidAll))
	}
	all, raidAll, raidAdded := search.SplitRaid(all, raidAll)
	// Only items the engine has are raced (it refuses any other); the rest are "estimated": ranked by weights.
	// Upstream's items are db.json's and leftover_db.json's: its loader merges both into the engine's tables.
	dbPath := filepath.Join(*upstream, "assets/database")
	up, setNames, err := crosscheck.LoadUpstreamDir(dbPath)
	must(err)
	// So is a trinket whose value is an effect the engine has no code for (owner 2026-12-08): raced, it would count
	// its stats alone. engine's init registered upstream's item effects (sim.RegisterAll), so HasItemEffect knows.
	trinkets, err := crosscheck.LoadTrinketsDir(dbPath)
	must(err)
	unmodelled := crosscheck.Unmodelled(trinkets, core.HasItemEffect)
	cands, estimated, estimatedRanks := splitCandidates(all, up, unmodelled)
	// Narrowed rows (owner, #48): only the items weights can't score get a row, in the reference and the raid case.
	var rowOnly map[int]bool
	switch *rowItems {
	case "full":
	case "narrow":
		items, err := crosscheck.LoadItemsDir(dbPath)
		must(err)
		rowOnly = narrowRows(append(slices.Clone(all), raidAll...), items, core.HasItemEffect)
	default:
		must(fmt.Errorf("-row-items %q: full or narrow", *rowItems))
	}
	fmt.Printf("upstream: %s db.json + leftover_db.json (%d items); %d of %d candidates estimated (not in them, or a trinket whose effect upstream has no code for)\n", dbPath, len(up), len(estimated), len(all))
	var raidCands []search.Candidate
	if len(raidAdded) > 0 {
		var raidEstimated []int
		raidCands, raidEstimated, _ = splitCandidates(raidAll, up, unmodelled)
		missing := 0
		for _, id := range raidEstimated {
			if slices.Contains(raidAdded, id) {
				missing++
			}
		}
		fmt.Printf("raid case: %d raid items (filters %s), %d of them not raced (not upstream's, or an effect it has no code for)\n",
			len(raidAdded), strings.Join(search.RaidFilters, "+"), missing)
	} else {
		fmt.Printf("raid case: none (no raid items in Prepped's exports)\n")
	}
	for _, c := range all {
		if why, ok := unmodelled[c.ID]; ok && c.Slot == "trinket" {
			if _, in := up[c.ID]; in {
				fmt.Printf("trinket estimated (upstream has no code for its effect: %s): %d %s\n", why, c.ID, c.Name)
			}
		}
	}

	// A healer spec (heal/specmap.json) runs on the healer racer against both demand profiles (healer.go).
	if hs, err := heal.SpecFor(*spec); err == nil {
		if *epPath != "" {
			must(fmt.Errorf("-ep %s: %s is a healer, which has no EP (package ep's Skipped)", *epPath, *spec))
		}
		runHealer(healerFlags{Spec: hs, Upstream: *upstream, OutDir: *outDir, Previous: *previous, PlanIn: *planIn,
			PlanOut: *planOut, MemoIn: *memoIn, MemoOut: *memoOut, EnchPath: *enchPath, Exhaustive: *exhaustive,
			Seed: *seed, Iterations: *healerIterations, K: *k, Rows: *rows, RowItems: rowOnly, Pct: *healerDemandPct, Cands: cands, All: all,
			RaidCands: raidCands, RaidAdded: raidAdded,
			Estimated: estimated, EstimatedRanks: estimatedRanks, ConsPath: *consPath, CandBytes: candBytes, Faction: *faction})
		return
	}
	var player *proto.Player
	var tankProfile *tank.Profile
	if *tankCal != "" {
		player, tankProfile = tankMode(*spec, *upstream, *tankCal, *tankFloor)
		set := false
		flag.Visit(func(f *flag.Flag) { set = set || f.Name == "precision" })
		if !set {
			*precision = tankPrecision
		}
	} else {
		player, err = profile.SpecPlayer(*spec, *upstream)
		must(err)
	}
	var cons []profile.Consumable
	consHash := "none"
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		consHash = hash(b)
		// Prepped's plan is the whole plan: it has a Rogue's poisons since prepped#110 (the spec map added them before,
		// prepped-sim#19).
		must(json.Unmarshal(b, &cons))
		_, skipped := profile.Consumes(cons, 0, 0)
		for _, c := range skipped {
			if c.Family != "weapon" { // weapon buffs are fitted per set, not skipped
				fmt.Printf("consumable not simmed (upstream lacks it): %d %s\n", c.ID, c.Name)
			}
		}
	}
	var known []search.Enchant
	enchHash := "none"
	enchName := map[string]string{} // by slot and ID: one effect ID can be several slots' enchants
	if *enchPath != "" {
		b, err := os.ReadFile(*enchPath)
		must(err)
		enchHash = hash(b)
		var allowed []search.Enchant
		must(json.Unmarshal(b, &allowed))
		for _, e := range allowed {
			if core.GetEnchantByEffectID(int32(e.ID)) == nil {
				fmt.Printf("enchant not simmed (upstream lacks it): %d %s (%s)\n", e.ID, e.Name, e.Slot)
				continue
			}
			known = append(known, e)
			enchName[fmt.Sprint(e.Slot, e.ID)] = e.Name
		}
	}
	racer = &engine.Racer{Player: player, Consumables: cons, Seed: *seed, Precision: *precision, Tank: tankProfile}
	if tankProfile != nil {
		racer.FinePrecision = min(*precision, tankRowPrecision)
	}
	// Step 5b's near-tie window is search.NearShare of the best set's figure (DPS, tank mode -TMI): the baseline of
	// near's race against it, which every race leaves in BaselineDPS (memo replays included).
	search.NearBase = func(search.Set) float64 { return racer.BaselineDPS }
	if tankProfile != nil {
		cons = tankPlan(racer, cands, cons)
		racer.Consumables = cons
	}
	// A shard job: its chunks, then its tasks (below, replaying the rest of the run from the memo).
	tasks := &search.Tasks{Defer: *deferTasks}
	var plan search.Plan // a shard job's
	if *planIn != "" {
		var mine map[string]bool
		plan, mine = runShard(racer, *planIn, *shard, *shards, *partialOut, begin)
		if len(mine) == 0 {
			return
		}
		tasks = &search.Tasks{Only: mine}
	}
	shardJob := tasks.Only != nil
	fmt.Printf("candidates: %s (%d); spec: %s; seed %d; precision %.2f%%; K %d; exhaustive %v (chunk %d, slots cap %d); rows %d per slot, %s\n", *candPath, len(cands), *spec, *seed, *precision, *k, *exhaustive, *chunk, *slotsCap, *rows, *rowItems)
	// Every race goes through the memo: a stage replays what earlier stages raced (the engine is deterministic).
	memo := engine.NewMemo(racer)
	if *memoIn != "" {
		files, err := filepath.Glob(filepath.Join(*memoIn, "*.memo"))
		must(err)
		if shardJob {
			files = withoutSiblings(files, *memoOut)
		}
		must(memo.Load(files...))
		fmt.Printf("memo: %d answers from %d files in %s\n", memo.Len(), len(files), *memoIn)
	}
	saveMemo := func() {
		if *memoOut != "" {
			must(memo.Save(*memoOut))
			fmt.Printf("memo: %d answers (%d replayed this stage) -> %s\n", memo.Len(), memo.Hits.Load(), *memoOut)
		}
	}
	var store *search.Store
	if shardJob {
		// Its siblings' chunks of the plan's checks, if any finished first, are left out: the stage that made the
		// plan had none, and the check stays pending in the replay as it was there.
		store = plan.Store(readShards(*partials))
	} else if *planOut != "" || *partials != "" {
		store = search.NewStore(readShards(*partials))
	}
	if shardJob {
		// Outside its tasks a shard job only replays: a race the memo doesn't hold panics (search.Deferred).
		memo.SetDeferring(true)
	}
	// stop: when step 3 or a task waits for shards, write what they race to -plan-out and end the run here. A shard
	// job ends here too, with its tasks raced.
	stop := func() bool {
		if shardJob {
			if left := tasks.NotRun(); len(left) > 0 {
				must(fmt.Errorf("shard job: tasks %v never reached (the run before them didn't replay)", left))
			}
			if *memoOut == "" {
				must(fmt.Errorf("a shard job with tasks needs -memo-out"))
			}
			saveMemo()
			return true
		}
		pending := search.Plan{Checks: store.Pending(), Tasks: tasks.Pending()}
		if len(pending.Checks) == 0 && len(pending.Tasks) == 0 {
			return false
		}
		if *planOut == "" {
			must(fmt.Errorf("%d checks and %d tasks no shard raced (from -partials %q) and no -plan-out", len(pending.Checks), len(pending.Tasks), *partials))
		}
		writePlan(*planOut, pending)
		saveMemo()
		return true
	}

	start := time.Now()
	exclude := referenceFilters()
	opts := search.Options{K: *k, Rows: *rows, RowItems: rowOnly, Calibration: *calibration, Exclude: exclude, Exhaustive: *exhaustive, Enchants: known,
		Wide: *rows, WideNew: tankProfile != nil, Near: true, Checks: store, ExhaustiveChunk: *chunk, ExhaustiveSlots: *slotsCap, Tasks: tasks}
	if tankProfile != nil {
		// A tank's lanes settle apart (engine tankRule), so its rows can race in batches with the same results.
		opts.RowBatch, opts.RowWork = tankRowBatch, tankRowWork
		opts.Settle = tankSettle
	}
	opts.Start = warmSet(*warmStart, cands, exclude)
	out := search.Run(memo, cands, opts)
	// Step 3, or a tank's rows, still pending: the best set isn't final, so nothing else can run yet.
	if out.Pending && stop() {
		return
	}
	name := map[int]string{}
	for _, c := range append(slices.Clone(all), raidAll...) {
		name[c.ID] = c.Name
	}
	pos := slices.Sorted(maps.Keys(out.Best))
	for _, p := range pos {
		e := ""
		if id, ok := out.Enchants[p]; ok {
			e = fmt.Sprintf("  [%d %s]", id, enchName[fmt.Sprint(pairName(p), id)])
		}
		fmt.Printf("  %-10s %6d %s%s\n", p, out.Best[p], name[out.Best[p]], e)
	}
	fmt.Printf("best set: %.4f DPS (enchanted, full consumables); %d bulk runs in %s\n", out.BestDPS, racer.Sims.Load(), time.Since(start).Round(time.Second))
	if c := out.Check; c != nil {
		// Milestone 1's quick-vs-exhaustive question: step 3's best combination against step 2's set.
		fmt.Printf("exhaustive check: best combination vs step 2's set %+.4f DPS ± %.4f paired SE (tie group: <= %.4f): %s\n",
			c.Delta, c.PairedErr, max(search.TieSE*c.PairedErr, search.MinWin), map[bool]string{true: "step 3 moved the set", false: "quick mode holds"}[c.Delta > max(search.TieSE*c.PairedErr, search.MinWin)])
	}

	// Success criterion 1 (spec §13): the sim's best set against the weights' own picks (K 1: no racing).
	seedSet := search.Run(noRace{}, cands, search.Options{K: 1, Exclude: exclude}).Best
	vs := memo.Race(seedSet, []search.Set{out.Best})[0]
	fmt.Printf("best set vs weights' set (unenchanted): %+.4f DPS ± %.4f paired SE (tie group: <= %.4f)\n", vs.Delta, vs.PairedErr, max(search.TieSE*vs.PairedErr, search.MinWin))
	for _, p := range pos {
		if ids := out.Best[p]; seedSet[p] != ids {
			fmt.Printf("  %-10s weights %d %s -> sim %d %s\n", p, seedSet[p], name[seedSet[p]], ids, name[ids])
		}
	}
	printRows("", out.Rows, name)

	// Step 6: the hiding filters' cases, then the allowing ones (owner 2026-12-06), then the raid case (owner
	// 2026-12-10). Each is a task: one a shard still has to race is Deferred here (or missing), and the stage stops
	// below.
	start = time.Now()
	allowing := search.Allowing(memo, cands, out.Best, opts)
	caseOpts := search.Options{K: *k, Wide: *rows, RowItems: rowOnly, Exclude: exclude, Near: true, Tasks: tasks}
	refCombos := search.ReferenceCombinations(cands, out.Best, caseOpts)
	var cases []emit.Case
	caseMisses := [][]search.Near{out.Misses} // by case, the reference first, as emit orders them
	var raid *report.Raid
	for _, c := range search.Cases(memo, cands, out.Best, caseOpts) {
		fmt.Printf("filter case %v (hides %v): %d positions differ\n", c.Filters, c.Removed, differ(out.Best, c.Best))
		cases = append(cases, emit.Case{Filters: c.Combinations, Best: c.Best, Near: c.Near})
		caseMisses = append(caseMisses, c.Misses)
	}
	for _, c := range allowing {
		if c.Outcome.Deferred {
			continue
		}
		fmt.Printf("allowing case %v (ticked %v): %.4f DPS, %d positions differ\n", c.Allowed, c.Filters, c.Outcome.BestDPS, differ(out.Best, c.Outcome.Best))
		cases = append(cases, emit.Case{Filters: [][]string{c.Filters}, Best: c.Outcome.Best, Near: c.Outcome.Near})
		caseMisses = append(caseMisses, c.Outcome.Misses)
	}
	// The raid case: seeded from the reference best set like the allowing cases. Its rows and its hiding cases follow
	// from its best set, so in a sharded run they race in the round after.
	if len(raidAdded) > 0 {
		rc := search.Raid(memo, raidCands, raidAdded, out.Best, opts)
		if rc.Filters != nil {
			fmt.Printf("raid case %s: %.4f DPS, %d positions differ\n", caseLabel(rc.Filters), rc.Outcome.BestDPS, differ(out.Best, rc.Outcome.Best))
			for _, p := range slices.Sorted(maps.Keys(rc.Outcome.Best)) {
				if id := rc.Outcome.Best[p]; out.Best[p] != id {
					fmt.Printf("  %-10s %6d %s (reference %d %s)\n", p, id, name[id], out.Best[p], name[out.Best[p]])
				}
			}
			printRows("raid ", rc.Outcome.Rows, name)
			cases = append(cases, emit.Case{Filters: rc.Filters, Best: rc.Outcome.Best, Near: rc.Outcome.Near, Rows: rc.Outcome.Rows})
			caseMisses = append(caseMisses, rc.Outcome.Misses)
			// Its hiding cases, so a player who hides reputation or darkmoon items too isn't left to weights. Their rows
			// are the raid case's, as the reference's hiding cases read the reference's.
			for _, c := range search.RaidCases(memo, raidCands, rc.Outcome.Best, caseOpts) {
				fmt.Printf("raid filter case %v (hides %v): %d positions differ\n", c.Filters, c.Removed, differ(rc.Outcome.Best, c.Best))
				for _, p := range slices.Sorted(maps.Keys(c.Best)) {
					if id := c.Best[p]; rc.Outcome.Best[p] != id {
						fmt.Printf("  %-10s %6d %s (raid case %d %s)\n", p, id, name[id], rc.Outcome.Best[p], name[rc.Outcome.Best[p]])
					}
				}
				cases = append(cases, emit.Case{Filters: c.Combinations, Best: c.Best, Near: c.Near, Rows: rc.Outcome.Rows})
				caseMisses = append(caseMisses, c.Misses)
			}
			raid = &report.Raid{Filters: caseLabel(rc.Filters), Best: rc.Outcome.Best, BestDPS: rc.Outcome.BestDPS, Added: len(raidAdded)}
		}
	}
	fmt.Printf("filter cases: %s\n", time.Since(start).Round(time.Second))

	var values []search.ConsumableValue
	if len(cons) > 0 {
		var plan []int
		for _, c := range cons {
			plan = append(plan, c.ID)
		}
		start := time.Now()
		// Rows of which upstream uses only the first (two defensive potions; in tank mode every potion) are each
		// valued against their group empty (spec §5 step 7).
		exclusive := profile.Exclusive(cons, int32(out.Best["main hand"]), int32(out.Best["off hand"]), tankProfile != nil)
		tasks.Do(memo, "consumable values", search.CostValues, func() {
			values = search.ConsumableValues(memo, out.Best, out.Enchants, plan, exclusive)
		})
		fmt.Printf("consumable values (best set, full plan %.4f DPS; each a paired race without it, exclusive groups %v against the group empty, %s):\n",
			racer.BaselineDPS, exclusive, time.Since(start).Round(time.Second))
		for i, v := range values {
			fmt.Printf("  %6d %-28s %-7s %+9.4f ± %.4f\n", v.ID, cons[i].Name, cons[i].Family, v.Value, v.PairedErr)
		}
	}

	// The Enchants tab's values (owner 2026-12-06): every simmed enchant that fits, filtered or not, against none;
	// one upstream can't model is listed, unraced, for the report.
	// They need only the reference's final best set and enchants: a task, so a sharded run makes them in the shard
	// round after combine-1, through the memo like every race.
	var enchValues map[string][]search.EnchantValue
	if len(known) > 0 {
		start := time.Now()
		tasks.Do(memo, "enchant values", search.CostEnchants, func() {
			enchValues = search.EnchantValues(memo, out.Best, out.Enchants, known)
		})
		fmt.Printf("enchant values (best set, each against no enchant in its slot; %s):\n", time.Since(start).Round(time.Second))
		for _, slot := range slices.Sorted(maps.Keys(enchValues)) {
			for _, v := range enchValues[slot] {
				if v.NotSimmed {
					fmt.Printf("  %-10s %6d %-36s not simmed (upstream can't model it)\n", slot, v.ID, enchName[fmt.Sprint(slot, v.ID)])
					continue
				}
				tie := ""
				if v.Tie {
					tie = " ≈"
				}
				fmt.Printf("  %-10s %6d %-36s %+9.4f ± %.4f%s\n", slot, v.ID, enchName[fmt.Sprint(slot, v.ID)], v.Gain, v.PairedErr, tie)
			}
		}
	}

	// Everything that needs only what this stage knows has run or is a task: stop here if shards must race any.
	if store != nil && stop() {
		return
	}

	// Step 5b's near alternatives and misses, every case's (each case's search raced its own).
	var nears, misses []report.Near
	for i, c := range append([]emit.Case{{Filters: refCombos, Best: out.Best, Near: out.Near}}, cases...) {
		label := "reference"
		if i > 0 {
			label = caseLabel(c.Filters)
		}
		list := func(kind string, from []search.Near, to *[]report.Near) {
			for _, n := range from {
				r := report.Near{Case: label, Swap: search.Swap(c.Best, n.Set), Delta: n.Delta, PairedErr: n.PairedErr,
					SetID: n.SetID, SetName: setNames[n.SetID], Pieces: n.Pieces}
				*to = append(*to, r)
				var items []string
				for _, pos := range slices.Sorted(maps.Keys(r.Swap)) {
					items = append(items, fmt.Sprintf("%s %d %s", pos, r.Swap[pos], name[r.Swap[pos]]))
				}
				set := ""
				if n.SetID != 0 {
					set = fmt.Sprintf(" (%s, %d pieces)", setNames[n.SetID], n.Pieces)
				}
				fmt.Printf("%s (%s): %+.4f ± %.4f%s: %s\n", kind, label, n.Delta, n.PairedErr, set, strings.Join(items, ", "))
			}
		}
		list("near", c.Near, &nears)
		list("MISS: beats the best set", caseMisses[i], &misses)
	}
	// Here, where every row is known and nothing waits for shards: raced in this stage, whichever finishes the run.
	others := otherEnchants(memo, out, cases, cands, known, exclude, *rows)
	for _, o := range others {
		fmt.Printf("enchant values on a %s the best set doesn't hold (%d %s, %d %s):\n", o.Kind, o.Main, name[o.Main], o.Off, name[o.Off])
		slot := map[bool]string{true: "main hand", false: "off hand"}[o.Kind == search.OneHand || o.Kind == search.TwoHand]
		for _, v := range o.Values {
			fmt.Printf("  %6d %-36s %+9.4f ± %.4f\n", v.ID, enchName[fmt.Sprint(slot, v.ID)], v.Gain, v.PairedErr)
		}
	}
	if *planOut != "" {
		writePlan(*planOut, search.Plan{}) // nothing pending: the run is done
	}
	saveMemo()
	if *outDir == "" {
		return
	}
	var row []byte
	if tankProfile != nil {
		row, err = tank.Row(*spec)
	} else {
		row, err = profile.SpecRow(*spec)
	}
	must(err)
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	now := time.Now().UTC()
	prov := report.Provenance{
		UpstreamTag: strings.TrimSpace(string(tag)), Seed: *seed, GoVersion: runtime.Version(),
		RunnerImage: runnerImage(os.Getenv), LedgerVersion: ledgerVersion(),
		RunID:    env("GITHUB_RUN_ID", "local "+now.Format(time.RFC3339)),
		ItemData: hash(candBytes), Profile: hash(row), Overrides: "none", Consumables: consHash, Enchants: enchHash,
		Settings: &report.Settings{K: *k, Exhaustive: *exhaustive, ExhaustiveChunk: *chunk, ExhaustiveSlots: *slotsCap},
	}
	specKey := (*spec)[strings.LastIndex(*spec, " ")+1:]
	if tankProfile != nil {
		specKey, err = tank.Key(*spec)
		must(err)
	}
	run := emit.Run{
		Spec: specKey, Tier: "preraid", Encounter: "single",
		Provenance: emit.Provenance{Upstream: prov.UpstreamTag, Date: now, Seed: *seed, TierName: "Pre-raid", EncounterName: "single target", Faction: *faction,
			Pipeline: pipeline()},
		Outcome: out, Reference: refCombos, Cases: cases, Estimated: estimated, EnchantValues: enchValues, OtherEnchants: others,
	}
	for _, v := range values {
		run.Consumables = append(run.Consumables, emit.Consumable{ID: v.ID, DPS: v.Value})
	}
	run.Hit, err = hitCap(*spec, player, cons)
	must(err)
	if run.Hit != nil {
		fmt.Printf("hit cap: %s %v past %v (two-hand %v), reference hit without gear %.2f%%\n",
			run.Hit.Pool, run.Hit.Caps, run.Hit.Past, run.Hit.TwoHand, run.Hit.Base)
	}
	if *epPath != "" {
		run.EP = epOrNone(*epPath, *spec, prov.UpstreamTag)
	}
	if *worthPath != "" {
		run.Worth = worthOrNone(*worthPath, *epPath, *spec, prov.UpstreamTag)
	}
	if tankProfile != nil {
		tmi, tps := racer.TankFigures(out.Best, out.Enchants)
		fmt.Printf("tank: best set %.1f TMI, %.1f TPS (floor %.1f)\n", tmi, tps, tankProfile.Floor)
		run.Role, run.Tank = emit.RoleTank, &emit.Tank{TPS: tps, Floor: tankProfile.Floor, Boss: tankProfile.Boss()}
	}
	lua, err := emit.Lua([]emit.Run{run})
	must(err)
	dataPath := filepath.Join(*outDir, filepath.FromSlash(emit.Path(specKey)))
	must(os.MkdirAll(filepath.Dir(dataPath), 0o755))
	must(os.WriteFile(dataPath, lua, 0o644))

	next := report.Run{Spec: specKey, Tier: "preraid", Encounter: "single", Provenance: prov, Best: out.Best,
		BestDPS: out.BestDPS, Rows: map[string][]report.Row{}, Names: name, Estimated: estimated,
		WeightRanks: estimatedRanks, Near: nears, Misses: misses, Raid: raid}
	if tankProfile != nil {
		next.Metric = report.TMI
	}
	for slot, rs := range out.Rows {
		for _, r := range rs {
			next.Rows[slot] = append(next.Rows[slot], report.Row{ID: r.ID, Delta: r.Delta, PairedErr: r.PairedErr, Tie: r.Tie})
		}
	}
	if len(enchValues) > 0 {
		next.Enchants, next.NotSimmed, next.EnchantNames = map[string][]report.Row{}, map[string][]int{}, map[string]string{}
	}
	for slot, vs := range enchValues {
		for _, v := range vs {
			next.EnchantNames[report.EnchantKey(slot, v.ID)] = enchName[fmt.Sprint(slot, v.ID)]
			if v.NotSimmed {
				next.NotSimmed[slot] = append(next.NotSimmed[slot], v.ID)
				continue
			}
			next.Enchants[slot] = append(next.Enchants[slot], report.Row{ID: v.ID, Delta: v.Gain, PairedErr: v.PairedErr, Tie: v.Tie})
		}
	}
	var old []report.Run
	if *previous != "" {
		b, err := os.ReadFile(*previous)
		must(err)
		must(json.Unmarshal(b, &old))
	}
	md, changelog := report.Diff(old, []report.Run{next})
	must(os.WriteFile(filepath.Join(*outDir, "report.md"), []byte(md), 0o644))
	must(os.WriteFile(filepath.Join(*outDir, "changelog.txt"), []byte(changelog+"\n"), 0o644))
	b, err := json.MarshalIndent([]report.Run{next}, "", " ")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, "run.json"), b, 0o644))
	fmt.Printf("wrote %s: %s, report.md, changelog.txt, run.json\n", *outDir, emit.Path(specKey))
}

// shardFile: what a shard job writes: its results and its cost.
type shardFile struct {
	Shard    int              `json:"shard"`
	Shards   int              `json:"shards"`
	Sims     int64            `json:"sims"`
	Seconds  float64          `json:"seconds"`
	Partials []search.Partial `json:"partials"`
}

// runShard: race shard of shards of the plan's chunks at planPath, and write the results to outPath. It returns the
// plan, and its tasks that fall to this shard, for the caller to race.
func runShard(r *engine.Racer, planPath string, shard, shards int, outPath string, begin time.Time) (search.Plan, map[string]bool) {
	if outPath == "" {
		must(fmt.Errorf("-plan needs -partial-out"))
	}
	b, err := os.ReadFile(planPath)
	must(err)
	var plan search.Plan
	must(json.Unmarshal(b, &plan))
	mine := plan.ShardTasks(shard, shards)
	fmt.Printf("shard %d of %d: plan %s (%d checks, %d chunks, %d tasks; this shard's tasks: %v)\n", shard, shards, planPath,
		len(plan.Checks), plan.Chunks(), len(plan.Tasks), slices.Sorted(maps.Keys(mine)))
	parts := plan.Shard(r, shard, shards)
	f := shardFile{Shard: shard, Shards: shards, Sims: r.Sims.Load(), Seconds: time.Since(begin).Seconds(), Partials: parts}
	b, err = json.Marshal(f)
	must(err)
	must(os.WriteFile(outPath, b, 0o644))
	fmt.Printf("shard %d of %d: %d chunks raced, wrote %s\n", shard, shards, len(parts), outPath)
	return plan, mine
}

// withoutSiblings: a shard job's memo files, without its own round's (shard-<round>-<n>.memo, as out is named). A
// shard whose runner started after its siblings finished downloads theirs too: with every other task answered, its
// replay would run on past its own, into races the stage that made the plan never made (search.Deferred). Left out,
// it runs as it would beside them.
func withoutSiblings(files []string, out string) []string {
	name := filepath.Base(out)
	i := strings.LastIndex(name, "-")
	if !strings.HasPrefix(name, "shard-") || i < len("shard-") {
		return files
	}
	return slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		return strings.HasPrefix(filepath.Base(f), name[:i+1])
	})
}

// readShards: every shard file in dir (none for ""), their partials together. Prints each file's cost.
func readShards(dir string) []search.Partial {
	if dir == "" {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	must(err)
	if len(files) == 0 {
		must(fmt.Errorf("-partials %s: no shard files", dir))
	}
	var parts []search.Partial
	for _, path := range files {
		b, err := os.ReadFile(path)
		must(err)
		var f shardFile
		must(json.Unmarshal(b, &f))
		fmt.Printf("shard file %s: shard %d of %d, %d chunks, %d sims in %s\n", filepath.Base(path), f.Shard, f.Shards, len(f.Partials), f.Sims, (time.Duration(f.Seconds) * time.Second).Round(time.Second))
		parts = append(parts, f.Partials...)
	}
	return parts
}

// writePlan: the plan at path, and a line the workflow reads ("plan: <checks> checks, <chunks> chunks").
func writePlan(path string, p search.Plan) {
	if p.Checks == nil {
		p.Checks = []search.Check{}
	}
	b, err := json.Marshal(p)
	must(err)
	must(os.WriteFile(path, b, 0o644))
	fmt.Printf("plan: %d checks, %d chunks -> %s\n", len(p.Checks), p.Chunks(), path)
}

// hash: a file's sha256, the fingerprint the report compares.
func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ledgerVersion: the sha256 of every engine fact's ID, Want and Source.
func ledgerVersion() string {
	var b strings.Builder
	for _, f := range ledger.EngineFacts {
		fmt.Fprintf(&b, "%s\t%v\t%s\n", f.ID, f.Want, f.Source)
	}
	return hash([]byte(b.String()))
}

// runnerImage: the GitHub-hosted runner's image, "<ImageOS> <ImageVersion>" (the variables GitHub's images set);
// "local" off GitHub.
func runnerImage(getenv func(string) string) string {
	img := strings.TrimSpace(getenv("ImageOS") + " " + getenv("ImageVersion"))
	if img == "" {
		return "local"
	}
	return img
}

// pipelineCommit: the prepped-sim commit a run's files name (prepped-sim#26): on GitHub Actions the commit the
// workflow checked out and built (GITHUB_SHA), elsewhere the build's VCS stamp ("-dirty" when the tree had changes),
// else "" (go run, or a build outside git), written as nothing.
func pipelineCommit(getenv func(string) string, info *debug.BuildInfo) string {
	if sha := getenv("GITHUB_SHA"); sha != "" {
		return sha
	}
	if info == nil {
		return ""
	}
	var rev, dirty string
	for _, s := range info.Settings {
		switch {
		case s.Key == "vcs.revision":
			rev = s.Value
		case s.Key == "vcs.modified" && s.Value == "true":
			dirty = "-dirty"
		}
	}
	if rev == "" {
		return ""
	}
	return rev + dirty
}

// pipeline: this build's pipelineCommit.
func pipeline() string {
	info, _ := debug.ReadBuildInfo()
	return pipelineCommit(os.Getenv, info)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// differ: how many positions two sets fill differently.
func differ(a, b search.Set) int {
	n := 0
	for p, id := range a {
		if b[p] != id {
			n++
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			n++
		}
	}
	return n
}

// caseLabel: a filter case named by its first combination's filters, sorted and joined by "+" ("none" for none).
func caseLabel(combos [][]string) string {
	var labels []string
	for _, c := range combos {
		c = slices.Clone(c)
		slices.Sort(c)
		labels = append(labels, strings.Join(c, "+"))
	}
	slices.Sort(labels)
	if len(labels) == 0 || labels[0] == "" {
		return "none"
	}
	return labels[0]
}

func pairName(p string) string { return strings.TrimSuffix(strings.TrimSuffix(p, " 1"), " 2") }

// gate: the ledger's engine facts (spec §8), checked before any search; one failing fact stops the run.
func gate() {
	failed := 0
	for _, f := range ledger.EngineFacts {
		r := ledger.Check(f)
		if !r.Pass {
			failed++
			fmt.Fprintf(os.Stderr, "ledger fact %s fails (want %v: %s; %s, %s): %s\n", f.ID, f.Want, f.Statement, f.Source, f.Date, r.Measured)
		}
	}
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "%d of %d ledger facts fail on the engine: not running the search\n", failed, len(ledger.EngineFacts))
		os.Exit(1)
	}
	fmt.Printf("ledger: %d engine facts hold\n", len(ledger.EngineFacts))
}

// printRows: the head, trinket and main hand rows' top 5, for the log.
func printRows(label string, rows map[string][]search.Row, name map[int]string) {
	for _, slot := range []string{"head", "trinket", "main hand"} {
		fmt.Printf("%s%s rows:\n", label, slot)
		for i, r := range rows[slot] {
			if i == 5 {
				break
			}
			tie := ""
			if r.Tie {
				tie = " ≈"
			}
			off := ""
			if r.OffHand != 0 {
				off = fmt.Sprintf(" + %d %s", r.OffHand, name[r.OffHand])
			}
			fmt.Printf("  %6d %-36s %+9.4f ± %.4f%s%s\n", r.ID, name[r.ID], r.Delta, r.PairedErr, tie, off)
		}
	}
}

// narrowRows (owner, #48): the candidates that get per-slot rows in a narrowed run, by crosscheck.RowClass over
// upstream's items (registered: core.HasItemEffect). It prints how many of each class.
func narrowRows(cands []search.Candidate, items map[int]crosscheck.Item, registered func(int32) bool) map[int]bool {
	out := map[int]bool{}
	count := map[string]int{}
	for _, c := range cands {
		if out[c.ID] {
			continue
		}
		it, ok := items[c.ID]
		if !ok {
			continue // not upstream's: estimated, never raced
		}
		class := crosscheck.RowClass(it, registered(int32(c.ID)))
		if class == "" {
			count["weights"]++
			continue
		}
		out[c.ID] = true
		count[class]++
	}
	fmt.Printf("narrowed rows: %d items get rows (set %d, weapon %d, relic %d, trinket %d, effect %d); %d plain-stat items stay on weights\n",
		len(out), count["set"], count["weapon"], count["relic"], count["trinket"], count["effect"], count["weights"])
	return out
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// noRace: a Racer that never moves the seed (every challenger loses).
// referenceFilters (spec §4, owner 2026-12-04): no PvP and no profession-locked items.
func referenceFilters() map[string]bool { return search.ReferenceFilters() }

type noRace struct{}

func (noRace) DPS(search.Set, search.Enchants) float64 { return 0 }

func (noRace) Race(_ search.Set, cs []search.Set) []search.Result {
	out := make([]search.Result, len(cs))
	for i, c := range cs {
		out[i] = search.Result{Set: c, Delta: -1, PairedErr: 1}
	}
	return out
}

// splitCandidates: the candidates the engine races, and the "estimated" ones Prepped ranks by weights (their IDs in
// candidate order, with each one's rank by weights in its slot): those missing from upstream's items (up), and the
// trinkets whose effect upstream has no code for (unmodelled, crosscheck.Unmodelled).
func splitCandidates(all []search.Candidate, up crosscheck.Upstream, unmodelled map[int]string) ([]search.Candidate, []int, map[int]int) {
	var raced []search.Candidate
	var estimated []int
	ranks := map[int]int{}
	for _, c := range all {
		_, have := up[c.ID]
		_, effect := unmodelled[c.ID]
		if have && !effect {
			raced = append(raced, c)
			continue
		}
		estimated = append(estimated, c.ID)
		ranks[c.ID] = c.WeightRank
	}
	return raced, estimated, ranks
}
