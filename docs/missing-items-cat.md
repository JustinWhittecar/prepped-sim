# Missing-item triage: feral cat (SPEC §3)

Date: 2026-12-06. Read-only research; nothing upstream or in Prepped was changed.

## Sources

| What | Where | Size |
| --- | --- | --- |
| Prepped candidates | `~/prepped` @ bc8300f (then on the `prepped-sim-export` branch, since merged into main and deleted), `luajit tools/sim_export.lua Druid FERAL_CAT` (SimGear class data + Forever harvest) | 4568 candidates from 5993 items |
| Upstream shipped items | `~/src/forever` tag v1.0.25, `assets/database/db.json` | 7424 items |
| Upstream non-simmable items | same tag, `assets/database/leftover_db.json` (items that pass the global filters but fail `simmableItemFilter`) | 3723 items |
| Upstream "ever shipped" ids | same tag, `assets/database/item_first_seen.json` (stamped from db.json each build, never shrinks) | 7568 ids |

`go run ./cmd/crosscheck -k 5` (GOTOOLCHAIN=auto, go.mod wants 1.27) on the same files: 96 mismatches, 2 missing in top 5,
1786 estimated, so 1788 candidates are missing from db.json. The table below accounts for all 1788.

Note: upstream's git history is one commit (shallow), so the dropped items' old rows can't be read back. The cause of each
drop is inferred from the build code, EV-0144 and Prepped's harvested rows.

## Where the 1788 go

| Bucket | Count | Best weight rank in slot | In top 5? |
| --- | ---: | --- | --- |
| (a) Upstream dropped a duplicate (in item_first_seen, not in db.json) | 14 | #12 (226819 Feralheart Helm) | no |
| (b) Not in upstream's data at all (in none of the three files) | 5 | #112 | no |
| (c) Prepped ID is stale | 0 | - | - |
| (d) Upstream has it but calls it non-simmable (in leftover_db.json: white quality, or a green below ilvl 40) | 1769 | #3 | 2 (both bogus, see below) |

No case (c) items. Three (d) items share a name with a db.json item (6563/277238 Shimmering Bracers, 6092/270094 Black Whelp
Boots, 270052/12015 Swamp Ring). They aren't stale IDs: both IDs exist upstream, at different item levels and stats. The
low-level one is a real item that upstream leaves out of the sim, and the other is Forever's level-45 reissue (or, for Swamp
Ring, the Classic random-suffix ring). See (d).

## (a) Upstream dropped a duplicate: 14 items, all Feralheart (T0.5 druid)

Forever reissued dungeon set 2 as set 1667 "Feralheart Raiment" with four stat groups (caster 226772-226779, healer
226780-226787, melee 226788-226795, tank 226796-226804), all sold by Deliana (Ironforge, npc 230319) / Mokvar (Orgrimmar,
npc 230317). Upstream ships all of them. Prepped's candidates also have two older "hybrid" copies with the Classic stats.
Upstream shipped both copies once, then dropped them on purpose:

| ID | Name | Prepped set | Slot | Rank | Twin (identical stats) | Cat's kept pick in slot (upstream, rank) | First seen | Dropped by |
| --- | --- | --- | --- | ---: | --- | --- | --- | --- |
| 226819 | Feralheart Helm | 1667 | head | 12 | (22109 Classic Cowl, not a candidate) | 226792 Cap #2 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 226817 | Feralheart Shoulders | 1667 | shoulder | 31 | 22112 | 226790 Epaulets #5 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 22112 | Feralheart Spaulders | 513 | shoulder | 30 | 226817 | 226790 Epaulets #5 | 2022-11-19 | DropLowerSameNameSets |
| 226822 | Feralheart Chest | 1667 | chest | 18 | (22113 Classic Vest, not a candidate) | 226795 Tunic #4 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 226815 | Feralheart Wrists | 1667 | wrist | 16 | 22108 | 226788 Bands #5 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 22108 | Feralheart Bracers | 513 | wrist | 17 | 226815 | 226788 Bands #5 | 2022-11-19 | DropLowerSameNameSets |
| 226820 | Feralheart Gloves | 1667 | hands | 16 | 22110 | 226793 Fists #5 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 22110 | Feralheart Gloves | 513 | hands | 17 | 226820 | 226793 Fists #5 | 2022-11-19 | DropLowerSameNameSets |
| 226816 | Feralheart Waist | 1667 | waist | 24 | 22106 | 226789 Girdle #7 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 22106 | Feralheart Belt | 513 | waist | 25 | 226816 | 226789 Girdle #7 | 2022-11-19 | DropLowerSameNameSets |
| 22111 | Feralheart Kilt | 513 | legs | 13 | 226818 | 226791 Trousers #16 (beaten by non-set legs) | 2022-11-19 | DropLowerSameNameSets |
| 226818 | Feralheart Legs | 1667 | legs | 14 | 22111 | 226791 Trousers #16 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |
| 22107 | Feralheart Boots | 513 | feet | 15 | 226821 | 226794 Walkers #9 | 2022-11-19 | DropLowerSameNameSets |
| 226821 | Feralheart Boots | 1667 | feet | 16 | 22107 | 226794 Walkers #9 | 2026-11-16 | DropListedSetPiecesBesideUnlistedOnes |

"Twin" means the two Prepped rows have the same stats: Prepped's 2268xx hybrid rows (harvested, `Prepped/data/ForeverItems.lua`)
match the Classic 22xxx rows exactly. Cat never ranks a hybrid piece above the melee piece in its slot: the closest is legs,
where 22111/226818 (#13/#14) sit just above Trousers (#16), and all three trail non-set legs.

### Why each was dropped

- **Classic set 513 (22106-22112): `DropLowerSameNameSets`** (`tools/database/overrides.go:142`). Set 513 and set 1667 share
  the name "Feralheart Raiment". 1667 is the higher id, and it has a piece of every armor slot's type, so
  `reissued[{Feralheart Raiment, type}]` is true for every Classic piece and the Classic piece is deleted. None is in
  `ItemAllowList`. The "same-named item kept" is the 1667 piece of the same type: the four group pieces listed above.
- **Reissue rows 226815-226822: `DropListedSetPiecesBesideUnlistedOnes`** (`overrides.go:184`, called in `gen_db/main.go:248`).
  `DropLowerSameNameSets` doesn't touch them, because they are already set 1667. The second pass does: EV-0144 says the
  reissued `ItemSet` rows list "the 72 pieces ... (226815 to 227040)", while the pieces that ship (226772-226804) aren't
  listed. A listed piece beside an unlisted piece of the same type is deleted. I couldn't confirm the row's `ItemID` list
  directly: there's no `wowsims.db` locally, and the claim rests on EV-0144 plus the 226815+ id range.
- **Both drops have play data behind them.** EV-0144 (`docs/evidence/EV-0144-...md`, §"Which set a reissued piece counts
  toward", PR #1086): of 20,191 Warcraft Logs reports with gear snapshots, 586 players wear a reissued dungeon set 2 piece,
  all from 226772-227023. None wears a Classic id (21994-22113), and none wears one of the 72 listed rows (226815-227040).
- **The owner's own bags agree.** Syndicator (account SavedVariables) shows 14 Feralheart pieces, all from
  226788-226804 (melee + tank groups). None is 2268xx hybrid or 22xxx Classic.

**Conclusion for (a): these 14 look like phantom rows, not live items that upstream wrongly dropped.** The harvest got them
because the client resolves any id the server knows, and that doesn't mean a vendor sells it. My recommendation is to fix
this in Prepped (drop or filter the 22106-22113 and 226815-226822 rows, the way the stale-ID case works) rather than send an
upstream PR. The draft below is only for the case where the in-game check finds a vendor selling one. None of the 14 is in
cat's top 5, so the gate (K=5) isn't blocked by them in any case.

## (b) Not in upstream's data at all: 5 items

None of these is in db.json, leftover_db.json or item_first_seen.json. Leftovers are cloned after `ApplyGlobalFilters`, so
"absent from all three" means one of two things: the id isn't in the Forever game files, or a global filter (deny list, name
regex) removed it.

| ID | Name | Slot | Rank | Evidence |
| --- | --- | --- | ---: | --- |
| 215365 | Invoker's Mantle | shoulder | 112 | Season of Discovery id range (2153xx); not in any upstream file; comes from SimGear class data |
| 215366 | Invoker's Cord | waist | 142 | same as above |
| 11976 | Sardonyx Knuckle | finger | 203 | removed by name regex `regexp.MustCompile(\`Sardonyx\`)` in `DenyListNameRegexes` (`overrides.go`), which targets the TBC gem and also catches this Classic ring; SimGear gives it no stats (random suffix) |
| 7809 | Easter Dress | chest | 264 | no stats; not in any upstream file (quality/item-class filter or absent) |
| 210781 | Phoenix Bindings | wrist | 291 | Season of Discovery id range (2107xx); not in any upstream file |

All five rank far outside top K. The SoD ids are probably not Forever items, so if anything they're Prepped/SimGear data to
filter, not upstream gaps. Sardonyx Knuckle is a genuine (small) upstream bug in the regex. It doesn't matter for cat.

## (d) Non-simmable upstream: 1769 items, deliberately left out

These are in `leftover_db.json`. They passed the global filters but fail `simmableItemFilter` (`gen_db/main.go:607`): quality
below Uncommon (458 items), or an Uncommon below `core.MinEffectItemLevel` = 40 (1311 items). Only 4 rank in their slot's
top 10:

| ID | Name | Slot | Rank | Upstream quality / ilvl | Note |
| --- | --- | --- | ---: | --- | --- |
| 15906 | Left-Handed Brass Knuckles | off hand | **3** | common / 15 | **the gate's two "MISSING in top 5"** |
| 15907 | Left-Handed Claw | off hand | **4** | common / 25 | |
| 15909 | Left-Handed Blades | off hand | 7 | common / 35 | |
| 263411 | Idol of Shifting Tides | ranged (idol) | 10 | green / 16 | |

**The two top-5 misses are an exporter bug, not a triage item.** Cat's "off hand" slot has only 7 candidates, and all 7 are
off-hand-only weapons (Grand Marshal's Left Hand Blade, Distracting Dagger, the three Left-Handed weapons, Gargoyle Shredder
Talons, Claw of Celebras). A druid can't dual wield, so it can't equip any of them. `tools/sim_export.lua` /
`simexport_lib.lua` should not emit weapon off-hands for druids (held-in-off-hand items only). With that fixed, cat's gate has
no missing item in top 5.

## Draft upstream PR (do not open unless an in-game check finds a live hybrid piece)

The allow list skips `ApplyGlobalFilters`' deny checks, `DropLowerSameNameSets`, `DropListedSetPiecesBesideUnlistedOnes`
and `simmableItemFilter`, so one line per id is the whole change. If a hybrid piece turns out to be live, **allow the 2268xx
id, never the 22xxx one**. `DropLowerSameNameSets` `continue`s on an allow-listed item before re-homing it, so an allowed
22xxx piece would stay in Classic set 513 and the sim would give it 513's bonuses. EV-0144 shows reissued pieces fire 1667's
bonuses.

```diff
--- a/tools/database/overrides.go
+++ b/tools/database/overrides.go
@@ var ItemAllowList = map[int32]struct{}{
 	18168:  {}, // Force Reactive Disk
 	19337:  {}, // The Black Book
+	// Feralheart Raiment (1667) hybrid pieces its ItemSet row lists, sold beside the four reissue groups
+	// (in-game vendor check, <date>; EV-0144 found no wearer). Keep only the ids the check found.
+	226815: {}, // Feralheart Wrists
+	226816: {}, // Feralheart Waist
+	226817: {}, // Feralheart Shoulders
+	226818: {}, // Feralheart Legs
+	226819: {}, // Feralheart Helm
+	226820: {}, // Feralheart Gloves
+	226821: {}, // Feralheart Boots
+	226822: {}, // Feralheart Chest
 	282703: {}, // Needletooth's Needletooth
 }
```

Batched with it if wanted (not cat-relevant, rank #203), an optional fix for the regex overreach:

```diff
-	regexp.MustCompile(`Sardonyx`),
+	regexp.MustCompile(`^Sardonyx$`), // the TBC gem; Sardonyx Knuckle (11976) is a Classic ring
```

(Check the gem's exact name in the game files first. An `ItemAllowList` line `11976: {}, // Sardonyx Knuckle` is the narrower
alternative.) The PR also needs `gen_db -gen=db` re-run and the EV-0144 claim amended ("none of the 72 listed rows" would no
longer hold).

## In-game checks for the owner

1. **Feralheart vendor list (the deciding check).** Open Deliana (Ironforge) or Mokvar (Orgrimmar) and page through every
   Feralheart piece sold. Look for these names, which the four reissue groups don't use: **Feralheart Helm, Shoulders, Chest,
   Wrists, Gloves (hybrid stats: Agi/Str/Int/Spi/SP), Waist, Legs, Boots (hybrid, with mp5)**. For any one found, link it
   in chat (or check with an id-tooltip addon) and note the id. It should be 226815-226822. 22106-22113 would mean the
   Classic rows are live, which EV-0144 contradicts. If none is sold, the 14 rows are Prepped-side stale data.
2. **Tooltip check of one hybrid id:** `/run print(C_Item.GetItemInfo(226819))` and `(22109)`. Both probably resolve, which
   is why the harvest picked them up. That proves the server knows the id, not that it's obtainable, so it doesn't replace
   check 1.
3. (Optional, low priority) **Sardonyx Knuckle 11976:** confirm it still drops in Forever before the regex fix goes in.

## Follow-ups (not upstream)

- Prepped exporter: drop weapon off-hands for classes without dual wield (fixes the gate's only top-5 misses).
- Prepped data: after check 1, filter the hybrid Feralheart rows (22106-22113, 226815-226822) as stale.
- Prepped data: SoD-range ids 210781, 215365, 215366 from SimGear are probably not Forever items. Worth a filter.
- Inverse gap seen in passing: upstream ships 277238 Shimmering Bracers (ilvl 45, 7 Str/7 Agi), which Prepped has no candidate
  for. Check-direction (upstream has, Prepped lacks) isn't part of this triage.
