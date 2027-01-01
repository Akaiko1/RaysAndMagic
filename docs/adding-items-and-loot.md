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

This example contains an accessory, a consumable, and a trinket to sell:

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

Use lowercase `common`, `uncommon`, `rare`, `legendary`, `unique` or `relic`
for `rarity`. An omitted rarity means common. The game reserves `relic` for
campaign difficulty equipment and rejects it on weapons.

A trinket's subcategory is not written anywhere: the card, the shops and the
editor's Items page work it out from what uses the trinket.

| Subcategory | The trinket |
| --- | --- |
| Alchemy Component | is an ingredient in `alchemy_recipes.yaml` |
| Trade Good | pays for some ware in `npcs.yaml`, as a currency or in barter |
| Key | has `door_key` or `master_key` above 0 |

A price in gold, a merchant's special offer included, makes no Trade Good.

A merchant's `Sell trinkets` button takes the trinkets without a subcategory that
the merchant pays for: by `value`, or by a special offer. It also leaves those
that a quest asks for, those that work from the bag
(`personal_inventory_regen_pct`) and legendary ones, which have a place in the
collection. Monster cards have `type: card` and are never part of that sale.

An item that opens the world map (`opens_map`) or offers the path of the Lich
(`promotes_lich`) must have `type: quest`; the boot refuses any other. So must a
`barrier_tool`: used beside a quest site's barrier it opens every barrier of that
hunt and is used up.

Sets live in the same file under `item_sets`; pieces use `set: <key>`. Only
armor, accessories and weapons can be pieces.
`pieces_required` counts equipped pieces on one wearer. For a mixed item/weapon
set use `required_pieces` with exact keys. Other set bonuses include
`stun_duration_pct`, `bonus_crit_chance`,
`fiery_riposte_pct`, `fight_opener_actions` (act first when a fight starts),
`heal_follow_up_spell` (a heal swings back as a free offensive spell) or
`stationary_damage_reduction_pct` (less damage while the party holds ground).

Two optional set fields block direct hits from monsters. Use a positive
integer amount of damage or omit the field. Only the strongest value of each
kind applies.

- `ally_opener_ward: 20` (Ossuary Watch) gives each other living hero a ward
  at combat start. Their next direct hit with damage remaining consumes the
  ward and blocks up to 20 damage. The wearer cannot grant it to themselves.
- `heavy_hit_ward: 15` (Tideclasp) blocks 15 damage for the wearer once per
  fight, on the first direct hit with at least 15 damage left after the ally
  ward. A smaller hit leaves this protection ready.

Both can apply to the same hit. See [damage layers](damage-layers.md) for
the order of defenses and how saves preserve spent wards.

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
roll; an elite's second chance may pick a card that missed). A card entry in a
monster's table is `{type: item, key: <card>}` with no `chance`, `rolls`, `min`
or `max`, listed once per table; the load rejects a card entry that carries a
non-zero one, or the same card twice.
A card proc comes with the number it acts with, and the load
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
boss_drop_caps: {item: 0.33, material: 0.60}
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
crates:
  trail_chest:
    rolls: 3
    roll_sources:
      - {pool: catalog, group: general, item_type: any, rarity: rare, weight: 85}
      - {pool: catalog, group: trophy, item_type: any, rarity: legendary, weight: 8}
      - {pool: catalog, group: card, item_type: any, rarity: legendary, weight: 7}
```

| Source | Meaning |
| --- | --- |
| `loots.<monster key>` | Each entry rolls independently; `chance` is 0..1, omitted `rolls` means one attempt. An item, weapon or harvest entry may add `min`/`max` (1 <= min <= max): when it lands it drops that many units, one stack for consumables and trinkets, separate pieces for gear (one when omitted). One optional `{type: gold, min, max}` entry is the coin the monster carries, rolled at spawn; `boss_loot`, `loot_groups` and `type: table` references never carry gold |
| `loot_groups.<group>` | Shared entries: `{type: table, key: <group>}` merges a group into a table; `{type: first_of, key: <group>}` rolls the group in order and keeps only the first success (the champion trophy) |
| `{type: set, key: <item set>}` | One random piece of an `item_sets` set, at the entry's `chance`; `rolls` gives more pieces, `min`/`max` is rejected. A set that holds a weapon is refused here: name its pieces as separate entries |
| `boss_loot` | Entries appended to each YAML-classified boss's normal drops |
| `difficulty_loot.<difficulty>` | A list of `{monster, item, chance}` entries for `hard` or `impossible`. Each relic belongs to one monster and is listed once, under the easiest difficulty that gives it; the harder one gives it too, at the same chance. Roll once on a credited kill beside the regular table. Summons cannot drop relics, day and night packs can. The boot refuses wildlife, fish and caravans as a source. |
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
| `map` | one weighted entry from non-boss monster kinds placed on the map or open-world region | optional `rarity` |
| `catalog` | a uniform pick of `item_type`: armor, accessory, consumable, trinket, weapon, device or any | `item_type`, optional `group` and `rarity` |
| `item` | a named item, optionally a stack | `item`, optional `quantity_min` and `quantity_max` |
| `equipment_slot` | any eligible item in one wearable slot across groups | `equip_slot`, optional `rarity` |
| `loot_table` | one roll of that named pool, items and gold as authored | `loot_table` |
| `gold`, `arena_points` | a fixed sum, paid again by every slot that picks it | `amount` |
| `nothing` | an empty slot | none |

`rarity` is `rare` (exactly), `common-uncommon` (a span) or `uncommon+` (that
tier and up). A `map` source with nothing in its span on the current map sits
out, and its share goes to the others. A source with share w over n slots shows
up in 1-(1-w)^n of the chests.

Local drops (`pool: map`) skip the entire table of every monster marked
`boss: true`, including cards and shared boss loot. Each remaining monster
kind contributes once, regardless of how many were placed or killed. Items
shared with a boss keep only the weights from non-boss sources. Catalog groups
and named rewards are independent of this rule. Killing and successful theft
still roll the same monster table independently. For an elite, `rank.loot_rerolls`
of `assets/balance.yaml` (one as shipped) then picks that many random lines that
gave nothing and rolls each of them again at its own chance.

### Catalog groups and chest weights

For a [campaign relic](campaign-difficulty.md#campaign-rewards), use
`rarity: relic` in `items.yaml` and name the item once in `difficulty_loot` in
`loots.yaml`. The rarity alone keeps it out of shops, chests, theft, quests and
starting kits, so a relic takes no `catalog_group`. Achievements in
`assets/achievements.yaml` can use a difficulty suffix: `kills@hard` counts
kills on Hard and on Impossible.

The relic rarity selects amethyst double rails and four inset gems for
both slot and preview icons. The showcase holds four copies of each
relic after the ordinary legendary places. Use the monster definition's
`boss` flag to check the source. `relic_drop_cap` in `loots.yaml` is the
highest chance per kill from a monster that is no boss (`0.08` as shipped); the
boot refuses a higher one. In the editor Mobs > Drops lists relics under
`Hard+` or `Impossible`, and Items names the same source.

The optional `relic_power` on a wearable names one effect by `kind`. See
[the campaign examples](campaign-difficulty.md#playing-the-relics) and the
[field list for each kind](../internal/config/relic_power.go). Use whole
rounds for `duration_seconds` and `cooldown_seconds`, an integer from 1 to
100 for `percent`, a damage school for `school` and a positive tile count
for `radius_tiles`. Supply only the fields that the effect uses. The game
and editor derive the same description from the item. `return_blow` needs
`defer_damage_pct` and `defer_damage_rounds`. `shade_echo` needs
`borrowed_shadow` and shares the party's existing shade. `borrowed_shadow.look`
picks the colours and sparks of that shade (`ShadeLooks` in
[wraith_gear.go](../internal/config/wraith_gear.go)); give a new cloak a look of
its own.

A relic that stores a charge or leaves a mark needs its own row and picture in
`assets/stack_badges.yaml`. The number beside a badge counts charges only. Time
left and the size of a pool stand in the tooltip, and a plain recharge has no
badge.

Set `catalog_group` in `items.yaml` or `weapons.yaml`. A catalog source picks
uniformly from one `group` after filtering by type and rarity. Both fields
default to `general`. Each row has a separate weight. Adding items to a group
changes the odds inside it and leaves other groups alone.

An item that only bosses drop must name its group, `general` included: the boot
rejects it without one, because ordinary chests would hold it too.

| Group | Contents |
| --- | --- |
| `general` | Standard gear, general supplies and goods |
| `trophy` | Signature boss drops, including boss gear and named trophies |
| `card` | All monster cards, derived from `type: card` |
| `monster` | Special drops from ordinary enemies |
| `material` | Ordinary ingredients and trade currencies |
| `regional` | Local materials such as the Solstice reagents |
| `arena` | Champion sets and arena uniques |
| `specialist` | Specialist merchant and smith stock |
| `discovery` | Finds from particular landmarks or props |
| `reward` | Quest, set and encounter rewards |
| `personal` | Equipment tied to a particular character |

The `internal` group marks an item that other definitions build on. Nothing
hands it out: a drop, chest, shop, quest reward or class kit that names one
stops the boot.
Quest items, harvested ingredients, crafted-only output, class equipment and
monster-only weapons stay outside catalog draws and take no `catalog_group`.
Unique gear requires an exact `rarity: unique` in a catalog source. An explicit
named grant can still give unique gear.

Use `Mobs > Drops` to compare chances per kill. They are an ordinary foe's;
the first line says how many missed lines an elite rolls again. Its headings
name the kind of thing, then the difficulty that adds a relic; the loot pool
stands under the name on `Items`. Repeated trials show both the number of
attempts and the chance of seeing at least one copy. For ordered drops, later
sets only roll after earlier sets miss. The set heading shows the chance of
that set winning and each piece has its own chance.

Use `Items > Containers` in the editor to inspect saved placements by map. Each
heading is one independent block: weighted rolls, fixed supplies, gold or packs.
A weighted roll picks one of the groups under it, and a `loot_table` source keeps
its own blocks, which run only when it is picked. Fixed supplies and gold show
`Per chest` alone. An item in a weighted roll or a pack has three chances:

| Column | Meaning |
| --- | --- |
| `In group` | The item, once its group is picked |
| `Per roll` | The item in one roll of its block |
| `Per chest` | At least one copy in the whole chest, over every path to the item |

`map` rows use the monsters of that map. Filters hide rows and keep the chances.

Named tables use relative integer weights and accept `group` on a `rarity`
entry. For example, `church_weapons` gives one weapon after the church is
cleared.

`boss_drop_caps` in `loots.yaml` is required. It limits the resolved chance of
each item per boss kill, including repeated rolls, overrides and shared drops:

- `material` applies to material and regional trinkets, even without a vendor,
  and to ingredients and goods spent in trades, whatever their group. The group
  of a weapon or an armor piece alone never grants this limit.
- `item` applies to everything else.
- Guaranteed material stacks and currency keep their authored quantities. Gold
  uses its own range.

The boot and the editor's save reject a higher rate.

`consumable_packs` on a crate sets how many units a consumable drawn from the
catalog gives: `{default: 10, health_potion: 20}` is ten of anything and twenty
health potions. A crate without it gives one. Every named key must be a consumable
that one of the crate's `catalog` sources can draw, and a crate that rolls a named
`loot_table` takes no packs: its entries carry their own quantities.

The loader is strict: an unknown or removed field (such as the old
`special_rolls`) fails the boot. Copy a shipped crate with the intended pool and
trap behavior, including paired fields.

To make a new item obtainable, add its key to a chosen source after installing
the definition: a drop, a chest, a merchant's `inventory` entry (`key`, for
weapons and items alike) or a quest's `rewards.item_pool`, which gives one of its
keys. See [NPCs](../how_to_add_a_new_npc.md) and [quests](adding-quests.md). Keep
names unique: stacking, stock and some currency paths depend on them.

## Verify

Follow [shared verification](content-authoring.md#verification). Acquire the
item through its intended source, equip/use/sell it as applicable, and reload a
save. Check stack behavior, finite stock, set activation/removal, and that a
generated pool does not accidentally include restricted rewards.

## Specific cache rewards and blessings

On an `item` source `quantity_min` and `quantity_max` are an inclusive stack
range; potion caches use 1..5. The source's weight is its chance per slot, not the
quantity. A named item can be an exclusive reward that no catalog source draws.

A crate can grant a party blessing with `buff:` containing `name`, positive
`duration_seconds`, and `hp_regen_pct` and/or `mana_regen_pct` (0..100, at least
one positive). The status bar shows the picture of the effect, as it does for a
draught. The shared combat clock and regeneration cadence apply in RT and TB; loading derives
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
