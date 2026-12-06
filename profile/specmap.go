package profile

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/siml"
	"google.golang.org/protobuf/encoding/protojson"
)

// specmap.json: the pinned spec map (spec §4). The player is upstream's own JSON for a Player, so the spec oneof and
// its options need no per-spec code here.
//
//go:embed specmap.json
var specMapJSON []byte

type specRow struct {
	Prepped    string          `json:"prepped"`
	Confidence string          `json:"confidence"`
	APL        string          `json:"apl"`
	Player     json.RawMessage `json:"player"`
}

// SpecTemplate: the spec map's player for a Prepped spec key ("Druid FERAL_CAT"), without its rotation.
func SpecTemplate(key string) (*proto.Player, string, error) {
	var m struct{ Specs []specRow }
	if err := json.Unmarshal(specMapJSON, &m); err != nil {
		return nil, "", err
	}
	for _, r := range m.Specs {
		if r.Prepped != key {
			continue
		}
		p := &proto.Player{}
		if err := protojson.Unmarshal(r.Player, p); err != nil {
			return nil, "", fmt.Errorf("spec map %s: %w", key, err)
		}
		if p.GetRace() == proto.Race_RaceUnknown {
			return nil, "", fmt.Errorf("spec map %s: no reference race yet (the owner's choice, spec §4)", key)
		}
		return p, r.APL, nil
	}
	return nil, "", fmt.Errorf("spec map has no %q", key)
}

// SpecPlayer: the spec map's player for key, with its APL read from the upstream checkout.
func SpecPlayer(key, upstream string) (*proto.Player, error) {
	p, apl, err := SpecTemplate(key)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(apl, ".siml") {
		return nil, fmt.Errorf("spec map %s: reading APL %q isn't supported yet (only .siml)", key, apl)
	}
	f, err := siml.ReadFile(filepath.Join(upstream, apl))
	if err != nil {
		return nil, err
	}
	p.Rotation = f.Rotation()
	return p, nil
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
