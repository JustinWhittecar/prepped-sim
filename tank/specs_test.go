package tank

import (
	"encoding/json"
	"os"
	"testing"
)

// Owner, 2026-12-07: tank rankings ship for Feral bear only; Warrior and Paladin stay on weights. run.yml's
// prepped-sim action runs a tank spec on CI only when its row says ship.
func TestOnlyTheBearShips(t *testing.T) {
	b, err := os.ReadFile("specs.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Specs []struct {
			Prepped string `json:"prepped"`
			Ship    bool   `json:"ship"`
		} `json:"specs"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Specs {
		if want := s.Prepped == "Druid FERAL_BEAR"; s.Ship != want {
			t.Errorf("%s: ship %v, want %v", s.Prepped, s.Ship, want)
		}
	}
}
