# Floor texture transitions

Floor transition profiles control how neighboring ground textures blend. They
never change tile collision, walkability, flight rules, height, or water gameplay.
A hole drawn in depth is no floor texture and has no profile: its tile names an
`abyss` (see [Holes in the ground](../how_to_add_a_new_tile.md#holes-in-the-ground-abysses)).
Keep the gameplay flags in `assets/tiles.yaml` consistent with the artwork.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| GPU | Graphics processing unit (graphics processor): runs the floor shader. |
| NPC | Non-player character: a person or prop placed on a map. |
| UV | Texture coordinates: where on its texture a floor pixel is read. |
| YAML | YAML Ain't Markup Language: the text format of the content files. |

## Configure a texture group

Tiles select a `floor_texture_group` from their biome. Assign its transition
profile in `biomes.<biome>.floor_transitions` in
[assets/map_configs.yaml](../assets/map_configs.yaml). The key is a texture-group
name, not a tile key or sprite filename. Every texture variant in that group
uses the same profile.

For example, the forest uses these groups and profiles (excerpt):

```yaml
biomes:
  forest:
    floor_texture_groups:
      default: [forest_grass_0, forest_grass_1, forest_grass_2, forest_grass_3]
      beach: [beach_sand_0, beach_sand_1]
      quest_bridge: [quest_bridge_0]
    floor_transitions:
      default: natural
      beach: natural
      quest_bridge: hard
```

`shared_floor_texture_groups` and `shared_floor_transitions` supply defaults
for every biome. A biome can override either by group name. The two mappings
are independent: overriding the texture list does not remove an inherited
profile. Use an explicit `hard` override to disable inherited blending.

A group with no profile after inheritance uses `hard`. Map-config loading
rejects unknown profile names and profile entries without a nonempty texture
group. Existing shipped groups declare their intended profiles explicitly.

## Profiles

| Value | Intended use | Behavior |
| --- | --- | --- |
| `hard` | Bridges, paving, boards, and painted transition art | Never blends with neighboring tiles, even variants within its own group. |
| `natural` | Grass, sand, soil, and ordinary rock ground | Blends with natural ground and water. Receives a narrow wet-darkening band near water. |
| `water` | Water surfaces and streams | Meets natural ground along a thin waterline that turns tile corners on a small arc; fades into another water group (shallow into deep) in one smooth gradient. Contributes to the distance field that drives shoreline effects. Whether waves break on the bank is set per body of water, not by the profile (see Surf). |

Pair compatibility is symmetric: both tiles must permit the transition.

| Pair | `hard` | `natural` | `water` |
| --- | --- | --- | --- |
| `hard` | No | No | No |
| `natural` | No | Yes | Yes |
| `water` | No | Yes | Yes |

Compatibility also applies to variants of the same group. Sand variants blend
under `natural`; board variants remain separate under `hard`. Nothing blends
into a hole: the ground breaks off at its lip. Profiles do not rotate, mirror, or rewrite the source artwork.

## Directional artwork

Texture UVs remain world-aligned in both separate
maps and the stitched open world. Rotating a region's tile grid in
`assets/open_world.yaml` does not rotate its floor textures.

Art painted with a side of its own, such as a bank or a rim, stays `hard`:
`natural` would blend that side into the ground around it. The renderer clamps
each neighbor sample to its texture's own border, so one side of such art cannot
wrap onto the other.

## Automatic ground and shorelines

Transitions use resolved ground: map-loader ground replacements under monster
markers and NPCs are applied first. Tiles with `inherit_floor` then select the
surrounding ground unless they explicitly name a texture group. Moving a monster
does not repaint the ground or move a shoreline.

A biome's `beach` group is an automatic shoreline layer only when its profile
is `natural`. It overlays resolved `default` ground near tiles with the `water`
profile; it does not replace the underlying tile or change its collision.
The shipped automatic-shore biomes also give `default` the `natural` profile.
Other ground groups do not receive this automatic sand layer.

The beach fades with distance from water, and its texture variants blend too.
A painted directional bank, such as Sakura Garden's beach artwork, stays `hard`
and is used only where authored. It is not repeated around every water tile.
The literal group name `water` alone does not drive shoreline detection: the
resolved `water` profile does, including named stream groups.

Variant selection is deterministic from tile coordinates and tile type. It
breaks the former checkerboard pattern without rerolling on every frame or load.
Changing group contents or coordinates can change which variant is selected.
Derived material and shoreline maps rebuild on map load, save restoration, and
quest terrain changes; they are not stored in saves.

## What can be tuned

YAML currently selects profiles and texture lists. Transition width, noise
frequency/amplitude, wet darkening, and shoreline distance are renderer settings
in code, not supported YAML attributes. Do not add guessed `blend_width` or
similar keys and expect them to work.

Band widths, noise strengths and the look of the surf are named constants at
the top of [floor_material.kageinc](../internal/shaders/floor_material.kageinc)
(`floorBand*`, `floorSurf*`, in tiles), the material both floor programs share. How fast crests travel is `floorSurfPeriodSeconds` in
[render_floor_transitions.go](../internal/game/render_floor_transitions.go):

| Pair | Band |
| --- | --- |
| Natural against natural | Wide cross-fade, slight noise. |
| Water against natural | A thin waterline, about one texel, no noise. It follows the tile edge and turns a corner, convex or concave, on a circular arc of radius `floorBankRound` tiles; water tiles on past its own tiles, so none of its edge pixels is stretched, and land tiles on toward water but keeps its own border toward land, so the waterline reads alike from both sides. Where three land cells meet one water cell, the land cell opposite the water keeps its border on both axes, and its corner pixels stretch into the tip of the arc. A hard tile among the four cells keeps the corner square. |
| Two water groups (shallow and deep, a stream and a lake) | One smooth gradient from tile centre to tile centre, no noise, so a deep patch has a soft rim and a stream runs into a lake. Both textures tile on across it; no edge pixel is stretched. |
| Variants of one water group; ice against open water | Narrow cross-fade; a variant keeps its own art inside its tile and ice keeps a crisp edge. |
| Ground beside a hole | Narrow cross-fade up to the broken lip. |

### Bodies of water

Every body of water on a map is classified in `assets/map_configs.yaml` under
the map's `water_bodies`: one entry per 8-connected body of `type: water`
tiles (water, deep water, streams, fords, koi), named by any of its cells in
map-local coordinates, with a `kind` of `river`, `lake`, `sea`, `pool` or
`stream`. Waves break on the bank of a lake or sea only, over every water cell
of the body within `floorSurfReach` tiles of land, deep cells included. A body
may mix tiles; its kind covers all of them. The boot fails on an unlisted
body, an entry off water, two entries on one body or an unknown kind, and the
message lists each unlisted body by its first cell.

On the base floor, crests `floorSurfSpacing` apart move one spacing every
`floorSurfPeriodSeconds` on the world clock, each a crisp line with flecks of
foam behind it, broken into runs, cut on the texture's pixel grid. Far off a
pixel is deeper than a crest and takes the crest's share of it, or the line
would flicker. Surf covers water a rounded corner places inside a land tile.
Frozen water has no surf. Water an NPC's or monster's
`ground_tile` stamps is part of the map and needs its entry like any other;
water a terrain change places after load belongs to no body and stays calm.

Set `original_surface: true` on a water body to keep its original floor
art and shore effects, including at sea walls. This disables procedural
waves, bottom details, lamps and fords on that body. It leaves separate
floor decks, collision and the authored water kind unchanged.

The water surface is drawn first and the floor over it. The floor leaves the
tiles of that water open and alone draws the line of the bank, so near and far
the line is filtered like any other edge of the ground. Such water meets natural
ground along the waterline also when its group is `natural`. Ice closes a tile
until it thaws. Planks and the sea past a wall are drawn over the floor. Lakes have
short wind waves. Pools have small ripples in place.
The depth follows the tile, from walkable shallows through ordinary water
to deep water. A stream meeting an ordinary or deep water tile keeps
its current up to the boundary. Those open water tiles form a calm pool
inside a stream. A shallow brook touching a lake keeps its own surface.

Set `water_crossing: true` on the crossing tile in `assets/tiles.yaml`.
It must be walkable, non-solid and rendered as floor. On water terrain,
it gives a stone in a lake or a paved causeway in a river. On floor terrain,
use a distinct tile for the whole deck. Planks run across the water found on
opposite sides of the span, with iron fittings in masonry channels. Decks
have raised edges. Adjacent wooden sections share their posts and the
outer rope, leaving the middle clear. The stone crossings have carved
curbs and the broken lake section retains its low profile. Other floors
keep their own texture. A quest can place or remove a deck without
reclassifying the lake. A bridge over a chasm uses `spans_abyss` instead.

Currents follow connected streams and rivers, including bends and fords.
A stream of one tile stays still even when it touches open water. Diagonal neighbors count as connected.
These visual differences leave the authored water kind and walkability intact.

Set `flow_material` on the biome in `assets/map_configs.yaml` to choose the
inland water palette, bed and motion. The renderer follows the biome of
each tile across stitched maps. A channel can cross a boundary without
losing its direction. Seas have their own surface.

| Material | Appearance |
| --- | --- |
| `woodland` (default) | Clear turquoise, sand, rounded stones and pondweed |
| `alpine` | Cold shallows over pale river gravel |
| `basalt` | White water over dark, angular rock |
| `rainforest` | Deep jade with slow swirls and silty shallows |
| `masonry` | Dark channels with submerged stonework and broken reflections |
| `oasis` | Turquoise lakes and pools above pale sand |
| `blossom` | Pond lilies in the shallows, decorative koi in ordinary water, open deep water |
| `seafloor` | Submerged pools with a rocky shelf and drifting lights |

On a sea, a wall that no land touches shows open ocean up to the horizon.
It still blocks movement and sight. A wall between land and sea stands there
whole and keeps its wall art on every side.
The sea floor slopes away from shore towards the walls around that body.
The same slope continues beyond the wall. Surface ripples refract the view of
the stones and lamps, and deeper water absorbs more light.
Set `seabed_lamps_until: water_purge` on a sea to show the rows of Alien lamps described
by the Harbour Watch. They stand on stepped bases on the bottom and shine through the
surface, strongest at night. They go dark when the named quest is completed.
The setting affects only that connected sea. Leave the quest unset on seas
without lamps. Only a non-repeatable quest can switch the lights off.

```yaml
water_bodies:
  - at: [42, 1]
    kind: sea
    seabed_lamps_until: water_purge
```

Noise is anchored in world coordinates, with reduced detail at distance.
Texture interiors retain their source art; compatible boundaries mix
neighboring samples. This is texture blending, not generated transition art or
terrain geometry. Collision stays on the tile grid; a rounded bank corner departs from
it by a few texels.

The implementation is split between:

- [Profile names and validation](../internal/config/floor_transitions.go).
- [Inheritance and load validation](../internal/world/world_manager.go), `LoadMapConfigs`.
- [Resolved materials and shore maps](../internal/game/render_floor_transitions.go).
- [Current, sea boundaries and sea floor lighting](../internal/game/render_water.go).
- [Water surface and refraction](../internal/shaders/water.kage).
- [Variant selection](../internal/game/renderer.go), `stableFloorTextureIndex`.
- [Blending](../internal/shaders/floor_material.kageinc), shared by `floor.kage` and `floor_loop.kage`; [program per backend](../internal/game/shader_sources.go), `floorProgramName`.

## Verify a content change

Inspect the boundary from both directions and at near and far distances. Check
same-group variants, intersections of three or four materials, shorelines,
under-entity ground, and save/load. For directional art, inspect both the separate
map and its stitched placement. Confirm bridges and drop edges remain distinct.

Automated coverage lives in `internal/game/render_floor_transitions_test.go`,
`internal/game/debug_floor_sampling_test.go`,
`internal/config/floor_transitions_test.go` and
`internal/world/water_bodies_test.go`. From the repository root:

```sh
go test ./internal/config ./internal/world ./internal/game -run 'TestTerrain|TestFloorTransition|TestKageShadersCompile|TestShaderConstantsMatchGo|TestResolveWaterBodies'
RAM_DEBUG_SIM=1 go test -tags debug ./internal/game -run '^TestDebugSim_FloorMinificationStable$' -count=1
```

The second command requires a working graphics environment. How a boundary
looks is judged in the game: stand at the bank and compare the three view modes,
near and far.
