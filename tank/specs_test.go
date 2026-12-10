package tank

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Owner, 2026-12-10 (#39): every tank spec gets a sim. run.yml's prepped-sim action runs a tank spec on CI only when
// its row says ship. (2026-12-07 to 12-10: the bear only; Warrior and Paladin stayed on weights, #13.)
func TestEveryTankShips(t *testing.T) {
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
		if !s.Ship {
			t.Errorf("%s: ship false, want every tank spec shipped", s.Prepped)
		}
	}
}

// Each spec's run is one file in Prepped (data/sim/<key>.lua) and one handoff branch (sim/<key>), so no two specs
// may share a key: Warrior and Paladin PROTECTION take class-prefixed keys, and no tank key is a DPS or healer
// spec's name.
func TestTankKeysAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, f := range []string{"../profile/specmap.json", "../heal/specmap.json"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Specs []struct {
				Prepped string `json:"prepped"`
			} `json:"specs"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, s := range m.Specs {
			seen[s.Prepped[strings.LastIndex(s.Prepped, " ")+1:]] = s.Prepped
		}
	}
	want := map[string]string{"Druid FERAL_BEAR": "FERAL_BEAR", "Warrior PROTECTION": "WARRIOR_PROTECTION",
		"Paladin PROTECTION": "PALADIN_PROTECTION"}
	tanks := map[string]string{}
	for _, spec := range Specs() {
		key, err := Key(spec)
		if err != nil {
			t.Fatal(err)
		}
		if w, ok := want[spec]; ok && key != w {
			t.Errorf("%s: key %q, want %q", spec, key, w)
		}
		if other, ok := seen[key]; ok {
			t.Errorf("%s: key %q is %s's too", spec, key, other)
		}
		if other, ok := tanks[key]; ok {
			t.Errorf("%s: key %q is %s's too", spec, key, other)
		}
		tanks[key] = spec
	}
}
