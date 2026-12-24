// Command worth measures one spec's set bonuses and item effects (package worth; prepped#271 Phase 4) on the reference
// its stat weights are measured on, and writes them for the run (prepped-sim -worth), which emits them into
// data/sim/<SPEC>.lua.
//
//	worth -spec "Druid FERAL_CAT" -upstream ../src/forever -consumables consumables.json \
//	  -candidates candidates.json[,raid_candidates.json] -out worth.json
//
// A spec with no EP (ep.Skipped: the healers, Smite) writes nothing and exits 0; a healer's run measures its own
// (cmd/prepped-sim's healerWorths), on its best set.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's classes (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/worth"
)

func main() {
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of package ep's table")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables); none: no consumables")
	candPaths := flag.String("candidates", "", "Prepped's candidate exports, comma-separated (the reference's, and the raid case's when there is one)")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	target := flag.Float64("target", 0.05, "stop a comparison at this standard error, in percent of the reference's metric")
	maxIt := flag.Int("max", 2000, "the most iterations a comparison takes")
	budget := flag.Duration("budget", 5*time.Minute, "stop measuring after this long, each comparison with the iterations it has")
	workers := flag.Int("workers", 0, "simulation workers; 0: every core")
	out := flag.String("out", "", "write the worths here (JSON)")
	flag.Parse()

	if why, ok := ep.Skipped[*spec]; ok {
		fmt.Printf("%s: no worths (%s)\n", *spec, why)
		return
	}
	metric, tank, err := worth.Metric(*spec)
	must(err)
	if *candPaths == "" {
		fail("-candidates is required")
	}
	log.SetOutput(io.Discard) // upstream logs every sim
	begin := time.Now()
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	var cons []profile.Consumable
	if *consPath != "" {
		readJSON(*consPath, &cons)
	}
	var candidates []search.Candidate
	for _, path := range strings.Split(*candPaths, ",") {
		var c []search.Candidate
		readJSON(path, &c)
		if len(c) == 0 {
			fail("%s: no candidates", path)
		}
		candidates = append(candidates, c...)
	}
	req, _, _, err := ep.SpecRequest(*spec, *upstream, cons, *seed, 2)
	must(err)
	ref := worth.FromStatWeights(req, cons)
	bonuses := worth.StripSetBonuses()
	cases, skipped, err := worth.SetCases(ref, candidates, bonuses)
	must(err)
	nSets := len(cases)
	items, skippedItems := worth.ItemCases(ref, candidates)
	cases = append(cases, items...)
	for k, v := range skippedItems {
		skipped[k] = v
	}
	s, _ := ep.For(*spec)
	fmt.Printf("%s: %d set bonuses and %d item effects of %d candidates, in %s on %s (upstream %s), seed %d; to ±%g%%, at most %d iterations, %s\n",
		*spec, nSets, len(items), len(candidates), metric, s.Gear, strings.TrimSpace(string(tag)), *seed, *target, *maxIt, *budget)
	values, iterations, failed, err := worth.Measure(cases, tank, worth.Options{TargetPct: *target, Max: int32(*maxIt),
		Until: begin.Add(*budget), Workers: *workers})
	must(err)
	f := worth.File{Spec: *spec, Upstream: strings.TrimSpace(string(tag)), Gear: s.Gear, Metric: metric, Seed: *seed,
		Iterations: iterations, Sets: map[int]map[int]worth.Value{}, Items: map[int]worth.Value{}, Skipped: skipped}
	fmt.Printf("%-60s %10s %8s %10s %8s\n", "worth", metric, "std err", "threat", "std err")
	for i, c := range cases {
		if why, ok := failed[i]; ok {
			f.Skipped[c.Name] = strings.SplitN(why, "\n", 2)[0]
			continue
		}
		v := values[i]
		if c.Set != 0 {
			if f.Sets[c.Set] == nil {
				f.Sets[c.Set] = map[int]worth.Value{}
			}
			f.Sets[c.Set][c.Pieces] = v
		} else {
			f.Items[c.Item] = v
		}
		fmt.Printf("%-60s %10.2f %8.2f", c.Name, v.V, v.SE)
		if v.Threat != nil {
			fmt.Printf(" %10.2f %8.2f", v.Threat.V, v.Threat.SE)
		}
		fmt.Println()
	}
	for _, k := range worth.Names(f.Skipped) {
		fmt.Printf("not measured: %s: %s\n", k, f.Skipped[k])
	}
	fmt.Printf("worth: %d measured, %d not, %d iterations at most, %s\n", len(cases)-len(failed), len(f.Skipped), iterations,
		time.Since(begin).Round(time.Second))
	if len(cases) > 0 && len(failed) == len(cases) {
		fail("nothing could be measured")
	}
	if *out == "" {
		return
	}
	b, err := json.MarshalIndent(f, "", " ")
	must(err)
	must(os.WriteFile(*out, b, 0o644))
	fmt.Printf("wrote %s\n", *out)
}

func readJSON(path string, v any) {
	b, err := os.ReadFile(path)
	must(err)
	if err := json.Unmarshal(b, v); err != nil {
		fail("%s: %v", path, err)
	}
}

func must(err error) {
	if err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "worth: "+format+"\n", args...)
	os.Exit(1)
}
