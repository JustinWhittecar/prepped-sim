// Command setrace races a spec's weights-only BiS against the sim's best set, whole, for the reference and the raid
// case (issue #40, SPEC §7's 1% rule), on the run's engine, consumables and enchants.
//
//	setrace -spec "Priest SHADOW" -sets shadow_setrace.json -consumables shadow_consumables.json \
//		-enchants shadow_enchants.json -upstream ../src/forever -out shadow.json
//	setrace -summarize rows/ > summary.md   # every row file (*.json) under rows/, as one table
//
// -sets is Prepped's `luajit tools/sim_export.lua <Class> <SPEC> setrace`; -consumables and -enchants are its
// consumables and enchants modes, as the Run workflow exports them. DPS specs only: a healer or tank is refused.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/setrace"
	"github.com/wowsims/forever/sim/core"
)

func main() {
	spec := flag.String("spec", "", "the Prepped spec, a key of profile/specmap.json (DPS specs only)")
	setsPath := flag.String("sets", "", "Prepped's setrace export (tools/sim_export.lua <Class> <SPEC> setrace)")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables)")
	enchPath := flag.String("enchants", "", "Prepped's allowed enchants (tools/sim_export.lua <Class> <SPEC> enchants); none: unenchanted")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	precision := flag.Float64("precision", 0.1, "target error, percent of the mean")
	out := flag.String("out", "", "write the rows here as JSON")
	summarize := flag.String("summarize", "", "print the rows of every *.json in this directory as one markdown table, and race nothing")
	flag.Parse()

	if *summarize != "" {
		files, err := filepath.Glob(filepath.Join(*summarize, "*.json"))
		must(err)
		var rows []setrace.Row
		for _, f := range files {
			b, err := os.ReadFile(f)
			must(err)
			var rs []setrace.Row
			must(json.Unmarshal(b, &rs))
			rows = append(rows, rs...)
		}
		if len(rows) == 0 {
			must(fmt.Errorf("no rows in %s", *summarize))
		}
		fmt.Print(setrace.Markdown(rows, nil))
		return
	}

	begin := time.Now()
	log.SetOutput(io.Discard) // upstream logs every race
	b, err := os.ReadFile(*setsPath)
	must(err)
	var ex setrace.Export
	must(json.Unmarshal(b, &ex))
	if ex.Spec != *spec {
		must(fmt.Errorf("-sets is %q's export, not %q's", ex.Spec, *spec))
	}
	if len(ex.Cases) == 0 {
		must(fmt.Errorf("%s: the export has no cases (no sim run in Prepped)", *spec))
	}
	player, err := profile.SpecPlayer(*spec, *upstream)
	must(err)
	var cons []profile.Consumable
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		must(json.Unmarshal(b, &cons))
	}
	var allowed []search.Enchant
	if *enchPath != "" {
		b, err := os.ReadFile(*enchPath)
		must(err)
		must(json.Unmarshal(b, &allowed))
	}
	trinkets, err := crosscheck.LoadTrinketsDir(filepath.Join(*upstream, "assets/database"))
	must(err)
	unmodelled := crosscheck.Unmodelled(trinkets, core.HasItemEffect)

	racer := &engine.Racer{Player: player, Consumables: cons, Seed: *seed, Precision: *precision}
	in := setrace.Inputs{Racer: racer, Baseline: func() float64 { return racer.BaselineDPS }, Enchants: allowed,
		Exclude:   search.ReferenceFilters(),
		Known:     func(id int) bool { return core.GetItemByID(int32(id)) != nil },
		StatsOnly: func(id int) string { return unmodelled[id] }}
	fmt.Printf("%s: sim run %s on %s (%.1f DPS in Prepped); seed %d, precision %.2f%%\n", ex.Spec, ex.Run, ex.Upstream, ex.DPS, *seed, *precision)
	var rows []setrace.Row
	for _, c := range ex.Cases {
		start := time.Now()
		r := setrace.Compare(in, ex.Spec, c)
		r.Names = map[string]string{}
		for _, d := range r.Diffs {
			for _, id := range []int{d.Weights, d.Sim} {
				if n, ok := ex.Names[fmt.Sprint(id)]; ok {
					r.Names[fmt.Sprint(id)] = n
				}
			}
		}
		fmt.Printf("%s (%s): weights %.1f, sim %.1f, gap %.1f DPS (%.2f%%) ± %.1f paired SE, %d slots differ (%s)\n",
			r.Case, r.Filters, r.WeightsDPS, r.SimDPS, r.Gap, r.GapPct, r.PairedSE, len(r.Diffs), time.Since(start).Round(time.Second))
		rows = append(rows, r)
	}
	fmt.Print(setrace.Markdown(rows, nil))
	if *out != "" {
		b, err := json.MarshalIndent(rows, "", "  ")
		must(err)
		must(os.WriteFile(*out, append(b, '\n'), 0o644))
	}
	fmt.Printf("total: %d sims in %s\n", racer.Sims.Load(), time.Since(begin).Round(time.Second))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
