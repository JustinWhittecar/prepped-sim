// Package tanklog reads boss kills out of WoW Forever's advanced combat log (COMBAT_LOG_VERSION 22) for the tank
// boss model (spec §6, milestone 4): the boss's melee and spells on its tank, the tank's armor and the healing it
// took, and the other players' damage on the boss for the threat floor.
//
// The tank of a kill is whoever took most of the boss's melee attempts, whoever that is. A Kill keeps no names and
// no GUIDs: the players are told apart while a kill is read and dropped at its end, so nothing built from a Kill
// can name or single out a player.
package tanklog

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Outcomes of a boss swing.
const (
	Hit   = "hit"
	Crit  = "crit"
	Crush = "crushing"
	Miss  = "miss"
	Dodge = "dodge"
	Parry = "parry"
	Block = "block" // a full block (SWING_MISSED BLOCK); partial blocks are hits with Blocked > 0
	Other = "other" // absorbed whole, immune, evaded, resisted
)

// Tank classes, from the spells the tank cast.
const (
	Bear    = "bear"
	Warrior = "warrior"
	Paladin = "paladin"
	Unknown = "unknown"
)

// Swing: one boss melee attempt on the tank. Base is the log's amount before armor, block and the outcome's
// multiplier; Taken is what the tank lost to it before shields (amount plus absorbed).
type Swing struct {
	Outcome  string
	Base     int
	Taken    int
	Blocked  int
	Absorbed int
	School   int // 1 physical, 4 fire, ...
	BossAP   int // the boss's attack power at the swing (0 on a miss: not logged)
}

// Spell: one boss spell (or periodic tick) on the tank, landed (Hit) or not.
type Spell struct {
	ID       int
	Name     string // the game's spell name
	School   int
	Periodic bool
	Hit      bool
	Base     int
	Taken    int
	Absorbed int
}

// Damage: one other player's damage on the boss's units over the kill, per second; Melee when white swings are at
// least a fifth of it.
type Damage struct {
	PerSecond float64
	Melee     bool
}

// Kill: one boss kill, as the tank saw it.
type Kill struct {
	Key       string // the ENCOUNTER_START time and encounter ID: one pull, across copies of the same log
	Encounter int
	Boss      string
	Start     time.Time
	Seconds   float64
	BossLevel int

	TankClass string
	TankShare float64   // the tank's share of the boss's melee attempts
	Swings    []Swing   // the boss's melee attempts on the tank, in order
	SwingGaps []float64 // seconds between the tank's consecutive ones
	Spells    []Spell   // the boss's spells on the tank, in order
	TankArmor []int     // the tank's armor wherever the log gives it (its own events and hits on it)
	Healed    float64   // healing the tank took, overhealing left out, plus damage shields absorbed on it

	DPS []Damage // every other player's, highest first

	// TankGear: the tank's COMBATANT_INFO gear at the pull, in inventory order (head first), for simming a logged
	// set (cmd/tankcheck). Item IDs only; never written to the calibration.
	TankGear []Item
	// TankCasts: the tank's successful casts over the kill, by the game's spell name (Shield Block, Holy Shield...),
	// for comparing a logged tank's defensive play with the sim's (cmd/tankcheck -v). Never written to the calibration.
	TankCasts map[string]int
}

// Item: one equipped slot of COMBATANT_INFO: the item and its permanent enchant.
type Item struct{ ID, Enchant int }

// Units: extra boss units per encounter ID, beyond the creature named like the encounter (Rend rides Gyth).
var Units = map[int][]string{3063: {"Gyth"}}

// class: spells only one tank class casts, by name.
var class = map[string]string{
	"Maul": Bear, "Swipe": Bear, "Demoralizing Roar": Bear, "Growl": Bear, "Savage Bite": Bear, "Enrage": Bear,
	"Frenzied Regeneration": Bear, "Challenging Roar": Bear, "Bash": Bear, "Dire Bear Form": Bear, "Lacerate": Bear,
	"Sunder Armor": Warrior, "Revenge": Warrior, "Shield Slam": Warrior, "Shield Block": Warrior, "Heroic Strike": Warrior,
	"Taunt": Warrior, "Thunder Clap": Warrior, "Shield Bash": Warrior, "Concussion Blow": Warrior, "Shield Wall": Warrior,
	"Bloodrage": Warrior, "Defensive Stance": Warrior, "Mocking Blow": Warrior, "Cleave": Warrior,
	"Holy Shield": Paladin, "Consecration": Paladin, "Judgement": Paladin, "Seal of Righteousness": Paladin,
	"Righteous Fury": Paladin, "Hand of Reckoning": Paladin, "Righteous Defense": Paladin, "Holy Strike": Paladin,
}

// player: one player's tallies inside a kill.
type player struct {
	swings   []Swing
	at       []time.Time
	spells   []Spell
	armor    []int
	healed   float64
	damage   float64
	white    float64
	casts    map[string]int
	attempts int
	gear     []Item
}

type state struct {
	key, boss string
	enc       int
	start     time.Time
	names     map[string]bool // boss unit names
	units     map[string]bool // boss unit GUIDs seen
	level     int
	attempts  int // the boss's melee attempts on players
	players   map[string]*player
}

func (s *state) p(guid string) *player {
	p, ok := s.players[guid]
	if !ok {
		p = &player{casts: map[string]int{}}
		s.players[guid] = p
	}
	return p
}

// Parse reads every boss kill in r; with encounters non-nil, only those encounter IDs.
func Parse(r io.Reader, encounters map[int]bool) ([]*Kill, error) {
	var out []*Kill
	var cur *state
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		head, rest, ok := strings.Cut(line, "  ")
		if !ok {
			continue
		}
		event, _, _ := strings.Cut(rest, ",")
		switch {
		case event == "ENCOUNTER_START":
			p := fields(rest)
			if len(p) < 3 {
				continue
			}
			id, _ := strconv.Atoi(p[1])
			if encounters != nil && !encounters[id] {
				cur = nil
				continue
			}
			cur = &state{key: head + " " + p[1], boss: p[2], enc: id, start: stamp(head),
				names: map[string]bool{p[2]: true}, units: map[string]bool{}, players: map[string]*player{}}
			for _, n := range Units[id] {
				cur.names[n] = true
			}
			continue
		case cur == nil:
			continue
		case event == "COMBATANT_INFO":
			if guid, _, ok := strings.Cut(strings.TrimPrefix(rest, "COMBATANT_INFO,"), ","); ok {
				cur.p(guid).gear = gearOf(rest)
			}
			continue
		case event == "ENCOUNTER_END":
			p := fields(rest)
			if len(p) > 6 && p[5] == "1" {
				ms, _ := strconv.Atoi(p[6])
				if k := cur.finish(float64(ms) / 1000); k != nil {
					out = append(out, k)
				}
			}
			cur = nil
			continue
		}
		cur.line(event, stamp(head), rest)
	}
	return out, sc.Err()
}

// line: one event inside a kill.
func (s *state) line(event string, at time.Time, rest string) {
	switch event {
	case "SWING_DAMAGE", "SWING_MISSED", "SWING_DAMAGE_LANDED", "RANGE_DAMAGE", "SPELL_DAMAGE", "SPELL_PERIODIC_DAMAGE",
		"SPELL_MISSED", "SPELL_PERIODIC_MISSED", "DAMAGE_SHIELD", "SPELL_HEAL", "SPELL_PERIODIC_HEAL", "SPELL_CAST_SUCCESS":
	default:
		return
	}
	p := fields(rest)
	if len(p) < 9 {
		return
	}
	src, dst := p[1], p[5]
	fromBoss := strings.HasPrefix(src, "Creature-") && s.names[p[2]]
	toBoss := strings.HasPrefix(dst, "Creature-") && s.names[p[6]]
	if fromBoss {
		s.units[src] = true
	}
	if toBoss {
		s.units[dst] = true
	}
	toPlayer := strings.HasPrefix(dst, "Player-")
	fromPlayer := strings.HasPrefix(src, "Player-")
	if last := p[len(p)-1]; last == "ST" || last == "AOE" {
		p = p[:len(p)-1]
	}
	n := len(p)
	// The advanced fields: after the 8 base fields (and a spell's 3) come the info unit's GUID, its owner, health,
	// max health, attack power, spell power, armor, ...: the source for SWING_DAMAGE and casts, the destination for
	// SWING_DAMAGE_LANDED, spell damage and heals.
	info := 9
	if strings.HasPrefix(event, "SPELL_") || event == "RANGE_DAMAGE" || event == "DAMAGE_SHIELD" {
		info = 12
	}
	advanced := func() (guid string, ap, armor, level int, ok bool) {
		if len(p) <= info+18 {
			return "", 0, 0, 0, false
		}
		ap, _ = strconv.Atoi(p[info+4])
		armor, _ = strconv.Atoi(p[info+6])
		level, _ = strconv.Atoi(p[info+18])
		return p[info], ap, armor, level, true
	}
	if g, _, armor, _, ok := advanced(); ok && strings.HasPrefix(g, "Player-") && event != "SPELL_HEAL" && event != "SPELL_PERIODIC_HEAL" {
		s.p(g).armor = append(s.p(g).armor, armor)
	}
	switch event {
	case "SPELL_CAST_SUCCESS":
		if fromPlayer && len(p) > 10 {
			s.p(src).casts[p[10]]++
		}
	case "SWING_DAMAGE":
		if fromBoss && toPlayer {
			_, ap, _, level, _ := advanced()
			s.level = max(s.level, level)
			sw := Swing{Outcome: Hit, Base: atoi(p[n-9]), Taken: atoi(p[n-10]) + atoi(p[n-4]), Blocked: atoi(p[n-5]), Absorbed: atoi(p[n-4]), School: atoi(p[n-7]), BossAP: ap}
			switch {
			case p[n-3] == "1":
				sw.Outcome = Crit
			case p[n-1] == "1":
				sw.Outcome = Crush
			}
			s.swing(dst, at, sw)
		}
		if fromPlayer && toBoss {
			d := float64(atoi(p[n-10]) - max(0, atoi(p[n-8])) + atoi(p[n-4]))
			s.p(src).damage += d
			s.p(src).white += d
		}
	case "SWING_MISSED":
		if fromBoss && toPlayer && len(p) > 9 {
			s.swing(dst, at, Swing{Outcome: missOutcome(p[9])})
		}
	case "RANGE_DAMAGE", "SPELL_DAMAGE", "SPELL_PERIODIC_DAMAGE", "DAMAGE_SHIELD":
		if fromBoss && toPlayer {
			s.p(dst).spells = append(s.p(dst).spells, Spell{ID: atoi(p[9]), Name: p[10], School: atoi(p[n-7]),
				Periodic: event == "SPELL_PERIODIC_DAMAGE", Hit: true, Base: atoi(p[n-9]), Taken: atoi(p[n-10]) + atoi(p[n-4]), Absorbed: atoi(p[n-4])})
		}
		if fromPlayer && toBoss {
			s.p(src).damage += float64(atoi(p[n-10]) - max(0, atoi(p[n-8])) + atoi(p[n-4]))
		}
	case "SPELL_MISSED", "SPELL_PERIODIC_MISSED":
		if fromBoss && toPlayer && len(p) > 11 {
			s.p(dst).spells = append(s.p(dst).spells, Spell{ID: atoi(p[9]), Name: p[10], School: hex(p[11]),
				Periodic: event == "SPELL_PERIODIC_MISSED"})
		}
	case "SPELL_HEAL", "SPELL_PERIODIC_HEAL":
		// ..., amount, base amount, overhealing, absorbed, critical
		if toPlayer && n > 5 {
			s.p(dst).healed += float64(atoi(p[n-5]) - atoi(p[n-3]))
		}
	}
}

func (s *state) swing(dst string, at time.Time, sw Swing) {
	pl := s.p(dst)
	pl.swings = append(pl.swings, sw)
	pl.at = append(pl.at, at)
	pl.attempts++
	s.attempts++
}

// finish: the kill as its tank saw it, or nil when the boss never swung at a player.
func (s *state) finish(seconds float64) *Kill {
	var tank *player
	for _, guid := range sortedKeys(s.players) {
		if p := s.players[guid]; p.attempts > 0 && (tank == nil || p.attempts > tank.attempts) {
			tank = p
		}
	}
	if tank == nil || seconds <= 0 {
		return nil
	}
	k := &Kill{Key: s.key, Encounter: s.enc, Boss: s.boss, Start: s.start, Seconds: seconds, BossLevel: s.level,
		TankShare: float64(tank.attempts) / float64(s.attempts), Swings: tank.swings, Spells: tank.spells,
		TankArmor: tank.armor, TankClass: classOf(tank.casts), TankGear: tank.gear, TankCasts: tank.casts}
	for i := 1; i < len(tank.at); i++ {
		k.SwingGaps = append(k.SwingGaps, tank.at[i].Sub(tank.at[i-1]).Seconds())
	}
	// Damage absorbed on the tank was healing too (shields).
	k.Healed = tank.healed
	for _, sw := range tank.swings {
		k.Healed += float64(sw.Absorbed)
	}
	for _, sp := range tank.spells {
		k.Healed += float64(sp.Absorbed)
	}
	for _, guid := range sortedKeys(s.players) {
		p := s.players[guid]
		if p == tank || p.damage <= 0 {
			continue
		}
		k.DPS = append(k.DPS, Damage{PerSecond: p.damage / seconds, Melee: p.white >= 0.2*p.damage})
	}
	sort.SliceStable(k.DPS, func(i, j int) bool { return k.DPS[i].PerSecond > k.DPS[j].PerSecond })
	return k
}

// classOf: the tank class whose spells the tank cast most.
func classOf(casts map[string]int) string {
	n := map[string]int{}
	for name, c := range casts {
		if cl, ok := class[name]; ok {
			n[cl] += c
		}
	}
	best, most := Unknown, 0
	for _, cl := range []string{Bear, Paladin, Warrior} {
		if n[cl] > most {
			best, most = cl, n[cl]
		}
	}
	return best
}

func missOutcome(t string) string {
	switch t {
	case "MISS":
		return Miss
	case "DODGE":
		return Dodge
	case "PARRY":
		return Parry
	case "BLOCK":
		return Block
	}
	return Other
}

// gearOf: a COMBATANT_INFO line's items. After the stats come [talents],(pvp talents),[items],[auras]; each item is
// (id,ilvl,(enchant,temp,?),(gems),(bonus)).
func gearOf(rest string) []Item {
	groups := topLevelGroups(rest)
	if len(groups) < 3 {
		return nil
	}
	var gear []Item
	for _, it := range topLevelGroups(groups[2][1 : len(groups[2])-1]) {
		parts := strings.SplitN(it[1:len(it)-1], ",", 3)
		item := Item{ID: atoi(parts[0])}
		if len(parts) == 3 {
			if ench := topLevelGroups(parts[2]); len(ench) > 0 {
				item.Enchant = atoi(strings.Split(strings.Trim(ench[0], "()"), ",")[0])
			}
		}
		gear = append(gear, item)
	}
	return gear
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

// Describe: the kills as text, for tests and debugging; holds whatever a Kill holds.
func Describe(kills []*Kill) string {
	var b strings.Builder
	for _, k := range kills {
		fmt.Fprintf(&b, "%+v\n", *k)
	}
	return b.String()
}

// stamp: a line's time ("12/4/2026 23:29:07.430-8"; the offset is dropped, all lines share it).
func stamp(head string) time.Time {
	if i := strings.LastIndex(head, "-"); i > 0 {
		head = head[:i]
	}
	t, _ := time.Parse("1/2/2006 15:04:05.000", head)
	return t
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func hex(s string) int {
	n, _ := strconv.ParseInt(strings.TrimPrefix(s, "0x"), 16, 64)
	return int(n)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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
