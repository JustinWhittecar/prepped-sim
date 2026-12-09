package search_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// batchRacer: a fakeRacer whose results depend on which challengers race together, as upstream's adaptive racing
// does (a lane's iteration count, and so its mean, depends on the field it runs in). Every result moves by
// 0.001 x the number of challengers in its race. Sharding is only exact if every race call is the same call
// whatever the shard count.
type batchRacer struct{ fakeRacer }

func (b batchRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	out := b.fakeRacer.Race(baseline, challengers)
	for i := range out {
		out[i].Delta += 0.001 * float64(len(challengers))
	}
	return out
}

func TestBatchRacerDependsOnTheBatch(t *testing.T) {
	// The fake must be able to tell a sharding that changes the races from one that doesn't.
	r := batchRacer{fakeRacer{value: map[int]float64{1: 10, 2: 11, 3: 12}, pairedErr: 1}}
	base := search.Set{"head": 1}
	alone := r.Race(base, []search.Set{{"head": 2}})[0].Delta
	together := r.Race(base, []search.Set{{"head": 2}, {"head": 3}})[0].Delta
	if alone == together {
		t.Fatalf("head 2 alone %v = with head 3 %v: the fake doesn't depend on the batch", alone, together)
	}
}

// shardWorld: 6 slots with a runner-up each (2^6 - 1 = 63 combinations, 8 chunks of 8), one PvP item so the
// allowing case runs a check of its own, and items that do more together than apart so step 3 moves the set.
func shardWorld() ([]search.Candidate, search.Racer) {
	var cands []search.Candidate
	value := map[int]float64{}
	for i, slot := range []string{"head", "neck", "shoulder", "back", "chest", "wrist"} {
		for j := 1; j <= 3; j++ {
			id := (i+1)*100 + j
			cands = append(cands, search.Candidate{ID: id, Slot: slot, WeightRank: j})
			value[id] = 50 - 2*float64(j) - float64(i)/10
		}
	}
	// A PvP neck better than any other: the reference leaves it out, the allowing case wears it.
	cands = append(cands, search.Candidate{ID: 299, Slot: "neck", WeightRank: 4, Filters: []string{"pvp"}})
	value[299] = 60
	bonus := func(s search.Set) float64 {
		return together(10, 102, 202)(s) + together(9, 302, 402)(s) + together(8, 502, 602)(s)
	}
	fit := func(ids ...int) []int { return ids }
	return cands, batchEnchantRacer{enchantRacer{
		fakeRacer: fakeRacer{value: value, pairedErr: 1, bonus: bonus},
		enchant:   map[int]float64{9001: 3, 9002: 1, 9003: 2},
		fit:       map[int][]int{9001: fit(101, 102, 103), 9002: fit(101, 102, 103), 9003: fit(501, 502, 503)},
	}}
}

// shardEnchants: two head enchants (one a reputation enchant, hidden by no reference filter here) and a chest one.
func shardEnchants() []search.Enchant {
	return []search.Enchant{
		{ID: 9001, Name: "Head A", Slot: "head"}, {ID: 9002, Name: "Head B", Slot: "head", Filters: []string{"reputation"}},
		{ID: 9003, Name: "Chest A", Slot: "chest"},
	}
}

// batchEnchantRacer: batchRacer's batch-dependent gear races, with enchantRacer's enchants (step 4 and the values).
type batchEnchantRacer struct{ enchantRacer }

func (b batchEnchantRacer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	return batchRacer{b.fakeRacer}.Race(baseline, challengers)
}

func shardOpts() search.Options {
	return search.Options{K: 3, Rows: 3, Exclude: map[string]bool{"pvp": true}, Exhaustive: true, ExhaustiveChunk: 8,
		Enchants: shardEnchants()}
}

// viaJSON: what a shard job uploads and the next job reads back.
func viaJSON[T any](t *testing.T, v T) T {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// shardRound: race every pending check of plan on shards shards, each shard's partials through JSON.
func shardRound(t *testing.T, r search.Racer, plan search.Plan, shards int) []search.Partial {
	t.Helper()
	plan = viaJSON(t, plan)
	var all []search.Partial
	for s := range shards {
		all = append(all, viaJSON(t, plan.Shard(r, s, shards))...)
	}
	return all
}

func TestShardedRunEqualsTheUnshardedRun(t *testing.T) {
	cands, r := shardWorld()
	opts := shardOpts()
	want := search.Run(r, cands, opts)
	wantAllow := search.Allowing(r, cands, want.Best, opts)
	if want.Check == nil || want.Best["head"] != 102 {
		t.Fatalf("unsharded: check %v, best %v: step 3 should move the set to head 102", want.Check, want.Best)
	}

	for _, shards := range []int{1, 2, 3, 8, 13} {
		t.Run(fmt.Sprint(shards, " shards"), func(t *testing.T) {
			// Round 1: the reference's check is pending; its shards race it.
			o := opts
			o.Checks = search.NewStore(nil)
			if first := search.Run(r, cands, o); !first.Pending {
				t.Fatalf("round 1 isn't pending: %+v", first)
			}
			parts := shardRound(t, r, search.Plan{Checks: o.Checks.Pending()}, shards)

			// Round 2: the reference completes; the allowing case's check is pending.
			o.Checks = search.NewStore(parts)
			got := search.Run(r, cands, o)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("reference:\n got %+v\nwant %+v", got, want)
			}
			if allow := search.Allowing(r, cands, got.Best, o); len(allow) != 1 || !allow[0].Outcome.Pending {
				t.Fatalf("round 2 allowing case isn't pending: %+v", allow)
			}
			parts = append(parts, shardRound(t, r, search.Plan{Checks: o.Checks.Pending()}, shards)...)

			// The final job: every check known.
			o.Checks = search.NewStore(parts)
			got = search.Run(r, cands, o)
			gotAllow := search.Allowing(r, cands, got.Best, o)
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(gotAllow, wantAllow) {
				t.Fatalf("final:\n got %+v %+v\nwant %+v %+v", got, gotAllow, want, wantAllow)
			}
			if p := o.Checks.Pending(); len(p) != 0 {
				t.Fatalf("final job left %d checks pending", len(p))
			}
			// What ships: the same SimRankings.lua, byte for byte, enchant values included (the last stage makes them).
			er := r.(search.EnchantRacer)
			gotValues := search.EnchantValues(er, got.Best, got.Enchants, shardEnchants())
			wantValues := search.EnchantValues(er, want.Best, want.Enchants, shardEnchants())
			if len(wantValues) == 0 || len(want.Enchants) == 0 {
				t.Fatalf("no enchants worn (%v) or valued (%v): the test can't compare them", want.Enchants, wantValues)
			}
			a, b := emitted(t, got, gotAllow, gotValues), emitted(t, want, wantAllow, wantValues)
			if !strings.Contains(string(b), "9002") {
				t.Fatalf("the reputation enchant 9002 isn't in the enchants section:\n%s", b)
			}
			if string(a) != string(b) {
				t.Fatalf("SimRankings.lua differs:\n%s\nwant:\n%s", a, b)
			}
		})
	}
}

func TestShardsSplitTheChunksWithoutOverlap(t *testing.T) {
	cands, r := shardWorld()
	o := shardOpts()
	o.Checks = search.NewStore(nil)
	search.Run(r, cands, o)
	plan := search.Plan{Checks: o.Checks.Pending()}
	if plan.Chunks() != 8 {
		t.Fatalf("plan has %d chunks, want 63 combinations in chunks of 8 = 8", plan.Chunks())
	}
	for _, shards := range []int{1, 3, 8, 13} {
		seen := map[string]int{}
		for s := range shards {
			for _, p := range plan.Shard(r, s, shards) {
				seen[fmt.Sprint(p.Key, p.Chunk)]++
			}
		}
		if len(seen) != 8 {
			t.Fatalf("%d shards raced %d chunks, want 8", shards, len(seen))
		}
		for k, n := range seen {
			if n != 1 {
				t.Fatalf("%d shards raced chunk %s %d times", shards, k, n)
			}
		}
	}
}

func TestAMissingChunkFailsTheRun(t *testing.T) {
	// A shard that never uploaded must stop the run, not quietly drop its combinations.
	cands, r := shardWorld()
	o := shardOpts()
	o.Checks = search.NewStore(nil)
	search.Run(r, cands, o)
	parts := search.Plan{Checks: o.Checks.Pending()}.Shard(r, 0, 1)
	parts = slices.DeleteFunc(parts, func(p search.Partial) bool { return p.Chunk == 3 })

	defer func() {
		if recover() == nil {
			t.Fatal("a check with chunk 3 missing ran to the end")
		}
	}()
	o.Checks = search.NewStore(parts)
	search.Run(r, cands, o)
}

func TestExhaustiveSlotsCapsTheCombinations(t *testing.T) {
	// Test-only: only the first 2 slots (by name: back, chest) get a runner-up, so 2^2 - 1 = 3 combinations.
	cands, r := shardWorld()
	var calls []int
	racer := countingRacer{r.(batchEnchantRacer).fakeRacer, &calls}
	o := shardOpts()
	o.ExhaustiveSlots, o.Rows, o.Enchants = 2, 0, nil
	o.Checks = search.NewStore(nil)
	search.Run(racer, cands, o)
	plan := search.Plan{Checks: o.Checks.Pending()}
	if len(plan.Checks) != 1 || len(plan.Checks[0].Combos) != 3 {
		t.Fatalf("plan = %+v, want one check of 3 combinations", plan)
	}
	for _, c := range plan.Checks[0].Combos {
		for _, slot := range []string{"head", "neck", "shoulder", "wrist"} {
			if c[slot] != plan.Checks[0].Base[slot] {
				t.Fatalf("combination %v moves %s, outside the first 2 slots", c, slot)
			}
		}
	}
}

// emitted: SimRankings.lua for a reference outcome and its allowing cases, as the command assembles it.
func emitted(t *testing.T, out search.Outcome, allow []search.AllowCase, values map[string][]search.EnchantValue) []byte {
	t.Helper()
	run := emit.Run{Spec: "FERAL_CAT", Tier: "preraid", Encounter: "single", Outcome: out, EnchantValues: values,
		Provenance: emit.Provenance{Upstream: "v1.0.25", Seed: 1, TierName: "Pre-raid", EncounterName: "single target"}}
	for _, c := range allow {
		run.Cases = append(run.Cases, emit.Case{Filters: [][]string{c.Filters}, Best: c.Outcome.Best})
	}
	b, err := emit.Lua([]emit.Run{run})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAShardJobIgnoresItsSiblingsChunks(t *testing.T) {
	// A shard job downloads every hand-off uploaded so far, and a sibling in its own round may already have
	// finished (runs 48264044101 and five more, 2026-12-09: shard-2-4 started 4 minutes late and read shard-2-0's
	// chunk of an allowing case's check). The stage that made the plan had none of the plan's chunks, so the shard
	// job's replay must see that check as pending, not as one with chunks missing.
	cands, r := shardWorld()
	o := shardOpts()
	o.Checks = search.NewStore(nil)
	search.Run(r, cands, o)
	parts := shardRound(t, r, search.Plan{Checks: o.Checks.Pending()}, 1)

	// The stage after round 1: the reference completes, the allowing case's check is round 2's plan.
	o.Checks = search.NewStore(parts)
	ref := search.Run(r, cands, o)
	search.Allowing(r, cands, ref.Best, o)
	plan := viaJSON(t, search.Plan{Checks: o.Checks.Pending()})
	if plan.Chunks() < 2 {
		t.Fatalf("round 2's plan has %d chunks: the test needs a check split over shards", plan.Chunks())
	}
	sibling := plan.Shard(r, 0, plan.Chunks()) // one finished sibling: one chunk of the check

	// A shard job of round 2 replays the run with round 1's partials and the sibling's.
	o.Checks = plan.Store(append(slices.Clone(parts), sibling...))
	got := search.Run(r, cands, o)
	if !reflect.DeepEqual(got.Best, ref.Best) {
		t.Fatalf("the reference replayed to %v, want %v", got.Best, ref.Best)
	}
	if allow := search.Allowing(r, cands, got.Best, o); len(allow) != 1 || !allow[0].Outcome.Pending {
		t.Fatalf("the allowing case isn't pending in the shard job: %+v", allow)
	}
}
