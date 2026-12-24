package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/worth"
)

// readWorth: cmd/worth's file for emit (prepped#271 Phase 4), which must be this spec's, measured at the run's upstream
// tag. epPath: the run's stat weights ("": none), for what an EP point is worth; only if they are in the same metric on
// the same gear.
func readWorth(path, epPath, spec, upstream string) (*emit.Worth, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f worth.File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Spec != spec {
		return nil, fmt.Errorf("%s: worths for %q, not %q", path, f.Spec, spec)
	}
	if f.Upstream != upstream {
		return nil, fmt.Errorf("%s: worths measured at upstream %q, the run is at %q", path, f.Upstream, upstream)
	}
	value := func(v worth.Value) emit.WorthValue {
		out := emit.WorthValue{V: v.V, SE: v.SE}
		if v.Threat != nil {
			out.Threat = &emit.WorthValue{V: v.Threat.V, SE: v.Threat.SE}
		}
		return out
	}
	w := &emit.Worth{Metric: f.Metric, Gear: f.Gear, Upstream: f.Upstream, Sets: map[int]map[int]emit.WorthValue{},
		Effects: map[int]emit.WorthValue{}}
	for id, bonuses := range f.Sets {
		w.Sets[id] = map[int]emit.WorthValue{}
		for n, v := range bonuses {
			w.Sets[id][n] = value(v)
		}
	}
	for id, v := range f.Items {
		w.Effects[id] = value(v)
	}
	if e, ok := readEPFile(epPath); ok && e.Spec == spec && e.Upstream == upstream && e.Metric == f.Metric && e.Gear == f.Gear {
		w.PerEP = e.Weight
		if e.Threat != nil {
			w.ThreatPerEP = e.Threat.Weight
		}
	}
	if err := w.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return w, nil
}

func readEPFile(path string) (ep.File, bool) {
	var f ep.File
	if path == "" {
		return f, false
	}
	b, err := os.ReadFile(path)
	return f, err == nil && json.Unmarshal(b, &f) == nil
}

// worthOrNone: readWorth for the run's end. Worths it can't use are a warning (an annotation on CI), and the run goes on
// without them, as epOrNone does.
func worthOrNone(path, epPath, spec, upstream string) *emit.Worth {
	w, err := readWorth(path, epPath, spec, upstream)
	if err != nil {
		fmt.Printf("::warning::%s: no set or effect worths in this run: %v\n", spec, err)
		return nil
	}
	fmt.Printf("worth: %s %s, %d sets, %d item effects, %.4g per EP\n", path, w.Metric, len(w.Sets), len(w.Effects), w.PerEP)
	return w
}
