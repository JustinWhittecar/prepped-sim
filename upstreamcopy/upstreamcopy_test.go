// Package upstreamcopy checks the spec maps' copies of upstream's presets against the pinned wowsims/forever checkout.
// Owner 2026-12-16: a pin bump merges on its own once every check passes, so a copy upstream changed has to fail one.
package upstreamcopy

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// upstream: the checkout at the pinned tag, where go.mod's replace points: $PREPPED_SIM_UPSTREAM, or ../src/forever
// beside the repo (CI's checkout).
var upstream = func() string {
	if d := os.Getenv("PREPPED_SIM_UPSTREAM"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "src", "forever")
}()

type specMap struct {
	Specs []struct {
		Prepped string `json:"prepped"`
		Source  string `json:"source"`
		Talents string `json:"talents"` // heal/specmap.json's rows with a build file
		Player  struct {
			TalentsString string `json:"talentsString"`
		} `json:"player"`
	} `json:"specs"`
}

// Every talent string a spec map copies is still in that spec's upstream folder (ui/specs/<dir>, the source line's
// "<dir>:"), in a presets.ts, .siml or .build.json. Upstream changing a preset drops the old string, so the copy fails
// here until it's updated.
func TestTalentCopiesAreUpstreams(t *testing.T) {
	checked := 0
	for _, f := range []string{"profile/specmap.json", "heal/specmap.json", "tank/specs.json"} {
		raw, err := os.ReadFile(filepath.Join("..", f))
		if err != nil {
			t.Fatal(err)
		}
		var m specMap
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, s := range m.Specs {
			talents := s.Player.TalentsString
			if talents == "" {
				talents = s.Talents
			}
			if talents == "" {
				continue // no copy: unmapped, or the talents are read from upstream's build file at run time
			}
			dir, _, ok := strings.Cut(s.Source, ":")
			if !ok || strings.ContainsAny(dir, " (") {
				t.Errorf("%s %s: source %q doesn't start with upstream's ui/specs folder (\"<dir>: ...\")", f, s.Prepped, s.Source)
				continue
			}
			root := filepath.Join(upstream, "ui", "specs", dir)
			found := false
			err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || found {
					return err
				}
				b, err := os.ReadFile(path)
				if err == nil && strings.Contains(string(b), talents) {
					found = true
				}
				return err
			})
			if err != nil {
				t.Errorf("%s %s: reading %s: %v", f, s.Prepped, root, err)
				continue
			}
			if !found {
				t.Errorf("%s %s: talents %s are no longer anywhere in upstream's ui/specs/%s: copy the preset's new string", f, s.Prepped, talents, dir)
			}
			checked++
		}
	}
	t.Logf("%d talent copies checked against %s", checked, upstream)
	if checked < 24 {
		t.Errorf("checked %d talent copies, want at least 24 (28 specs have one): did the spec maps' shape change?", checked)
	}
}
