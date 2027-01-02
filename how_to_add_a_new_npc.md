# How to Add a New NPC

NPCs live in `assets/npcs.yaml` and are placed in maps. Read
[shared authoring rules](docs/content-authoring.md) and
[dialogue guidelines](docs/content-authoring.md#dialogue) first.

## Overview
- Placement uses `@` in the map grid plus a trailing `>[npc:key]` definition on the same line.
- NPC sprites are looked up by name (no `.png` suffix).
- NPC types supported: `quest_giver` (dialogue with `give_quest`/`turn_in_quest`
  choices), `merchant`, `spell_trader`, `skill_trainer`, `card_collector`,
  `thieves_guild`, `serpent_portal` (the player types a keyword, each keyword is
  an `enter_map` choice), `spell_lectern`, `loot_crate`, `door` and `encounter`.
  The canonical list is `NPCTypeOrder` in `internal/character/npcs.go`.

### Render category and size
- `render_category` is REQUIRED and sets how the NPC renders: `npc` (a person;
  a `w == h*4` idle sheet animates automatically), `scenery` (a
  prop), `landmark` (tall crossed monument), `wall_mounted` (a flush wall standee,
  slides onto the adjacent wall), `door` (a doorway blocker - stands ACROSS the
  opening between two flanking walls; `door_behavior` determines whether a lock
  or a living arena champion keeps it closed), `wide_landmark` (fixed facade using `grid_span_tiles` and `grid_span_dir`),
  or `invisible` (no sprite). A `wide_landmark` spans two to four tiles, takes its
  height from a prop `size_class` and must not set `no_spin`; an invisible
  anchor omits `size_class`.
- `facade_model: clock_tower`, `pyramid` or `solstice` stands a solid building in
  place of a `wide_landmark` while 3D props are on. It needs `grid_span_tiles: 4`
  and is as deep as it is wide; walls and scenery it covers are not drawn then,
  and still block. The sprite is still required: the building is coloured from it,
  and it is what the game draws with 3D props off.
- Size: people use `size_class: person`. Props and landmarks select one of
  `tiny_prop`, `small_prop`, `medium_prop`, `full_tile`, `tall_prop`,
  `large_prop`, or `structure`. The target visible heights live once under
  `config.yaml graphics.size_classes`; raw per-object sizes are rejected.
- A scenery sprite turns slowly in place; `no_spin: true` holds it still.
- `prop_model.shape` draws a solid model instead of the sprite while 3D props
  are on (`NPCPropShapes` in `internal/character/npc_prop_model.go` lists the
  shapes). The sprite is still required: it is what the game draws with them off.
  `petals` is gathered up and gone, so it needs `hide_when_visited: true`; every
  other shape stays where it stands and refuses it.
  `prop_model.yaw_degrees` turns the model on every map it stands on; a map that
  `assets/open_world.yaml` places rotated turns it along. A door counts it from
  its doorway. One placement is turned on its own by `^degrees` in the map file
  ([Adding maps](docs/adding-maps.md)).
  The quest devices `stand`, `wide_stand` and `receiver` and the ship's fittings
  `power_switch`, `reactor`, `helm`, `bunk`, `war_table`, `cargo`, `drone_rack`,
  `pylon`, `capsule_armour`, `capsule_sapling`, `laser_gate` and `ship` have no
  flat form: they are always drawn as their models and take no sprite. `laser_gate` is
  a door. `monitors` is a wall of eight screens, always a model too, but its
  sprite is what the screens show: one sheet of 4 by 2 pictures, the same for
  every such panel. `ship` hangs over the party's head: it is looked at and never acted on,
  so it takes no dialogue, trade, spells, training or fight,
  and its emitter stands over the NPC's own tile. A stand's well and cut
  stones take the colour of what floats over it, see
  [quest devices](docs/adding-quests.md#quest-devices). The map editor
  shows a picture of the model with what floats over it; the in-game world map
  marks it with its symbol from `prop_shapes` in `assets/world_atlas.yaml`.
- `quest_panel` turns a quest prop into a device with its own panel, see
  [quest devices](docs/adding-quests.md#quest-devices).

## Step 1: Define the NPC
Add an entry under `npcs:` in `assets/npcs.yaml`.

### Spell trader example
```yaml
npcs:
  my_spell_mage:
    name: "Archmage Merlin"
    type: "spell_trader"
    sprite: "elf_warrior"
    render_category: "npc"       # a person; a 4-frame idle sheet animates automatically
    size_class: "person"         # people use the shared person size (config graphics.size_classes)
    dialogue:
      greeting: "Greetings, traveler!"
      insufficient_gold: "You need {cost} gold."
      already_known: "{name} already knows {spell}."
      success: "The knowledge flows into {name}."
    spells:
      fireball:
        cost: 500            # the ONLY required field per spell
```

Notes:
- The YAML key (`fireball`) is the spells.yaml SpellID. A catalog entry only
  authors the price: `name`, `school` and `description` are backfilled from
  spells.yaml at load
  (`backfillTraderSpells`); a missing `cost` fails the load.
- There are no spell-level or mastery requirements.
- A character must already have the matching magic school open to learn the spell.
- Dialogue strings are used. You can use `{name}`, `{spell}`, `{cost}` or printf-style placeholders.

### Merchant example (sell + buy)
```yaml
npcs:
  merchant_general:
    name: "Trader Marcus"
    type: "merchant"
    sprite: "elf"
    render_category: "npc"
    size_class: "person"
    sell_available: true
    dialogue:
      greeting: "Welcome to my shop!"
    inventory:
      - key: "health_potion"
        cost: 50
        quantity: 10
      - key: "iron_sword"
        cost: 200
        quantity: 3
```

### Merchant example (sell only)
```yaml
npcs:
  desert_merchant:
    name: "Sahim the Wayfarer"
    type: "merchant"
    sprite: "merchant"
    render_category: "npc"
    size_class: "person"
    sell_available: true
    dialogue:
      greeting: "Spare tools and trinkets? I pay fair coin."
```

Notes:
- If `inventory` is empty, the left list shows "No stock for sale."
- If `sell_available: false`, the merchant won't buy your items.
- A stock entry names its ware by `key`: a `weapons.yaml` or `items.yaml` key (the two never share one). An unknown key fails the load.

### Encounter example
```yaml
npcs:
  bandit_camp:
    name: "Abandoned Shipwreck"
    type: "encounter"
    sprite: "shipwreck"
    render_category: "scenery"   # npc/wall_mounted/door/landmark/scenery/invisible
    size_class: medium_prop       # quantized visible height from config.yaml
    transparent: true
    dialogue:
      greeting: "You hear voices inside the wreck."
      visited_message: "The wreck is quiet now."
      choice_prompt: "What do you do?"
      choices:
        - text: "Leave"
          action: "leave"
        - text: "Attack"
          action: "combat"
    encounter:
      start_message: "Bandits burst from the wreck to attack!"
      quest_id: "shipwreck_bandits"          # optional: links a kill-quest
      quest_name: "Clear the Shipwreck"
      quest_description: "Defeat the bandits hiding in the wreck."
      monsters:
        - type: "bandit"   # monsters.yaml key
          count_min: 2     # NPC encounters roll a count in [min, max]
          count_max: 5
      rewards:
        gold: 200
        experience: 100
        completion_message: "The wreck falls silent."
      first_visit_only: true
```

Notes on encounters:
- Monsters are spawned dynamically near the NPC on trigger (count rolled in
  `[count_min, count_max]`, both at least 1). It needs a group, and only monsters
  that fight: no animal, caravan, fish, idol or arena champion. The encounter
  `type` (e.g. `bandit_camp`) is just a label - it is not branched on in code.
- A fight with a `quest_id` or with `frees_captives` is fought once: it needs
  `first_visit_only: true`, or the game does not start.
- `rewards` may also carry a `treasure_chest` (same shape as map encounters,
  see below) that spawns when the encounter is cleared.

### Other services and encounters

For quest offer/turn-in choices, state-dependent dialogue, and service unlocks,
use the [quest guide](docs/adding-quests.md). A quest giver also needs a
[dialogue portrait](docs/adding-quests.md#connect-an-npc). A new dialogue
`action` needs an implemented handler; arbitrary action names do not create
mechanics.

`stock_refresh_weeks` refills authored finite stock on the calendar schedule.
`stock_weapons_rarity` with positive `stock_weapons_cost` supplies a generated
weapon rack from the `general` catalog group. Non-gold merchants cannot set
`sell_available: true`.

A coin shop that buys from the party may pay a flat offer for chosen goods:
`buys: {grave_orchid: 900}` (item key -> gold per unit; the Merchant skill does
not change it). The merchant names each offer after its greeting, and the
goods glow in the party's bag at that shop.

A stock entry can be priced in goods instead of currency:
`barter: {solstice_thermal_core: 1, solstice_furnace_ceramic: 2}` (at most two
goods; no `cost`, `currency_item` or `gold_cost` with it). A gathering
ingredient may only be bartered for gathering ingredients. A stock entry's
`requires_quest` keeps it off the shelf until that quest is finished and its
rewards claimed; like an NPC gate, the quest must be obtainable (a placed NPC
gives it, or it starts active). A tab is all barter (an exchange tab, which
buys nothing from the party) or all priced; mixing them fails the load, and a
`sell_available` shop needs a priced tab to buy at. A shop that also has
dialogue lists its stock tabs after Talk (Tovan: Talk, Shop, Exchange).

A `loot_crate` NPC gets its loot from `loots.yaml crates`, keyed by NPC ID.
A `spell_lectern` uses its `lectern` block. A `door` uses explicit `door_behavior`;
a champion portcullis is different from a key/stat-unlocked door. A
`control_shield` takes no key: `door_control` names the switch
(`map_configs.yaml adventure.controls`, by id) that drops it for the rest of the
run; on a scheduled map (`adventure.opening_owned`) each fresh visit raises it
again, `respawn_days` does not. The map must carry that switch, thrown by an NPC
choice with `action: adventure_control`; a thrown switch drops that choice and
shows its `visited_message`. See `ship_shield` and `ship_shield_switch`. Copy a
matching shipped definition and validate its complete behavior block.

`appears_after_quest` keeps an NPC out of the world until that quest is done,
like Oruun's warship over the Mage Tower. A door kept out this way bars nothing;
once the quest is done it closes, but never on a party standing in it.

For pre-placed monster groups and reward chests, use map `clear_encounter` or
`clear_encounters`; see [maps](docs/adding-maps.md#encounters-and-respawning).

## Step 2: Place the NPC in a map
Example map line:
```
...@.....>[npc:my_spell_mage]
```
The `@` marks the NPC tile; the tag binds it to your NPC key.

## Testing checklist
- Run the [shared validation checklist](docs/content-authoring.md#verification).
- NPC appears at intended map location.
- Interaction works with `T`.
- Spell trader teaches priced spells to characters with the matching open school.
- Merchant buy/sell works as expected.
- Encounter spawns monsters and rewards properly.
