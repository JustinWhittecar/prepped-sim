//go:build with_db

package heal

import (
	"testing"

	"github.com/wowsims/forever/sim/core/proto"
)

func TestPlainStatsAreUpstreamsAndOnlyForPlainItems(t *testing.T) {
	s, ok := PlainStats(14140) // Mooncloth Circlet: 51 healing, 15 Spirit
	if !ok || s[proto.Stat_StatHealingPower] != 51 || s[proto.Stat_StatSpirit] != 15 || s[proto.Stat_StatIntellect] != 0 {
		t.Errorf("Mooncloth Circlet: %v %v", s, ok)
	}
	// Weakness Analyzer (on use), Libram of Economy (effect code), Virtuous Crown (a set piece), an unknown item.
	for _, id := range []int{272438, 272436, 226947, 99999999} {
		if s, ok := PlainStats(id); ok {
			t.Errorf("%d is plain: %v", id, s)
		}
	}
}
