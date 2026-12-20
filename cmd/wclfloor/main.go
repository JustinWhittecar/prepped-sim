// Command wclfloor measures the tank threat floor (spec §6 "Threat floor") from public Forever Warcraft Logs and
// writes it as a calibration file prepped-sim's tank mode reads:
//
//	wclfloor -out calibration/umbrinoth.json
//
// Owner 2026-12-19: the floor comes from the public logs of the ranking boss's kills since the December 16 raid
// hotfixes, the fastest 80% of them by kill time. Each kill's floor is the same rule as cmd/calibrate's: the most
// damage per second any player other than the tanks did to the boss (their pets' left out), over their pull margin.
// Only aggregates are written; the command reads no names into its output. Credentials: the Warcraft Logs API
// client's id and secret, one per line, in -creds.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/tanklog"
)

const api = "https://forever.warcraftlogs.com/api/v2/client"

// Ranking: one kill from the encounter's public speed rankings.
type Ranking struct {
	Start    int64 `json:"startTime"` // ms since the epoch
	Duration int64 `json:"duration"`  // ms
	Report   struct {
		Code  string `json:"code"`
		Fight int    `json:"fightID"`
	} `json:"report"`
}

// Select: the kills at or after since, the fastest top share of them (rounded up), fastest first.
func Select(rs []Ranking, since time.Time, top float64) []Ranking {
	var out []Ranking
	for _, r := range rs {
		if r.Start >= since.UnixMilli() {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Duration < out[j].Duration })
	return out[:int(math.Ceil(float64(len(out))*top))]
}

// Entry: one player's row in a fight's damage-done table on the boss.
type Entry struct {
	Name  string  `json:"name"`
	Class string  `json:"type"`
	Icon  string  `json:"icon"` // Class-Spec
	Total float64 `json:"total"`
	Pets  []struct {
		Total float64 `json:"total"`
	} `json:"pets"`
}

// Melee: whether the player stands in melee range (its pull margin is 110%, not 130%).
func (e Entry) Melee() bool {
	switch e.Class {
	case "Mage", "Warlock", "Hunter", "Priest":
		return false
	}
	return e.Icon != "Druid-Balance" && e.Icon != "Shaman-Elemental"
}

// KillFloor: the kill's floor: the most any non-tank player's own damage per second on the boss, over their margin.
func KillFloor(es []Entry, tanks map[string]bool, seconds float64) float64 {
	f := 0.0
	for _, e := range es {
		if tanks[e.Name] {
			continue
		}
		own := e.Total
		for _, p := range e.Pets {
			own -= p.Total
		}
		f = max(f, own/seconds/tanklog.Margin(e.Melee()))
	}
	return f
}

func main() {
	home, _ := os.UserHomeDir()
	out := flag.String("out", "", "write the calibration JSON here (stdout if empty)")
	creds := flag.String("creds", filepath.Join(home, ".config/wcl/client"), "the API client's id and secret, one per line")
	enc := flag.Int("encounter", 3488, "Warcraft Logs encounter ID (Umbrinoth)")
	npc := flag.Int("boss", 259913, "the boss's NPC ID")
	sinceS := flag.String("since", "2026-12-16T15:00:00Z", "kills from (the December 16 raid hotfixes)")
	top := flag.Float64("top", 0.8, "the fastest share of the kills to keep")
	flag.Parse()
	since, err := time.Parse(time.RFC3339, *sinceS)
	must(err)
	c := client{token: token(*creds)}

	var all []Ranking
	for page := 1; ; page++ {
		var d struct {
			WorldData struct {
				Encounter struct {
					Name     string
					Rankings struct {
						HasMore  bool      `json:"hasMorePages"`
						Rankings []Ranking `json:"rankings"`
					} `json:"fightRankings"`
				}
			}
		}
		c.query(fmt.Sprintf(`{worldData{encounter(id:%d){name fightRankings(page:%d)}}}`, *enc, page), &d)
		all = append(all, d.WorldData.Encounter.Rankings.Rankings...)
		if !d.WorldData.Encounter.Rankings.HasMore {
			break
		}
	}
	kills := Select(all, since, *top)
	var floors []float64
	reports := map[string]bool{}
	var first, last time.Time
	for _, k := range kills {
		var d struct {
			ReportData struct {
				Report struct {
					Fights []struct {
						Start   int64                      `json:"startTime"`
						EndTime int64                      `json:"endTime"`
						Enemies []struct{ ID, GameID int } `json:"enemyNPCs"`
					}
					PlayerDetails struct {
						Data struct {
							PlayerDetails struct {
								Tanks []struct{ Name string } `json:"tanks"`
							} `json:"playerDetails"`
						} `json:"data"`
					} `json:"playerDetails"`
				}
			}
		}
		c.query(fmt.Sprintf(`{reportData{report(code:%q){fights(fightIDs:[%d]){startTime endTime enemyNPCs{id gameID}} playerDetails(fightIDs:[%d])}}}`,
			k.Report.Code, k.Report.Fight, k.Report.Fight), &d)
		if len(d.ReportData.Report.Fights) != 1 {
			log.Fatalf("a ranked kill's fight is missing")
		}
		f := d.ReportData.Report.Fights[0]
		boss := -1
		for _, e := range f.Enemies {
			if e.GameID == *npc {
				boss = e.ID
			}
		}
		if boss < 0 {
			log.Fatalf("a ranked kill has no NPC %d", *npc)
		}
		tanks := map[string]bool{}
		for _, t := range d.ReportData.Report.PlayerDetails.Data.PlayerDetails.Tanks {
			tanks[t.Name] = true
		}
		if len(tanks) == 0 {
			log.Fatalf("a ranked kill lists no tank")
		}
		var t struct {
			ReportData struct {
				Report struct {
					Table struct {
						Data struct {
							Entries []Entry `json:"entries"`
						} `json:"data"`
					} `json:"table"`
				}
			}
		}
		c.query(fmt.Sprintf(`{reportData{report(code:%q){table(fightIDs:[%d],dataType:DamageDone,targetID:%d)}}}`,
			k.Report.Code, k.Report.Fight, boss), &t)
		floors = append(floors, KillFloor(t.ReportData.Report.Table.Data.Entries, tanks, float64(f.EndTime-f.Start)/1000))
		reports[k.Report.Code] = true
		at := time.UnixMilli(k.Start).UTC()
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(last) {
			last = at
		}
	}
	if len(floors) < 10 {
		log.Fatalf("only %d kills: too few for a floor", len(floors))
	}
	cal := tanklog.Calibration{
		Source: tanklog.Source{
			Logs: fmt.Sprintf("public Forever Warcraft Logs speed rankings, encounter %d: %d ranked kills, %d since %s, the fastest %.0f%% of those",
				*enc, len(all), len(Select(all, since, 1)), since.Format(time.DateOnly), *top*100),
			Files: len(reports), Kills: len(floors), From: first.Format(time.DateOnly), To: last.Format(time.DateOnly),
			Tool: "cmd/wclfloor",
		},
		Threat: tanklog.ThreatFrom(floors),
		Bosses: []tanklog.Boss{},
	}
	b, err := json.MarshalIndent(cal, "", "  ")
	must(err)
	b = append(b, '\n')
	if *out == "" {
		os.Stdout.Write(b)
		return
	}
	must(os.WriteFile(*out, b, 0o644))
	fmt.Fprintf(os.Stderr, "%s: floor %.1f TPS from %d kills\n", *out, cal.Threat.Floor, len(floors))
}

type client struct{ token string }

func (c client) query(q string, into any) {
	body, _ := json.Marshal(map[string]string{"query": q})
	req, err := http.NewRequest("POST", api, bytes.NewReader(body))
	must(err)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	must(err)
	defer resp.Body.Close()
	var r struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	must(json.NewDecoder(resp.Body).Decode(&r))
	if len(r.Errors) > 0 {
		log.Fatalf("warcraft logs: %s", r.Errors[0].Message)
	}
	must(json.Unmarshal(r.Data, into))
}

func token(path string) string {
	b, err := os.ReadFile(path)
	must(err)
	lines := strings.Fields(string(b))
	if len(lines) < 2 {
		log.Fatalf("%s: want the client id and secret, one per line", path)
	}
	req, err := http.NewRequest("POST", "https://www.warcraftlogs.com/oauth/token",
		strings.NewReader(url.Values{"grant_type": {"client_credentials"}}.Encode()))
	must(err)
	req.SetBasicAuth(lines[0], lines[1])
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	must(err)
	defer resp.Body.Close()
	var t struct {
		Token string `json:"access_token"`
	}
	must(json.NewDecoder(resp.Body).Decode(&t))
	if t.Token == "" {
		log.Fatalf("warcraft logs: no token (%s)", resp.Status)
	}
	return t.Token
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
