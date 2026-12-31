# How to Add a New Tile

Tiles are loaded by `TileManager` at startup. Read
[shared authoring rules](docs/content-authoring.md) first.

## Overview
- Base tiles: `assets/tiles.yaml`
- Special tiles: `assets/special_tiles.yaml` (merged into the same tile database)
- Map placement: single-letter symbols in `.map` files
- `render_type` must be one of: `wall`, `crossed_standee`, `crossed_prop`, `standee`, `floor`, `landmark_standee` (validated at load - an unknown value refuses to boot)
- `transparent` controls raycast pass vs sprite pass; be explicit to avoid visual artifacts.

## Choose the render type first

| Type | Intended use and size |
| --- | --- |
| `floor` | Ground color/texture, no vertical sprite |
| `wall` | Opaque vertical texture slices; source fills its square |
| `crossed_standee` | Natural trees/rocks; size class controls frame width; both planes remain at every distance; interiors use `graphics.standee.crossed_standee_layers` |
| `crossed_prop` | Built blockers such as crates/logs; size class controls visible height; projected-thickness interiors, no tree mechanics |
| `standee` | Camera-facing prop; must be walkable unless wall-mounted |
| `landmark_standee` | Landmark sprite; shared prop size class |

`solid`, `walkable`, `transparent`, and `render_type` are separate controls.
Choose collision, standing permission, ray continuation, and drawing explicitly.
`standee` and `landmark_standee` need `transparent: true` (validated at load).
`wall_mounted` is valid only on `standee`; `no_spin` only on `standee` or
`landmark_standee`. A cross already has fixed planes on the diagonals. Its art
reads unmirrored from either side of a plane: within
`graphics.standee.cross_flip_blend_deg` of edge-on the two readings blend, so
an uneven silhouette does not jump as the party walks past.

`linked_panels: true` (only on `crossed_prop`) draws flat panels a tile long
instead of the cross - screens, fences, railings. Each tile raises half a panel
toward every linked-panel tile beside it or diagonal to it, so a row is one
straight wall and a corner folds. A tile with one such neighbour is a whole
straight panel. A tile with none is a whole panel standing out from the wall
beside it, so it screens what lies along that wall; with walls on both axes or
on neither, the world's layout (the seed that picks sprite variants) turns it
lengthwise or crosswise. Collision is still the whole tile.

## Step 1: Add the tile
Add a new entry under `tiles:` in `assets/tiles.yaml`.

Example:
```yaml
tiles:
  magic_crystal:
    name: "Magic Crystal"
    type: prop
    solid: false
    transparent: true
    walkable: true
    size_class: tall_prop  # visible alpha height; values live in config.yaml
    sprite: "moss_rock"    # must exist in assets/sprites/environment/
    render_type: "standee"
    floor_color: [150, 100, 255]
    short_label: "magic_crystal"
```

Sprite files live in `assets/sprites/environment/` (no `.png` suffix in YAML).
A missing sprite does NOT error - it renders as a placeholder image, so verify
the file exists.

Advanced optional fields: `impassable_aura` (rising-bubble hint on blockers),
`fly_over` (explicit airspace for flying monsters on a transparent, non-solid,
non-walkable `floor`), `light` (`enabled`, `radius_tiles`, `intensity` - the
tile lights the scene), `floor_near_color`, `alpha_from_brightness`.

## Step 2: Place it in a map
Use a general-tile placeholder and its label for this letterless prop:
```text
....$....>[tile:magic_crystal]
```
A tile with an authored `letter` instead uses that character directly.

Ordinary tiles also require a `type` from the editor taxonomy (`floor`, `water`,
`marker`, `wall`, `wall_decor`, `nature`, `rock`, `structure`, `prop`). This is
separate from `render_type`. Special tiles use their own behavior type.

## Letter rules
- Letters must be unique per biome. TileManager errors on conflicts.
- If `biomes` is omitted, the letter must be unique globally.
- Lowercase letters are reserved for monsters. Terrain uses uppercase letters,
  digits, or punctuation.
- Letterless general decor uses `short_label` in YAML and `$` with
  `>[tile:short_label]` in the map. See [map syntax](docs/adding-maps.md#map-syntax).

## Special tiles (data-driven placement)
Special tiles in `assets/special_tiles.yaml` can be placed by key using:
```
....@.....>[stile:spike_trap]
```
This replaces the `@` with the special tile matching `spike_trap`.

A tile that appears with a finished quest is not in the `.map` file: the quest
lays it with [`on_complete_tiles`](docs/adding-quests.md). The map editor shows
both kinds on the Maps and Overlay pages and moves them. For a teleport beam,
**Appears** on the Overlay page turns one kind into the other.

### Teleporters
Teleporter behavior is driven by `special_tiles.yaml` properties. Example:
```yaml
special_tiles:
  vteleporter:
    name: "Violet Teleporter"
    type: "teleporter"
    solid: false
    transparent: true
    walkable: true
    render_type: "floor"
    floor_color: [138, 43, 226]
    inherit_floor: true
    properties:
      cooldown_seconds: 5
      teleporter_group: "violet"
      cross_map: true
      auto_activate: true
      random_destination: true
      exclude_self: true
```

`portal_buff: <spell id>` on a teleporter keeps that timed party buff (the
Water Breathing of `depths_beam`) on a party that arrives by this end. It has no
running time and ends when the party leaves the map, whichever way it leaves; the
party's own cast of the same spell waits and keeps its time. An end without
the field gives nothing. A buff whose spell is `outdoor_only` (Fly) is refused at
load on a map without a day/night sky. `water_breathing` belongs to the map
`water`: a portal there gives it or nothing, and one on any other map cannot
give it. A portal that opens with a quest is laid
by the quest's [`on_complete_tiles`](docs/adding-quests.md).

`auto_activate: false` makes an end that only receives. `random_destination:
false` needs exactly one other end.

Loading refuses a teleporter without another end of its group, one on a cell of
a building (its whole `grid_span_tiles`), a quest tile over a standing
teleporter, a switch that lays one or changes the cell of one, and one as the
ground under an object or a monster.

### Non-teleporter special tiles
Special tiles like `spike_trap` or `magic_circle` are now placeable by key, but their gameplay effects are still not implemented.

## Holes in the ground (abysses)

A `floor` tile can open into a pit, a shaft or a gorge drawn in depth, with
walls and a bottom, instead of showing a texture. The looks are rows of
[assets/abysses.yaml](assets/abysses.yaml); its comments explain every field.

```yaml
tiles:
  old_shaft:
    name: "Old Shaft"
    type: "floor"
    solid: false
    transparent: true
    walkable: false
    fly_over: true            # required: open air over the hole
    render_type: "floor"
    sprite: ""
    floor_color: [20, 25, 30] # required: its color on the minimap
    abyss: clockwork_shaft    # or one per biome: {solstice_fire: forge_shaft, ...}
    letter: "O"                # free in that biome
    biomes: ["solstice_vestibule"]
```

- Tiles of one look that touch, by a side or a corner, are one hole.
- `spans_abyss: true` on a walkable `floor` makes it a bridge: a straight row of
  such tiles with the same look at both ends lets the hole pass underneath.
- `terrain_edge: columns` on the hole tile stands broken stone columns along its
  rim. `graphics.abyss_rim_tiles` in `config.yaml` sets how far away they show.
- A hole takes no `floor_texture_group` and gives no ground to objects beside it.
- The look changes the picture only. Walking, flying, shooting and picking up
  follow the tile's own flags, as on any other tile.
- To add a look, copy a row of `abysses.yaml` under a new key. A new `material`
  needs shader code (`internal/shaders/abyss.kage`).

The map editor draws the holes on the map, in the palette and in the Shift
preview; its FX page shows each look in motion under `[abyss]`.

## Floor textures, color, and the biome default

Floor textures are biome-driven. Named groups live in `biomes:` in
`assets/map_configs.yaml`; a tile selects one with `floor_texture_group`.

- An explicit group selects that biome's textures.
- With no explicit group, `inherit_floor` resolves surrounding ground first,
  falling back to the biome's `default` group. Spawn markers and teleporters use
  inherited ground with their decoration drawn over it.
- Without inheritance, an explicit nonzero `floor_color` and no group keep the
  tile untextured. Otherwise it uses `default`.
- Near water, resolved `default` ground can receive the biome's natural `beach`
  layer. This blends over the ground; it does not replace the tile.

Choose a `floor_transitions` profile for each group. See
[Floor texture transitions](docs/floor-transitions.md) for `hard`, `natural`,
`water`, inheritance, and YAML
examples. A `type: water` tile joins the map's water bodies: every map that
places it lists its bodies under `water_bodies` in `map_configs.yaml` (see
[Surf](docs/floor-transitions.md#surf)).

`floor_color` supplies the base tint under a resolved texture (80% texture,
20% base before other rendering effects), or the full base when no texture
resolves. Distance shading and lighting apply afterward. `floor_near_color`
tints adjacent empty floor and explicit inheriting marker tiles; generic
inheriting objects take the surrounding floor without that neighbor tint.

## Supported fields
Core fields are fully supported:
- `solid`, `transparent`, `walkable`. Sight and shots stop at a tile that is
  `solid` or not `transparent`; they cross an open pit or water, a floor that is
  neither. A `solid`, `transparent` floor is ground under something that hides
  what is behind it (`ship_machine_deck`)
- `fly_over` for transparent, non-solid, non-walkable floor terrain such as
  water or a chasm; never use it on walls, doors, or opaque terrain
- `wall_height_multiplier` for `wall`. With `wall_upper_mirror_y: true` a wall of
  `2.0` repeats its one-tile picture upside down in the upper half, which suits
  stone. A wall with gauges, letters or anything else that must not stand on its
  head leaves the mirror out and takes one picture twice as high as wide
- `wall_upper_sprite: <picture>` stands a second square picture on the second tile
  of a wall, over `sprite`. Both must have one size. It sets the height itself, so
  it goes without `wall_height_multiplier` and `wall_upper_mirror_y`. The map
  editor sets the height and the second picture: Maps, click the wall in the
  palette, **Edit wall...**
- `size_class` for `standee` and `landmark_standee`; valid prop classes live
  under `graphics.size_classes` in `config.yaml`
- `crossed_standee` normally uses `size_class: tree` (2-tile frame width), but may
  select another known class for a smaller/larger tree; height always follows
  the source texture aspect
- Settings > Display > Fit to tile (both choices off by default) scales an
  object whose visible art reaches past its own tile down as a whole, width
  and height alike. "Trees" covers `crossed_standee`, `crossed_prop` and
  `standee` tiles (a cross may reach the tile corners, a flat token must clear
  the circle inside the tile); "Monuments" covers `landmark_standee` tiles and
  the placed `landmark` and `scenery` objects of npcs.yaml. The widest variant
  decides for the tile type. Art that fills its frame at `tree` then comes out
  1.41 tiles wide; keep transparent margins out of the art, not in the class
- optional `night_motes` on a `crossed_standee` tree enables moving night motes and
  authors `glow_color` plus `core_color`; absent means the tile emits none
- `procedural_effect: firefly_swarm` selects the fixed authored swarm renderer;
  unknown procedural effects fail tile loading
- `sprite`, `render_type`
- `floor_color`, `floor_near_color`, `wall_color`
- `floor_texture_group` (selects a biome floor-texture group; see above)
- `abyss`, `spans_abyss` (a hole in place of a floor texture, a bridge over it;
  see above)
- `terrain_edge` adds 3D scenery to a non-walkable `crossed_standee` or
  `columns` to a tile with an `abyss`. See the list of materials and plantings
  in [Outdoor weather and scenery](docs/content-authoring.md#outdoor-weather-and-scenery).
  The map editor shows and sets an obstacle's edge: Maps, click it in the palette,
  **Edit edge...**
- `letter`, `biomes`
- `type` (used for teleporter detection)

### Night-mote runtime budget

Per-tree `night_motes` only opts a tree in and selects its colours. Shared
timing and performance limits live under `graphics.night_motes` in
`config.yaml`:

- `emission_radius_tiles`: only trees within this camera radius are scheduled
- `emission_interval_seconds`: each scheduled tree rolls once per interval
- `emission_chance`: probability that an interval roll emits one mote
- `max_per_tree`: maximum simultaneously living motes from one tree
- `lifetime_seconds`: lifetime of each emitted mote
- `max_active`: global safety cap for moving motes on the current map

The first roll is randomly staggered within one interval so trees entering the
radius together do not emit in synchronized bursts. Later rolls keep the exact
configured interval.

## Testing checklist
- Run the [shared validation checklist](docs/content-authoring.md#verification).
- Letter is unique for its biome.
- Sprite exists if specified.
- Tile renders and collides as expected.
- Special tile placement with `>[stile:key]` works.

## Known limitations
- Non-teleporter special tile behaviors require code changes.
