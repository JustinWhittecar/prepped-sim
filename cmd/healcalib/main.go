// Command healcalib measures the healing-demand profiles (spec §6, milestone 5) from WoW Forever combat logs and
// writes the aggregate file prepped-sim commits (heal/demand_ubrs.json): per boss and pooled, for the tank and
// group profiles, demand curves, percentiles and kill counts, and the healers' observed mana use. No name, GUID,
// log line or per-player row is written (owner rule, 2026-12-07); the logs are only read.
//
//	healcalib -logs "<WoW>/_forever_/Logs" -out heal/demand_ubrs.json
//
// It reads WoWCombatLog-*.txt in -logs and in its RaiderIOLogsArchive folder.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/calibration"
)

func main() {
	logs := flag.String("logs", "", "the WoW Forever Logs folder (its RaiderIOLogsArchive folder is read too)")
	out := flag.String("out", "heal/demand_ubrs.json", "where to write the aggregate")
	flag.Parse()
	if *logs == "" {
		log.Fatal("-logs is required")
	}
	var files []string
	for _, dir := range []string{*logs, filepath.Join(*logs, "RaiderIOLogsArchive")} {
		m, err := filepath.Glob(filepath.Join(dir, "WoWCombatLog-*.txt"))
		if err != nil {
			log.Fatal(err)
		}
		files = append(files, m...)
	}
	sort.Strings(files)
	var fights []*calibration.HealFight
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			log.Fatal(err)
		}
		got, err := calibration.ParseHealing(f, filepath.Base(path), calibration.UBRS)
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
		fights = append(fights, got...)
	}
	kills := calibration.Kills(fights)
	seen := map[string]bool{}
	wipes := 0
	for _, f := range fights {
		if !f.Success && !seen[f.Key] {
			seen[f.Key] = true
			wipes++
		}
	}
	prov := calibration.Provenance{
		Generator:  "cmd/healcalib",
		Generated:  time.Now().UTC().Format("2006-01-02"),
		Logs:       len(files),
		Encounters: "UBRS: " + bossList(),
		Wipes:      wipes,
	}
	if len(kills) > 0 {
		prov.FirstKill, prov.LastKill = day(kills[0].Key), day(kills[0].Key)
		for _, k := range kills {
			d := day(k.Key)
			if later(d, prov.LastKill) {
				prov.LastKill = d
			}
			if later(prov.FirstKill, d) {
				prov.FirstKill = d
			}
		}
	}
	agg := calibration.AggregateHealing(fights, prov)
	b, err := json.MarshalIndent(agg, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	// Source and magnitude, so a stale or empty read can't pass for a good one.
	fmt.Printf("read %d log files under %s: %d UBRS kills (%d wipes left out), %s to %s; wrote %s\n",
		len(files), *logs, len(kills), wipes, prov.FirstKill, prov.LastKill, *out)
	for _, bo := range agg.Bosses {
		t, g := bo.Profiles["tank"], bo.Profiles["group"]
		fmt.Printf("  %-24s kills %2d  fight p50 %5.1fs  tank DTPS p50 %6.1f  group DTPS p50 %6.1f  healers/kill %v\n",
			bo.Boss, bo.Kills, bo.FightSeconds.P50, t.DTPS.P50, g.DTPS.P50, bo.HealersPerKill)
	}
}

func bossList() string {
	var ids []int
	for id := range calibration.UBRS {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var names []string
	for _, id := range ids {
		names = append(names, fmt.Sprintf("%d %s", id, calibration.UBRS[id]))
	}
	return strings.Join(names, ", ")
}

// day: the date part of a fight key ("12/6/2026 13:30:07.760-8/3069" -> "2026-12-06").
func day(key string) string {
	d, _, _ := strings.Cut(key, " ")
	t, err := time.Parse("1/2/2006", d)
	if err != nil {
		return d
	}
	return t.Format("2006-01-02")
}

func later(a, b string) bool { return a > b }
