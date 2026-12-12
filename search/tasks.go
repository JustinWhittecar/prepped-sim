package search

import (
	"fmt"
	"slices"
	"sort"
)

// Tasks split across parallel jobs (spec §5 step 5b, §2). A task is a piece of a run that needs only what the stage
// running it already knows (a filter case's near alternatives once its best set is final, a slot's rows, a hiding
// case, the consumable or enchant values), but races a chain of its own. A stage with a shard round after it leaves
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
			return false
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

// try: f, or false if it hit a deferred race (then recorded pending).
func (t *Tasks) try(name string, cost float64, f func()) (done bool) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(Deferred); !ok {
				panic(p)
			}
			if !slices.ContainsFunc(t.pending, func(p Task) bool { return p.Name == name }) {
				t.pending = append(t.pending, Task{Name: name, Cost: cost})
			}
			done = false
		}
	}()
	f()
	return true
}

// Task costs, in chunk races (a chunk of 1024 combinations raced for its top 5), measured on cat 2026-12-07; only
// the balance of the shards reads them.
const (
	CostNear     = 4   // a case's step 5b: the in-place race of every unworn set piece, then the alternatives
	CostRows     = 0.3 // one slot's rows, at rowsAt items per slot (rowsCost scales it)
	CostCase     = 5   // a hiding case: its reopen and its step 5b
	CostValues   = 0.2 // the consumable values
	CostEnchants = 1   // the enchant values
	costChunk    = 1.0
)

// rowsAt: the rows per slot CostRows was measured at (emit.Rows).
const rowsAt = 15

// rowsCost: one slot's rows at n items per slot: CostRows, scaled with n.
func rowsCost(n int) float64 { return CostRows * float64(max(n, 1)) / rowsAt }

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
