# Adding items and loot

Read [shared authoring rules](content-authoring.md) first. Items live in
`assets/items.yaml`, weapons in their own catalog, and drop sources in
`assets/loots.yaml`. Keep these identities separate from display names.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| HP | Hit points. |
| NPC | Non-player character. |
| RT | Real-time mode. |
| SP | Spell points. |
| TB | Turn-based mode. |
| YAML | YAML Ain't Markup Language, the format of the content files. |

## Define an item

This example contains an accessory, a consumable, and a trade good:

```yaml
items:
  pathfinder_ring:
    name: "Pathfinder Ring"
    type: accessory
    equip_slot: ring
    description: "A copper band engraved with an old road."
    bonus_speed: 2
    rarity: uncommon
    value: 60
  field_draught:
    name: "Field Draught"
    type: consumable
    description: "Bitter herbs in a travel flask."
    heal_base: 20
    heal_endurance_divisor: 2
    rarity: common
    value: 25
  polished_pebble:
    name: "Polished Pebble"
    type: trinket
    description: "A river stone with a silver seam."
    rarity: common
    value: 5
```

Equipment uses `equip_slot`, armor category, numeric stats, and resistances.
`endurance_scaling_divisor` (armor class that grows with Endurance) counts only
on leather, chain or plate armor; the boot rejects it on anything else.
Consumables use supported attributes such as healing, mana restoration, revival,
or timed buffs. Timed item resistance uses `resist_buff_school_pct`, not the
spell-only `resist_buff_pct`, and requires the complete duration/icon contract.
See matching shipped draughts before adding one.

Sets live in the same file under `item_sets`; pieces use `set: <key>`.
`pieces_required` counts equipped pieces on one wearer. For a mixed item/weapon
set use `required_pieces` with exact keys. Besides stat and armor bonuses a set
may carry one mechanic: `stun_duration_pct`, `bonus_crit_chance`,
`fiery_riposte_pct`, `fight_opener_actions` (act first when a fight starts),
`heal_follow_up_spell` (a heal swings back as a free offensive spell) or
`stationary_damage_reduction_pct` (less damage while the party holds ground).
A worn item (armor or an accessory with an `equip_slot`; the boot rejects these
fields on anything else) may carry `rewind_cooldown_seconds` (the Chrono
Cape's rewind), `defer_damage_pct` with `defer_damage_rounds` (that share of
an enemy hit comes due that many rounds later, 1..3: the Debtor's Ledger) or
`hit_cap_hp_pct` (while another hero is alive, an enemy hit keeps at most
that share of the wearer's max HP; the rest is split over the other living
heroes: the Feather of the Weigher). Cards use `type: card` and supported
`card_*` attributes; their bonuses apply through the collection system. A
monster's card drops at `card_drop_chance` from `assets/loots.yaml` (bosses at
`boss` or their `boss_overrides` rate, every other monster at `monster`, one
roll). A card entry in a monster's table is `{type: item, key: <card>}` with
no `chance`, `rolls`, `min` or `max`, listed once per table; the load
rejects a card entry that carries a non-zero one, or the same card twice. A card proc comes with the number it acts with, and the load
rejects one without the other: `card_lethal_save_pct` with
`card_lethal_save_restore_pct` (share of max HP and SP restored),
`card_bonus_bolt_pct` with `card_bonus_bolt_accuracy_divisor` (bolt damage is
Accuracy divided by it) and `card_bonus_bolt_label` (the bolt's name in the
combat log), `card_stun_on_hit_pct` with `card_stun_on_hit_seconds`. Copies
of a bolt card add their chances; the bolt that flies is the first collected
bolt card's.

Add `assets/sprites/interface/items/icon_item_<key>.png` for a normal catalog
item. Special inventory types (weapons, spells, traps) have their own icon lookup;
`itemTooltipIconName` in `internal/game/ui_helpers.go` owns this mapping.
Gameplay-neutral `description`/`flavor` and optional `tooltip_effects`/
`tooltip_usage` do not implement mechanics. Check both editor and inventory
tooltips; common usage wording lives in `tooltip_usage_defaults`.

## Choose the drop model

The following standalone example uses existing shipped items so its references
resolve without first installing the examples above:

```yaml
loots:
  goblin:
    - {type: gold, min: 3, max: 12}
    - type: item
      key: health_potion
      chance: 0.15
      rolls: 1
loot_tables:
  trail_supplies:
    rolls: 2
    gold_min: 5
    gold_max: 15
    packs:
      rolls: 2
      items: [health_potion, mana_potion]
      quantities: [2, 4, 8]
    entries:
      - type: item
        key: health_potion
        weight: 3
      - type: weapon
        rarity: uncommon
        weight: 1
```

| Source | Meaning |
| --- | --- |
| `loots.<monster key>` | Each entry rolls independently; `chance` is 0..1, omitted `rolls` means one attempt. An item, weapon, harvest or set entry may add `min`/`max` (1 <= min <= max): when it lands it drops that many units, one stack for consumables and trinkets, separate pieces for gear (one when omitted). One optional `{type: gold, min, max}` entry is the coin the monster carries, rolled at spawn; `boss_loot`, `loot_groups` and `type: table` references never carry gold |
| `loot_groups.<group>` | Shared entries: `{type: table, key: <group>}` merges a group into a table; `{type: first_of, key: <group>}` rolls the group in order and keeps only the first success (the champion trophy) |
| `{type: set, key: <item set>}` | One random piece of an `item_sets` set, at the entry's `chance` |
| `boss_loot` | Entries appended to each YAML-classified boss's normal drops |
| `loot_tables.<pool>` | Each roll makes a weighted pick; weights are relative, not percentages |
| `crates.<NPC key>` | Loot/trap behavior for a `loot_crate` NPC; use a named `loot_table` or complete `roll_sources` |

Monster drops go into a ground bag. An encounter's `treasure_chest` can reference
a named `loot_table`, or explicit `items`/`weapons` keys.

In a named table, an entry can use `rarity` in place of `key`. Each roll in
`trail_supplies` has a 25% chance of drawing a random eligible Uncommon weapon
using the crate catalog filters. The weight applies to the whole weapon pool.
The two extra packs each pick one item and one quantity independently with
replacement.

A crate either rolls a named `loot_table` or fills `rolls` slots from
`roll_sources`. Each slot picks one source by `weight` and draws from it.
Weights are percents in 0.1 steps, and a crate's weights total 100.

| `pool` | One slot draws | Fields |
| --- | --- | --- |
| `map` | one entry from the drop tables of the monsters the map (or open-world region) was created with | optional `rarity` |
| `catalog` | a uniform pick of `item_type`: armor, accessory, consumable, trinket, weapon or any | `item_type`, optional `rarity`, `no_loot_too` |
| `loot_table` | one roll of that named pool, items and gold as authored | `loot_table` |
| `gold`, `arena_points` | a fixed sum, paid again by every slot that picks it | `amount` |
| `nothing` | an empty slot | none |

`rarity` is `rare` (exactly), `common-uncommon` (a span) or `uncommon+` (that
tier and up). A `map` source with nothing in its span on the current map sits
out, and its share goes to the others. A source with share w over n slots shows
up in 1-(1-w)^n of the chests. The catalog never rolls the unique tier, quest
items or goods marked `no_loot`; a named `loot_table` may still list them, and a
`catalog` source with `no_loot_too: true` draws the `no_loot` goods as well (the
Captain's Strongbox holds any legendary this way). A weapon marked `kit_only`,
such as the Monk's fists, or `monster_only`, such as the ship turrets' Chain
Gun, is never given by anything.

`consumable_packs` on a crate sets how many units a consumable drawn from the
catalog gives: `{default: 10, health_potion: 20}` is ten of anything and twenty
health potions. A crate without it gives one. Every named key must be a consumable
that one of the crate's `catalog` sources can draw, and a crate that rolls a named
`loot_table` takes no packs: its entries carry their own quantities.

The loader
is strict: an unknown or removed field (such as the old `special_rolls`) fails
the boot. Copy a shipped crate with the intended pool and trap behavior,
including paired fields.

To make a new item obtainable, add its key to a chosen source after installing
the definition. Merchant `inventory` instead uses the exact display name and
`type: weapon` for weapons; other stock resolves through the item catalog.
Ordinary quest `rewards.item_pool` picks one item key. See [NPCs](../how_to_add_a_new_npc.md)
and [quests](adding-quests.md). Keep names unique: stacking, stock, and some
currency paths depend on them.

## Verify

Follow [shared verification](content-authoring.md#verification). Acquire the
item through its intended source, equip/use/sell it as applicable, and reload a
save. Check stack behavior, finite stock, set activation/removal, and that a
generated pool does not accidentally include restricted rewards.

## Specific cache rewards and blessings

Additional `roll_sources` pools:

| Pool | Required fields | Result |
| --- | --- | --- |
| `item` | `item: <item catalog key>` | One explicitly named item |
| `equipment_slot` | `equip_slot: <slot>` | Random catalog equipment for that slot; optional `rarity` |

`quantity_min` and `quantity_max` author an inclusive stack range where supported
by the source. For potion caches use 1..5. A source weight is its chance per slot,
not the quantity. Explicit item pools can grant an exclusive reward without
adding that reward to the general catalog roll.

A crate can grant a party blessing with `buff:` containing `name`, `status_icon`,
positive `duration_seconds`, and `hp_regen_pct` and/or `mana_regen_pct` (0..100,
at least one positive). Its icon must resolve to a shipped picture:
a status badge, or the icon of a technique, spell or item, by its key; any other
sprite by its file name without `.png`, which the map editor does not list. The
shared combat clock and regeneration cadence apply in RT and TB; loading derives
power and duration limits from current YAML. Give the prop its unused/used art
and editor/map availability; placement is a separate authoring decision.

## Persistent item features

- `legacy_names` accepts old display names when renaming an item. Conflicts are
  rejected; saves normalize the item to its current definition and name.
- `weapon_base_damage_bonus` adds to the base damage of each equipped weapon in
  that weapon's element; author it on the applicable equipped item.
- `personal_inventory_regen_pct` grants its personal owner regeneration while
  carried in that hero's inventory. It uses the existing regeneration rule;
  duplicate copies do not multiply the percentage.
- Devices need explicit `use_action`. `jump` uses validated jump fields;
  `summon` uses `summon_distance_tiles` and the shared random-summon path.
  Both need a positive `use_cooldown_seconds`: the device's saved integer
  recharge, displayed on every inventory icon. `throw_flask` carries a `flask:`
  block with `reusable: true` and a `projectile_fx` (never `crafted_only`), so
  the device is never consumed, and must not author `use_cooldown_seconds`: a
  thrown flask is paced by the hero's action cooldown like any attack. Do not
  infer an action from `type: device` alone.

For spell-bearing items, see [spell authoring](../how_to_add_a_new_spell.md).
`autocast_interval_rounds` and `control_saves` belong to their shared gameplay
configuration, not to copied item definitions. Reuse the cast transaction and
its costs instead of implementing another spell path inside item use.
