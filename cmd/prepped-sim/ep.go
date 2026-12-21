package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/JustinWhittecar/prepped-sim/emit"
	"github.com/JustinWhittecar/prepped-sim/ep"
)

// readEP: cmd/ep's file for emit (prepped#271 Phase 1). It must be this spec's, measured at the run's upstream tag:
// EP from another spec or engine would be emitted as this run's.
func readEP(path, spec, upstream string) (*emit.EP, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f ep.File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Spec != spec {
		return nil, fmt.Errorf("%s: EP for %q, not %q", path, f.Spec, spec)
	}
	if f.Upstream != upstream {
		return nil, fmt.Errorf("%s: EP measured at upstream %q, the run is at %q", path, f.Upstream, upstream)
	}
	if len(f.EP) == 0 {
		return nil, fmt.Errorf("%s: no EP", path)
	}
	e := &emit.EP{Values: f.EP, Stdev: f.Stdev, Gear: f.Gear, Metric: f.Metric, Reference: f.Reference, Upstream: f.Upstream}
	for k, d := range f.Drift {
		if e.Drift == nil {
			e.Drift = map[string]emit.Drift{}
		}
		e.Drift[k] = emit.Drift{Ours: d.Ours, Upstream: d.Upstream, Pct: d.Pct}
	}
	if f.Threat != nil {
		e.Threat = &emit.ThreatEP{Values: f.Threat.EP, Stdev: f.Threat.Stdev, Reference: f.Threat.Reference}
	}
	if err := e.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return e, nil
}

// epOrNone: readEP for the run's end. EP it can't use is a warning (an annotation on CI), and the run goes on without
// ep: hours of rankings don't fail for it.
func epOrNone(path, spec, upstream string) *emit.EP {
	e, err := readEP(path, spec, upstream)
	if err != nil {
		fmt.Printf("::warning::%s: no EP in this run: %v\n", spec, err)
		return nil
	}
	fmt.Printf("ep: %s %s EP over %s on %s, %d stats\n", path, e.Metric, e.Reference, e.Gear, len(e.Values))
	return e
}
