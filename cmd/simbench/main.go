// simbench races a fixed baseline against itself with one slot emptied at a time, through engine.Racer as the search
// does, for measuring the engine and collecting the profiles behind cmd/prepped-sim/default.pgo (go build
// uses it on its own; it only steers inlining and layout, never a result). It prints a hash of every result, so two builds can be checked for identical answers at the same seed.
//
//	go build --tags=with_db -o /tmp/simbench ./cmd/simbench
//	/tmp/simbench -precision 0.5 -profile /tmp/arms.pprof "Warrior ARMS"
//	go tool pprof -proto /tmp/*.pprof > cmd/prepped-sim/default.pgo
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/JustinWhittecar/prepped-sim/engine"
	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
)

// sets: pre-raid best sets of the 2026-12-21 rankings, near enough to what the search races.
var sets = map[string]search.Set{
	"Druid FERAL_BEAR":    {"back": 272415, "chest": 226804, "feet": 20052, "finger 1": 260216, "finger 2": 13373, "hands": 226802, "head": 226801, "legs": 22749, "main hand": 18531, "neck": 19491, "ranged": 23198, "shoulder": 20059, "trinket 1": 272437, "trinket 2": 22321, "waist": 226797, "wrist": 226796},
	"Druid FERAL_CAT":     {"back": 13340, "chest": 252484, "feet": 12553, "finger 1": 19325, "finger 2": 19514, "hands": 19049, "head": 226792, "legs": 15065, "main hand": 19323, "neck": 19491, "ranged": 22397, "shoulder": 271955, "trinket 1": 13965, "trinket 2": 280065, "waist": 272396, "wrist": 18375},
	"Warrior ARMS":        {"back": 20073, "chest": 252484, "feet": 12555, "finger 1": 19325, "finger 2": 275981, "hands": 271940, "head": 12640, "legs": 22385, "main hand": 13982, "neck": 15411, "ranged": 19107, "shoulder": 271955, "trinket 1": 260205, "trinket 2": 11815, "waist": 19044, "wrist": 12936},
	"Rogue COMBAT":        {"back": 13340, "chest": 252483, "feet": 226831, "finger 1": 19325, "finger 2": 275981, "hands": 226828, "head": 226829, "legs": 18736, "main hand": 1728, "neck": 15411, "off hand": 22384, "ranged": 2100, "shoulder": 226826, "trinket 1": 260205, "trinket 2": 270275, "waist": 20045, "wrist": 18375},
	"Mage FIRE":           {"back": 272411, "chest": 226932, "feet": 226931, "finger 1": 272406, "finger 2": 275982, "hands": 226930, "head": 226935, "legs": 226933, "main hand": 22383, "neck": 22403, "off hand": 19311, "ranged": 11748, "shoulder": 226936, "trinket 1": 272438, "trinket 2": 270276, "waist": 18405, "wrist": 18497},
	"Warlock DESTRUCTION": {"back": 272411, "chest": 280057, "feet": 11822, "finger 1": 275982, "finger 2": 272406, "hands": 14146, "head": 22267, "legs": 22752, "main hand": 22383, "neck": 19426, "off hand": 19315, "ranged": 13938, "shoulder": 19050, "trinket 1": 272438, "trinket 2": 18467, "waist": 18405, "wrist": 18497},
	"Hunter MARKSMANSHIP": {"back": 13340, "chest": 252483, "feet": 226881, "finger 1": 19325, "finger 2": 272408, "hands": 18368, "head": 252605, "legs": 22748, "main hand": 279910, "neck": 15411, "ranged": 13023, "shoulder": 271955, "trinket 1": 13965, "trinket 2": 270275, "waist": 22232, "wrist": 18296},
	"Warrior PROTECTION":  {"back": 18511, "chest": 226872, "feet": 226871, "finger 1": 272408, "finger 2": 275984, "hands": 226870, "head": 226869, "legs": 22672, "main hand": 18348, "neck": 19491, "off hand": 19321, "ranged": 13023, "shoulder": 20057, "trinket 1": 17904, "trinket 2": 272440, "waist": 226866, "wrist": 226865},
	"Paladin PROTECTION":  {"back": 18511, "chest": 12895, "feet": 226991, "finger 1": 275984, "finger 2": 272408, "hands": 226990, "head": 226989, "legs": 226988, "main hand": 22383, "neck": 19491, "off hand": 19321, "ranged": 272434, "shoulder": 20057, "trinket 1": 20071, "trinket 2": 271906, "waist": 272405, "wrist": 13951},
	"Shaman ENHANCEMENT":  {"back": 18496, "chest": 227024, "feet": 227023, "finger 1": 19325, "finger 2": 272406, "hands": 227006, "head": 227021, "legs": 252486, "main hand": 18538, "neck": 22403, "ranged": 272432, "shoulder": 227003, "trinket 1": 272437, "trinket 2": 260205, "waist": 18405, "wrist": 227017},
}

func main() {
	log.SetFlags(0)
	upstream := flag.String("upstream", "../src/forever", "upstream checkout")
	precision := flag.Float64("precision", 1, "percent, as prepped-sim's -precision")
	repeat := flag.Int("repeat", 1, "races, each at its own seed")
	out := flag.String("profile", "", "write a CPU profile here")
	verbose := flag.Bool("v", false, "print every result")
	mem := flag.String("memprofile", "", "write an allocation profile here")
	flag.Parse()
	spec := flag.Arg(0)
	base, ok := sets[spec]
	if !ok {
		log.Fatalf("usage: simbench [flags] <spec>, one of %s", strings.Join(slices.Sorted(maps.Keys(sets)), ", "))
	}
	r := &engine.Racer{Precision: *precision}
	var err error
	if strings.HasSuffix(spec, "PROTECTION") || strings.HasSuffix(spec, "BEAR") {
		if r.Player, err = tank.Player(spec, *upstream); err == nil {
			r.Tank, err = tank.Umbrinoth(0)
		}
	} else {
		r.Player, err = profile.SpecPlayer(spec, *upstream)
	}
	if err != nil {
		log.Fatal(err)
	}
	var challengers []search.Set
	for _, slot := range slices.Sorted(maps.Keys(base)) {
		if slot == "main hand" {
			continue
		}
		s := maps.Clone(base)
		delete(s, slot)
		challengers = append(challengers, s)
	}
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			log.Fatal(err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		defer pprof.StopCPUProfile()
	}
	h := sha256.New()
	start, cpu := time.Now(), cpuTime()
	for i := range *repeat {
		r.Seed = int64(1000 + 100000*i)
		for j, res := range r.Race(base, challengers) {
			if *verbose {
				fmt.Printf("%d without %v: %x ± %x\n", i, search.Swap(base, challengers[j]), res.Delta, res.PairedErr)
			}
			fmt.Fprintf(h, "%x %x\n", res.Delta, res.PairedErr)
		}
		fmt.Fprintf(h, "%x\n", r.BaselineDPS)
	}
	used, wall := cpuTime()-cpu, time.Since(start)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Printf("%s: wall %.2fs, cpu %.2fs, GCs %d, allocated %.1f GB, results %x\n", spec, wall.Seconds(), used.Seconds(),
		m.NumGC, float64(m.TotalAlloc)/1e9, h.Sum(nil)[:8])
	if *mem != "" {
		f, err := os.Create(*mem)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
			log.Fatal(err)
		}
	}
}

// cpuTime: this process's CPU time so far, user and system: steadier than wall time on a busy machine.
func cpuTime() time.Duration {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		log.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
