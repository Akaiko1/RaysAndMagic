# How to Add a New Monster

Monsters use `assets/monsters.yaml`. Read [shared authoring rules](docs/content-authoring.md) first.
Take level, HP, damage and experience from [Monster design](docs/monster-design.md).

## Overview
- Monsters live in `assets/monsters.yaml`.
- Loot tables are in `assets/loots.yaml`.
- Authored map placement uses a lowercase letter; scheduled or summoned creatures
  can omit `letter`.
- Radii in `monsters.yaml` are in tiles (1 tile = 64px).
- `size_class` sets the sprite size: one of `small`, `medium`, `person`, `large`, `huge`. The per-class height in tiles lives in `config.yaml` under `graphics.size_classes`. A raw `size_multiplier` is rejected at load.
- `size_class` also sets the collision body (movement and projectile hits) from `config.yaml` `world.monster_bodies`: small 24 px, medium 40 px, person/large/huge 48 px. Bodies are capped at 48 px so every monster fits 1-wide corridors. Raw `box_w`/`box_h` are rejected at load.
- Monsters render as thin slabs (standees). The slab side takes the art's average colour, where saturated pixels count more. If small bright accents on mostly grey art make the side look wrong (a coloured rim, thin spikes that look cut off), set `standee_core: silhouette_edge`: the side then takes the average colour of the silhouette's outline. Any other value is rejected at load.

## Step 1: Define the monster
Add a new entry under `monsters:` in `assets/monsters.yaml`.

Minimal example:
```yaml
monsters:
  ice_troll:
    name: "Ice Troll"
    level: 7
    max_hit_points: 160
    armor_class: 11
    experience: 190
    damage_min: 17
    damage_max: 25
    alert_radius: 3        # tiles
    attack_radius: 1       # tiles
    speed: 1.1
    animate_when_idle: false # optional; true loops the walking sheet at rest
    sprite: "goblin"       # animation family in assets/sprites/mobs/
    biomes: [forest]
    letter: "v"            # lowercase, unique in its biome scope (see "Biome restriction")
    size_class: large       # small | medium | person | large | huge
    resistances: {}
    challenge: {follow_through: lead}  # its moves on Hard and Impossible, see "Harder difficulties"
    reflection_color: "#6F8FA8"        # the main colour of its art
```

Key requirements:
- When authored, `letter` must be lowercase (map spawns recognize a-z) and unique
  within its biome scope - see "Biome restriction" below.
- `sprite` names the animation family in `assets/sprites/mobs/` (without a suffix or extension).
- `alert_radius` and `attack_radius` are in tiles.
- `speed` is the one movement speed (real time: pixels per 60 Hz frame).
  Turn-based combat turns it into steps per
  movement action, `speed / ai.turn_step_speed` (2.0 in
  `assets/balance.yaml`). The rate can be fractional: the remainder carries over, so
  2.4 walks 1, 1, 2, 1, 1 and 3.0 walks 2, 1, 2, 1, 2. A chasing monster
  moves at least one tile and at most 4 per action, and a walk stops where
  the monster can strike. `speed: 0` never moves: nobody can bind or charm it,
  it guards no loot and stays behind when the party travels. Calm walks (patrol,
  wandering, the walk home) go at half speed as in real time, with no
  one-tile floor: 1.5 patrols 0.375 tiles a turn. Wildlife roam at that pace
  and flee at full speed; caravans always walk at full speed. The editor's
  Mobs page shows both rates ("moves", "patrol moves") and their first five
  rounds.

## Biome scope

Add `biomes: [water]` inside a monster definition to restrict its map-letter
lookup to that biome. A biome-specific definition wins over a universal one;
omitting `biomes` provides a universal fallback. Letters may be reused across
disjoint biome scopes. A letter with no matching definition produces no spawn.
Check the existing catalog before choosing a letter.

## Step 2: Add a sprite
Save the [atlas portrait](docs/atlas-miniatures.md) in
`assets/sprites/interface/atlas/` and the directional animation sheets
in `assets/sprites/mobs/`. Animated monsters need no
standalone combat PNG. Name each sheet `<sprite>_<action>_r.png` or
`<sprite>_<action>_l.png`. Supply at least one facing per action. Each
sheet contains four square cells.

- Use `walking` and `dying` for ordinary creatures. Include `attacking`
  for monsters with melee damage or a projectile.
- Arboreal creatures also use `climbing`, `jumping`, `descending` and `perched`.
- A fish uses only `leaping`. For a monster drawn as a 3D model see `model`
  below.
- The default impact point is the visible vertical centre of the first walk
  frame. Only set `impact_center_y` to preserve an intentional aim point.
  It is a fraction of the frame height from the top, with 0 for automatic
  measurement and 1 at the bottom. Changing it affects projectile height.

Follow the
[shared animation contract](docs/content-authoring.md#assets-and-animation).
Check the silhouette, baseline, directions, and size in the editor's Mobs tab
and at gameplay distance.

By default a waiting monster holds the first walking frame. Choose at most
one optional resting animation in the monster definition.

- For a periodic gesture in turn-based play, add a four-cell
  `<sprite>_idle_r.png` or `<sprite>_idle_l.png` for each walking direction
  the monster has. Keep the walking sheet's cell size (boot checks it),
  facing and footing.
  Set `tb_idle: {frame_ms: [180, 300, 200, 120]}` for cells 1 through 4.
  To revisit a cell, set `order` explicitly, for example
  `tb_idle: {frame_ms: [160, 130, 250, 130, 160], order: [1, 2, 3, 4, 1]}`.
  Each step needs a duration of 1 to 5000 milliseconds. Visit all four cells.
  The neutral pause varies by monster ID within the minimum and maximum in
  `graphics.monster.tb_idle_pause_seconds`. Ambient creatures, inert props
  and ward idols do not use this option.
- For a monster that stands and breathes, add the same four-cell idle sheet
  and set `idle_loop: {frame_ms: [620, 420, 620, 420]}`. It plays without a
  pause in both play modes and replaces the first walking frame whenever the
  monster stands still; a stunned one holds the first step. `order` works as
  above.
- For a continuous loop of the walking sheet in both play modes and the
  editor's Mobs preview, set `animate_when_idle: true`. This uses
  `graphics.monster.walk_frame_seconds` and works independently of `speed`.

Movement, strikes and special motions keep priority. Boot checks the required
sheets. Resting settings reload from YAML on save
restoration. The animation phase is transient.

## Step 3: Optional ranged attacks

Set `projectile_weapon` to a weapon key or `projectile_spell` to a spell key,
plus `ranged_attack_range` in tiles. Use a supported projectile definition and
check both combat modes; a display name is not a catalog key.

## Step 4: Optional flags and abilities
Plain flags stay top-level keys:
- `perfect_dodge`
- `flying`
- `passive_until_attacked` (won't aggro until struck)
- `point_blank`: a ranged monster that shoots at a neighbour tile too instead
  of striking by hand, like the crew of Oruun's ship. Silenced, it strikes by
  hand.
- `emplacement`: a gun fixed to the floor. It needs a projectile and
  `speed: 0`, never walks, runs away or strikes by hand, fires in any
  direction within `ranged_attack_range`, a neighbour tile included, and no
  random summon calls it. See `ship_turret`.
- `model`: draws the monster as a 3D model of that shape
  (`internal/game/render_monster_model.go`). The model turns its own parts at
  the target and leaves a dark wreck. A model with its own silhouette
  (`ship_turret`) needs only a static `sprite`. A painted model (`old_tally`)
  takes its paint from the first walking frame and keeps the usual animation
  sheets for the editor, cards and play with 3D props off.
- `attack_cooldown_multiplier`: the one attack speed (default 1; 0.5 attacks
  twice as often). Real time scales the attack cooldown by it. Turn-based
  combat turns it into swings per attack action, `1 / multiplier`, which can
  be fractional: the remainder carries over to the next action, so 0.7 (1.43)
  swings 1, 2, 1, 2, 1. Enrage's `cooldown_mult` multiplies the rate the same
  way. A monster always swings at least once per action, at most 8 times.
  There is no separate attacks-per-round field. Champions are the exception:
  they always swing twice per turn-based action. The editor's Mobs page shows
  the rate to two decimals and the first five rounds.

Every combat ability lives in one `abilities:` map, one entry per kind. A
kind you leave out is absent; there are no per-ability on/off flags.

```yaml
monsters:
  ice_troll:
    name: "Ice Troll"
    level: 7
    max_hit_points: 160
    armor_class: 11
    experience: 190
    damage_min: 17
    damage_max: 25
    alert_radius: 3
    attack_radius: 1
    speed: 1.1
    sprite: "goblin"
    biomes: [forest]
    letter: "v"
    size_class: large
    resistances: {}
    challenge: {follow_through: lead, rend: support}
    reflection_color: "#6F8FA8"
    abilities:
      stun: {chance: 0.15, seconds: 3}
      melt_armor: {chance: 0.25}
```

| Kind | Fields | Effect |
|---|---|---|
| `telegraph` | `name`, `kind`, `school`, `shape`, `range`, `cooldown_seconds`, `warning_visual: {style, color}` (the look of the marked tiles), `damage_percent`, `riders` (required with damage; see party attacks; a shield has neither); optional `duration_seconds` (required for shield, slow, root and sustained fields: how long the field, shield or landed status lasts), `sustain_percent` (the lingering field's damage per second, percent of the attack; not for a shield), `field_visual: {style: basalt}` (the look of that field, required with it; `color` only for a style that takes one; shape `lane`, or the map's own field with `shared_cooldown`, which has no `field_visual`), `below_hp_percent` | A marked-tile attack the party sees coming and can step out of. Every one warns for `combat.telegraph_seconds` (`assets/balance.yaml`); in turn-based play the mark takes one of the monster's turns and the strike the next one ([telegraphs and turns](docs/telegraphs.md)). `kind`: strike, charge, slow, root, shield, push, retreat. `shape`: lane, burst, cone, target. `school`: fire, water, earth, air. See the solstice monsters. |
| `root_party` | `chance`, `seconds` | An attack roots the whole party. |
| `rear_blink` | `chance`, `range_tiles` | A ranged attacker blinks behind the party and strikes. Needs a ranged attack; `range_tiles` runs from 2 up to `ranged_attack_range`. |
| `pounce` | `range_tiles`, `cooldown_seconds` | Leaps to melee from range, e.g. the puma. |
| `phase_shift` | `range_tiles`, `cooldown_seconds` | A walker blinks up to `range_tiles` (2-8) straight along a row or column across chasms or water, onto the first walkable tile beyond them (it may pass over the party), toward the party, only when its pursuit finds no walking route to an attack position or that walk is more than `ai.phase_shift.detour_factor` (`assets/balance.yaml`) times the walk-and-blink plan (config.yaml; the cooldown still to run counts as walking; with no route it waits on the launch tile). Walls, doors and exits block it. Not for `flying: true`; `cooldown_seconds` is whole 3 s rounds. Planning it costs several pursuit repaths per replan: author it for small dungeon maps, not open-world packs. E.g. the solstice chamber mobs. |
| `poison` | `chance`, `duration_seconds` | A hit poisons the target. |
| `ignite` | `chance`, `duration_seconds` | A hit sets the target on fire. |
| `stun` | `chance`, `seconds` | A hit stuns the target. |
| `dispel` | `chance` | A hit strips a buff from the party. |
| `melt_armor` | `chance` | A melee or projectile hit melts the struck target's armor (heroes and party allies): for 5 TB rounds / 15 s, armor reduces physical damage by at most 33%. It refreshes and never stacks; breath, novas, telegraphs and traps never melt armor; Purify cleanses it. |
| `resist_pierce` | `percent` (1-100) | Its hits and lingering fields ignore this share of the target's resistance, counted from at most 100%: with 33, a hero at 100% resistance takes 33% of the hit. Armor and wards still count. Every boss and elder dragon has it: write `resist_pierce: *boss_resist_pierce`. |
| `party_attacks` | a list; each entry `key`, `trigger`, `delivery`, `school`, `chance`, `damage_percent`, `targets`, `riders`; optional `ignore_armor`, `range_tiles` | Attacks on several party members at once: breath, fire novas, a piercing volley. See below. |
| `ally_heal` | `chance`, `amount`, `radius_tiles` | Heals itself or a nearby ally instead of attacking. |

A `chance` is in (0, 1]. Each kind's fields are validated at load: a kind
without its magnitude (poison without `duration_seconds`, stun without
`seconds`) fails startup. Every status duration is seconds of whole 3 s combat
rounds: it lasts those seconds in real time and seconds/3 turns in turn-based
play, and a slow lasts whole steps of 3 turns. What each status does to the
party and to monsters lives in `assets/statuses.yaml` (the editor's Actionables
page shows it). The loader is strict: an unknown kind or
field anywhere in a monster entry fails the load, including a flat key from the
old schema such as `poison_chance`.

The editor's Mobs page lists a monster's abilities on its Abilities tab, for
Normal first and then what Hard and Impossible add, and can group the catalog
by ability.

### Harder difficulties (`challenge`, `reflection_color`)

`challenge` names the moves a monster gains on Hard and Impossible. Every
ordinary enemy authors it, also an empty `challenge: {}`: placed on a map, such
an enemy keeps its Normal HP and attack and takes no rank, so `elite` refuses it.
The copies a boss calls gain HP and attack either way. A boss may leave it out;
champions, wildlife, fish and caravans must. Each entry is a move and how it is
used: `fixed` for a trait or an upgrade of an ability it already has, `lead` or
`support` for an attack that joins the roll with that weight. The moves, and
what a monster needs for each (`split_shot` a projectile weapon, `rend` a melee
attack), are in [the bestiary](docs/campaign-bestiary.md). An unknown move, or
one the monster cannot use, fails the load.

`reflection_color` is the main colour of the monster's art, `#RRGGBB`. The
promoted elite of that kind shines in it. It goes with a `challenge` that is not
empty, on a monster that is no boss, `elite` or `emplacement`, and nowhere else.

### Party attacks (`abilities.party_attacks`)

Every attack of the monster's own damage that strikes several party members is
one entry of this list, run by one runtime: each struck member takes its own
damage roll and its own dodge. (A boss that casts the heroes' spells has a
`spellbook` instead; a cast takes his whole action.) Entries roll in list
order. An `attack` entry that fires replaces the one swing or shot it rolled
for: a monster with two attacks a turn still makes the other one. A `nova`
that fires is the boss's action.

`riders: true|false` is required on every party attack, every damaging
telegraph and the trap volley: `true` rolls the monster's on-hit riders
(`poison`, `ignite`, `stun`, `dispel`, `melt_armor`) for each member (or
monster) it strikes, `false` keeps them off. Nothing decides it by an
unwritten rule; the shipped novas say `false`, everything else `true`.

```yaml
monsters:
  ash_drake:
    name: "Ash Drake"
    boss: true
    level: 20
    max_hit_points: 2400
    armor_class: 30
    experience: 2000
    damage_min: 40
    damage_max: 60
    alert_radius: 5
    attack_radius: 2
    speed: 1.2
    sprite: "dragon"
    biomes: [desert]
    letter: "z"
    size_class: huge
    resistances: {fire: 75}
    abilities:
      party_attacks:
        - {key: dragon_breath, name: "Dragon Breath", trigger: attack, delivery: spell, school: fire, chance: 0.33, damage_percent: 100, targets: all, riders: true}
        - {key: inferno, name: "Inferno", trigger: nova, delivery: spell, school: fire, chance: 0.22, damage_percent: 200, targets: all, riders: false, range_tiles: 7}
```

| Field | Values |
|---|---|
| `key` | The attack's identity (tests, the balance sweep). |
| `name` | What the monster card and the log call it: "Ash Drake unleashes Dragon Breath!" (`combat.party_attack.cast`). |
| `trigger` | `attack`: rolls before each swing or shot at the party and replaces that one (in real time a champion rolls for the main hand only). `nova`: a boss nova; it rolls at the boss's action while the party is within `range_tiles`, and between attacks every `boss.nova_ranged_roll_seconds` (`assets/balance.yaml`). A nova needs `boss: true` and `range_tiles`. `toll` and `judgment`: fired only by the boss ability of that name (`chance: 0`, no `range_tiles`); a judgment attack strikes the judged hero and takes no `targets`; a toll ring strikes the whole party and needs `targets: all`. |
| `delivery` | `spell`: a spell channel (magic wards absorb it; a fire spell burns the cards). `shot`: a weapon shot, for `trigger: attack` only (the ranged ward cuts its damage by the ward's percent). |
| `school` | Any damage school. |
| `damage_percent` | A percent of the monster's attack band (1-200), rolled per member: at 100 it hits like the monster's attack. It follows the attack through auto-level. |
| `targets` | `all` living members, or a count drawn at random (Halfling Guile weighs the draw). |
| `ignore_armor` | Armor does not reduce it. |

Every damage number of a telegraph, a party attack or a trap volley is a
percent of the monster's attack (1-200), so auto-level moves it with the
attack.

### Boss kit (all data-driven; see golden_thief_bug)
- `boss: true` - an instakill (disintegrate, Destroy Undead) sears it for
  20% of its max HP as true damage instead of the kill (the types in
  `combat.type_immunities` of `assets/balance.yaml` stay immune to
  disintegrate). Bind Undead, Charm and Dark Elf Binding never take a boss,
  nor a monster with `speed: 0`. `elite: true` marks a strong common
  monster (never with `boss` or `emplacement`): on Impossible every one holds
  the elite rank with its shield and cast. An instakill erases it like any other.
- `type: "formless"` - a boss-only type (it fails the load without
  `boss: true`) that `bonus_vs: {formless: ...}` weapons and cards ask for.
  A boss does not have to be formless.
- `passive_until_quest` + `evade_radius_tiles` + `boss_cooldown_seconds` -
  evades (blinks away, never attacks) until the named quest completes

Nine ability kinds need `boss: true`, and so do `party_attacks` entries
triggered by `nova`, `toll` or `judgment`:

| Kind | Fields | Effect |
|---|---|---|
| `trap_volley` | `count`, `radius_tiles`, `interval_seconds` (whole rounds), `damage_percent` (each trap's hit, percent of the attack), `riders` | Sows fire traps around itself on a cadence; each new volley replaces the old field. |
| `teleport` | `at_hp`, `chance` | At or below `at_hp` it may blink to a random tile. |
| `summon` | `monsters` and either `chance` (optional `first_guaranteed`) or `cooldown_seconds` (whole rounds); optional `count` (default 1), `max` (0 = no cap) | Rallies adds picked from `monsters` (monster keys). Rolled: at most once a round at its attack, in that attack's place (in turn-based play the whole action), and at most once a round when a hero's attack takes HP off it, costing no attack - up to two rolls a round in either mode; damage over time, zones, traps and allies never roll. Timed: surely each time the timer runs out (the first right as the fight starts; kiting cannot stall it). Nothing is rolled or summoned at `max` live adds. Adds spawn about two tiles out, inside the boss's arena and in its sight (never behind a wall), at its auto-level; they give no XP but drop their own gold and loot (intended). |
| `push` | `cooldown_seconds` (whole rounds) | Once its cooldown is over, the boss's next landed attack (on anyone, dodged or not) also shoves the party 1 tile toward the nearest lane of its current health phase; free, the boss still attacks, then the cooldown restarts. Only for the boss of a chamber with `lanes` (map load fails otherwise). |
| `enrage` | `at_hp`, `damage_mult` and/or `cooldown_mult` | At or below `at_hp` it hits harder and/or faster. |
| `toll` | `cooldown_seconds` (whole rounds), `chime` (an `inert: true` monster key), `max_chimes`, `ring_attack` (a party attack with `trigger: toll`) | Once every `cooldown_seconds` the boss's first blow on the party (the attack, a pounce or a shot; in turn-based play a swing) is a toll instead of a hit: a new chime hangs on a free tile beside the boss and in its sight while fewer than `max_chimes` hang, then every live chime, the new one too, lands the ring attack on the living party once (one ward decision per chime). Its other blows land as usual; with no chime to ring and no tile to hang one, the toll's blow lands too. Chimes stay and ring at each toll until broken. A boss killed mid-ring (a reflected chime) rings no further chime; the boss's death voids them all. See old_tally. |
| `judgment` | `feather_percent`, `low_hp_percent`, `low_hp_feather_percent` (at most `feather_percent`), `decay_percent`, `attack` (a party attack with `trigger: judgment`) | The HP each hero's damage takes off the boss is added to that hero's weight: blows, shots, spells with their blasts and fields, flasks, traps and weapon riders alike. It falls by `decay_percent` each round (in turn-based play at the start of the party turn, so the monster turn judges what the party turn dealt). With each of its blows the boss also judges the heaviest living hero whose weight reached the feather (`feather_percent` of max HP, `low_hp_feather_percent` under `low_hp_percent` HP) with `attack`; that hero's weight resets and the blow lands as usual. Poison and burn ticks weigh on the hero whose hit laid the running DoT (a longer refresh hands it over) as they tick, before the boss's next blow. Damage no hero dealt weighs nobody: card bursts, thorns, allies and DoTs an ally or a monster laid (a card's poison weighs the hero whose hit procced it). The portrait badge shows each hero's share of the feather. See sekhat_weigher. |
| `waves` | `groups` (each `monster`, `count`, `total`, `distance_tiles`), optional `lines` | The boss opens the fight behind waves of adds. Group by group it calls `count` monsters, and the next `count` only when none of its adds stands, until `total` were called. Until the last group falls the boss takes no damage and does not act; then it fights by itself. An add the party binds for good counts as fallen. `lines` are `watcher.yaml` lines with `when: fight`: one for each wave and one for the boss taking the field. A wave without room for all its adds is made up by one more, which repeats a line of its group. The wave count is saved. The load refuses an add that is wildlife, a fish, a caravan or an arena champion, waves that lead back to the boss through any of its adds, and waves together with `passive_until_attacked` or `evade_radius_tiles`: the waves start on sight (`passive_until_quest` alone holds them back until its quest). See captain_oruun. |
| `spellbook` | `chance`, `intellect`, `mastery` (`novice`, `expert`, `master`, `grandmaster`), `spells` (each `spell`, optional `overlay`) | With `chance` per action, in place of an attack and in the reach of that attack, the boss casts one random spell of `spells` at the whole party. `spell` is a `spells.yaml` key; its damage, stun, drain and disintegration are what `intellect` and `mastery` make of it, without the school mastery bonus of party spells, so neither the attack nor auto-level moves them. A book takes a spell that deals damage once, stuns around the caster or can disintegrate, Shrapmetal (its fragments are dealt round the party) and Souldrinker. The load refuses the rest and says why: buffs, fields, starfalls, other `mechanic` kinds, a chance to stun (Lightning) and what takes hold of monsters only (Bind Undead, Charm). `overlay` is the cast overlay the party sees when the spell names none or another fits better; one that draws on party cards or a weapon does not fit. In turn-based play one roll covers the whole action, however many shots it holds; real time keeps the same share between spells and shots. See captain_oruun. |

`at_hp` values are absolute HP; scale them with `max_hit_points`. An evasive
phase without its tuning fails startup like an ability without its magnitude.

### Adding a new ability kind
Add a field to `monster.Abilities` and a row to `abilityRows`
(`internal/monster/abilities.go`): the row carries validation, the editor and
Identify line, and the kind name the editor groups by. Then write its combat
consumer with a combat-log line, and add a row to `balanceAbilities`
(`internal/game/balance_coverage_test.go`) so the balance sweep can see it fire;
the sweep marks an ability without a row as UNTRACKED.

## Step 5: Add loot
Loot is controlled by `assets/loots.yaml` using the monster key.
Loot drops into a bag on the ground and must be picked up by the player.
The monster's gold is the table's `gold` entry: `min` to `max` coins, rolled
when it spawns and dropped in the same bag. A table has at most one, and it
takes no `chance`. An item entry may also add `min`/`max`: when it lands, that
many units drop (1-4 potions below; gear drops as separate pieces).

Example:
```yaml
loots:
  ice_troll:
    - {type: gold, min: 25, max: 80}
    - {type: item, key: health_potion, chance: 0.3, min: 1, max: 4}
    - type: "weapon"
      key: "elven_bow"
      chance: 0.05
    - type: "item"
      key: "iron_armor"
      chance: 0.10
```

## Step 6: Place in a map (optional)
On a forest-biome `.map`, place `v` (the example ice troll's letter) in the grid:
```
...v.....
```
Map placement chooses the spawn point; normal movement rules still apply afterward.

## Terrain movement overrides
`walkable_tile_overrides` lists normally blocked tile keys from `assets/tiles.yaml` that this monster may traverse. It grants movement permission; it does not choose spawn locations or preferred terrain. Omit it when no exception is needed. Do not list already walkable tiles or tiles covered by the monster's flight rules. For example, a ground monster that may cross dunes can list `desert_dune`.

Movement permission does not permit attacking from inside a blocking object.
Melee and ranged monsters must first leave walls, trees, rocks, and dunes, even
with `walkable_tile_overrides` or flight. AI attack positions use the same
height clearance as projectiles: open water and chasms are valid positions for
actors able to occupy them. A flying party can also attack and cast above these
floors, but cannot do so from inside blocking scenery. Combat line checks are
reciprocal; vision for detecting a target remains separate.

## Wildlife and tree movement

`disposition: wildlife` selects ambient behavior: flee threats and resume roaming
when safe. Ordinary hostile combat AI is not the wildlife state machine, though
both share movement/collision helpers. Optional `prey` (monster keys) and
`prey_radius` allow hunting other wildlife, as with the fennec. Use the shipped
lemurs and desert rabbit as complete definition examples.

Tree movement adds an `arboreal` block with `tree_tiles`, `height_tiles`,
`jump_range_tiles`, `climb_seconds`, `jump_seconds`, and `rest_seconds`.
`tree_tiles` names traversable tree targets; it is separate from ordinary ground
`walkable_tile_overrides`. Supply four extra directional animation pairs:
`climbing`, `perched`, `jumping`, and `descending`. Check transitions back to
solid ground, blocked routes, missing trees, and save/load while airborne.

This complete example reuses the shipped ring-tailed lemur art. It has no map
letter; register its key in an ecology population to spawn it.

```yaml
monsters:
  canopy_lemur:
    name: "Canopy Lemur"
    type: beast
    disposition: wildlife
    level: 1
    max_hit_points: 18
    armor_class: 0
    experience: 0
    damage_min: 0
    damage_max: 0
    alert_radius: 5
    attack_radius: 1
    speed: 2.1
    sprite: ring_tailed_lemur
    size_class: small
    biomes: [jungle]
    arboreal:
      tree_tiles: [jungle_vine_tree, jungle_palm]
      height_tiles: 1.15
      jump_range_tiles: 3
      climb_seconds: 1.4
      jump_seconds: 0.8
      rest_seconds: 4
```

### Population and respawn

Three mechanisms add monsters after a map loads. Pick one per intended group;
[monster spawns over time](docs/monster-spawns.md) compares them in full.

- `config.yaml day_night.packs`: the group exists only during its phase and is
  swapped at every dusk and dawn.
- `assets/ecology.yaml populations`: the group lives permanently; when its
  phase begins, only the missing count is added (wildlife, or `hostile: true`).
- `respawn_days` on a map: the authored roster returns on arrival after N days.

## Testing checklist
- Run the [shared validation checklist](docs/content-authoring.md#verification).
- `letter` is unique and lowercase.
- Static sprite and required animation sheets exist.
- Monster spawns and behaves correctly.
- Loot drops into a bag when killed.
- The [balance sweep](docs/monster-design.md#checking-a-monster) shows no new holes at its levels.

### Brief leaping fish encounters

Fish use `disposition: fish` and the `fish.species` map in
`assets/ecology.yaml`. They do not use map spawn letters, patrols, wildlife
population caps, or combat AI. Each configured region schedules one nearby
fish after a random real-time cooldown, including in turn-based mode; menus
and loading pause that clock. Eligible sources are tiles with `type: water`
and a cardinal water neighbor in the same region, including walkable streams.

Provide a four-frame `<sprite>_leaping_r.png` sheet (2x2 square cells, rising,
apex, descending, diving); the shared renderer supplies left-facing mirroring
and flight height. Timing, height, radius, and the rare open-bank landing chance
are data in the ecology configuration. A water landing silently removes the
fish. A bank landing uses its ordinary loot table without awarding kill credit;
a player kill uses normal combat and loot resolution. Fish themselves are
transient across saves, while their cooldown and dropped loot persist. Define
the scale item in `assets/items.yaml`, its icon, and the one-scale entry in
`assets/loots.yaml` together. See `internal/game/fish_test.go` for integration coverage.
