package main

import (
	"fmt"
	"os"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/search"
)

// warmSet: the reference search's start from the data/sim/<SPEC>.lua at path (search.WarmStart), or nil (the weights'
// picks) without one, or when the file has no best set to read or none of it is a candidate any more. A file that
// can't be read is a cold start, not a failed run; it is the same in every job of a sharded run.
func warmSet(path string, cands []search.Candidate, exclude map[string]bool) search.Set {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	must(err)
	prev, err := emit.ReferenceBest(b)
	if err != nil {
		fmt.Printf("warm start: %s: %v; starting from the weights' picks\n", path, err)
		return nil
	}
	start, kept := search.WarmStart(cands, prev, exclude)
	if kept == 0 {
		fmt.Printf("warm start: none of %s's best set is a candidate; starting from the weights' picks\n", path)
		return nil
	}
	fmt.Printf("warm start: %d of %d items of %s's best set kept, the rest from the weights\n", kept, len(prev), path)
	return start
}
