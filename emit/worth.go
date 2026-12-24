package emit

import (
	"bytes"
	"fmt"
	"math"
	"slices"
)

// Worth: a spec's set bonuses' and item effects' worths (package worth), written as setValues, effects, worthMetric,
// worthGear, worthUpstream, worthPerEP and worthPerThreatEP.
type Worth struct {
	Metric   string // "dps", "tmi" or "hps" (a healer's)
	Gear     string // the reference gear, a file under the upstream checkout; a healer's, the run's best set
	Upstream string // the tag they were measured at
	// PerEP: what 1 EP is worth in Metric; ThreatPerEP: what 1 threat EP is worth in TPS. 0: not known, not written.
	PerEP, ThreatPerEP float64
	Sets               map[int]map[int]WorthValue // [set ID][pieces]
	Effects            map[int]WorthValue         // by item ID
}

// WorthValue: a worth in the metric (more is better in all) and its standard error.
type WorthValue struct {
	V, SE  float64
	Threat *WorthValue // a tank's, in TPS
}

// Check: whether emit can write w: a known metric, its gear and upstream tag, at least one worth, and every one under
// a positive ID, finite, with threat if and only if it is a tank's. The run checks its worths before they are emitted,
// so ones it can't write cost the run those fields and nothing else.
func (w Worth) Check() error {
	switch w.Metric {
	case "dps", "tmi", "hps":
	default:
		return fmt.Errorf("worth: unknown metric %q", w.Metric)
	}
	if w.Gear == "" || w.Upstream == "" {
		return fmt.Errorf("worth: no gear (%q) or upstream tag (%q)", w.Gear, w.Upstream)
	}
	for _, p := range []float64{w.PerEP, w.ThreatPerEP} {
		if !finite(p) || p < 0 {
			return fmt.Errorf("worth: %v per EP", p)
		}
	}
	if len(w.Sets) == 0 && len(w.Effects) == 0 {
		return fmt.Errorf("worth: none")
	}
	check := func(what string, id int, v WorthValue) error {
		ok := id > 0 && finite(v.V) && finite(v.SE) && v.SE >= 0 && (v.Threat != nil) == (w.Metric == "tmi")
		if ok && v.Threat != nil {
			ok = finite(v.Threat.V) && finite(v.Threat.SE) && v.Threat.SE >= 0 && v.Threat.Threat == nil
		}
		if !ok {
			return fmt.Errorf("worth: %s %d: %+v", what, id, v)
		}
		return nil
	}
	for id, bonuses := range w.Sets {
		if len(bonuses) == 0 {
			return fmt.Errorf("worth: set %d has no bonus", id)
		}
		for n, v := range bonuses {
			if n < 1 {
				return fmt.Errorf("worth: set %d has a %d-piece bonus", id, n)
			}
			if err := check("set", id, v); err != nil {
				return err
			}
		}
	}
	for id, v := range w.Effects {
		if err := check("item", id, v); err != nil {
			return err
		}
	}
	return nil
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func writeWorth(b *bytes.Buffer, w Worth) error {
	if err := w.Check(); err != nil {
		return err
	}
	value := func(v WorthValue) string {
		s := fmt.Sprintf("{ v = %s, se = %s", hundredth(v.V), hundredth(v.SE))
		if v.Threat != nil {
			s += fmt.Sprintf(", threat = { v = %s, se = %s }", hundredth(v.Threat.V), hundredth(v.Threat.SE))
		}
		return s + " }"
	}
	b.WriteString("        setValues = {\n")
	for _, id := range ids(w.Sets) {
		fmt.Fprintf(b, "          [%d] = {", id)
		for _, n := range ids(w.Sets[id]) {
			fmt.Fprintf(b, " [%d] = %s,", n, value(w.Sets[id][n]))
		}
		b.WriteString(" },\n")
	}
	b.WriteString("        },\n        effects = {\n")
	for _, id := range ids(w.Effects) {
		fmt.Fprintf(b, "          [%d] = %s,\n", id, value(w.Effects[id]))
	}
	b.WriteString("        },\n")
	fmt.Fprintf(b, "        worthMetric = %s, worthGear = %s, worthUpstream = %s,\n", str(w.Metric), str(w.Gear), str(w.Upstream))
	if w.PerEP > 0 {
		fmt.Fprintf(b, "        worthPerEP = %s,\n", fine(w.PerEP))
	}
	if w.ThreatPerEP > 0 {
		fmt.Fprintf(b, "        worthPerThreatEP = %s,\n", fine(w.ThreatPerEP))
	}
	return nil
}

func hundredth(x float64) string { return fine(math.Round(x*100) / 100) }

func ids[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
