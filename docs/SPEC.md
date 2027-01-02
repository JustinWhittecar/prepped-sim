# SPEC: prepped-sim — modelled gear rankings for Prepped

Status: agreed with the owner 2026-12-04 (grill session); revised the same day after a PM, design and engineering review.
All review decisions are settled. This file moves to the `prepped-sim` repo once that repo exists.

## 1. Goal

Prepped owns its primary sim. Prepped recommends gear by **simulating real gear options**, not by applying stat
weights. Stat weights are used only to choose where the search starts and which candidates it tries, and as a
labelled fallback. They never decide a ranking.

Non-goals for now:
- a public sim website
- personal sims of a player's own gear (the design leaves room for a later export/import string)
- forking the engine

## 2. Architecture

| Piece | Decision |
|---|---|
| Engine | Upstream [wowsims/forever](https://github.com/wowsims/forever) (MIT, Go), used at a **pinned tag** as a dependency and not forked. `prepped-sim` is a **Go program that imports `sim/core` and `sim/core/bulk`**, because `wowsimcli` has no bulk or stat command (v1.0.25 only offers `sim`, `siml` and `decodelink`). CI checks out the tag and generates the protos first (`sim/core/proto/*.pb.go` is gitignored; see the `makefile` proto step). Fixes go upstream as PRs. Fork only if upstream refuses or stalls a fix that changes Prepped's numbers. |
| Pipeline repo | New **public** repo `prepped-sim`. Holds the pinned engine tag, the reference profile, the spec map (§4), the Forever facts ledger, the search code, the overrides and the GitHub Actions workflows. Public so the Actions minutes are free. |
| Compute | GitHub Actions standard runners: 4 vCPU each, at most 6 h per job. The limit of 20 jobs at once is **per account**, so Prepped's own CI shares it. Each bulk race runs inside one process. The exhaustive check (§5 step 3) is split across a matrix of shard jobs (2026-12-06, `run.yml`): it races in chunks of a fixed size, each shard job races whole chunks and returns each chunk's top rows, and the next job re-races the best 40 of them together; see §5 step 3. All jobs share seeds and the build, so their results compare. |
| Trigger | Tuesdays at 9pm US Pacific (`.github/workflows/weekly-rerun.yml`, §7 "Weekly rerun"): the weekly run moves to the newest wowsims/forever tag prepped-sim builds and tests green on and reruns every spec when a sim input (that tag included) changed. Nothing else moves to a new tag: no per-tag or daily trigger (owner 2026-12-13). A rerun's runs (`rerun-follow.yml`) use the tag it recorded; manual `workflow_dispatch` runs use the pin unless given a tag. GitHub disables scheduled workflows in a public repo after 60 days with no activity. |
| Handoff | A passing run opens a **PR against Prepped** with the regenerated data files and a change report, using a fine-grained PAT or a GitHub App token scoped to Prepped's contents and pull requests (`GITHUB_TOKEN` can't open a PR in another repo). The token also lets Prepped's own CI run on that PR. **The maintainer** reviews, merges, and releases through Prepped's normal tag → `release.yml` flow. Built 2026-12-06 (`run.yml` job `handoff`, `.github/scripts/handoff.sh`, tested by `handoff_test.sh`): after whichever stage finished the run, it takes the spec's `data/sim/<SPEC>.lua` and `report.md` from the run's artifact, and commits **only that spec's file** (owner, 2026-12-07: one file per spec, §10). The token is the secret `PREPPED_TOKEN` (fine-grained PAT, Prepped only, Contents + Pull requests read/write), given to that one step; a missing or expired token fails the step with "PREPPED_TOKEN missing/expired". Each spec has one rolling branch, `sim/<SPEC>`, rebuilt from the base plus the new file and force-pushed every run, so a re-run updates its open PR instead of opening another. The base is the input `prepped_base`, defaulting to `prepped_ref`, which defaults to **`main`** (owner, 2026-12-07). A base whose `Prepped.toc` doesn't list the spec's file fails the handoff, since the addon would never load it. A file byte-identical to the base's opens nothing. The PR body is the run's facts (run, upstream tag, seed, spec, K, exhaustive), the maintainer's checklist and report.md, cut at a line under GitHub's 65,536-character limit with a link to the artifact. A run that is not a full search (exhaustive off, or `exhaustive_slots` set) opens or turns the PR into a draft. The input `open_pr` (default on) skips the handoff for data-only runs. prepped-sim never merges or approves. |
| Delivery | Results ship inside Prepped's data files. No website. If a run fails, **the last good data stays in place** with its provenance stamp (§10). |
| Reproducibility | Every run uses a **fixed RNG seed** (`fixed_rng_seed`; the CLI picks a random seed unless one is set). The same seed, tag and inputs give identical results at any thread count (checked 2026-12-04: 502.12259431559335 DPS at GOMAXPROCS 1, 4 and 20). The change report records the seed, upstream tag, Go version and runner image. |

## 3. Item data

The two databases have separate jobs:
- **Prepped is authoritative on which items exist and how players get them.** That covers its item data (`PreppedData_*`, from wowsims/forever's db.json), the `/prep harvest`
  server-only items, `data/Excluded.lua`, `data/Overrides.lua`, sources, rep, attunement, and pattern/spec rules.
  Prepped exports these as the candidate list.
- **Upstream is authoritative on stats and proc effects** for simulation.
- **Items are identified by ID, not by siml name.** Requests use `RaidSimRequest` protojson with item IDs, enchant effect IDs and
  `random_suffix`.
- **CI checks the two against each other, but only for the spec's candidates.** It compares Prepped's `raw` stats with upstream
  `db.json` `scalingOptions.0.stats`.
  - A **stat mismatch** fails the run and becomes a ledger entry.
  - A **missing item** fails the run only if weights put it in its slot's top K. Any other missing item is marked
    "estimated", listed in the change report and recorded in the ledger. As of 2026-12-04, 72 of the 216 harvested Forever items are
    missing upstream (for example 226815–226822, the Feralheart pieces), so a hard gate on every missing item could never pass.
  - **Missing-item triage (milestone 1, cat's candidates first):** upstream has seen these IDs (they're in
    `assets/database/item_first_seen.json`) but removes them when it builds the database. The likely cause is `DropLowerSameNameSets`
    (`tools/database/overrides.go`), which drops the lower set of two same-named sets unless the item is in `ItemAllowList`. Sort each
    missing item into one of three cases: "upstream dropped a duplicate", "not in upstream's data at all", or "Prepped ID is stale". Check in game which ID
    actually drops. A live item goes upstream as an `ItemAllowList` (or overrides) PR, batched. A stale ID is fixed in Prepped's data.
    Items waiting on a PR stay "estimated".
  - **Unmodelled trinkets (owner 2026-12-08)** are "estimated" too: a trinket upstream has, whose game data
    (`itemEffects`) lists an on-use, a proc or a stat aura, but which upstream registers no code for (`core.HasItemEffect`).
    Raced, only its stats would count. leftover_db.json's trinkets carry no effect data at all (they are gadgets: Gnomish
    Death Ray, Goblin Mortar) and are estimated unless registered. A bare equip aura (a buff ID and nothing else) does not count:
    its stats are the item's own (Briarwood Reed) or it does nothing a sim measures (mount speed, water breathing). Trinkets
    only; a modelled effect that does nothing for the metric (a damage proc on a tank's TMI) is still raced.

## 4. Reference profile

Every ranking is made against one shared reference profile. CI never sees a player's character.

- **Encounter, single target:** one level-63 raid boss, 5 min ±20% (`duration 300`, `duration_variation 60`),
  for every role but the tanks, which run upstream's default tank encounter, Barrow Deeps/Umbrinoth (§6 "Tanks").
- **Encounter, AoE:** 4 targets (`Encounter.targets` is a list), `duration 60`. No longer than about 1 min.
- **Raid:** one faction-neutral raid with a standard 40-player raid's class buffs. Both factions have paladins and shamans, so the raid
  gets blessings **and** totems. **No world buffs**, because they don't apply in Forever raids. From the Forever raid logs
  (owner, 2026-12-10; 2 own and 105 public kills): **no Moonkin Aura or Blood Pact** (up in 20-40% and under 20% of kills),
  and the boss's armor comes from **Sunder Armor and Faerie Fire only** (no Expose Armor, no Curse of Recklessness).
- **Consumables:** read from Prepped's own consumables data for the spec, with the same role, floor and Jujus-filter
  rules, so gear and consumable recommendations can't disagree. Requests built by `prepped-sim` set them explicitly (siml runs
  leave out the potions and conjured items the upstream site adds). Weapon buffs go on **both hands**: each hand
  takes the first stone or oil that fits it, and weapon imbues (poisons) go one to a hand in plan order, main hand first.
  Prepped's plan has the Rogue poisons in that order (Instant Poison VI main hand, Deadly Poison IV off hand, upstream's
  default pair; prepped#110, 2026-12-09) and no stone for a Rogue; the spec map adds nothing (it added the poisons from
  prepped-sim#19 until then). Enhancement plans no weapon buff: Windfury Weapon, the spec options' imbue, takes the slot.
- **Filters:** the reference best set leaves out **PvP and profession-locked items** and keeps reputation and Darkmoon items
  (owner, 2026-12-04). Prepped's own defaults hide nothing, which made the reference a Grand Marshal set. See §5 step 6 for other filter states.
- **Race:** one reference race per spec (the best racials, since every class is on both factions). Feral cat: **Tauren**
  (owner, 2026-12-04). The other DPS specs (milestone 2, 2026-12-07) use upstream's own race **provisionally**, until the
  owner picks: the race its preset sets (balance and elemental Windshaper Skyborne, hunters, warlocks and warriors Orc,
  retribution and shadow Human, enhancement Dwarf), or the class's first race where no preset sets one (mage and rogue Human).
  The **weapon slot only**
  is also run once per race that has a weapon-type racial. No Blood Elves; Skyborne races are on both factions.
- **Faction: Alliance** (the owner's; 2026-12-07). Forever's races are on both factions (the cat's Tauren included), so
  the race doesn't set it; the faction only decides which items a set may hold. Prepped's export runs as Alliance and
  leaves the other side's items out (Horde PvP vendors; Horde reputation rewards, from SimGear's reps and, for Alterac
  Valley and Arathi Basin, Prepped's own list). `-faction` (default Alliance) names the side in each run (`faction`, §10),
  and must match the export. A Horde player reads the same run: Prepped hides the Alliance-only items in it, weights
  fill those slots, and the header says "Ranked for Alliance". Per-faction runs are a later owner choice. Before
  2026-12-07 Alterac Valley's Frostwolf items reached the candidates: the first bear run's best set wore Stormpike and
  Frostwolf Insignia together, and Sentinel's Leather Pants (Silverwing Sentinels, Alliance) were already right.
- **Professions:** none. Profession-locked items stay in the candidate list, tagged, and Prepped hides them unless
  the player has the profession.
- **Spec map:** a pinned file mapping each Prepped spec to its upstream spec, talent string and APL. Upstream specs don't map one
  to one; mage, for example, is a single `dps` spec with arcane, deepFire, ffb and frost APLs. A row can name an upstream
  setup (`settings`: a full `.siml` or a `.build.json`) for the player's spec options (a hunter's pet and ammo, a warlock's
  demon and armor), reaction and channel-clip timings and distance; the row's own fields win, and gear, consumables, buffs
  and professions stay the reference's. APLs are read as `.siml`, `.apl.json` or `.build.json`. Every Prepped DPS spec is
  mapped (2026-12-07) except Priest SMITE: upstream has no Smite build or APL.
- **Rotation and talents:** upstream's default APL and talents for each spec, pinned with the engine. `prepped-sim` can add
  an **override for a single spec**, but only with evidence (for example logs), recorded the same way ledger entries are.
- **Enchants:** a default enchant per slot during the gear search, then a separate enchant pass (§5).

## 5. Search

Built on upstream's `sim/core/bulk`:
- It builds every combination per slot, including ring and trinket pairs with unique and limit-category checks, 2H versus MH+OH, and enchants.
- It compares sets at **common seeds by paired differences**.
- It **races adaptively**: weak candidates drop out early, and the leaders run until their order settles at **3 paired standard
  errors** (`ranking.go`). That replaces the fixed 1k/10k passes and is about 4× cheaper.

For each spec, tier and encounter:

1. **Seed:** Prepped's top item per slot by SimGear's weights.
   **Warm start** (prepped-sim#84; `search/warm.go`, `-warm-start`, run.yml's `warm_start`; **off by default**): the
   reference starts from the best set Prepped last shipped for the spec instead (`cases[1]` of its `data/sim/<SPEC>.lua`
   at the run's `prepped_ref`: always in the checkout, where a run artifact expires and is per branch). Items no longer
   candidates, hidden by the reference's filters or not wearable together are dropped and refilled from the weights.
   Healers ignore it. It saves step 2's passes before the last, which still races to confirm nothing changes: replaying
   the 2026-12-20 runs' races, bear 36 to 18 and Paladin Protection 38 to 19, when the answer is last run's. It can end
   on a different set, worse or better: a swap needs a win outside the tie group, so whatever a search starts with keeps
   its ties, and set bonuses make more than one stopping point. In a made-up 14-slot model it was as good as a cold
   start on average while little had changed (worse in 2-43% of trials, better in 4-55%) and worse on average after a
   big change (worse in 46-68%). So leave it off after a boss, model or large upstream change, and don't leave it on
   for months: last week's luck carries over.
2. **Slot-by-slot improvement:** for each slot, race the top K candidates in place. Set bonuses, weapon setups (2H versus
   MH+OH) and ring and trinket pairs are tried as **groups**. Keep a swap only if it wins outside its tie group: by more than
   3 paired SE **and** by more than 0.05 DPS (owner, 2026-12-06). The floor matters when two items differ only in flat stats:
   every iteration then follows the same random path, the paired SE is about 0, and a 0.0007 DPS edge would otherwise count.
   Repeat until a full pass changes nothing.
   **2b. Wide check** (owner 2026-12-22; `search/wide.go`): weights can't score an effect, so an item ranked past K was
   never tried, and could beat the best set in its own row (Talisman of Arathor on bear, 23rd by weights; most specs had
   one). The items the rows rank are raced in place around step 2's set once; the 24 furthest ahead are raced together
   and a winner outside the tie group is adopted, until none wins. Every case runs it: a hiding case on the slots it
   lost, a tank's allowing and raid cases only on the items they add (time). It races unenchanted, so an enchanted row
   can still land just ahead of the best set.
   Two-handers and one-handers are ranked apart (2026-12-26): the top K of each are raced, and main-hand rows always
   keep the best 5 of the setup the best set doesn't wear. A one-hander's weights leave out what its off hand adds, so
   ranked together, Fury's top 15 were all two-handers and dual wield was never raced.
3. **Exhaustive check around the result:** race every combination of the **top 2 per slot**, single target only. That is
   2^14 ≈ 16k combinations, because rings, trinkets and weapons each count as one group, so it is not 2^17.
   **Split for parallel jobs** (owner decision 2026-12-06: adopted; `search/shard.go`, `run.yml`). One race of 16k lanes
   doesn't fit a 6 h job, so:
   - The combinations, in a fixed order, are cut into **chunks of 1024** (16 for 2^14). Each chunk is one race against
     step 2's set that keeps its **top 5** (upstream's culling drops the rest early).
   - The chunks' rows, best first, are cut to the **top 40** and raced together once more, against step 2's set. That race
     decides the check: its best row is the check's result, and it replaces the set only if it wins outside the tie group.
   - Upstream's racing is adaptive, so a lane's result depends on the field it runs in. That is why the chunk, not the shard,
     is the unit: a shard job races whole chunks (the plan's chunks and tasks are dealt to the shards by cost, costliest
     first, each to the least loaded; `search/tasks.go`), so **any shard count, 1 included, makes the same race calls at
     the same seed and gives identical outputs**. The chunk size is part of the
     result (owner, 2026-12-06): 1024, top 5 per chunk and the best 40 re-raced are part of the check's definition, and
     runs are only compared at the same three. The workflow's default is 8 shards, leaving job slots for Prepped's CI.
     Tested in `search/shard_test.go` with a fake racer whose results depend on the batch.
   - The workflow (`run.yml`): `prepare` exports and builds once and runs the search until a race belongs to a shard round,
     and writes those races as a plan; the round's shard jobs (`shards-N`) race it; `combine-N` reruns the search from
     the start, replaying every race an earlier job made from its memo file instead of racing it again (`engine.Memo`;
     the engine is deterministic at the seed, and the memo's key holds the seed, precision and consumable plan), until
     the next round. The rounds: the reference's wide check (step 2b, by slot); its step 3; the **tasks** (below); what
     follows from the raid case's best set (its rows and hiding cases). `combine-4` finishes (a tank's by `combine-8`). Past the reference's own
     search no one-job stage races more than its deciding races and enchant pass (2026-12-22, #84: the allowing and raid
     cases had run one after another in `prepare` or `combine-1` and `combine-2`, 184 of Paladin Protection's 275
     `prepare` minutes). A chunk missing from a shard's results fails the run.
   - **Tasks** (2026-12-07; `search/tasks.go`): the work that needs only the reference's final best set and enchants,
     each a chain of races: the reference's step 5b, each slot's rows (step 5), each hiding case (its reopen and step
     5b), each allowing case and the raid case (a whole search, its step 3's chunks raced inside it; step 6), the consumable values (step 7) and the enchant values (step 4). A task may follow from
     another round's: the raid case's rows and hiding cases replay its search first. Every stage but the last runs each task against
     its memo with deferring on: a task it can't replay goes to the plan, unraced, beside the chunks. A shard job races
     its chunks, then reruns the search up to its tasks, replaying every earlier race from the memo files (a race it
     would have to make outside its tasks fails the job), races its tasks whole and hands on its memo. A task is the same
     race calls in the same order wherever it runs, so where it runs never changes a result. Step 5b's window
     (`NearShare` of the best set's figure, read from the near race's baseline) replays with it: the memo keeps each
     race's baseline. A run with no checks (quick mode) is a round shorter and finishes in `combine-3`; a tank's
     (step 5c) takes 4 to 8 rounds. A tank's rows and
     wide check race in batches of 60 (`tankRowBatch`, 2026-12-22), a task each: its
     lanes settle apart (§6), so the batches' results are the one race's. The costs that deal the work out are fitted to
     the 2026-12-20 rerun's `.timing` files; they never change a result. A healer run takes its own path and finishes in `prepare`.
   - Test-only inputs keep a trial run short: `exhaustive_slots` (only the first n slots get a runner-up: 2^n − 1
     combinations) and `exhaustive_chunk`. A real run leaves them at 0 and 1024.
4. **Enchant pass:** for each slot, race the enchants Prepped's rules make available (rep and pattern checks; Nexus
   Crystal enchants are raced too, as Prepped keeps them BiS unless its "Exclude Nexus Crystal enchants" option is on)
   on the best set, and keep the best one.
   **Enchant values** (owner, 2026-12-06; `search.EnchantValues`), for Prepped's Enchants tab: for each enchantable slot,
   every exported enchant that fits the best set's item there, **whatever filters hide it** (Nexus Crystal, profession,
   reputation), is raced in one race against **no enchant in that slot**, the other slots keeping step 4's enchants. Its
   gain is flagged **"≈"** by gear's rule: |gain| ≤ max(3 paired SE, 0.05 DPS), i.e. no gain the sim can tell from
   none. Rings are valued on the first ring. This runs after the consumable values, on the reference best set only; a
   sharded run makes them as a task (step 3's tasks).
5. **Per-slot rankings:** race each slot's alternatives with the best set as the **baseline**. Each row gets its delta and
   `paired_error_to_baseline`, and it is flagged **"≈"** when |delta| < 3 × that error. This is also the fallback order when a player filters an item out.
   **Which items get rows** (owner, #48, 2026-12-11), a per-spec input (`row_items` and `rows` on each line of
   `.github/sim-specs.txt`; run.yml inputs, CLI `-row-items`, `-rows`):
   - **Narrowed (DPS specs):** rows only for what stat weights can't score, by `crosscheck.RowClass` over upstream's own
     database (`db.json`, `leftover_db.json`) and effect code: **set pieces** (`setId`), **weapons** (upstream's
     weapon and ranged types: main hand, off hand, two-hand, shields and held-in-off-hand items, ranged), **relics**
     (idols, librams, totems, sigils), **every trinket** with or without an effect, and any other item with an
     **on-use, a proc or a stacking aura** in its `itemEffects`, or effect code upstream registered for it
     (`core.HasItemEffect`: Naglering, Cloak of Flames). An item whose only "effect" is a plain stat (stats, an equip
     aura that is only stats, pseudo-stats) gets no row: Prepped scores it by weights. Each slot ranks its top `rows`
     (15) of those by weights (**every trinket**, uncapped: owner, all trinkets get rows), plus what the best set wears there at 0 even when it is a plain-stat item or past the
     cap, so Prepped can measure the other items against it. **Calibration rows** (owner, #48 perPoint option 1,
     2026-12-12): each slot also ranks its top 3 plain-stat items by weights (no row class, not worn; CLI
     `-calibration-rows`, default 3), past the `rows` cap, in the reference and the raid case, so Prepped's DPS-per-point
     fit (`Sim.perPoint`) still sees plain stats. They are ordinary rows in the output (not marked). An off hand ranked
     only for calibration gets its off-hand row but joins no main-hand setup. That is +36 lanes per case (11 armour
     slots and both ring positions), about +10% on cat's narrowed rows. A slot with nothing but the worn item and no
     plain-stat candidate races nothing.
     Main hand rows stay whole weapon setups. Capped, this would cut cat's row lanes by a quarter (234 to ~175: sets
     fill most armour slots), but the uncapped trinkets (~100 per spec, each in two positions) bring it to ~345;
     Combat rogue goes 465 to ~440 (weapons dominate).
   - **Full (every candidate, as before):** the tanks (Druid FERAL_BEAR, Warrior and Paladin PROTECTION) and healers
     (Priest HOLY, DISCIPLINE), Rogue ASSASSINATION and Hunter SURVIVAL_MELEE until they have a setrace result
     (#48), and Warrior ARMS and Shaman ENHANCEMENT, whose narrowed rows skew Prepped's DPS-per-point fit (+24% and
     -40% against full rows, after #213's weapon-setup fix; owner 2026-12-12). Tanks and healers rank **more per slot**: tanks 20, healers 30 (the run-time estimate below the cost basis).
   Narrowed or full, the reference **and the raid case** have rows (§7); the other filter cases have none, but the raid
   case's hiding cases (`search.RaidCases`, owner 2026-12-22: every raid ticked and reputation or darkmoon hidden)
   carry the raid case's rows, so Prepped reads them there and not the reference's.
   **5b. Near alternatives** (decision: **near-ties within 0.5% of the best set's figure, shared by every role, owner
   2026-12-07**, was 2 DPS, user 2026-12-06; `search/near.go`). The rows only swap one
   slot, so a multi-slot alternative such as a set bonus never reaches Prepped. After each filter case's best set is final
   (the reference's and each allowing case's after steps 3 and 4, each hiding case's after its reopen), its **near
   alternatives** are raced against it in one race, with the same racer, seed, precision and enchants as its rows (the
   reference and allowing cases enchanted, refit as the rows are; hiding cases unenchanted, as their search is), through the
   memo like every race:
   - **Set completions:** for each item set with pieces in two or more slots among the case's candidates (its filters
     applied; each slot's top 15 by weights), every unworn piece is raced in place (a ring or trinket in either position, a
     two-hander emptying the off hand; an off hand beside a two-hander can't be worn). Then **every subset** of the slots
     the set wears no piece in, two or more of them, one piece each (each slot's 3 least-losing pieces at most), with the
     pieces best already wears kept (coordinator, 2026-12-06: Prepped matches a worn alternative exactly, so the
     combination a player wears must be raced). Per set, the **64** subsets whose in-place losses sum least are raced
     (`MaxSubsets`; Feralheart on cat has about 2,000, and Cap + Epaulets + Walkers + Bands ranks about 17th).
   - **Step 3's finalists:** every combination in the exhaustive check's final race (none in quick mode).
   Kept: alternatives that swap in **two or more items** (one item is a row) and lose by **`NearShare` = 0.5%** of the best set's
   figure or less (`NearBase`: the baseline of the near race, so DPS, a healer's effective HPS, a tank's TMI; about 4.8 DPS
   on cat, 7 TMI on bear),
   once each, best first, **at most 8** per case. Prepped treats one like a tie: a worn near alternative wins (§10).
   **A win is a miss, not a near tie:** an alternative that beats the best set outside the tie group (3 paired SE and
   0.05 DPS) means the search missed it. Every case but the reference (allowing, hiding and raid cases) adopts it as its best set and
   races step 5b again around it (at most 5 times). The reference keeps its best set, since its rows are raced against
   it, and the miss is a warning in `report.md`; it never goes to Prepped. A positive alternative inside the tie group
   stays near, listed at diff 0.
   Cost: one in-place race of the set pieces and one race of the alternatives per case (and again per adoption). Each
   case's step 5b is a task, or part of its case's (step 3's tasks). The in-place race
   lists its challengers by set ID and slot name, so the request, and its memo key, are the same in every job
   (2026-12-07: they followed Go's map order, so each stage raced it again).
   Seen first on cat (2026-12-06; K 5 quick run, local): the best set wears the Feralheart Cap only. Step 5b races
   2,172 Feralheart subsets down to 64; the one kept is Cap + Fists + Walkers + Bands at −1.0 ± 0.6
   (`near = { { diff = -1, swap = { [8] = 226794, [9] = 226788, [10] = 226793 } }, }`). Cap + Epaulets + Walkers + Bands
   is raced too but loses 3.8 ± 0.6 in that race (4.3 to 4.7 raced alone against the best set, enchanted or not), so it
   is not near; a hand race had put it at −1.8 ± 0.3 (setup not recorded). The reputation hiding case adopts a missed
   Feralheart 4-piece (+4.0 ± 0.6 over its reopened set).
   **5c. Settling a tank's rows** (owner 2026-12-23; `search.Options.Settle`, `tankSettle`): a tank's searches race
   at 2% and without enchants, its rows at 1% and with them, so some 1-3% wins show only in the rows: after the
   2026-12-22 rerun 28 tank rows still beat their best set, by up to 3.4%. Now every row, and every step 5b alternative
   the reference would only report, that wins outside the tie group is raced again together at the rows' precision; the
   winner is adopted, the rest tried again beside it, until none wins. Then the enchant pass, step 5b and the rows run
   again around the new best set, at most twice. The reference settles before any other case starts, since each starts
   from its best set; the raid case settles the same way. DPS specs and healers don't: their rows only report.
6. **Filter cases:** group the filter combinations by **which best-set items they remove**. Expect 2–5 distinct cases per spec,
   not 16. For each case, open up the slots that lost an item and the slots tied to them (other set pieces, or slots that carried
   hit-cap gear), keep everything else fixed, and race them. That takes minutes per case. A row that fits no case is tagged "estimated".
   **Raid case** (owner 2026-12-10; `search.Raid`): the raids that opened 2026-12-09 are three on/off filters in Prepped
   (`onyxia`, `hyjal`, `barrow`; a ticked one lets its raid's loot in). The sim ranks **one** raid case per spec, every
   raid ticked: Prepped's export with the raid filters ticked (`sim_export.lua <Class> <SPEC> raids`, the run's
   `raid_candidates.json`) is its pool, and it searches like an allowing case, seeded from the reference best set with the
   reference's exclusions: steps 1, 2, 3 (in an exhaustive run), 4, 5b and **rows** (#48, 2026-12-11: step 5's rows,
   narrowed or full as the spec's are, raced against the raid case's own best set, so raid trinkets and the like get a
   sim value; before, it had none and the addon ranked raid items by weights). Like the allowing cases it adopts a
   missed alternative at step 5b; its rows are then raced against the set it ends on, each slot a task of the round
   after the case's own. Emit writes them as the raid case's own `slots` (§10); a tank row under the
   threat floor is left out there. Its keys are the filter states its best set serves (as the reference's, `ReferenceCombinations`) with all
   three raids added, e.g. `barrow+hyjal+onyxia+profession+pvp`; any other raid state (one or two raids, or raids with
   a hiding filter that hides one of its items) falls back to weights. An item a raid filter tags is never a
   reference candidate. No raid item in the exports (a Prepped ref without raid loot): no raid case.
7. **Consumable values:** for each consumable, one paired sim against the best set with full consumables, taking that one away.
   That is about 20–40 sims per spec. These values are used for tooltips and ordering (see §10 on readiness).

**AoE runs** use steps 1, 2, 4 and 5 only. A **quick mode** (steps 1, 2, 4 and 5) is also available for fixes between full releases.

Cost basis, measured 2026-12-04 with `wowsimcli` v1.0.25 on an i7-12700KF:
- a 5-min feral cat fight takes about 21 ms of CPU per iteration on 20 hyperthreaded threads, or **about 11.4 ms on one P-core**;
- the per-fight stdev is about 14.5 DPS on 502 DPS;
- with racing, the exhaustive check is about 3.8M iterations per spec instead of 16.4M at a flat 1k each (upstream's `ranking.go` cost model);
  until 2026-12-06 the check raced all 16k lanes to the end in one race (every row shown), which is that flat 16.4M; its chunks
  now race for their top 5 alone, which is what the 3.8M assumes;
- exhaustive search over the top 3 per slot or more is out of scope (about 28,000 CPU-hours per spec).
- enchant values (§5 step 4) add **one bulk race per enchantable slot** (9 for cat: about 125 lanes in all, 129 exported
  enchants less those that don't fit or upstream lacks): measured 2026-12-06 on the desktop, **41 s wall on 20 threads**
  (about 12 CPU-minutes), against 3m23s for a whole K 1 quick run. Roughly the enchant pass's cost again; on a 4 vCPU
  runner expect a few minutes per spec, tier and encounter, small beside the gear search.

**A full rerun's wall clock** (#48, owner target: about 12 h for every line of `.github/sim-specs.txt`, weekly, on a
public repo's 20 concurrent jobs). The 2026-12-11 raid rerun took ~22 h because rerun-follow ran at most 2 run.yml at
once, and most of a run's time is its one-job stages (prepare, combine-1, combine-2): 5,700 job-minutes in all
(4.8 h of 20 slots), but 2,590 minutes of critical path summed over the runs (43 h). Replaying its per-job timings
through a 20-slot scheduler gives 23.4 h at 2 runs at once (it took ~22 h), 13.1 h at 4, 9.4 h at 5. With #48's
changes (narrowed DPS rows with every trinket uncapped, about 1.5x to 2x today's row lanes: cat 234 to ~345, Combat
465 to ~440; raid-case rows, about +20 min serial in `combine-2` per narrowed DPS run and +18 for the two full ones,
and +5 min on the shard that races the reference's trinket rows; tanks 20 rows and healers 30 with their raid rows) it
gives 11.9 h at 5 (12.8 h with a 3 min gap per job), 10.1 h at 6 (10.8 h) and 8.5 h at 8 (9.0 h). rerun-follow's `max` is **8** (owner 2026-12-12): a weekly run started Tuesday 9pm Pacific ends by about 6am. Every run still shares the account's 20 job slots with Prepped's CI and the owner's other repos, which wait while a rerun fills them. Tanks: rows go 15 to 20 per slot (main hand rows are setups, a main hand
times the top off hands, so lanes grow about 1.55x: 457 to 707 on Paladin Protection); 30 would be 3x. Healers' whole
run is one 3-5 min job, so 30 rows (about 3x the lanes, twice with the raid case) costs minutes.

**One-job stages** (#84, 2026-12-22): on the 2026-12-20 rerun they were 275 of Paladin Protection's 439 minutes and 142 of
Enhancement's 203. The filter cases, the wide check and the raid case's rows are shard work since (§5 step 3), at two
more rounds of about 5 minutes' overhead each.

**Desktop figures are only indicative.** A standard runner's 4 vCPUs are 2 cores with SMT. Throughput is measured on a GitHub
runner in milestone 1, before any release cadence is promised.

## 6. Ranking objective by role

| Role | Ranked by | First release |
|---|---|---|
| DPS | DPS | Yes |
| Tank | Lowest TMI among sets whose TPS is at or above the threat floor (owner 2026-12-07; not chance of death). A threat-first setting is available per setup. | Milestone 4, started 2026-12-07 on the maintainer's dungeon logs (§6 "Tanks"); re-checked against the raid that opens 2026-12-09. TMI is computed in `prepped-sim` from single sims' metrics, with no upstream PR (owner 2026-12-07): upstream's bulk ranks on raid DPS only (`ranking.go:155`). |
| Healer | Effective HPS (no overhealing) among sets that last the fight on mana, against a healing-demand profile for each role: **tank** and **group** (owner, 2026-12-07). **Cap, then headroom (user 2026-12-07):** sets that last and cover the demand rank first, by headroom; the rest after, by capped effective HPS (see "Healers" below) | **Priest Holy and Discipline**, quick mode. Milestone 5 started 2026-12-07 on dungeon logs (UBRS); Priest only, and on a model, not a healing sim (below). A spec's rankings ship when the owner merges its handoff PR; Paladin, Shaman and Druid healers stay on SimGear weights. |

### Healers (milestone 5)

**Owner decisions, 2026-12-07:**
- Start milestone 5 now, calibrated from the maintainer's existing dungeon logs, UBRS especially. Re-calibrate after the
  raid that opens 2026-12-09.
- Rank by effective HPS (overhealing excluded), among sets that last the fight on mana (the rule above, unchanged).
- **Cap, then headroom** (user 2026-12-07): sets that last on mana and cover the demand rank first, and among them the
  one with more uncapped effective HPS (headroom) wins; sets that don't cover the demand or don't last come after,
  ordered by capped effective HPS. The tie and noise rule (3 paired SE and 0.05) applies to whichever measure decides.
- Two healing-demand profiles, measured from UBRS boss kills: **tank healer**, the damage the tank takes over time, and
  **raid/group healer**, the damage everyone else takes. Healer sets are simmed against each.
- Aggregates from the logs may be committed to this public repo: per-boss and per-profile demand curves, percentiles,
  kill counts and the like, plus the analysis code. **Never** commit, or print in a PR, a character name, GUID, raw
  log line or per-player breakdown that identifies someone. The healers in the logs are other group members.

**What upstream (v1.0.30) can and can't sim for healers.** Checked 2026-12-07:
- Specs: `HealerPriest` (Holy and Discipline by talents) has heals and two rotations, the "Holy Testing" and "Disc
  Testing" builds (`ui/specs/priest/healer/builds/`). `HolyPaladin` has Holy Light, Flash of Light and Holy Shock but
  no rotation (`sim/paladin/holy/holy_test.go`: "a gear planner, it has no healing rotation"). `RestorationShaman`
  had no heals in the build (it has since v1.0.62, see "Spec status"). `RestorationDruid` has no healing spell code
  at all.
- Incoming damage: none. Healers heal target dummies (`Raid.target_dummies`), which have **no health bar**, so they
  take no damage and every heal lands in full. The `HealingModel` message is the reverse (healing given *to* a tank in a
  tank sim). A dummy can't be given a damage profile.
- Metrics: `UnitMetrics.hps` is raw healing plus shielding; **overhealing can't be measured** (there is no health to
  overfill). Mana is there: `resources` (spent and gained per action), `tto` (time to OOM) and `seconds_oom_avg`.
  With `save_all_values`, `hps.all_values` gives each iteration's HPS, and iteration i is reseeded with seed + i, so
  two sets' iterations pair.
- `sim/core/bulk` ranks on raid DPS only (`ranking.go`'s TODO); a healer's DPS is 0.

So upstream can't sim healing against a demand profile. That path stops there; no upstream PR without the owner.
What is built instead, with no upstream change:

**Demand profiles** (`calibration/healing.go`, `cmd/healcalib`, committed `heal/demand_ubrs.json`). From the logs
(read-only): per UBRS boss and pooled, for both profiles, kill count, fight length, intake DTPS per kill (and per
healer), 5 s window DTPS, biggest hit, a ten-part demand curve, members' maximum health, healing received and its
overhealing; and the kills' healers' observed mana (start, end, low, spent per second, effective healing per mana).
The file states its rules. UBRS in Forever is a **10-player** dungeon: 1 tank and 9 others, with 2 healers in 45 of
46 kills. As measured 2026-12-07 (76 log files, 46 kills 2026-11-24 to 2026-12-06; 28 wipes left out; "/" is p50 / p90
over kills):

| Boss | Kills | Fight s (p50) | Tank DTPS | Group DTPS | Overheal tank / group |
|---|---|---|---|---|---|
| Pyroguard Emberseer | 11 | 19 | 432 / 631 | 518 / 1102 | 25% / 48% |
| Warchief Rend Blackhand | 11 | 46 | 222 / 279 | 358 / 507 | 38% / 49% |
| The Beast | 11 | 58 | 496 / 656 | 432 / 616 | 9% / 40% |
| General Drakkisath | 11 | 61 | 363 / 522 | 569 / 762 | 19% / 35% |
| Lord Valthalak | 2 | 112 | 466 / 547 | 698 / 727 | 23% / 42% |
| All UBRS | 46 | 53 | 370 / 594 | 466 / 746 | 19% / 41% |

The healers (91 healer-kills) healed 326 effective HPS at p50, spent 109 mana/s, ended at 45% mana (p50; 7 under
10%), and gave 47.5% of their effective healing to the tank. Lord Valthalak has 2 kills (8 attempts): too few to lean on.
The tank profile's numbers depend on who tanked and in what gear.

**Raid demand** (#43; `calibration/raid.go`, `cmd/wclheal`, committed `heal/demand_raid.json`). Measured 2026-12-21 from
230 public Warcraft Logs kills since the 2026-12-16 hotfixes, 10 of each Hyjal Summit, Barrow Deeps and Onyxia boss, picked
by a hash from reports spread over the days. Not from the speed rankings: those hold a boss's fastest 250 kills, most
of them 20-40% shorter. Umbrinoth's kills come from its ranking list, which is short enough to be complete. Medians over kills:

| Boss | Kills | Fight s | Healers | Tank DTPS | Group DTPS | One tank healer HPS (n) | One group healer HPS (n) | Mana at end |
|---|---|---|---|---|---|---|---|---|
| Bandalar, Summit Guardian | 10 | 187 | 4 | 856 | 1056 | 354 (15) | 455 (29) | 19% |
| Old Gloomlurker | 10 | 194 | 4 | 738 | 1519 | 564 (8) | 466 (33) | 19% |
| Time-Lost Battalion | 10 | 226 | 4 | 735 | 1218 | 410 (9) | 427 (35) | 20% |
| Sylvestris Dusksong | 10 | 235 | 4 | 764 | 1141 | 422 (10) | 431 (31) | 23% |
| Anara Chillwind | 10 | 166 | 4 | 624 | 1604 | 318 (6) | 434 (36) | 38% |
| Elder Minderel | 10 | 336 | 4 | 734 | 839 | 252 (8) | 358 (36) | 11% |
| Tracker Stillwind | 10 | 186 | 4 | 1014 | 1478 | 425 (13) | 527 (31) | 23% |
| Ancient of Decay | 10 | 143 | 4 | 470 | 690 | 209 (16) | 287 (29) | 50% |
| Gharalis the Abyssal | 10 | 204 | 4 | 684 | 1591 | 527 (2) | 509 (39) | 30% |
| Kathris the Haunted | 10 | 192 | 4 | 394 | 1444 | 388 (1) | 357 (40) | 21% |
| Council of Thorns | 10 | 279 | 5 | 2330 | 638 | 564 (40) | 677 (6) | 10% |
| Nythus the Dreambound | 10 | 242 | 4 | 865 | 2217 | 359 (5) | 586 (42) | 11% |
| The Wild King | 10 | 290 | 4 | 921 | 1128 | 300 (12) | 474 (32) | 10% |
| Well of Sorrow | 10 | 227 | 2 | 714 | 1351 | 884 (3) | 858 (17) | 100% |
| Amethrax | 10 | 206 | 2 | 602 | 592 | 520 (12) | 510 (8) | 15% |
| Ravus and Darlissa | 10 | 201 | 2 | 778 | 724 | 517 (19) | 466 (1) | 25% |
| Elder Tangleclaw | 10 | 202 | 2 | 480 | 458 | 455 (7) | 429 (13) | 19% |
| Del'lynar Songwood | 10 | 214 | 2 | 353 | 618 | 206 (2) | 431 (19) | 43% |
| Umbrinoth | 10 | 501 | 3 | 704 | 1731 | 545 (5) | 783 (25) | 7% |
| Khalith the Dreadspinner | 10 | 205 | 2 | 522 | 661 | 413 (5) | 539 (15) | 15% |
| Sonya Darkhallow | 10 | 314 | 2 | 690 | 555 | 494 (14) | 544 (7) | 20% |
| Chillhowl | 10 | 144 | 2 | 490 | 614 | 418 (9) | 532 (11) | 18% |
| Onyxia | 10 | 458 | 8 | 818 | 1267 | 237 (20) | 228 (56) | 26% |
| All raids | 230 | 220 | 4 | 701 | 1067 | 424 (241) | 441 (591) | 21% |

- **One healer's load** is its logged effective healing per second on everyone, absorbs included. That, not a profile's
  intake, is the demand (`oneHealer`, read by `heal.DemandFor`). At p50: tank healer 424 HPS at 31% overhealing, group healer
  441 at 36%, over 220 s; one healer covers about 22% of the raid's intake (44% in 10-player raids, 22% in 20, 11% in 40).
- **Tank or group healer:** by where at least half of its healing went. There is no clean split in the logs: 241 of 832
  healer-kills are tank healers by that rule, with a median 60% on the tanks, and a healer's share on the tanks is mostly the tanks' share
  of the damage. So the two loads differ little; the profiles differ in targets (one, or the group's 16).
- **Checks:** healing received is 98% of damage taken in the median kill (p10 90%, p90 104%). Resampling the kills moves the
  medians to 206-233 s, 379-452 HPS (tank) and 419-454 (group), 95% interval.
- Healers ended at 21% mana (p50) and spent 115 mana/s. Upstream's rotations spend 91-107 at this length (Discipline 70).

**The switch** is `heal.Reference` (`heal/demand.go`): `UBRS` or `Raid`, for every healer run. `cmd/healcheck -demand raid`
judges a set against either. On the UBRS fight 10 MP5 is worth 0 to 3 HPS and 50 healing power 7 to 30, as the
rotations rarely run out of mana; on the raid fight 10 MP5 is worth 3 to 11 and 50 healing power 3 to 26. Raw HPS against the same specs' logged
healers (gear not matched): Holy Priest 626-679 (logged 613-692), Holy Paladin 408-537 (412-462). Two are off, on either
demand, because of upstream's rotation: Discipline 287-338 (505, 21 healer-kills) runs dry sooner than real ones, and
Restoration Shaman 1,046 (512), whose Chain Heal always finds three hurt targets.

**The model** (`heal/model.go`). Upstream sims the set casting its healing rotation for the boss's median fight
length; the demand is applied after the sim:
- the set's raw healing per mana is its raw healing over mana spent; the mana it has over the fight is its maximum mana
  plus every mana gain the sim logged (regen, potions, runes, buffs);
- it **lasts** when that mana pays for the demand's effective healing at the profile's observed overhealing:
  demand × seconds / (healing per mana × (1 − overheal)) ≤ mana available;
- its **effective HPS** in each iteration is min(demand, raw HPS × (1 − overheal)), and a set that doesn't last is held
  to what its mana pays for, so it loses to any set that lasts;
- its **headroom** is the same uncapped, raw HPS × (1 − overheal);
- it **covers** the demand when it lasts and its mean headroom reaches the demand.

**Ranking: cap, then headroom** (`heal.Compare`, user 2026-12-07). Two sets that both cover the demand are compared on
headroom; any other pair on capped effective HPS, so a set that covers beats one that doesn't by what that one falls
short. Either way the deciding measure's paired per-iteration difference and its SE go to the search, whose tie rule
reads them as it reads DPS. A covering set against a non-covering one whose shortfall is within the noise ties.

The demand is one healer covering the profile's whole intake (UBRS) or one healer's logged load (raid) at the chosen
percentile (p50 by default). The fight puts the healer with target dummies for the members it heals (tank:
1; group: the profile's members less the healer, so 8 in UBRS, 16 in raids), the reference raid's buffs (§4), and a boss
that hits nobody. The rotation is upstream's fixed one: it doesn't downrank to the demand, so its healing per mana is the rotation's, not a real healer's.

**Search** (`heal.Racer`, a `search.Racer`). Each set is one upstream sim of a fixed number of iterations (500 by
default) at the run's seed, scored per iteration; challengers are compared to the baseline by **paired per-iteration
differences** at common seeds. The deciding measure (above) replaces DPS everywhere the search reads a race, and the
best set's reported figure is its capped effective HPS; the tie rule is unchanged in number: a win needs more than 3 paired SE and more than 0.05 HPS. K, the slot-by-slot step, rows (step 5) and near
alternatives (step 5b) work as they are, rings and trinkets included (their rows are keyed by the export slot,
`finger` and `trinket`, which emit writes under 11 and 13; issue #5 was healcheck printing them by position). Not
adapted: no adaptive culling (every set runs all its iterations), so the exhaustive check (step 3) is out of reach and
healers run **quick mode only**: a local Holy run (K 5, 500 iterations, both profiles) is about 3,500 sims in 2
minutes, while step 3's 16k combinations per profile would run each in full. `cmd/healcheck` is the local quick check:
every healer spec's status, upstream's pre-raid priest gear judged against every boss and profile, and with
`-candidates` the quick search.

**Healer runs** (`cmd/prepped-sim`, `run.yml`; issue #4). A spec in `heal/specmap.json` runs through `cmd/prepped-sim`
and so the Run workflow, on the healer racer instead of the bulk one (`cmd/prepped-sim/healer.go`). **One run per
spec ranks both profiles** (decision 2026-12-07, this PR; a map row's `profiles` can name one, as Restoration Shaman's does): the tank healer demand, then the group healer demand, each
the pooled UBRS bosses at `-demand-pct` of the kills (p50 by default), `-iterations` per set (500), the run's seed. Each
profile gets the quick search with rows and step 5b, the hiding filters' cases and the allowing ones; both go into
the spec's one file as two encounters, so one dispatch makes one handoff PR. `-exhaustive` and shard jobs are refused
with the reason. Not run for healers (the healer racer can't race them): the enchant pass and enchant values (rows are
unenchanted) and consumable values; Prepped keeps weights there. Prepped's consumable plan is worn, as for DPS.
`report.md` opens with a note that its figures are effective HPS and the two demands. The handoff opens healer PRs as
drafts (it marks every non-exhaustive run so); the owner's merge is the model's acceptance.

**Memo** (`heal.Memo`). `engine.Memo` keys DPS races by the bulk racer's seed, precision and plan; the healer racer's
races are all made from its sets' sim outputs, so `heal.Memo` remembers those, keyed by every input of the sim (player,
consumable plan, seed, iterations, fight length, target dummies, set), with `engine.Memo`'s file contract: a stage
writes `-memo-out`, a later one reads `-memo-in`. In the staged workflow a healer run finishes in its prepare stage (an
empty plan); any later stage replays every sim (checked locally: 3,531 sims, then 0 on replay, identical bytes). The
memo also sims a set raced twice at once only once.

**First result (2026-12-07, local, Holy and Disc on upstream's pre-raid gear, p50 demand).** Holy lasts on every boss
and profile but Lord Valthalak's group profile, covering the demand in all but two (Valthalak group, Emberseer group,
where it casts too little). Disc (`disc_testing`, raw healing per mana 2.9 to 3.4 against Holy's 5.5 to 7.0) lasts on 3 of 12. On
the capped rule alone, a Holy quick search (K 3, pooled tank profile) found **every row ≈ best**: when every candidate set
covers the demand, they all score the demand. The user chose cap, then headroom (2026-12-07). Rerun the same day (300
iterations, seed 20261207): the rows separate. In 11 of the 12 slots with rows, each challenger loses outside the tie
group (for example back −5.6 ± 0.2 and −6.1 ± 0.9, hands −0.5 ± 0.0 and −3.3 ± 0.4); on wrist both challengers are
+1.4 ± 0.9 and +1.1 ± 0.9, inside it, so they stay ≈.

**Spec status:**

| Prepped spec | Status |
|---|---|
| Priest HOLY | Simmed (`holy_testing` build, HolyTalents). Confidence unsure: upstream calls the build a testing build; race Undead is the build's, not an owner choice. |
| Priest DISCIPLINE | Simmed (`disc_testing` build, DiscTalents). Same caveats. Its shields count as raw healing, absorbing nothing. |
| Paladin HOLY | Simmed (`holy_testing` build from upstream 7720fb1, HolyTalents; owner 2026-12-14). Confidence unsure: upstream calls the build a testing build; race Human is the build's. Filed as `PALADIN_HOLY` (`data/sim/PALADIN_HOLY.lua`): `HOLY` is the Priest's. |
| Shaman RESTORATION | Simmed, **group profile only** (#37; wowsims/forever#1323, first in v1.0.62). Upstream has no build file for it, so the row copies the page's defaults: `chain_heal.apl.json` (read from the checkout; the rotation `spec.ts`'s `autoRotation` returns, `mana_first` being the other preset), RestorationTalents, DefaultConsumables, and race Dwarf, the class's first, which the page takes when the preset sets none. `heal/preset_test.go` fails when a copy is no longer upstream's default. Confidence unsure. Not ranked against the tank profile: on its one target Chain Heal can't bounce (open question, §12). Upstream's rotation never casts Water Shield, though its talents have it, so crits return no mana. Filed as `SHAMAN_RESTORATION`: `RESTORATION` is the Druid's too. |
| Druid RESTORATION | Not simmed: no healing spells upstream. Needs upstream work. |

**Output** (`emit`): a healer run has `role = "healer"`, `profile` (`"tank"` or `"group"`, also its encounter key),
`metric = "hps"`, `demand` (which measured demand it was ranked against, worded for Prepped's provenance: "466 HPS over
53 s, median of 46 UBRS boss kills"), `class` (`"PRIEST"`) and `hps` in place of `dps`; every figure in it is effective
HPS. A run that names a class is that class's only in Prepped: `HOLY` and `RESTORATION` are two classes' spec keys. A
run without a role is DPS, written as before, with no class. Both profiles' runs are in the spec's one file
(`data/sim/HOLY.lua`, `data/sim/DISCIPLINE.lua`), which Prepped's toc lists.

**Prepped** (Prepped #29, healer half): a Holy setup reads the group healer run by default, a Discipline setup the tank
healer run; the setup table's AoE box is their "Tank" switch (stored as `healProfile`). Rows read "-4.2 HPS" (absolute,
not a share of the best set), and the provenance states the demand, "UBRS boss kills" and "model: healing against
measured demand, not a full healing sim". See Prepped's `docs/prepped-sim-spec.md` §10.

### Tanks (milestone 4)

**Ranking encounter: upstream's (owner 2026-12-19, "match upstream").** Every tank spec now runs against upstream's
default tank encounter, the one a fresh Protection Warrior, Protection Paladin or Feral Bear session loads since upstream
9576f59141 (v1.0.104): the **Barrow Deeps/Umbrinoth** preset (`sim/encounters/umbrinoth_ai.go`), with its adds (12 Fel
Imps, an Enraged Felguard, 8 Felhunters) and **its healing model** (828 HPS, cadence 0.81 s ± 2.44, absorb 0.0255, 6 s
burst window, Inspiration 0.244; the boss's AI shapes that budget over the fight's phases, EV-0317). `tank.Umbrinoth`
builds it from upstream's preset registry (`core.PresetEncounters`) and adds what upstream's UI adds when it applies
the preset (`ui/sim/raid/umbrinoth.ts`, `apply_build.ts`): **493 s ± 22** (the logged kill times), `ENCOUNTER_DEFAULTS`'
execute proportions (0.2, 0.35), the boss's zone (The Barrow Deeps, 16871) and its areas (Haunted, Cavernous), the
player tanking (`tanks = player 0`) and no target dummies. `TestTankRequestIsUpstreamsUmbrinoth` reads every one of these
off the upstream checkout (its `db.json` preset, NPC and zone, and `umbrinoth.ts`), so an upstream change fails the
test until the constants follow it. The spec map no longer carries a healing model; every tank takes the preset's, as
upstream's UI gives it to every tank spec. Consumables stay Prepped's plan (upstream's new Protection Warrior
`BiSConsumables` default is not copied: Prepped's plan is the whole plan).
- **Kept:** ranking by TMI among sets at or above the **threat floor** (`-tank-floor` overrides it). Upstream has no floor.
- **The floor, refit** (owner 2026-12-19: "recalc from top 80% public logs since nerf"): `cmd/wclfloor` writes
  `calibration/umbrinoth.json` from the public Warcraft Logs speed rankings for Umbrinoth (encounter 3488): the kills
  since the December 16 raid hotfixes, the fastest 80% of them, each kill's floor by the UBRS rule below (the top
  non-tank's own damage per second on the boss, pets left out, over 110% melee or 130% ranged: Mage, Warlock, Hunter,
  Priest, Balance, Elemental), and the floor at their 90th percentile. On 2026-12-19: 34 ranked kills, 33 since the
  hotfixes, 27 kept; per-kill floors p10 718, p50 822, p90 **932 TPS** (was 589 from UBRS), max 1002. The top non-tank was
  a Subtlety Rogue in 16 of the 27. Rerun it as kills come in. The raid keeps the reference raid's buffs
  and debuffs (owner 2026-12-19: the debuff strip is gone, below); `InFrontOfTarget` stays on.
- **Removed:** the log-fitted Custom Boss model (`tank.Model`, `Pool`, `Tune`, `Reference`, the "UBRS pooled" ranking
  boss), `tank.RaidHitScale` and `-tank-hit-scale` (and run.yml's `tank_hit_scale` input), and `cmd/tankcheck` (it
  checked that model against the logs). `cmd/calibrate`, package `tanklog` and `calibration/ubrs.json` stay as the
  history of the UBRS floor; tank runs read `calibration/umbrinoth.json`. The sections below on the boss model, raid-sized hits and the model-vs-log check are the history
  of the 2026-12-07 to 12-19 design.

**Owner decisions, 2026-12-07:**
- Start milestone 4 now, calibrated from the maintainer's existing dungeon logs, **UBRS** especially. Re-check against the raid
  that opens 2026-12-09.
- **Rank by TMI** among sets whose threat per second is at or above a floor.
- **Raid-sized hits for every tank** (owner, 2026-12-08): the ranking boss swings `tank.RaidHitScale` (2.6) times the
  UBRS fit, healing scaled with intake, so Defense is valued as against a raid boss (run 48153554632: +27 Defense in the
  bear's best set). Was 1.68 from upstream's level 63 Custom Boss target (BWL-anchored); 2.6 from the Forever raid logs
  (owner, 2026-12-10: Hyjal bosses hit tanks about 2.6× as hard as UBRS's). One value for every tank spec.
- **Threat floor from the logs:** the threat needed to stay ahead of the top DPS in the UBRS logs, with the usual pull margins:
  110% in melee range, 130% at range.
- **TMI is computed in `prepped-sim`** from single sims' metrics (upstream's `UnitMetrics` reports TMI per iteration). No upstream
  PR, and nothing depends on upstream's bulk ranking for tanks.
- **Aggregates from the logs may be committed** to this public repo (per-boss averages, percentiles, kill counts and the like) with
  the script that makes them. **Never** a character name, GUID, raw log line or per-player breakdown that identifies someone, in a
  commit or a PR.

**Calibration** (`cmd/calibrate`, package `tanklog`) writes `calibration/ubrs.json` from the logs, read only. For each kill
(a successful `ENCOUNTER_START`..`ENCOUNTER_END`, deduplicated across the archive's copies) the **tank is whoever took most of the
boss's melee attempts**, not assumed to be the maintainer. Its class comes from the spells it cast (Maul, Revenge, Holy Shield...).
Per boss it records: the melee on the tank (attempts, the effective swing timer on the tank, outcomes, each landed swing's damage
before armor, the boss's logged attack power), every boss spell on the tank, the tank's armor and the healing it took by class,
an armor check, and the top DPS on the boss. The file holds aggregates only, with its provenance (log date range, file and kill
counts). `cmd/calibrate` refuses to write output that contains a GUID or any player name it read.
Kills (2026-11-24 to 2026-12-06): Pyroguard Emberseer 11, Warchief Rend Blackhand 11, The Beast 11, General Drakkisath 11,
Lord Valthalak 2. That is 46 distinct kills; the archive holds about twice as many copies.

| Boss (level) | Swing on tank | Swing base mean ± sd | Melee taken/s | Spells on tank (taken/s) | Bear kills: armor p50, DTPS |
|---|---|---|---|---|---|
| Pyroguard Emberseer (60) | 2.19 s | 1372 ± 171, **fire** | 359 | Fire Nova 48, Fire Shield 29, Flame Buffet 12 | 12302, 578 |
| Warchief Rend Blackhand (62, with Gyth) | 2.93 s | 1415 ± 364 | 117 | 7 spells, 85 in all (Flame Breath, Acid Breath, Whirlwind, Freeze...) | 11502, 222 |
| The Beast (62) | 2.78 s | 2299 ± 256 | 184 | Fire Blast 163, Immolate 74, Fireball 36, Flamebreak 22 | 11263, 530 |
| General Drakkisath (62) | 4.46 s (Conflagration moves him off the tank) | 2373 ± 318 | 165 | Flamestrike 74, Thunderclap 57, Conflagration 36, Cleave 33 | 6661 (Pierce Armor), 449 |
| Lord Valthalak (63) | 2.49 s | 2590 ± 288, crushes | 297 | Shadow Staff 89, Shadow Bolt Volley 35, Shadow Wrath 16 | 11043, 549 |

**Armor (ledger candidate):** on the bosses' plain physical hits, the logs' reduction (1 − taken/base) matches **upstream's**
formula, A / (A + 400 + 85 L) with the 75% cap, not Classic's level-60+ formula: bears 0.669 logged against 0.658 by upstream's
formula on Rend, 0.680 against 0.657 on The Beast (Classic's would give about 0.60). Warriors sit 5-6 points above upstream's
formula, about what Defensive Stance's 10% adds. No logged hit came near the 75% cap.

**Boss model** (package `tank`): upstream's Custom Boss preset (ID 100000, `sim/encounters/custom_boss_ai.go`), whose inputs are
filled from the calibration:
- **Melee:** each swing's damage before armor is even on [min, min × (1 + spread)] with the logs' mean and standard deviation,
  with no boss attack power (the logged swings already carry the groups' debuffs), at the logged attempt rate on the tank (time
  the boss spent on others, casting or stunned is in it), without parry haste. Level 63 can crush.
- **Physical specials** (Cleave, Mortal Strike, Whirlwind...) are **folded into the melee** as extra swings with the same damage
  per second before armor. Upstream's Cleave can't stand in: every magic cast pushes the cleave past the next swing. Their spikes are lost.
- **Spells** of other schools become one **magic spell** of the school that did most of that damage, even on [min, max] with the
  logs' mean and spread. `Tune` sims the model once and scales the swing timer and the spell's size so the sim's attempts and
  damage per second before mitigation match the logs (upstream reads cooldowns in whole seconds).
- In a tank request (`tank.Profile.Apply`) the player tanks it, a healing model heals it, and (until 2026-12-19) the raid kept
  its buffs but dropped the debuffs that cut boss damage or swing rate (Demoralizing Roar and Shout, Thunder Clap, Curse of
  Recklessness, Insect Swarm, Scorpid Sting, Hex of Weakness, Demoralizing Screech, Vindication), since the logs already
  carried those. Owner 2026-12-19: on Umbrinoth the strip is gone and tanks get the reference raid's debuffs (Curse of
  Recklessness stays off there, as for every spec: up in almost no logged kill). The raid also gets Fire Resistance Aura for
  every tank (owner 2026-12-19: upstream's Feral Bear Umbrinoth build has it; Prot Warrior's and Prot Paladin's don't).
- **The ranking boss** (until raid logs exist): one model **pooled** over the level 62-63 UBRS bosses with physical melee (Rend,
  The Beast, Drakkisath, Valthalak; not Emberseer, whose melee is fire), at the reference level 63, 5 min ± 20%. Healing:
  the logged healing per second on that class's tanks of those bosses (394 HPS for bears), with upstream's healing model preset
  for the spec (cadence, absorb share, 6 s TMI window).

**Model-vs-log check** (`cmd/tankcheck`). Each bear-tanked kill is simmed with its tank's logged gear and enchants
(`COMBATANT_INFO`), the tank spec map's talents and rotation, no buffs, the kill's length, the boss's model at its logged level,
and healing at the kill's logged rate. The mean damage taken per second must match the logs. **Tolerance, set 2026-12-07 before
the first run:** within 10% of the logs, or within 2 standard errors of the logs' kill-to-kill mean, whichever is wider.
First run, 2026-12-07 (2000 iterations per kill, seed 20261207):

| Boss | Bear kills | Logs DTPS (SE) | Sim DTPS | Diff | Result |
|---|---|---|---|---|---|
| Pyroguard Emberseer | 5 | 577.8 (43.2) | 566.7 | −1.9% | pass |
| Warchief Rend Blackhand | 6 | 221.5 (13.6) | 219.9 | −0.7% | pass |
| The Beast | 5 | 530.3 (20.7) | 548.3 | +3.4% | pass |
| General Drakkisath | 5 | 449.2 (30.2) | 372.2 | −17.1% | **fail**: Pierce Armor (below) |
| Lord Valthalak | 1 | 549.5 | 539.9 | −1.7% | pass |
| **UBRS pooled** (the ranking boss, all 17 kills) | 17 | 398.6 (35.5) | 409.7 | +2.8% | pass |

The same check on **warrior**-tanked kills (`-class warrior`) runs high everywhere: Emberseer +37.7% (fail), Rend +21.2%,
The Beast +8.4%, Drakkisath +14.1%, Valthalak +34.0% (fail; 1 kill), pooled +18.3% (passes only on the 2 SE rule). The cause
isn't found yet. On Emberseer, whose melee is fire, the warriors took 270 melee damage per second in the logs against 384 in the sim.
That points to resistance the check doesn't give them: a group's Fire Resistance Aura or totem, or a potion. The check runs with no buffs.
Other suspects: upstream's warrior APL keeps Shield Block up less than the logged warriors did; the logged warriors
used Last Stand, Shield Wall or a shield swap; or the spec map's talents differ from theirs. **The warrior ranking is not
checked until this is explained.** No paladin-tanked kills were in the logs then. 2026-12-10: see "Warrior and paladin
check" below.

**Threat floor:** each kill's floor is the most threat per second any other player made on the boss (1 threat per point of
damage, no class threat modifiers, so the floor errs high) divided by their pull margin (1.1 melee, 1.3 ranged). Across the 46 UBRS
kills those floors run p10 385, p50 458, p90 589, max 651. **The floor is the 90th percentile, 589 TPS.**
`-tank-floor` overrides it.

**TMI ranking** (`engine` tank mode, `Racer.Tank`). Every tank race runs its own lanes on upstream's lane runner, all at the
same seeds, and compares each challenger with the baseline by paired differences of the tank's per-iteration TMI. That is the
bulk ranking's rule with TMI in place of DPS. The search is unchanged: K, exhaustive, near ties, filter cases, the enchant pass
and the memo (its key holds the tank profile).
- TMI is on SimulationCraft's scale, upstream's × 1000. About 1000 is 1% of max health lost net in a bad 6-second window.
- The search reads a set's score as −TMI, so Delta = baseline TMI − challenger TMI (positive: less damage taken).
- **Ties and noise:** the same rule as DPS. A swap wins only past 3 paired standard errors and `MinWin`. Lanes run from 1000
  iterations until each challenger's paired difference is settled (3 paired SE apart) or measured to the tie margin (its 95% ±
  within the precision's share of the baseline's TMI), capped at 40000. A settled challenger leaves the race (owner
  2026-12-22), about 28% less work at 2% and 60% less at 1%, estimated from the 2026-12-20 bear and Paladin rows.
- **The floor decides first:** a set under it loses to one at or above it by `search.BelowFloor`. Two sets both under it are
  compared by paired TPS (threat first) until one clears it.
- Tank rankings never come from upstream's bulk ranking.

**Outputs:** a tank run's `data/sim/<SPEC>.lua` entry carries `role = "tank"`, `metric = "tmi"`, `tmi` (the best set's), `tps`,
`floor` and `boss` in place of `dps`. Its `slots`, `near` and `consumables` figures are TMI differences against the best set (negative: more damage
taken). Items whose set falls under the floor go to `belowFloor = { [itemID] = true }` and are never ranked. Run it with
`prepped-sim -spec "Druid FERAL_BEAR" -tank calibration/umbrinoth.json ...` (the calibration gives the floor; the encounter is
upstream's Umbrinoth); the tank spec map is `tank/specs.json` (§4's map holds
DPS specs).

**Shipping: every tank spec** (owner 2026-12-10, #39; from 2026-12-07 to 12-10 the bear only, #12). `tank/specs.json`
marks every row `ship`; the Run workflow's action runs a shipping tank spec with `-tank calibration/umbrinoth.json` through the
same staged workflow and handoff as any spec, and refuses a row not marked ship, an exhaustive tank run and K below 8.
Each spec's file is `data/sim/<key>.lua` and its handoff branch `sim/<key>`, where the key is the row's `key` if it has
one, else the spec name: Warrior and Paladin both have PROTECTION, so their rows say `WARRIOR_PROTECTION` and
`PALADIN_PROTECTION` (`tank.Key`; run.yml's handoff step reads the same field). Prepped has to look those keys up
(`ns.SimRankings.WARRIOR_PROTECTION`) and list the two files in its toc before their first handoff lands.
Open for the owner (#39): the reference races (Orc and Human are upstream's placeholders, and Orc is Horde while the runs
are Alliance), and whether Protection Paladin takes v1.0.34+'s preset (talents `-05302102313501531-50233000201` and
Protection Warrior's healing model; its row keeps v1.0.30's). Protection Warrior's row already has that healing model:
it is the one v1.0.34 gave every tank. The bear keeps its own (#41). (Superseded 2026-12-19: every tank takes the Umbrinoth preset's healing model, above.)

**Warrior and paladin check, 2026-12-10** (#13, #39). Logs now run to 2026-12-09: 68 distinct UBRS kills (34 warrior-,
29 bear-, 4 paladin-tanked, 1 by a tank of unknown class; copies across the archives counted once) and 2 Hyjal Summit kills (Bandalar and Old
Gloomlurker, both warrior-tanked; Ancient of Decay was wipes only). No Barrow Deeps or Onyxia pulls are in the logs.
What the logs say about the 12-07 warrior gap (+18.3% pooled), without new sims:
- **It is not the warriors' sheet.** Upstream's unbuffed sheet for each logged warrior's own gear and the spec map's
  talents gives 6100-6450 armor against 5900-8600 logged in UBRS (per-kill medians; buffs and Greater Stoneshield on top, as
  for the bears, whose logged armor is 2-6% over the sheet), 9-11% dodge, 12-15% parry and 12-15% block. Physical hits on
  warriors lose 0.59 of their base on average, which is upstream's armor formula with Defensive Stance's 10%.
- **Half of it is magic.** Pooled, the sim's magic on warriors was 179.7/s against 151.7 logged (+28/s, +18.5%), the
  melee 188.6 against 169.1 (+19.5/s, +11.5%). The model's one magic spell is fitted to every tank class's kills of a
  boss, bear kills included, and the logged warriors take 15-45% less boss magic per second than the logged bears on
  every UBRS boss (Emberseer 86 against 123, Rend 32 against 59, The Beast 247 against 291, Drakkisath 95 against 114,
  Valthalak 123 against 196). Defensive Stance's 10% is in the sim; partial resists are about the same for both classes
  (Emberseer's fire: 0.15 of warriors' spell base resisted against 0.12 of bears'). The rest is play the model doesn't
  have (on Rend, boss spells land on warriors at 0.18 a second against 0.25 on bears, Gyth's Corrosive Acid Breath 0.08
  against 0.11; ground effects like Flamestrike).
- **The melee half is mostly active blocking.** About half of every boss swing on a logged warrior is a partial block
  (Rend 0.47, The Beast 0.54, Drakkisath 0.51, Valthalak 0.56, Hyjal 0.52-0.60 of attempts): the logged warriors cast
  Shield Block 8.9 times a minute in UBRS and 10.8 in Hyjal, every 6-7 s. Upstream's default warrior APL casts it only
  at 40 rage or more, or to set up Revenge. A block takes off about 78 (the logs' average, 54-111 by tank), so this is
  worth a few percent of melee; the rest is avoidance on few swings (Emberseer: 80 logged attempts over 10 kills, 36% avoided
  against about 30% on the sheet).
- **Emberseer** (+37.7%, fire melee): no blocks either way (fire swings are never blocked in the logs), so the gap there
  is the avoidance sample above and fire resistance (0.17 of the warriors' fire swings resisted against 0.125 of the
  bears'). Six kills then, ten now.
- **Next** (queued locally, runs only with WoW closed): `tankcheck -v` now prints each boss's melee outcome table and
  the tank's Shield Block or Holy Shield casts a minute for log and sim, so the Shield Block rate and the block share can
  be compared directly; then the same check on the 12-09 calibration for warriors and paladins (with the paladin's
  v1.0.30 and v1.0.37 presets).
- **Paladin:** 4 kills (Rend, The Beast, Drakkisath twice). Logged sheet armor 6520-6744 against upstream's 6311-6326
  for the same gear; Holy Shield 4.8 casts a minute; 0.25-0.67 of swings partially blocked. The logged paladins use Seal
  of Fury and have Iron Creed, Shieldsworn, Redoubt, Reckoning and Templar's Bulwark, all of which upstream models.
- **Raid hits** (#6): Hyjal's two bosses swing 6712 ± 435 and 6284 ± 364 before armor every 3.35-3.39 s at level 63,
  about 3 times UBRS's pooled swing per hit and 2.6 times per second; `tank.RaidHitScale` is 1.68 (BWL-anchored). One
  kill each, and the shipped bear's model is the owner's call (#41), so nothing here changes it.

**Tank run settings** (#12, 2026-12-07):
- **Quick mode, K 8.** At K 2 quick mode missed Feralheart: its best piece per slot ranks up to 5th by weights (chest 1st,
  hands, head and wrist 2nd, feet and waist 4th, legs and shoulder 5th), and step 2's set groups only try pieces in each slot's
  top K. CI runs on the same inputs: **K 5**, 40.6 min (98 sims), and **K 8**, 42.1 min (103 sims), found the same best set,
  with no `MISS` line; K 8 costs 4% more and leaves room for the weights to move. Exhaustive is refused for tanks: tank races
  cull nothing, so step 3 would race its whole field (2^n combinations, n about 16).
- **Precision 2%** unless `-precision` is given (`tankPrecision`): TMI varies far more per iteration than DPS, and at the DPS
  default of 0.2% most lanes would run to the 40000 cap. At 1% the paired SE of a row or near alternative was about 6-7 TMI
  (UBRS model). Owner 2026-12-20: 2% (about a quarter of the iterations), because on Umbrinoth (22 targets, 493 s) the
  bear's 1% run spent 2 h 32 min on the search and 1 h 17 min on the allowing cases and hit GitHub's 6 h job limit in
  prepare (runs 50611540774, -542822, -544963, all cancelled). More near ties are the cost.
- **Rows at 1%** (`tankRowPrecision`, owner 2026-12-22): at 2% items had to differ by about 2.5-3% of TMI to be told
  apart, and most of a bear's rings and trinkets read "≈ BiS". The rows and the wide check's deciding races (§5 step 2b)
  run at 1%; the search stays at 2% (`search.Refiner`).
- **Near-tie window: the shared 0.5%** (owner 2026-12-07), about 7 TMI on the first run's 1405. It sits near the TMI
  noise (the near alternatives' paired SE was 5.8-7.0 TMI at 1% precision), so bear near ties will be rare; accepted. It
  replaced a provisional 20 TMI (`NearTMI`, the tie rule's 3 paired SE).
- **Potions** (cause of the first run's Major Healing Potion at -272 TMI and Greater Stoneshield at exactly 0): not an
  upstream bug, and no bear-form drop. Both are upstream **defensive** potions, which fill one `ConsumesSpec` slot, so only the
  plan's first is drunk (Prepped's plan lists Major Healing Potion first). Valuing a consumable as "the plan without it" then
  measured Stoneshield taking the slot when Major Healing Potion was removed (so Major Healing Potion read as a loss) and
  nothing at all when Stoneshield was removed (0). Each alone takes damage off the bear (a test bear: Major Healing Potion
  +610, Stoneshield +8680 TMI). **Fix** (`profile.Exclusive`, `search.ConsumableValues`): rows of which upstream uses only
  the first (one single slot, or one upstream group key) are an exclusive group; in tank mode every potion is one group (the
  bear APL drinks an offensive potion only without a defensive one, and potions share a cooldown). Each member is raced with
  the group's other members out against the whole group out. The search's own plan puts the group's most valuable member
  first (`search.BestFirst` on the weights' set, so every job of a staged run agrees): for the bear, Greater Stoneshield.
  Cat's plan has no exclusive group, so DPS values race as before.

**First bear run on CI** (2026-12-07, run 47941793950, handoff off, prepped-sim `d341234`, Prepped main `1d52a7d`, upstream
v1.0.30, seed 20261204, K 5, quick, precision 1%, 4-core runner): best set **1405 TMI** (1409 measured alone), **1800 TPS**,
floor 589, so nothing fell below it. Wall time 40.6 min (search 24 min, filter cases 12 min, enchant values 4 min). Best set:
Feralheart Faceguard, Armor, Grips, Waistguard and Wristguards (5 pieces), Sentinel's Leather Pants, Highlander's Leather
Shoulders and Boots, Stalwart Cloak, Artifact Seeker's Pendant, Ring of Protection, Ouroboros Ring, Stormpike and Frostwolf
Insignia Rank 6, Unyielding Maul, Idol of Brutality. +272 ± 17 TMI better than the weights' own set. Near ties: Feralheart
7 pieces (Treads and Legguards, +12.7 ± 6.8, inside the tie group, so 0), 8 pieces (-0.8), Highlander's Lizardhide 2 pieces
(-9.4). Consumables: Flask of the Titans +270, Greater Stoneshield +174, Elixir of the Phalanx +122, Rumsey Rum +61; Major
Healing Potion -1.6 ± 11 and Mighty Rage -17 ± 11 (both inside the noise: drunk on cooldown at full health, or rage);
damage-only consumables (stones, Firewater) are exactly 0, since TMI doesn't depend on damage dealt.

**Tank specs** (Prepped's tank specs; no shaman tank spec in Prepped):
Local quick check, 2026-12-07. Each run used Prepped's candidate and consumables export, K 2, precision 1%, 5 rows per slot, on
a loaded desktop. All three ran to the end and wrote a tank `SimRankings.lua`.

| Spec | Reference race, talents, rotation | Best set TMI | Best set TPS | Wall time | Status |
|---|---|---|---|---|---|
| Druid FERAL_BEAR | Tauren; -50230332123110125511-055 (upstream v1.0.37, owner 2026-12-11; the numbers here are from 050022-5023030212310112501-055); upstream `adaptive` APL | 2296 | 1823 | 29 min | Boss model checked (bear logs). Quick mode misses Feralheart combinations (`MISS` lines) |
| Warrior PROTECTION | Orc (upstream's, owner 2026-12-11); upstream's Balanced talents; default APL, Defensive Stance | 2597 | 1478 | 16 min | Runs. Boss model **over-predicts warrior damage taken** (above; 2026-12-10 check). Misses Battlegear of Heroism combinations at K 2 |
| Paladin PROTECTION | Human (upstream's, owner 2026-12-11); upstream v1.0.37 talents; default APL | 2514 | 1301 | 38 min | Runs. 4 paladin-tanked kills by 2026-12-09, check queued. Misses Soulforge combinations at K 2 |

No best set came near the 589 TPS floor, so nothing fell below it in these runs.

**Not modelled yet, or open** (the first three are the retired UBRS model's, 2026-12-19):
- Drakkisath's **Pierce Armor** (−75% armor) and **Rage**: the Custom Boss has no armor debuff, so his check fails. The ranking
  boss pools his swings before armor, so the debuff is left out there too.
- Spikes from physical specials (folded into the melee). One magic spell per boss stands in for all of its spells.
- `RaceTop` in tank mode races every row: no early culling. Exhaustive tank runs cost the full field; tanks run quick mode.
- ~~Near ties use the DPS bound~~: **done** (#12), the shared 0.5% (owner 2026-12-07).
- The change report (`report`) still labels figures DPS. Chance of death is not used.
- ~~The healing model's HPS is a fixed logged average~~: on Umbrinoth the preset's healing model and the boss's AI
  set it (828 HPS reference, shaped by phase, 2026-12-19).
- Umbrinoth runs 493 s with 22 targets against the old 300 s with one: tank runs cost more per iteration. Check the first
  CI tank run's wall time against the 40-min figures above.
- ~~Potions in tank mode look wrong~~: **fixed** (#12, "Tank run settings" above): exclusive potions.
- ~~Quick mode at K = 2 misses tier-set combinations~~: **fixed for the bear** (#12): K 8. Warrior and paladin (Battlegear
  of Heroism, Soulforge) need their own K check on their first runs (#39): K 8, then look for `MISS` lines.

## 7. Tiers

Owner decisions, 2026-12-10 (supersede the earlier cumulative-tier plan):

- **Raids are filters, not tiers.** Each raid (`onyxia`, `hyjal`, `barrow`) is its own tick in Prepped's Raid loot box,
  off by default; a raid's drops count toward BiS only while it is ticked. There is no tier selector.
- **One raid case per spec.** The run adds one filter case: the reference's candidates plus every raid's loot (keys
  are the reference's filter states plus all raids, e.g. `barrow+darkmoon+hyjal+onyxia+profession+pvp`). Best set,
  near ties and **per-slot rows** (#48, 2026-12-11: narrowed for DPS specs, full for tanks and healers, as §5 step 5),
  raced against the raid case's best set and written under that case (`cases[n].slots`). Until Prepped reads them it
  ranks raid items by weights, as before.
- **Partial raid mixes** use that case's best set: Prepped keeps its pieces that are still allowed and fills the
  slots whose pick came from an unticked raid by weights.

### When a new raid opens: rerun everything and recheck

Do all of this every time a raid (or a raid's loot) is added:

1. Add its loot to Prepped (`tools/build_raid_loot.py`, `Prepped/data/RaidLoot.lua`) and its filter name to the raid
   case key here and in Prepped's `Sim.filterKey`.
2. Bump the upstream pin if a newer wowsims/forever release models the raid's items.
3. Rerun **every** spec in `.github/sim-specs.txt` (rerun-follow or a dispatch per line), not only the ones whose
   gear looks affected: a new raid changes every spec's best set.
4. Every DPS spec keeps its sim (owner, 2026-12-11; #47). The earlier rule dropped a spec's sim while weights-only BiS
   cost under 1% of the sim's best set. The recheck (setrace run 48903002025, v1.0.37) found only Feral Cat (0.50% /
   0.60%) and Shadow (0.68% / 0.83%) under 1% on both the reference and the raid case, too thin a margin to drop.
   Tanks and healers keep theirs too. Rerun setrace (`.github/workflows/setrace.yml`) whenever Prepped's weights or the
   upstream engine change, and after each raid rerun. It is the gate for retiring overrides in #48.
5. Record the result and any spec dropped or added in this section.

### Weekly rerun

Owner decision, 2026-12-11 (#48): every line of `.github/sim-specs.txt` reruns weekly, Tuesdays at 9pm US Pacific, but
only when a sim input changed since the last full rerun; otherwise nothing runs. Owner decision, 2026-12-13:
prepped-sim always follows the latest wowsims/forever release, and Tuesdays are when the version moves.
`.github/workflows/weekly-rerun.yml`, two jobs:

- **Gate** (`.github/scripts/upstream-gate.sh`): the wowsims/forever tags newer than the pin, newest first, at most 3
  (upstream ships several a day; the week checks once). For each, prepped-sim checked out against it as `test.yml`
  does: upstream at the tag beside it, its protos generated, `go.mod` and `UPSTREAM_TAG` moved to it, then gofmt,
  `go vet` and `go test`, then Prepped's item data from that tag's db.json (`item-data.sh`: Prepped's own generator, which
  refuses a tag that lost over 5% of a class's items). The first that passes is the **week's tag**; none passing (or none newer), the week stays on
  the pin. Logs go to the run's `gate-logs` artifact.
- **Check** (`.github/scripts/weekly-rerun.sh`):
  - **The bump PR**: one rolling draft PR here, branch `upstream/latest`, one commit on main moving `UPSTREAM_TAG` and
    `go.mod` to the week's tag; moved to the next week's tag while it is open, closed once the pin is the week's tag.
    Never merged by a workflow: merging stays the owner's. It moves the pin only; a spec map that should follow a new
    upstream preset (talents, healing model, race) still needs its own PR. `test.yml` doesn't start on it (a PR the
    workflow's own token pushes starts no workflow); the gate ran the same checks. Opening it needs the repository setting "Allow
    GitHub Actions to create and approve pull requests" (Settings > Actions > General); without it the branch still
    moves and the run summary says the PR couldn't be opened.
  - **A newest tag that fails the gate**: one issue naming the tags that failed and the step, and the tag the week fell
    back to; updated while it keeps failing, closed when the newest tag passes.
- **Inputs** (`.github/scripts/sim-inputs.sh`): `upstream`, the tag the rerun runs on (the week's tag); `prepped-sim`, a hash of every package `cmd/prepped-sim` imports plus `go.mod` (less its
  wowsims/forever line), `go.sum` and the prepped-sim action, without tests, testdata or Markdown (so docs-only changes
  don't count), and `.github/sim-specs.txt`'s non-comment lines. The pin is left out of the hash because `upstream`
  already names the tag that ran: merging a bump PR for a tag the weekly rerun already ran on starts no second rerun.
  (The hash changed form on 2026-12-13, so the first Tuesday after counts `prepped-sim` as changed once.)
  `items`, a hash of Prepped's item data and stat weights (`PreppedData_<Class>/Data.lua` and `Weights.lua`, all
  nine classes; it was `simgear`, the SimGear pin, until Prepped's items came from wowsims/forever, so the first Tuesday
  after counts it as changed once); `raidloot`, the blob ID of Prepped's `Prepped/data/RaidLoot.lua` (a new
  raid); `export`, a hash of the blob IDs of Prepped's export side, which decides every run's candidates:
  `tools/sim_export.lua`, `tools/simexport_lib.lua` and `Prepped/data/*.lua` less `RaidLoot.lua` and the sim's own
  output (`data/sim/`, `SimRankings.lua`). Prepped's addon code (`Core.lua`, `UI.lua`, ...) is not an input: it
  changes almost daily.
- **The record** of a full rerun is a ```` ```sim-inputs ```` block on its Prepped PR: in the body of a `weekly/<date>`
  PR, or a comment rerun-follow adds to one that has none. The check compares with the record on
  the newest `weekly/*` PR merged into Prepped's main, so a rerun counts once it is merged. A merged rerun PR with no record (older than this) counts as changed.
- **Never an older tag**: when the week's tag is older than the one in that record (the gate fell back to a pin that lags it,
  as on 2026-12-30: v1.0.128 after v1.0.146), no rerun starts and the run fails.
- **On a change**, with no rerun PR open in Prepped, it creates `weekly/<date>` from main with one commit, Prepped's item
  data regenerated at the week's tag (below), opens a
  draft PR into main and starts rerun-follow, which runs every spec on that branch and merges each sim PR into it. Once every spec is in with
  none failed and every check on the PR passed, it merges the PR into main (owner 2026-12-16: upstream updates merge on
  their own); a failure leaves it for the owner. Players get it only with a release, which stays the owner's.
- **A new wowsims/forever release** is picked up on the next Tuesday: the week's tag is a sim input, so a new tag
  alone reruns every spec on it, before the bump PR merges. rerun-follow dispatches every spec of a rerun with the
  `upstream` of that rerun's record, so one rerun never mixes tags even if main's pin moves while it runs; with no
  record it leaves `run.yml` its default, the pin. A rerun PR still open on Tuesday holds the week back: nothing
  starts, and the next Tuesday checks again.
- **Item data and sims share a tag** (#271). Prepped's `PreppedData_*` and `EnchantData.lua` move only on the weekly
  branch, made from the db.json of the tag its sims run on, and both reach Prepped's main in that one PR. A pin that moves
  mid-week changes nothing in Prepped: item data ahead of the rankings would be the drift this avoids. The gate is the
  generator's count check, in three places: `test.yml` (a pin bump that fails it doesn't merge), the weekly gate (such a
  tag isn't the week's) and the regeneration itself (if it fails, no rerun starts). `run.yml` stops a weekly run whose
  item data is from another tag than its engine, and warns on any other ref (`item-tag.sh`). When upstream really did
  drop or add that many items: look (`build_items.py --report`), then regenerate by hand in a Prepped PR with
  `--allow-count`. Not covered: `RaidLoot.lua`, whose Wowhead loot lists aren't in the repo, is still built by hand.
- **The pin bump** (owner 2026-12-14: stay on the newest wowsims/forever release at all times):
  `.github/workflows/upstream-bump.yml` checks hourly. On a newer release it pushes `upstream/<tag>`, which moves
  `UPSTREAM_TAG`, `go.mod` and the spec maps' `engine` lines, and opens a pull request listing the upstream
  `ui/specs/` files that changed between the tags. It starts test.yml on the branch. A tag that already has an
  `upstream/<tag>` pull request in any state, or any release while an open pull request changes `UPSTREAM_TAG`, is left
  alone. Owner 2026-12-16: a later pass merges it once every check on its head commit passed (`checks-verdict.sh`: the pull request's rollup plus the commit's own check runs and statuses, since the rollup leaves out the dispatched test.yml; unreadable never merges); a
  failed check leaves it open for the owner with one comment. The spec maps copy talents from upstream, so
  `upstreamcopy/` fails while any copied talent string is no longer in its spec's upstream folder: an upstream preset
  change stops the merge until the copy is updated. Copied options other than talents are not checked. The next weekly
  rerun then sees the new pin.
- `workflow_dispatch` defaults to `dry_run`: it prints the inputs, the stored record and what it would do.

### Specs a rerun can skip

prepped-sim#84. Off unless this repository's variable `SKIP_UNCHANGED_SPECS` is `true`. On the first pass of a rerun
PR, rerun-follow asks `.github/scripts/skip-specs.py` which specs can keep their rankings, lists them on the PR with
every spec's reason, and counts them as done. No sims: a run is deterministic at its seed, so a spec is skipped only
when **everything its last run was made from is unchanged**. Anything unknown or unreadable reruns.

- **Its last run**: the `Sim-Run:` line handoff.sh writes in the commit of the spec's file (upstream tag, Prepped and
  prepped-sim commits, run.yml inputs). A file edited since, or made before the line existed (2026-12-22), reruns. So
  does one whose run has no stat weights or set worths, since a new run would try them again.
- **prepped-sim**: no file changed but tests, docs, the pin and workflow scripts a run doesn't use. A change to the
  search reruns every spec.
- **Prepped's exports** for the spec, made at both commits and compared byte for byte.
- **Upstream**, when the tag moved. Shared code (every package prepped-sim's commands import, followed, but the class
  packages; `proto/`, `go.mod`) reruns every spec. The class's own package or `ui/specs` folder reruns the class. Another
  class's package counts if it names one of the spec's item, enchant or set IDs or a set's name, or has an `init()`. In
  the item databases: the spec's own items, preset gear included, and every other table but names and icons.

**Why no probe.** Re-racing the old best set and its rows at the same seed, and skipping on equal numbers, was the
first idea. It misses a change to an item, pair or set bonus the probe doesn't wear, which is exactly what could make a new
best set, and shared code changes can hide one anywhere. Racing every combination the search tried is the full run.

**What it saves**: of upstream's 35 releases from v1.0.90 to v1.0.125, 25 changed shared code. The other 10 would skip
10 to 28 of the 28 specs, or none (v1.0.116, whose `item_idols.go` has an `init()`). A week's worth of releases always
changed shared code, so the Tuesday rerun gains little; reruns in between and SimGear updates that touch few classes
gain most.

**Trusted, not checked**: the engine reads `db.bin` and the check `db.json`, which upstream generates together (one
changing alone reruns everything); a class package changing shared state from a function `sim/register_all.go` calls; and the
time limit on the set worths, which may stop at a different point on a slower runner.

**To rerun a skipped spec**: dispatch run.yml for it with `prepped_ref` and `prepped_base` set to the rerun's branch, or
name it in the repository variable `FORCE_SPECS` (comma separated, or `all`).

## 8. Getting Forever right

- **Forever facts ledger** in `prepped-sim`. Each entry records the fact, its source (in-game measurement, Blizzard post, log,
  or user statement) and the date. A failing fact blocks regeneration and becomes an upstream PR or an override. There are two kinds of entry:
  - **Engine facts**, each with a test against the engine:
    - 10 rating per 1% hit, expertise and haste; 14 per 1% crit. Tested with `ComputeStats` final stats.
    - Hit cap 8% against a level-63 boss. Tested with a stat sweep that flattens at 8%.
    - Weapon DPS adds 1 damage per point to a cat white swing through the paw, and no attack power (upstream's model).
      Tested by building a cat sim with a 110 against a 100 DPS test mace and reading the paw. The combat log's attack
      power rises about 15 per weapon DPS, but that weapon term isn't real: Rake ticks didn't move across a main-hand
      swap that raised the logged AP by 41, and bear Swipe follows the logged AP minus a weapon term over 259 fights
      (logs 2026-12-06). White hits can't tell the two apart, because the paw adds about what 15 AP would (15/14).
      wowsims/forever#1399, which added the 15 AP, was closed after a reviewer pointed out the log's AP is off.
    - Dire Bear Form multiplies enchant armor ×4.6 (in game, 2026-12-02). Tested with `ComputeStats` in Dire Bear Form.
  - **Data facts**, tested against Prepped's candidate export and the reference profile:
    - Manual Crowd Pummeler doesn't work on Forever.
    - Major Troll's Blood isn't in the game.
    - No Blood Elves; upstream's `Race` enum still has `RaceBloodElf`, and it must never be the reference race.
    - Skyborne races are on both factions; paladins and shamans are on both factions.
    - World buffs don't apply in raids.
    - Druids can use polearms (user, 2026-12-04), unlike Classic 1.12; upstream and Prepped both allow them.
- **Combat-log checks:** a script compares the maintainer's logs (swing damage, crit rate, procs, armor) with sim
  predictions for the same gear. Each confirmed discrepancy becomes a ledger fact. This is the only real ground truth, so it is part of milestone 1.
  **Tolerance, set by the owner 2026-12-06 before the check was built or run:** each ability's mean damage (white hits, Shred,
  Rake ticks, Rip ticks, Ferocious Bite) within **±3%** of the logs, and each crit rate within **±1 percentage point**. It
  compares damage and crit rate only, never the logged attack power: the log's AP carries a weapon term that isn't real (§8,
  weapon DPS fact).
  **Crit rule revised by the owner 2026-12-06, after the first run showed every crit gap under 2 standard errors:** a crit
  rate passes when the sim is within ±1 percentage point **or** within 2 standard errors of the logged rate (1 point needs
  about 9,000 hits per ability; the logs had 16–387). The damage tolerance is unchanged.
- **MythicSim cross-check (advisory):** for each spec, the best set and top alternatives in each slot are also run through
  [mythicsim-forever-engine](https://github.com/sage3648/mythicsim-forever-engine) (MIT). Rank flips or gaps over 2%
  are listed in the change report as "investigate". They never block a run. The two engines share lineage, so agreement between them is weak
  evidence and disagreement is the useful signal. It needs its own input adapter, so it is **not part of milestone 1**. Run it once by hand after milestone 1, then add it to CI.

## 9. Change report (in every Prepped PR)

For each spec, tier and encounter:
- which picks moved, and by how much DPS/TMI/HPS
- the cause of each move: upstream tag, Prepped item data, reference profile, override, or ledger change
- missing-upstream items that were marked estimated, and (from milestone 2) MythicSim "investigate" flags
- enchant value changes per slot: a new top enchant (not when the two tops' gains are within the tie rule of each
  other in both runs; marked "≈" when they are in the new run), enchants new to or gone from the slot, and gains that
  moved past the tie rule (max(3 x the larger paired SE, 0.05 DPS)); and the enchants not simmed (§10). These are for
  the report only, not the player changelog. A previous run without enchant values has nothing to compare.
- the pinned upstream tag, seed, Go version, runner image (GitHub's `ImageOS` and `ImageVersion`; `local` off GitHub),
  ledger version and run ID, and the search settings (K, exhaustive, chunk, exhaustive slots)

The previous run is the last successful `run.yml` run of the same spec on the same branch whose artifact still holds
`out/run.json` (`.github/scripts/previous-run.sh`, in the prepare job); the dispatch input `previous_run` names a run
ID instead. With none, the report says "First run". A previous run with a different upstream tag or search settings is
still compared, but the report says so at the top of the section ("Not like-for-like: ..."), as it does for a run.json
written before the settings were recorded (2026-12-06).

The report also produces a **plain-language player changelog entry** for the release notes, for example
"Cat: Blackstone Ring replaces X (+0.8%)".

## 10. Prepped changes

**Data**
- **One file per spec** (owner, 2026-12-07): `Prepped/data/sim/<SPEC>.lua` (`emit.Path`), generated by prepped-sim and
  never edited by hand. Each sets `ns.SimRankings[SPEC]` and leaves the other specs' entries alone, so one spec's run never
  rewrites another's. `Prepped/data/SimRankings.lua` is a hand-written index that makes the empty table; `Prepped.toc`
  lists it and then every DPS spec's file, a stub (no data) until that spec's first run. The handoff commits only its spec's
  file and refuses a spec the toc doesn't list.
- The best set per spec, tier, encounter and filter case, plus per-slot rankings. Each row carries its **DPS/TMI/HPS difference
  within the slot**, measured against the best set with the rest of that set equipped, plus an **"≈" flag**.
- Keep the top 15 per slot (tanks 20, healers 30; DPS rows narrowed to what weights can't score, §5 step 5), at 0.1 precision. That is about 5.5 KB per spec, tier and encounter, and about 300 KB per tier for all DPS specs and both encounters (`data/` is 336 KB today).
- Each consumable's simmed DPS value.
- **Enchant values** (§5 step 4): `enchants[inventory slot] = { { enchant ID, gain, true|nil }, ... }`, best gain first,
  keyed like `slots` (rings under 11). A dual-wielder's off-hand weapon is under 17 (prepped#110 exports the Enchant
  Weapon recipes under `off hand` for `dualWield` specs): raced on the off-hand weapon, the main hand keeping its own
  enchant, so Prepped no longer borrows the main hand's 16 for it. The enchant ID is the **enchant effect ID** (SpellItemEnchantment, EnchantData's
  `enchant`), as `tools/sim_export.lua … enchants` gives it, not the scroll's item or the recipe's spell. The gain is the
  DPS the best set gains from it against no enchant in that slot, with the rest of the best set and its enchants
  equipped, at 0.1 precision; `true` marks "≈" (within 3 paired SE or 0.05 DPS of no gain). Nexus Crystal enchants are
  listed; Prepped's option only hides them. An enchant without a row (upstream lacks it, can't model it, or it doesn't
  fit the best set's item, e.g. a two-hand enchant on a one-hander) falls back to weights in Prepped, marked estimated.
  A slot with nothing simmed has no list, so its weights decide. The table is always present, empty when the run had no
  enchant export.
- **Provenance** (prepped-sim#26, 2026-12-09): every run carries `pipeline`, the prepped-sim commit that made it
  (`GITHUB_SHA` on Actions; a local build's VCS stamp, `-dirty` for a changed tree), next to `upstream`, `run` and
  `seed`, so a file from an older pipeline can be found and run again. Prepped reads runs by field name, so it ignores
  the field until it checks it.
- **Other weapons' enchants** (prepped#271; `search.OtherWeaponEnchants`): `enchants` holds only the best set's own kinds of
  weapon, so a caster whose best set is a one-hander and a held item gets no value for a two-hander's enchants, which a
  player who picks a staff needs. `otherEnchants[kind] = { main, off, values }` has them for each kind the best set doesn't
  hold (Prepped's row names: `weapon`, `twohand`, `shield`, `offhand`, `offweapon`), raced as `enchants` is, on the best set
  with other weapons: the best-ranked setup of that kind in the rows, else another filter case's, else the first by
  weights within the row count. A kind none of these has is left out. The stage that finishes the run races them (one bulk race a
  kind, about 30 s each at most); a failure there leaves the field out and warns. Prepped ignores the field until it reads it.
- **Not simmed enchants** (owner 2026-12-06): an enchant upstream has in its database but can't model would race as
  no enchant, a confident "≈ 0" for an effect never applied. The rule is mechanical, no hand list: upstream has the
  effect ID (`core.GetEnchantByEffectID` non-nil) but no effect code for it (`core.HasEnchantEffect` false) and it
  carries no stats, weapon damage or pseudo-stats the database applies on its own (`engine.Racer.Simmed`). Such an
  enchant is never worn or raced (the enchant pass, the rows' refit and the enchant values skip it), gets no row in
  `enchants` (so Prepped estimates it from weights, as above), and is listed per slot in `report.md` as not simmed.
  On cat (Prepped's export, 2026-12-06) the rule marks Demonslaying 912, Unholy Weapon 1899, the PTR Grand Crusader 7940 and
  Grand Inquisitor 7943, Cloak - Stealth 910, Boots - Speed 8737, Gloves - Lotus Claw 8695, Riding Skill 930, and the
  gathering and fishing gloves (844, 845, 846, 865, 906, 909, 8210). Haste-only enchants (Arcanum of Rapidity 2543,
  Gloves - Minor Haste 931) carry a pseudo-stat, so they are simmed.

- **Faction:** `faction = "Alliance"`, the side the candidates were exported for (§4, `-faction`); the other side's
  items are not in the run. Runs from before 2026-12-07 have none.
- **Near alternatives** (§5 step 5b; decision: 0.5% shared, owner 2026-12-07): in each filter case, only when
  it has any, `near = { { diff = -1.8, swap = { [3] = 226790, [8] = 226794, [9] = 226788 } }, }`: at most 8
  alternatives to `best` that swap in two or more items and lose by 0.5% of its figure or less, best first. `diff` is the DPS against
  `best` at 0.1 precision, never above 0 (an alternative that wins is a miss, §5 step 5b; one ahead inside the noise is
  0); `swap` uses `best`'s inventory slot numbers (rings 11/12, trinkets 13/14, weapons 16/17, relic
  18) and lists only the slots that differ from `best` (0: the slot left empty, e.g. an off hand beside a two-hander).
  Prepped applies its tie rule to them: a player wearing a near alternative keeps it, as a worn item wins a tie. They are
  also in `run.json` (`Near`, per case) and in `report.md` ("Near alternatives": the swap's items, diff and the item set
  it completes); misses are in `run.json` (`Misses`) and are a warning in `report.md`.

- **Hit cap** (#48, build step 3; `caps`, owner 2026-12-11/12: follow upstream): a spec upstream caps hit for carries
  `hit = { pool, base, caps, past, twoHand }`. `caps` are upstream's breakpoints in total hit percent from its
  `ui/specs/*/spec.ts` (`statCaps`, or `softCapBreakpoints` with their `postCapEPs`) at the pinned tag; `past[i]` is what
  a percent between `caps[i]` and `caps[i+1]` is worth as a share of a percent below `caps[1]`: upstream's post-cap EP
  over the HitRating EP of the preset its `spec.ts` defaults to (Fury 0.57/1.69, Rogue 3.06/2.42, Enhancement 2.24/7.7
  and 1.73/7.7), so Prepped applies it to its own hit weight (its weights are MythicSim, Sixtysim, SimGear or Custom,
  not upstream's EPs). Past the last breakpoint hit is worth nothing. `twoHand`: the breaks while the main hand is a
  two-hander, where they differ (warrior/dps: its `updateSoftCaps` makes a hard cap at 8). `pool` is the sheet percent:
  `melee`, `ranged`, or `spell` (the spec's school's hit, which includes spell hit). `base` is the reference profile's
  hit with no gear (talents, race, raid buffs, the run's consumables), from the engine's `ComputeStats`; the gear needs
  `caps[1] - base`. Mage: v1.0.52 caps spell hit at 17 for every mage (wowsims/forever#1549; v1.0.37 capped Arcane school hit),
  so all three read their school's hit against 17. No cap upstream, no `hit`: Protection Paladin, the healers and
  Survival (melee) (hunter/dps caps ranged hit only). `caps/caps_test.go` checks the table against the pinned checkout's
  `spec.ts` and presets, so a new tag that moves a number fails the tests until the table follows.

- **Item sets** (prepped#271 Phase 4, 2026-12-21; not per spec, no sims): `cmd/sets` writes upstream's item sets
  (`core.ItemSets()`) as `Prepped/data/wowsims/ItemSets.lua`, a file Prepped commits: `ns.ItemSets = { upstream = tag,
  sets = { [set ID] = { name, items, bonuses = { { n, stats, effect } } } } }`. One shared file, since a set's bonuses are
  the same for every spec. db.json has no set bonuses (upstream writes them as Go), so package `sets` measures each: it
  applies the bonus to a player of every class that can wear the set and reads what changed. `stats`: what it adds, by
  upstream's stat names. `effect`: it leaves any other mark on the player (a proc, a spell mod, a multiplier, attack power
  against one mob type), so only a sim can value it. Neither: upstream models nothing for it. A bonus upstream has no code
  for is not listed. Any set it can't read whole fails the command, which then writes nothing. Rewrite the file when the
  pin moves: `go run --tags=with_db ./cmd/sets -upstream ../src/forever -out <prepped>/Prepped/data/wowsims/ItemSets.lua`.
  It is outside `Prepped/data/*.lua`, so it is no sim input (§7, "Weekly rerun").
- **Stat weights (EP)** (prepped#271 Phase 1, 2026-12-14; Prepped reads them, nothing uses them yet): `cmd/ep` runs
  upstream's `StatWeights` (`proto/api.proto` `StatWeightsRequest`) on the run's reference profile (§4, the run's
  consumable plan) wearing upstream's own preset gear for the spec (`ep.Spec.Gear`: the gear the spec map's build or
  setup wears, else its `spec.ts` default; owner 2026-12-14, follow upstream). It weighs `spec.ts`'s `epStats` and
  `epPseudoStats` at the pinned tag, over its `epReferenceStat` (DPS specs); tanks weigh TMI in the encounter their
  runs rank on (`tank.Umbrinoth`), over Stamina, as upstream's Protection Warrior presets do (a bear's Armor is worth
  too little against Umbrinoth to divide by). 12,500 iterations at the run's seed. run.yml's prepare job runs it
  before the search, so the weekly run computes it with no extra dispatch; the run emits `ep = { [StatAgility] = ... }`
  (each stat's weight over the reference's, signed, at 1e-4), `epStdev` (each EP's standard error: upstream's
  per-iteration paired stdev over the root of its samples, over the reference's weight), `epGear`, `epMetric`, `epReference` and
  `epUpstream`. A tank also gets `epThreat`, `epThreatStdev` and `epThreatReference`: TPS weights from the same runs, over
  the `spec.ts` reference (TMI reads 0 for Strength, attack power and weapon DPS). **Fails closed**: an error, a dropped metric, or a reference weight of 0 or with a standard error over 10% writes nothing. **Drift** is a
  recorded warning, not a block (owner 2026-12-14): a stat more than 15% from upstream's own preset EP for the spec
  (`presets.ts`, `feral_ep.ts`), over the same reference stat, is written as `epDrift = { [stat] = { ours, upstream,
  pct } }` beside the EP and listed in the run's job summary. Compared: the stats the preset values at 10% of the
  reference or more, but hit, expertise and spell penetration (upstream measures those below the cap; Prepped takes
  caps from `hit`). Specs with no comparable preset (Mage, Warlock, the tanks) are not drift-checked. A failed EP step (stopped at 12 minutes) leaves the run's rankings to ship
  without `ep`; the job summary says so and why.
  Healers (Holy and Discipline Priest, Holy Paladin: ranked on prepped-sim's own healing-demand model; Restoration Druid
  and Shaman: no upstream rotation) and Smite get none here (`ep.Skipped`); a healer's run fits its own (below).

- **Set bonus and item effect worths** (prepped#271 Phase 4, 2026-12-21; nothing uses them yet): what stats can't state,
  measured by `cmd/worth` in run.yml's prepare job after the EP step, on the EP step's own reference (the same request:
  upstream's preset gear, the run's consumables, tanks in Umbrinoth), so both are in one unit. Each worth is a paired
  difference between two sims that differ in one thing (`UseLabeledRands`, so both draw the same random numbers):
  `setValues = { [set ID] = { [pieces] = { v, se } } }` is a bonus on against off in the same gear, no piece worn, each on
  its own on top of the set's smaller ones (as SimGear's `setBonusSims` are); every other set bonus is off in both.
  Measured: bonuses package `sets` finds are not plain stats, of sets the candidates (the raid case's too) have the
  pieces for. `effects = { [item ID] = { v, se } }` is the item in its slot against a copy with the same stats and weapon
  and no effect, for every candidate upstream has effect code for. Not a raced row's delta less EP times stats: rows are
  measured against the best set, so they hold no zero (a relic has no plain relic to compare with), EP doesn't price a
  weapon's speed, and hit past the cap would read as effect. `v` is in `worthMetric`, `dps` or `tmi` (TMI taken off: more is better in both), with
  `threat = { v, se }` in TPS for a tank. `worthPerEP` (`worthPerThreatEP`) is what one EP point is worth in that metric,
  from the run's own EP: `v / worthPerEP` is in points. Not listed: not measured; 0: measured, does nothing. Also
  `worthGear` and `worthUpstream`.
  A case stops at a standard error of 0.05% of the metric (1,000 to 2,000 fights; 300 if the two sims never differ).
  Sets go first, then trinkets and relics, then the rest by Prepped's rank; measuring stops after 5 minutes and what is
  left is listed in the log as out of time. **It never touches the rankings**: a separate program, read only when the run
  is emitted. A failure (stopped at 9 minutes) writes nothing, and the job summary says why. Healers and Smite have none
  here, as with EP; a healer's run measures its own (next).
- **Healers' weights and worths** (prepped#99, prepped#271; dormant: Prepped refuses `epMetric` and `worthMetric` "hps" until
  taught): upstream's `StatWeights` weighs raw HPS, not the healing model, so a healer's `ep` is fitted to its own run
  (`heal.FitWeights`): least squares over the plain-stat rows of every slot but weapons and trinkets, a level for each slot, over
  healing power. `epFit = { rows, r2, rmse, perEP }` says how well weights fitted without an item predict it; under 25%
  of the differences, or under 40 items, the run has no `ep`. No sims, one set for each demand profile. Measured 2026-12-21
  on 300 fights a set against the raid demand, on items held out of the fit: 87-98% of the differences within a slot for Holy
  Priest, Holy Paladin and Restoration Shaman, 56% for Discipline, whose best set runs out of mana, so a stat's worth
  depends on how far past that point the set is. The placeholders, scaled to fit, reached 1-81%.
  `setValues` and `effects` are measured as the other specs' are, after the search, on the run's best set (`healerWorths`;
  at most 4 minutes a run), in healing less the demand's overhealing and not capped at the demand: capped, an effect's worth would
  depend on how far past the demand the set already is. `worthPerEP` is `epFit.perEP`. An effect on a heal the rotation
  doesn't cast reads 0 (Tidal Totem: Healing Wave; upstream's shaman casts Chain Heal), which says nothing about a healer who casts it.

**Display**
- Store the difference, but **show it as % of the best set's DPS**, which matches the existing "% of BiS" wording. The tooltip adds the raw figure.
- Rows flagged "≈" show as **"≈ BiS"**, sort as ties, and **never trigger a bag arrow**.
- For tanks, colour rows by better or worse and spell out the direction, for example "3% less damage taken", because lower TMI is better.
- A **Two-hander versus MH+OH** row shows "Two-hander: see main hand" in Off hand, as it does today, and the main-hand row compares the full weapon setups.
- Upgrade arrows, Equip best and the pick menus compare these differences instead of weight scores.

**Labels and trust**
- **Estimated items:** each item the sim didn't rank shows a short marker (for example "~3%"), explained in the legend and tooltip. It falls
  back to the **SimGear weight score**, converted to the same unit.
- **Whole specs without sim data** (healers, and bear until milestone 4) get one header label, "Estimated from weights", instead of a tag on every row.
- **Provenance:** the panel header and About show "Rankings: wowsims/forever vX, run <date>, Pre-raid, single target", or "Estimated (weights)".
- **Tooltip scope line:** "vs the best Pre-raid set, single target, 5-min boss, full raid buffs, no world buffs", or "4 targets, 1 min"
  on AoE setups. The tooltip says the difference assumes the rest of the best set is equipped, not the player's own picks.
- **Filtered BiS:** when a filter hides the top item, show why, for example "BiS: X (hidden: needs Leatherworking)".

**Settings**
- **Weights:** the sim is the default for simmed specs. The **MythicSim, Sixtysim and Custom** weight options all stay
  available as an explicit opt-out: choosing one sets the sim aside for that spec or setup, and every row shows as estimated.
  Unranked items and unsimmed specs use SimGear's weights, and the UI says so.
- Setups with AoE turned on read the AoE rankings. Tank setups can switch to threat-first.
- Healer setups read their demand profile's rankings (Holy: group healer, Discipline: tank healer, switchable per
  setup), in HPS (§6 "Healers"). Healer specs prepped-sim can't sim keep SimGear scoring.
- The Enchants tab shows simmed enchant values: each enchant's DPS gain against no enchant in the slot ("+6.2 DPS"),
  "≈" for gains within the tie group. Enchant to-dos follow the simmed ranking (highest gain; Nexus Crystal enchants
  skipped when that option is on).

**Readiness (Prep %):** stays in **weight points** for milestone 1. Each slot's BiS item comes from the sim, so the tracker
never disagrees with the slot panel. Sim differences appear only in slot views and tooltips. Prep % switches to DPS only once it
can be computed honestly, which means simming the player's actual set (the deferred personal-sim feature, §12).

**Rollout:** cat sim rankings are **on by default** in the first release, with a changelog entry. The MythicSim, Sixtysim and Custom weight options are the opt-out. No separate beta toggle. The player base is small, so the maintainer is effectively the first tester.

**Store page:** update `docs/curseforge-description.md`. BiS is no longer "picked with SimGear's simmed scoring". SimGear stays a
dependency, for healers and the estimated fallback. Credit wowsims/forever (MIT).

## 11. Milestones

1. **Feral cat, Pre-raid tier, single target, end to end:**
   - candidate export and spec map
   - missing-item triage and the first upstream item PR
   - ledger gate with the feral facts
   - full search on GitHub Actions, with runner throughput measured
   - enchant pass and filter cases
   - combat-log check
   - cross-repo token and PR into Prepped
   - Prepped displaying the differences

   Also: test whether the exhaustive check (§5 step 3) ever beats quick mode by more than the noise on cat. That decides whether
   quick mode is safe for milestone 2. The MythicSim cross-check is not in milestone 1 (§8).
2. All DPS specs. They ship in **quick mode first** if the milestone 1 test shows the exhaustive check never beats quick mode by more than the noise on cat. The exhaustive run is added after. The MythicSim cross-check goes into CI here.
   **Outcome (owner, 2026-12-07):** quick mode isn't safe (the exhaustive check moved cat's set by +3.06 DPS), so every DPS
   spec ships from a full exhaustive run. Each spec was quick-checked locally first (K 3, no exhaustive, rows capped) to show
   it races and emits sane rankings; a spec upstream can't model well (no APL, absurd DPS, most candidates estimated)
   is flagged, not shipped.
3. AoE encounter.
4. Tanks (§6 "Tanks"): boss model calibrated from the maintainer's UBRS logs and checked against them, TMI ranking in `prepped-sim`
   among sets at or above the threat floor (no upstream PR, owner 2026-12-07), Feral bear first, then Protection warrior and
   paladin. Started 2026-12-07; re-check the boss model, floor and healing against the raid that opens 2026-12-09.
   **Shipping (owner 2026-12-07): Feral bear only** (#12: potions, the near-tie window, K 8, run.yml, Prepped's display); Warrior and
   Paladin stay on weights (#13).
5. Healers. Started 2026-12-07 on the maintainer's UBRS logs (owner); see §6 "Healers". Built: the demand profiles
   (tank and group, per boss), the mana-sustain check and effective-HPS model on upstream's raw healing, the healer
   racer on the existing search (quick mode), the healer spec map with a local quick check, and emit's role and
   profile. Upstream sims healing for Priest only and against no damage; Paladin, Shaman and Druid healers wait on
   upstream (or, for Paladin, an APL override). Re-calibrate after the raid that opens 2026-12-09. Then (#4, #5,
   Prepped #29): the healer run in `cmd/prepped-sim` and `run.yml` with `heal.Memo`, ring and trinket rows, and
   Prepped's display per profile in HPS.
6. Raid tiers as loot data arrives, per-raid fight lengths from logs, and weekly scheduled runs.

## 12. Open items carried forward

- Tanks (§6 "Tanks"). Decided 2026-12-07: TMI, not chance of death. The floor is 589 TPS, from the UBRS logs. Still open:
  - the raid recheck from 2026-12-09: floor, ranking boss and healing;
  - whether the ranking boss should be one raid boss's model, not the pooled UBRS one;
  - the pull margins: read as "the tank needs DPS ÷ 1.1 (melee) or ÷ 1.3 (ranged)", the game's pull thresholds. Reading
    them as "the tank needs 110%/130% of the top DPS" would put the floor about 1.4× higher;
  - reference races for Protection warrior and paladin (upstream's Orc and Human are placeholders);
  - Drakkisath's Pierce Armor;
  - ~~the Prepped-side display~~: **done** for the bear (Prepped's tank half of #29: "% less damage taken", provenance with
    the boss model and floor, "Below floor" flags);
  - Warrior and Paladin tanks (#13).
- Inferring the tier from attunements and progress (for the "Auto" tier default).
- Personal sims (Prepped export → local `prepped-sim` → import): later, not designed yet. Also the prerequisite for Prep % in DPS.
- Healers (milestone 5, from 2026-12-07):
  - ~~Ranking when every set covers the demand~~: **closed**, cap, then headroom (user 2026-12-07; §6).
  - **Demand per healer.** Measured for raids (#43, §6 "Raid demand"); in use once `heal.Reference` is `Raid`. On UBRS the model gives one healer a profile's whole intake; UBRS kills had 2 healers, each giving
    about half its healing to the tank. Whether the tank healer's demand is the tank's whole intake or a share is open.
  - **Demand percentile** (p50 now; p90 is in the file) and the fight length (each boss's median).
  - **Reference race** per healer spec (the builds' Undead for now) and whether a 10-player dungeon keeps the 40-player
    reference raid's buffs (§4).
  - ~~Raid re-calibration~~: **measured** (#43, `cmd/wclheal`); switching `heal.Reference` to it is the owner's call.
  - Paladin APL override (§4) with log evidence; Druid heals upstream (asked first).
  - **Restoration Shaman's tank profile** (#37): not run. Either leave it out, rank it as the other healers' (one target,
    Chain Heal healing it alone), or put the group's dummies in the tank fight and count only the tank's share.
  - ~~Wiring~~: **done** (#4): the healer run in `cmd/prepped-sim` and `run.yml`, `heal.Memo`. The change report (§9)
    still says DPS in its tables; a note at its top says the figures are effective HPS.
  - ~~Prepped display~~: **done** (Prepped #29, healer half).
  - Healer enchant and consumable values (the healer racer would need `RaceEnchanted` and a race without a
    consumable); a profile switch in Prepped for gear worn outside any setup.

## 13. Milestone 1 success criteria

1. The sim's cat best set beats the weights-ranked set by more than its tie group, in the sim.
2. The combat-log check on the maintainer's cat logs lands within a tolerance set before the check is run.
   Status 2026-12-06 (12 fights, commit 01e166f): white hits, Shred, Rake and Rip pass. Ferocious Bite fails damage at +3.1%
   on 15 hits (log SE 6.4%; the sim doesn't match Bite's extra energy). The owner kept the rule: criterion 2 stays open on Bite
   until raid logs (from 2026-12-09) give enough Bites, with Bite's extra energy modelled before the rerun.
   Rerun 2026-12-06 with Bite's extra energy modelled (commit 83d313d): each logged Bite is weighed at its own extra
   energy (the cast's logged energy, which is before the cost, less the cost; upstream adds 3.1 per point at rank 5).
   Ferocious Bite now passes at +0.3% (sim 1156.4 against log 1153.1, n=15, log SE 6.4%; logged Bites averaged 14.6 extra
   energy against the sim's 20.0); the other four are unchanged. n=15 is too few to settle it: criterion 2 stays open
   until the raid-log recheck. Not matched, by owner decision (2026-12-06): the spec map assumes a bleed is always up
   (Rend and Tear's 15%), while in the logs the player's own Rip or Rake was up for about 57% of Bites in encounters.
   The comparison stays as it is and the raid recheck accepts that bias.
3. Re-running the same inputs and seed gives identical picks.
4. A full cat run finishes on GitHub Actions in under a day.
5. The first release with sim data gets no new cat "wrong BiS" reports for two weeks.
