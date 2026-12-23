package heal

import "testing"

// The raid demand is one healer's measured load over a raid's fight, not the raid's whole intake over a dungeon's: the
// numbers a healer ranking against it stands on, checked against each other and the UBRS file.
func TestRaidDemand(t *testing.T) {
	f, err := DemandFile(Raid)
	if err != nil {
		t.Fatal(err)
	}
	if f.Pooled.Kills < 200 || len(f.Bosses) != 23 {
		t.Errorf("%d kills of %d bosses, want at least 200 of 23", f.Pooled.Kills, len(f.Bosses))
	}
	for _, p := range []string{"tank", "group"} {
		d, err := DemandFor(Raid, "all", p, 50)
		if err != nil {
			t.Fatal(err)
		}
		u, err := DemandFor(UBRS, "all", p, 50)
		if err != nil {
			t.Fatal(err)
		}
		if d.Seconds < 3*u.Seconds {
			t.Errorf("%s: raid fight %v s, UBRS %v s: want a raid's length", p, d.Seconds, u.Seconds)
		}
		pr := f.Pooled.Profiles[p]
		if d.HPS != pr.OneHealer.HPS.P50 || d.Overheal != pr.OneHealer.OverhealFrac {
			t.Errorf("%s: demand %+v isn't one healer's load %+v", p, d, pr.OneHealer)
		}
		if intake := f.Pooled.Profiles["tank"].DTPS.P50 + f.Pooled.Profiles["group"].DTPS.P50; d.HPS > intake/2 {
			t.Errorf("%s: one healer's %v HPS is over half the raid's %v intake", p, d.HPS, intake)
		}
	}
}

func TestUnknownDemand(t *testing.T) {
	if _, err := DemandFor("molten core", "all", "tank", 50); err == nil {
		t.Error("an unknown reference gave a demand")
	}
}
