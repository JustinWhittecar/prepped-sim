// Command wclheal measures the raid healing-demand profiles (spec §6 "Healers", issue #43) from public Forever Warcraft
// Logs kills and writes the aggregate prepped-sim ranks healers against:
//
//	wclheal -cache ~/wclheal-cache -out heal/demand_raid.json
//
// The sample: up to -reports reports a day and raid zone, from -since for -days days, and from their kills -per-boss of
// each boss picked by a hash (the same pick every run). Not the speed rankings: those keep the fastest 250 kills of a
// boss. A boss under the sample size whose ranking list isn't full (Umbrinoth) is topped up from it, as that list is
// every ranked kill.
//
// Only aggregates are written: no player, guild or report. Raw answers stay in -cache, which must not be committed. The
// API gives a client a number of points an hour; the command stops before -max-points and picks up from the cache when it
// is run again. Credentials: the API client's id and secret, one per line, in -creds.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/JustinWhittecar/prepped-sim/calibration"
)

const (
	api       = "https://forever.warcraftlogs.com/api/v2/client"
	dayMS     = 24 * 60 * 60 * 1000
	rankLimit = 250 // a ranking list this long is cut off: the fastest kills only
)

var zones = []int{3001, 3002, 3003} // Onyxia, Hyjal Summit, Barrow Deeps

// Kill: one boss kill in a report.
type Kill struct {
	Encounter       int
	Start, Duration float64 // ms; Start since the epoch
	Report          string
	Fight           int
}

// Distinct: ks without the kills another report also holds: the same boss and length, started within 15 s (two loggers'
// clocks differ).
func Distinct(ks []Kill) []Kill {
	var out []Kill
next:
	for _, k := range ks {
		for _, o := range out {
			if o.Encounter == k.Encounter && math.Abs(o.Start-k.Start) < 15000 && math.Abs(o.Duration-k.Duration) < 1500 {
				continue next
			}
		}
		out = append(out, k)
	}
	return out
}

// Pick: n of ks in an order that depends on nothing about the kill (a hash of where it is logged).
func Pick(ks []Kill, n int) []Kill {
	out := append([]Kill(nil), ks...)
	h := func(k Kill) string {
		s := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", k.Report, k.Fight)))
		return hex.EncodeToString(s[:])
	}
	sort.Slice(out, func(a, b int) bool { return h(out[a]) < h(out[b]) })
	return out[:min(n, len(out))]
}

func main() {
	home, _ := os.UserHomeDir()
	out := flag.String("out", "heal/demand_raid.json", "where to write the aggregate")
	cache := flag.String("cache", "", "folder for the raw answers (never commit it)")
	creds := flag.String("creds", filepath.Join(home, ".config/wcl/client"), "the API client's id and secret, one per line")
	sinceS := flag.String("since", "2026-12-16T15:00:00Z", "kills from (the December 16 raid hotfixes)")
	days := flag.Int("days", 5, "days sampled from -since")
	reports := flag.Int("reports", 10, "reports read per day and raid zone")
	per := flag.Int("per-boss", 10, "kills measured per boss")
	least := flag.Int("min-kills", 8, "fewest kills a boss may have")
	maxPoints := flag.Float64("max-points", 700, "stop before the hour's API points reach this")
	flag.Parse()
	if *cache == "" {
		log.Fatal("-cache is required")
	}
	must(os.MkdirAll(*cache, 0o700))
	since, err := time.Parse(time.RFC3339, *sinceS)
	must(err)
	c := &client{creds: *creds, cache: *cache, max: *maxPoints}

	byBoss := map[int][]Kill{}
	seenReports := map[string]bool{}
	from := float64(since.UnixMilli())
	for _, z := range zones {
		for d := 0; d < *days; d++ {
			var r struct {
				ReportData struct {
					Reports struct {
						Data []struct {
							Code   string
							Start  float64 `json:"startTime"`
							Fights []struct {
								ID        int
								Encounter int     `json:"encounterID"`
								Start     float64 `json:"startTime"`
								End       float64 `json:"endTime"`
							}
						}
					}
				}
			}
			c.query(fmt.Sprintf(`{reportData{reports(zoneID:%d,startTime:%d,endTime:%d,limit:%d,page:1){data{code startTime fights(killType:Kills){id encounterID startTime endTime size}}}}}`,
				z, since.UnixMilli()+int64(d)*dayMS, since.UnixMilli()+int64(d+1)*dayMS, *reports), 12, &r)
			for _, rep := range r.ReportData.Reports.Data {
				seenReports[rep.Code] = true
				for _, f := range rep.Fights {
					if _, raid := calibration.Raid[f.Encounter]; raid && rep.Start+f.Start >= from {
						byBoss[f.Encounter] = append(byBoss[f.Encounter], Kill{f.Encounter, rep.Start + f.Start, f.End - f.Start, rep.Code, f.ID})
					}
				}
			}
		}
	}
	var bosses []int
	for id := range calibration.Raid {
		bosses = append(bosses, id)
	}
	sort.Ints(bosses)
	var picked []Kill
	listed := 0
	for _, id := range bosses {
		ks := Distinct(byBoss[id])
		if len(ks) < *per {
			ks = Distinct(append(ks, c.ranked(id, from)...))
		}
		listed += len(ks)
		picked = append(picked, Pick(ks, *per)...)
	}

	var fights []*calibration.HealFight
	left := 0
	for _, k := range picked {
		r := c.kill(k)
		f, err := r.Fight(k.Start - r.Fights[0].Start)
		if err != nil {
			left++
			fmt.Fprintf(os.Stderr, "left out a kill: %v\n", err)
			continue
		}
		fights = append(fights, f)
	}
	prov := calibration.Provenance{Generator: "cmd/wclheal", Generated: time.Now().UTC().Format(time.DateOnly), Logs: len(seenReports),
		Encounters: "raid: Hyjal Summit, Barrow Deeps and Onyxia, public Warcraft Logs"}
	kills := calibration.Kills(fights)
	if len(kills) == 0 {
		log.Fatal("no kills")
	}
	var first, last float64
	dup := 0
	for _, f := range kills {
		var at float64
		fmt.Sscanf(f.Key, "%f/", &at)
		if first == 0 || at < first {
			first = at
		}
		last = max(last, at)
		dup += f.Duplicates
	}
	prov.FirstKill, prov.LastKill = time.UnixMilli(int64(first)).UTC().Format(time.DateOnly), time.UnixMilli(int64(last)).UTC().Format(time.DateOnly)
	agg := calibration.AggregateRaid(fights, prov)
	if len(agg.Bosses) != len(calibration.Raid) {
		log.Fatalf("kills of %d bosses, want %d", len(agg.Bosses), len(calibration.Raid))
	}
	for _, b := range agg.Bosses {
		if b.Kills < *least {
			log.Fatalf("%s: %d kills, want %d", b.Boss, b.Kills, *least)
		}
	}
	b, err := json.MarshalIndent(agg, "", "  ")
	must(err)
	must(os.WriteFile(*out, append(b, '\n'), 0o644))
	fmt.Printf("%d kills (%d left out) of %d listed, %s to %s, %d double-logged events dropped; wrote %s\n",
		len(kills), left, listed, prov.FirstKill, prov.LastKill, dup, *out)
	fmt.Printf("%-26s %5s %5s %7s %6s %6s %8s %8s %6s %6s\n", "boss", "kills", "secs", "healers", "tankIn", "grpIn", "1h tank", "1h group", "share", "manaEnd")
	for _, bo := range append(agg.Bosses, agg.Pooled) {
		t, g := bo.Profiles["tank"], bo.Profiles["group"]
		var th, gh, gs float64
		if t.OneHealer != nil {
			th = t.OneHealer.HPS.P50
		}
		if g.OneHealer != nil {
			gh, gs = g.OneHealer.HPS.P50, g.OneHealer.Share.P50
		}
		fmt.Printf("%-26s %5d %5.0f %7s %6.0f %6.0f %8.0f %8.0f %6.2f %6.2f\n", bo.Boss, bo.Kills, bo.FightSeconds.P50, healers(bo),
			t.DTPS.P50, g.DTPS.P50, th, gh, gs, bo.Healers.ManaEnd.P50)
	}
}

// healers: the healers most of a boss's kills had, with the range.
func healers(b calibration.HealBoss) string {
	lo, hi, mode := math.MaxInt, 0, 0
	for n, k := range b.HealersPerKill {
		lo, hi = min(lo, n), max(hi, n)
		if k > b.HealersPerKill[mode] || (k == b.HealersPerKill[mode] && n < mode) {
			mode = n
		}
	}
	return fmt.Sprintf("%d(%d-%d)", mode, lo, hi)
}

// client: the API behind the cache and the point budget.
type client struct {
	creds, cache, token string
	max                 float64
	left                float64 // points this run may still spend this hour, as last read
	asked               int
}

// ranked: every ranked kill of a boss since from; an error when the list is cut off.
func (c *client) ranked(encounter int, from float64) []Kill {
	var out []Kill
	total := 0
	for page := 1; ; page++ {
		var d struct {
			WorldData struct {
				Encounter struct {
					Rankings struct {
						More     bool `json:"hasMorePages"`
						Rankings []struct {
							Start    float64 `json:"startTime"`
							Duration float64
							Report   struct {
								Code  string
								Fight int `json:"fightID"`
							}
						}
					} `json:"fightRankings"`
				}
			}
		}
		c.query(fmt.Sprintf(`{worldData{encounter(id:%d){fightRankings(page:%d)}}}`, encounter, page), 5, &d)
		r := d.WorldData.Encounter.Rankings
		total += len(r.Rankings)
		for _, k := range r.Rankings {
			if k.Start >= from {
				out = append(out, Kill{encounter, k.Start, k.Duration, k.Report.Code, k.Report.Fight})
			}
		}
		if !r.More {
			break
		}
	}
	if total >= rankLimit {
		log.Fatalf("%s: too few kills in the sample, and its ranking list is cut off at the fastest %d: raise -reports", calibration.Raid[encounter], total)
	}
	return out
}

// kill: k's fight, roles, healing, damage taken and healer casts, every page of them.
func (c *client) kill(k Kill) calibration.RaidReport {
	var d struct {
		ReportData struct{ Report calibration.RaidReport }
	}
	c.query(fmt.Sprintf(`{reportData{report(code:"%s"){fights(fightIDs:[%d]){id encounterID startTime endTime size} playerDetails(fightIDs:[%d]) h:events(fightIDs:[%d],dataType:Healing,limit:10000){data nextPageTimestamp} d:events(fightIDs:[%d],dataType:DamageTaken,limit:10000){data nextPageTimestamp} c:events(fightIDs:[%d],dataType:Casts,limit:10000,includeResources:true,filterExpression:"source.role = 'healer'"){data nextPageTimestamp} masterData{actors{id type subType petOwner}}}}}`,
		k.Report, k.Fight, k.Fight, k.Fight, k.Fight, k.Fight), 6, &d)
	r := d.ReportData.Report
	if len(r.Fights) != 1 {
		log.Fatalf("a listed kill's fight is missing")
	}
	for _, s := range []struct {
		ev         *calibration.RaidEvents
		kind, args string
	}{{&r.Healing, "Healing", ""}, {&r.Damage, "DamageTaken", ""}, {&r.Casts, "Casts", `,includeResources:true,filterExpression:"source.role = 'healer'"`}} {
		for s.ev.Next != nil {
			var p struct {
				ReportData struct {
					Report struct{ E calibration.RaidEvents }
				}
			}
			c.query(fmt.Sprintf(`{reportData{report(code:"%s"){e:events(fightIDs:[%d],dataType:%s,limit:10000,startTime:%.0f,endTime:%.0f%s){data nextPageTimestamp}}}}`,
				k.Report, k.Fight, s.kind, *s.ev.Next, r.Fights[0].End, s.args), 3, &p)
			e := p.ReportData.Report.E
			if e.Next != nil && *e.Next <= *s.ev.Next {
				log.Fatal("warcraft logs: a page that doesn't advance")
			}
			s.ev.Data, s.ev.Next = append(s.ev.Data, e.Data...), e.Next
		}
	}
	return r
}

// query: q's answer from the cache, else from the API (then cached), when the hour's budget has cost points left.
func (c *client) query(q string, cost float64, into any) {
	h := sha256.Sum256([]byte(q))
	path := filepath.Join(c.cache, hex.EncodeToString(h[:])+".json")
	if b, err := os.ReadFile(path); err == nil {
		must(json.Unmarshal(b, into))
		return
	}
	if c.asked%10 == 0 {
		var r struct {
			RateLimitData struct {
				Spent float64 `json:"pointsSpentThisHour"`
				Reset int     `json:"pointsResetIn"`
			}
		}
		must(json.Unmarshal(c.post(`{rateLimitData{pointsSpentThisHour pointsResetIn}}`), &r))
		c.left = c.max - r.RateLimitData.Spent
		if c.left < 10*cost {
			log.Fatalf("stopped at %.0f API points this hour (-max-points %.0f): run again in %d s, the cache is kept", r.RateLimitData.Spent, c.max, r.RateLimitData.Reset)
		}
	}
	c.asked++
	b := c.post(q)
	must(os.WriteFile(path, b, 0o600))
	must(json.Unmarshal(b, into))
}

func (c *client) post(q string) json.RawMessage {
	if c.token == "" {
		c.token = token(c.creds)
	}
	body, err := json.Marshal(map[string]string{"query": q})
	must(err)
	req, err := http.NewRequest("POST", api, bytes.NewReader(body))
	must(err)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	must(err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("warcraft logs: %s", resp.Status)
	}
	var r struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	must(json.NewDecoder(resp.Body).Decode(&r))
	if len(r.Errors) > 0 {
		log.Fatalf("warcraft logs: %s", r.Errors[0].Message)
	}
	return r.Data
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
