package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/ep"
)

func writeEP(t *testing.T, f ep.File) string {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "ep.json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadEPTakesOnlyThisSpecsAtTheRunsTag(t *testing.T) {
	good := ep.File{Spec: "Druid FERAL_CAT", Upstream: "v1.0.57", Gear: "ui/specs/druid/feralcat/gear_sets/cat.gear.siml",
		Metric: "dps", Reference: "StatStrength", EP: ep.Values{"StatStrength": 1, "StatAgility": 1.1},
		Stdev: ep.Values{"StatStrength": 0.01, "StatAgility": 0.02},
		Drift: map[string]ep.DriftValue{"StatAgility": {Ours: 1.1, Upstream: 0.9, Pct: 22.2}}}
	e, err := readEP(writeEP(t, good), "Druid FERAL_CAT", "v1.0.57")
	if err != nil {
		t.Fatal(err)
	}
	if e.Values["StatAgility"] != 1.1 || e.Stdev["StatAgility"] != 0.02 || e.Gear != good.Gear || e.Metric != "dps" ||
		e.Reference != "StatStrength" || e.Upstream != "v1.0.57" || e.Drift["StatAgility"].Pct != 22.2 || len(e.Drift) != 1 {
		t.Errorf("read %+v", e)
	}
	if _, err := readEP(writeEP(t, good), "Druid FERAL_BEAR", "v1.0.57"); err == nil {
		t.Error("another spec's EP read")
	}
	if _, err := readEP(writeEP(t, good), "Druid FERAL_CAT", "v1.0.58"); err == nil {
		t.Error("EP from another upstream tag read")
	}
	empty := good
	empty.EP = nil
	if _, err := readEP(writeEP(t, empty), "Druid FERAL_CAT", "v1.0.57"); err == nil {
		t.Error("a file with no EP read")
	}
	unwritable := good
	unwritable.EP = ep.Values{"StatStrength": 1.5, "StatAgility": 1.1} // the reference isn't 1: emit would refuse it
	if _, err := readEP(writeEP(t, unwritable), "Druid FERAL_CAT", "v1.0.57"); err == nil {
		t.Error("EP emit can't write read")
	}
	if e := epOrNone(writeEP(t, unwritable), "Druid FERAL_CAT", "v1.0.57"); e != nil {
		t.Errorf("the run kept EP it can't write: %+v", e)
	}
	if e := epOrNone(writeEP(t, good), "Druid FERAL_CAT", "v1.0.57"); e == nil || e.Values["StatAgility"] != 1.1 {
		t.Errorf("the run dropped good EP: %+v", e)
	}
	if _, err := readEP(filepath.Join(t.TempDir(), "none.json"), "Druid FERAL_CAT", "v1.0.57"); err == nil {
		t.Error("a missing file read")
	}
}
