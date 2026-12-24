package heal

import (
	"math"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core/proto"
)

// fitRows: n rows a slot in three slots, each item's delta its stats' worth (heal 0.2, Intellect 0.5, Spirit 0 HPS a
// point) over its slot's best, plus noise; and the item stats they came from.
func fitRows(n int, noise float64) (map[string][]search.Row, func(int) (map[proto.Stat]float64, bool)) {
	rows, stats := map[string][]search.Row{}, map[int]map[proto.Stat]float64{}
	id := 0
	for s, slot := range []string{"head", "chest", "finger"} {
		for i := range n {
			id++
			st := map[proto.Stat]float64{proto.Stat_StatHealingPower: float64(10 + (i*7)%23), proto.Stat_StatIntellect: float64((i * 5) % 17),
				proto.Stat_StatSpirit: float64((i * 11) % 13), proto.Stat_StatStamina: float64(i)}
			stats[id] = st
			d := 0.2*st[proto.Stat_StatHealingPower] + 0.5*st[proto.Stat_StatIntellect] - float64(10+20*s)
			rows[slot] = append(rows[slot], search.Row{ID: id, Delta: d + noise*math.Sin(float64(id*id))})
		}
	}
	return rows, func(id int) (map[proto.Stat]float64, bool) { return stats[id], stats[id] != nil }
}

func TestWeightsComeBackFromTheRowsTheyMade(t *testing.T) {
	rows, stats := fitRows(20, 0.1)
	// Rows that say nothing about a stat: a weapon setup, a trinket, and an item whose effect stats can't state.
	rows["main hand"] = []search.Row{{ID: 1, Delta: 500}, {ID: 2, Delta: -500}}
	rows["trinket"] = []search.Row{{ID: 3, Delta: 500}, {ID: 4, Delta: -500}}
	rows["head"] = append(rows["head"], search.Row{ID: 999, Delta: 500})
	w, err := FitWeights(rows, stats)
	if err != nil {
		t.Fatal(err)
	}
	near := func(what string, got, want, tol float64) {
		if math.Abs(got-want) > tol {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	near("HPS per healing power", w.PerHeal, 0.2, 0.01)
	near("Intellect", w.Values["StatIntellect"], 2.5, 0.1)
	near("Spirit", w.Values["StatSpirit"], 0, 3*w.SE["StatSpirit"])
	if w.Values["StatHealingPower"] != 1 || w.Rows != 60 || w.R2 < 0.98 || w.RMSE > 0.2 || len(w.SE) != len(w.Values) {
		t.Errorf("%+v", w)
	}
	if _, ok := w.Values["StatMP5"]; ok {
		t.Error("a weight for a stat no item had")
	}
	if _, ok := w.Values["StatStamina"]; ok {
		t.Error("a weight for a stat that heals nothing")
	}
	// The same rows in another order: the same weights.
	for _, rs := range rows {
		for i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {
			rs[i], rs[j] = rs[j], rs[i]
		}
	}
	again, err := FitWeights(rows, stats)
	if err != nil || math.Abs(again.R2-w.R2) > 1e-9 || math.Abs(again.PerHeal-w.PerHeal) > 1e-9 {
		t.Errorf("reordered rows: %+v (%v), want %+v", again, err, w)
	}
}

func TestNoWeightsFromRowsTheyDoNotExplain(t *testing.T) {
	rows, stats := fitRows(20, 40)
	if w, err := FitWeights(rows, stats); err == nil {
		t.Errorf("noise fitted: %+v", w)
	}
	few, stats := fitRows(6, 0)
	if w, err := FitWeights(few, stats); err == nil || !strings.Contains(err.Error(), "rows") {
		t.Errorf("18 rows fitted: %+v (%v)", w, err)
	}
	if _, err := FitWeights(nil, stats); err == nil {
		t.Error("no rows fitted")
	}
	// Healing power worth nothing: there is no reference to weigh the rest over.
	rows, stats = fitRows(20, 0.1)
	for _, rs := range rows {
		for i := range rs {
			s, _ := stats(rs[i].ID)
			rs[i].Delta -= 0.2 * s[proto.Stat_StatHealingPower]
		}
	}
	if w, err := FitWeights(rows, stats); err == nil {
		t.Errorf("worthless healing power: %+v", w)
	}
}
