# Developer test scenarios

Run `./build_bin.sh`, then double-click `bin/test_pilgrimage.command`, or run:

```sh
bin/test_scenario.command pilgrimage
bin/test_scenario.command arena
bin/test_items.command
bin/test_spells.command
bin/test_dialogs.command
bin/test_oruun.command
bin/test_oruun_bridge.command
bin/test_old_tally.command
bin/test_garden.command
```

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| AC | Armor class: a hero's armor rating. |
| ID | Identifier: the key that names a quest, scene or item. |
| L15, L20, L25, L30 (Ln) | Character level n. |
| NPC | Non-player character. |
| XP | Experience points. |
| YAML | YAML Ain't Markup Language: the text format of the content files. |

The binary accepts `--test-scenario NAME` (also `--test-scenario=NAME`).
`--test-arena` remains an alias for `--test-scenario arena`.
Scenario saves, profile and stash live under `bin/test-runs/NAME/saves/` for the
local binary. Normal saves are not read or overwritten. Each launch constructs
a fresh scenario; its own saved games can be loaded from the in-game menu.

Add an entry to `assets/test_scenarios.yaml` to create another fixture. No Go
branch is needed. A convenience `.command` can delegate to
`test_scenario.command NAME`; tracked launcher sources live in `scripts/` and
`build_bin.sh` installs them into `bin/`.

Supported fields:

| Field | Meaning |
| --- | --- |
| `party` | Up to four members, with `name`, class key, optional `race`, `skills` and `schools` mastery maps, `equipment` item or weapon keys, `action` (the readied spell, flask, trap or technique) and `quick` (the quick-slot bar). Omit to keep the normal starting party. |
| `bench_party` | A complete build from `assets/bench_parties.yaml` at `level` (see below). Excludes `party`, the stat targets and `learn_school_spells`. |
| `level` | Raise active members through the normal XP progression to this level. Earned level-up choices remain unspent. |
| `speed_target`, `endurance_target` | Spend earned attribute points toward these targets, then the class's primary attribute. |
| `auto_stats` | Build each `party` member as benchmark parties are built: levels first, attribute points spent by the class's auto chain (`auto_stats` in `config.yaml`), then the skills, every spell of the open schools and the gear. Replaces the targets and clears pending level-up picks. |
| `all_equipment` | The `items` scenario starts four unequipped level 50 heroes with trained skills. With an `auto_stats` party, this flag replaces starting supplies with one of each wearable and player weapon from the current catalogs, grouped by slot or weapon category. Includes unique gear and every player equipment group. Omit explicit gear, actions, quick slots, items, weapons and cards. |
| `learn_school_spells` | Learn spells from each member's existing schools. |
| `skill_mastery` | Set every existing skill to this mastery and clear pending level-up picks after training. Does not add new class skills. |
| `random_party` | Draw this many (1-4) heroes at random from the roster, each built at `level` in the bench build of its class and race (its own when the bench has one) at the highest bench level not above `level`. Excludes `party`, `bench_party`, the stat targets and `auto_stats`. |
| `school_mastery` | Raise every open magic school to this mastery. |
| `story_seen` | Story event ids marked as already shown, without their plates. |
| `completed_quests` | Quests finished before the start, with the world changes they make (tiles, NPCs that appear after them) and without their rewards. No quest calls what a finished hunt was for: with `endgame_triad` done, the three great bosses stay dead. |
| `cards` | Monster cards already slotted in the album. |
| `switches` | Adventure switches already thrown on the starting map, by control id. |
| `food` | The party's food. |
| `watcher`, `camp_talk` | Replace those sections of `config.yaml` for the run (same keys, same checks). |
| `map`, `x`, `y`, `angle` | Map-local tile position and heading in radians; works in separate and stitched worlds. |
| `safe_radius` | Clear existing monsters within this many tiles of the start, without rewards; later quest spawns are unaffected. |
| `boss_only` | Remove non-boss monsters from the start map at launch without rewards. Requires a live boss and cannot be combined with `safe_radius` or clearing the start map. |
| `items`, `gold` | Extra inventory item keys and gold. |
| `supplies` | Item key and count: the party has at least this many of each, counting what its build already carries. |
| `quests` | Activate quests through the normal acceptance and spawn rules. Omit to test the NPC offer. |
| `clear_maps` | Resolve monster loot and XP and remove those map populations. |
| `complete_npc_encounters` | NPC keys: resolve their encounter monsters and reward. |
| `reward_map_encounters` | Map keys: grant their authored clear-encounter rewards. |

Unknown fields, classes, skills, mastery names, items, maps and blocked start
positions fail loudly. The launcher is a development fixture, not a balance
migration or an automatic quest completion tool.

## New items

`bin/test_new_items.command` starts a level-35 party wearing the Solstice
chamber rewards: Battle Mage with Stone Script, Wayfarer with Sun Crucible,
Thief with Returning Gale, and an Alchemist readying the Everflow Retort
(crafted fire and harm flasks show Catalysis). The four Solstice boss cards
sit in the bag; the party starts at the desert oasis next to Cartomancer
Odette, who slots them.

## Spell sandbox

`bin/test_spells.command` starts an equipped level-50 party: two Sorcerers,
a Cleric and a Druid. Their authored schools are Grandmaster and collectively
cover every player spell, including Light and Dark; all their class skills are
trained to Grandmaster. The scenario grants potions and 50,000 gold and uses
the normal starting location. It is intentionally a spell-testing sandbox,
not a progression-legal benchmark party. Saves remain in `test-runs/spells/`.

## Dialog check

`bin/test_dialogs.command` starts four random roster heroes at level 50, each
in the bench build of its class and race, every skill and open school at
Grandmaster, with 200 food. The captain is already introduced and remarks at
a quarter of the rests and boss kills (no budget, no days between); the
heroes talk at every rest that has a castable scene - about his words when
he spoke - and a chain's next scene comes at the next rest. Each launch
draws a new party. Saves remain in `test-runs/dialogs/`.

## The fight with Oruun

`bin/test_oruun.command` starts a level-41 party in full gear (Knight, Sorcerer,
Cleric, Archer, eight slotted cards, potions) on the road to the Mage Tower. The
three great bosses are dead, so Oruun's warship hangs ahead over the road: walk
into its beam, throw the switch in the engine rooms, cross the bridge passage and
fight the captain. `bin/test_oruun_bridge.command` starts the same party in the
ship's hall with the shields down and the crew near the start gone, a few steps
from the fight. Saves remain in `test-runs/oruun/` and `test-runs/oruun_bridge/`.

## Old Tally

`bin/test_old_tally.command` starts the equipped level-30 Seabright party
two tiles from Old Tally, the only monster on the floor. Switch 3D Props on
or off to compare the bell with its sprite. He still summons small chimes
during combat, and they stay flat in both modes.

## The Sakura Garden

`bin/test_garden.command` starts the level-20 `seabright` party (Knight,
Sorcerer, Alchemist, Wayfarer) at the garden's north gate with 100 health and
100 mana potions, 100 fire, harm and venom flasks each and food for 40 meals.
No garden quest is taken, so every hunt can be seen before, during and after
its errand:

1. Shiori, beside the gate: the parasols of the bamboo maze.
2. Ayame, at the Moon Pond: cucumbers and the kappa.
3. Kuroha, by the ridge: the tengu on the crags.
4. Hina, before the main shrine, once the three are done: the lighter, the webs and
   the spider bride.

Saves remain in `test-runs/garden/`.

## Benchmark parties

`assets/bench_parties.yaml` holds parties built at levels 15, 20, 25 and 30.
Together they field every class and every race:

| Party | Members |
| --- | --- |
| `seabright` | Knight, Sorcerer, Alchemist, Wayfarer (the current run) |
| `classic` | Paladin, Druid, Cleric, Archer |
| `classic_no_quake` | `classic` without Earthquake; the Druid readies Deadly Swarm |
| `starting` | the new-game roster: Knight and Sorcerer from `seabright`, Cleric and Archer from `classic` |
| `rogues` | dark-elf Thief, half-orc Knight, Arms Master, Monk |
| `rares` | Battle Mage, Sniper, celestial Cleric, halfling Archer |
| `rares_no_quake` | `rares` without Earthquake; the Battle Mage readies Starburst |
| `newcomers` | Assassin, Sage, and the Knight and Cleric of `starting` |

Start one with `bin/test_scenario.command bench_rogues_25`. Each member is
built by the normal progression: class kit, race, XP level-ups and the class
auto stat chain. The build then sets the authored masteries, learns every
spell of its open schools, records the listed Monster Lore `pages` (beyond the
starters), and equips the listed gear, readied spell and quick slots. The party gets its cards and gold and carries exactly its listed items
(`items`: key and count per level). Of the new game's starting kit, only key
items such as the world map stay.

A member written as `{name: X, from: <party>}` copies that party's member X,
so one hero's build is authored once. A variant (`base: <party>`) copies that
party and lists only its changes:
`without_spells` (no member learns them) and `spell` (a member's readied
action at every level, by name). Use one to measure how much a party owes to
a single spell or action.

`TestBenchPartiesBuildAsAuthored` keeps the catalog honest:

- **Mastery budget.** Tiers above the class kit stay within one per third
  level plus trainer purchases: 6 at L15, 8 at L20, 11 at L25 and 14 at L30.
- **Availability.** Every piece of gear, card and item is obtainable by that
  level. The earliest level comes from the data: drops from monsters of that
  level, shops, quest chains and their givers, arena points from L20, clock
  hands from L22, and dragon scales late. A Monster Lore page needs a source
  monster of that level.
- **Spells.** Every open school knows all of its spells, except the ones the
  party withholds.
- **Inventory.** The party carries the listed items in the listed counts and
  nothing else but key items.
- **Persistence.** The built party survives save/load unchanged.

When content changes, a bench build that no longer fits fails the test. Fix
the build, not the rule.

## Pilgrimage check

The fixture starts four level-15 heroes (Monk, Cleric, Archer, Knight) beside
Sister Mira on Brae Meadow. The Monk has Expert Iron Body; the quest
does not train mastery. Earned level-up choices remain available through the portraits.

1. Speak to Mira. Defeat the level-20 Bronze Gatekeeper and level-15 Gale Novice
   northeast of her. Claim the headband and handwraps in the journal.
2. Find the three sluices in the desert: a new game lays them out along one of
   three authored routes (`active_prop_layouts` of `unbroken_desert`). Turn Spring,
   Travelers, Monastery. A wrong order resets without damage. Claim sandals
   and sash in the journal.
3. Search the west-bank jungle clearings east of the oxbow, around the fern
   waystone, and north of the landing tavern. Gather three Sunlotuses by day
   and two Moonbells by night. A new game places these five flowers along one of
   three authored routes; the route and the collected tokens survive save/load.
   Flowers have no map markers; opposite-phase flowers show closed buds. Claim mantle and robe.

All six pieces are restricted to Monk and Cleric. Their base armor totals 60;
the complete set adds 35 armor and 8 Personality. Grandmaster Iron Body adds
40, bringing a Monk to the useful 135 AC cap. A Cleric gets 95 before other gear
or buffs. The chain grants exactly two items per chapter and no random gear.

## Quest activity authoring

Quest `rewards.items` is a guaranteed list, separate from the existing random
`item_pool`. `next_quest` activates the next chapter atomically when a reward is
claimed. `on_accept_spawns` uses stable IDs and the same world/save machinery as
completion spawns. Acceptance spawns cannot defer to map entry.

An `interact` quest may declare one of `activity.objectives`,
`activity.sequence` or `activity.forage`. A sequence lists ordered prop tokens and a `wrong_message`;
its objective count is one. Forage groups specify `phase: day|night`, `count`
and stable candidate `tokens`; total group counts equal the objective count.
`legacy_tokens` name flowers of older saves only and need no NPC.
Every other token, except that of a `jump` or `crossing` objective, belongs to an
NPC `prop` choice carrying the quest ID and interaction tag; it must be a
top-level one for a prop with an `element` or on a `quest_panel`. A flower can
author `dormant_sprite`. Activity props are repeatable interactions; their quest
state owns consumption, not NPC `Visited`. Quests with a `sequence` or `forage`
cannot repeat; one with `objectives` can (Tovan's commissions). None of them can
be a starting quest; `next_quest` may lead to one.

Use `active_prop_layouts` in `assets/quests.yaml` for alternate temporary
activity placements; a layout is chosen when a new game starts, before the
quest is accepted, and its ID is saved. Do not also place these NPC keys in
`.map` files. Coordinates are map-local tiles. For example:

```yaml
    min_prop_spacing_tiles: 18
    active_prop_layouts:
      - id: north_east_south
        props:
          - {npc: pilgrim_sluice_spring, map: desert, x: 15, y: 6}
          - {npc: pilgrim_sluice_travelers, map: desert, x: 37, y: 16}
          - {npc: pilgrim_sluice_monastery, map: desert, x: 8, y: 38}
```

Every alternate layout contains the same NPC identities. `min_prop_spacing_tiles`
checks pairwise distances within a map. Pilgrimage authors three desert routes
(minimum 18 tiles apart) and three jungle routes (minimum 16), all tested by a
walking-only flood fill from the region's arrival paths. For a single fixed
layout, use a flat `active_props` list instead; the two fields are exclusive.
Old saves without layout IDs receive a choice once and persist it thereafter.
Forage groups can declare `legacy_tokens` when retiring old candidate identities;
loading remaps those tokens within the same day/night group without losing credit.

Each key must name a transparent scenery NPC with a top-level activity prop
for this quest. Painted `ground_tile`, combat encounters, merchants and doors
are not supported: activity state is the sole source of progress. All candidate
tiles must be walkable, in bounds, distinct and free of authored NPCs. Unknown
keys/maps, duplicate identities and missing activity-token placements fail at
load. Nothing is written into the map terrain.

| State | Physical objects |
| --- | --- |
| Not accepted | None |
| Active sequence | All declared props |
| Active forage | Only randomly selected, uncollected candidates |
| Objectives complete, reward unclaimed | Remaining props stay until turn-in |
| Reward claimed or quest failed | None |

Turn-in through Mira and the journal share this lifetime. Completing one
chapter removes its objects and spawns the next chapter's objects. Gathering
a flower removes it immediately; the other time of day still shows a closed
bud for an uncollected flower. Save/load reconstructs the roster from saved
activity state, preserving selected locations and collected tokens. Loading an
older save or starting a new game removes objects from the previous timeline.
The same YAML works for split maps and stitched regions.

`safe_radius` optionally clears existing monsters around the start (in tiles), without rewards. Pilgrimage uses 5 to keep the opening conversation safe. Later quest spawns are unaffected.
