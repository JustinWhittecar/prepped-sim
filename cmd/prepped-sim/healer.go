package main

// Healer specs (spec §6 "Healers", issue #4): a spec in heal/specmap.json runs here, not through the DPS search's
// bulk racer. One run ranks the spec against both healing-demand profiles, tank healer then group healer, or the one its
// map row names (Shaman RESTORATION: group). Each is every boss of heal.Reference's kills pooled, the demand at -demand-pct, with
// its own heal.Racer, and its own encounter in the spec's one file (data/sim/<SPEC>.lua). One workflow run, one handoff
// PR per spec.
//
// Quick mode only: the healer racer has no early culling (every set runs all its iterations), so the exhaustive check
// (step 3) is out of reach in cost, and with no step 3 there is nothing for shard jobs to race. The staged workflow
// still works: the prepare stage finishes the run and writes an empty plan, and its sims go to -memo-out (heal.Memo)
// so any later stage replays them. Not run for healers: the enchant pass and enchant values (the healer racer can't
// race enchants: rows are unenchanted) and consumable values (it has no paired race without a consumable).

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/report"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/worth"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// healerSims: every healer sim the run made, for the "total:" line.
var healerSims atomic.Int64

// The healer specs' own flags, registered here so main's flag list is untouched.
var (
	healerIterations = flag.Int("iterations", 500, "healer specs (heal/specmap.json): fights per set")
	healerDemandPct  = flag.Float64("demand-pct", 50, "healer specs: the demand's percentile of the kills (10, 50 or 90)")
)

// healerInputs: one healer spec's run.
type healerInputs struct {
	Spec  heal.Spec
	Cands []search.Candidate // the ones upstream has (the rest are estimated)
	// RaidCands: the raid case's pool, the ones upstream has (search.SplitRaid); RaidAdded: its raid items. None
	// added: no raid case.
	RaidCands   []search.Candidate
	RaidAdded   []int
	Consumables []profile.Consumable
	Upstream    string // the checkout
	UpstreamTag string
	Date        time.Time
	Seed        int64
	Iterations  int
	K, Rows     int
	RowItems    map[int]bool // narrowed rows (search.Options.RowItems); nil: full rows
	Pct         float64      // the demand's percentile of the kills
	Memo        *heal.Memo
	Exhaustive  bool   // refused: quick mode only
	Faction     string // the export's side (spec §4), written as each run's faction
}

// healerResult: a run per profile, in the spec's DemandProfiles order, and the sims it took.
type healerResult struct {
	Runs     []emit.Run
	Verdicts []heal.Verdict // the best set's, per run
	Racers   []*heal.Racer  // per run
	Sims     int64
}

// healerRuns: the spec ranked against each profile: the quick search with rows and near alternatives, the hiding
// filters' cases, the allowing ones and the raid case, as the DPS run makes them.
func healerRuns(in healerInputs) (healerResult, error) {
	var res healerResult
	if in.Exhaustive {
		return res, fmt.Errorf("%s: healer runs are quick mode only (spec §6): the healer racer has no early culling, so the exhaustive check is out of reach; dispatch with exhaustive off", in.Spec.Prepped)
	}
	player, err := in.Spec.Player(in.Upstream)
	if err != nil {
		return res, err
	}
	df, err := heal.DemandFile(heal.Reference)
	if err != nil {
		return res, err
	}
	dungeon, _, _ := strings.Cut(df.Provenance.Encounters, ":")
	if dungeon == "" {
		dungeon = "dungeon"
	}
	memo := in.Memo
	if memo == nil {
		memo = heal.NewMemo()
	}
	class, _, _ := strings.Cut(in.Spec.Prepped, " ")
	key := in.Spec.Key()
	exclude := map[string]bool{"pvp": true, "profession": true}
	for _, p := range in.Spec.DemandProfiles() {
		d, err := heal.DemandFor(heal.Reference, "all", p, in.Pct)
		if err != nil {
			return res, err
		}
		r := &heal.Racer{Player: player, Consumables: in.Consumables, Demand: d, Objective: heal.CapThenHeadroom,
			Seed: in.Seed, Iterations: in.Iterations, Memo: memo}
		// Step 5b's near-tie window: search.NearShare of the best set's effective HPS (the run's hps).
		search.NearBase = func(best search.Set) float64 { return r.DPS(best, nil) }
		opts := search.Options{K: in.K, Wide: in.Rows, Rows: in.Rows, RowItems: in.RowItems, Exclude: exclude, Near: true}
		out := search.Run(r, in.Cands, opts)
		caseOpts := search.Options{K: in.K, Wide: in.Rows, RowItems: in.RowItems, Exclude: exclude, Near: true}
		var cases []emit.Case
		for _, c := range search.Cases(r, in.Cands, out.Best, caseOpts) {
			cases = append(cases, emit.Case{Filters: c.Combinations, Best: c.Best, Near: c.Near})
		}
		for _, c := range search.Allowing(r, in.Cands, out.Best, opts) {
			cases = append(cases, emit.Case{Filters: [][]string{c.Filters}, Best: c.Outcome.Best, Near: c.Outcome.Near})
		}
		if len(in.RaidAdded) > 0 {
			c := search.Raid(r, in.RaidCands, in.RaidAdded, out.Best, opts)
			cases = append(cases, emit.Case{Filters: c.Filters, Best: c.Outcome.Best, Near: c.Outcome.Near, Rows: c.Outcome.Rows})
			for _, h := range search.RaidCases(r, in.RaidCands, c.Outcome.Best, caseOpts) {
				cases = append(cases, emit.Case{Filters: h.Combinations, Best: h.Best, Near: h.Near, Rows: c.Outcome.Rows})
			}
		}
		_, v := r.Verdict(out.Best, nil)
		res.Sims += r.Sims.Load()
		res.Verdicts = append(res.Verdicts, v)
		res.Racers = append(res.Racers, r)
		res.Runs = append(res.Runs, emit.Run{
			Spec: key, Tier: "preraid", Encounter: p,
			Provenance: emit.Provenance{Upstream: in.UpstreamTag, Date: in.Date, Seed: in.Seed, TierName: "Pre-raid",
				EncounterName: p + " healer", Role: "healer", Profile: p, Demand: demandText(d, df.Pooled.Kills, dungeon),
				Class: strings.ToUpper(class), Faction: in.Faction, Pipeline: pipeline()},
			Outcome: out, Reference: search.ReferenceCombinations(in.Cands, out.Best, caseOpts), Cases: cases,
			EP: healerEP(in.Spec.Prepped+" "+p, out.Rows, in.UpstreamTag),
		})
	}
	return res, nil
}

// healerEP: the stat weights the run's rows give (heal.FitWeights). Rows that don't support any are a warning, and the
// run goes on without them, as epOrNone does.
func healerEP(what string, rows map[string][]search.Row, upstream string) *emit.EP {
	w, err := heal.FitWeights(rows, heal.PlainStats)
	if err != nil {
		fmt.Printf("::warning::%s: no stat weights in this run: %v\n", what, err)
		return nil
	}
	e := &emit.EP{Values: w.Values, Stdev: w.SE, Gear: "the run's ranked items", Metric: "hps",
		Reference: proto.Stat_StatHealingPower.String(), Upstream: upstream,
		Fit: &emit.EPFit{Rows: w.Rows, R2: w.R2, RMSE: w.RMSE, PerEP: w.PerHeal}}
	if err := e.Check(); err != nil {
		fmt.Printf("::warning::%s: no stat weights in this run: %v\n", what, err)
		return nil
	}
	fmt.Printf("%s: weights over healing power (%.3f HPS a point) from %d items, predicting %.0f%% of held-out differences, off by %.1f HPS:",
		what, w.PerHeal, w.Rows, 100*w.R2, w.RMSE)
	for _, k := range slices.Sorted(maps.Keys(w.Values)) {
		fmt.Printf(" %s %.2f ± %.2f", strings.TrimPrefix(k, "Stat"), w.Values[k], w.SE[k])
	}
	fmt.Println()
	return e
}

// healerWorthBudget: how long a run's set and effect worths may take, both profiles together.
const healerWorthBudget = 4 * time.Minute

// healerWorths measures what the set bonuses and item effects among cands are worth on each run's best set
// (worth.HealerCases), for good taking the set bonuses out of this process: no sim after it. Whatever fails costs a run
// its worths, with a warning, and nothing else.
func healerWorths(res healerResult, cands []search.Candidate, budget time.Duration) {
	all := worth.StripSetBonuses()
	for i := range res.Runs {
		run := &res.Runs[i]
		begin := time.Now()
		w, err := healerWorth(res.Racers[i], run, cands, all, begin.Add(budget/time.Duration(len(res.Runs))))
		if err != nil {
			fmt.Printf("::warning::%s %s: no set or effect worths in this run: %v\n", run.Spec, run.Encounter, err)
			continue
		}
		run.Worth = w
		fmt.Printf("%s %s worths: %d sets, %d item effects, %.4g HPS per EP, %s\n", run.Spec, run.Encounter, len(w.Sets), len(w.Effects),
			w.PerEP, time.Since(begin).Round(time.Second))
	}
}

func healerWorth(r *heal.Racer, run *emit.Run, cands []search.Candidate, all map[int]*core.ItemSet, until time.Time) (w *emit.Worth, err error) {
	defer func() {
		if p := recover(); p != nil {
			w, err = nil, fmt.Errorf("%v", p)
		}
	}()
	cases, skipped, score, err := worth.HealerCases(r, run.Outcome.Best, cands, all)
	if err != nil {
		return nil, err
	}
	values, _, failed, err := worth.Measure(cases, false, worth.Options{TargetPct: 0.05, Max: 1000, Until: until, Score: score})
	if err != nil {
		return nil, err
	}
	w = &emit.Worth{Metric: worth.HPS, Gear: "the run's best set", Upstream: run.Provenance.Upstream,
		Sets: map[int]map[int]emit.WorthValue{}, Effects: map[int]emit.WorthValue{}}
	if run.EP != nil {
		w.PerEP = run.EP.Fit.PerEP
	}
	for i, c := range cases {
		if why, ok := failed[i]; ok {
			skipped[c.Name] = strings.SplitN(why, "\n", 2)[0]
			continue
		}
		v := emit.WorthValue{V: values[i].V, SE: values[i].SE}
		if c.Set == 0 {
			w.Effects[c.Item] = v
			continue
		}
		if w.Sets[c.Set] == nil {
			w.Sets[c.Set] = map[int]emit.WorthValue{}
		}
		w.Sets[c.Set][c.Pieces] = v
	}
	for _, k := range worth.Names(skipped) {
		fmt.Printf("worth not measured: %s: %s\n", k, skipped[k])
	}
	return w, w.Check()
}

// demandText: the demand as Prepped's provenance quotes it: "370 HPS over 53 s, median of 46 UBRS boss kills".
func demandText(d heal.Demand, kills int, dungeon string) string {
	pct := fmt.Sprintf("p%g", d.Pct)
	if d.Pct == 50 {
		pct = "median"
	}
	return fmt.Sprintf("%.0f HPS over %.0f s, %s of %d %s boss kills", d.HPS, d.Seconds, pct, kills, dungeon)
}

// healerFlags: what main parsed, for a healer spec's run.
type healerFlags struct {
	Spec                                       heal.Spec
	Upstream, OutDir, Previous                 string
	PlanIn, PlanOut, MemoIn, MemoOut, EnchPath string
	Exhaustive                                 bool
	Seed                                       int64
	Iterations, K, Rows                        int
	RowItems                                   map[int]bool // narrowed rows (search.Options.RowItems); nil: full rows
	Pct                                        float64
	Cands, All                                 []search.Candidate
	RaidCands                                  []search.Candidate // the raid case's pool (search.SplitRaid), the ones upstream has
	RaidAdded                                  []int
	Estimated                                  []int
	EstimatedRanks                             map[int]int
	ConsPath                                   string // Prepped's consumable plan; none: the build's own
	CandBytes                                  []byte
	Faction                                    string
}

// runHealer: a healer spec's whole run, the healer side of main.
func runHealer(f healerFlags) {
	if f.PlanIn != "" {
		must(fmt.Errorf("%s: a healer run plans no shards (quick mode only), so it has no shard job", f.Spec.Prepped))
	}
	if f.EnchPath != "" {
		fmt.Printf("enchants: %s not used: healer rows are unenchanted (the healer racer can't race enchants)\n", f.EnchPath)
	}
	var cons []profile.Consumable
	consHash := "none"
	if f.ConsPath != "" {
		b, err := os.ReadFile(f.ConsPath)
		must(err)
		consHash = hash(b)
		must(json.Unmarshal(b, &cons))
		_, skipped := profile.Consumes(cons, 0, 0)
		for _, c := range skipped {
			if c.Family != "weapon" { // weapon buffs are fitted per set, not skipped
				fmt.Printf("consumable not simmed (upstream lacks it): %d %s\n", c.ID, c.Name)
			}
		}
	}
	memo := heal.NewMemo()
	if f.MemoIn != "" {
		files, err := filepath.Glob(filepath.Join(f.MemoIn, "*.memo"))
		must(err)
		must(memo.Load(files...))
		fmt.Printf("memo: %d sims from %d files in %s\n", memo.Len(), len(files), f.MemoIn)
	}
	tag := upstreamTag(f.Upstream)
	now := time.Now().UTC()
	fmt.Printf("healer: %s (%s); candidates %d; seed %d; %d iterations per set; K %d; quick mode; demand percentile %v\n",
		f.Spec.Prepped, f.Spec.File(), len(f.Cands), f.Seed, f.Iterations, f.K, f.Pct)
	res, err := healerRuns(healerInputs{Spec: f.Spec, Cands: f.Cands, Consumables: cons, Upstream: f.Upstream, Faction: f.Faction,
		UpstreamTag: tag, Date: now, Seed: f.Seed, Iterations: f.Iterations, K: f.K, Rows: f.Rows, RowItems: f.RowItems, Pct: f.Pct, Memo: memo,
		Exhaustive: f.Exhaustive, RaidCands: f.RaidCands, RaidAdded: f.RaidAdded})
	healerSims.Add(res.Sims)
	must(err)
	name := map[int]string{}
	for _, c := range append(slices.Clone(f.All), f.RaidCands...) {
		name[c.ID] = c.Name
	}
	for i, r := range res.Runs {
		v := res.Verdicts[i]
		fmt.Printf("%s healer vs %s: best set %.1f effective HPS, lasts %v, %.0f%% mana left\n", r.Profile, r.Demand,
			r.Outcome.BestDPS, v.Lasts, 100*v.ManaLeft)
		for _, p := range slices.Sorted(maps.Keys(r.Outcome.Best)) {
			fmt.Printf("  %-10s %6d %s\n", p, r.Outcome.Best[p], name[r.Outcome.Best[p]])
		}
		for _, slot := range slices.Sorted(maps.Keys(r.Outcome.Rows)) {
			ties := 0
			for _, row := range r.Outcome.Rows[slot] {
				if row.Tie {
					ties++
				}
			}
			fmt.Printf("  %s rows: %d, %d ≈ best\n", slot, len(r.Outcome.Rows[slot]), ties)
		}
		fmt.Printf("  filter cases: %d\n", len(r.Cases))
	}
	if f.PlanOut != "" {
		writePlan(f.PlanOut, search.Plan{}) // nothing for shards: the run is done
	}
	if f.MemoOut != "" {
		must(memo.Save(f.MemoOut))
		fmt.Printf("memo: %d sims (%d read back from it) -> %s\n", memo.Len(), memo.Hits.Load(), f.MemoOut)
	}
	if f.OutDir == "" {
		return
	}
	specRow, err := json.Marshal(f.Spec)
	must(err)
	demand, err := heal.DemandFile(heal.Reference)
	must(err)
	demandJSON, err := json.Marshal(demand)
	must(err)
	prov := report.Provenance{
		UpstreamTag: tag, Seed: f.Seed, GoVersion: goVersion(), RunnerImage: runnerImage(os.Getenv),
		LedgerVersion: ledgerVersion(), RunID: env("GITHUB_RUN_ID", "local "+now.Format(time.RFC3339)),
		ItemData: hash(f.CandBytes), Profile: hash(append(specRow, demandJSON...)), Overrides: "none",
		Consumables: consHash, Enchants: "none",
		Settings: &report.Settings{K: f.K},
	}
	key := res.Runs[0].Spec
	for i := range res.Runs {
		res.Runs[i].Estimated = f.Estimated
	}
	// Last of all the sims: it takes the set bonuses out of this process.
	healerWorths(res, append(slices.Clone(f.Cands), f.RaidCands...), healerWorthBudget)
	lua, err := emit.Lua(res.Runs)
	must(err)
	dataPath := filepath.Join(f.OutDir, filepath.FromSlash(emit.Path(key)))
	must(os.MkdirAll(filepath.Dir(dataPath), 0o755))
	must(os.WriteFile(dataPath, lua, 0o644))

	var next []report.Run
	for _, r := range res.Runs {
		rr := report.Run{Metric: report.HPS, Spec: key, Tier: r.Tier, Encounter: r.Encounter, Provenance: prov, Best: r.Outcome.Best,
			BestDPS: r.Outcome.BestDPS, Rows: map[string][]report.Row{}, Names: name, Estimated: f.Estimated,
			WeightRanks: f.EstimatedRanks}
		for slot, rs := range r.Outcome.Rows {
			for _, row := range rs {
				rr.Rows[slot] = append(rr.Rows[slot], report.Row{ID: row.ID, Delta: row.Delta, PairedErr: row.PairedErr, Tie: row.Tie})
			}
		}
		for i, c := range append([]emit.Case{{Filters: r.Reference, Best: r.Outcome.Best, Near: r.Outcome.Near}}, r.Cases...) {
			label := "reference"
			if i > 0 {
				label = caseLabel(c.Filters)
			}
			for _, n := range c.Near {
				rr.Near = append(rr.Near, report.Near{Case: label, Swap: search.Swap(c.Best, n.Set), Delta: n.Delta,
					PairedErr: n.PairedErr, SetID: n.SetID, Pieces: n.Pieces})
			}
		}
		for _, n := range r.Outcome.Misses {
			rr.Misses = append(rr.Misses, report.Near{Case: "reference", Swap: search.Swap(r.Outcome.Best, n.Set),
				Delta: n.Delta, PairedErr: n.PairedErr, SetID: n.SetID, Pieces: n.Pieces})
		}
		next = append(next, rr)
	}
	var old []report.Run
	if f.Previous != "" {
		b, err := os.ReadFile(f.Previous)
		must(err)
		must(json.Unmarshal(b, &old))
	}
	md, changelog := report.Diff(old, next)
	var head strings.Builder
	head.WriteString("> **Healer run** (spec §6): every figure below is **effective HPS**. ")
	head.WriteString("Model: healing against measured demand, not a full healing sim. Quick mode (K ")
	fmt.Fprintf(&head, "%d, %d iterations per set); rows unenchanted; no consumable values.\n>\n", f.K, f.Iterations)
	for _, r := range res.Runs {
		fmt.Fprintf(&head, "> - %s healer: %s\n", r.Profile, r.Demand)
	}
	head.WriteString("\n")
	must(os.WriteFile(filepath.Join(f.OutDir, "report.md"), []byte(head.String()+md), 0o644))
	must(os.WriteFile(filepath.Join(f.OutDir, "changelog.txt"), []byte(changelog+"\n"), 0o644))
	b, err := json.MarshalIndent(next, "", " ")
	must(err)
	must(os.WriteFile(filepath.Join(f.OutDir, "run.json"), b, 0o644))
	fmt.Printf("wrote %s: %s, report.md, changelog.txt, run.json\n", f.OutDir, emit.Path(key))
}

// upstreamTag: the checkout's tag (git describe), as the DPS run stamps it.
func upstreamTag(dir string) string {
	tag, err := exec.Command("git", "-C", dir, "describe", "--tags").Output()
	must(err)
	return strings.TrimSpace(string(tag))
}

func goVersion() string { return runtime.Version() }
