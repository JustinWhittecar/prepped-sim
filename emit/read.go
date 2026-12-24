package emit

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/JustinWhittecar/prepped-sim/search"
)

var (
	firstBest = regexp.MustCompile(`(?s)\n\s*cases = \{.*?\bbest = \{([^}]*)\}`)
	setEntry  = regexp.MustCompile(`\[(\d+)\] = (\d+)`)
)

// ReferenceBest: the reference best set (cases[1]'s) of a data/sim/<SPEC>.lua that Lua wrote, by position: what a warm
// start seeds from (search.WarmStart). An error when the file holds no best set as Lua writes one. A file with several
// encounters gives its first.
func ReferenceBest(lua []byte) (search.Set, error) {
	m := firstBest.FindSubmatch(lua)
	if m == nil {
		return nil, fmt.Errorf("no cases with a best set")
	}
	position := map[int]string{}
	for p, inv := range inventory {
		position[inv] = p
	}
	out := search.Set{}
	for _, e := range setEntry.FindAllSubmatch(m[1], -1) {
		inv, _ := strconv.Atoi(string(e[1]))
		id, err := strconv.Atoi(string(e[2]))
		p, ok := position[inv]
		if err != nil || !ok {
			return nil, fmt.Errorf("best set: entry %s is no slot and item", e[0])
		}
		out[p] = id
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the best set is empty")
	}
	return out, nil
}
