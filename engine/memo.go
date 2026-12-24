package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
)

// Memo is a Racer that remembers its answers by request, so a later job of a sharded run (spec §5 step 3) replays
// what an earlier job already raced instead of racing it again. The engine is deterministic at a fixed seed and
// precision, so a replayed answer is the answer the race would give; the key holds the seed, precision,
// consumable plan and tank profile (boss model, healing, floor) too, so a memo from other settings never answers.
type Memo struct {
	*Racer
	mu      sync.Mutex
	answers map[string]memoAnswer
	Hits    atomic.Int64 // requests answered from the memo

	deferring atomic.Bool // search.Deferrer: a request not in the memo panics with search.Deferred, unraced
}

// SetDeferring (search.Deferrer): with on, a request the memo doesn't hold panics with search.Deferred instead of
// racing (a sharded run's stage leaves the task to a shard job). It returns whether it was on.
func (m *Memo) SetDeferring(on bool) bool { return m.deferring.Swap(on) }

type memoAnswer struct {
	Value    json.RawMessage `json:"value"`
	Baseline float64         `json:"baseline"` // the Racer's BaselineDPS after the request
}

// NewMemo: r with an empty memo.
func NewMemo(r *Racer) *Memo { return &Memo{Racer: r, answers: map[string]memoAnswer{}} }

// Load adds the answers in the memo files at paths (written by Save).
func (m *Memo) Load(paths ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var a map[string]memoAnswer
		if err := json.Unmarshal(b, &a); err != nil {
			return fmt.Errorf("memo %s: %w", p, err)
		}
		for k, v := range a {
			m.answers[k] = v
		}
	}
	return nil
}

// Save writes every answer the memo holds, loaded ones included.
func (m *Memo) Save(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := json.Marshal(m.answers)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Len: the answers held.
func (m *Memo) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.answers)
}

// ask: the answer to (kind, args), from the memo or from run, decoded into out.
func ask[T any](m *Memo, kind string, args any, run func() T) T {
	b, err := json.Marshal(struct {
		Kind        string
		Seed        int64
		Precision   float64
		Consumables any
		Args        any
		Tank        *tank.Profile `json:",omitempty"`
	}{kind, m.Seed, m.precision(), m.Consumables, args, m.Tank})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	key := hex.EncodeToString(sum[:])
	m.mu.Lock()
	a, ok := m.answers[key]
	m.mu.Unlock()
	if ok {
		var out T
		if err := json.Unmarshal(a.Value, &out); err != nil {
			panic(err)
		}
		m.Hits.Add(1)
		m.BaselineDPS = a.Baseline
		return out
	}
	if m.deferring.Load() {
		panic(search.Deferred{})
	}
	out := run()
	v, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	m.mu.Lock()
	m.answers[key] = memoAnswer{Value: v, Baseline: m.BaselineDPS}
	m.mu.Unlock()
	return out
}

func (m *Memo) Race(baseline search.Set, challengers []search.Set) []search.Result {
	return ask(m, "race", []any{baseline, challengers}, func() []search.Result { return m.Racer.Race(baseline, challengers) })
}

func (m *Memo) RaceTop(baseline search.Set, challengers []search.Set, n int) []search.Result {
	return ask(m, "top", []any{baseline, challengers, n}, func() []search.Result { return m.Racer.RaceTop(baseline, challengers, n) })
}

func (m *Memo) RaceEnchants(set search.Set, baseline search.Enchants, challengers []search.Enchants) []search.Result {
	return ask(m, "enchants", []any{set, baseline, challengers}, func() []search.Result {
		return m.Racer.RaceEnchants(set, baseline, challengers)
	})
}

func (m *Memo) RaceEnchanted(baseline search.Set, baseEnchants search.Enchants, challengers []search.Set, enchants []search.Enchants) []search.Result {
	return ask(m, "enchanted", []any{baseline, baseEnchants, challengers, enchants}, func() []search.Result {
		return m.Racer.RaceEnchanted(baseline, baseEnchants, challengers, enchants)
	})
}

func (m *Memo) RacePlans(set search.Set, enchants search.Enchants, pairs []search.PlanPair) []search.Result {
	return ask(m, "plans", []any{set, enchants, pairs}, func() []search.Result { return m.Racer.RacePlans(set, enchants, pairs) })
}

func (m *Memo) DPS(set search.Set, enchants search.Enchants) float64 {
	return ask(m, "dps", []any{set, enchants}, func() float64 { return m.Racer.DPS(set, enchants) })
}
