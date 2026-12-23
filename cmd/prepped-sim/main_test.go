package main

import (
	"path/filepath"
	"runtime/debug"
	"slices"
	"testing"

	"github.com/JustinWhittecar/prepped-sim/crosscheck"
	"github.com/JustinWhittecar/prepped-sim/search"
	"github.com/wowsims/forever/sim/core"
)

func TestTheRunnerImageIsGitHubsImageOSAndVersion(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		// GitHub's hosted runners set ImageOS and ImageVersion; RUNNER_IMAGE is not set there.
		{"github", map[string]string{"ImageOS": "ubuntu24", "ImageVersion": "20261130.1.0"}, "ubuntu24 20261130.1.0"},
		{"os only", map[string]string{"ImageOS": "ubuntu24"}, "ubuntu24"},
		{"off github", map[string]string{}, "local"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runnerImage(func(k string) string { return c.env[k] }); got != c.want {
				t.Errorf("runnerImage = %q, want %q", got, c.want)
			}
		})
	}
}

// splitCandidates: an item upstream's data lacks is estimated, and so is a trinket whose value is an effect the engine
// has no code for (crosscheck.Unmodelled, owner 2026-12-08); every other candidate is raced.
func TestUnmodelledTrinketsAreEstimated(t *testing.T) {
	all := []search.Candidate{
		{ID: 17904, Slot: "trinket", WeightRank: 1}, // raced
		{ID: 4130, Slot: "trinket", WeightRank: 2},  // Smotts' Compass: its on-use has no upstream code
		{ID: 226822, Slot: "waist", WeightRank: 3},  // not in upstream's data
		{ID: 226801, Slot: "head", WeightRank: 1},   // raced
	}
	up := crosscheck.Upstream{17904: {}, 4130: {}, 226801: {}}
	unmodelled := map[int]string{4130: "on-use"}
	raced, estimated, ranks := splitCandidates(all, up, unmodelled)
	var ids []int
	for _, c := range raced {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []int{17904, 226801}) {
		t.Errorf("raced %v, want [17904 226801]", ids)
	}
	if !slices.Equal(estimated, []int{4130, 226822}) {
		t.Errorf("estimated %v, want [4130 226822]", estimated)
	}
	if ranks[4130] != 2 || ranks[226822] != 3 || len(ranks) != 2 {
		t.Errorf("weight ranks %v, want 4130:2 226822:3", ranks)
	}
}

// The pinned upstream's own data and code (engine's init registers its item effects): the trinkets the owner asked
// about on 2026-12-08 all have upstream code, so they stay raced; on TMI a damage effect is worth nothing, and that is
// the sim's answer, not a gap. Smotts' Compass (an on-use), 219326 (a proc) and the Gnomish Death Ray (leftover_db.json,
// no effect data) have none. Royal Seal of Eldre'Thalas 18469 was the stat aura until v1.0.95 folded its Spirit into area
// stats (upstream 6aaa03ab10); no trinket is a stat aura there.
func TestPinnedUpstreamsUnmodelledTrinkets(t *testing.T) {
	trinkets, err := crosscheck.LoadTrinketsDir(filepath.Join(upstreamDir(), "assets", "database"))
	if err != nil {
		t.Fatalf("the pinned upstream checkout: %v", err)
	}
	if len(trinkets) < 200 {
		t.Fatalf("%d trinkets in the pinned upstream's databases, want 200 or more", len(trinkets))
	}
	got := crosscheck.Unmodelled(trinkets, core.HasItemEffect)
	for id, why := range map[int]string{4130: "on-use", 219326: "proc", 10645: "no effect data (leftover_db.json)"} {
		if got[id] != why {
			t.Errorf("%d: %q, want %q", id, got[id], why)
		}
	}
	for id, name := range map[int]string{11815: "Hand of Justice", 13965: "Blackhand's Breadth",
		272437: "Adaptive Combat Assistant", 22321: "Heart of Wyrmthalak", 10455: "Chained Essence of Eranikus",
		18469: "Royal Seal of Eldre'Thalas"} {
		if why, ok := got[id]; ok {
			t.Errorf("%s %d estimated (%s), but upstream has code for it", name, id, why)
		}
	}
}

// prepped-sim#26: the commit a run's files name. On GitHub Actions it is the commit the workflow checked out and
// built (GITHUB_SHA); elsewhere the build's own VCS stamp, "-dirty" when the tree had changes; else none.
func TestThePipelineIsTheCommitBuilt(t *testing.T) {
	stamp := func(rev, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: rev}, {Key: "vcs.modified", Value: modified}}}
	}
	cases := []struct {
		name string
		env  map[string]string
		info *debug.BuildInfo
		want string
	}{
		{"actions", map[string]string{"GITHUB_SHA": "aaaa"}, stamp("bbbb", "false"), "aaaa"},
		{"local build", map[string]string{}, stamp("bbbb", "false"), "bbbb"},
		{"local, changed", map[string]string{}, stamp("bbbb", "true"), "bbbb-dirty"},
		{"no stamp", map[string]string{}, &debug.BuildInfo{}, ""},
		{"no build info", map[string]string{}, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pipelineCommit(func(k string) string { return c.env[k] }, c.info); got != c.want {
				t.Errorf("pipelineCommit = %q, want %q", got, c.want)
			}
		})
	}
}

// Narrowed rows (#48) on the pinned upstream's own data: a set piece, a chest with a use, gloves with a proc, a weapon, an idol and a
// trinket get rows; a plain-stat neck stays on weights, and an item upstream lacks gets none (it is estimated).
func TestPinnedUpstreamsNarrowedRows(t *testing.T) {
	items, err := crosscheck.LoadItemsDir(filepath.Join(upstreamDir(), "assets", "database"))
	if err != nil {
		t.Fatalf("the pinned upstream checkout: %v", err)
	}
	cands := []search.Candidate{
		{ID: 16707, Name: "Shadowcraft Cap"}, {ID: 940, Name: "Robes of Insight"}, {ID: 867, Name: "Gloves of Holy Might"}, {ID: 647, Name: "Destiny"},
		{ID: 22397, Name: "Idol of Ferocity"}, {ID: 11815, Name: "Hand of Justice"},
		{ID: 15411, Name: "Mark of Fordring"}, {ID: 999999999, Name: "not upstream's"},
	}
	got := narrowRows(cands, items, core.HasItemEffect)
	for _, c := range cands {
		want := c.ID != 15411 && c.ID != 999999999
		if got[c.ID] != want {
			t.Errorf("%s %d: row %v, want %v", c.Name, c.ID, got[c.ID], want)
		}
	}
}

// A shard that starts after its siblings finished has their memos too (Hunter SURVIVAL_MELEE, run 51267359410).
func TestAShardLeavesItsSiblingsMemosOut(t *testing.T) {
	files := []string{"m/combine-1.memo", "m/prepare.memo", "m/shard-1-0.memo", "m/shard-2-0.memo", "m/shard-2-7.memo"}
	got := withoutSiblings(files, "/tmp/handoff/shard-2-6.memo")
	if want := []string{"m/combine-1.memo", "m/prepare.memo", "m/shard-1-0.memo"}; !slices.Equal(got, want) {
		t.Errorf("round 2 loads %v, want %v", got, want)
	}
	if got := withoutSiblings(files, "out.memo"); !slices.Equal(got, files) {
		t.Errorf("a memo not named by round loads %v, want all", got)
	}
}
