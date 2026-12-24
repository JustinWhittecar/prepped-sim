package search_test

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// bothRacer: a gear and enchant racer, as engine.Racer is.
type bothRacer interface {
	search.Racer
	search.EnchantRacer
}

// memoRacer: engine.Memo's part in a sharded run, on a fake: answers remembered by request, carried from job to job,
// and with deferring on a request it doesn't hold panics with search.Deferred instead of racing.
type memoRacer struct {
	r         bothRacer
	answers   map[string][]search.Result
	dps       map[string]float64
	deferring bool
	raced     int // requests raced, not replayed
}

func newMemo(r bothRacer, answers map[string][]search.Result, dps map[string]float64) *memoRacer {
	m := &memoRacer{r: r, answers: map[string][]search.Result{}, dps: map[string]float64{}}
	maps.Copy(m.answers, answers)
	maps.Copy(m.dps, dps)
	return m
}

func (m *memoRacer) SetDeferring(on bool) bool {
	was := m.deferring
	m.deferring = on
	return was
}

func ask[T any](m *memoRacer, held map[string]T, key string, run func() T) T {
	if v, ok := held[key]; ok {
		return v
	}
	if m.deferring {
		panic(search.Deferred{})
	}
	m.raced++
	v := run()
	held[key] = v
	return v
}

func (m *memoRacer) Race(base search.Set, cs []search.Set) []search.Result {
	return ask(m, m.answers, fmt.Sprint("race", base, cs), func() []search.Result { return m.r.Race(base, cs) })
}

func (m *memoRacer) DPS(s search.Set, e search.Enchants) float64 {
	return ask(m, m.dps, fmt.Sprint("dps", s, e), func() float64 { return m.r.DPS(s, e) })
}

func (m *memoRacer) RaceEnchants(s search.Set, base search.Enchants, cs []search.Enchants) []search.Result {
	return ask(m, m.answers, fmt.Sprint("enchants", s, base, cs), func() []search.Result { return m.r.RaceEnchants(s, base, cs) })
}

func (m *memoRacer) RaceEnchanted(base search.Set, be search.Enchants, cs []search.Set, es []search.Enchants) []search.Result {
	return ask(m, m.answers, fmt.Sprint("enchanted", base, be, cs, es), func() []search.Result {
		return m.r.RaceEnchanted(base, be, cs, es)
	})
}

func (m *memoRacer) Fits(enchant, item int) bool { return m.r.Fits(enchant, item) }
func (m *memoRacer) Simmed(enchant int) bool     { return m.r.Simmed(enchant) }

// taskWorld: shardWorld (two checks, enchants) with a near-tie item set and a reputation filter on the best chest,
// so every kind of task has work: the reference's and the allowing case's step 5b, the rows, a hiding case and the
// enchant values.
func taskWorld() ([]search.Candidate, batchEnchantRacer) {
	cands, r := shardWorld()
	br := r.(batchEnchantRacer)
	for i := range cands {
		switch cands[i].ID {
		case 501, 502:
			cands[i].Filters = []string{"reputation"}
		case 299: // the PvP neck first by weights: the allowing case's best set differs in quick mode too
			cands[i].WeightRank = 0
		}
	}
	// Set 7 in three more slots: each piece loses 1 to the slot's best, the three together earn 1.2 back.
	for i, slot := range []string{"hands", "legs", "waist"} {
		id := 700 + 10*i
		cands = append(cands, search.Candidate{ID: id + 1, Slot: slot, WeightRank: 1},
			search.Candidate{ID: id + 2, Slot: slot, WeightRank: 2, SetID: 7})
		br.value[id+1], br.value[id+2] = 30, 29
	}
	// The raid case (#48: it ranks rows too): raid set 8, feet 802 and ranged 812 (Onyxia), each 1 behind the
	// slot's best and 10th by weights, so outside K and step 3; together +6, a win outside the tie group. Only step
	// 5b finds it, and the raid case adopts it, then ranks its rows against it in the same task.
	for i, slot := range []string{"feet", "ranged"} {
		id := 800 + 10*i
		cands = append(cands, search.Candidate{ID: id + 1, Slot: slot, WeightRank: 1},
			search.Candidate{ID: id + 3, Slot: slot, WeightRank: 2}, search.Candidate{ID: id + 4, Slot: slot, WeightRank: 3},
			search.Candidate{ID: id + 2, Slot: slot, WeightRank: 10, SetID: 8, Filters: []string{"onyxia"}})
		br.value[id+1], br.value[id+2], br.value[id+3], br.value[id+4] = 30, 29, 20, 20
	}
	bonus := br.bonus
	br.bonus = func(s search.Set) float64 {
		return bonus(s) + setBonus([]int{702, 712, 722}, 3, 1.2)(s) + setBonus([]int{802, 812}, 2, 6)(s)
	}
	return cands, br
}

// taskRowItems: narrowed rows (#48) for the task world: set pieces and the head, feet and ranged slots' items.
func taskRowItems(cands []search.Candidate) map[int]bool {
	out := map[int]bool{}
	for _, c := range cands {
		if c.SetID != 0 || c.Slot == "head" || c.Slot == "feet" || c.Slot == "ranged" {
			out[c.ID] = true
		}
	}
	return out
}

// flowOut: what the command makes of one spec: the reference, the allowing and hiding cases, the enchant values.
type flowOut struct {
	Ref       search.Outcome
	Allow     []search.AllowCase
	Cases     []search.Case
	Raid      search.RaidCase
	RaidCases []search.Case
	Values    map[string][]search.EnchantValue
}

// flow: the command's order (cmd/prepped-sim): the reference, then everything that needs only its best set. The
// candidates' raid items (search.SplitRaid) make the raid case.
func flow(r search.Racer, all []search.Candidate, o search.Options) flowOut {
	var out flowOut
	cands, pool, added := search.SplitRaid(all, nil)
	if out.Ref = search.Run(r, cands, o); out.Ref.Pending {
		return out
	}
	out.Allow = search.Allowing(r, cands, out.Ref.Best, o)
	if len(added) > 0 {
		out.Raid = search.Raid(r, pool, added, out.Ref.Best, o)
	}
	caseOpts := search.Options{K: o.K, Wide: o.Wide, RowItems: o.RowItems, Exclude: o.Exclude, Near: true, Tasks: o.Tasks}
	out.Cases = search.Cases(r, cands, out.Ref.Best, caseOpts)
	if out.Raid.Filters != nil {
		out.RaidCases = search.RaidCases(r, pool, out.Raid.Outcome.Best, caseOpts)
	}
	o.Tasks.Do(r, "enchant values", search.CostEnchants, func() {
		out.Values = search.EnchantValues(r.(search.EnchantRacer), out.Ref.Best, out.Ref.Enchants, shardEnchants())
	})
	return out
}

func taskOpts() search.Options {
	o := shardOpts()
	o.Near = true
	cands, _ := taskWorld()
	o.RowItems = taskRowItems(cands)
	return o
}

// pipeline: the Run workflow on shards shards: prepare, shards-1, combine-1, shards-2, ..., combine-4
// (the last, which races what is left in place). Each job starts from the memo files and shard files of the jobs before it. It
// returns the last stage's output and the requests each job raced.
func pipeline(t *testing.T, cands []search.Candidate, r bothRacer, opts search.Options, shards int) (flowOut, map[string]int) {
	t.Helper()
	last := 2 // quick mode without the wide check: its tasks, then what follows from the raid case
	if opts.Exhaustive {
		last++ // the reference's check first
	}
	if opts.Wide > 0 {
		last++ // the reference's wide check before that
	}
	if opts.Settle > 0 {
		last += 1 + 2*opts.Settle // the reference's rows before the cases, then each pass of its and the raid case's
	}
	answers, dps := map[string][]search.Result{}, map[string]float64{}
	keep := func(m *memoRacer) {
		answers, dps = viaJSON(t, m.answers), viaJSON(t, m.dps)
	}
	var parts []search.Partial
	raced := map[string]int{}
	for stage := 0; ; stage++ {
		m := newMemo(r, answers, dps)
		o := opts
		o.Checks = search.NewStore(parts)
		o.Tasks = &search.Tasks{Defer: stage < last}
		out := flow(m, cands, o)
		raced[fmt.Sprint("stage ", stage)] = m.raced
		keep(m)
		plan := viaJSON(t, search.Plan{Checks: o.Checks.Pending(), Tasks: o.Tasks.Pending()})
		if len(plan.Checks) == 0 && len(plan.Tasks) == 0 {
			return out, raced
		}
		if stage == last {
			t.Fatalf("the last stage left %+v", plan)
		}
		var round []search.Partial
		roundAnswers, roundDPS := map[string][]search.Result{}, map[string]float64{}
		for s := range shards {
			round = append(round, viaJSON(t, plan.Shard(r, s, shards))...)
			// The shard's tasks: the run replayed from the memo, only its own tasks raced.
			sm := newMemo(r, answers, dps)
			sm.deferring = true
			so := opts
			so.Checks = search.NewStore(parts)
			so.Tasks = &search.Tasks{Only: plan.ShardTasks(s, shards)}
			flow(sm, cands, so)
			raced[fmt.Sprint("shard ", stage+1, "-", s)] = sm.raced
			maps.Copy(roundAnswers, viaJSON(t, sm.answers))
			maps.Copy(roundDPS, viaJSON(t, sm.dps))
		}
		parts = append(parts, round...)
		maps.Copy(answers, roundAnswers)
		maps.Copy(dps, roundDPS)
	}
}

func TestShardedTasksGiveTheUnshardedRun(t *testing.T) {
	cands, r := taskWorld()
	quick := taskOpts()
	quick.Exhaustive = false
	wide, wideQuick, wideNew := taskOpts(), quick, quick
	wide.Wide, wideQuick.Wide = 5, 5
	wideNew.Wide, wideNew.WideNew, wideNew.RowBatch, wideNew.RowWork = 5, true, 2, 1.7 // a tank's
	for name, o := range map[string]search.Options{"exhaustive": taskOpts(), "quick": quick, "exhaustive wide": wide,
		"quick wide": wideQuick, "quick wide new batched": wideNew} {
		t.Run(name, func(t *testing.T) { shardedTasks(t, cands, r, o) })
	}
}

func shardedTasks(t *testing.T, cands []search.Candidate, r batchEnchantRacer, opts search.Options) {
	want := flow(r, cands, opts)
	if len(want.Ref.Near) == 0 || len(want.Cases) == 0 || len(want.Allow) == 0 || len(want.Values) == 0 {
		t.Fatalf("the world doesn't exercise every task: near %v, cases %v, allowing %v, values %v",
			want.Ref.Near, want.Cases, want.Allow, want.Values)
	}
	if a := want.Allow[0].Outcome; a.Best["neck"] != 299 || len(a.Near) == 0 {
		t.Fatalf("the allowing case doesn't wear the PvP neck or has no near alternatives: %+v", a)
	}
	if r := want.Raid.Outcome; r.Best["feet"] != 802 || r.Best["ranged"] != 812 || len(r.Rows["feet"]) == 0 || r.Rows["feet"][0].ID != 802 {
		t.Fatalf("the raid case didn't adopt set 8 or rank its rows against it: best %v, feet rows %+v", r.Best, r.Rows["feet"])
	}
	if _, ok := want.Ref.Rows["neck"]; !ok || len(want.Ref.Rows["neck"]) != 1 {
		t.Fatalf("narrowed neck rows = %+v, want the worn neck alone", want.Ref.Rows["neck"])
	}
	for _, shards := range []int{1, 2, 3, 8, 13} {
		t.Run(fmt.Sprint(shards, " shards"), func(t *testing.T) {
			got, raced := pipeline(t, cands, r, opts, shards)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("sharded:\n got %+v\nwant %+v", got, want)
			}
			if a, b := emittedAll(t, got), emittedAll(t, want); a != b {
				t.Fatalf("SimRankings.lua differs:\n%s\nwant:\n%s", a, b)
			}
			// The stage before the last shard round left its tasks to that round's shards, which raced them.
			byShards := 0
			for job, n := range raced {
				if strings.HasPrefix(job, "shard ") {
					byShards += n
				}
			}
			if byShards == 0 {
				t.Fatalf("no shard raced a task: %v", raced)
			}
			// Past the reference's own search nothing races in a one-job stage.
			for stage := 3; stage <= 4; stage++ {
				if n := raced[fmt.Sprint("stage ", stage)]; n != 0 {
					t.Errorf("stage %d raced %d requests itself: %v", stage, n, raced)
				}
			}
		})
	}
}

// emittedAll: SimRankings.lua for a whole flow, cases with their near alternatives.
func emittedAll(t *testing.T, f flowOut) string {
	t.Helper()
	run := emit.Run{Spec: "FERAL_CAT", Tier: "preraid", Encounter: "single", Outcome: f.Ref, EnchantValues: f.Values,
		Provenance: emit.Provenance{Upstream: "v1.0.25", Seed: 1, TierName: "Pre-raid", EncounterName: "single target"}}
	for _, c := range f.Cases {
		run.Cases = append(run.Cases, emit.Case{Filters: c.Combinations, Best: c.Best, Near: c.Near})
	}
	for _, c := range f.Allow {
		run.Cases = append(run.Cases, emit.Case{Filters: [][]string{c.Filters}, Best: c.Outcome.Best, Near: c.Outcome.Near})
	}
	for _, c := range f.RaidCases {
		run.Cases = append(run.Cases, emit.Case{Filters: c.Combinations, Best: c.Best, Near: c.Near, Rows: f.Raid.Outcome.Rows})
	}
	if c := f.Raid; c.Filters != nil {
		run.Cases = append(run.Cases, emit.Case{Filters: c.Filters, Best: c.Outcome.Best, Near: c.Outcome.Near, Rows: c.Outcome.Rows})
	}
	b, err := emit.Lua([]emit.Run{run})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestADeferredTaskIsPendingOnceAndUnraced(t *testing.T) {
	_, r := taskWorld()
	m := newMemo(r, nil, nil)
	tasks := &search.Tasks{Defer: true}
	ran := 0
	for range 2 {
		if tasks.Do(m, "t", 2, func() { ran++; m.Race(search.Set{"head": 101}, []search.Set{{"head": 102}}) }) {
			t.Fatal("a task that needs a race ran in a deferring stage")
		}
	}
	if got := tasks.Pending(); !reflect.DeepEqual(got, []search.Task{{Name: "t", Cost: 2}}) {
		t.Fatalf("pending = %+v, want t once", got)
	}
	if m.raced != 0 || m.deferring {
		t.Fatalf("raced %d, deferring left %v", m.raced, m.deferring)
	}
	// A task the memo can answer runs in the deferring stage.
	m.Race(search.Set{"head": 101}, []search.Set{{"head": 103}})
	if !tasks.Do(m, "u", 1, func() { m.Race(search.Set{"head": 101}, []search.Set{{"head": 103}}) }) {
		t.Fatal("a task the memo answers was deferred")
	}
}

func TestAShardJobRunsOnlyItsTasks(t *testing.T) {
	_, r := taskWorld()
	m := newMemo(r, nil, nil)
	m.deferring = true // the shard's run outside its tasks replays only
	tasks := &search.Tasks{Only: map[string]bool{"mine": true}}
	if tasks.Do(m, "theirs", 1, func() { m.Race(search.Set{"head": 101}, []search.Set{{"head": 109}}) }) || m.raced != 0 {
		t.Fatal("raced another shard's task")
	}
	if !tasks.Do(m, "mine", 1, func() { m.Race(search.Set{"head": 101}, []search.Set{{"head": 102}}) }) || m.raced != 1 {
		t.Fatalf("its own task didn't race (raced %d)", m.raced)
	}
	if !m.deferring {
		t.Fatal("deferring wasn't restored after the task")
	}
	// Another round's task that the memo answers is replayed: what follows from it can go on.
	if !tasks.Do(m, "earlier", 1, func() { m.Race(search.Set{"head": 101}, []search.Set{{"head": 102}}) }) {
		t.Fatal("a task the memo answers wasn't replayed")
	}
	if len(tasks.Pending()) != 0 {
		t.Fatalf("a shard job left %v pending", tasks.Pending())
	}
}

func TestTheShardsShareThePlansWorkByCost(t *testing.T) {
	plan := search.Plan{Tasks: []search.Task{{Name: "big", Cost: 4}, {Name: "a", Cost: 1}, {Name: "b", Cost: 1},
		{Name: "c", Cost: 1}, {Name: "d", Cost: 1}}}
	// Two shards: big alone on one, the four small ones on the other.
	if got := plan.ShardTasks(0, 2); !reflect.DeepEqual(got, map[string]bool{"big": true}) {
		t.Fatalf("shard 0 = %v, want big alone", got)
	}
	if got := plan.ShardTasks(1, 2); len(got) != 4 {
		t.Fatalf("shard 1 = %v, want the 4 small tasks", got)
	}
	if plan.Units() != 5 {
		t.Fatalf("units = %d, want 5", plan.Units())
	}
}

// A racer whose results don't depend on the batch (a tank's) ranks the same rows in batches as in one race, and each
// batch is a task of its own.
func TestRowBatchesGiveTheSameRows(t *testing.T) {
	cands, r := taskWorld()
	plain := r.enchantRacer
	o := taskOpts()
	want := search.Run(plain, cands, o)
	o.RowBatch = 1
	if got := search.Run(plain, cands, o); !reflect.DeepEqual(got, want) {
		t.Fatalf("in batches:\n got %+v\nwant %+v", got, want)
	}
	m := newMemo(r, nil, nil)
	o.Exhaustive, o.Tasks = false, &search.Tasks{Defer: true}
	// The reference's own search races in place in the stage; Tasks defers the rest.
	search.Run(m, cands, o)
	n := 0
	for _, task := range o.Tasks.Pending() {
		if strings.HasPrefix(task.Name, "rows reference head ") {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("head rows are %d tasks, want one a batch: %+v", n, o.Tasks.Pending())
	}
}
