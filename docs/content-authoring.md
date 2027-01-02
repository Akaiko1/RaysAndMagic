# Content authoring

Use the [README content index](../README.md#add-content) to choose a guide.
The guides explain supported extension points; the production structs, loaders,
and shipped YAML define the complete field set. An unknown YAML field is often
ignored by runtime loaders, so successful parsing alone does not prove it works.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| AI | Artificial intelligence: the rules a monster decides by. |
| AoE | Area of effect: a spell or attack that hits every target in an area. |
| ASCII | American Standard Code for Information Interchange: the plain character set all game text uses. |
| HP | Hit points. |
| HUD | Heads-up display, the in-game overlay. |
| NPC | Non-player character. |
| PNG | Portable Network Graphics, the art file format. |
| TPS | Ticks per second, the simulation rate (`tps` in config.yaml). |
| UI | User interface. |
| YAML | YAML Ain't Markup Language, the format of the content files. |

## One definition, all consumers

Choose a stable YAML key and a unique display name. Use keys for references
unless the destination explicitly requires a display name (merchant inventory
does). Keep saved identities stable when changing names, quest spawns, or maps.

Merge example entries into the existing top-level block; do not paste a second
`weapons:`, `npcs:`, or other duplicate root into a file. All `yaml` fences in the
guides are complete example documents, not replacement catalogs. Their small
catalogs still need integration with the shipped content, art, and placement.

Prefer an existing attribute over an object-name branch. A new mechanic needs
one shared rule used by gameplay, save restoration, the game tooltip, and the
editor card. Audit all attack forms or state transitions that consume that rule.
Do not invent unsupported fields or describe effects only in tooltip prose.

Distances ending in `_tiles` and monster radii use tiles (normally 64 world
pixels). Author durations in seconds where the schema asks for seconds; turn
durations are separate. Do not assume 60 frames is one second: use configured TPS.
Timed spells author exact Novice/Expert/Master/Grandmaster seconds in top-level
`duration_by_mastery`; there is no implicit duration multiplier. Omit it for
instant/charge-only effects. Do not reintroduce `duration` or a nested mechanic
ladder. See [spell duration authoring](../how_to_add_a_new_spell.md#duration-authoring)
for independent control and frozen-water clocks.
Use `graphics.size_classes` for world sprite sizes, not retired raw size fields.
Collision sizes are classes too: a monster body comes from its `size_class`
(`world.monster_bodies`, capped at 48 px so it fits 1-wide corridors) and a
projectile names `physics.hitbox: standard | wide` (`world.projectile_hitboxes`).
Raw `box_w`/`box_h` and `collision_size_tiles` are rejected at load.

## Assets and animation

Check sprites at encounter size. The silhouette should stay readable, the
subject should face its direction of travel, and the complete pose should fit
inside each frame.

| Asset | Location / contract |
| --- | --- |
| Monster | `assets/sprites/mobs/`, YAML `sprite` names the [animation family](../how_to_add_a_new_monster.md#step-2-add-a-sprite) |
| Map and guild miniature | [Atlas miniatures](atlas-miniatures.md) for monsters, locations, buildings and terrain |
| NPC | `assets/sprites/characters/npcs/`; inspect a matching shipped NPC layout |
| Terrain/prop | `assets/sprites/environment/` subdirectories; match the tile render type |
| Weapon tooltip icon | `assets/sprites/interface/weapons/icon_weapon_<key>.png` |
| Spell tooltip icon | `assets/sprites/interface/spells/icon_spell_<id>.png` |
| Item tooltip icon | `assets/sprites/interface/items/icon_item_<key>.png`; shared resolver: `itemTooltipIconName` |

Pixel sizes for every kind of art are listed in
[assets/IMAGE_SIZES.md](../assets/IMAGE_SIZES.md).

New detailed weapon/spell icons are 128x128; preserve existing 64x64 legacy
icons. Generate item, weapon, spell, and trap artwork without a baked-in frame,
on a uniform opaque black background, with the complete silhouette centered and
at least 6 pixels (at 128x128) clear of every edge. The frame of a relic is
wider and has a stone in the middle of each side: keep 11 pixels clear there, and
14 beside the stones. Cut a sheet of icons by the outline of each object: an even
grid keeps the drift of the sheet, and an object that touches the frame looks
cropped. The engine supplies the frame and its rarity or school tint. Register
only unframed sources in
[icon_frames.yaml](../assets/icon_frames.yaml).
Use the `spell` style for spells, `trap` for traps and `technique` for
techniques and the Monster Lore pages. Each entry in `spell_corners.schools`,
`trap_corners.traps` or `technique_corners.books` maps a school, a trap key or
the class key of a technique book to `[x, y, side]` in source pixels. Give each
key its own square containing a complete silver upper-left ornament on
transparency. The engine reflects the ornament into the other corners and
colours it by the spell school, the trap element or the `metal` of the book in
[techniques.yaml](../assets/techniques.yaml). A new technique book needs both
its ornament and its metal. For items, assign `basic`, `asian`, or `boss` by origin.
In `item_corners.styles`, `region` is the source square and `size` is the
ornament's side on a 128px tile. Unique rarity automatically selects the
`unique` ornament and metal colour instead of the origin style. Keep source
regions at least four times the displayed corner size for enlarged previews.
An optional `slot_size` on an item style, `spell_corners`, `trap_corners` or
`technique_corners` sets the ornament size in compact slots, in pixels at the authored scale.
When that ornament would touch the artwork, the icon keeps the preview
ornament. The artwork always fills the same square.
Keep legacy icons with baked-in rims out of the frame catalog.
Optimize PNG losslessly and verify decoded pixels are unchanged.

Monster walking and attacking sheets each contain four square frames. Preserve
an existing layout: 512x128 means four 128x128 cells; 256x256 means four 128x128
cells in row-major 2x2 order. `_l` and `_r` mean screen-left and screen-right.
Do not infer direction from a map letter. Keep scale and baseline shared across
walking, attacking, and any additional motion sheets. NPC idle detection is a
separate path; use the layout required by the [NPC guide](../how_to_add_a_new_npc.md).

Ship the game-size PNGs in the sprite directories. Keep original artwork
and working previews separately. Solid body interiors should have alpha 255:
at 250-254 the scenery can show through. Keep partial alpha on antialiased
edges and intentionally translucent effects.

### Flickering sprite outlines

Review the silhouette shape and its painted edge separately. An alpha overlay
can match perfectly while a dark or pale stroke flashes just inside it. Flip
adjacent colour frames at encounter size on the game background, then on light
and dark solid backdrops. Include the walk seam and attack entry and recovery.
Follow a lit edge, a shaded edge and an opening such as a chain link. At native
size, look from the outer antialiased pixels into the same material. A narrow
stripe that changes weight or vanishes identifies the offending cel. Keep real
bevels, overlap shadows and deliberately animated glow.

If the stripe is visible in the original drawing, correct the edge in that
frame and check it against both neighbours in the packed sheet. If it first
appears after export, compare the original, resized, packed and displayed
frame on the same backdrop to locate the faulty alpha or colour-key step.

### Sprite colour key

Every indexed sprite passes a load-time chroma key, `graphics.color_key` in
[config.yaml](../config.yaml). Sky panoramas and floors are not indexed and are
never keyed. Each animation family gets exactly one mode:

| Mode | Set by | What changes |
| --- | --- | --- |
| Default | on no list | Key pixels joined to the image border or to a transparent pixel (8-connected) become transparent. Every other pixel, key-close art inside the body included, stays exactly as drawn. |
| Rim despill | `edge_only_despill` | Default, then the magenta cast is subtracted from pixels within `edge_despill_radius` pixels of that background or of the image border. The body stays as drawn. |
| Full despill | `full_despill` | Every key pixel anywhere becomes transparent, and the magenta cast is subtracted from every pixel. |

| Option | Meaning |
| --- | --- |
| `enabled` | `false` loads every sprite exactly as its image file. |
| `color` | Key colour as red, green, blue; `[0, 0, 0]` or absent means magenta. |
| `tolerance` | Per-channel distance from the key within which a pixel counts as a key pixel. |
| `despill` | Turns the cast subtraction of both lists on or off. With `false` no colour changes anywhere, and rim despill families behave as default; full despill families still lose every key pixel. |
| `edge_despill_radius` | Width in pixels of the rim band that `edge_only_despill` cleans; 0 or less means 3. |
| `edge_only_despill` | Sprite basenames for rim despill. |
| `full_despill` | Sprite basenames for full despill. |

A list entry names a sprite by basename. Naming a base sprite or any of its
`<name>_<motion>_<l|r>` sheets covers the whole animation family; a sprite that
merely shares a prefix (`alien_enforcer_captain`) is a separate family. The boot
aborts on a name with no sprite, on a family that sits on both lists, and on a
frameless alias `hud_<icon>` of a framed content icon: the alias loads and keys as
that icon, so list the icon itself.

How to choose:

1. Generate new cutouts with native PNG alpha. Clean art needs no list entry.
   Purple and magenta can be part of the subject or its effects, but the
   default mode still erases a key pixel (each channel within `tolerance` of
   `color`) that touches transparency, with every key pixel joined to it, and
   no setting exempts one family. Keep intentional magenta out of that range
   where it meets transparency, and compare the source with the loaded sprite
   there.
2. For legacy keyed art, choose the weakest mode that removes actual key spill:
   default, then rim, then full.
3. Decide by looking. Compare the raw sprite with the loaded one in each
   candidate mode at 2-4x nearest-neighbour on a neutral backdrop, then check
   it in game.
4. Use rim despill for a pink or purple halo along the silhouette, the usual
   leftover of background removal.
5. Rim despill does not touch residue inside the body: a magenta speck in a
   gap, a gear hole or a fur crease farther than `edge_despill_radius` pixels
   from the background stays magenta, and such specks are often not close enough
   to the key to be erased. Look for them inside the body, not only on the
   rim. A sprite with such residue (jellyfish, the possessed tome's gears)
   needs full despill or a cleaned source.
6. Full despill subtracts every magenta cast: real purple turns grey or blue,
   pink turns salmon, crimson darkens. Keep purple, pink and red art off that
   list; clean its source instead.
7. A painted canvas (no transparent pixel) must not have key-colour pixels on
   its outer border: the default mode would erase them together with every key
   pixel joined to them. The sprite catalog test fails on such a canvas.
8. Put every variant of a character (base sprite, promotions) on the same list.
9. The lists are configuration only: rebuild with `./build_bin.sh`.

The shipped lists come from a review of every sprite (2026-11-06). Purple,
pink and red art stays in the default mode even where its rim changes under
despill: the rim belongs to the art. Rim despill is used where a magenta rim
shows on other art, and full despill where magenta residue sits inside it:
specks in gaps and holes, creases in dark fur, background trapped between
tentacles. Small residue left on purple, pink and red art (a thin rim line, a
single speck) needs a cleaned source, since either despill mode would also
change the art. Redrawn art is re-checked against its class: a family leaves
its list when its new art is purple, when the list no longer changes a pixel,
or when despill greys its own rim while the default mode leaves no residue.

## Damage and hit scope

The shared party damage path is in
[combat_damage.go](../internal/game/combat_damage.go); its integration coverage is
[party_damage_contract_test.go](../internal/game/party_damage_contract_test.go).
Extend this rule when adding mechanics instead of duplicating damage arithmetic
in each projectile, weapon, or effect handler.

| Rule | Authoring consequence |
| --- | --- |
| Primary and splash share source damage | Never compute splash from the primary victim's remaining HP or already mitigated hit |
| Each victim resolves its defenses and target bonuses | Armor, resistance, soak, and `bonus_vs` must use that victim |
| One base critical roll covers a weapon impact and its splash | Do not independently reroll base critical chance for splash |
| Designate Target adds weapon critical chance only for marked victims | Snapshot marks before that impact's primary-hit effects; a newly applied mark does not improve the same impact |
| Weapon critical scaling precedes flat outgoing buffs and physical conversion | Preserve the normal and critical source packets; multiplying the final result changes flat bonuses |
| True damage remains a separate component | It bypasses armor/dodge, still uses school resistance, and is not multiplied by ordinary critical scaling |
| A weapon's `true_damage_pct` cuts a share of the hit itself | Taken after critical scaling and flat buffs, like physical conversion; the share then follows the true-damage rules, splash included |
| Primary-only riders stay primary-only | Splash damage does not spread weapon stun, disintegration, or on-hit status effects |
| Area spell forms have their own explicit scope | A nova, mortar AoE stun, or zone tick is not a primary-only projectile rider |
| Continuations retain source damage | Pierce/ricochet must not reuse a previous victim's mitigated damage; later impacts see the marks current at that impact |
| A toll (`toll_echo_pct`) repeats the landed source packet | Its share resolves against the target's defenses when it rings, a round later; it carries no riders and no drain |

Persistent zones retain their own tick and armor policy while using shared
per-victim damage resolution. Card target bonuses apply through the common
resolver. A data field's availability does not imply every attack form runs
every rider: verify the relevant dispatch path and tooltip together.

## Dialogue

Write concise adventure dialogue with a distinct speaker, concrete motives and
places, and occasional dry humor. Explain the objective once; let reminders and
completion lines react to the state of the story. Keep exact objectives intact
and prices/eligibility in shared service UI. English prose uses ASCII punctuation.
Read the [dialogue style guide](dialogue-style.md) for the full writing workflow.

## Verification

1. Check keys, references, units, complete required field pairs, and sprite paths.
2. Run the executable documentation examples:

   ```sh
   go test ./internal/game -run '^TestContentGuideExamples$' -count=1
   ```

   The test reads the actual fenced YAML, decodes it against production structs
   with unknown fields rejected, merges weapon/item additions with the shipped catalogs for set references,
   then calls production loaders and applicable boot validators. It does not validate art or every cross-file gameplay rule.
3. Run relevant content tests (including required fields, visual sizes, quest
   references, and ecology when affected), then `go test ./...` and `go vet ./...`
   for code changes. Format changed Go files with `gofmt`.
4. Check the editor and game: acquisition or spawn, tooltip, animation, both
   combat modes when relevant, and save/load. For connected maps, test both
   stitched and split-world modes. Use a disposable save copy outside the repo.
5. After Go or game-code changes, finish with `./build_bin.sh`. A plain
   `go build` does not replace this verification.

Document what was actually run. A loader test cannot establish that a sprite
looks correct, a new item is obtainable, or a quest can be completed in a save.

## Combat input and tooltips

Mouse smart attack shares Space's healing, spell, and weapon priorities and
cooldowns. Pointer targeting uses the last displayed view in both combat modes;
an unmatched click expires in the same input update. Movement or turning must
not retarget an old click. Friendly party-controlled creatures and transparent
sprite margins are excluded, and background doors or NPCs must not intercept
a foreground monster's click.

Explicit aim keeps its direction through melee resolution and projectile flight,
with the normal weapon arcs, splash, and physical interception. A held attack
keeps its target when the pointer leaves it and pauses while the target is out
of sight or the pointer is over the HUD; sweeping onto another enemy retargets.
It ends on release, opening a menu, or a world or combat-mode change. Reach for
a click and for the hover rim is measured from the party, not from the drawn
view. Keep these rules consistent when extending
[combat input](../internal/game/input.go).

Equipped item tooltips mark completed set bonuses in green with `[ACTIVE]`.
Loose items show requirements without claiming an active bonus. Skill effects
and detailed calculations belong in the shared tooltip producers, not in a
separate README balance table.

## Engine and presentation settings: config.yaml

[config.yaml](../config.yaml) sets every key the `Config` struct declares; a
key is optional only when its field is tagged `omitempty`. A missing key, or
one left without a value, stops the boot with the file and its path, so no
value in code stands in for a loaded setting (`strictyaml.DecodeComplete`,
`TestConfigKeysAreRequired`). A new setting goes into config.yaml in the same
change as its field.

### Outdoor weather and scenery

The outdoor sky variants also control weather visibility. A biome in
[map_configs.yaml](../assets/map_configs.yaml) lists the events it can have
in `weather` (`rain`, `fog`); a biome without the list stays clear. Each
listed biome rolls each day and each night on its own, once per playthrough,
with `day_night.weather.chance_percent` and equal odds for each listed kind.
Weather follows the current map's biome and switches with the sky, at once. The event
starts at a random time that leaves room for `duration_seconds` within that
phase. The first day starts at noon. A phase shorter than the duration stays
clear. Both fades of `fade_seconds` fit inside the duration. Indoor visits
hide weather while the world clock keeps running. A time skip can pass over
an entire event.

In [tiles.yaml](../assets/tiles.yaml), set `terrain_edge` on a non-walkable
`crossed_standee` to `grass`, `scree`, `sand`, `vines` or one of the garden
plantings below. Each placement gets a stable variation of the same 3D edge.
The map editor sets it too: Maps, click the obstacle, **Edit edge...**.

| Garden edge | What grows at the foot | Sakura Garden standees |
| --- | --- | --- |
| `bamboo` | Young shoots with folded leaves | Bamboo Thicket |
| `blossoms` | Flowering branches and loose petals | Great Sakura, Sakura Cluster, Weeping Sakura |
| `azaleas` | Red and pink azaleas | Red Maple |
| `irises` | Purple irises | Shimenawa Rock, Mossy Outcrop |

Only outdoor maps show these edges, on sides bordering authored walkable
ground. Traversal buffs leave them in place. Omit the field for a bare edge.
Trees with `grass`, `bamboo`, `blossoms` or `azaleas` can anchor draped webs
and resting parasols. A tile that opens into an
`abyss` takes `columns`: broken stone columns, tufts and rubble along its rim
(see [Holes in the ground](../how_to_add_a_new_tile.md#holes-in-the-ground-abysses)).

An indoor map in [map_configs.yaml](../assets/map_configs.yaml) can add a
`ceiling` to its `sky_texture`. Set `style` to `rose_window`, `timber`,
`gearworks`, `broken_dome`, `deckhead` or an elemental style. Place the central motif with `center: [x, y]`
in local tile units. The window and dome accept an optional `light: [x, y]`
for a shaft of light. The dome generates its moon and clouds through the
openings. The indoor panorama remains the region illustration.

With `graphics.dungeon_ceilings: true` in [config.yaml](../config.yaml),
maps with a ceiling automatically extend solid, opaque, textured one-tile
walls with a mirrored upper course. A wall that is two tiles high of its own
(`wall_height_multiplier: 2.0`, or `wall_upper_sprite` with a second picture)
keeps its pictures as they are authored. A lintel half a tile deep spans each
doorway, centered over the door even after it opens. Set the option to
`false` and restart to use the original panoramas and wall heights.

The elemental styles are `lava_vault`, `tidal_glass`, `geode` and
`wind_wells`. The center anchors the rock pattern or the central bay
of a repeating vault. For `lava_vault`, add groups under `ceiling` like this.

```yaml
ceiling:
  style: lava_vault
  center: [27.5, 5.5]
  stalactites:
    - [7, 14, 3]
    - [8, 11, 2]
```

Each group gives a unique zero-based tile X, tile Y and a count from 1 to 3.
Placing a group on a mirrored wall opens only the upper course, exposing
the next wall behind it. The lower course still blocks movement and vision.
With ceilings off, the groups disappear and authored walls keep both courses.

## Rule numbers: balance.yaml

Numbers that belong to a rule and not to one item, spell or monster live in
[assets/balance.yaml](../assets/balance.yaml): monster AI timers, speeds,
pursuit and flee rules, ally and guard distances,
pathfinding margins, boss thresholds, regeneration and cooldown tempo, the
buff resistance cap, the critical multiplier, the armor curve and the types
immune to disintegrate. Each key has a comment in the
file. Every key is required: a missing, zero or out-of-range value stops the
boot with the file and the key named (`internal/config/balance.go`). The file
is also built into the binary, so tests and tools run without the asset
directory; `TestShippedBalanceLoads` checks that the two copies match.
Values of one monster stay in its entry in `assets/monsters.yaml`.

## Skill numbers: skills.yaml

Every number a skill adds lives in [assets/skills.yaml](../assets/skills.yaml),
one section per skill key from the class kits in `config.yaml`, for every class
and race alike: per-tier bonuses, Grandmaster extras and the four-step mastery
ladders (Novice, Expert, Master, Grandmaster). `weapon_mastery`,
`armor_mastery` and `magic_mastery` hold the rules every weapon, armor and
magic school skill shares. Combat, the skill reference and the editor read the
same keys through `config.Skills()`. Every key is required; a missing value, a
ladder that is not four rising values, or an unknown key stops the boot with
the file and the key named (`internal/config/skills.go`). The file is also
built into the binary; `TestShippedSkillsLoad` checks that the two copies
match. `alchemy.yield` also fixes the recipe families `alchemy_recipes.yaml`
may use.

Automatic drinking is a party-wide mechanic configured by
`characters.auto_drink` in `config.yaml` (`threshold_pct`, `interval_seconds`).
Field Medicine improves both manual and automatic potion recovery through the
same `field_medicine` ladder as the skill description; it does not enable automatic use
or restrict it to Snipers.
