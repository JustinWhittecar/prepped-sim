// Package crosscheck compares Prepped's candidate items with upstream wowsims/forever's item database
// (spec §3): Prepped is authoritative on which items exist, upstream on their stats.
package crosscheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// Candidate is one item from Prepped's candidate export. Stats use upstream's proto Stat names
// (StatAgility, StatArmor, ...); the export translates Prepped's keys into them.
type Candidate struct {
	ID         int                `json:"id"`
	Name       string             `json:"name"`
	Slot       string             `json:"slot"`
	WeightRank int                `json:"weightRank"` // 1 = best in its slot by SimGear weights
	Stats      map[string]float64 `json:"stats"`
}

// Upstream is the part of db.json the check needs: base stats by item ID, keyed by proto Stat index.
type Upstream map[int]map[int]float64

type Mismatch struct {
	ItemID   int
	Stat     string
	Prepped  float64
	Upstream float64
}

type Report struct {
	Mismatches []Mismatch
	Missing    []int // missing upstream and in its slot's top K by weights: fails the run
	Estimated  []int // missing upstream but outside its slot's top K: ranked by weights, not simmed
}

func (r Report) OK() bool { return len(r.Mismatches) == 0 && len(r.Missing) == 0 }

// statNames is upstream's proto Stat enum (proto/common.proto at v1.0.25), in index order.
// Replaced by the generated proto.Stat_value once prepped-sim imports the engine.
var statNames = []string{
	"StatStrength", "StatAgility", "StatStamina", "StatIntellect",
	"StatHealingPower", "StatSpellDamage", "StatArcaneDamage", "StatFireDamage", "StatFrostDamage",
	"StatHolyDamage", "StatNatureDamage", "StatShadowDamage",
	"StatSpellPiercing", "StatSpirit",
	"StatAttackPower", "StatRangedAttackPower", "StatFeralAttackPower",
	"StatHitRating", "StatCritRating", "StatHasteRating",
	"StatArmorPenetration", "StatExpertiseRating",
	"StatDefenseRating", "StatBlockRating", "StatBlockValue", "StatDodgeRating", "StatParryRating",
	"StatArmor", "StatBonusArmor",
	"StatHealth", "StatMana", "StatMP5",
	"StatArcaneResistance", "StatFireResistance", "StatFrostResistance", "StatNatureResistance", "StatShadowResistance",
	"StatPhysicalDamage", "StatArmorNoMods", "StatHP5",
}

var statIndex = func() map[string]int {
	m := make(map[string]int, len(statNames))
	for i, n := range statNames {
		m[n] = i
	}
	return m
}()

// notCompared: upstream stats Prepped's stat vocabulary (SimGear's) has no word for, so a difference there
// says nothing about whether the two agree on the item (owner decision 2026-12-04: compare shared stats only).
// Upstream stays authoritative for them; they're simmed as upstream has them.
var notCompared = map[string]bool{
	"StatSpellPiercing": true, "StatHasteRating": true, "StatExpertiseRating": true, "StatPhysicalDamage": true, "StatHP5": true,
	"StatArcaneResistance": true, "StatFireResistance": true, "StatFrostResistance": true, "StatNatureResistance": true,
	"StatShadowResistance": true,
	// SimGear's stat list has no nature spell damage (no ITEM_MOD_NATURE_DAMAGE_DONE in its key map).
	"StatNatureDamage": true,
	// SimGear folds "spell damage" and "spell damage and healing" into one SpellPower, so upstream's healing
	// power can't be predicted from it.
	"StatHealingPower": true,
}

// comparable is an upstream item's stats as Prepped expresses them: Prepped's armor is one number, upstream
// splits it into Armor and BonusArmor.
func comparable(stats map[int]float64) map[int]float64 {
	out := make(map[int]float64, len(stats))
	for i, v := range stats {
		out[i] = v
	}
	armor, bonus := statIndex["StatArmor"], statIndex["StatBonusArmor"]
	out[armor] += out[bonus]
	delete(out, bonus)
	return out
}

func LoadUpstream(r io.Reader) (Upstream, error) {
	var db struct {
		Items []struct {
			ID             int `json:"id"`
			ScalingOptions map[string]struct {
				Stats map[string]float64 `json:"stats"`
			} `json:"scalingOptions"`
		} `json:"items"`
	}
	if err := json.NewDecoder(r).Decode(&db); err != nil {
		return nil, err
	}
	up := make(Upstream, len(db.Items))
	for _, it := range db.Items {
		stats := map[int]float64{}
		for k, v := range it.ScalingOptions["0"].Stats {
			i, err := strconv.Atoi(k)
			if err != nil {
				return nil, err
			}
			stats[i] = v
		}
		up[it.ID] = stats
	}
	return up, nil
}

func Run(cands []Candidate, up Upstream, topK int) Report {
	var rep Report
	for _, c := range cands {
		if _, ok := up[c.ID]; !ok {
			if c.WeightRank <= topK {
				rep.Missing = append(rep.Missing, c.ID)
			} else {
				rep.Estimated = append(rep.Estimated, c.ID)
			}
			continue
		}
		prepped := map[int]float64{}
		var unknown []string
		for name, v := range c.Stats {
			if i, ok := statIndex[name]; ok {
				prepped[i] = v
			} else {
				unknown = append(unknown, name)
			}
		}
		theirs := comparable(up[c.ID])
		for i, name := range statNames {
			if notCompared[name] {
				continue
			}
			if p, u := prepped[i], theirs[i]; p != u {
				rep.Mismatches = append(rep.Mismatches, Mismatch{ItemID: c.ID, Stat: name, Prepped: p, Upstream: u})
			}
		}
		// A name upstream has no stat for can never match: report it as itself, never as some other stat.
		sort.Strings(unknown)
		for _, name := range unknown {
			rep.Mismatches = append(rep.Mismatches, Mismatch{ItemID: c.ID, Stat: name, Prepped: c.Stats[name]})
		}
	}
	return rep
}

// LoadSetNames: the item set names in db.json, by set ID (setId and setName on each piece), for the report.
func LoadSetNames(r io.Reader) (map[int]string, error) {
	var db struct {
		Items []struct {
			SetID   int    `json:"setId"`
			SetName string `json:"setName"`
		} `json:"items"`
	}
	if err := json.NewDecoder(r).Decode(&db); err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, it := range db.Items {
		if it.SetID != 0 {
			out[it.SetID] = it.SetName
		}
	}
	return out, nil
}

// LoadUpstreamDir: the items and set names of upstream's database directory (assets/database): db.json and, when
// present, leftover_db.json, the items upstream's "simmable" filters leave out of db.json, which its loader
// (loader.go) merges into the engine's tables, so the engine races them too. db.json wins where both hold an item.
func LoadUpstreamDir(dir string) (Upstream, map[int]string, error) {
	up, names := Upstream{}, map[int]string{}
	for _, name := range []string{"leftover_db.json", "db.json"} { // db.json last: it wins
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) && name == "leftover_db.json" {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		items, err := LoadUpstream(bytes.NewReader(b))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		sets, err := LoadSetNames(bytes.NewReader(b))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		for id, s := range items {
			up[id] = s
		}
		for id, n := range sets {
			names[id] = n
		}
	}
	return up, names, nil
}
