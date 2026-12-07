// Command healcheck is milestone 5's local quick check (spec §6, §11): for each healer spec Prepped has, whether
// upstream can sim it, and for those it can, a set judged against each measured healing-demand profile (heal/
// demand_ubrs.json): raw HPS, effective HPS, whether it lasts the fight on mana, and the mana it has left.
//
//	healcheck -upstream ../src/forever-1030                       # every spec, upstream's pre-raid priest gear
//	healcheck -upstream ../src/forever-1030 -spec "Priest HOLY" -candidates holy.json -k 3 -profile tank -objective cap-then-headroom
//
// With -candidates (Prepped's export, tools/sim_export.lua Priest HOLY) it also runs the search in quick mode
// (spec §5 steps 1, 2 and 5) on heal.Racer against one profile and prints the best set and its rows' ties.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/JustinWhittecar/prepped-sim/heal"
	"github.com/JustinWhittecar/prepped-sim/search"
)

func main() {
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	only := flag.String("spec", "", "one Prepped healer spec (\"Priest HOLY\"); none: every one")
	gear := flag.String("gear", "ui/specs/priest/healer/gear_sets/preraid.gear.json", "upstream gear file to judge, under -upstream")
	pct := flag.Float64("pct", 50, "demand percentile of the kills: 10, 50 or 90")
	iters := flag.Int("iterations", 500, "fights per set")
	seed := flag.Int64("seed", 20261207, "the fixed RNG seed")
	candPath := flag.String("candidates", "", "Prepped's candidate export: run the quick search with it")
	k := flag.Int("k", 3, "search: candidates tried per slot")
	boss := flag.String("boss", "all", "search: the boss whose demand ranks (\"all\" pools every boss)")
	prof := flag.String("profile", "tank", "search: tank or group")
	objective := flag.String("objective", "cap-then-headroom", "search: cap-then-headroom (spec §6), capped or headroom")
	flag.Parse()
	log.SetOutput(io.Discard) // upstream logs every sim
	begin := time.Now()

	df, err := heal.DemandFile()
	must(err)
	fmt.Printf("demand: heal/demand_ubrs.json, %d kills from %d logs (%s to %s), percentile %v\n",
		df.Pooled.Kills, df.Provenance.Logs, df.Provenance.FirstKill, df.Provenance.LastKill, *pct)
	bosses := []string{"all"}
	for _, b := range df.Bosses {
		bosses = append(bosses, b.Boss)
	}
	specs, err := heal.Specs()
	must(err)
	sims := int64(0)
	for _, s := range specs {
		if *only != "" && s.Prepped != *only {
			continue
		}
		if !s.Simmed() {
			fmt.Printf("\n%s: NOT SIMMED. %s\n", s.Prepped, s.Reason)
			continue
		}
		player, err := s.Player(*upstream)
		must(err)
		set, err := heal.GearSet(filepath.Join(*upstream, *gear))
		must(err)
		fmt.Printf("\n%s (%s; %s), %d items from %s\n", s.Prepped, s.Confidence, s.Build, len(set), *gear)
		fmt.Printf("  %-24s %-6s %5s %6s %7s %8s %9s %6s %5s %9s\n", "boss", "prof", "secs", "demand", "rawHPS", "effHPS", "lasts", "left", "HPM", "overheal")
		for _, b := range bosses {
			for _, p := range []string{"tank", "group"} {
				d, err := heal.DemandFor(b, p, *pct)
				must(err)
				r := &heal.Racer{Player: player, Demand: d, Seed: *seed, Iterations: *iters}
				out, v := r.Verdict(set, nil)
				sims += r.Sims.Load()
				fmt.Printf("  %-24s %-6s %5.0f %6.0f %7.0f %8.0f %9v %5.0f%% %5.2f %8.0f%%\n", b, p, d.Seconds, d.HPS, out.RawHPS,
					v.Effective, v.Lasts, 100*v.ManaLeft, v.HPM, 100*d.Overheal)
			}
		}
		if *candPath == "" {
			continue
		}
		var cands []search.Candidate
		b, err := os.ReadFile(*candPath)
		must(err)
		must(json.Unmarshal(b, &cands))
		d, err := heal.DemandFor(*boss, *prof, *pct)
		must(err)
		names := map[string]heal.Objective{"cap-then-headroom": heal.CapThenHeadroom, "capped": heal.Effective, "headroom": heal.Headroom}
		obj, ok := names[*objective]
		if !ok {
			must(fmt.Errorf("no objective %q", *objective))
		}
		r := &heal.Racer{Player: player, Demand: d, Objective: obj, Seed: *seed, Iterations: *iters}
		outcome := search.Run(r, cands, search.Options{K: *k, Rows: *k, Exclude: map[string]bool{"pvp": true, "profession": true}})
		sims += r.Sims.Load()
		_, v := r.Verdict(outcome.Best, nil)
		fmt.Printf("\n  search (quick, K %d) vs %s %s at p%v, objective %v: best scores %.1f effective HPS, lasts %v\n",
			*k, *boss, *prof, *pct, *objective,
			outcome.BestDPS, v.Lasts)
		for _, pos := range slices.Sorted(maps.Keys(outcome.Best)) {
			ties := 0
			for _, row := range outcome.Rows[pos] {
				if row.Tie {
					ties++
				}
			}
			fmt.Printf("    %-10s %7d   rows %d, %d of them ≈ best:", pos, outcome.Best[pos], len(outcome.Rows[pos]), ties)
			for _, row := range outcome.Rows[pos] {
				tie := ""
				if row.Tie {
					tie = " ≈"
				}
				fmt.Printf("  %d %+.1f±%.1f%s", row.ID, row.Delta, row.PairedErr, tie)
			}
			fmt.Println()
		}
	}
	fmt.Printf("\ntotal: %d sims in %s\n", sims, time.Since(begin).Round(time.Second))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
