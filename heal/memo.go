package heal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/JustinWhittecar/prepped-sim/search"
	googleProto "google.golang.org/protobuf/proto"
)

// Memo holds each set's sim output (SimOutput) by request, across the stages of a staged run (spec §5, issue #4),
// as engine.Memo does for the DPS racer: a stage writes every sim it ran (-memo-out), the next stage reads them
// (-memo-in) and replays them instead of simming again. The healer racer's races are all derived from its sets'
// outputs, so remembering the outputs replays every race, the enchant-free rows and step 5b's alternatives
// included. Upstream is deterministic at a fixed seed, so a replayed output is the one the sim would give; the key
// holds everything that changes it (Racer.key), so an answer for other settings never replays.
//
// A memo file is JSON: { key: SimOutput }. engine.Memo's files hold DPS races and are another format; a run reads
// only the memo files its own stages wrote.
type Memo struct {
	mu       sync.Mutex
	answers  map[string]SimOutput
	inflight map[string]chan struct{} // sims running now, closed when their answer is in
	Hits     atomic.Int64             // sims answered from the memo
}

// NewMemo: an empty memo.
func NewMemo() *Memo {
	return &Memo{answers: map[string]SimOutput{}, inflight: map[string]chan struct{}{}}
}

// do: key's answer, from the memo, or from sim (then remembered). A key already being simmed waits for that sim
// instead of running its own, so a set raced twice at once is simmed once.
func (m *Memo) do(key string, sim func() SimOutput) SimOutput {
	for {
		m.mu.Lock()
		if out, ok := m.answers[key]; ok {
			m.mu.Unlock()
			m.Hits.Add(1)
			return out
		}
		ch, running := m.inflight[key]
		if !running {
			ch = make(chan struct{})
			m.inflight[key] = ch
			m.mu.Unlock()
			break
		}
		m.mu.Unlock()
		<-ch
	}
	var out SimOutput
	defer func() { // a sim that panics releases its waiters, which then sim it themselves
		m.mu.Lock()
		ch := m.inflight[key]
		delete(m.inflight, key)
		m.mu.Unlock()
		close(ch)
	}()
	out = sim()
	m.mu.Lock()
	m.answers[key] = out
	m.mu.Unlock()
	return out
}

// Load adds the answers in the memo files at paths (written by Save).
func (m *Memo) Load(paths ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var a map[string]SimOutput
		if err := json.Unmarshal(b, &a); err != nil {
			return fmt.Errorf("healer memo %s: %w", p, err)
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

// key: the memo key of set wearing enchants: a hash of every input of its sim. The player (talents, rotation,
// race, options), Prepped's consumable plan, the seed and iterations, and the demand's fight (length, the profile
// and so its target dummies) change the output; the demand's HPS and overhealing don't (the model applies them
// after the sim), so the tank and group profiles share nothing but a fight of the same shape would.
func (r *Racer) key(set search.Set, enchants search.Enchants) string {
	player, err := googleProto.MarshalOptions{Deterministic: true}.Marshal(r.Player)
	if err != nil {
		panic(err)
	}
	b, err := json.Marshal(struct {
		Kind        string
		Player      []byte
		Consumables any
		Seed        int64
		Iterations  int
		Seconds     float64
		Dummies     int32
		Set         string
	}{"heal", player, r.Consumables, r.Seed, r.Iterations, r.Demand.Seconds, r.dummies(), setKey(set, enchants)})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
