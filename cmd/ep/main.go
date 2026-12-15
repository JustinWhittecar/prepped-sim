// Command ep computes one spec's stat weights (EP) with upstream's StatWeights on the reference profile wearing
// upstream's preset gear for the spec (package ep; prepped#271 Phase 1), checks them against upstream's own preset EP
// where the spec has one, and writes them for the run (prepped-sim -ep), which emits them into data/sim/<SPEC>.lua.
//
//	ep -spec "Druid FERAL_CAT" -upstream ../src/forever -consumables consumables.json -out ep.json
//	ep -spec "Druid FERAL_BEAR" -tank calibration/ubrs.json ... # a tank: TMI EP against the ranking boss
//
// A spec with no EP (ep.Skipped: the healers, Smite) writes nothing and exits 0. EP outside the drift check's
// tolerance writes nothing and exits 2: no EP is emitted that disagrees with upstream's preset.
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

	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's classes (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/JustinWhittecar/prepped-sim/tanklog"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

func main() {
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of package ep's table")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables); none: no consumables")
	tankCal := flag.String("tank", "", "a tank spec: the calibration its ranking boss comes from (calibration/ubrs.json), as the run's -tank")
	tankHitScale := flag.Float64("tank-hit-scale", tank.RaidHitScale, "a tank spec: the boss's hits this many times the fitted size, as the run's")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	iterations := flag.Int("iterations", 12500, "iterations per lane, half above the baseline and half below (upstream's TestDefaultEp default)")
	preset := flag.String("preset", "", "check against this preset (<file under ui/specs>:<export name>) instead of the spec's own; TEST ONLY")
	tol := flag.Float64("drift", ep.Tolerance, "the drift check's tolerance, a share of the preset's EP")
	out := flag.String("out", "", "write the EP here (JSON)")
	flag.Parse()

	if why, ok := ep.Skipped[*spec]; ok {
		fmt.Printf("%s: no EP (%s)\n", *spec, why)
		return
	}
	s, ok := ep.For(*spec)
	if !ok {
		fail("%s: not in package ep's table, and not skipped", *spec)
	}
	if s.Tank != (*tankCal != "") {
		fail("%s: tank %v, but -tank is %q", *spec, s.Tank, *tankCal)
	}
	log.SetOutput(io.Discard) // upstream logs every sim
	begin := time.Now()
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	w, err := ep.ReadWeigh(*upstream, s.Source)
	must(err)
	gear, err := ep.LoadGear(*upstream, s.Gear)
	must(err)
	var cons []profile.Consumable
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		must(json.Unmarshal(b, &cons))
	}
	metric := ep.DPS
	var player *proto.Player
	var tp *tank.Profile
	if s.Tank {
		metric = ep.TMI
		p, healing, err := tank.Player(*spec, *upstream)
		must(err)
		b, err := os.ReadFile(*tankCal)
		must(err)
		var cal tanklog.Calibration
		must(json.Unmarshal(b, &cal))
		tp, err = tank.Reference(cal, *spec, p, healing, 0, *tankHitScale, *seed)
		must(err)
		player = p
	} else {
		player, err = profile.SpecPlayer(*spec, *upstream)
		must(err)
	}
	base, err := ep.Base(player, gear, cons, *seed)
	must(err)
	if tp != nil {
		must(tp.Apply(base))
	}
	req, err := ep.Request(base, w, metric, int32(*iterations))
	must(err)
	fmt.Printf("%s: %s EP over %v on %s (upstream %s), %d iterations, seed %d; weighs %v %v\n", *spec, metric,
		ep.Reference(w, metric), s.Gear, strings.TrimSpace(string(tag)), *iterations, *seed, req.StatsToWeigh, req.PseudoStatsToWeigh)
	res := core.StatWeights(req)
	values, stdev, err := ep.FromResult(res, w, metric)
	must(err)
	fmt.Printf("stat weights: %s\n", time.Since(begin).Round(time.Second))
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	fmt.Printf("%-34s %10s %10s\n", "stat", "ep", "std err")
	for _, k := range names {
		fmt.Printf("%-34s %10.4f %10.4f\n", k, values[k], stdev[k])
	}

	check := s.Preset
	if *preset != "" {
		check = *preset
		fmt.Printf("drift: TEST ONLY: against %s, not the spec's own (%q)\n", check, s.Preset)
	}
	if check != "" {
		p, err := ep.ReadPreset(*upstream, check)
		must(err)
		ref := ep.Reference(w, metric).String()
		misses, err := ep.Drift(values, p, ref, *tol)
		must(err)
		if len(misses) > 0 {
			for _, m := range misses {
				fmt.Printf("drift: %s %.4f against the preset's %.4f (over %s): %+.0f%%\n", m.Stat, m.Got, m.Preset, ref, 100*m.Off)
			}
			fmt.Printf("::error::%s: %d stats more than %.0f%% from upstream's preset %s; no EP written\n", *spec, len(misses), 100**tol, check)
			os.Exit(2)
		}
		fmt.Printf("drift: within %.0f%% of %s (hit, expertise, spell penetration and stats under %.0f%% of %s not compared)\n",
			100**tol, check, 100*ep.MinShare, ref)
	}
	if *out == "" {
		return
	}
	f := ep.File{Spec: *spec, Upstream: strings.TrimSpace(string(tag)), Gear: s.Gear, Metric: metric,
		Reference: ep.Reference(w, metric).String(), Iterations: int32(*iterations), Seed: *seed, EP: values, Stdev: stdev}
	if *preset == "" {
		f.Preset = s.Preset
	}
	b, err := json.MarshalIndent(f, "", " ")
	must(err)
	must(os.WriteFile(*out, b, 0o644))
	fmt.Printf("wrote %s\n", *out)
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
