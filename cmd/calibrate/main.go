// Command calibrate measures the tank boss model's inputs (spec §6, milestone 4) from combat logs and writes them
// as an aggregate file:
//
//	calibrate -out calibration/ubrs.json 'Logs/WoWCombatLog-*.txt' 'Logs/RaiderIOLogsArchive/*.txt'
//
// For each boss (UBRS by default, -encounters for others): the boss's melee on its tank (swing size, effective swing
// timer, outcomes), its spells on the tank, the tank's armor and the healing it took, and the top DPS for the threat
// floor. Only aggregates are written: kill counts, dates and distributions. The command checks its own output for
// GUIDs and every player name it read, and refuses to write a file that holds one. The logs are only read.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
)

// UBRS's bosses, in the dungeon's order: Pyroguard Emberseer, Warchief Rend Blackhand, The Beast, General
// Drakkisath, Lord Valthalak.
var ubrs = []int{3062, 3063, 3068, 3069, 3070}

func main() {
	out := flag.String("out", "", "write the calibration JSON here (stdout if empty)")
	encs := flag.String("encounters", "", "encounter IDs to measure, comma-separated, in output order (default: UBRS)")
	logs := flag.String("logs", "the maintainer's Forever combat logs", "how the output describes its source (never a path or a name)")
	flag.Parse()
	order := ubrs
	if *encs != "" {
		order = nil
		for _, s := range strings.Split(*encs, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			must(err)
			order = append(order, n)
		}
	}
	want := map[int]bool{}
	for _, e := range order {
		want[e] = true
	}
	var paths []string
	for _, g := range flag.Args() {
		m, err := filepath.Glob(g)
		must(err)
		paths = append(paths, m...)
	}
	sort.Strings(paths)
	var kills []*tanklog.Kill
	files := 0
	names := map[string]bool{}
	for _, p := range paths {
		f, err := os.Open(p) // read-only
		must(err)
		ks, err := tanklog.Parse(f, want)
		f.Close()
		must(err)
		if len(ks) > 0 {
			files++
			kills = append(kills, ks...)
			must(collectNames(p, names))
		}
	}
	c := tanklog.Calibrate(kills, order, files, *logs)
	b, err := json.MarshalIndent(c, "", "  ")
	must(err)
	b = append(b, '\n')
	// Game names the file must hold (bosses, spells) are not checked: a player may share one ("Fireball").
	game := map[string]bool{}
	for _, bo := range c.Bosses {
		game[bo.Name] = true
		for _, s := range bo.Spells {
			game[s.Name] = true
		}
	}
	if bad := leaks(b, names, game); bad != "" {
		log.Fatalf("refusing to write: the output holds %s", bad)
	}
	fmt.Fprintf(os.Stderr, "source: %d files of %d read, %d kills, %s to %s\n", files, len(paths), c.Source.Kills, c.Source.From, c.Source.To)
	for _, bo := range c.Bosses {
		fmt.Fprintf(os.Stderr, "%-24s kills %2d  swing %.2fs  base %.0f  melee taken/s %.0f  spells %d  floor p50 %.0f\n",
			bo.Name, bo.Kills, bo.Melee.SwingSeconds, bo.Melee.Base.Mean, bo.Melee.TakenPerSecond, len(bo.Spells), bo.Floor.P50)
	}
	fmt.Fprintf(os.Stderr, "threat floor: %.1f TPS (%s)\n", c.Threat.Floor, c.Threat.Rule)
	if *out == "" {
		os.Stdout.Write(b)
		return
	}
	must(os.MkdirAll(filepath.Dir(*out), 0o755))
	must(os.WriteFile(*out, b, 0o644))
}

// collectNames adds every player name in a file's lines to names, for the leak check.
func collectNames(path string, names map[string]bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, line := range bytes.Split(b, []byte("\n")) {
		i := bytes.Index(line, []byte("  "))
		if i < 0 || !bytes.Contains(line, []byte("Player-")) {
			continue
		}
		r := csv.NewReader(bytes.NewReader(line[i+2:]))
		r.LazyQuotes = true
		r.FieldsPerRecord = -1
		p, err := r.Read()
		if err != nil {
			continue
		}
		for j := 1; j+1 < len(p) && j <= 5; j += 4 {
			// A unit's name is "Name-Realm-..." (COMBATANT_INFO and the like have no names: skipped by the dash).
			if strings.HasPrefix(p[j], "Player-") && strings.Contains(p[j+1], "-") {
				names[p[j+1]] = true
				if short, _, ok := strings.Cut(p[j+1], "-"); ok && len(short) >= 3 {
					names[short] = true
				}
			}
		}
	}
	return nil
}

// leaks: what in b looks like a GUID or a player's name (other than a game name), or "" for nothing.
func leaks(b []byte, names, game map[string]bool) string {
	for _, g := range []string{"Player-", "Creature-", "Pet-", "Vehicle-"} {
		if bytes.Contains(b, []byte(g)) {
			return "a GUID (" + g + ")"
		}
	}
	for n := range names {
		if game[n] {
			continue
		}
		if bytes.Contains(b, []byte(`"`+n+`"`)) || bytes.Contains(b, []byte(n+"-")) {
			return "a player name"
		}
	}
	return ""
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
