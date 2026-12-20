// Package tank is the tank role (spec §6, milestone 4): the tank spec map, and the request a tank set is simmed with,
// upstream's default tank encounter (request.go). Ranking by TMI among sets at or above the threat floor is the
// engine's (engine.Racer with Tank set).
package tank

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
)

//go:embed specs.json
var specsJSON []byte

type specRow struct {
	Prepped    string          `json:"prepped"`
	Key        string          `json:"key"`
	Confidence string          `json:"confidence"`
	APL        string          `json:"apl"`
	Player     json.RawMessage `json:"player"`
}

// Specs: the tank spec map's Prepped keys, in file order.
func Specs() []string {
	var m struct{ Specs []specRow }
	if err := json.Unmarshal(specsJSON, &m); err != nil {
		panic(err)
	}
	var out []string
	for _, r := range m.Specs {
		out = append(out, r.Prepped)
	}
	return out
}

// Row: the tank spec map's row for key, its JSON as pinned (a run fingerprints it).
func Row(key string) ([]byte, error) {
	var m struct{ Specs []json.RawMessage }
	if err := json.Unmarshal(specsJSON, &m); err != nil {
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
	return nil, fmt.Errorf("tank spec map has no %q", key)
}

// Key: the spec's file and table key in Prepped (data/sim/<key>.lua, ns.SimRankings[key]): the row's key where
// the spec name alone collides (Warrior and Paladin both have PROTECTION), else the spec name ("FERAL_BEAR").
func Key(spec string) (string, error) {
	raw, err := Row(spec)
	if err != nil {
		return "", err
	}
	var r specRow
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", err
	}
	if r.Key != "" {
		return r.Key, nil
	}
	return spec[strings.LastIndex(spec, " ")+1:], nil
}

// Player: the tank spec map's player for key with its APL read from the upstream checkout. Its healing model is the
// encounter's (Profile.Apply), as upstream's UI gives every tank the preset's.
func Player(key, upstream string) (*proto.Player, error) {
	raw, err := Row(key)
	if err != nil {
		return nil, err
	}
	var r specRow
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	p := &proto.Player{}
	if err := protojson.Unmarshal(r.Player, p); err != nil {
		return nil, fmt.Errorf("tank spec map %s: %w", key, err)
	}
	path := filepath.Join(upstream, r.APL)
	switch {
	case strings.HasSuffix(r.APL, ".siml"):
		f, err := siml.ReadFile(path)
		if err != nil {
			return nil, err
		}
		p.Rotation = f.Rotation()
	case strings.HasSuffix(r.APL, ".json"):
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		p.Rotation = &proto.APLRotation{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, p.Rotation); err != nil {
			return nil, fmt.Errorf("tank spec map %s APL: %w", key, err)
		}
	default:
		return nil, fmt.Errorf("tank spec map %s: APL %q is neither .siml nor .json", key, r.APL)
	}
	if p.Rotation == nil || len(p.Rotation.PriorityList) == 0 {
		return nil, fmt.Errorf("tank spec map %s: APL %s has no priority list", key, r.APL)
	}
	return p, nil
}
