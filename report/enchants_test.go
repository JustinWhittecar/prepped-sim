package report_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/report"
)

// enchanted: run with hands enchant values (Row.Delta is the gain against no enchant), named.
func enchanted(hands []report.Row) report.Run {
	r := run(101, []report.Row{{ID: 101, Tie: true}})
	r.Enchants = map[string][]report.Row{"hands": hands}
	r.EnchantNames = map[string]string{"hands 1": "Agility", "hands 2": "Strength", "hands 3": "Threat", "hands 4": "Minor Haste"}
	return r
}

func contains(t *testing.T, md string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(md, w) {
			t.Errorf("want %q in\n%s", w, md)
		}
	}
}

func lacks(t *testing.T, md string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(md, w) {
			t.Errorf("don't want %q in\n%s", w, md)
		}
	}
}

func TestANewTopEnchantIsReported(t *testing.T) {
	// Old: Agility 6 tops Strength 3. New: Strength 9 tops Agility 6 by 3, outside 3 x 0.5.
	old := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 2, Delta: 3, PairedErr: 0.5}})
	next := enchanted([]report.Row{{ID: 2, Delta: 9, PairedErr: 0.5}, {ID: 1, Delta: 6, PairedErr: 0.5}})

	md, changelog := report.Diff([]report.Run{old}, []report.Run{next})

	contains(t, md, "### Enchant values\n",
		"- hands: top enchant Strength (2) +9.0 DPS replaces Agility (1), now +6.0 DPS\n",
		"- hands: Strength (2) +3.0 → +9.0 DPS\n")
	lacks(t, md, "Agility (1) +6.0 → +6.0")
	if changelog != "" {
		t.Errorf("changelog = %q: enchant values are for the report only", changelog)
	}
}

func TestATopEnchantFlipInsideTheNoiseBothTimesIsNotAChange(t *testing.T) {
	// Agility and Strength 0.5 apart both times, inside 3 x 0.5: a flip in the noise.
	old := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 2, Delta: 5.5, PairedErr: 0.5}})
	next := enchanted([]report.Row{{ID: 2, Delta: 6, PairedErr: 0.5}, {ID: 1, Delta: 5.6, PairedErr: 0.5}})

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	lacks(t, md, "top enchant")
	contains(t, md, "No enchant values moved.\n")
}

func TestATopEnchantInsideTheNoiseNowIsMarked(t *testing.T) {
	// Old: Agility led by 3, outside the noise; new: Strength leads by 0.5, inside it.
	old := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 2, Delta: 3, PairedErr: 0.5}})
	next := enchanted([]report.Row{{ID: 2, Delta: 6, PairedErr: 0.5}, {ID: 1, Delta: 5.5, PairedErr: 0.5}})

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	contains(t, md, "- hands: top enchant Strength (2) +6.0 DPS replaces Agility (1), now +5.5 DPS, ≈ within the noise\n")
}

func TestNewAndRemovedEnchantsAreListed(t *testing.T) {
	old := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 3, Delta: 0.1, PairedErr: 0.5, Tie: true}})
	next := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 4, Delta: 2, PairedErr: 0.5}})
	old.Enchants["back"] = []report.Row{{ID: 9, Delta: 1, PairedErr: 0.1}}

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	contains(t, md, "- hands: new Minor Haste (4) +2.0 DPS\n", "- hands: removed Threat (3), was ≈ +0.1 DPS\n",
		"- back: removed enchant 9, was +1.0 DPS\n")
	lacks(t, md, "top enchant", "No enchant values moved.")
}

func TestOnlyAGainChangeBeyondTheTieRuleIsListed(t *testing.T) {
	// Paired error 0.5 (the larger of the two): a change counts past 1.5. Agility +1.4 doesn't; Threat +1.6 does.
	old := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}, {ID: 3, Delta: 1, PairedErr: 0.2}})
	next := enchanted([]report.Row{{ID: 1, Delta: 7.4, PairedErr: 0.3}, {ID: 3, Delta: 2.6, PairedErr: 0.5}})

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	contains(t, md, "- hands: Threat (3) +1.0 → +2.6 DPS\n")
	lacks(t, md, "Agility (1) +6.0 →")
}

func TestFirstEnchantValuesHaveNothingToCompare(t *testing.T) {
	old := run(101, []report.Row{{ID: 101, Tie: true}}) // a run from before enchant values
	next := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}})

	md, _ := report.Diff([]report.Run{old}, []report.Run{next})

	contains(t, md, "First enchant values: none in the previous run to compare.\n")
	lacks(t, md, "new Agility")
}

func TestEnchantsUpstreamCannotModelAreListedAsNotSimmed(t *testing.T) {
	r := enchanted([]report.Row{{ID: 1, Delta: 6, PairedErr: 0.5}})
	r.NotSimmed = map[string][]int{"main hand": {912, 1899}, "hands": {909}}
	r.EnchantNames["main hand 912"], r.EnchantNames["hands 909"] = "Demonslaying", "Advanced Herbalism"

	md, _ := report.Diff(nil, []report.Run{r})

	contains(t, md, "Enchants not simmed (upstream can't model them; Prepped estimates them from weights): "+
		"hands Advanced Herbalism (909); main hand Demonslaying (912), enchant 1899\n")
}

func TestARunWithoutEnchantValuesHasNoEnchantSection(t *testing.T) {
	r := run(101, []report.Row{{ID: 101, Tie: true}})
	md, _ := report.Diff([]report.Run{r}, []report.Run{r})
	lacks(t, md, "Enchant")
}

// One effect ID can be several slots' enchants with a name each (1887: a bracer's and a boot's Agility): each slot's
// line has its own slot's name, whichever slot was filled in last (prepped-sim#16).
func TestAnEnchantIsNamedByItsSlot(t *testing.T) {
	next := run(101, []report.Row{{ID: 101, Tie: true}})
	next.NotSimmed = map[string][]int{"feet": {1887}, "hands": {1887}}
	next.EnchantNames = map[string]string{
		report.EnchantKey("feet", 1887):  "Greater Agility",
		report.EnchantKey("hands", 1887): "Superior Agility",
	}
	md, _ := report.Diff(nil, []report.Run{next})
	contains(t, md, "feet Greater Agility (1887); hands Superior Agility (1887)")
}

// A run.json from before names were kept by slot has them by ID alone: still read, still named.
func TestAnOldRunsEnchantNamesStillRead(t *testing.T) {
	var old []report.Run
	if err := json.Unmarshal([]byte(`[{"EnchantNames": {"1887": "Greater Agility"}, "NotSimmed": {"feet": [1887]}}]`), &old); err != nil {
		t.Fatal(err)
	}
	md, _ := report.Diff(nil, old)
	contains(t, md, "feet Greater Agility (1887)")
}
