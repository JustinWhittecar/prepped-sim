// Package combatlog reads one player's encounters out of WoW Forever's advanced combat log (COMBAT_LOG_VERSION 22):
// the COMBATANT_INFO gear, talents and auras at the pull, the auras that land on the player during it, and the
// player's cat damage (white hits, Shred, Rake and Rip ticks, Ferocious Bite) with the unmitigated amount.
package combatlog

import (
	"bufio"
	"encoding/csv"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Abilities compared (spec §8 tolerance), by the spell IDs of the ranks the sim casts: Shred 5, Rake 4, Rip 6,
// Ferocious Bite 5 (the trainer's highest; the book rank 31018 is counted apart).
const (
	White = "white hits"
	Shred = "Shred"
	Rake  = "Rake ticks"
	Rip   = "Rip ticks"
	Bite  = "Ferocious Bite"
)

var abilities = map[string]map[string]string{
	"SPELL_DAMAGE":          {"9830": Shred, "22829": Bite, "31018": Bite + " (book rank)"},
	"SPELL_PERIODIC_DAMAGE": {"9904": Rake, "9896": Rip},
}

// Hit: one landed damage event. Base is the log's unmitigated amount (before armor); CP is the combo points the
// finisher spent (for Rip ticks, the Rip that applied them), 0 when unknown. Extra, for Ferocious Bite only, is the
// energy the cast had beyond its cost, which Bite turns into damage: the cast's logged energy less its logged
// energy cost (0 under Clearcasting, when all of it is extra).
//
// The power on SPELL_CAST_SUCCESS is the caster's before the cast's cost. Checked on the maintainer's logs
// (2026-12-06, about 2,500 Bites and 6,700 paid Shreds): Bite's logged energy never goes below its cost of 35 and
// Shred's never below 42 (its 60 less Shredding Attacks' 18, which the logged cost leaves out), where after the cost
// both would reach 0; and the logged combo points always equal the ones the finisher spent, not 0.
type Hit struct {
	Ability  string
	Target   string
	Base     int
	Crit     bool
	Glancing bool
	CP       int
	Extra    int
}

// Item: one equipped slot of COMBATANT_INFO, in the game's inventory order (head first, tabard last).
type Item struct{ ID, Enchant, Temp int }

// Aura: one aura seen on the player during a fight. COMBATANT_INFO lists only some auras (talent passives,
// elixirs; not group buffs such as Gift of the Wild or Blessing of Kings), so the player's auras are also followed
// through the whole file: up at the pull when applied before it and not removed, or removed in the fight without
// being applied in it (up since before the file began). An aura up since before the file and never removed is
// invisible here.
type Aura struct {
	ID      int
	Name    string // empty for COMBATANT_INFO auras the file never names
	Self    bool   // cast by the player
	AtPull  bool
	Applied bool          // applied during the fight (not counting refreshes)
	Removed bool          // removed during the fight
	Down    time.Duration // time in the fight it wasn't up, from the pull to the end

	downSince time.Time // when it went down, zero while up
}

// Fight: one ENCOUNTER_START..ENCOUNTER_END with the player's COMBATANT_INFO.
type Fight struct {
	Key        string // start timestamp and encounter ID, unique across files (the archive copies logs)
	File       string
	Boss       string
	Success    bool
	DurationMs int
	Traits     string // the talent list as logged, in sorted order, for telling builds apart
	Strength   int    // at the pull, in whatever form and buffs were up
	Agility    int
	Gear       []Item
	Auras      []Aura // by ID
	Hits       []Hit
	Levels     map[string]int // creature GUID -> level, from the advanced log fields
}

// Parse reads every encounter in r that has guid's COMBATANT_INFO.
func Parse(r io.Reader, file, guid string) ([]*Fight, error) {
	var out []*Fight
	var cur *Fight
	names := map[int]string{}
	active := map[int]Aura{}      // the player's auras now, through the whole file
	var auras map[int]*Aura       // the current fight's
	lastCP := map[string]int{}    // spell+target -> combo points of the player's last cast
	lastExtra := map[string]int{} // spell+target -> energy beyond the cost of the player's last cast
	var start time.Time
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		head, rest, ok := strings.Cut(line, "  ")
		if !ok {
			continue
		}
		event, _, _ := strings.Cut(rest, ",")
		if strings.HasPrefix(event, "SPELL_AURA_") && strings.Contains(rest, guid) {
			p := fields(rest)
			if len(p) > 10 && p[5] == guid {
				id, _ := strconv.Atoi(p[9])
				names[id] = p[10]
				trackAura(event, stamp(head), start, Aura{ID: id, Name: p[10], Self: p[1] == guid}, active, auras)
			}
			continue
		}
		switch {
		case event == "ENCOUNTER_START":
			p := fields(rest)
			cur = &Fight{Key: head + " " + p[1], File: file, Boss: p[2], Levels: map[string]int{}}
			start = stamp(head)
			auras = map[int]*Aura{}
			for id, a := range active {
				a.AtPull = true
				auras[id] = &a
			}
			lastCP, lastExtra = map[string]int{}, map[string]int{}
			continue
		case cur == nil:
			continue
		case event == "ENCOUNTER_END":
			p := fields(rest)
			cur.Success = p[5] == "1"
			cur.DurationMs, _ = strconv.Atoi(p[6])
			if cur.Gear != nil {
				end := stamp(head)
				for _, a := range auras {
					if a.Name == "" {
						a.Name = names[a.ID]
					}
					if !a.downSince.IsZero() {
						a.Down += end.Sub(a.downSince)
					}
					cur.Auras = append(cur.Auras, *a)
				}
				sort.Slice(cur.Auras, func(i, j int) bool { return cur.Auras[i].ID < cur.Auras[j].ID })
				out = append(out, cur)
			}
			cur, auras = nil, nil
			continue
		case event == "COMBATANT_INFO":
			if strings.HasPrefix(rest, "COMBATANT_INFO,"+guid+",") {
				var listed []Aura
				cur.Traits, cur.Gear, listed = combatantInfo(rest, guid)
				for _, a := range listed {
					if _, ok := auras[a.ID]; !ok {
						auras[a.ID] = &a
					}
				}
				p := strings.SplitN(rest, ",", 6)
				cur.Strength, _ = strconv.Atoi(p[3])
				cur.Agility, _ = strconv.Atoi(p[4])
			}
			continue
		}
		mine := strings.Contains(rest, guid)
		if !mine && !strings.Contains(rest, "Creature-") {
			continue
		}
		p := fields(rest)
		if len(p) < 12 {
			continue
		}
		info := 12
		if strings.HasPrefix(event, "SWING_") {
			info = 9
		}
		if strings.HasSuffix(event, "_DAMAGE") && len(p) > info+18 && strings.HasPrefix(p[info], "Creature-") {
			cur.Levels[p[info]], _ = strconv.Atoi(p[info+18])
		}
		if !mine || p[1] != guid {
			continue
		}
		switch event {
		case "SPELL_CAST_SUCCESS":
			if len(p) > info+13 {
				lastCP[p[9]+p[5]] = comboPoints(p[info+10], p[info+13])
				lastExtra[p[9]+p[5]] = extraEnergy(p[info+10], p[info+11], p[info+13])
			}
		case "SWING_DAMAGE":
			if strings.HasPrefix(p[info+10], "3") { // power type 3 = energy: Cat Form
				cur.Hits = append(cur.Hits, damage(White, p, 0))
			}
		case "SPELL_DAMAGE", "SPELL_PERIODIC_DAMAGE":
			if a, ok := abilities[event][p[9]]; ok {
				h := damage(a, p, lastCP[p[9]+p[5]])
				if strings.HasPrefix(a, Bite) {
					h.Extra = lastExtra[p[9]+p[5]]
				}
				cur.Hits = append(cur.Hits, h)
			}
		}
	}
	return out, sc.Err()
}

// trackAura follows one aura event at t on the player: in the file's state (active) and, inside a fight, in the
// fight's record (fight, nil outside one, which began at pull).
func trackAura(event string, t, pull time.Time, a Aura, active map[int]Aura, fight map[int]*Aura) {
	switch event {
	case "SPELL_AURA_APPLIED":
		active[a.ID] = a
		if fight == nil {
			return
		}
		f, ok := fight[a.ID]
		if !ok {
			f = &a
			f.downSince = pull
			fight[a.ID] = f
		}
		f.Applied = true
		if !f.downSince.IsZero() {
			f.Down += t.Sub(f.downSince)
			f.downSince = time.Time{}
		}
	case "SPELL_AURA_REFRESH", "SPELL_AURA_APPLIED_DOSE", "SPELL_AURA_REMOVED_DOSE":
		if _, ok := active[a.ID]; !ok {
			active[a.ID] = a // up since before the file began
		}
		if fight == nil {
			return
		}
		if _, ok := fight[a.ID]; !ok {
			a.AtPull = true
			fight[a.ID] = &a
		}
	case "SPELL_AURA_REMOVED":
		delete(active, a.ID)
		if fight == nil {
			return
		}
		f, ok := fight[a.ID]
		if !ok {
			a.AtPull = true
			f = &a
			fight[a.ID] = f
		}
		f.Removed = true
		f.downSince = t
	}
}

// stamp: a line's time ("12/4/2026 23:29:07.430-8"; the offset is dropped, all lines share it).
func stamp(head string) time.Time {
	if i := strings.LastIndex(head, "-"); i > 0 {
		head = head[:i]
	}
	t, _ := time.Parse("1/2/2006 15:04:05.000", head)
	return t
}

// damage: the hit from a *_DAMAGE line's suffix (amount, base, overkill, school, resisted, blocked, absorbed,
// critical, glancing, crushing), which some lines follow with an "ST" marker.
func damage(ability string, p []string, cp int) Hit {
	if p[len(p)-1] == "ST" {
		p = p[:len(p)-1]
	}
	n := len(p)
	base, _ := strconv.Atoi(p[n-9])
	return Hit{Ability: ability, Target: p[5], Base: base, Crit: p[n-3] == "1", Glancing: p[n-2] == "1", CP: cp}
}

// comboPoints: the combo points a cast spent, from its power types ("3|4") and costs ("35|5"); 0 without type 4.
func comboPoints(types, costs string) int {
	t, c := strings.Split(types, "|"), strings.Split(costs, "|")
	for i := range t {
		if t[i] == "4" && i < len(c) {
			n, _ := strconv.Atoi(c[i])
			return n
		}
	}
	return 0
}

// extraEnergy: the energy a cast had beyond its energy cost, from its power types ("3|4"), current power before the
// cost ("62|4") and costs ("35|4"); 0 without type 3.
func extraEnergy(types, current, costs string) int {
	t, cur, c := strings.Split(types, "|"), strings.Split(current, "|"), strings.Split(costs, "|")
	for i := range t {
		if t[i] == "3" && i < len(cur) && i < len(c) {
			e, _ := strconv.Atoi(cur[i])
			n, _ := strconv.Atoi(c[i])
			return e - n
		}
	}
	return 0
}

// combatantInfo: the talent list (as logged), the gear and the auras of a COMBATANT_INFO line. After the stats come
// [talents],(pvp talents),[items],[auras as caster,spell,stacks triples].
func combatantInfo(rest, guid string) (string, []Item, []Aura) {
	groups := topLevelGroups(rest)
	if len(groups) < 4 {
		return "", nil, nil
	}
	var gear []Item
	for _, it := range topLevelGroups(groups[2][1 : len(groups[2])-1]) {
		// (id,ilvl,(enchant,temp,?),(gems),(bonus))
		inner := it[1 : len(it)-1]
		parts := strings.SplitN(inner, ",", 3)
		id, _ := strconv.Atoi(parts[0])
		item := Item{ID: id}
		if len(parts) == 3 {
			if ench := topLevelGroups(parts[2]); len(ench) > 0 {
				e := strings.Split(strings.Trim(ench[0], "()"), ",")
				if len(e) >= 2 {
					item.Enchant, _ = strconv.Atoi(e[0])
					item.Temp, _ = strconv.Atoi(e[1])
				}
			}
		}
		gear = append(gear, item)
	}
	var auras []Aura
	a := strings.Split(strings.Trim(groups[3], "[]"), ",")
	for i := 0; i+2 < len(a); i += 3 {
		id, _ := strconv.Atoi(a[i+1])
		auras = append(auras, Aura{ID: id, Self: a[i] == guid, AtPull: true})
	}
	talents := topLevelGroups(groups[0][1 : len(groups[0])-1])
	sort.Strings(talents)
	return strings.Join(talents, ","), gear, auras
}

// topLevelGroups: the bracketed or parenthesised groups at nesting depth 0 of s, in order.
func topLevelGroups(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '[', '(':
			if depth == 0 {
				start = i
			}
			depth++
		case ']', ')':
			depth--
			if depth == 0 {
				out = append(out, s[start:i+1])
			}
		}
	}
	return out
}

func fields(s string) []string {
	r := csv.NewReader(strings.NewReader(s))
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	p, err := r.Read()
	if err != nil {
		return strings.Split(s, ",")
	}
	return p
}
