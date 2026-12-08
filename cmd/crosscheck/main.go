// Command crosscheck runs the spec §3 gate: Prepped's candidate export against upstream's db.json.
//
//	crosscheck -candidates feral_cat.json -db db.json -k 5
//
// Exits 1 when the gate fails (a stat mismatch, or a missing item in its slot's top K).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
)

func main() {
	candPath := flag.String("candidates", "", "Prepped's candidate export (tools/sim_export.lua)")
	dbPath := flag.String("db", "", "upstream assets/database/db.json at the pinned tag")
	k := flag.Int("k", 5, "a missing item fails the gate when weights rank it this high in its slot")
	flag.Parse()

	var cands []crosscheck.Candidate
	must(readJSON(*candPath, &cands))
	// db.json's directory: leftover_db.json beside it holds items the engine races too.
	up, _, err := crosscheck.LoadUpstreamDir(filepath.Dir(*dbPath))
	must(err)
	fmt.Printf("candidates: %s (%d); upstream: %s (%d items); K=%d\n", *candPath, len(cands), *dbPath, len(up), *k)

	names := map[int]string{}
	for _, c := range cands {
		names[c.ID] = c.Slot + " #" + fmt.Sprint(c.WeightRank) + " " + c.Name
	}
	rep := crosscheck.Run(cands, up, *k)
	for _, m := range rep.Mismatches {
		fmt.Printf("MISMATCH %d %s: %s Prepped %g, upstream %g\n", m.ItemID, names[m.ItemID], m.Stat, m.Prepped, m.Upstream)
	}
	for _, id := range rep.Missing {
		fmt.Printf("MISSING  %d %s\n", id, names[id])
	}
	fmt.Printf("%d mismatches, %d missing in top %d, %d estimated\n", len(rep.Mismatches), len(rep.Missing), *k, len(rep.Estimated))
	if !rep.OK() {
		os.Exit(1)
	}
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
