package heal

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

//go:embed specmap.json
var specMapJSON []byte

// Spec: one healer spec's row (heal/specmap.json).
type Spec struct {
	Prepped    string `json:"prepped"`
	Status     string `json:"status"` // "simmed" or "unsupported"
	Confidence string `json:"confidence,omitempty"`
	Source     string `json:"source,omitempty"`
	Reason     string `json:"reason,omitempty"` // unsupported: what upstream lacks
	Build      string `json:"build,omitempty"`  // under the upstream checkout
	Talents    string `json:"talents,omitempty"`
	// APL and Setup stand in for Build where upstream has no build file for the spec, only presets.ts (Restoration
	// Shaman): its rotation file under the upstream checkout, read at run time, and a copy of the preset's player
	// (upstream's Player JSON, talents included; preset_test.go fails when upstream's default changes).
	APL   string          `json:"apl,omitempty"`
	Setup json.RawMessage `json:"player,omitempty"`
	// Profiles: the demand profiles the spec ranks against; none: both (DemandProfiles).
	Profiles []string `json:"profiles,omitempty"`
	// FileKey: the key the spec's runs are filed under, when the spec's last word is another class's too (Paladin
	// HOLY: PALADIN_HOLY, as Prepped reads <CLASS>_<SPEC> first; HOLY is the Priest's. Shaman RESTORATION likewise).
	FileKey string `json:"key,omitempty"`
}

// Key: the spec's key in Prepped's data (data/sim/<key>.lua, ns.SimRankings[key]): FileKey, else the spec's last word.
func (s Spec) Key() string {
	if s.FileKey != "" {
		return s.FileKey
	}
	return s.Prepped[strings.LastIndex(s.Prepped, " ")+1:]
}

// File: the upstream file the spec's rotation comes from, for a run's output.
func (s Spec) File() string {
	if s.Build != "" {
		return s.Build
	}
	return s.APL
}

// Simmed: whether upstream can sim the spec's healing.
func (s Spec) Simmed() bool { return s.Status == "simmed" }

// DemandProfiles: the healing-demand profiles the spec's run ranks against, in the file's order: tank then group, unless
// its row names its own.
func (s Spec) DemandProfiles() []string {
	if len(s.Profiles) > 0 {
		return s.Profiles
	}
	return []string{"tank", "group"}
}

// Specs: every healer spec Prepped has, in the map's order.
func Specs() ([]Spec, error) {
	var m struct{ Specs []Spec }
	if err := json.Unmarshal(specMapJSON, &m); err != nil {
		return nil, err
	}
	return m.Specs, nil
}

// SpecFor: the row for a Prepped spec key ("Priest HOLY").
func SpecFor(key string) (Spec, error) {
	specs, err := Specs()
	if err != nil {
		return Spec{}, err
	}
	for _, s := range specs {
		if s.Prepped == key {
			return s, nil
		}
	}
	return Spec{}, fmt.Errorf("healer spec map has no %q", key)
}

// Player: the spec's player from its build file under upstream, with the map's talents. An unsupported spec has none.
func (s Spec) Player(upstream string) (*proto.Player, error) {
	if !s.Simmed() {
		return nil, fmt.Errorf("%s: upstream can't sim its healing: %s", s.Prepped, s.Reason)
	}
	if s.Build == "" {
		return s.presetPlayer(upstream)
	}
	b, err := os.ReadFile(filepath.Join(upstream, s.Build))
	if err != nil {
		return nil, err
	}
	var build struct{ Player json.RawMessage }
	if err := json.Unmarshal(b, &build); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Build, err)
	}
	p := &proto.Player{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(build.Player, p); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Build, err)
	}
	p.TalentsString = s.Talents
	p.Equipment = nil
	return p, nil
}

// presetPlayer: the player of a row without a build file: its own player fields and upstream's rotation file.
func (s Spec) presetPlayer(upstream string) (*proto.Player, error) {
	if len(s.Setup) == 0 || s.APL == "" {
		return nil, fmt.Errorf("%s: the healer spec map has neither a build nor a player and an APL", s.Prepped)
	}
	p := &proto.Player{}
	if err := protojson.Unmarshal(s.Setup, p); err != nil {
		return nil, fmt.Errorf("%s: player: %w", s.Prepped, err)
	}
	rot, err := profile.ReadRotation(filepath.Join(upstream, s.APL))
	if err != nil {
		return nil, fmt.Errorf("%s: APL: %w", s.Prepped, err)
	}
	if len(rot.GetPriorityList()) == 0 {
		return nil, fmt.Errorf("%s: %s has no priority list", s.Prepped, s.APL)
	}
	p.Rotation = rot
	return p, nil
}

// gearOrder: upstream's gear files list items in its ItemSlot order.
var gearOrder = []string{"head", "neck", "shoulder", "back", "chest", "wrist", "hands", "waist", "legs", "feet",
	"finger 1", "finger 2", "trinket 1", "trinket 2", "main hand", "off hand", "ranged"}

// GearSet: an upstream gear file (ui/specs/.../gear_sets/*.gear.json) as a set, enchants dropped.
func GearSet(path string) (search.Set, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var g struct {
		Items []struct {
			ID int `json:"id"`
		}
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	set := search.Set{}
	for i, it := range g.Items {
		if it.ID != 0 && i < len(gearOrder) {
			set[gearOrder[i]] = it.ID
		}
	}
	return set, nil
}
