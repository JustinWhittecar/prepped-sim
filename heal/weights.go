package heal

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// weighed: the stats a healer's weights are fitted for, healing power (the reference) first. The others upstream puts
// on gear heal nothing in the model.
var weighed = []proto.Stat{proto.Stat_StatHealingPower, proto.Stat_StatIntellect, proto.Stat_StatSpirit,
	proto.Stat_StatMP5, proto.Stat_StatCritRating, proto.Stat_StatHasteRating}

const (
	// minRows: fewer plain items than this fit nothing.
	minRows = 40
	// minWith: a stat fewer items than this have gets no weight.
	minWith = 8
	// minR2: weights that explain less of the held-out rows than this are no weights.
	minR2 = 0.25
	folds = 5
)

// Weights: a healer's stat weights fitted to a run's own ranked rows (FitWeights).
type Weights struct {
	Values map[string]float64 // by upstream proto name, over healing power (which reads 1)
	SE     map[string]float64 // each value's standard error
	// PerHeal: effective HPS a point of healing power adds, so a row's HPS over it is in Values' points.
	PerHeal float64
	Rows    int // items fitted
	// R2: the share of the differences within a slot that weights fitted without an item predict for it, and RMSE: how far
	// they miss, in HPS.
	R2, RMSE float64
}

type fitRow struct {
	id    int
	slot  int
	x     []float64
	delta float64
}

// FitWeights: the stat weights that best explain rows, a run's ranking of each slot (HPS against the best set): least squares
// over the plain-stat items, with a level of its own for each slot. Upstream's StatWeights can't make a healer's (HPS
// there is raw healing, prepped#99): these are in the model's own measure, at no sim. stats: an item's, false for one
// that stats alone don't describe (PlainStats). Weapon setups and trinkets are left out. An error when the rows are too
// few, healing power has no worth in them, or the weights don't predict rows held out of the fit.
func FitWeights(rows map[string][]search.Row, stats func(id int) (map[proto.Stat]float64, bool)) (Weights, error) {
	var all []fitRow
	slots := 0
	for _, slot := range slices.Sorted(maps.Keys(rows)) {
		if slot == "main hand" || slot == "trinket" {
			continue
		}
		var list []fitRow
		for _, r := range rows[slot] {
			if s, ok := stats(r.ID); ok {
				x := make([]float64, len(weighed))
				for i, k := range weighed {
					x[i] = s[k]
				}
				list = append(list, fitRow{r.ID, slots, x, r.Delta})
			}
		}
		if len(list) > folds { // each fold leaves some to set the slot's level
			slices.SortFunc(list, func(a, b fitRow) int { return a.id - b.id })
			all = append(all, list...)
			slots++
		}
	}
	if len(all) < minRows {
		return Weights{}, fmt.Errorf("%d plain-stat rows, need %d", len(all), minRows)
	}
	var names []string
	var use []int
	for i, k := range weighed {
		n := 0
		for _, r := range all {
			if r.x[i] != 0 {
				n++
			}
		}
		if n >= minWith {
			use, names = append(use, i), append(names, k.String())
		} else if i == 0 {
			return Weights{}, fmt.Errorf("%d rows with healing power, need %d", n, minWith)
		}
	}
	for i := range all {
		x := make([]float64, len(use))
		for j, u := range use {
			x[j] = all[i].x[u]
		}
		all[i].x = x
	}
	f, err := leastSquares(all, slots)
	if err != nil {
		return Weights{}, err
	}
	ref, refSE := f.w[0], math.Sqrt(f.cov[0][0])
	if !(ref > search.TieSE*refSE) {
		return Weights{}, fmt.Errorf("healing power is worth %.4f ± %.4f HPS a point", ref, refSE)
	}
	out := Weights{Values: map[string]float64{}, SE: map[string]float64{}, PerHeal: ref, Rows: len(all)}
	for i, k := range names {
		v := f.w[i] / ref
		out.Values[k] = v
		out.SE[k] = math.Sqrt(max(0, f.cov[i][i]-2*v*f.cov[i][0]+v*v*f.cov[0][0])) / ref // of a ratio, to first order
	}
	out.Values[names[0]], out.SE[names[0]] = 1, 0

	var miss, spread float64
	level := f.levels(all, slots, make([]float64, len(use)))
	for k := range folds {
		var in, held []fitRow
		for i, r := range all {
			if i%folds == k {
				held = append(held, r)
			} else {
				in = append(in, r)
			}
		}
		g, err := leastSquares(in, slots)
		if err != nil {
			return Weights{}, err
		}
		at := g.levels(in, slots, g.w)
		for _, r := range held {
			d := r.delta - at[r.slot] - dot(g.w, r.x)
			miss += d * d
			e := r.delta - level[r.slot]
			spread += e * e
		}
	}
	out.RMSE = math.Sqrt(miss / float64(len(all)))
	if spread > 0 {
		out.R2 = 1 - miss/spread
	}
	if !(out.R2 >= minR2) {
		return Weights{}, fmt.Errorf("the weights predict %.0f%% of the differences between %d items held out of the fit, need %.0f%%",
			100*out.R2, len(all), 100*minR2)
	}
	return out, nil
}

type fit struct {
	w   []float64
	cov [][]float64
}

// levels: each slot's mean delta beyond what weights w say.
func (fit) levels(rows []fitRow, slots int, w []float64) []float64 {
	sum, n := make([]float64, slots), make([]float64, slots)
	for _, r := range rows {
		sum[r.slot] += r.delta - dot(w, r.x)
		n[r.slot]++
	}
	for i := range sum {
		sum[i] /= max(1, n[i])
	}
	return sum
}

// leastSquares: delta = the slot's level + w·x, each slot's level taken out by centering its rows.
func leastSquares(rows []fitRow, slots int) (fit, error) {
	k := len(rows[0].x)
	mean, n := make([][]float64, slots), make([]float64, slots)
	for i := range mean {
		mean[i] = make([]float64, k+1)
	}
	for _, r := range rows {
		for j, v := range r.x {
			mean[r.slot][j] += v
		}
		mean[r.slot][k] += r.delta
		n[r.slot]++
	}
	// a: the normal equations, with the identity beside them, which elimination turns into their inverse.
	a := make([][]float64, k)
	for i := range a {
		a[i] = make([]float64, 2*k)
		a[i][k+i] = 1
	}
	b := make([]float64, k)
	center := func(r fitRow) ([]float64, float64) {
		x := make([]float64, k)
		for j := range x {
			x[j] = r.x[j] - mean[r.slot][j]/n[r.slot]
		}
		return x, r.delta - mean[r.slot][k]/n[r.slot]
	}
	for _, r := range rows {
		x, y := center(r)
		for i := range k {
			for j := range k {
				a[i][j] += x[i] * x[j]
			}
			b[i] += x[i] * y
		}
	}
	scale := 0.0
	for i := range k {
		scale = max(scale, a[i][i])
	}
	for c := range k {
		p := c
		for i := c + 1; i < k; i++ {
			if math.Abs(a[i][c]) > math.Abs(a[p][c]) {
				p = i
			}
		}
		if math.Abs(a[p][c]) <= 1e-9*scale {
			return fit{}, fmt.Errorf("the rows can't tell %d stats apart", k)
		}
		a[c], a[p] = a[p], a[c]
		d := a[c][c]
		for j := range a[c] {
			a[c][j] /= d
		}
		for i := range k {
			if i != c {
				m := a[i][c]
				for j := range a[i] {
					a[i][j] -= m * a[c][j]
				}
			}
		}
	}
	f := fit{w: make([]float64, k), cov: make([][]float64, k)}
	for i := range k {
		f.w[i] = dot(a[i][k:], b)
	}
	left, free := 0.0, float64(len(rows)-slots-k)
	if free < 1 {
		return fit{}, fmt.Errorf("%d rows for %d stats in %d slots", len(rows), k, slots)
	}
	for _, r := range rows {
		x, y := center(r)
		d := y - dot(f.w, x)
		left += d * d
	}
	for i := range k {
		f.cov[i] = make([]float64, k)
		for j := range k {
			f.cov[i][j] = a[i][k+j] * left / free
		}
	}
	return f, nil
}

func dot(a, b []float64) float64 {
	t := 0.0
	for i := range a {
		t += a[i] * b[i]
	}
	return t
}

// PlainStats: an item's weighed stats, if they are all it does for a healer: no effect upstream has code for, no
// percentages of its own, and no set whose bonus it might make or break.
func PlainStats(id int) (map[proto.Stat]float64, bool) {
	it := core.GetItemByID(int32(id))
	if it == nil || it.SetID != 0 || core.HasItemEffect(int32(id)) ||
		slices.ContainsFunc(it.PseudoStats, func(v float64) bool { return v != 0 }) {
		return nil, false
	}
	out := map[proto.Stat]float64{}
	for k, v := range it.ScalingOptions[0].GetStats() {
		out[proto.Stat(k)] = v
	}
	return out, true
}
