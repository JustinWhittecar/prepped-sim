// Package search finds a spec's best set by racing real gear options (spec §5), seeded by Prepped's weights.
package search

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
)

// Set is a full gear set: slot -> item ID.
type Set map[string]int

// Result is one challenger raced against the baseline at common seeds.
type Result struct {
	Set       Set
	Delta     float64 // challenger DPS - baseline DPS
	PairedErr float64 // standard error of that paired difference
}

// Racer compares sets at common seeds: upstream's sim/core/bulk in production. DPS measures one set wearing
// enchants, at the same seed and precision.
type Racer interface {
	Race(baseline Set, challengers []Set) []Result
	DPS(set Set, enchants Enchants) float64
}

// Candidate is one item from Prepped's export, as the search needs it.
type Candidate struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Slot       string   `json:"slot"`
	WeightRank int      `json:"weightRank"`
	TwoHand    bool     `json:"twoHand"` // a two-hander: fills main hand and off hand
	SetID      int      `json:"setID"`   // the item set it belongs to; 0 for none
	Filters    []string `json:"filters"` // every Prepped filter that hides it ("pvp", "profession", ...)
	// Unique: its unique-equipped group (the client's limitCategory, Prepped's data/UniqueEquipped.lua); 0 for none.
	// A set wears at most one item of a group (Prepped issue #83: the sixteen Watchers signets are one group).
	Unique int `json:"unique"`
}

// Row is one item in a slot's ranking: raced in place against the best set (spec §5 step 5).
type Row struct {
	ID        int
	Delta     float64 // DPS against the best set, the rest of it equipped
	PairedErr float64
	Tie       bool // |Delta| <= max(TieSE x PairedErr, MinWin): shown "≈ BiS", sorts as a tie, never an upgrade arrow
	OffHand   int  // a main hand row: the off hand its weapon setup wields (0 for a two-hander or none)
}

// Outcome: the best set, and each slot's ranking.
type Outcome struct {
	Best     Set
	Enchants Enchants // step 4's enchants on Best; none without allowed enchants
	BestDPS  float64  // the best set's DPS, wearing Enchants, as the racer measured it
	Rows     map[string][]Row

	Check *Result // step 3's best combination raced against step 2's set, kept or not; nil in quick mode

	// Near: step 5b's near alternatives to Best (with Options.Near), best first; nil for none.
	Near []Near
	// Misses: step 5b's alternatives that beat Best outside the tie group, kept apart when Best has rows (the
	// reference); a case without rows adopts them instead. Best first.
	Misses []Near

	// Pending: Best isn't final and nothing may follow from it yet. Step 3 waits for shard jobs (Options.Checks has no
	// partials for its check, now in its Pending; Best is step 2's set and steps 3 to 5 did not run), or, with
	// Options.Settle, the reference's rows do.
	Pending bool
	// Deferred: a task (step 5b, a slot's rows) was left to a shard job (Options.Tasks, now in its Pending): what it
	// makes is missing. Best, Enchants and BestDPS are still final with rows (the reference keeps its best set);
	// without rows step 5b may adopt another, so they are not known either.
	Deferred bool
}

type Options struct {
	Exclude map[string]bool // candidates hidden by these filters are left out (the reference profile's filters)
	Rows    int             // items ranked per slot, best by weights first; 0 skips step 5 (no rows, no row races)
	// RowItems: narrowed rows (owner, #48: DPS specs). Only these items are ranked per slot (Rows of them, best by
	// weights first), plus what the best set wears there, at 0. nil: full rows, every candidate (tanks, healers, and
	// the specs whose line in .github/sim-specs.txt keeps them).
	RowItems map[int]bool
	// Calibration: with RowItems, each slot also ranks its top Calibration plain-stat items by weights (not
	// RowItems, not worn) past the Rows cap (owner, #48 perPoint option 1), so Prepped's DPS-per-point fit
	// (Sim.perPoint) sees plain stats. They get their slot's rows only, never a main hand's weapon setups. Ignored
	// with full rows.
	Calibration int
	// Wide: step 2b (wide.go): items per slot raced in place around step 2's set, whatever their rank by weights, a
	// winner adopted; emit's rows per slot, so no row can beat the best set by an item never tried. 0: no check.
	// WideNew: a case built on the reference (allowing, raid) checks only the items it adds to it (a tank's: time).
	Wide    int
	WideNew bool
	wideNew func(Candidate) bool // set by Allowing and Raid

	// Settle (tanks, owner 2026-12-23): step 5c. With rows, how many times what still beats the best set in the final
	// rows (or in step 5b, for the reference and a later pass) is adopted, enchants redone and the rows ranked again
	// around the new best set. The searches before race coarsely and without enchants, so some 1-3% wins show only
	// there. The reference stays Pending until its rows settle: every case starts from its best set. 0: rows only report.
	Settle int

	// RowBatch: a slot's rows race at most this many challengers together, each batch a task; 0: all in one race. Only
	// for a racer whose lanes settle apart (tanks), where the batches' results are the one race's. RowWork: a rows
	// lane's work against a search lane's (a tank's finer rows), for the tasks' costs; 0: the same.
	RowBatch int
	RowWork  float64

	K int // candidates tried per slot: the top K of those given (already filtered), best by weights first

	Start Set // step 1's seed when given (an allowing case starts from the reference best set); nil: weights' picks

	Exhaustive bool // run step 3, the exhaustive check around step 2's result; off is quick mode

	// Checks: where step 3's chunk rows come from when shard jobs race them (shard.go); nil races them here.
	Checks *Store
	// ExhaustiveChunk: combinations per chunk race; 0 is ChunkSize. It changes the races, so the results: a run's
	// every job must use the same.
	ExhaustiveChunk int
	// ExhaustiveSlots: test-only, to keep a trial run short: only the first n slots (by name, then the weapon setup)
	// get a runner-up, so 2^n - 1 combinations. 0: every slot.
	ExhaustiveSlots int

	// Enchants: the enchants Prepped's rules allow, for step 4 (the Racer must then be an EnchantRacer too); rows
	// race on the enchanted best set. None: no enchant pass, rows unenchanted.
	Enchants []Enchant

	// Near: run step 5b, the near alternatives to the best set (set completions and step 3's near combinations),
	// raced like the rows.
	Near bool

	// Tasks: where step 5b and the rows race (tasks.go); nil races them here. Case names the run's tasks: every
	// run sharing Tasks needs its own ("" is the reference). Every case but the reference is one task up to its rows
	// (Checks is the reference's alone), and adopts a missed alternative at step 5b.
	Tasks *Tasks
	Case  string
}

// TieSE: a challenger replaces the baseline only when it wins by more than this many paired standard errors
// (upstream ranking.go's tie group).
const TieSE = 3

// MinWin: a challenger must also win by more than this many DPS (owner, 2026-12-06). Items that differ only in flat
// stats follow identical random paths, so their paired error is about 0 and a rounding-sized edge would count.
const MinWin = 0.05

// wins: whether a paired difference wins outside the tie group: past TieSE paired standard errors and MinWin.
func wins(delta, pairedErr float64) bool { return delta > max(TieSE*pairedErr, MinWin) }

// positions: the set slots an export slot fills. Rings and trinkets fill two, with different items.
func positions(slot string) []string {
	switch slot {
	case "finger", "trinket":
		return []string{slot + " 1", slot + " 2"}
	}
	return []string{slot}
}

// Run: seed each slot with its best items by weights (step 1), then improve slot by slot (step 2): race the
// slot's choices from its top K by weights in place (a ring or trinket pair as one choice), keep a swap only if
// it wins outside the tie group, until a pass changes nothing. Then the exhaustive check if asked (step 3), the
// enchant pass if enchants are given (step 4), and each slot's rows against the enchanted best set (step 5).
func Run(r Racer, cands []Candidate, opts Options) Outcome {
	var kept []Candidate
	for _, c := range cands {
		if !slices.ContainsFunc(c.Filters, func(f string) bool { return opts.Exclude[f] }) {
			kept = append(kept, c)
		}
	}
	cands = kept
	groups := groupsOf(cands, opts.K)

	var best Set
	var check *Result
	var finals []Set // step 3's final race, for step 5b
	// find: steps 1 to 3. True: step 2b (Options.Tasks) or step 3 (Options.Checks) waits for shards.
	find := func() (pending bool) {
		best = Set{}
		for _, g := range groups {
			if g.seed {
				best = apply(best, g.moves[0])
			}
		}
		if opts.Start != nil {
			best = apply(Set{}, move(opts.Start))
		}
		best = improve(r, best, groups)
		keep := opts.wideNew
		if !opts.WideNew {
			keep = nil
		}
		best, pending = wide(r, best, cands, opts, keep)
		if opts.Exhaustive && !pending {
			best, check, finals, pending = exhaustive(r, best, groups, opts)
		}
		return pending
	}
	// racing: step 4's enchants on a best set, and the race against it the rows use (enchanted when enchants are
	// given).
	var lastBest Set
	var lastEnchants Enchants
	racing := func(best Set) (Enchants, func(Set, []Set) []Result) {
		if len(opts.Enchants) == 0 {
			return nil, r.Race
		}
		er, ok := r.(EnchantRacer)
		if !ok {
			panic("search: enchants given to a Racer that can't race them")
		}
		if lastBest == nil || !maps.Equal(lastBest, best) { // the pass once per best set
			lastBest, lastEnchants = best, EnchantPass(er, best, opts.Enchants, opts.Exclude)
		}
		enchants := lastEnchants
		bySlot := allowedBySlot(opts.Enchants, opts.Exclude)
		return enchants, func(base Set, challengers []Set) []Result {
			worn := make([]Enchants, len(challengers))
			for i, c := range challengers {
				worn[i] = refit(er, enchants, c, bySlot)
			}
			return er.RaceEnchanted(base, enchants, challengers, worn)
		}
	}
	var nears, misses []Near
	var enchants Enchants
	var race func(Set, []Set) []Result
	var bestDPS float64
	// finish: step 4's enchants on the final best set, the race the rows use, and its DPS.
	finish := func() {
		enchants, race = racing(best)
		bestDPS = r.DPS(best, enchants)
	}
	// Every case but the reference adopts a missed alternative at step 5b; the reference keeps its best set (it is
	// every other case's seed) and reports the miss.
	adopt := opts.Rows == 0 || opts.Case != ""
	near := func() {
		if opts.Near {
			best, nears, misses = nearOrAdopt(func(b Set) func(Set, []Set) []Result { _, race := racing(b); return race },
				cands, best, finals, adopt)
		}
	}
	name := opts.Case
	deferred := false
	if name != "" {
		// A case needs nothing but the reference's best set, and nothing but its rows and hiding cases need it: its
		// whole search is one task (#84), its step 3 raced inside it, not left to Options.Checks.
		opts.Checks = nil
		if !opts.Tasks.Do(r, "search "+name, searchCost(groups, opts), func() { find(); near(); finish() }) {
			return Outcome{Deferred: true}
		}
	} else {
		name = "reference"
		if find() {
			return Outcome{Best: best, Pending: true}
		}
		if !opts.Near {
			finish()
		} else if deferred = !opts.Tasks.Do(r, "near "+name, CostNear, func() { near(); finish() }); deferred {
			if adopt {
				return Outcome{Best: best, Check: check, Deferred: true}
			}
			finish()
		}
	}
	// rank: step 5's rows against best, task names ending in again; ahead: the challengers that win.
	rank := func(again string) (rows map[string][]Row, ahead []Result) {
		rows = map[string][]Row{}
		bySlot, calib := rowCands(cands, opts.RowItems, opts.Calibration, best)
		for _, slot := range slotRows(best, bySlot, calib, opts.Rows, opts.RowItems != nil, uniqueOf(cands)) {
			// One task per race: the slot's challengers, in batches of RowBatch if it is set.
			batches := slot.batches(opts.RowBatch)
			var results []Result
			done := true
			for i, batch := range batches {
				task := batchTask("rows "+name+again+" "+slot.slot, i, len(batches))
				done = opts.Tasks.Do(r, task, rowsCost(len(batch), opts.RowWork), func() {
					fine(r, func() { results = append(results, race(best, batch)...) })
				}) && done
			}
			if !done {
				deferred = true
				continue
			}
			rows[slot.slot] = slot.rows(results)
			for _, res := range results {
				if wins(res.Delta, res.PairedErr) {
					ahead = append(ahead, res)
				}
			}
		}
		return rows, ahead
	}
	var rows map[string][]Row
	if opts.Rows > 0 {
		var ahead []Result
		rows, ahead = rank("")
		for pass := 1; pass <= opts.Settle && !deferred; pass++ {
			for _, m := range misses {
				ahead = append(ahead, Result{Set: m.Set, Delta: m.Delta, PairedErr: m.PairedErr})
			}
			if len(ahead) == 0 {
				break
			}
			was := best
			if !opts.Tasks.replayed(func() {
				next := adoptAhead(r, refitted(r, race, enchants, opts), best, ahead, cands)
				if !same(next, best) {
					best = next
					finish()
				}
			}) {
				best, deferred = was, true
				break
			}
			if same(best, was) {
				break
			}
			again := fmt.Sprintf(" again %d", pass)
			finals, adopt = nil, false // a miss is the next pass's to adopt, beside the rows' wins
			if opts.Near && !opts.Tasks.Do(r, "near "+name+again, CostNear, near) {
				deferred = true
			}
			rows, ahead = rank(again)
		}
	}
	return Outcome{Best: best, Enchants: enchants, BestDPS: bestDPS, Check: check, Near: nears, Misses: misses,
		Rows: rows, Pending: deferred && opts.Settle > 0 && opts.Case == "", Deferred: deferred}
}

// refitted: race, for a base set that isn't the one enchants were picked on: the base wears them refitted, as its
// challengers do.
func refitted(r Racer, race func(Set, []Set) []Result, enchants Enchants, opts Options) func(Set, []Set) []Result {
	er, ok := r.(EnchantRacer)
	if !ok || len(opts.Enchants) == 0 {
		return race
	}
	bySlot := allowedBySlot(opts.Enchants, opts.Exclude)
	return func(base Set, challengers []Set) []Result {
		worn := make([]Enchants, len(challengers))
		for i, c := range challengers {
			worn[i] = refit(er, enchants, c, bySlot)
		}
		return er.RaceEnchanted(base, refit(er, enchants, base, bySlot), challengers, worn)
	}
}

// rowCands: each slot's candidates step 5 ranks, best by weights first: all of them (only nil, full rows), or only
// those in only, then each slot's top calibration plain-stat items (neither in only nor worn; the IDs come back in
// calib), then whatever best wears last (its row is the slot's 0: Prepped measures the other items against it),
// when only leaves it out.
func rowCands(cands []Candidate, only map[int]bool, calibration int, best Set) (map[string][]Candidate, map[int]bool) {
	if only == nil {
		return ranked(cands), nil
	}
	worn := map[int]bool{}
	for _, id := range best {
		worn[id] = true
	}
	var kept, plain, extra []Candidate
	for _, c := range cands {
		switch {
		case only[c.ID]:
			kept = append(kept, c)
		case worn[c.ID]:
			extra = append(extra, c)
		default:
			plain = append(plain, c)
		}
	}
	bySlot := ranked(kept)
	calib := map[int]bool{}
	for slot, list := range ranked(plain) {
		for _, c := range list[:min(calibration, len(list))] {
			if !calib[c.ID] {
				calib[c.ID] = true
				bySlot[slot] = append(bySlot[slot], c)
			}
		}
	}
	for _, c := range extra {
		bySlot[c.Slot] = append(bySlot[c.Slot], c)
	}
	return bySlot, calib
}

// ranked: each export slot's candidates, best by weights first.
func ranked(cands []Candidate) map[string][]Candidate {
	bySlot := map[string][]Candidate{}
	for _, c := range cands {
		bySlot[c.Slot] = append(bySlot[c.Slot], c)
	}
	for _, list := range bySlot {
		sort.SliceStable(list, func(i, j int) bool { return list[i].WeightRank < list[j].WeightRank })
	}
	return bySlot
}

// OtherSetup: how many main hands of the weapon setup the best set doesn't wear always get a row.
const OtherSetup = 5

// mainHands: list (main hands, best by weights first) cut to its first n, and past them until each setup has its least:
// the two-handers and the one-handers are ranked apart, because a one-hander's rank leaves out what its off hand adds.
// Ranked together, enough two-handers left no one-hander in the top, and Fury's dual wield was never raced (2026-12-26).
func mainHands(list []Candidate, least func(twoHand bool) int, n int) []Candidate {
	var out []Candidate
	count := map[bool]int{}
	for i, c := range list {
		if i < n || count[c.TwoHand] < least(c.TwoHand) {
			count[c.TwoHand]++
			out = append(out, c)
		}
	}
	return out
}

// slotRow: one slot's rows, to race (one race per slot).
type slotRow struct {
	slot        string
	challengers []Set
	rows        func([]Result) []Row // the slot's rows from its challengers' results, in their order
}

// batchTask: the name of batch i of n of a slot's races.
func batchTask(name string, i, n int) string {
	if n > 1 {
		name += fmt.Sprintf(" %d/%d", i+1, n)
	}
	return name
}

// batches: the challengers as the races that rank them: one (none without challengers), or of at most n each.
func (s slotRow) batches(n int) [][]Set {
	if n <= 0 {
		n = max(len(s.challengers), 1)
	}
	return slices.Collect(slices.Chunk(s.challengers, n))
}

// slotRows: each slot's top n by weights, to race in place against the best set, best first, a slot at a time (by
// name). What the best set wears is 0. Narrowed rows: it is ranked even past the top n (rowCands puts it last when
// it is no row item), and every trinket is ranked, uncapped (owner, #48: all trinkets get rows). A ring or trinket replaces whichever worn one costs least. A main hand row is
// a whole weapon setup (a two-hander alone, a one-hander with its best off hand); off hand rows only beside a
// one-handed main hand. A ring or trinket never goes beside one of its unique-equipped group (unique: uniqueOf).
func slotRows(best Set, bySlot map[string][]Candidate, calib map[int]bool, n int, narrowed bool, unique map[int]int) []slotRow {
	worn := map[int]bool{}
	for _, id := range best {
		worn[id] = narrowed
	}
	wearsTwoHand := best["off hand"] == 0 && best["main hand"] != 0
	// top: the slot's row items, n of them (every trinket when narrowed; main hands: mainHands), then its calibration
	// items and its worn item past the cap.
	top := func(slot string) []Candidate {
		var items, past []Candidate
		for _, c := range bySlot[slot] {
			if calib[c.ID] {
				past = append(past, c)
			} else {
				items = append(items, c)
			}
		}
		if len(items) <= n || (narrowed && slot == "trinket") {
			return append(items, past...)
		}
		out := slices.Clone(items[:n])
		if slot == "main hand" && len(bySlot["off hand"]) > 0 {
			out = mainHands(items, func(twoHand bool) int {
				if twoHand == wearsTwoHand {
					return n
				}
				return min(n, OtherSetup)
			}, n)
		}
		for _, c := range items[n:] {
			if worn[c.ID] && !slices.ContainsFunc(out, func(o Candidate) bool { return o.ID == c.ID }) {
				out = append(out, c)
			}
		}
		return append(out, past...)
	}
	var out []slotRow
	for _, slot := range sortedSlots(bySlot) {
		var worn []string
		var movesFor func(Candidate) []move
		switch slot {
		case "main hand":
			offs := slices.DeleteFunc(top("off hand"), func(c Candidate) bool { return calib[c.ID] })
			worn = []string{"main hand"}
			movesFor = func(c Candidate) []move {
				if c.TwoHand || len(offs) == 0 {
					return []move{{"main hand": c.ID, "off hand": 0}}
				}
				var ms []move
				for _, o := range offs {
					ms = append(ms, move{"main hand": c.ID, "off hand": o.ID})
				}
				return ms
			}
		case "off hand":
			if _, ok := best["off hand"]; !ok {
				continue
			}
			worn = []string{"off hand"}
			movesFor = func(c Candidate) []move { return []move{{"off hand": c.ID}} }
		default:
			pos := positions(slot)
			worn = pos
			movesFor = func(c Candidate) []move {
				var ms []move
				for _, p := range pos {
					if m := (move{p: c.ID}); wearable(apply(best, m), unique) {
						ms = append(ms, m)
					}
				}
				return ms
			}
		}
		out = append(out, rank(slot, best, top(slot), worn, movesFor))
	}
	return out
}

// rank: a row per candidate, best first, ties together after any outright win. One the best set wears in `worn`
// positions is 0 and a tie, first among the ties; any other takes the best of its moves against the best set.
func rank(slot string, best Set, list []Candidate, worn []string, movesFor func(Candidate) []move) slotRow {
	wearing := map[int]bool{}
	for _, p := range worn {
		wearing[best[p]] = true
	}
	mainHand := slices.Equal(worn, []string{"main hand"})
	var rs []Row
	var challengers []Set
	var owner []int // owner[i]: the row challenger i is for
	for _, c := range list {
		if wearing[c.ID] {
			rs = append(rs, Row{ID: c.ID, Tie: true})
			if mainHand {
				rs[len(rs)-1].OffHand = best["off hand"]
			}
			continue
		}
		rs = append(rs, Row{ID: c.ID, Delta: math.Inf(-1)})
		for _, m := range movesFor(c) {
			challengers = append(challengers, apply(best, m))
			owner = append(owner, len(rs)-1)
		}
	}
	return slotRow{slot, challengers, func(results []Result) []Row {
		return ranking(slices.Clone(rs), wearing, mainHand, challengers, owner, results)
	}}
}

// ranking: rank's rows rs from its challengers' results.
func ranking(rs []Row, wearing map[int]bool, mainHand bool, challengers []Set, owner []int, results []Result) []Row {
	for i, res := range results {
		if row := &rs[owner[i]]; res.Delta > row.Delta {
			row.Delta, row.PairedErr = res.Delta, res.PairedErr
			row.Tie = !wins(math.Abs(res.Delta), res.PairedErr)
			if mainHand {
				row.OffHand = challengers[i]["off hand"]
			}
		}
	}
	// Ties sort together, as 0, with what the best set wears first: a "≈ BiS" row never ranks above it.
	at := func(r Row) float64 {
		if r.Tie {
			return 0
		}
		return r.Delta
	}
	sort.SliceStable(rs, func(i, j int) bool {
		a, b := rs[i], rs[j]
		if at(a) != at(b) {
			return at(a) > at(b)
		}
		if wa, wb := wearing[a.ID], wearing[b.ID]; wa != wb {
			return wa
		}
		return a.Delta > b.Delta
	})
	return rs
}

// move: positions to fill together (item ID by position; 0 empties it).
type move map[string]int

// group: the moves raced against each other in one step. A slot's group seeds the set with its first move;
// a set's group only offers its pieces together.
type group struct {
	moves []move
	seed  bool
}

// groupsOf: one group per export slot, with its top K by weights (rings and trinkets as pairs; the main and
// off hand as one group, so a two-hander races a main hand + off hand pair: K of each, mainHands), then one per item set with two or
// more pieces among them. Moves keep weights' order, so a slot's first is its seed. A pair never holds two of one
// unique-equipped group; if every pair would, the slot wears one.
func groupsOf(cands []Candidate, k int) []group {
	unique := uniqueOf(cands)
	hasOffHand := slices.ContainsFunc(cands, func(c Candidate) bool { return c.Slot == "off hand" })
	top := map[string][]Candidate{}
	var slots []string
	for slot, list := range ranked(cands) {
		// A pair slot always offers two that can be worn together, so K 1 still fills both rings: past K, items are
		// added until two are outside each other's unique-equipped group.
		need := len(positions(slot))
		if slot == "main hand" && hasOffHand {
			top[slot] = mainHands(list, func(bool) int { return k }, 0)
			continue
		}
		var kept []Candidate
		apart, groups := 0, map[int]bool{} // items not sharing a group with an earlier one
		for _, c := range list {
			if len(kept) >= max(k, need) && apart >= need {
				break
			}
			if c.Unique == 0 || !groups[c.Unique] {
				apart++
				groups[c.Unique] = c.Unique != 0
			}
			kept = append(kept, c)
		}
		top[slot] = kept
		if slot != "main hand" && slot != "off hand" {
			slots = append(slots, slot)
		}
	}
	sort.Strings(slots)

	var out []group
	for _, slot := range slots {
		var ids []int
		for _, c := range top[slot] {
			ids = append(ids, c.ID)
		}
		pos := positions(slot)
		pos = pos[:min(len(pos), len(ids))] // one ring candidate: one ring worn
		g := group{seed: true}
		for _, ch := range combinations(ids, len(pos)) {
			if m := fill(pos, ch); wearable(Set(m), unique) {
				g.moves = append(g.moves, m)
			}
		}
		if len(g.moves) == 0 && len(pos) > 1 {
			for _, ch := range combinations(ids, 1) {
				g.moves = append(g.moves, fill(pos[:1], ch))
			}
		}
		if len(g.moves) > 0 {
			out = append(out, g)
		}
	}
	if w := weapons(top["main hand"], top["off hand"]); len(w.moves) > 0 {
		out = append(out, w)
	}
	return append(out, sets(slots, top)...)
}

// sets: for each item set, its best piece by weights in each one-item slot, tried two or more at a time.
func sets(slots []string, top map[string][]Candidate) []group {
	pieces := map[int]move{}
	var ids []int
	for _, slot := range slots {
		if len(positions(slot)) != 1 {
			continue
		}
		for _, c := range top[slot] {
			if c.SetID == 0 {
				continue
			}
			if pieces[c.SetID] == nil {
				pieces[c.SetID] = move{}
				ids = append(ids, c.SetID)
			}
			if _, ok := pieces[c.SetID][slot]; !ok {
				pieces[c.SetID][slot] = c.ID
			}
		}
	}
	sort.Ints(ids)
	var out []group
	for _, id := range ids {
		var have []string
		for _, slot := range slots {
			if _, ok := pieces[id][slot]; ok {
				have = append(have, slot)
			}
		}
		var g group
		for n := 2; n <= len(have); n++ {
			for _, subset := range combinations(indexes(len(have)), n) {
				m := move{}
				for _, i := range subset {
					m[have[i]] = pieces[id][have[i]]
				}
				g.moves = append(g.moves, m)
			}
		}
		if len(g.moves) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func fill(pos []string, ids []int) move {
	m := move{}
	for i, p := range pos {
		m[p] = ids[i]
	}
	return m
}

// weapons: each two-hander alone, and each one-handed main hand with each off hand (alone if there is none).
func weapons(mains, offs []Candidate) group {
	g := group{seed: true}
	for _, m := range mains {
		switch {
		case m.TwoHand || len(offs) == 0:
			g.moves = append(g.moves, move{"main hand": m.ID, "off hand": 0})
		default:
			for _, o := range offs {
				g.moves = append(g.moves, move{"main hand": m.ID, "off hand": o.ID})
			}
		}
	}
	return g
}

// combinations: every choice of n different items from ids, keeping ids' order (best by weights first).
func combinations(ids []int, n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for i := range ids {
		for _, rest := range combinations(ids[i+1:], n-1) {
			out = append(out, append([]int{ids[i]}, rest...))
		}
	}
	return out
}

// uniqueOf: each candidate's unique-equipped group, for wearable; nil when none has one.
func uniqueOf(cands []Candidate) map[int]int {
	var out map[int]int
	for _, c := range cands {
		if c.Unique != 0 {
			if out == nil {
				out = map[int]int{}
			}
			out[c.ID] = c.Unique
		}
	}
	return out
}

// wearable: whether s wears at most one item of each unique-equipped group (unique: uniqueOf).
func wearable(s Set, unique map[int]int) bool {
	if len(unique) == 0 {
		return true
	}
	seen := map[int]bool{}
	for _, id := range s {
		if g := unique[id]; g != 0 {
			if seen[g] {
				return false
			}
			seen[g] = true
		}
	}
	return true
}

// same: whether two sets wear the same items, rings and trinkets in either order.
func same(a, b Set) bool {
	count := map[string]int{}
	for p, id := range a {
		count[pairName(p)+":"+fmt.Sprint(id)]++
	}
	for p, id := range b {
		count[pairName(p)+":"+fmt.Sprint(id)]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// pairName: "finger 1" and "finger 2" are one slot for comparing sets.
func pairName(p string) string { return strings.TrimSuffix(strings.TrimSuffix(p, " 1"), " 2") }

// winner: the challenger with the biggest gain, if it wins outside the tie group.
func winner(results []Result) (Set, bool) {
	var top *Result
	for i := range results {
		if res := &results[i]; wins(res.Delta, res.PairedErr) && (top == nil || res.Delta > top.Delta) {
			top = res
		}
	}
	if top == nil {
		return nil, false
	}
	return top.Set, true
}

func apply(s Set, m move) Set {
	out := make(Set, len(s)+len(m))
	for k, v := range s {
		out[k] = v
	}
	for p, id := range m {
		if id == 0 {
			delete(out, p)
		} else {
			out[p] = id
		}
	}
	return out
}
