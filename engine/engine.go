// Package engine is the search's Racer on upstream wowsims/forever's bulk sim (sim/core/bulk): every challenger
// raced against the baseline at common seeds, adaptive racing to 3 paired standard errors (ranking.go).
package engine

import (
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/JustinWhittecar/prepped-sim/profile"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/JustinWhittecar/prepped-sim/tank"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/bulk"
	"github.com/wowsims/forever/sim/core/proto"
)

func init() { sim.RegisterAll() }

// Racer races sets for one spec map entry. Precision: the run's target error, in percent of the mean (upstream's
// SimPrecision.target_error_pct); it sets the smallest difference the ranking tells apart.
type Racer struct {
	Player      *proto.Player
	Consumables []profile.Consumable // Prepped's plan; the baseline's are fitted to its main hand, each challenger's by upstream
	Seed        int64
	Precision   float64
	// FinePrecision: the precision between SetFine(true) and SetFine(false) (search.Refiner); 0: Precision always.
	FinePrecision float64
	fine          bool

	Sims        atomic.Int64 // bulk runs made, for the cost report
	BaselineDPS float64      // the last race's baseline mean DPS, so a run can show the level it measured at

	// Tank: rank by TMI among sets at or above the threat floor instead of by DPS (tank.go); nil for DPS specs.
	// BaselineDPS then holds the baseline's score, -TMI, and BaselineTPS its threat per second.
	Tank        *tank.Profile
	BaselineTPS float64
}

// SetFine (search.Refiner).
func (r *Racer) SetFine(on bool) bool {
	was := r.fine
	r.fine = on
	return was
}

// precision: the target error races run at now.
func (r *Racer) precision() float64 {
	if r.fine && r.FinePrecision > 0 {
		return r.FinePrecision
	}
	return r.Precision
}

var requests atomic.Int64

func (r *Racer) Race(baseline search.Set, challengers []search.Set) []search.Result {
	return r.race(baseline, nil, challengers, make([]search.Enchants, len(challengers)), 0)
}

// RaceTop (search.TopRacer): only the top n rows, so upstream culls the rest early (spec §5 step 3's chunks); best
// Delta first, equal Deltas in challenger order.
func (r *Racer) RaceTop(baseline search.Set, challengers []search.Set, n int) []search.Result {
	return r.race(baseline, nil, challengers, make([]search.Enchants, len(challengers)), n)
}

// RaceEnchants: set with each challenger's enchants against it with baseline's (spec §5 step 4).
func (r *Racer) RaceEnchants(set search.Set, baseline search.Enchants, challengers []search.Enchants) []search.Result {
	sets := make([]search.Set, len(challengers))
	for i := range sets {
		sets[i] = set
	}
	return r.race(set, baseline, sets, challengers, 0)
}

// RaceEnchanted: challenger i wearing enchants[i] against baseline wearing baseEnchants (spec §5 step 5's rows).
func (r *Racer) RaceEnchanted(baseline search.Set, baseEnchants search.Enchants, challengers []search.Set, enchants []search.Enchants) []search.Result {
	return r.race(baseline, baseEnchants, challengers, enchants, 0)
}

// Fits: whether the enchant goes on the item, by upstream's rule (an enchant that doesn't fit would be worn anyway).
func (r *Racer) Fits(enchant, item int) bool {
	it := core.GetItemByID(int32(item))
	return it != nil && core.EnchantAppliesToItem(int32(enchant), *it)
}

// WeaponKind: which kind of weapon item is in the main hand or the off hand (search.OtherWeaponEnchants); "" for an item
// upstream doesn't have.
func WeaponKind(item int, offHand bool) string {
	it := core.GetItemByID(int32(item))
	switch {
	case it == nil:
		return ""
	case it.HandType == proto.HandType_HandTypeTwoHand:
		return search.TwoHand
	case !offHand:
		return search.OneHand
	case it.WeaponType == proto.WeaponType_WeaponTypeShield:
		return search.Shield
	case it.WeaponType == proto.WeaponType_WeaponTypeOffHand:
		return search.Held
	}
	return search.OffWeapon
}

// race: challenger i is challengers[i] wearing enchants[i], against baseline wearing baseEnchants. top 0: every
// challenger's row, in challenger order; top n: the best n rows only, best first.
func (r *Racer) race(baseline search.Set, baseEnchants search.Enchants, challengers []search.Set, enchants []search.Enchants, top int) []search.Result {
	if len(challengers) == 0 {
		return nil
	}
	if r.Tank != nil {
		return r.raceTank(baseline, baseEnchants, challengers, enchants, top)
	}
	base, err := profile.Build(r.Player, baseline, baseEnchants, r.Seed)
	if err != nil {
		panic(err)
	}
	base.SimOptions.Precision = &proto.SimPrecision{TargetErrorPct: r.precision()}
	// Each challenger's lane fits the Dense stones to its own weapons (upstream's adjustCandidateImbues).
	base.Raid.Parties[0].Players[0].Consumables, _ = profile.Consumes(r.Consumables, int32(baseline["main hand"]), int32(baseline["off hand"]))
	req := &proto.BulkSimRequest{BaseRequest: base, AllResults: top == 0, TopResults: int32(top)}
	for i, c := range challengers {
		cr, err := profile.Build(r.Player, c, enchants[i], r.Seed)
		if err != nil {
			panic(err)
		}
		req.Candidates = append(req.Candidates, &proto.BulkGearCandidate{Index: int32(i), Gear: cr.Raid.Parties[0].Players[0].Equipment})
	}
	progress := make(chan *proto.ProgressMetrics, 64)
	bulk.BulkSimAsync(req, progress, fmt.Sprintf("prepped-sim-%d", requests.Add(1)))
	var final *proto.BulkSimResult
	for p := range progress {
		if p.FinalBulkSimResult != nil {
			final = p.FinalBulkSimResult
		}
	}
	r.Sims.Add(1)
	if final == nil || final.Error != nil {
		panic(fmt.Sprintf("bulk sim failed: %v", final.GetError()))
	}
	baseDPS := final.GetBaseline().GetDpsMetrics().GetAvg()
	r.BaselineDPS = baseDPS
	out := make([]search.Result, len(challengers))
	seen := make([]bool, len(challengers))
	for _, res := range final.GetTopResults() {
		i := res.GetCandidateIndex()
		if i < 0 || int(i) >= len(challengers) {
			continue
		}
		out[i] = search.Result{Set: challengers[i], Delta: res.GetDpsMetrics().GetAvg() - baseDPS, PairedErr: res.GetPairedErrorToBaseline()}
		seen[i] = true
	}
	if top > 0 {
		var rows []search.Result
		for i, ok := range seen {
			if ok {
				rows = append(rows, out[i])
			}
		}
		if want := min(top, len(challengers)); len(rows) != want {
			panic(fmt.Sprintf("bulk sim returned %d rows of %d challengers, want the top %d", len(rows), len(challengers), want))
		}
		sort.SliceStable(rows, func(a, b int) bool { return rows[a].Delta > rows[b].Delta })
		return rows
	}
	for i, ok := range seen {
		if !ok {
			panic(fmt.Sprintf("bulk sim returned no row for candidate %d of %d", i, len(challengers)))
		}
	}
	return out
}

// Simmed: whether upstream can model the enchant (spec §10): it is in upstream's database and has effect code, or
// stats, weapon damage or pseudo-stats the database applies on its own. One with none of these (Demonslaying, a
// profession skill) would race as no enchant at all.
func (r *Racer) Simmed(enchant int) bool {
	e := core.GetEnchantByEffectID(int32(enchant))
	if e == nil {
		return false
	}
	if core.HasEnchantEffect(int32(enchant)) || e.WeaponDamage != 0 {
		return true
	}
	for _, v := range e.Stats {
		if v != 0 {
			return true
		}
	}
	for _, v := range e.PseudoStats {
		if v != 0 {
			return true
		}
	}
	return false
}
