# How to Add a New Weapon

Weapons use `assets/weapons.yaml`. Read [shared authoring rules](docs/content-authoring.md) first.

## Overview
- Each YAML key is the weapon key used by loot tables and config lookups.
- Display-name lookups use the authored catalog index. Keep names unique; do not infer a key from the name.
- Ranged vs melee is determined by `range` (tiles): `range > 3` is ranged.

## Step 1: Add the weapon to assets/weapons.yaml

### Melee example
```yaml
weapons:
  mithril_sword:
    name: "Mithril Sword"
    description: "A legendary sword forged from pure mithril"
    category: "sword"
    damage: 15
    range: 2
    bonus_stat: "Might"
    crit_chance: 20
    rarity: "legendary"
    value: 800

    melee:
      arc_type: 3

    graphics:
      slash_color: [200, 255, 255]
```

### Ranged example (bow)
```yaml
weapons:
  longbow:
    name: "Longbow"
    description: "A powerful longbow with extended range"
    category: "bow"
    damage: 9
    range: 12
    bonus_stat: "Accuracy"
    crit_chance: 15
    rarity: "rare"
    value: 300

    physics:
      speed_tiles: 12.0
      range_tiles: 12.0
      hitbox: standard     # standard | wide; sizes in config.yaml world.projectile_hitboxes

    graphics:
      max_size: 40
      min_size: 2
      base_size: 14
      color: [160, 120, 80]
```

## Step 2: Make it obtainable
- Add to `assets/loots.yaml` under a monster key.
- Add to merchant inventory (`assets/npcs.yaml`).
- Use an encounter reward chest for an explicit weapon reward; ordinary quest
  `item_pool` rewards accept item keys, not weapons. See [quests](docs/adding-quests.md).

## Important fields
- `category`: used for class restrictions and mastery.
- `range`: in tiles; `> 3` is ranged.
- `melee`: required for melee weapons, refused on ranged ones.
- `physics`: required for ranged weapons. `hitbox` is `standard` (0.5 tile) or `wide` (1.0 tile, large shots); sizes live in `config.yaml` `world.projectile_hitboxes`. A raw `collision_size_tiles` is rejected at load. `speed_tiles` is tiles a second and `range_tiles` equals `range`; for bows and blasters Ballistics adds speed and, from Master on, range. A shot reaches its range in a whole number of ticks, so it may fly a little slower than written. No shot moves farther in one tick than the smallest body is wide, 0.375 tile (45 tiles a second at 120 ticks), or it could pass a target: a faster `speed_tiles` is refused, and a skill bonus stops there.
- `graphics`: required for visuals (slash or projectile).

## Optional fields
- `bonus_stat_secondary`
- `damage_type`
- `max_projectiles`
- `bonus_vs` (monster name, key, or family/type to damage multiplier, above 0)
- `stun_chance` (0.0-1.0) + `stun_seconds`
- `disintegrate_chance`
- `aoe_radius_tiles` (splash radius; hits all monsters within N tiles)
- `crit_chance`, `value`, `rarity`
- `cooldown_multiplier` (overrides the category's attack-speed multiplier, e.g. Bow of Hellfire 1.7)
- `spell_cooldown_multiplier` (scales the wielder's spell cooldowns, e.g. Archmage Staff 0.8)
- `projectile_school` (renders the projectile as that school's spell orb instead of an arrow)

For melee, `arc_type` is 1 (single target), 2 (front and flank), 3 (three
positions), or 4 (five positions). `arc_angle` and `hit_delay` are removed fields.

### Encounter effects

Add these optional fields to the weapon itself. Percentages are integers
from 1 to 100. Durations are positive multiples of one combat round (3 seconds).
The game builds the tooltip from the fields.

| Example | Effect |
| --- | --- |
| `reach_pin_seconds: 3` | Requires melee and range 2 or more. A damaging hit beyond one tile roots a mobile non-boss once per foe per fight. It can still attack. |
| `fork_shot: {radius_tiles: 2, damage_pct: 50}` | Requires a bow with projectile physics and a positive radius. Fire one extra arrow at the nearest other eligible foe ahead within this radius of the main target. Both shots must be clear and in range. The extra arrow copies the main one, its crit and hit effects included, at `damage_pct` of that arrow's damage. |
| `banked_ember: {hp_lost_pct: 50, target_max_hp_cap_pct: 3}` | Requires melee. A surviving wielder stores the strongest share of HP lost to a melee blow this fight. The next damaging primary hit with this weapon adds that much Fire without a crit. Only this bonus is capped by the target's max HP. A cap that rounds down to zero leaves the charge intact. |
| `first_hit_sp: 50` | Restore up to this many SP on the wielder's first damaging hit with the weapon each fight. Excess is lost. Peaceful wildlife neither pays nor spends the effect. |
| `bell_stun: {hits: 3, seconds: 3}` | Count damaging primary hits by one hero against one foe. At the positive hit threshold the party gets one stun attempt against that foe per fight, subject to diminishing returns. |
| `expose_guard: {bonus_pct: 50, limit: 12}` | A damaging hit marks the foe for another hero's next damaging primary weapon hit. Increase normal damage after armor up to the positive flat limit before resistance. The consuming hit cannot mark again. |
| `break_telegraph: true` | A damaging hit cancels a non-boss's pending telegraphed attack once per foe per fight. The attack's cooldown continues. |

The game tracks these uses by hero and foe across saves and mode changes.
One round out of combat clears charges, marks and spent uses, even if the
opening blow killed the only enemy.

### Class minimums
Each weapon class has a floor for `range` and `arc_type`, authored in
`weapon_class_minimums` at the end of `assets/weapons.yaml`. A weapon may go
above its class floor (there are no maximums) but never below it; the load
fails otherwise. Current floors:

| Category | Minimum |
|---|---|
| `spear` | `range: 2` |
| `mace` | `arc_type: 2` |

Add a row there, not a special case in code, when a class gets a new floor.
Ranged magic weapons with `projectile_school` must use the matching `damage_type`.

Additional supported mechanics include `volley`, `pierce_count`,
`ricochet_targets` with `ricochet_range_tiles`, `double_strike`,
`true_damage_pct` (that share of each hit becomes true damage),
`death_burst_max_hp_pct` with `death_burst_radius_tiles`, the Clock Tower
riders (`hour_strike_marks` with `hour_strike_multiplier`, `toll_echo_pct`,
`fresh_target_min_hp_pct` with `fresh_target_multiplier`, `jam_seconds`,
`buff_duration_pct`), `target_hp_damage_pct` (up to +N% damage, scaled by
the target's remaining HP share: the Sandglass Khopesh), a `signature` (`solar_flare`, `rune_discharge`,
`returning`, `skirmish`, `wind_up`; `skirmish` stores `charge_limit` charges,
one per `charge_move_tiles` the party moves, and a charged shot always crits;
`wind_up` winds a spring per unfired round and fires them as extra bullets),
and paired status fields. A renamed weapon lists its former display names in
`legacy_names` so saved copies refresh to it; a copy that no longer fits its
slot after a change loads in its owner's bag. Copy the complete mechanic from an existing weapon;
load-time validation checks its required pairs. Set `catalog_group` to select the pool for random draws.
Use `catalog_group: trophy` for a signature boss weapon. Leave the group out for general
gear, including generated merchant racks. Explicitly named stock and monster
drops are independent of this group. `kit_only: true` marks a class's own weapon
and `monster_only: true` one that only monsters fire (`projectile_weapon`):
nothing may drop, sell or draw either
([crate sources](docs/adding-items-and-loot.md)).

[Shared damage rules](docs/content-authoring.md#damage-and-hit-scope) explain
critical hits, Designate Target, true damage, splash, and primary-only riders.
Do not implement these independently for a new weapon.

## Art and presentation

Add `assets/sprites/interface/weapons/icon_weapon_<key>.png` using the
[shared icon contract](docs/content-authoring.md#assets-and-animation).
Effect text is derived through `WeaponDefinitionConfig.EffectLines` and
`CoreEffectLines`, then composed by the shared character card template. Check
both the game tooltip and editor card when adding a new mechanic.

## Class restrictions
Weapon access and mastery use the class/skill catalog in
`internal/character/catalog.go` and the character equipment rules. Verify the
intended class can equip the weapon; a YAML category does not grant a skill.

## Testing checklist
- Run the [shared validation checklist](docs/content-authoring.md#verification).
- Melee weapons have `melee` and `graphics`.
- Ranged weapons have `physics` and `graphics`.
- Weapon can be acquired and equipped.
- Attacks render and hit correctly.
