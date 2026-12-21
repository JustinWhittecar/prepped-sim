package calibration

// Healing demand (spec §6, milestone 5): what healers had to heal in the maintainer's boss kills, measured from WoW
// Forever's advanced combat log (COMBAT_LOG_VERSION 22) for two profiles:
//   - tank: damage taken by the fight's tank, the member the enemies' melee hit hardest;
//   - group: damage taken by every other member (the raid/group healer's load).
//
// Only aggregates leave this file (AggregateHealing): no name, GUID or log line, and no per-player rows (owner
// rule, 2026-12-07). The parser keeps GUIDs in memory to tell members apart and drops them with the fight.
//
// Shared with the tank calibration (milestone 4): the line splitter (healFields), the timestamp (healStamp) and the
// advanced block's offsets (healAdvanced) are the same for any v22 reader; see the PR for where the two could merge.

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Profiles: the two healing-demand profiles (owner, 2026-12-07).
const (
	ProfileTank  = 0
	ProfileGroup = 1
)

// ProfileNames: the profiles' keys in the aggregate file.
var ProfileNames = [2]string{"tank", "group"}

// UBRS: Upper Blackrock Spire's bosses by encounter ID, as the logs name them.
var UBRS = map[int]string{
	3062: "Pyroguard Emberseer",
	3063: "Warchief Rend Blackhand",
	3068: "The Beast",
	3069: "General Drakkisath",
	3070: "Lord Valthalak",
}

// HealHit: damage one member took at T seconds from the pull: the logged amount less overkill, plus what a shield
// absorbed (a shield's absorb is healing-equivalent work: someone cast it).
type HealHit struct {
	T      float64
	Amount float64
}

// HealProfileFight: one profile's side of a fight.
type HealProfileFight struct {
	Members     int
	Hits        []HealHit
	MaxHealth   []float64 // each member's largest logged maximum health
	Effective   float64   // healing the profile's members received from players, overhealing excluded, shield absorbs included
	Overheal    float64
	FromHealers float64 // of Effective, from the fight's healers
}

// Taken: the profile's whole intake.
func (p HealProfileFight) Taken() float64 {
	s := 0.0
	for _, h := range p.Hits {
		s += h.Amount
	}
	return s
}

// HealerFight: one healer's fight, without who it was. Mana is a fraction of the healer's maximum, read from the
// advanced block of any event that describes the healer; ManaSpent sums the logged cost of the healer's casts.
type HealerFight struct {
	ManaStart, ManaEnd, ManaMin float64
	ManaMax                     float64
	ManaSpent                   float64
	Effective                   [2]float64 // to each profile, overhealing excluded, shield absorbs included
	Overheal                    [2]float64
	manaSeen                    bool
}

// HealFight: one boss encounter.
type HealFight struct {
	Key         string // start timestamp and encounter ID: the same fight in an archived copy has the same key
	EncounterID int
	Boss        string
	Success     bool
	Seconds     float64
	Members     int
	Profiles    [2]HealProfileFight
	Healers     []HealerFight
	Duplicates  int // double-logged events dropped (raid.go)
}

// HealerShare: a member is a healer when its effective healing on other members is at least this share of every
// member's effective healing on others (a paladin's self-heal or a druid's bear Frenzied Regeneration is not
// healing others).
const HealerShare = 0.2

// healMember: what the parser keeps about one member while the fight is open.
type healMember struct {
	melee, maxHP float64
	hits         []HealHit
	effective    float64 // received, from anyone
	overheal     float64
	healer       HealerFight
}

type healOpen struct {
	f       *HealFight
	start   time.Time
	members map[string]*healMember
	order   []string
	healing map[string]*healGiven // by source member: effective and overheal by destination member
}

type healGiven struct {
	eff, over map[string]float64
}

// ParseHealing reads every encounter in want from one log. file names the log in errors only.
func ParseHealing(r io.Reader, file string, want map[int]string) ([]*HealFight, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var out []*HealFight
	var cur *healOpen
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		head, rest, ok := strings.Cut(text, "  ")
		if !ok {
			continue
		}
		event, _, _ := strings.Cut(rest, ",")
		switch event {
		case "ENCOUNTER_START":
			p := healFields(rest)
			if len(p) < 3 {
				continue
			}
			id, _ := strconv.Atoi(p[1])
			if _, ok := want[id]; !ok {
				cur = nil
				continue
			}
			cur = &healOpen{
				f:       &HealFight{Key: head + "/" + p[1], EncounterID: id, Boss: want[id]},
				start:   healStamp(head),
				members: map[string]*healMember{},
				healing: map[string]*healGiven{},
			}
			continue
		case "ENCOUNTER_END":
			if cur == nil {
				continue
			}
			p := healFields(rest)
			if len(p) < 7 {
				return nil, fmt.Errorf("%s:%d: short ENCOUNTER_END", file, line)
			}
			cur.f.Success = p[5] == "1"
			ms, _ := strconv.ParseFloat(p[6], 64)
			cur.f.Seconds = ms / 1000
			out = append(out, cur.close())
			cur = nil
			continue
		}
		if cur == nil {
			continue
		}
		if event == "COMBATANT_INFO" {
			p := healFields(rest)
			if len(p) > 1 && cur.members[p[1]] == nil {
				cur.members[p[1]] = &healMember{}
				cur.order = append(cur.order, p[1])
			}
			continue
		}
		cur.event(event, healFields(rest), healStamp(head).Sub(cur.start).Seconds())
	}
	return out, sc.Err()
}

// The advanced block (19 fields) starts after the prefix: 9 fields for SWING_ and ENVIRONMENTAL_, 12 for SPELL_ and
// RANGE_ (spell ID, name, school).
const (
	advGUID    = 0
	advMaxHP   = 3
	advPower   = 10
	advCurrent = 11
	advMax     = 12
	advCost    = 13
	advLen     = 19
)

func (o *healOpen) event(event string, p []string, t float64) {
	if len(p) < 9 {
		return
	}
	src, dst := p[1], p[5]
	start := 12
	if strings.HasPrefix(event, "SWING_") || strings.HasPrefix(event, "ENVIRONMENTAL_") {
		start = 9
	}
	advanced := strings.HasSuffix(event, "_DAMAGE") || strings.HasSuffix(event, "_HEAL") ||
		strings.HasSuffix(event, "_ENERGIZE") || event == "SPELL_CAST_SUCCESS"
	if advanced && event != "SWING_DAMAGE_LANDED" && len(p) >= start+advLen {
		o.advanced(p[start:start+advLen], event == "SPELL_CAST_SUCCESS" && p[start] == src)
	}
	switch event {
	case "SWING_DAMAGE", "RANGE_DAMAGE", "SPELL_DAMAGE", "SPELL_PERIODIC_DAMAGE", "DAMAGE_SHIELD", "DAMAGE_SPLIT":
		m := o.members[dst]
		if m == nil || !healEnemy(src) {
			return
		}
		s := p[start+advLen:]
		if len(s) < 7 {
			return
		}
		amount := healNum(s[0]) - max(0, healNum(s[2])) + healNum(s[6])
		m.hits = append(m.hits, HealHit{T: t, Amount: amount})
		if event == "SWING_DAMAGE" {
			m.melee += amount
		}
	case "ENVIRONMENTAL_DAMAGE":
		m := o.members[dst]
		if m == nil {
			return
		}
		s := p[start+advLen:]
		if len(s) < 8 {
			return
		}
		amount := healNum(s[1]) - max(0, healNum(s[3])) + healNum(s[7])
		m.hits = append(m.hits, HealHit{T: t, Amount: amount})
	case "SWING_MISSED", "RANGE_MISSED", "SPELL_MISSED", "SPELL_PERIODIC_MISSED":
		// A full absorb: the miss type, then (spells' prefix aside) off hand, amount missed.
		m := o.members[dst]
		if m == nil || !healEnemy(src) {
			return
		}
		i := 9
		if !strings.HasPrefix(event, "SWING_") {
			i = 12
		}
		if len(p) > i+2 && p[i] == "ABSORB" {
			m.hits = append(m.hits, HealHit{T: t, Amount: healNum(p[i+2])})
		}
	case "SPELL_HEAL", "SPELL_PERIODIC_HEAL":
		s := p[start+advLen:]
		if len(s) < 3 || o.members[dst] == nil {
			return
		}
		amount, over := healNum(s[0]), healNum(s[2])
		o.heal(src, dst, amount-over, over)
	case "SPELL_ABSORBED":
		// Attacker, victim, (the attack's spell), absorber GUID, name, flags, raid flags, absorb spell, name,
		// school, amount, base amount, critical.
		if len(p) < 10 || o.members[dst] == nil {
			return
		}
		n := len(p)
		o.heal(p[n-10], dst, healNum(p[n-3]), 0)
	}
}

// heal: effective healing and overheal from src (a member or not) to member dst.
func (o *healOpen) heal(src, dst string, eff, over float64) {
	m := o.members[dst]
	m.effective += eff
	m.overheal += over
	if o.members[src] == nil {
		return
	}
	g := o.healing[src]
	if g == nil {
		g = &healGiven{eff: map[string]float64{}, over: map[string]float64{}}
		o.healing[src] = g
	}
	g.eff[dst] += eff
	g.over[dst] += over
}

// advanced: an event's description of one unit; only members' mana is kept. cast: the event is the unit's own
// cast, whose cost is mana spent.
func (o *healOpen) advanced(a []string, cast bool) {
	m := o.members[a[advGUID]]
	if m == nil {
		return
	}
	m.maxHP = max(m.maxHP, healNum(a[advMaxHP]))
	types := strings.Split(a[advPower], "|")
	curs := strings.Split(a[advCurrent], "|")
	maxs := strings.Split(a[advMax], "|")
	costs := strings.Split(a[advCost], "|")
	for i, ty := range types {
		if ty != "0" || i >= len(curs) || i >= len(maxs) {
			continue
		}
		mx := healNum(maxs[i])
		if mx <= 0 {
			return
		}
		frac := healNum(curs[i]) / mx
		h := &m.healer
		if !h.manaSeen {
			h.ManaStart, h.ManaMin, h.manaSeen = frac, frac, true
		}
		h.ManaEnd = frac
		h.ManaMin = min(h.ManaMin, frac)
		h.ManaMax = max(h.ManaMax, mx)
		if cast && i < len(costs) {
			h.ManaSpent += healNum(costs[i])
		}
		return
	}
}

// close: the fight's profiles and healers from its members.
func (o *healOpen) close() *HealFight {
	f := o.f
	f.Members = len(o.order)
	tank := ""
	for _, g := range o.order {
		if tank == "" || o.members[g].melee > o.members[tank].melee {
			tank = g
		}
	}
	profile := func(g string) int {
		if g == tank {
			return ProfileTank
		}
		return ProfileGroup
	}
	// Healers: a large enough share of the healing members gave other members.
	others := 0.0
	given := map[string]float64{}
	for src, g := range o.healing {
		for dst, e := range g.eff {
			if dst != src {
				given[src] += e
				others += e
			}
		}
	}
	healers := map[string]bool{}
	for _, g := range o.order {
		if others > 0 && given[g] >= HealerShare*others {
			healers[g] = true
		}
	}
	for _, g := range o.order {
		m := o.members[g]
		p := &f.Profiles[profile(g)]
		p.Members++
		p.Hits = append(p.Hits, m.hits...)
		p.MaxHealth = append(p.MaxHealth, m.maxHP)
		p.Effective += m.effective
		p.Overheal += m.overheal
		for src := range healers {
			if gv := o.healing[src]; gv != nil {
				p.FromHealers += gv.eff[g]
			}
		}
	}
	for _, g := range o.order {
		if !healers[g] {
			continue
		}
		h := o.members[g].healer
		for dst, e := range o.healing[g].eff {
			h.Effective[profile(dst)] += e
			h.Overheal[profile(dst)] += o.healing[g].over[dst]
		}
		f.Healers = append(f.Healers, h)
	}
	for i := range f.Profiles {
		sort.Slice(f.Profiles[i].Hits, func(a, b int) bool { return f.Profiles[i].Hits[a].T < f.Profiles[i].Hits[b].T })
	}
	return f
}

// Kills: the successful fights, each once (an archived log repeats a fight under the same key), in key order.
func Kills(fights []*HealFight) []*HealFight {
	seen := map[string]bool{}
	var out []*HealFight
	for _, f := range fights {
		if f.Success && !seen[f.Key] {
			seen[f.Key] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Key < out[b].Key })
	return out
}

// healEnemy: damage from a creature (not a player, pet or the world).
func healEnemy(guid string) bool {
	return strings.HasPrefix(guid, "Creature-") || strings.HasPrefix(guid, "Vehicle-")
}

func healNum(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) {
		return 0
	}
	return v
}

// healStamp: "12/6/2026 13:30:07.760-8" (the time zone suffix dropped: only differences are used).
func healStamp(s string) time.Time {
	if i := strings.LastIndexAny(s, "-+"); i > strings.LastIndex(s, ".") {
		s = s[:i]
	}
	t, _ := time.Parse("1/2/2006 15:04:05.000", s)
	return t
}

// healFields: one event's comma-separated fields; quoted names keep their commas, brackets and parentheses keep
// theirs (COMBATANT_INFO's gear and auras), quotes dropped.
func healFields(s string) []string {
	var out []string
	depth, quoted, from := 0, false, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '(':
			depth++
		case c == ']' || c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.Trim(s[from:i], `"`))
			from = i + 1
		}
	}
	return append(out, strings.Trim(s[from:], `"`))
}
