// Command prepped-sim runs the search (spec §5) for one spec on upstream's engine.
//
//	prepped-sim -candidates feral_cat.json -upstream ../src/forever -k 2
//
// Milestone 1 tracer: feral cat only; the player (race, talents, rotation) comes from the spec map, the consumables
// from Prepped's plan.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/ledger"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
)

func main() {
	candPath := flag.String("candidates", "", "Prepped's candidate export (tools/sim_export.lua)")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables)")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of the spec map (profile/specmap.json)")
	k := flag.Int("k", 2, "candidates tried per slot")
	rows := flag.Int("rows", 0, "items ranked per slot (0: no rows)")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	precision := flag.Float64("precision", 0.2, "target error, percent of the mean")
	flag.Parse()

	log.SetOutput(io.Discard) // upstream logs every race
	gate()
	var all []search.Candidate
	b, err := os.ReadFile(*candPath)
	must(err)
	must(json.Unmarshal(b, &all))
	// Only items the engine has are raced (it refuses any other); the rest are "estimated": ranked by weights.
	dbPath := filepath.Join(*upstream, "assets/database/db.json")
	db, err := os.Open(dbPath)
	must(err)
	up, err := crosscheck.LoadUpstream(db)
	must(err)
	var cands []search.Candidate
	for _, c := range all {
		if _, ok := up[c.ID]; ok {
			cands = append(cands, c)
		}
	}
	fmt.Printf("upstream: %s (%d items); %d of %d candidates estimated (not in it)\n", dbPath, len(up), len(all)-len(cands), len(all))

	player, err := profile.SpecPlayer(*spec, *upstream)
	must(err)
	var cons []profile.Consumable
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		must(json.Unmarshal(b, &cons))
		_, skipped := profile.Consumes(cons, 0)
		for _, c := range skipped {
			if c.Family != "weapon" { // weapon buffs are fitted per set, not skipped
				fmt.Printf("consumable not simmed (upstream lacks it): %d %s\n", c.ID, c.Name)
			}
		}
	}
	racer := &engine.Racer{Player: player, Consumables: cons, Seed: *seed, Precision: *precision}
	fmt.Printf("candidates: %s (%d); spec: %s; seed %d; precision %.2f%%; K %d\n", *candPath, len(cands), *spec, *seed, *precision, *k)

	start := time.Now()
	// The reference filters (spec §4, owner 2026-12-04): no PvP and no profession-locked items.
	exclude := map[string]bool{"pvp": true, "profession": true}
	out := search.Run(racer, cands, search.Options{K: *k, Rows: *rows, Exclude: exclude})
	name := map[int]string{}
	for _, c := range cands {
		name[c.ID] = c.Name
	}
	var pos []string
	for p := range out.Best {
		pos = append(pos, p)
	}
	sort.Strings(pos)
	for _, p := range pos {
		fmt.Printf("  %-10s %6d %s\n", p, out.Best[p], name[out.Best[p]])
	}
	fmt.Printf("%d bulk runs in %s\n", racer.Sims.Load(), time.Since(start).Round(time.Second))

	// Success criterion 1 (spec §13): the sim's best set against the weights' own picks (K 1: no racing).
	seedSet := search.Run(noRace{}, cands, search.Options{K: 1, Exclude: exclude}).Best
	vs := racer.Race(seedSet, []search.Set{out.Best})[0]
	fmt.Printf("weights' set: %.1f DPS; consumables: %v\n", racer.BaselineDPS, func() any {
		c, _ := profile.Consumes(cons, int32(seedSet["main hand"]))
		return c
	}())
	fmt.Printf("best set vs weights' set: %+.2f DPS ± %.2f paired SE (tie group: < %.2f)\n", vs.Delta, vs.PairedErr, search.TieSE*vs.PairedErr)
	for _, p := range pos {
		if ids := out.Best[p]; seedSet[p] != ids {
			fmt.Printf("  %-10s weights %d %s -> sim %d %s\n", p, seedSet[p], name[seedSet[p]], ids, name[ids])
		}
	}
	for _, slot := range []string{"head", "trinket", "main hand"} {
		fmt.Printf("%s rows:\n", slot)
		for i, r := range out.Rows[slot] {
			if i == 5 {
				break
			}
			tie := ""
			if r.Tie {
				tie = " ≈"
			}
			fmt.Printf("  %6d %-36s %+7.2f ± %.2f%s\n", r.ID, name[r.ID], r.Delta, r.PairedErr, tie)
		}
	}
}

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

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// noRace: a Racer that never moves the seed (every challenger loses).
type noRace struct{}

func (noRace) Race(_ search.Set, cs []search.Set) []search.Result {
	out := make([]search.Result, len(cs))
	for i, c := range cs {
		out[i] = search.Result{Set: c, Delta: -1, PairedErr: 1}
	}
	return out
}
