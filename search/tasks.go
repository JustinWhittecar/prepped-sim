package search

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Tasks split across parallel jobs (spec §5 step 5b, §2). A task is a piece of a run that needs only what the stage
// running it already knows (a filter case's near alternatives once its best set is final, a slot's rows, a hiding
// case, an allowing or raid case's whole search, the consumable or enchant values), but races a chain of its own. A stage with a shard round after it leaves
// every task it can't replay to that round's shard jobs; a shard job runs the run up to its tasks, replaying
// everything else, and races them in full; the next stage replays them. A task always races whole, as the same race
// calls in the same order, so where it races never changes its answers: it moves work, never results.

// Deferrer is a Racer that can refuse to race (engine.Memo): with Deferring on, a request it can't answer without
// racing (one not in its memo) panics with Deferred instead.
type Deferrer interface {
	// SetDeferring turns deferring on or off and returns whether it was on.
	SetDeferring(on bool) bool
}

// Deferred is what a Deferrer panics with when it won't race a request.
type Deferred struct{}

func (Deferred) Error() string { return "search: a race was deferred to a shard job" }

// Task is one task a stage left to the next shard round.
type Task struct {
	Name string  `json:"name"`
	Cost float64 `json:"cost"` // its expected cost in chunk races, to balance the shards; never read for a result
}

// Tasks is where a run's tasks race. nil, or the zero value, races each in place (an unsharded run, the last stage).
type Tasks struct {
	// Defer: a stage with a shard round after it. A task whose races aren't all replayed leaves to Pending, unraced.
	Defer bool
	// Only: a shard job. Only these tasks run, racing; the others are skipped. Outside them every race must replay
	// (the Racer defers, so a miss panics: the shard was handed a run its stage hadn't made).
	Only map[string]bool

	pending []Task
	ran     map[string]bool
	depth   int
}

// NotRun: a shard job's tasks (Only) that never ran, sorted: the run before them stopped short.
func (t *Tasks) NotRun() []string {
	var out []string
	for name := range t.Only {
		if !t.ran[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Pending: the tasks left to shard jobs, in the order met (each once).
func (t *Tasks) Pending() []Task {
	if t == nil {
		return nil
	}
	return slices.Clone(t.pending)
}

// Do runs task name, f, through r: in place, or not at all. False: f's results are not known (it was deferred or
// skipped). A task inside a task is part of it.
func (t *Tasks) Do(r Racer, name string, cost float64, f func()) bool {
	if t == nil || t.depth > 0 || (!t.Defer && t.Only == nil) {
		f()
		return true
	}
	d, ok := r.(Deferrer)
	if !ok {
		panic(fmt.Sprintf("search: task %s: a sharded run's Racer must be a Deferrer", name))
	}
	if t.Only != nil {
		if !t.Only[name] {
			// Another round's task may be what mine follows from (a case's rows need its best set): replay it if the
			// memo holds it all.
			was := d.SetDeferring(true)
			defer d.SetDeferring(was)
			t.depth++
			defer func() { t.depth-- }()
			return replay(f)
		}
		was := d.SetDeferring(false)
		defer d.SetDeferring(was)
		t.depth++
		defer func() { t.depth-- }()
		f()
		if t.ran == nil {
			t.ran = map[string]bool{}
		}
		t.ran[name] = true
		return true
	}
	was := d.SetDeferring(true)
	defer d.SetDeferring(was)
	t.depth++
	defer func() { t.depth-- }()
	return t.try(name, cost, f)
}

// replayed runs f, races between tasks that a stage makes in place. False: this is a shard job and the memo doesn't
// hold them (it raced every task they follow from itself, so no stage has got here yet): the run stops there.
func (t *Tasks) replayed(f func()) bool {
	if t == nil || t.Only == nil || t.depth > 0 {
		f()
		return true
	}
	return replay(f)
}

// try: f, or false if it hit a deferred race (then recorded pending).
func (t *Tasks) try(name string, cost float64, f func()) bool {
	if replay(f) {
		return true
	}
	if !slices.ContainsFunc(t.pending, func(p Task) bool { return p.Name == name }) {
		t.pending = append(t.pending, Task{Name: name, Cost: cost})
	}
	return false
}

// replay: f, or false if it hit a deferred race.
func replay(f func()) (done bool) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(Deferred); !ok {
				panic(p)
			}
			done = false
		}
	}()
	f()
	return true
}

// Task costs, in chunk races (a chunk of 1024 combinations raced for its top 5), fitted to the shard jobs of the
// 2026-12-20 full rerun (bear, both Protections, cat, Enhancement: their .timing files, #84). A lane is one challenger
// raced in place: about 12 s on bear and 15 s on Paladin Protection at 2%, 8 s on cat, where a chunk took about 80 s.
// Only the balance of the shards reads them.
const (
	CostLane     = 0.1 // one rows lane at the search's precision
	CostNear     = 6   // the reference's step 5b: the in-place race of every unworn set piece, then the alternatives
	CostSearch   = 18  // a case's search, step 5b and enchants, without its step 3
	CostValues   = 3   // the consumable values
	CostEnchants = 5   // the enchant values
	costChunk    = 1.0
)

// rowsCost: a rows race of lanes challengers, each work times a search lane (0: 1).
func rowsCost(lanes int, work float64) float64 {
	if work == 0 {
		work = 1
	}
	return CostLane * float64(lanes) * work
}

// caseCost: a hiding case: its reopen, wide check and step 5b, by how many items it lost.
func caseCost(removed int) float64 { return 4 + 2*float64(removed) }

// searchCost: a whole case: CostSearch, plus its step 3's chunks if it has one (each slot's top 2 combined).
func searchCost(groups []group, opts Options) float64 {
	cost := float64(CostSearch)
	if !opts.Exhaustive {
		return cost
	}
	slots := 0
	for _, g := range groups {
		if g.seed && len(g.moves) > 1 {
			slots++
		}
	}
	if opts.ExhaustiveSlots > 0 {
		slots = min(slots, opts.ExhaustiveSlots)
	}
	chunk := opts.ExhaustiveChunk
	if chunk <= 0 {
		chunk = ChunkSize
	}
	return cost + costChunk*math.Ceil(math.Exp2(float64(slots))/float64(chunk))
}

// unit: one piece of a shard round's work, a chunk race or a task.
type unit struct {
	check, chunk int // the check's index in the plan, and the chunk's; -1 for a task
	task         string
	cost         float64
}

// units: the plan's chunks then its tasks, each to a shard: the costliest first, each to the shard with the least
// so far (ties to the lowest index). Any assignment gives the same results; this one only balances the shards.
func (p Plan) units(shards int) [][]unit {
	var all []unit
	for i, c := range p.Checks {
		for j := range c.Chunks() {
			all = append(all, unit{check: i, chunk: j, cost: costChunk})
		}
	}
	for _, t := range p.Tasks {
		all = append(all, unit{check: -1, chunk: -1, task: t.Name, cost: t.Cost})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].cost > all[j].cost })
	out := make([][]unit, shards)
	load := make([]float64, shards)
	for _, u := range all {
		s := 0
		for i := range load {
			if load[i] < load[s] {
				s = i
			}
		}
		out[s] = append(out[s], u)
		load[s] += u.cost
	}
	return out
}

// ShardTasks: the tasks that fall to shard (0-based) of shards.
func (p Plan) ShardTasks(shard, shards int) map[string]bool {
	checkShard(shard, shards)
	out := map[string]bool{}
	for _, u := range p.units(shards)[shard] {
		if u.check < 0 {
			out[u.task] = true
		}
	}
	return out
}

// Units: how many pieces of work the plan has, chunks and tasks: the most shards it can use.
func (p Plan) Units() int { return p.Chunks() + len(p.Tasks) }

func checkShard(shard, shards int) {
	if shards < 1 || shard < 0 || shard >= shards {
		panic(fmt.Sprintf("search: shard %d of %d", shard, shards))
	}
}
