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

// itemTypeTrinket is upstream's proto ItemType for a trinket (ItemType_ItemTypeTrinket).
const itemTypeTrinket = 12

// Trinket: what upstream's game data says a trinket does beyond its stats. Effect names the first of its effects
// the sim would need code for ("on-use", "proc", "stat aura"; "" for none); NoData: leftover_db.json's, which carries
// no effect data at all.
type Trinket struct {
	Effect string
	NoData bool
}

// LoadTrinketsDir: every trinket in upstream's database directory (db.json and, when present, leftover_db.json),
// by item ID. An effect is an on-use, a proc, or an aura carrying stats (its own scaling stats or a stacking aura):
// the item stats hold none of them. A bare equip aura (a buff ID and nothing else) is not one: the generator
// writes such an aura's stats into the item's (Briarwood Reed), or it does nothing a sim counts (mount speed,
// water breathing).
func LoadTrinketsDir(dir string) (map[int]Trinket, error) {
	out := map[int]Trinket{}
	for _, name := range []string{"leftover_db.json", "db.json"} { // db.json last: it wins
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) && name == "leftover_db.json" {
			continue
		}
		if err != nil {
			return nil, err
		}
		var db struct {
			Items []struct {
				ID          int `json:"id"`
				Type        int `json:"type"`
				ItemEffects []struct {
					OnUse          json.RawMessage            `json:"onUse"`
					Proc           json.RawMessage            `json:"proc"`
					ScalingOptions map[string]json.RawMessage `json:"scalingOptions"`
					StackingAura   json.RawMessage            `json:"stackingAura"`
				} `json:"itemEffects"`
			} `json:"items"`
		}
		if err := json.Unmarshal(b, &db); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, it := range db.Items {
			if it.Type != itemTypeTrinket {
				continue
			}
			t := Trinket{NoData: name == "leftover_db.json"}
		effects:
			for _, e := range it.ItemEffects {
				switch {
				case e.OnUse != nil:
					t.Effect = "on-use"
				case e.Proc != nil:
					t.Effect = "proc"
				case len(e.ScalingOptions) > 0 || e.StackingAura != nil:
					t.Effect = "stat aura"
				default:
					continue
				}
				break effects
			}
			out[it.ID] = t
		}
	}
	return out, nil
}

// Unmodelled (owner 2026-12-08): the trinkets whose value is an effect the engine has no code for, by item ID, each
// with why: its effect, or "no effect data (leftover_db.json)". registered(id): whether upstream registered code for
// the item (core.HasItemEffect); a registered trinket is raced whatever its data says. Racing one of these would
// count its stats alone; they are estimated from Prepped's weights instead. A trinket with stats and no effect is a
// stat stick the engine races in full.
func Unmodelled(trinkets map[int]Trinket, registered func(int32) bool) map[int]string {
	out := map[int]string{}
	for id, t := range trinkets {
		if registered(int32(id)) {
			continue
		}
		switch {
		case t.NoData:
			out[id] = "no effect data (leftover_db.json)"
		case t.Effect != "":
			out[id] = t.Effect
		}
	}
	return out
}

// Upstream's proto enums RowClass reads (proto/common.proto): ItemType and RangedWeaponType.
const (
	itemTypeWeapon = 13
	itemTypeRanged = 14
	rangedIdol     = 6
	rangedSigil    = 9 // idol, libram, totem, sigil: 6 to 9
)

// Item: what upstream's database says about an item's kind, for RowClass.
type Item struct {
	Type       int // proto ItemType: 12 trinket, 13 weapon (shields and held-in-off-hand items too), 14 ranged
	RangedType int // proto RangedWeaponType: 6 idol, 7 libram, 8 totem, 9 sigil
	SetID      int
	// From its itemEffects (db.json only: leftover_db.json carries none): an on-use, a proc, a stacking aura; an
	// equip aura with stats of its own (StatAura); an aura with nothing but a buff ID (BareAura: the generator wrote
	// its stats into the item's, or it does nothing a sim counts).
	OnUse, Proc, Stacking, StatAura, BareAura bool
}

// LoadItemsDir: every item in upstream's database directory (db.json and, when present, leftover_db.json), by ID,
// as RowClass reads it. db.json wins where both hold an item.
func LoadItemsDir(dir string) (map[int]Item, error) {
	out := map[int]Item{}
	for _, name := range []string{"leftover_db.json", "db.json"} { // db.json last: it wins
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) && name == "leftover_db.json" {
			continue
		}
		if err != nil {
			return nil, err
		}
		var db struct {
			Items []struct {
				ID          int `json:"id"`
				Type        int `json:"type"`
				RangedType  int `json:"rangedWeaponType"`
				SetID       int `json:"setId"`
				ItemEffects []struct {
					OnUse          json.RawMessage            `json:"onUse"`
					Proc           json.RawMessage            `json:"proc"`
					ScalingOptions map[string]json.RawMessage `json:"scalingOptions"`
					StackingAura   json.RawMessage            `json:"stackingAura"`
				} `json:"itemEffects"`
			} `json:"items"`
		}
		if err := json.Unmarshal(b, &db); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, it := range db.Items {
			item := Item{Type: it.Type, RangedType: it.RangedType, SetID: it.SetID}
			for _, e := range it.ItemEffects {
				switch {
				case e.OnUse != nil:
					item.OnUse = true
				case e.Proc != nil:
					item.Proc = true
				case e.StackingAura != nil:
					item.Stacking = true
				case len(e.ScalingOptions) > 0:
					item.StatAura = true
				default:
					item.BareAura = true
				}
			}
			out[it.ID] = item
		}
	}
	return out, nil
}

// RowClass (owner, prepped-sim#48): why a narrowed (DPS) run ranks the item per slot, or "" when Prepped's stat
// weights can score it and it gets no row. Rows go to what weights can't score: set pieces ("set"), weapons, shields
// and held-in-off-hand items included ("weapon"), relics ("relic": idols, librams, totems, sigils), every trinket,
// with or without an effect ("trinket"), and any other item with an on-use, a proc or a stacking aura in upstream's
// data, or effect code upstream registered for it (registered: core.HasItemEffect) ("effect"). An equip aura that is
// only stats, or a bare one, is a plain stat: weights score it.
func RowClass(it Item, registered bool) string {
	switch {
	case it.SetID != 0:
		return "set"
	case it.Type == itemTypeRanged && it.RangedType >= rangedIdol && it.RangedType <= rangedSigil:
		return "relic"
	case it.Type == itemTypeWeapon || it.Type == itemTypeRanged:
		return "weapon"
	case it.Type == itemTypeTrinket:
		return "trinket"
	case it.OnUse || it.Proc || it.Stacking || registered:
		return "effect"
	}
	return ""
}
