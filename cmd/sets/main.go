// Command sets writes upstream's item sets (package sets) as Prepped's data file: every set's items and what each bonus
// gives. Not per spec, and it runs no sims, so it is a file Prepped commits, rewritten when the pin moves:
//
//	go run --tags=with_db ./cmd/sets -upstream ../src/forever -out <prepped>/Prepped/data/wowsims/ItemSets.lua
//
// It fails, writing nothing, on any set it can't read whole.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"

	_ "github.com/JustinWhittecar/prepped-sim/engine" // registers upstream's sets (sim.RegisterAll)
	"github.com/JustinWhittecar/prepped-sim/sets"
)

func main() {
	upstream := flag.String("upstream", "../src/forever", "the upstream checkout at the pinned tag")
	out := flag.String("out", "", "write the sets here (Lua)")
	verbose := flag.Bool("v", false, "print each effect bonus and what showed it")
	flag.Parse()
	if *out == "" {
		fail("-out is required")
	}
	log.SetOutput(io.Discard)
	tag, err := exec.Command("git", "-C", *upstream, "describe", "--tags").Output()
	must(err)
	players, err := sets.Players(*upstream)
	must(err)
	all, err := sets.Load(players)
	must(err)
	stats, effects, nothing := 0, 0, 0
	for _, s := range all {
		for _, b := range s.Bonuses {
			switch {
			case b.Effect:
				effects++
				if *verbose {
					fmt.Printf("%d %s, %d pieces: %s\n", s.ID, s.Name, b.Pieces, strings.Join(b.Why, "; "))
				}
			case len(b.Stats) > 0:
				stats++
			default:
				nothing++
				fmt.Printf("%d %s, %d pieces: upstream models nothing for it\n", s.ID, s.Name, b.Pieces)
			}
		}
	}
	lua, err := sets.Lua(all, strings.TrimSpace(string(tag)))
	must(err)
	must(os.WriteFile(*out, lua, 0o644))
	fmt.Printf("wrote %s: %d sets of wowsims/forever %s; bonuses: %d stats only, %d effects, %d nothing\n", *out, len(all),
		strings.TrimSpace(string(tag)), stats, effects, nothing)
}

func must(err error) {
	if err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "sets: "+format+"\n", args...)
	os.Exit(1)
}
