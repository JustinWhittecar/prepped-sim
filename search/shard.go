package search

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
)

// Step 3 split across parallel jobs (spec §5 step 3, §2). The exhaustive check's combinations are cut into chunks of
// a fixed size, in a fixed order; each chunk is one race against step 2's set that returns its top ChunkTop rows; the
// rows of every chunk, best first, are cut to Finalists and raced once more together, and that race decides the check.
// Upstream's racing is adaptive, so a challenger's result depends on the field it runs in: only the chunks, never the
// shard count, decide which challengers race together. A shard races whole chunks, so any number of shards (1
// included: an unsharded run races every chunk itself) makes the same race calls and gets the same answer.

// ChunkSize: combinations per chunk race, by default. 2^14 combinations make 16 chunks.
const ChunkSize = 1024

// ChunkTop: the rows each chunk race returns (upstream's default top results).
const ChunkTop = 5

// Finalists: the chunk rows, best by Delta first, raced together to decide the check.
const Finalists = 40

// TopRacer is a Racer that can race for the top n alone: weak challengers drop out early (upstream's culling), so a
// big field costs far less than racing every row to the end. The result holds at most n rows, best first. A Racer
// without it races every row and keeps the top n.
type TopRacer interface {
	RaceTop(baseline Set, challengers []Set, n int) []Result
}

// raceTop: the top n of challengers raced against baseline, best Delta first (equal Deltas in challenger order).
func raceTop(r Racer, baseline Set, challengers []Set, n int) []Result {
	if len(challengers) == 0 {
		return nil
	}
	if tr, ok := r.(TopRacer); ok {
		return tr.RaceTop(baseline, challengers, n)
	}
	out := r.Race(baseline, challengers)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Delta > out[j].Delta })
	return out[:min(n, len(out))]
}

// Check is one exhaustive check's work: every combination raced against Base, step 2's set, in chunks of Chunk.
type Check struct {
	Key    string `json:"key"` // a hash of the rest: partials name the check they belong to by it
	Base   Set    `json:"base"`
	Combos []Set  `json:"combos"`
	Chunk  int    `json:"chunk"`
}

func newCheck(base Set, combos []Set, chunk int) Check {
	c := Check{Base: base, Combos: combos, Chunk: chunk}
	b, err := json.Marshal(struct {
		Base   Set
		Combos []Set
		Chunk  int
		Top    int
	}{base, combos, chunk, ChunkTop})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	c.Key = hex.EncodeToString(sum[:])
	return c
}

// Chunks: how many chunk races the check takes.
func (c Check) Chunks() int { return (len(c.Combos) + c.Chunk - 1) / c.Chunk }

// race: chunk i's race.
func (c Check) race(r Racer, i int) Partial {
	combos := c.Combos[i*c.Chunk : min((i+1)*c.Chunk, len(c.Combos))]
	return Partial{Key: c.Key, Chunk: i, Results: raceTop(r, c.Base, combos, ChunkTop)}
}

// Partial is one chunk race's top rows: what a shard job hands on.
type Partial struct {
	Key     string   `json:"key"`
	Chunk   int      `json:"chunk"`
	Results []Result `json:"results"`
}

// Plan: the checks and tasks (tasks.go) a run is waiting for.
type Plan struct {
	Checks []Check `json:"checks"`
	Tasks  []Task  `json:"tasks,omitempty"`
}

// Chunks: every check's chunks, the work a round of shards shares.
func (p Plan) Chunks() int {
	n := 0
	for _, c := range p.Checks {
		n += c.Chunks()
	}
	return n
}

// Shard: the chunks that fall to shard (0-based) of shards, raced, in plan order. The plan's chunks and tasks are
// dealt to the shards by cost (units); which shard races a chunk never changes its result.
func (p Plan) Shard(r Racer, shard, shards int) []Partial {
	checkShard(shard, shards)
	var mine []unit
	for _, u := range p.units(shards)[shard] {
		if u.check >= 0 {
			mine = append(mine, u)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool {
		if mine[i].check != mine[j].check {
			return mine[i].check < mine[j].check
		}
		return mine[i].chunk < mine[j].chunk
	})
	var out []Partial
	for _, u := range mine {
		out = append(out, p.Checks[u.check].race(r, u.chunk))
	}
	return out
}

// Store holds the partials earlier jobs raced, for a run's checks (Options.Checks), and the checks it found none for.
type Store struct {
	parts   map[string]map[int]Partial // by check key, then chunk
	pending []Check
}

// NewStore: a store of parts (from any number of shards and rounds; a repeated chunk keeps its first copy).
func NewStore(parts []Partial) *Store {
	s := &Store{parts: map[string]map[int]Partial{}}
	for _, p := range parts {
		if s.parts[p.Key] == nil {
			s.parts[p.Key] = map[int]Partial{}
		}
		if _, ok := s.parts[p.Key][p.Chunk]; !ok {
			s.parts[p.Key][p.Chunk] = p
		}
	}
	return s
}

// Pending: the checks the run asked for that the store has no partials of, in the order asked (each once).
func (s *Store) Pending() []Check { return slices.Clone(s.pending) }

// lookup: c's partials in chunk order; none at all is pending (recorded, false). Some but not all panics: a shard's
// results are missing, and the check must not quietly lose its combinations.
func (s *Store) lookup(c Check) ([]Partial, bool) {
	got := s.parts[c.Key]
	if len(got) == 0 {
		if !slices.ContainsFunc(s.pending, func(p Check) bool { return p.Key == c.Key }) {
			s.pending = append(s.pending, c)
		}
		return nil, false
	}
	out := make([]Partial, c.Chunks())
	var missing []int
	for i := range out {
		p, ok := got[i]
		if !ok {
			missing = append(missing, i)
		}
		out[i] = p
	}
	if len(missing) > 0 || len(got) != len(out) {
		panic(fmt.Sprintf("search: check %s has %d of %d chunks (missing %v)", c.Key[:12], len(got), len(out), missing))
	}
	return out, true
}

// finalists: the top Finalists rows over every chunk, best Delta first (equal Deltas in chunk, then row order).
func finalists(parts []Partial) []Set {
	var all []Result
	for _, p := range parts {
		all = append(all, p.Results...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Delta > all[j].Delta })
	var out []Set
	for _, r := range all[:min(Finalists, len(all))] {
		out = append(out, r.Set)
	}
	return out
}

// Store: the store a shard job of p replays the run with, the one the stage that made p had: parts without any of
// p's own checks. A shard job reads every hand-off uploaded so far, so a sibling of its round that finished first
// may have handed on some of p's chunks; counted, a check of p would have chunks missing instead of being pending.
func (p Plan) Store(parts []Partial) *Store {
	return NewStore(slices.DeleteFunc(slices.Clone(parts), func(part Partial) bool {
		return slices.ContainsFunc(p.Checks, func(c Check) bool { return c.Key == part.Key })
	}))
}
