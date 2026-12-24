// Package emit writes the sim's rankings as Prepped's data/sim/<SPEC>.lua, one file per spec (spec §10 "Data").
package emit

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// Provenance: where a run's numbers come from, for the header "Rankings: wowsims/forever v1.0.25, run 2026-12-06,
// Pre-raid, single target".
type Provenance struct {
	Upstream      string    // the pinned upstream tag
	Date          time.Time // when the run ran (written as its UTC date)
	Seed          int64
	TierName      string // "Pre-raid"
	EncounterName string // "single target"
	// Role: "healer" for a healer run (milestone 5), RoleTank for a tank run (milestone 4, tank.go); empty for DPS,
	// written as before. A healer run's encounter key
	// is its Profile ("tank" or "group", the healing-demand profile it was ranked against), its numbers effective
	// HPS, and Demand says which measured demand that was.
	Role    string
	Profile string
	Demand  string
	// Class: the upstream class in capitals ("PRIEST"), written as class when set. A healer run sets it: HOLY and
	// RESTORATION are two classes' spec keys, so Prepped reads a run only for the class it names. Empty: not
	// written (a DPS run, as before).
	Class string
	// Faction: the faction the candidates were exported for (spec §4's reference profile: "Alliance"), written as
	// faction when set; the other side's items are not in the run.
	Faction string
	// Pipeline: the prepped-sim commit that made the run (prepped-sim#26), written as pipeline when set, so a file an
	// older pipeline made can be told from a current one. Empty: not written.
	Pipeline string
}

// Run is one spec, tier and encounter's results.
type Run struct {
	Spec      string // Prepped's spec key: FERAL_CAT
	Tier      string // preraid
	Encounter string // single, aoe
	Provenance
	Outcome search.Outcome // the reference filter case: its best set, its DPS and each slot's rows
	// Reference: the filter combinations the reference best set holds for (spec §5 step 6).
	Reference [][]string
	// Cases: the other filter cases, in the order given.
	Cases []Case
	// Consumables: each one's simmed value (spec §5 step 7).
	Consumables []Consumable
	// Estimated: candidates the sim couldn't rank (not in upstream's item data, or a trinket whose effect upstream has
	// no code for); Prepped falls back to weights.
	Estimated []int
	// EnchantValues: each enchant's gain against no enchant in its slot, by export slot (search.EnchantValues).
	EnchantValues map[string][]search.EnchantValue
	// OtherEnchants: the enchant values of the kinds of weapon the best set doesn't wear (search.OtherWeaponEnchants).
	OtherEnchants []search.OtherEnchants
	// Tank: a tank run's figures (Provenance.Role RoleTank, milestone 4, tank.go).
	Tank *Tank
	// Hit: the spec's hit cap (prepped-sim#48, package caps), written as hit; nil for a spec upstream caps no hit for.
	Hit *HitCap
	// EP: the spec's stat weights from upstream's StatWeights (package ep, prepped#271 Phase 1), written as ep,
	// epStdev, epGear, epMetric, epReference and epUpstream; nil for a spec with none (healers) or a run without them.
	EP *EP
	// Worth: the spec's set bonuses' and item effects' worths (package worth, prepped#271 Phase 4); nil for a spec with
	// none (healers) or a run without them.
	Worth *Worth
}

// EP: a spec's stat weights as Prepped reads them: each weighed stat's EP over the reference stat, by upstream proto
// name (StatAgility, PseudoStatMainHandDps), signed (a stat that costs DPS, or adds TMI, is negative), and its standard error (Stdev).
type EP struct {
	Values, Stdev map[string]float64
	Gear          string // the reference gear, a file under the upstream checkout (ep.Spec.Gear)
	Metric        string // "dps" or "tmi"
	Reference     string // the stat at 1: the spec's for DPS, StatStamina for TMI
	Upstream      string // the tag the weights were measured at
	// Drift: the stats more than 15% from upstream's own preset EP for the spec (owner 2026-12-14: a recorded
	// warning, not a block), written as epDrift; none: not written.
	Drift map[string]Drift
	// Threat: a tank's, written as epThreat, epThreatStdev and epThreatReference; nil: not written.
	Threat *ThreatEP
	// Fit: a healer's weights, fitted to the run's own rows (heal.FitWeights) and not upstream's StatWeights; Metric "hps".
	Fit *EPFit
}

// EPFit: how a healer's weights were fitted: Rows items, the share R2 of held-out items' differences within a slot they
// predict and by how far they miss (RMSE, HPS), and PerEP, the HPS of 1 EP.
type EPFit struct {
	Rows            int
	R2, RMSE, PerEP float64
}

// ThreatEP: a tank's TPS weights, measured in the same runs as its TMI ones, over Reference (the spec's reference stat).
type ThreatEP struct {
	Values, Stdev map[string]float64
	Reference     string
}

// Drift: one stat past the drift check's tolerance: our EP and upstream's preset EP over the same reference stat,
// and how far ours is from upstream's, in percent of upstream's.
type Drift struct{ Ours, Upstream, Pct float64 }

// HitCap: a spec's hit cap as Prepped reads it (prepped-sim#48): upstream's breakpoints in total hit percent, the
// share of the pre-cap hit value each span between them is worth, and the reference profile's hit without gear.
type HitCap struct {
	Pool string  // "melee", "ranged" or "spell": the hit percent the caps are on
	Base float64 // the reference profile's hit with no gear (talents, race, raid buffs), in percent
	HitBreaks
	TwoHand *HitBreaks // the breaks while the main hand is a two-hander; nil: the same
}

// HitBreaks: breakpoints ascending (Caps, total hit percent) and Past[i], what a percent between Caps[i] and
// Caps[i+1] is worth as a share of one below Caps[0]; past the last, nothing (len(Past) == len(Caps)-1).
type HitBreaks struct {
	Caps []float64
	Past []float64
}

// Case is one filter case (spec §5 step 6): the combinations of Prepped filters ("pvp", "profession",
// "reputation", "darkmoon") that remove the same best-set items, and the best set they leave; or the raid case
// (search.Raid), whose combinations all tick every raid filter ("barrow", "hyjal", "onyxia"). The search doesn't
// produce these yet; the caller maps its results onto this.
type Case struct {
	Filters [][]string // each combination: the filters ticked; an empty one is "no filters"
	Best    search.Set
	Near    []search.Near // the near alternatives to Best (search step 5b), best first
	// Rows: the case's own per-slot rows, raced against Best (the raid case's, #48); nil for none. Written as the
	// case's slots, in the run's slots format; a tank row under the threat floor is left out.
	Rows map[string][]search.Row
}

// Consumable is one consumable's simmed value: the DPS the best set with full consumables loses without it.
// The search doesn't produce these yet; the caller maps its results onto this.
type Consumable struct {
	ID  int
	DPS float64
}

// inventory: the inventory slot each set position fills, as Prepped numbers them (Bis.lua).
var inventory = map[string]int{
	"head": 1, "neck": 2, "shoulder": 3, "chest": 5, "waist": 6, "legs": 7, "feet": 8, "wrist": 9, "hands": 10,
	"finger 1": 11, "finger 2": 12, "trinket 1": 13, "trinket 2": 14, "back": 15,
	"main hand": 16, "off hand": 17, "ranged": 18,
}

// Rows: items ranked per slot by default (spec §10: the top 15), the CLI's -rows. A run writes every row its search
// ranked: tanks and healers rank more (.github/sim-specs.txt).
const Rows = 15

// slotOf: the inventory slot a ranking's export slot is keyed by; rings and trinkets share their first slot's list.
func slotOf(slot string) (int, bool) {
	switch slot {
	case "finger", "trinket":
		slot += " 1"
	}
	inv, ok := inventory[slot]
	return inv, ok
}

// Path: where a spec's file goes under Prepped/ (owner, 2026-12-07: one file per spec, so one spec's run never
// rewrites another's). Prepped's toc lists every DPS spec's file after data/SimRankings.lua, which makes the table.
func Path(spec string) string { return "data/sim/" + spec + ".lua" }

const header = `-- GENERATED by prepped-sim (emit.Lua) from a sim run. Do not edit; run the sim again and regenerate.
-- One spec's sim rankings (prepped-sim SPEC §10): this file sets ns.SimRankings[spec] and leaves the other specs'
-- files alone. ns.SimRankings[spec][tier][encounter], each with its provenance
-- (upstream tag, run date, seed, tier and encounter names), the best set's DPS and:
--   cases  the best set per filter case; cases[1] is the reference (PvP and profession items left out)
--     filters  the filter combinations the case holds for: the ticked filters, sorted, joined by "+" ("" for none)
--     One case, when the run has raid loot, is the raid case: the raid filters (barrow, hyjal, onyxia) ticked, so
--     every raid's loot let in, on top of the reference's filters ("barrow+hyjal+onyxia+profession+pvp"). It is the
--     only raid state the sim ranks; any other falls back to weights.
--     best  [inventory slot] = item ID (11/12 rings, 13/14 trinkets, 16/17 weapons)
--     near  only when the case has any: up to 8 alternatives to best that swap two or more items and lose by 0.5% of
--           its figure or less (a near tie, like a tie: 0.5% shared by every role, owner 2026-12-07), best first, each
--           { diff = DPS against best (never above 0: one ahead inside the noise is 0), swap = { [inventory slot] =
--           item ID } } listing only the slots that differ from best (0: left empty). Mostly item-set completions,
--           every subset of a set's pieces, e.g. a 4-piece bonus best drops.
--     slots  the raid case only: its own rows, as the run's slots below, raced against its own best set.
--   slots  [inventory slot] = the slot's ranked items (the top 15 by weights unless the run ranked more), best first,
--          raced in place against cases[1]'s best set with the rest of it equipped: { item ID, DPS against the best
--          set, true if "≈ BiS" (within 3 paired SE) or nil, off hand item ID or nil }. Rings are under 11 and
--          trinkets under 13; a main hand row is its whole weapon setup, and its 4th field the off hand it wields (nil
--          for a two-hander or none). A DPS run ranks only what weights can't score (set pieces, weapons, relics,
--          trinkets, items with an on-use, proc or stacking aura), beside the best set's own item at 0; any other
--          item falls back to weights.
--   enchants  [inventory slot] = every enchant that fits cases[1]'s best item there, best gain first:
--          { enchant effect ID (SpellItemEnchantment), DPS gained against no enchant in that slot with the rest of the
--          best set and its enchants equipped, true if "≈" (within 3 paired SE or 0.05 DPS of no gain) or nil }.
--          Rings are under 11; a dual-wielder's off-hand weapon is under 17, raced on its own. Nexus Crystal, profession and reputation enchants are listed too; an enchant not
--          listed (upstream lacks it or can't model it, or it doesn't fit) falls back to weights.
--   otherEnchants  only when raced: [kind] = { main = item ID, off = item ID or nil, values = { rows as in enchants } }
--          for each kind of weapon cases[1]'s best set does not hold, by Prepped's enchant row names (weapon: a one-hander
--          in the main hand; twohand; shield; offhand: held; offweapon: a weapon in the off hand): that slot's enchants,
--          each against none, with main and off in cases[1]'s best set in place of its own weapons.
--   consumables  [item ID] = the DPS the best set with full consumables loses without it
--   estimated    [item ID] = true: a candidate the sim couldn't rank (not in upstream's item data, or a trinket whose
--                on-use or proc upstream has no code for: raced, only its stats would count); weights stand in
--   hit  only for a spec upstream caps hit for (its ui/specs/*/spec.ts statCaps or softCapBreakpoints, prepped-sim#48):
--          { pool = "melee", "ranged" or "spell", base = the reference profile's hit with no gear (talents, race, raid
--          buffs) in percent, caps = { breakpoints in total hit percent, ascending }, past = { what a percent between
--          caps[i] and caps[i+1] is worth, as a share of one below caps[1] } (past the last, nothing), twoHand = the
--          same caps and past while the main hand is a two-hander, when they differ }. The gear's hit counts from base.
--   ep  only when the run measured it (prepped#271 Phase 1; Prepped reads it but nothing uses it yet): the spec's stat
--          weights from upstream's StatWeights on the reference profile wearing upstream's preset gear for the spec:
--          { [upstream stat name, e.g. StatAgility, PseudoStatMainHandDps] = EP over epReference (which reads 1) },
--          signed (a stat that costs DPS, or adds TMI, is negative). epStdev: each EP's standard error, the same keys. epGear: the
--          gear file under upstream's checkout; epMetric: "dps", or "tmi" for a tank (TMI over StatStamina); epUpstream:
--          the tag it was measured at. epDrift, only when any: the stats more than 15% from upstream's own preset EP
--          for the spec (a warning, owner 2026-12-14), { [stat] = { ours, upstream (both over epReference), pct (ours
--          against upstream's, in percent) } }. epThreat, epThreatStdev, epThreatReference, tanks only: the threat (TPS)
--          weights of the same stats from the same runs, over epThreatReference; ep is TMI's.
--          A healer's are not StatWeights' (epMetric "hps", which Prepped doesn't read yet): the weights over healing power that
--          best explain this run's own slots, plain-stat items only. epFit, healers only: { rows = items fitted, r2 = the
--          share of the differences within a slot the weights predict for items held out of the fit, rmse = by how many HPS
--          they miss, perEP = the HPS of 1 ep }. None when the rows don't support any.
--   setValues, effects  only when the run measured them (prepped#271 Phase 4; nothing uses them yet): what stats can't
--          state, each measured alone on the gear ep is measured on. setValues = { [set ID] = { [pieces] = { v, se } } }:
--          a set bonus on against off, in the same gear; on top of the set's smaller ones. Only bonuses that aren't
--          plain stats (data/wowsims/ItemSets.lua has those), of sets with enough candidates. effects = { [item ID] =
--          { v, se } }: the item against a copy with the same stats and no effect. v: in worthMetric, "dps", or "tmi"
--          for a tank (TMI taken off, so more is better); se: its standard error; threat = { v, se } beside them for a
--          tank, in TPS. An item or bonus that isn't listed wasn't measured; v = 0 was, and does nothing. worthPerEP
--          (and worthPerThreatEP): what 1 ep (epThreat) point is worth in v's metric, so v / worthPerEP is in points;
--          absent when the run has no ep. worthGear, worthUpstream: as epGear, epUpstream. A healer's: worthMetric "hps"
--          (Prepped doesn't read it yet), on the run's best set, in what the run ranks on: healing less the overhealing.
--          An effect on a heal upstream's rotation doesn't cast reads 0.
-- DPS figures are rounded to 0.1.
-- A healer run (milestone 5) also has role = "healer", profile = "tank" or "group" (the healing-demand profile, also
-- its encounter key), metric = "hps" and demand (the measured demand it was ranked against), and hps in place of
-- dps: every figure in it is effective HPS (overhealing excluded) against that demand. A run without role is DPS.
-- A run with class (a healer run: "PRIEST") is that class's only; HOLY and RESTORATION are two classes' spec keys.
-- faction: the side the run's candidates were exported for (Alliance); the other side's items are not in it.
-- pipeline: the prepped-sim commit that made the run ("-dirty" if built from a changed tree), so a file from an
-- older pipeline can be found and run again.
-- A tank run (milestone 4) has role "tank", metric "tmi", tmi (the best set's), tps, floor and boss in place of
-- dps, and the items whose sets fall under the floor; see its own comment.
local _, ns = ...
`

// name: a key written bare, as a Lua name.
var name = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Lua: one spec's runs as its file (Path), in a fixed order with fixed number formatting, so the same results
// always give the same bytes. Runs of more than one spec are an error: each spec has its own file.
func Lua(runs []Run) ([]byte, error) {
	for _, r := range runs {
		if r.Spec != runs[0].Spec {
			return nil, fmt.Errorf("runs of %s and %s: one file holds one spec", runs[0].Spec, r.Spec)
		}
	}
	runs = append([]Run(nil), runs...)
	sort.Slice(runs, func(i, j int) bool {
		a, b := runs[i], runs[j]
		if a.Spec != b.Spec {
			return a.Spec < b.Spec
		}
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		return a.Encounter < b.Encounter
	})
	var w bytes.Buffer
	w.WriteString(header)
	w.WriteString("ns.SimRankings = ns.SimRankings or {}\n")
	for i, r := range runs {
		for _, k := range []string{r.Spec, r.Tier, r.Encounter} {
			if !name.MatchString(k) {
				return nil, fmt.Errorf("run key %q is not a Lua name", k)
			}
		}
		if i > 0 && r.Spec == runs[i-1].Spec && r.Tier == runs[i-1].Tier && r.Encounter == runs[i-1].Encounter {
			return nil, fmt.Errorf("%s %s %s: two runs", r.Spec, r.Tier, r.Encounter)
		}
		if i == 0 {
			// The rows keep the indentation they had when every spec shared one file.
			fmt.Fprintf(&w, "ns.SimRankings.%s = {\n", r.Spec)
		}
		if i == 0 || r.Spec != runs[i-1].Spec || r.Tier != runs[i-1].Tier {
			fmt.Fprintf(&w, "    %s = {\n", r.Tier)
		}
		if err := writeRun(&w, r); err != nil {
			return nil, fmt.Errorf("%s %s %s: %w", r.Spec, r.Tier, r.Encounter, err)
		}
		last := i == len(runs)-1
		if last || r.Spec != runs[i+1].Spec || r.Tier != runs[i+1].Tier {
			w.WriteString("    },\n")
		}
		if last {
			w.WriteString("}\n")
		}
	}
	return w.Bytes(), nil
}

func writeRun(w *bytes.Buffer, r Run) error {
	fmt.Fprintf(w, "      %s = {\n", r.Encounter)
	fmt.Fprintf(w, "        upstream = %s, run = %s, seed = %d, tier = %s, encounter = %s,\n",
		str(r.Upstream), str(r.Date.UTC().Format(time.DateOnly)), r.Seed, str(r.TierName), str(r.EncounterName))
	switch r.Role {
	case "":
		fmt.Fprintf(w, "        dps = %s,\n", num(r.Outcome.BestDPS))
	case RoleTank:
		if err := writeTank(w, r); err != nil {
			return err
		}
	default:
		fmt.Fprintf(w, "        role = %s, profile = %s, metric = \"hps\", demand = %s,\n", str(r.Role), str(r.Profile), str(r.Demand))
		fmt.Fprintf(w, "        hps = %s,\n", num(r.Outcome.BestDPS))
	}
	if r.Class != "" {
		fmt.Fprintf(w, "        class = %s,\n", str(r.Class))
	}
	if r.Faction != "" {
		fmt.Fprintf(w, "        faction = %s,\n", str(r.Faction))
	}
	if r.Pipeline != "" {
		fmt.Fprintf(w, "        pipeline = %s,\n", str(r.Pipeline))
	}
	cases := append([]Case{{Filters: r.Reference, Best: r.Outcome.Best, Near: r.Outcome.Near}}, r.Cases...)
	w.WriteString("        cases = {\n")
	for i, c := range cases {
		best, err := set(c.Best)
		if err != nil {
			return fmt.Errorf("case %d: %w", i+1, err)
		}
		fmt.Fprintf(w, "          { filters = {")
		for _, f := range combinations(c.Filters) {
			fmt.Fprintf(w, " %s,", str(f))
		}
		fmt.Fprintf(w, " }, best = %s", best)
		if len(c.Near) > 0 {
			near, err := nearList(c.Best, c.Near)
			if err != nil {
				return fmt.Errorf("case %d: %w", i+1, err)
			}
			fmt.Fprintf(w, ", near = %s,", near)
		}
		if len(c.Rows) > 0 {
			bySlot, _, err := rowsBySlot(c.Rows)
			if err != nil {
				return fmt.Errorf("case %d: %w", i+1, err)
			}
			if len(c.Near) == 0 { // near ends in its own comma
				w.WriteString(",")
			}
			w.WriteString(" slots = {")
			for _, inv := range sortedKeys(bySlot) {
				fmt.Fprintf(w, " [%d] = {", inv)
				writeRowList(w, bySlot[inv])
				w.WriteString(" },")
			}
			w.WriteString(" },")
		}
		w.WriteString(" },\n")
	}
	w.WriteString("        },\n")
	below, err := writeRows(w, r.Outcome.Rows)
	if err != nil {
		return err
	}
	writeBelowFloor(w, below)
	if err := writeEnchants(w, r.EnchantValues); err != nil {
		return err
	}
	if err := writeOtherEnchants(w, r.OtherEnchants); err != nil {
		return err
	}
	consumables := map[int]float64{}
	for _, c := range r.Consumables {
		consumables[c.ID] = c.DPS
	}
	w.WriteString("        consumables = {")
	for _, id := range sortedKeys(consumables) {
		fmt.Fprintf(w, " [%d] = %s,", id, num(consumables[id]))
	}
	w.WriteString(" },\n")
	estimated := append([]int(nil), r.Estimated...)
	sort.Ints(estimated)
	w.WriteString("        estimated = {")
	for _, id := range estimated {
		fmt.Fprintf(w, " [%d] = true,", id)
	}
	w.WriteString(" },\n")
	if r.Hit != nil {
		if err := writeHit(w, *r.Hit); err != nil {
			return err
		}
	}
	if r.EP != nil {
		if err := writeEP(w, *r.EP); err != nil {
			return err
		}
	}
	if r.Worth != nil {
		if err := writeWorth(w, *r.Worth); err != nil {
			return err
		}
	}
	w.WriteString("      },\n")
	return nil
}

// epName: a stat's upstream proto name, as ep keys it.
var epName = regexp.MustCompile(`^(Stat|PseudoStat)[A-Z][A-Za-z0-9]*$`)

// Check: whether emit can write e: a known metric, its gear and upstream tag, the reference stat at 1, every stat an
// upstream name with a finite EP and stdev, and drift only on those. The run checks its EP before it is emitted, so EP
// it can't write costs the run its ep and nothing else.
func (e EP) Check() error {
	switch e.Metric {
	case "dps", "tmi", "hps":
	default:
		return fmt.Errorf("ep: unknown metric %q", e.Metric)
	}
	if (e.Metric == "hps") != (e.Fit != nil) {
		return fmt.Errorf("ep: metric %q with fit %+v: a healer's, and only a healer's, are fitted", e.Metric, e.Fit)
	}
	if f := e.Fit; f != nil && !(f.Rows > 0 && f.R2 > 0 && f.R2 <= 1 && finite(f.RMSE) && f.RMSE >= 0 && finite(f.PerEP) && f.PerEP > 0) {
		return fmt.Errorf("ep: fit %+v", *f)
	}
	if e.Gear == "" || e.Upstream == "" {
		return fmt.Errorf("ep: no gear (%q) or upstream tag (%q)", e.Gear, e.Upstream)
	}
	if err := checkWeights("ep", e.Values, e.Stdev, e.Reference); err != nil {
		return err
	}
	if t := e.Threat; t != nil {
		if err := checkWeights("ep threat", t.Values, t.Stdev, t.Reference); err != nil {
			return err
		}
	}
	for k, d := range e.Drift {
		if _, ok := e.Values[k]; !ok {
			return fmt.Errorf("ep: drift on %q, which has no EP", k)
		}
		for _, x := range []float64{d.Ours, d.Upstream, d.Pct} {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return fmt.Errorf("ep: drift on %s: %+v", k, d)
			}
		}
	}
	return nil
}

// checkWeights: every stat an upstream name with a finite EP and stdev, and the reference at 1.
func checkWeights(what string, values, stdev map[string]float64, reference string) error {
	if ref, ok := values[reference]; !ok || math.Abs(ref-1) > 1e-9 {
		return fmt.Errorf("%s: reference %q reads %v, want 1", what, reference, values[reference])
	}
	if len(stdev) != len(values) {
		return fmt.Errorf("%s: %d values and %d stdevs", what, len(values), len(stdev))
	}
	for k, v := range values {
		if !epName.MatchString(k) {
			return fmt.Errorf("%s: %q is not an upstream stat name", what, k)
		}
		sd, ok := stdev[k]
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) || math.IsNaN(sd) || math.IsInf(sd, 0) || sd < 0 {
			return fmt.Errorf("%s: %s %v ± %v", what, k, v, stdev[k])
		}
	}
	return nil
}

// writeEP: the spec's stat weights, as ep = { [stat] = EP }, epStdev the same, epGear, epMetric, epReference and
// epUpstream, at 1e-4, and epDrift when any.
func writeEP(w *bytes.Buffer, e EP) error {
	if err := e.Check(); err != nil {
		return err
	}
	table := func(field string, m map[string]float64) {
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		fmt.Fprintf(w, "        %s = {", field)
		for _, k := range names {
			fmt.Fprintf(w, " %s = %s,", k, fine(m[k]))
		}
		w.WriteString(" },\n")
	}
	table("ep", e.Values)
	table("epStdev", e.Stdev)
	fmt.Fprintf(w, "        epGear = %s, epMetric = %s, epReference = %s, epUpstream = %s,\n", str(e.Gear), str(e.Metric),
		str(e.Reference), str(e.Upstream))
	if f := e.Fit; f != nil {
		fmt.Fprintf(w, "        epFit = { rows = %d, r2 = %s, rmse = %s, perEP = %s },\n", f.Rows, fine(f.R2), fine(f.RMSE), fine(f.PerEP))
	}
	if t := e.Threat; t != nil {
		table("epThreat", t.Values)
		table("epThreatStdev", t.Stdev)
		fmt.Fprintf(w, "        epThreatReference = %s,\n", str(t.Reference))
	}
	if len(e.Drift) == 0 {
		return nil
	}
	var drifted []string
	for k := range e.Drift {
		drifted = append(drifted, k)
	}
	sort.Strings(drifted)
	w.WriteString("        epDrift = {")
	for _, k := range drifted {
		d := e.Drift[k]
		fmt.Fprintf(w, " %s = { ours = %s, upstream = %s, pct = %s },", k, fine(d.Ours), fine(d.Upstream), num(d.Pct))
	}
	w.WriteString(" },\n")
	return nil
}

// writeHit: the spec's hit cap, as hit = { pool, base, caps, past, twoHand }.
func writeHit(w *bytes.Buffer, h HitCap) error {
	switch h.Pool {
	case "melee", "ranged", "spell":
	default:
		return fmt.Errorf("hit: unknown pool %q", h.Pool)
	}
	if math.IsNaN(h.Base) || math.IsInf(h.Base, 0) || h.Base < 0 {
		return fmt.Errorf("hit: base %v", h.Base)
	}
	breaks := func(b HitBreaks) (string, error) {
		if len(b.Caps) == 0 || len(b.Past) != len(b.Caps)-1 {
			return "", fmt.Errorf("hit: %d caps and %d past shares", len(b.Caps), len(b.Past))
		}
		var s strings.Builder
		s.WriteString("caps = {")
		for i, c := range b.Caps {
			if i > 0 && c <= b.Caps[i-1] {
				return "", fmt.Errorf("hit: caps %v not ascending", b.Caps)
			}
			fmt.Fprintf(&s, " %s,", fine(c))
		}
		s.WriteString(" }, past = {")
		for _, p := range b.Past {
			if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 {
				return "", fmt.Errorf("hit: past share %v", p)
			}
			fmt.Fprintf(&s, " %s,", fine(p))
		}
		s.WriteString(" }")
		return s.String(), nil
	}
	main, err := breaks(h.HitBreaks)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "        hit = { pool = %s, base = %s, %s", str(h.Pool), fine(h.Base), main)
	if h.TwoHand != nil {
		two, err := breaks(*h.TwoHand)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, ", twoHand = { %s }", two)
	}
	w.WriteString(" },\n")
	return nil
}

// fine: a number at 1e-4, for the hit cap's percents and shares (DPS figures use num's 0.1).
func fine(x float64) string {
	r := math.Round(x*1e4) / 1e4
	if r == 0 {
		r = 0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// writeRows: each slot's top rows, by inventory slot; a tank row under the threat floor is left out and returned
// (search.IsBelowFloor).
func writeRows(w *bytes.Buffer, rows map[string][]search.Row) ([]int, error) {
	bySlot, below, err := rowsBySlot(rows)
	if err != nil {
		return nil, err
	}
	w.WriteString("        slots = {\n")
	for _, inv := range sortedKeys(bySlot) {
		fmt.Fprintf(w, "          [%d] = {", inv)
		writeRowList(w, bySlot[inv])
		w.WriteString(" },\n")
	}
	w.WriteString("        },\n")
	return below, nil
}

// rowsBySlot: rows by inventory slot, every row the search ranked; a tank row under the threat floor is left out and
// returned (search.IsBelowFloor).
func rowsBySlot(rows map[string][]search.Row) (map[int][]search.Row, []int, error) {
	bySlot := map[int][]search.Row{}
	var below []int
	for slot, list := range rows {
		inv, ok := slotOf(slot)
		if !ok {
			return nil, nil, fmt.Errorf("rows: unknown slot %q", slot)
		}
		var kept []search.Row
		for _, row := range list {
			if math.IsInf(row.Delta, 0) || math.IsNaN(row.Delta) {
				return nil, nil, fmt.Errorf("rows: item %d has no DPS difference (%v)", row.ID, row.Delta)
			}
			if search.IsBelowFloor(row.Delta) {
				below = append(below, row.ID)
				continue
			}
			kept = append(kept, row)
		}
		bySlot[inv] = kept
	}
	return bySlot, below, nil
}

// writeRowList: one slot's rows, { item ID, DPS, tie or nil, off hand }, each.
func writeRowList(w *bytes.Buffer, rows []search.Row) {
	for _, row := range rows {
		fmt.Fprintf(w, " { %d, %s", row.ID, num(row.Delta))
		switch {
		case row.Tie:
			w.WriteString(", true")
		case row.OffHand != 0:
			w.WriteString(", nil")
		}
		if row.OffHand != 0 {
			fmt.Fprintf(w, ", %d", row.OffHand)
		}
		w.WriteString(" },")
	}
}

// writeEnchants: each slot's enchant values, by inventory slot, best gain first.
func writeEnchants(w *bytes.Buffer, values map[string][]search.EnchantValue) error {
	bySlot := map[int][]search.EnchantValue{}
	for slot, list := range values {
		inv, ok := slotOf(slot)
		if !ok {
			return fmt.Errorf("enchants: unknown slot %q", slot)
		}
		var simmed []search.EnchantValue
		for _, v := range list {
			if !v.NotSimmed { // not simmed: no row, so Prepped estimates it from weights (spec §10)
				simmed = append(simmed, v)
			}
		}
		if len(simmed) == 0 {
			continue
		}
		list = simmed
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Gain != list[j].Gain {
				return list[i].Gain > list[j].Gain
			}
			return list[i].ID < list[j].ID
		})
		bySlot[inv] = list
	}
	w.WriteString("        enchants = {\n")
	for _, inv := range sortedKeys(bySlot) {
		fmt.Fprintf(w, "          [%d] = {", inv)
		if err := writeEnchantList(w, bySlot[inv]); err != nil {
			return err
		}
		w.WriteString(" },\n")
	}
	w.WriteString("        },\n")
	return nil
}

func writeEnchantList(w *bytes.Buffer, list []search.EnchantValue) error {
	for _, v := range list {
		if math.IsInf(v.Gain, 0) || math.IsNaN(v.Gain) {
			return fmt.Errorf("enchants: enchant %d has no gain (%v)", v.ID, v.Gain)
		}
		fmt.Fprintf(w, " { %d, %s", v.ID, num(v.Gain))
		if v.Tie {
			w.WriteString(", true")
		}
		w.WriteString(" },")
	}
	return nil
}

// writeOtherEnchants: otherEnchants, by kind of weapon; nothing for none.
func writeOtherEnchants(w *bytes.Buffer, others []search.OtherEnchants) error {
	if len(others) == 0 {
		return nil
	}
	w.WriteString("        otherEnchants = {\n")
	for _, o := range others {
		if o.Kind == "" || o.Main == 0 || len(o.Values) == 0 {
			return fmt.Errorf("other enchants: %+v", o)
		}
		fmt.Fprintf(w, "          %s = { main = %d,", o.Kind, o.Main)
		if o.Off != 0 {
			fmt.Fprintf(w, " off = %d,", o.Off)
		}
		w.WriteString(" values = {")
		if err := writeEnchantList(w, o.Values); err != nil {
			return err
		}
		w.WriteString(" } },\n")
	}
	w.WriteString("        },\n")
	return nil
}

// combinations: each filter combination as its filters sorted and joined by "+" ("" for none), sorted.
func combinations(combos [][]string) []string {
	var out []string
	for _, c := range combos {
		c = append([]string(nil), c...)
		sort.Strings(c)
		out = append(out, strings.Join(c, "+"))
	}
	sort.Strings(out)
	return out
}

// set: a best set as { [inventory slot] = item ID, ... }, by slot.
func set(s search.Set) (string, error) {
	slots := map[int]int{}
	for pos, id := range s {
		inv, ok := inventory[pos]
		if !ok {
			return "", fmt.Errorf("best set: unknown position %q", pos)
		}
		slots[inv] = id
	}
	var b bytes.Buffer
	b.WriteString("{ ")
	for _, inv := range sortedKeys(slots) {
		fmt.Fprintf(&b, "[%d] = %d, ", inv, slots[inv])
	}
	b.WriteString("}")
	return b.String(), nil
}

// nearList: near alternatives as { { diff = -1.8, swap = { [3] = 226790, [8] = 226794 } }, }: each one's DPS
// against best and the inventory slots it fills differently (0: emptied), in the order given.
func nearList(best search.Set, near []search.Near) (string, error) {
	var b bytes.Buffer
	b.WriteString("{")
	for _, n := range near {
		if math.IsInf(n.Delta, 0) || math.IsNaN(n.Delta) {
			return "", fmt.Errorf("near: no DPS difference (%v)", n.Delta)
		}
		swap := map[int]int{}
		for pos, id := range search.Swap(best, n.Set) {
			inv, ok := inventory[pos]
			if !ok {
				return "", fmt.Errorf("near: unknown position %q", pos)
			}
			swap[inv] = id
		}
		if len(swap) == 0 {
			return "", fmt.Errorf("near: the best set itself")
		}
		// Never above 0: a near alternative that beats best is a tie inside the noise (a win is a miss, never near).
		fmt.Fprintf(&b, " { diff = %s, swap = {", num(min(n.Delta, 0)))
		for i, inv := range sortedKeys(swap) {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, " [%d] = %d", inv, swap[inv])
		}
		b.WriteString(" } },")
	}
	b.WriteString(" }")
	return b.String(), nil
}

func sortedKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

// num: a DPS figure rounded to 0.1, in its shortest form ("12", "-3.2"), never "-0".
func num(x float64) string {
	r := math.Round(x*10) / 10
	if r == 0 {
		r = 0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// str: a Lua string literal; anything outside printable ASCII is escaped as a decimal byte.
func str(s string) string {
	var b bytes.Buffer
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, "\\%03d", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
