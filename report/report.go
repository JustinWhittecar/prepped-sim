// Package report compares two runs' rankings: a markdown change report for the Prepped PR and a player changelog
// line for the release notes (spec §9).
package report

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/JustinWhittecar/prepped-sim/search"
)

// Provenance: what a run was built from. The first six are the stamp the report prints; the rest are
// fingerprints of the inputs (a commit or a hash), compared to find the cause of a move.
type Provenance struct {
	UpstreamTag   string
	Seed          int64
	GoVersion     string
	RunnerImage   string
	LedgerVersion string
	RunID         string
	ItemData      string // Prepped's candidate export
	Profile       string // the reference profile (the spec map's row)
	Overrides     string
	Consumables   string // Prepped's consumable plan
	Enchants      string // Prepped's allowed enchants
	// Settings: the search's settings; nil in a run.json written before they were recorded.
	Settings *Settings `json:",omitempty"`
}

// Settings: the search settings that change results, so a run compares like-for-like only against a previous run
// with the same ones (and the same upstream tag).
type Settings struct {
	K               int  // candidates tried per slot
	Exhaustive      bool // §5 step 3 ran
	ExhaustiveChunk int  // combinations per chunk race
	ExhaustiveSlots int  // TEST ONLY: slots given a runner-up in step 3; 0: all
}

// Row is one item in a slot's ranking against the best set: search.Row, field for field.
type Row struct {
	ID        int
	Delta     float64
	PairedErr float64
	Tie       bool
}

// Run is one spec, tier and encounter's result. From search: Best = Outcome.Best, Rows = Outcome.Rows (each
// search.Row copied), Names = each search.Candidate's ID -> Name. BestDPS is the best set's absolute figure in Metric,
// Estimated the IDs of candidates missing upstream, WeightRanks their search.Candidate.WeightRank.
type Run struct {
	Spec, Tier, Encounter string
	// Metric: what the figures (BestDPS, every Delta) are: DPS, HPS, or TMI, a tank's score of -TMI; empty: DPS (and
	// every run.json from before the field).
	Metric      string `json:",omitempty"`
	Provenance  Provenance
	Best        map[string]int // set position -> item ID
	BestDPS     float64
	Rows        map[string][]Row // export slot -> ranking
	Names       map[int]string
	Estimated   []int
	WeightRanks map[int]int // estimated item -> its rank by weights in its slot (1 = best)
	// Enchant values (search.EnchantValues), by export slot, best gain first: Row.Delta is the gain against no
	// enchant there. NotSimmed: the enchants that fit but upstream can't model, unraced. EnchantNames: EnchantKey -> name.
	Enchants     map[string][]Row
	NotSimmed    map[string][]int
	EnchantNames map[string]string
	// Near: each filter case's near alternatives to its best set (search step 5b), by case in emit's order.
	Near []Near `json:",omitempty"`
	// Misses: alternatives that beat a case's best set outside the tie group (search step 5b) and were not adopted
	// (the reference keeps its best set): a warning in the report, never shown to players.
	Misses []Near `json:",omitempty"`
	// Raid: the raid case (search.Raid), for the report only; nil when the run had none.
	Raid *Raid `json:",omitempty"`
}

// The metrics a run's figures are in (Run.Metric), as the report writes them.
const (
	DPS = "DPS"
	HPS = "HPS"
	TMI = "TMI"
)

// unit: the run's metric as written.
func (r Run) unit() string {
	if r.Metric == "" {
		return DPS
	}
	return r.Metric
}

// shown: a figure of the search's as the report shows it. The search's figures are higher-is-better, a tank's -TMI; the
// report shows the TMI itself.
func (r Run) shown(x float64) float64 {
	if r.Metric == TMI {
		return -x
	}
	return x
}

// delta: a difference as the report words it: "+4.0 DPS"; a tank's 4 ahead is "-4.0 TMI".
func (r Run) delta(x float64) string { return fmt.Sprintf("%+.1f %s", r.shown(x), r.unit()) }

// Raid is the raid case's result (search.RaidCase): the best set with every raid's loot let in.
type Raid struct {
	Filters string         // its first filter state, as Prepped keys it ("barrow+hyjal+onyxia+profession+pvp")
	Best    map[string]int // set position -> item ID
	BestDPS float64
	Added   int // the raid items Prepped's export added
}

// Near is one near alternative to a filter case's best set (search.Near): for the report only.
type Near struct {
	Case      string         // the case: "reference", or its first filter combination ("reputation+darkmoon")
	Swap      map[string]int // set position -> the item it wears instead of the case's best (0: emptied)
	Delta     float64        // its figure against the case's best set
	PairedErr float64
	SetID     int    `json:",omitempty"` // the item set it completes (0: one of step 3's combinations)
	SetName   string `json:",omitempty"`
	Pieces    int    `json:",omitempty"` // how many of the set's pieces it wears
}

// Shown: the rows a player sees per slot, the top by weights (spec §10). Estimated items ranked below it are only
// counted in the report; one with no rank is listed.
const Shown = 15

// Diff: the change report from old to new, and the player changelog: a line per run whose picks moved, naming the
// spec, and its tier and encounter too when the spec has more than one run ("" when no pick moved).
func Diff(old, new []Run) (markdown, changelog string) {
	var md strings.Builder
	var log []string
	encounters := map[string]int{}
	for _, n := range new {
		encounters[n.Spec]++
	}
	for _, n := range new {
		lines := section(&md, old, n)
		if len(lines) > 0 {
			who := n.Spec
			if encounters[n.Spec] > 1 {
				who += fmt.Sprintf(" (%s, %s)", n.Tier, n.Encounter)
			}
			log = append(log, fmt.Sprintf("%s: %s", who, strings.Join(lines, "; ")))
		}
	}
	return md.String(), strings.Join(log, "\n")
}

// section: n's part of the report, against its previous run in old; returns the moves players are told about.
func section(md *strings.Builder, old []Run, n Run) (changelog []string) {
	o, ok := find(old, n)
	fmt.Fprintf(md, "## %s, %s, %s\n\n", n.Spec, n.Tier, n.Encounter)
	if ok {
		unlike(md, o.Provenance, n.Provenance)
	}
	stamp(md, o.Provenance, n.Provenance)
	if n.Metric == TMI {
		md.WriteString("TMI: lower is better.\n\n")
	}
	if !ok {
		md.WriteString("First run: no previous rankings to compare.\n")
	}
	var ms []move
	if ok {
		ms = moves(o, n)
	}
	if ok && len(ms) == 0 {
		md.WriteString("No picks moved.\n")
	}
	for _, m := range ms {
		what := fmt.Sprintf("%s replaces %s", n.names(m.to), o.names(m.from))
		amount := fmt.Sprintf("%s not ranked in the new run", o.name(m.from[0]))
		if m.ranked {
			amount = fmt.Sprintf("%s (%+.1f%%)", n.delta(m.gain), n.shown(m.percent))
		}
		if m.tie {
			amount += ", ≈ within the noise"
		}
		fmt.Fprintf(md, "- %s: %s; cause: %s\n", what, amount, cause(o.Provenance, n.Provenance))
		switch {
		case m.tie:
			continue // players see both as "≈ BiS"
		case m.ranked:
			what += fmt.Sprintf(" (+%.1f%%)", m.percent)
		}
		changelog = append(changelog, what)
	}
	if len(n.Estimated) > 0 {
		var items []string
		lower := 0
		for _, id := range n.Estimated {
			switch name, ok := n.Names[id]; {
			case n.WeightRanks[id] > Shown:
				lower++
			case ok:
				items = append(items, fmt.Sprintf("%s (%d)", name, id))
			default:
				items = append(items, n.name(id))
			}
		}
		list := strings.Join(items, ", ")
		if lower > 0 {
			list = strings.TrimPrefix(fmt.Sprintf("%s; +%d more lower-ranked items", list, lower), "; ")
		}
		fmt.Fprintf(md, "\nEstimated (missing upstream, or a trinket effect it has no code for): %s\n", list)
	}
	enchantSection(md, o, ok, n)
	raidSection(md, n)
	nearSection(md, n)
	md.WriteString("\n")
	return changelog
}

// raidSection: the raid case's best set where it differs from the reference's, and its figure against it. For the
// report only: the case is in the data file, and the addon ranks raid items by weights.
func raidSection(md *strings.Builder, n Run) {
	if n.Raid == nil {
		return
	}
	r := n.Raid
	fmt.Fprintf(md, "\n### Raid case (%s)\n\n", r.Filters)
	fmt.Fprintf(md, "Best set with the raids' loot (%d items) let in: %.1f %s, %+.1f against the reference's.\n", r.Added,
		n.shown(r.BestDPS), n.unit(), n.shown(r.BestDPS-n.BestDPS))
	var swaps []string
	for _, pos := range slices.Sorted(maps.Keys(r.Best)) {
		if id := r.Best[pos]; n.Best[pos] != id {
			swaps = append(swaps, fmt.Sprintf("- %s: %s (reference: %s)\n", pos, n.name(id), n.name(n.Best[pos])))
		}
	}
	for _, pos := range slices.Sorted(maps.Keys(n.Best)) {
		if _, ok := r.Best[pos]; !ok {
			swaps = append(swaps, fmt.Sprintf("- %s: empty (reference: %s)\n", pos, n.name(n.Best[pos])))
		}
	}
	if len(swaps) == 0 {
		md.WriteString("Same items as the reference's best set.\n")
	}
	md.WriteString("\n")
	for _, s := range swaps {
		md.WriteString(s)
	}
}

// nearSection: a line per near alternative: the case, what it swaps in, its figure against the case's best set, and
// the item set it completes.
func nearSection(md *strings.Builder, n Run) {
	if len(n.Misses) > 0 {
		md.WriteString("\n**Warning: the search missed a better set.** These alternatives beat the case's best set outside the " +
			"tie group; the reference keeps its best set (its rows are raced against it):\n\n")
		for _, a := range n.Misses {
			n.nearLine(md, a)
		}
	}
	if len(n.Near) == 0 {
		return
	}
	fmt.Fprintf(md, "\n### Near alternatives (within %g%% of the best set's %s)\n\n", 100*search.NearShare, n.unit())
	for _, a := range n.Near {
		n.nearLine(md, a)
	}
}

// nearLine: one alternative: the case, what it swaps in, its figure against the case's best set, the item set.
func (n Run) nearLine(md *strings.Builder, a Near) {
	var items []string
	for _, pos := range slices.Sorted(maps.Keys(a.Swap)) {
		what := "empty"
		if id := a.Swap[pos]; id != 0 {
			what = n.name(id)
		}
		items = append(items, fmt.Sprintf("%s (%s)", what, pos))
	}
	fmt.Fprintf(md, "- %s: %s: %s ± %.1f", a.Case, strings.Join(items, ", "), n.delta(a.Delta), a.PairedErr)
	if a.SetID != 0 {
		name := a.SetName
		if name == "" {
			name = fmt.Sprintf("set %d", a.SetID)
		}
		fmt.Fprintf(md, "; completes %s (%d pieces)", name, a.Pieces)
	}
	md.WriteString("\n")
}

// enchantSection: n's enchant values against o's (when ok), and the enchants not simmed. For the report only: the
// Enchants tab shows the values, and a player's enchant to-do follows them.
func enchantSection(md *strings.Builder, o Run, ok bool, n Run) {
	if len(n.Enchants) == 0 && len(n.NotSimmed) == 0 {
		return
	}
	md.WriteString("\n### Enchant values\n\n")
	switch {
	case !ok:
	case len(o.Enchants) == 0:
		md.WriteString("First enchant values: none in the previous run to compare.\n")
	default:
		lines := enchantChanges(o, n)
		for _, l := range lines {
			fmt.Fprintf(md, "- %s\n", l)
		}
		if len(lines) == 0 {
			md.WriteString("No enchant values moved.\n")
		}
	}
	if len(n.NotSimmed) > 0 {
		var slots []string
		for _, slot := range slices.Sorted(maps.Keys(n.NotSimmed)) {
			var names []string
			for _, id := range n.NotSimmed[slot] {
				names = append(names, n.enchantName(slot, id))
			}
			slots = append(slots, slot+" "+strings.Join(names, ", "))
		}
		fmt.Fprintf(md, "\nEnchants not simmed (upstream can't model them; Prepped estimates them from weights): %s\n",
			strings.Join(slots, "; "))
	}
}

// enchantChanges: per export slot, in slot order: a new top enchant, then enchants new to the slot, enchants gone
// from it, and gains that moved past the tie rule (max(TieSE x the larger paired SE, MinWin)). A new top whose gain
// is within that rule of the old top's in both runs is a flip in the noise, not a change.
func enchantChanges(o, n Run) []string {
	var out []string
	slots := map[string]bool{}
	for s := range o.Enchants {
		slots[s] = true
	}
	for s := range n.Enchants {
		slots[s] = true
	}
	for _, slot := range slices.Sorted(maps.Keys(slots)) {
		was, now := o.Enchants[slot], n.Enchants[slot]
		if len(was) > 0 && len(now) > 0 && was[0].ID != now[0].ID {
			top, oldTop := now[0], was[0]
			oldNow, valued := row(now, oldTop.ID)
			topThen, rankedThen := row(was, top.ID)
			noiseNow := valued && within(top, oldNow)
			if !(noiseNow && rankedThen && within(oldTop, topThen)) {
				l := fmt.Sprintf("%s: top enchant %s %s replaces %s", slot, n.enchantName(slot, top.ID), n.gain(top), o.enchantName(slot, oldTop.ID))
				if valued {
					l += ", now " + n.gain(oldNow)
				} else {
					l += ", not valued in the new run"
				}
				if noiseNow {
					l += ", ≈ within the noise"
				}
				out = append(out, l)
			}
		}
		for _, r := range now {
			if _, ok := row(was, r.ID); !ok {
				out = append(out, fmt.Sprintf("%s: new %s %s", slot, n.enchantName(slot, r.ID), n.gain(r)))
			}
		}
		for _, r := range was {
			if _, ok := row(now, r.ID); !ok {
				out = append(out, fmt.Sprintf("%s: removed %s, was %s", slot, o.enchantName(slot, r.ID), n.gain(r)))
			}
		}
		for _, r := range now {
			if before, ok := row(was, r.ID); ok && !within(r, before) {
				out = append(out, fmt.Sprintf("%s: %s %+.1f → %s", slot, n.enchantName(slot, r.ID), n.shown(before.Delta), n.delta(r.Delta)))
			}
		}
	}
	return out
}

// within: whether two gains are inside the tie rule of each other, at the larger paired SE.
func within(a, b Row) bool {
	return math.Abs(a.Delta-b.Delta) <= max(search.TieSE*max(a.PairedErr, b.PairedErr), search.MinWin)
}

// gain: an enchant's gain as the report words it, "+6.0 DPS", "≈ +0.1 DPS" for a tie with no enchant.
func (r Run) gain(e Row) string {
	if e.Tie {
		return "≈ " + r.delta(e.Delta)
	}
	return r.delta(e.Delta)
}

// EnchantKey: how EnchantNames keys an enchant: its export slot and effect ID, since one ID can be several slots'
// enchants, each with its own name (prepped-sim#16).
func EnchantKey(slot string, id int) string { return fmt.Sprintf("%s %d", slot, id) }

func (r Run) enchantName(slot string, id int) string {
	n, ok := r.EnchantNames[EnchantKey(slot, id)]
	if !ok {
		n, ok = r.EnchantNames[strconv.Itoa(id)] // a run.json from before the names were kept by slot
	}
	if ok {
		return fmt.Sprintf("%s (%d)", n, id)
	}
	return fmt.Sprintf("enchant %d", id)
}

// stamp: both runs' provenance as a table.
func stamp(md *strings.Builder, o, n Provenance) {
	md.WriteString("| | Old | New |\n|---|---|---|\n")
	for _, f := range []struct{ name, was, now string }{
		{"Upstream tag", o.UpstreamTag, n.UpstreamTag},
		{"Seed", fmt.Sprint(o.Seed), fmt.Sprint(n.Seed)},
		{"Go version", o.GoVersion, n.GoVersion},
		{"Runner image", o.RunnerImage, n.RunnerImage},
		{"Ledger version", o.LedgerVersion, n.LedgerVersion},
		{"Run ID", o.RunID, n.RunID},
		{"Prepped item data", o.ItemData, n.ItemData},
		{"Reference profile", o.Profile, n.Profile},
		{"Overrides", o.Overrides, n.Overrides},
		{"Consumable plan", o.Consumables, n.Consumables},
		{"Allowed enchants", o.Enchants, n.Enchants},
	} {
		fmt.Fprintf(md, "| %s | %s | %s |\n", f.name, f.was, f.now)
	}
	was, now := o.Settings.fields(), n.Settings.fields()
	for i := range now {
		fmt.Fprintf(md, "| %s | %s | %s |\n", now[i].name, was[i].value, now[i].value)
	}
	md.WriteString("\n")
}

type field struct{ name, value string }

// fields: the settings as the report shows them, in order; "not recorded" for a run.json without them.
func (s *Settings) fields() []field {
	if s == nil {
		return []field{{"K", "not recorded"}, {"Exhaustive", "not recorded"}, {"Exhaustive chunk", "not recorded"},
			{"Exhaustive slots", "not recorded"}}
	}
	yes, slots := "no", "all"
	if s.Exhaustive {
		yes = "yes"
	}
	if s.ExhaustiveSlots != 0 {
		slots = fmt.Sprint(s.ExhaustiveSlots)
	}
	return []field{{"K", fmt.Sprint(s.K)}, {"Exhaustive", yes}, {"Exhaustive chunk", fmt.Sprint(s.ExhaustiveChunk)},
		{"Exhaustive slots", slots}}
}

// unlike: a warning, at the top of the section, when the previous run is not like-for-like: a different upstream tag
// or search settings, or settings it did not record.
func unlike(md *strings.Builder, o, n Provenance) {
	var diffs []string
	if o.UpstreamTag != n.UpstreamTag {
		diffs = append(diffs, fmt.Sprintf("upstream tag %s → %s", o.UpstreamTag, n.UpstreamTag))
	}
	var what string
	switch {
	case o.Settings == nil:
		what = "the previous run did not record its search settings (K, exhaustive, chunk, slots)"
		if len(diffs) > 0 {
			what += ", and differs in " + strings.Join(diffs, ", ")
		}
	default:
		was, now := o.Settings.fields(), n.Settings.fields()
		for i := range now {
			if was[i].value != now[i].value {
				name := now[i].name
				if name != "K" {
					name = strings.ToLower(name)
				}
				diffs = append(diffs, fmt.Sprintf("%s %s → %s", name, was[i].value, now[i].value))
			}
		}
		if len(diffs) == 0 {
			return
		}
		what = "the previous run differs in " + strings.Join(diffs, ", ")
	}
	fmt.Fprintf(md, "> [!WARNING]\n> Not like-for-like: %s. A move below may come from these.\n\n", what)
}

// cause: the inputs that differ between two runs, any of which may have moved a pick; "unknown" if none do. The
// seed, Go version, runner image and run ID are left out: they don't change results (spec §2).
func cause(o, n Provenance) string {
	inputs := []struct{ name, was, now string }{
		{"upstream tag", o.UpstreamTag, n.UpstreamTag},
		{"Prepped item data", o.ItemData, n.ItemData},
		{"reference profile", o.Profile, n.Profile},
		{"overrides", o.Overrides, n.Overrides},
		{"ledger", o.LedgerVersion, n.LedgerVersion},
		{"consumable plan", o.Consumables, n.Consumables},
		{"allowed enchants", o.Enchants, n.Enchants},
	}
	var out []string
	for _, in := range inputs {
		if in.was != in.now {
			out = append(out, fmt.Sprintf("%s %s → %s", in.name, in.was, in.now))
		}
	}
	if len(out) == 0 {
		return "unknown"
	}
	return strings.Join(out, ", or ")
}

// find: the run in runs for r's spec, tier and encounter.
func find(runs []Run, r Run) (Run, bool) {
	for _, o := range runs {
		if o.Spec == r.Spec && o.Tier == r.Tier && o.Encounter == r.Encounter {
			return o, true
		}
	}
	return Run{}, false
}

// move: a pick that changed between the runs, and how far the old pick now races behind the new best set.
type move struct {
	from, to      []int // more than one for a weapon setup: main hand, then off hand
	gain, percent float64
	ranked        bool // the new run ranked the old pick, so gain is measured
	tie           bool // the new run ties the old pick with the new one
}

// moves: in each export slot, each item the new set wears that the old didn't, against one the old set wore that
// the new doesn't, in slot order. A ring or trinket pair compares as a pair, whichever positions its items fill.
func moves(o, n Run) []move {
	was, now := bySlot(o.Best), bySlot(n.Best)
	var slots []string
	for s := range now {
		slots = append(slots, s)
	}
	sort.Strings(slots)
	var out []move
	add := func(s string, from, to []int) {
		before, _ := row(o.Rows[s], to[0])
		after, ranked := row(n.Rows[s], from[0])
		if before.Tie && after.Tie {
			return // within the noise both times: the two items tie, whichever is worn
		}
		m := move{from: from, to: to, gain: -after.Delta, ranked: ranked, tie: after.Tie}
		m.percent = 100 * m.gain / math.Abs(n.BestDPS)
		out = append(out, m)
	}
	weapons := func(set map[string]int) []int {
		ids := []int{set["main hand"]}
		if id, ok := set["off hand"]; ok {
			ids = append(ids, id)
		}
		return ids
	}
	// A main hand row is a whole weapon setup, so a new main hand moves the off hand with it.
	newMain := o.Best["main hand"] != n.Best["main hand"]
	for _, s := range slots {
		if newMain && (s == "main hand" || s == "off hand") {
			if s == "main hand" {
				add(s, weapons(o.Best), weapons(n.Best))
			}
			continue
		}
		left, came := without(was[s], now[s]), without(now[s], was[s])
		for i := range min(len(left), len(came)) {
			add(s, []int{left[i]}, []int{came[i]})
		}
	}
	return out
}

// bySlot: the set's items by export slot ("finger 1" and "finger 2" are "finger"), lowest ID first.
func bySlot(set map[string]int) map[string][]int {
	out := map[string][]int{}
	for p, id := range set {
		s := strings.TrimSuffix(strings.TrimSuffix(p, " 1"), " 2")
		out[s] = append(out[s], id)
	}
	for _, ids := range out {
		sort.Ints(ids)
	}
	return out
}

// without: the items of a not in b.
func without(a, b []int) []int {
	var out []int
	for _, id := range a {
		if !slices.Contains(b, id) {
			out = append(out, id)
		}
	}
	return out
}

// row: id's row in a slot's ranking.
func row(rows []Row, id int) (Row, bool) {
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return Row{}, false
}

// names: the items' names joined, "Mace + Dagger".
func (r Run) names(ids []int) string {
	var out []string
	for _, id := range ids {
		out = append(out, r.name(id))
	}
	return strings.Join(out, " + ")
}

func (r Run) name(id int) string {
	if n, ok := r.Names[id]; ok {
		return n
	}
	return fmt.Sprintf("item %d", id)
}
