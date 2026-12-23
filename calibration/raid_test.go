package calibration

import (
	"encoding/json"
	"math"
	"testing"
)

// raidKill: a made-up 100 s kill in the Warcraft Logs API's layout: 2 tanks (1, 2), 2 healers (3, 4), 1 damage dealer (5),
// a pet (6) and a boss (90). The boss hits tank 1 for 20,000 (5,000 of it absorbed) and tank 2 for 10,000, the damage
// dealer takes 8,000 from the boss, 1,000 from itself and 1,000 from the world. Healer 3 heals the tanks 24,000 (2,000 over)
// and absorbs 5,000; healer 4 heals the damage dealer 9,000 (3,000 over) and tank 1 3,000; the pet's heal and the damage
// on the pet count for nothing. Healer 4's 9,000 heal is logged a second time 6 ms later.
const raidKill = `{
"fights":[{"id":7,"encounterID":3486,"startTime":1000,"endTime":101000,"size":10}],
"playerDetails":{"data":{"playerDetails":{
 "tanks":[{"id":1},{"id":2}],"healers":[{"id":3},{"id":4}],"dps":[{"id":5}]}}},
"d":{"data":[
 {"timestamp":2000,"type":"damage","sourceID":90,"targetID":1,"abilityGameID":1,"amount":15000,"absorbed":5000},
 {"timestamp":3000,"type":"damage","sourceID":90,"targetID":2,"abilityGameID":1,"amount":10000},
 {"timestamp":4000,"type":"damage","sourceID":90,"targetID":5,"abilityGameID":77,"amount":8000},
 {"timestamp":5000,"type":"damage","sourceID":5,"targetID":5,"abilityGameID":78,"amount":1000},
 {"timestamp":6000,"type":"damage","sourceID":-1,"targetID":5,"abilityGameID":3,"amount":1000},
 {"timestamp":6500,"type":"damage","sourceID":90,"targetID":6,"abilityGameID":77,"amount":9999}
],"nextPageTimestamp":null},
"h":{"data":[
 {"timestamp":2000,"type":"absorbed","sourceID":3,"targetID":1,"abilityGameID":17,"amount":5000,"extraAbilityGameID":1},
 {"timestamp":2500,"type":"heal","sourceID":3,"targetID":1,"abilityGameID":18,"amount":14000,"overheal":2000},
 {"timestamp":3500,"type":"heal","sourceID":3,"targetID":2,"abilityGameID":18,"amount":10000},
 {"timestamp":4500,"type":"heal","sourceID":4,"targetID":5,"abilityGameID":19,"amount":9000,"overheal":3000},
 {"timestamp":4506,"type":"heal","sourceID":4,"targetID":5,"abilityGameID":19,"amount":9000,"overheal":3000},
 {"timestamp":4700,"type":"heal","sourceID":4,"targetID":1,"abilityGameID":19,"amount":3000},
 {"timestamp":4800,"type":"heal","sourceID":6,"targetID":1,"abilityGameID":20,"amount":7777},
 {"timestamp":4900,"type":"removebuff","sourceID":3,"targetID":1,"abilityGameID":17}
],"nextPageTimestamp":null},
"c":{"data":[
 {"timestamp":1500,"type":"cast","sourceID":3,"classResources":[{"amount":8000,"max":8000,"type":0,"cost":400}]},
 {"timestamp":90000,"type":"cast","sourceID":3,"classResources":[{"amount":2000,"max":8000,"type":0,"cost":600}]},
 {"timestamp":1500,"type":"cast","sourceID":4,"classResources":[{"amount":5000,"max":5000,"type":0,"cost":500}]}
],"nextPageTimestamp":null}}`

func parseRaid(t *testing.T) *HealFight {
	t.Helper()
	var r RaidReport
	if err := json.Unmarshal([]byte(raidKill), &r); err != nil {
		t.Fatal(err)
	}
	f, err := r.Fight(1_700_000_000_000)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRaidFight(t *testing.T) {
	f := parseRaid(t)
	if f.Seconds != 100 || f.Members != 5 || f.Boss != "Elder Tangleclaw" || len(f.Healers) != 2 {
		t.Fatalf("fight = %+v", f)
	}
	tank, group := f.Profiles[ProfileTank], f.Profiles[ProfileGroup]
	if tank.Members != 2 || tank.Taken() != 30000 || group.Members != 3 || group.Taken() != 10000 {
		t.Errorf("tank %d members took %v, group %d took %v; want 2/30000, 3/10000", tank.Members, tank.Taken(), group.Members, group.Taken())
	}
	if f.Duplicates != 1 || group.Effective != 9000 {
		t.Errorf("%d duplicates, group healed %v; want the repeated heal dropped (1, 9000)", f.Duplicates, group.Effective)
	}
	a, b := f.Healers[0], f.Healers[1]
	if a.Effective != [2]float64{29000, 0} || b.Effective != [2]float64{3000, 9000} || b.Overheal != [2]float64{0, 3000} {
		t.Errorf("healers = %+v, %+v", a, b)
	}
	if a.ManaSpent != 1000 || a.ManaEnd != 0.25 || a.ManaMax != 8000 {
		t.Errorf("healer mana = %+v", a)
	}
}

// One healer's load goes to the profile most of its healing went to: healer 3 is the tank healer (290 HPS of the kill's
// 400 taken), healer 4 a group healer (120 of 400, with its healing on the tank in it).
func TestRaidOneHealer(t *testing.T) {
	d := AggregateRaid([]*HealFight{parseRaid(t)}, Provenance{})
	for name, want := range map[string]struct{ hps, share, over float64 }{"tank": {290, 0.725, 2000. / 31000}, "group": {120, 0.3, 3000. / 15000}} {
		o := d.Pooled.Profiles[name].OneHealer
		if o == nil || o.Count != 1 {
			t.Fatalf("%s: one healer = %+v", name, o)
		}
		if o.HPS.P50 != want.hps || o.Share.P50 != want.share || math.Abs(o.OverhealFrac-want.over) > 0.001 {
			t.Errorf("%s: HPS %v share %v overheal %v, want %+v", name, o.HPS.P50, o.Share.P50, o.OverhealFrac, want)
		}
	}
}

// Two equal heals further apart than the double-logging gap are two heals (a tick and the next).
func TestDedupeKeepsRealRepeats(t *testing.T) {
	e := RaidEvent{Time: 100, Type: "heal", Source: 1, Target: 2, Ability: 3, Amount: 50}
	near, far, third := e, e, e
	near.Time, far.Time, third.Time = 110, 1111, 111
	if got, n := dedupe([]RaidEvent{e, near, far}); len(got) != 2 || n != 1 {
		t.Errorf("kept %d, dropped %d; want 2 and 1", len(got), n)
	}
	// A copy pairs off with one event only, so a third equal one stays.
	if got, n := dedupe([]RaidEvent{e, near, third}); len(got) != 2 || n != 1 {
		t.Errorf("kept %d, dropped %d; want 2 and 1", len(got), n)
	}
}

// A kill whose events were cut off (a next page left unread), or without tanks, healers or damage, is refused.
func TestRaidFightRefusesPartialData(t *testing.T) {
	for name, edit := range map[string]func(*RaidReport){
		"next page":  func(r *RaidReport) { n := 5.0; r.Healing.Next = &n },
		"no tank":    func(r *RaidReport) { r.Details.Data.Players.Tanks = nil },
		"no healer":  func(r *RaidReport) { r.Details.Data.Players.Healers = nil },
		"no damage":  func(r *RaidReport) { r.Damage.Data = nil },
		"no healing": func(r *RaidReport) { r.Healing.Data = nil },
		"no fight":   func(r *RaidReport) { r.Fights = nil },
	} {
		var r RaidReport
		if err := json.Unmarshal([]byte(raidKill), &r); err != nil {
			t.Fatal(err)
		}
		edit(&r)
		if _, err := r.Fight(0); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
