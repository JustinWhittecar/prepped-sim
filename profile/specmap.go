package profile

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
	"google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

// specmap.json: the pinned spec map (spec §4). The player is upstream's own JSON for a Player, so the spec oneof and
// its options need no per-spec code here.
//
//go:embed specmap.json
var specMapJSON []byte

type specRow struct {
	Prepped    string `json:"prepped"`
	Confidence string `json:"confidence"`
	APL        string `json:"apl"`
	// Settings: an upstream setup (a full .siml or a .build.json) the player's spec options, reaction and channel
	// clip timings, distance and facing come from; the row's own player fields win over it. "": none.
	Settings string          `json:"settings"`
	Player   json.RawMessage `json:"player"`
	// Consumables: rows the run adds after Prepped's plan, for what the plan has no row for (a Rogue's poisons:
	// Prepped has none, prepped-sim#19). Family "weapon" rows go on the hands by Consumes's rule.
	Consumables []Consumable `json:"consumables"`
}

// SpecConsumables: the spec map's own consumable rows for key, to add after Prepped's plan; none for most specs.
func SpecConsumables(key string) ([]Consumable, error) {
	r, err := row(key)
	if err != nil {
		return nil, err
	}
	return r.Consumables, nil
}

// row: the spec map's row for a Prepped spec key ("Druid FERAL_CAT").
func row(key string) (specRow, error) {
	var m struct{ Specs []specRow }
	if err := json.Unmarshal(specMapJSON, &m); err != nil {
		return specRow{}, err
	}
	for _, r := range m.Specs {
		if r.Prepped == key {
			return r, nil
		}
	}
	return specRow{}, fmt.Errorf("spec map has no %q", key)
}

// SpecTemplate: the spec map's player for a Prepped spec key ("Druid FERAL_CAT"), as the row writes it: without
// its rotation or the settings its upstream setup adds.
func SpecTemplate(key string) (*proto.Player, string, error) {
	r, err := row(key)
	if err != nil {
		return nil, "", err
	}
	p := &proto.Player{}
	if err := protojson.Unmarshal(r.Player, p); err != nil {
		return nil, "", fmt.Errorf("spec map %s: %w", key, err)
	}
	if p.GetRace() == proto.Race_RaceUnknown {
		return nil, "", fmt.Errorf("spec map %s: no reference race yet (the owner's choice, spec §4)", key)
	}
	if r.APL == "" {
		return nil, "", fmt.Errorf("spec map %s: no APL (upstream has no rotation for it)", key)
	}
	return p, r.APL, nil
}

// SpecPlayer: the spec map's player for key: its settings setup's player options (if it names one) under the row's
// own fields, and the rotation of its APL, both read from the upstream checkout.
func SpecPlayer(key, upstream string) (*proto.Player, error) {
	t, apl, err := SpecTemplate(key)
	if err != nil {
		return nil, err
	}
	r, _ := row(key)
	p := &proto.Player{}
	if r.Settings != "" {
		s, err := readSettings(filepath.Join(upstream, r.Settings))
		if err != nil {
			return nil, fmt.Errorf("spec map %s: settings: %w", key, err)
		}
		from := s.GetPlayer()
		if from.GetClass() != t.GetClass() {
			return nil, fmt.Errorf("spec map %s: settings %s are a %v's, not a %v's", key, r.Settings, from.GetClass(), t.GetClass())
		}
		// Only how the player plays; gear, consumables, buffs, race, professions and talents are the reference's.
		p.Spec = from.Spec
		p.ReactionTimeMs, p.ReactionTimeMaxMs = from.ReactionTimeMs, from.ReactionTimeMaxMs
		p.ChannelClipDelayMs, p.ChannelClipDelayMaxMs = from.ChannelClipDelayMs, from.ChannelClipDelayMaxMs
		p.DistanceFromTarget, p.InFrontOfTarget = from.DistanceFromTarget, from.InFrontOfTarget
	}
	googleProto.Merge(p, t)
	rot, err := readRotation(filepath.Join(upstream, apl))
	if err != nil {
		return nil, fmt.Errorf("spec map %s: APL: %w", key, err)
	}
	p.Rotation = rot
	return p, nil
}

// readSettings: an upstream setup: a full .siml (with its use lines) or a .build.json (IndividualSimSettings JSON).
func readSettings(path string) (*proto.IndividualSimSettings, error) {
	if strings.HasSuffix(path, ".json") {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		s := &proto.IndividualSimSettings{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return s, nil
	}
	f, err := siml.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return f.Settings, nil
}

// readRotation: an APL in any form upstream keeps them: an .apl.siml or a full .siml holding one, an .apl.json
// (APLRotation JSON), or a .build.json (its player's rotation).
func readRotation(path string) (*proto.APLRotation, error) {
	switch {
	case strings.HasSuffix(path, ".build.json"):
		s, err := readSettings(path)
		if err != nil {
			return nil, err
		}
		return s.GetPlayer().GetRotation(), nil
	case strings.HasSuffix(path, ".json"):
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rot := &proto.APLRotation{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, rot); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return rot, nil
	case strings.HasSuffix(path, ".siml"):
		f, err := siml.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return f.Rotation(), nil
	}
	return nil, fmt.Errorf("%s: not an APL upstream writes (.siml, .apl.json or .build.json)", path)
}

// SpecRow: the spec map's row for key, its JSON as pinned (a run fingerprints it).
func SpecRow(key string) ([]byte, error) {
	var m struct{ Specs []json.RawMessage }
	if err := json.Unmarshal(specMapJSON, &m); err != nil {
		return nil, err
	}
	for _, raw := range m.Specs {
		var r specRow
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if r.Prepped == key {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("spec map has no %q", key)
}
