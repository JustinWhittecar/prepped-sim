package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/ep"
	"github.com/JustinWhittecar/prepped-sim/worth"
)

func writeWorth(t *testing.T, f worth.File) string {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "worth.json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadWorthTakesOnlyThisSpecsAtTheRunsTag(t *testing.T) {
	const spec, tag, gear = "Druid FERAL_BEAR", "v1.0.57", "ui/specs/druid/feralbear/gear_sets/bear.gear.siml"
	good := worth.File{Spec: spec, Upstream: tag, Gear: gear, Metric: "tmi",
		Sets:  map[int]map[int]worth.Value{1667: {4: {V: 2, SE: 0.5, Threat: &worth.Value{V: 9, SE: 0.25}}}},
		Items: map[int]worth.Value{11815: {Threat: &worth.Value{V: 6, SE: 0.5}}}}
	weights := ep.File{Spec: spec, Upstream: tag, Gear: gear, Metric: "tmi", Weight: 12.5, Threat: &ep.Threat{Weight: 1.5}}
	w, err := readWorth(writeWorth(t, good), writeEP(t, weights), spec, tag)
	if err != nil {
		t.Fatal(err)
	}
	if v := w.Sets[1667][4]; v.V != 2 || v.SE != 0.5 || v.Threat.V != 9 || v.Threat.SE != 0.25 || w.Effects[11815].Threat.V != 6 ||
		w.PerEP != 12.5 || w.ThreatPerEP != 1.5 || w.Metric != "tmi" || w.Gear != gear || w.Upstream != tag {
		t.Errorf("read %+v", w)
	}
	// Without the run's weights, or with another run's, the worths stand and what an EP point is worth isn't known.
	other := weights
	other.Gear = "another"
	for name, epPath := range map[string]string{"none": "", "missing": "/none.json", "on other gear": writeEP(t, other)} {
		if w, err := readWorth(writeWorth(t, good), epPath, spec, tag); err != nil || w.PerEP != 0 || w.ThreatPerEP != 0 {
			t.Errorf("weights %s: %+v, %v", name, w, err)
		}
	}
	if _, err := readWorth(writeWorth(t, good), "", "Druid FERAL_CAT", tag); err == nil {
		t.Error("another spec's worths read")
	}
	if _, err := readWorth(writeWorth(t, good), "", spec, "v1.0.58"); err == nil {
		t.Error("worths from another upstream tag read")
	}
	empty := good
	empty.Sets, empty.Items = nil, nil
	if w := worthOrNone(writeWorth(t, empty), "", spec, tag); w != nil {
		t.Errorf("the run kept worths it can't write: %+v", w)
	}
	if w := worthOrNone(filepath.Join(t.TempDir(), "none.json"), "", spec, tag); w != nil {
		t.Errorf("a missing file read: %+v", w)
	}
	if w := worthOrNone(writeWorth(t, good), "", spec, tag); w == nil {
		t.Error("the run dropped good worths")
	}
}
