// Command ep computes one spec's stat weights (EP) with upstream's StatWeights on the reference profile wearing
// upstream's preset gear for the spec (package ep; prepped#271 Phase 1), checks them against upstream's own preset EP
// where the spec has one, and writes them for the run (prepped-sim -ep), which emits them into data/sim/<SPEC>.lua.
//
//	ep -spec "Druid FERAL_CAT" -upstream ../src/forever -consumables consumables.json -out ep.json
//
// A tank's EP is TMI in the encounter its runs rank on, upstream's Barrow Deeps/Umbrinoth (tank.Umbrinoth).
// A spec with no EP (ep.Skipped: the healers, Smite) writes nothing and exits 0. EP outside the drift check's
// tolerance is a warning (owner 2026-12-14): the EP is written with the drifting stats recorded (ep.File.Drift).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's classes too (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/wowsims/forever/sim/core"
)

func main() {
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of package ep's table")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables); none: no consumables")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	iterations := flag.Int("iterations", 12500, "iterations per lane, half above the baseline and half below (upstream's TestDefaultEp default)")
	preset := flag.String("preset", "", "check against this preset (<file under ui/specs>:<export name>) instead of the spec's own; TEST ONLY")
	tol := flag.Float64("drift", ep.Tolerance, "the drift check's tolerance, a share of the preset's EP")
	out := flag.String("out", "", "write the EP here (JSON)")
	summaryPath := flag.String("summary", "", "append the drift check's outcome here, as Markdown (the run's $GITHUB_STEP_SUMMARY)")
	flag.Parse()

	if why, ok := ep.Skipped[*spec]; ok {
		fmt.Printf("%s: no EP (%s)\n", *spec, why)
		return
	}
	s, ok := ep.For(*spec)
	if !ok {
		fail("%s: not in package ep's table, and not skipped", *spec)
	}
	log.SetOutput(io.Discard) // upstream logs every sim
	begin := time.Now()
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	var cons []profile.Consumable
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		must(json.Unmarshal(b, &cons))
	}
	req, w, metric, err := ep.SpecRequest(*spec, *upstream, cons, *seed, int32(*iterations))
	must(err)
	fmt.Printf("%s: %s EP over %v on %s (upstream %s), %d iterations, seed %d; weighs %v %v\n", *spec, metric,
		ep.Reference(w, metric), s.Gear, strings.TrimSpace(string(tag)), *iterations, *seed, req.StatsToWeigh, req.PseudoStatsToWeigh)
	res := core.StatWeights(req)
	values, stdev, err := ep.FromResult(res, w, metric)
	must(err)
	fmt.Printf("stat weights: %s\n", time.Since(begin).Round(time.Second))
	var threat *ep.Threat
	if s.Tank {
		// Without threat EP the TMI EP still stands.
		if v, sd, err := ep.FromResult(res, w, ep.TPS); err != nil {
			fmt.Printf("::warning::%s: no threat EP: %v\n", *spec, err)
		} else {
			threat = &ep.Threat{Reference: ep.Reference(w, ep.TPS).String(), EP: v, Stdev: sd, Weight: ep.PointWorth(res, w, ep.TPS)}
		}
	}
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	fmt.Printf("%-34s %10s %10s\n", "stat", "ep", "std err")
	for _, k := range names {
		fmt.Printf("%-34s %10.4f %10.4f\n", k, values[k], stdev[k])
	}
	if threat != nil {
		fmt.Printf("%-34s %10s %10s\n", "stat (threat over "+threat.Reference+")", "ep", "std err")
		for _, k := range names {
			fmt.Printf("%-34s %10.4f %10.4f\n", k, threat.EP[k], threat.Stdev[k])
		}
	}

	check := s.Preset
	if *preset != "" {
		check = *preset
		fmt.Printf("drift: TEST ONLY: against %s, not the spec's own (%q)\n", check, s.Preset)
	}
	var drift map[string]ep.DriftValue
	var summary []string
	if check != "" {
		p, err := ep.ReadPreset(*upstream, check)
		must(err)
		ref := ep.Reference(w, metric).String()
		misses, err := ep.Drift(values, p, ref, *tol)
		must(err)
		// Owner 2026-12-14: drift is a recorded warning, not a block: the EP is written with it.
		drift = ep.Warnings(misses)
		for _, m := range misses {
			line := fmt.Sprintf("%s %.4f against upstream's %.4f (over %s): %+.0f%%", m.Stat, m.Got, m.Preset, ref, 100*m.Off)
			fmt.Printf("drift: %s\n", line)
			summary = append(summary, line)
		}
		if len(misses) > 0 {
			fmt.Printf("::warning::%s: %d stats more than %.0f%% from upstream's preset %s; EP written with the drift recorded\n",
				*spec, len(misses), 100**tol, check)
		} else {
			fmt.Printf("drift: within %.0f%% of %s (hit, expertise, spell penetration and stats under %.0f%% of %s not compared)\n",
				100**tol, check, 100*ep.MinShare, ref)
		}
	}
	if *summaryPath != "" {
		must(writeSummary(*summaryPath, *spec, check, *tol, summary))
	}
	if *out == "" {
		return
	}
	weight := ep.PointWorth(res, w, metric)
	if metric == ep.TMI {
		weight *= engine.TMIScale // as the runs' TMI figures read
	}
	f := ep.File{Spec: *spec, Upstream: strings.TrimSpace(string(tag)), Gear: s.Gear, Metric: metric,
		Reference: ep.Reference(w, metric).String(), Iterations: int32(*iterations), Seed: *seed, EP: values, Stdev: stdev,
		Weight: weight, Threat: threat, Preset: check, Drift: drift}
	b, err := json.MarshalIndent(f, "", " ")
	must(err)
	must(os.WriteFile(*out, b, 0o644))
	fmt.Printf("wrote %s\n", *out)
}

// writeSummary appends the drift check's outcome for spec to path: each stat past tol, or that it passed.
func writeSummary(path, spec, preset string, tol float64, lines []string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	switch {
	case preset == "":
		_, err = fmt.Fprintf(f, "### EP: %s\n\nNo upstream preset to check against.\n\n", spec)
	case len(lines) == 0:
		_, err = fmt.Fprintf(f, "### EP: %s\n\nWithin %.0f%% of %s.\n\n", spec, 100*tol, preset)
	default:
		_, err = fmt.Fprintf(f, "### EP: %s\n\nDrift warning: %d stats more than %.0f%% from %s (EP written, drift recorded as epDrift):\n\n- %s\n\n",
			spec, len(lines), 100*tol, preset, strings.Join(lines, "\n- "))
	}
	return err
}

func must(err error) {
	if err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ep: "+format+"\n", args...)
	os.Exit(1)
}
