// Command prepped-sim runs the search (spec §5) for one spec on upstream's engine.
//
//	prepped-sim -candidates feral_cat.json -consumables feral_cat_consumables.json -enchants feral_cat_enchants.json \
//		-upstream ../src/forever -out out -previous last/run.json
//
// Its last line is "total: <n> sims in <duration>", every bulk and lane run the whole run made.
//
// Milestone 1 tracer: feral cat only; the player (race, talents, rotation) comes from the spec map, the consumables
// from Prepped's plan.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/ledger"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/report"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
)

func main() {
	candPath := flag.String("candidates", "", "Prepped's candidate export (tools/sim_export.lua)")
	consPath := flag.String("consumables", "", "Prepped's consumable plan (tools/sim_export.lua <Class> <SPEC> consumables)")
	enchPath := flag.String("enchants", "", "Prepped's allowed enchants per slot (§5 step 4); none: no enchant pass")
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	spec := flag.String("spec", "Druid FERAL_CAT", "the Prepped spec, a key of the spec map (profile/specmap.json)")
	k := flag.Int("k", 5, "candidates tried per slot")
	rows := flag.Int("rows", emit.Rows, "items ranked per slot")
	seed := flag.Int64("seed", 20261204, "the fixed RNG seed")
	precision := flag.Float64("precision", 0.2, "target error, percent of the mean")
	exhaustive := flag.Bool("exhaustive", false, "run §5 step 3, the exhaustive check around step 2's set")
	outDir := flag.String("out", "", "write data/SimRankings.lua, report.md, changelog.txt and run.json here")
	previous := flag.String("previous", "", "the previous run's run.json, for the change report; none: first run")
	flag.Parse()

	begin := time.Now()
	var racer *engine.Racer
	// The last line, which the Run workflow reads for throughput: every bulk and lane run (gear search, enchant
	// pass, cases, consumable values) and the wall time.
	defer func() {
		sims := int64(0)
		if racer != nil {
			sims = racer.Sims.Load()
		}
		fmt.Printf("total: %d sims in %s\n", sims, time.Since(begin).Round(time.Second))
	}()
	log.SetOutput(io.Discard) // upstream logs every race
	gate()
	candBytes, err := os.ReadFile(*candPath)
	must(err)
	var all []search.Candidate
	must(json.Unmarshal(candBytes, &all))
	// Only items the engine has are raced (it refuses any other); the rest are "estimated": ranked by weights.
	dbPath := filepath.Join(*upstream, "assets/database/db.json")
	db, err := os.Open(dbPath)
	must(err)
	up, err := crosscheck.LoadUpstream(db)
	must(err)
	var cands []search.Candidate
	var estimated []int
	estimatedRanks := map[int]int{}
	for _, c := range all {
		if _, ok := up[c.ID]; ok {
			cands = append(cands, c)
		} else {
			estimated = append(estimated, c.ID)
			estimatedRanks[c.ID] = c.WeightRank
		}
	}
	fmt.Printf("upstream: %s (%d items); %d of %d candidates estimated (not in it)\n", dbPath, len(up), len(estimated), len(all))

	player, err := profile.SpecPlayer(*spec, *upstream)
	must(err)
	var cons []profile.Consumable
	consHash := "none"
	if *consPath != "" {
		b, err := os.ReadFile(*consPath)
		must(err)
		consHash = hash(b)
		must(json.Unmarshal(b, &cons))
		_, skipped := profile.Consumes(cons, 0)
		for _, c := range skipped {
			if c.Family != "weapon" { // weapon buffs are fitted per set, not skipped
				fmt.Printf("consumable not simmed (upstream lacks it): %d %s\n", c.ID, c.Name)
			}
		}
	}
	var known []search.Enchant
	enchHash := "none"
	enchName := map[string]string{} // by slot and ID: one effect ID can be several slots' enchants
	if *enchPath != "" {
		b, err := os.ReadFile(*enchPath)
		must(err)
		enchHash = hash(b)
		var allowed []search.Enchant
		must(json.Unmarshal(b, &allowed))
		for _, e := range allowed {
			if core.GetEnchantByEffectID(int32(e.ID)) == nil {
				fmt.Printf("enchant not simmed (upstream lacks it): %d %s (%s)\n", e.ID, e.Name, e.Slot)
				continue
			}
			known = append(known, e)
			enchName[fmt.Sprint(e.Slot, e.ID)] = e.Name
		}
	}
	racer = &engine.Racer{Player: player, Consumables: cons, Seed: *seed, Precision: *precision}
	fmt.Printf("candidates: %s (%d); spec: %s; seed %d; precision %.2f%%; K %d; exhaustive %v\n", *candPath, len(cands), *spec, *seed, *precision, *k, *exhaustive)

	start := time.Now()
	// The reference filters (spec §4, owner 2026-12-04): no PvP and no profession-locked items.
	exclude := map[string]bool{"pvp": true, "profession": true}
	opts := search.Options{K: *k, Rows: *rows, Exclude: exclude, Exhaustive: *exhaustive, Enchants: known}
	out := search.Run(racer, cands, opts)
	name := map[int]string{}
	for _, c := range all {
		name[c.ID] = c.Name
	}
	pos := slices.Sorted(maps.Keys(out.Best))
	for _, p := range pos {
		e := ""
		if id, ok := out.Enchants[p]; ok {
			e = fmt.Sprintf("  [%d %s]", id, enchName[fmt.Sprint(pairName(p), id)])
		}
		fmt.Printf("  %-10s %6d %s%s\n", p, out.Best[p], name[out.Best[p]], e)
	}
	fmt.Printf("best set: %.4f DPS (enchanted, full consumables); %d bulk runs in %s\n", out.BestDPS, racer.Sims.Load(), time.Since(start).Round(time.Second))
	if c := out.Check; c != nil {
		// Milestone 1's quick-vs-exhaustive question: step 3's best combination against step 2's set.
		fmt.Printf("exhaustive check: best combination vs step 2's set %+.4f DPS ± %.4f paired SE (tie group: <= %.4f): %s\n",
			c.Delta, c.PairedErr, max(search.TieSE*c.PairedErr, search.MinWin), map[bool]string{true: "step 3 moved the set", false: "quick mode holds"}[c.Delta > max(search.TieSE*c.PairedErr, search.MinWin)])
	}

	// Success criterion 1 (spec §13): the sim's best set against the weights' own picks (K 1: no racing).
	seedSet := search.Run(noRace{}, cands, search.Options{K: 1, Exclude: exclude}).Best
	vs := racer.Race(seedSet, []search.Set{out.Best})[0]
	fmt.Printf("best set vs weights' set (unenchanted): %+.4f DPS ± %.4f paired SE (tie group: <= %.4f)\n", vs.Delta, vs.PairedErr, max(search.TieSE*vs.PairedErr, search.MinWin))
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
			off := ""
			if r.OffHand != 0 {
				off = fmt.Sprintf(" + %d %s", r.OffHand, name[r.OffHand])
			}
			fmt.Printf("  %6d %-36s %+9.4f ± %.4f%s%s\n", r.ID, name[r.ID], r.Delta, r.PairedErr, tie, off)
		}
	}

	// Step 6: the hiding filters' cases, then the allowing ones (owner 2026-12-06).
	start = time.Now()
	caseOpts := search.Options{K: *k, Exclude: exclude}
	refCombos := search.ReferenceCombinations(cands, out.Best, caseOpts)
	var cases []emit.Case
	for _, c := range search.Cases(racer, cands, out.Best, caseOpts) {
		fmt.Printf("filter case %v (hides %v): %d positions differ\n", c.Filters, c.Removed, differ(out.Best, c.Best))
		cases = append(cases, emit.Case{Filters: c.Combinations, Best: c.Best})
	}
	for _, c := range search.Allowing(racer, cands, out.Best, opts) {
		fmt.Printf("allowing case %v (ticked %v): %.4f DPS, %d positions differ\n", c.Allowed, c.Filters, c.Outcome.BestDPS, differ(out.Best, c.Outcome.Best))
		cases = append(cases, emit.Case{Filters: [][]string{c.Filters}, Best: c.Outcome.Best})
	}
	fmt.Printf("filter cases: %s\n", time.Since(start).Round(time.Second))

	var values []search.ConsumableValue
	if len(cons) > 0 {
		var plan []int
		for _, c := range cons {
			plan = append(plan, c.ID)
		}
		start := time.Now()
		values = search.ConsumableValues(racer, out.Best, out.Enchants, plan)
		fmt.Printf("consumable values (best set, full plan %.4f DPS; each a paired race without it, %s):\n", racer.BaselineDPS, time.Since(start).Round(time.Second))
		for i, v := range values {
			fmt.Printf("  %6d %-28s %-7s %+9.4f ± %.4f\n", v.ID, cons[i].Name, cons[i].Family, v.Value, v.PairedErr)
		}
	}

	// The Enchants tab's values (owner 2026-12-06): every simmed enchant that fits, filtered or not, against none.
	var enchValues map[string][]search.EnchantValue
	if len(known) > 0 {
		start := time.Now()
		enchValues = search.EnchantValues(racer, out.Best, out.Enchants, known)
		fmt.Printf("enchant values (best set, each against no enchant in its slot; %s):\n", time.Since(start).Round(time.Second))
		for _, slot := range slices.Sorted(maps.Keys(enchValues)) {
			for _, v := range enchValues[slot] {
				tie := ""
				if v.Tie {
					tie = " ≈"
				}
				fmt.Printf("  %-10s %6d %-36s %+9.4f ± %.4f%s\n", slot, v.ID, enchName[fmt.Sprint(slot, v.ID)], v.Gain, v.PairedErr, tie)
			}
		}
	}

	if *outDir == "" {
		return
	}
	row, err := profile.SpecRow(*spec)
	must(err)
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	now := time.Now().UTC()
	prov := report.Provenance{
		UpstreamTag: strings.TrimSpace(string(tag)), Seed: *seed, GoVersion: runtime.Version(),
		RunnerImage: env("RUNNER_IMAGE", "local"), LedgerVersion: ledgerVersion(),
		RunID:    env("GITHUB_RUN_ID", "local "+now.Format(time.RFC3339)),
		ItemData: hash(candBytes), Profile: hash(row), Overrides: "none", Consumables: consHash, Enchants: enchHash,
	}
	specKey := (*spec)[strings.LastIndex(*spec, " ")+1:]
	run := emit.Run{
		Spec: specKey, Tier: "preraid", Encounter: "single",
		Provenance: emit.Provenance{Upstream: prov.UpstreamTag, Date: now, Seed: *seed, TierName: "Pre-raid", EncounterName: "single target"},
		Outcome:    out, Reference: refCombos, Cases: cases, Estimated: estimated, EnchantValues: enchValues,
	}
	for _, v := range values {
		run.Consumables = append(run.Consumables, emit.Consumable{ID: v.ID, DPS: v.Value})
	}
	lua, err := emit.Lua([]emit.Run{run})
	must(err)
	must(os.MkdirAll(filepath.Join(*outDir, "data"), 0o755))
	must(os.WriteFile(filepath.Join(*outDir, "data", "SimRankings.lua"), lua, 0o644))

	next := report.Run{Spec: specKey, Tier: "preraid", Encounter: "single", Provenance: prov, Best: out.Best,
		BestDPS: out.BestDPS, Rows: map[string][]report.Row{}, Names: name, Estimated: estimated,
		WeightRanks: estimatedRanks}
	for slot, rs := range out.Rows {
		for _, r := range rs {
			next.Rows[slot] = append(next.Rows[slot], report.Row{ID: r.ID, Delta: r.Delta, PairedErr: r.PairedErr, Tie: r.Tie})
		}
	}
	var old []report.Run
	if *previous != "" {
		b, err := os.ReadFile(*previous)
		must(err)
		must(json.Unmarshal(b, &old))
	}
	md, changelog := report.Diff(old, []report.Run{next})
	must(os.WriteFile(filepath.Join(*outDir, "report.md"), []byte(md), 0o644))
	must(os.WriteFile(filepath.Join(*outDir, "changelog.txt"), []byte(changelog+"\n"), 0o644))
	b, err := json.MarshalIndent([]report.Run{next}, "", " ")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, "run.json"), b, 0o644))
	fmt.Printf("wrote %s: data/SimRankings.lua, report.md, changelog.txt, run.json\n", *outDir)
}

// hash: a file's sha256, the fingerprint the report compares.
func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ledgerVersion: the sha256 of every engine fact's ID, Want and Source.
func ledgerVersion() string {
	var b strings.Builder
	for _, f := range ledger.EngineFacts {
		fmt.Fprintf(&b, "%s\t%v\t%s\n", f.ID, f.Want, f.Source)
	}
	return hash([]byte(b.String()))
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// differ: how many positions two sets fill differently.
func differ(a, b search.Set) int {
	n := 0
	for p, id := range a {
		if b[p] != id {
			n++
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			n++
		}
	}
	return n
}

func pairName(p string) string { return strings.TrimSuffix(strings.TrimSuffix(p, " 1"), " 2") }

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

func (noRace) DPS(search.Set, search.Enchants) float64 { return 0 }

func (noRace) Race(_ search.Set, cs []search.Set) []search.Result {
	out := make([]search.Result, len(cs))
	for i, c := range cs {
		out[i] = search.Result{Set: c, Delta: -1, PairedErr: 1}
	}
	return out
}
