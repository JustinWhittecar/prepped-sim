package calibration

// Raid healing demand (spec §6 "Healers", issue #43): the same measurement as healing.go's, from public Forever Warcraft
// Logs kills (cmd/wclheal) instead of the maintainer's own dungeon logs. Two things differ in a raid:
//   - a kill has one to four tanks, so the tank profile is every tank's intake together;
//   - a kill has several healers, so one healer covers a share of the raid's intake, not all of it. OneHealer is that
//     load: what one healer actually healed, for the healers whose healing went mostly to the tanks and for the others.
//
// Player IDs are the report's own numbers; they stay in memory and leave with the fight.

import (
	"fmt"
	"sort"
)

// Raid: the raid bosses by Warcraft Logs encounter ID: Hyjal Summit (20 players), Barrow Deeps (10) and Onyxia (40).
var Raid = map[int]string{
	3337: "Bandalar, Summit Guardian", 3338: "Old Gloomlurker", 3339: "Time-Lost Battalion", 3340: "Sylvestris Dusksong",
	3341: "Anara Chillwind", 3342: "Elder Minderel", 3343: "Tracker Stillwind", 3344: "Ancient of Decay",
	3345: "Gharalis the Abyssal", 3346: "Kathris the Haunted", 3347: "Council of Thorns", 3348: "Nythus the Dreambound",
	3349: "The Wild King",
	3483: "Well of Sorrow", 3484: "Amethrax", 3485: "Ravus and Darlissa", 3486: "Elder Tangleclaw",
	3487: "Del'lynar Songwood", 3488: "Umbrinoth", 3489: "Khalith the Dreadspinner", 3490: "Sonya Darkhallow", 3491: "Chillhowl",
	251084: "Onyxia",
}

// TankHealerShare: a healer is a tank healer in a kill when at least this share of its effective healing went to the
// tanks, a group healer otherwise. The logged shares have no gap to cut at (most healers do both), so it is the majority.
const TankHealerShare = 0.5

// dupGap: a log can hold a raid heal twice, 1-10 ms apart. An event equal to one at most this many ms before it is a copy.
const dupGap = 10

// RaidEvent: one event of the API's Healing, DamageTaken or Casts streams.
type RaidEvent struct {
	Time      float64 `json:"timestamp"`
	Type      string  `json:"type"`
	Source    int     `json:"sourceID"`
	SourceN   int     `json:"sourceInstance"`
	Target    int     `json:"targetID"`
	Ability   int     `json:"abilityGameID"`
	Extra     int     `json:"extraAbilityGameID"`
	Hit       int     `json:"hitType"`
	Amount    float64 `json:"amount"` // without overhealing or overkill
	Absorbed  float64 `json:"absorbed"`
	Overheal  float64 `json:"overheal"`
	Resources []struct {
		Amount, Max, Cost float64
		Type              int
	} `json:"classResources"`
}

// RaidEvents: one stream; Next is set while there are pages left.
type RaidEvents struct {
	Data []RaidEvent `json:"data"`
	Next *float64    `json:"nextPageTimestamp"`
}

type raidPlayer struct{ ID int }

// RaidReport: one kill as cmd/wclheal asks for it.
type RaidReport struct {
	Fights []struct {
		ID        int     `json:"id"`
		Encounter int     `json:"encounterID"`
		Start     float64 `json:"startTime"`
		End       float64 `json:"endTime"`
	} `json:"fights"`
	Details struct {
		Data struct {
			Players struct {
				Tanks, Healers, DPS []raidPlayer
			} `json:"playerDetails"`
		} `json:"data"`
	} `json:"playerDetails"`
	Healing RaidEvents `json:"h"`
	Damage  RaidEvents `json:"d"`
	Casts   RaidEvents `json:"c"` // the healers' casts, with their mana
}

// dedupe: es's events that heal, absorb or hurt, without the copies double logging left, and how many there were. A copy
// pairs off with one event.
func dedupe(es []RaidEvent) ([]RaidEvent, int) {
	type key struct {
		typ                                        string
		source, sourceN, target, ability, ext, hit int
		amount, absorbed, overheal                 float64
	}
	last := map[key]float64{}
	var out []RaidEvent
	n := 0
	for _, e := range es {
		if e.Amount+e.Absorbed+e.Overheal <= 0 {
			continue // an aura or a full miss: nothing to count twice
		}
		k := key{e.Type, e.Source, e.SourceN, e.Target, e.Ability, e.Extra, e.Hit, e.Amount, e.Absorbed, e.Overheal}
		if t, ok := last[k]; ok && e.Time-t <= dupGap {
			n++
			delete(last, k)
			continue
		}
		last[k] = e.Time
		out = append(out, e)
	}
	return out, n
}

// Fight: the report's kill as a HealFight; reportStart is the report's start (ms since the epoch). It refuses a kill with
// events missing, so a cut-off answer can't pass for a quiet fight.
func (r RaidReport) Fight(reportStart float64) (*HealFight, error) {
	if len(r.Fights) != 1 {
		return nil, fmt.Errorf("%d fights, want 1", len(r.Fights))
	}
	rf := r.Fights[0]
	f := &HealFight{Key: fmt.Sprintf("%.0f/%d", reportStart+rf.Start, rf.Encounter), EncounterID: rf.Encounter,
		Boss: Raid[rf.Encounter], Success: true, Seconds: (rf.End - rf.Start) / 1000}
	if f.Boss == "" || f.Seconds <= 0 {
		return nil, fmt.Errorf("encounter %d, %v s: not a raid boss kill", rf.Encounter, f.Seconds)
	}
	if r.Healing.Next != nil || r.Damage.Next != nil || r.Casts.Next != nil {
		return nil, fmt.Errorf("%s: event pages left unread", f.Boss)
	}
	p := r.Details.Data.Players
	profile := map[int]int{}
	for _, g := range [][]raidPlayer{p.Healers, p.DPS} {
		for _, m := range g {
			profile[m.ID] = ProfileGroup
		}
	}
	for _, m := range p.Tanks {
		profile[m.ID] = ProfileTank
	}
	healers := map[int]*HealerFight{}
	var ids []int
	for _, m := range p.Healers {
		if profile[m.ID] == ProfileGroup && healers[m.ID] == nil {
			healers[m.ID] = &HealerFight{}
			ids = append(ids, m.ID)
		}
	}
	if len(p.Tanks) == 0 || len(healers) == 0 {
		return nil, fmt.Errorf("%s: %d tanks, %d healers", f.Boss, len(p.Tanks), len(healers))
	}
	f.Members = len(profile)
	for _, pr := range profile {
		f.Profiles[pr].Members++
	}
	damage, dupD := dedupe(r.Damage.Data)
	for _, e := range damage {
		pr, ok := profile[e.Target]
		if e.Type != "damage" || !ok || e.Amount+e.Absorbed <= 0 {
			continue
		}
		f.Profiles[pr].Hits = append(f.Profiles[pr].Hits, HealHit{T: (e.Time - rf.Start) / 1000, Amount: e.Amount + e.Absorbed})
	}
	healing, dupH := dedupe(r.Healing.Data)
	f.Duplicates = dupD + dupH
	given := 0.0
	for _, e := range healing {
		pr, ok := profile[e.Target]
		if _, member := profile[e.Source]; !ok || !member || (e.Type != "heal" && e.Type != "absorbed") {
			continue
		}
		f.Profiles[pr].Effective += e.Amount
		f.Profiles[pr].Overheal += e.Overheal
		if h := healers[e.Source]; h != nil {
			f.Profiles[pr].FromHealers += e.Amount
			h.Effective[pr] += e.Amount
			h.Overheal[pr] += e.Overheal
			given += e.Amount
		}
	}
	if f.Profiles[ProfileTank].Taken()+f.Profiles[ProfileGroup].Taken() <= 0 || given <= 0 {
		return nil, fmt.Errorf("%s: no damage taken or no healing", f.Boss)
	}
	for _, e := range r.Casts.Data {
		h := healers[e.Source]
		if h == nil || e.Type != "cast" {
			continue
		}
		for _, m := range e.Resources {
			if m.Type != 0 || m.Max <= 0 {
				continue
			}
			frac := m.Amount / m.Max
			if !h.manaSeen {
				h.ManaStart, h.ManaMin, h.manaSeen = frac, frac, true
			}
			h.ManaEnd, h.ManaMin, h.ManaMax = frac, min(h.ManaMin, frac), max(h.ManaMax, m.Max)
			h.ManaSpent += m.Cost
		}
	}
	for _, id := range ids {
		f.Healers = append(f.Healers, *healers[id])
	}
	for i := range f.Profiles {
		h := f.Profiles[i].Hits
		sort.SliceStable(h, func(a, b int) bool { return h[a].T < h[b].T })
	}
	return f, nil
}

// OneHealer: what one healer of a kill healed, over the healers a profile counts (one sample per healer and kill).
type OneHealer struct {
	Count           int     `json:"count"`
	HPS             Dist    `json:"hps"`          // its effective healing per second on everyone: the load one healer carries
	Share           Dist    `json:"share"`        // that over the whole raid's intake
	TankShare       Dist    `json:"tankShare"`    // share of it on the tanks
	OverhealFrac    float64 `json:"overhealFrac"` // all samples' sums
	ManaEnd         Dist    `json:"manaEnd"`
	ManaSpentPerSec Dist    `json:"manaSpentPerSec"`
	HealingPerMana  Dist    `json:"healingPerMana"`
}

// RaidRules: how the raid numbers were made, written into the file.
var RaidRules = []string{
	"Public Forever Warcraft Logs kills, sampled at random per boss from reports spread over the days, not the speed rankings (those hold the fastest 250 kills). A kill two people logged is counted once.",
	"Tanks and healers: the roles Warcraft Logs gives the players by talents. Tank profile: every tank's intake together; group: every other player's.",
	"Intake: all damage taken by players, from any source, less overkill plus the absorbed part.",
	"Healing received: heals less overhealing plus absorbs, from players.",
	"oneHealer: one healer's effective healing per second on everyone. In a kill it is a tank healer when at least half of it went to the tanks, else a group healer. This is the demand a set is ranked against.",
	"Mana: from the healers' own casts: spent = the logged costs; end = the reading at the last cast.",
	"An event equal to one at most 10 ms before it is a double-logged copy and is dropped.",
	"maxHealth is not read. Fight length, windows and curve as in demand_ubrs.json.",
}

// AggregateRaid: AggregateHealing over raid kills, with each profile's OneHealer.
func AggregateRaid(fights []*HealFight, prov Provenance) HealDemand {
	d := AggregateHealing(fights, prov)
	d.Rules = RaidRules
	by := map[int][]*HealFight{}
	kills := Kills(fights)
	for _, f := range kills {
		by[f.EncounterID] = append(by[f.EncounterID], f)
	}
	for i := range d.Bosses {
		addOneHealer(&d.Bosses[i], by[d.Bosses[i].EncounterID])
	}
	addOneHealer(&d.Pooled, kills)
	return d
}

func addOneHealer(b *HealBoss, kills []*HealFight) {
	for p, name := range ProfileNames {
		var hps, share, tank, end, spent, hpm []float64
		var eff, over float64
		o := OneHealer{}
		for _, f := range kills {
			taken := f.Profiles[ProfileTank].Taken() + f.Profiles[ProfileGroup].Taken()
			for _, h := range f.Healers {
				e := h.Effective[ProfileTank] + h.Effective[ProfileGroup]
				ts := 0.0
				if e > 0 {
					ts = h.Effective[ProfileTank] / e
				}
				if (ts >= TankHealerShare) != (p == ProfileTank) {
					continue
				}
				o.Count++
				hps, share, tank = append(hps, e/f.Seconds), append(share, e/taken), append(tank, ts)
				eff += e
				over += h.Overheal[ProfileTank] + h.Overheal[ProfileGroup]
				if h.manaSeen {
					end, spent = append(end, h.ManaEnd), append(spent, h.ManaSpent/f.Seconds)
				}
				if h.ManaSpent > 0 {
					hpm = append(hpm, e/h.ManaSpent)
				}
			}
		}
		if o.Count == 0 {
			continue
		}
		o.HPS, o.Share, o.TankShare = dist(hps), fracDist(share), fracDist(tank)
		o.ManaEnd, o.ManaSpentPerSec, o.HealingPerMana = fracDist(end), dist(spent), fracDist(hpm)
		if eff+over > 0 {
			o.OverhealFrac = r3(over / (eff + over))
		}
		hp := b.Profiles[name]
		hp.OneHealer = &o
		b.Profiles[name] = hp
	}
}
