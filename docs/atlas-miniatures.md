# Atlas miniatures

The atlas, the Thieves' Guild ledger, monster rankings and the editor map
share [world_atlas.yaml](../assets/world_atlas.yaml). Add art once. Use the
definition key, even when two monsters have the same display name or use
the same animation family.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| ID | Identifier: the unique name the game gives a thing. |
| NPC | Non-player character: a person or prop placed on a map. |
| PNG | Portable Network Graphics: the picture format of the miniatures. |
| RGBA | Red, green, blue and alpha: colour with transparency. |

## Choose the right entry

| What the player sees | Section | Key source | Example |
| --- | --- | --- | --- |
| Monster or boss portrait | monsters | monsters.yaml | goblin |
| Region, town, dungeon or floor | locations | map_configs.yaml | pyramid_2 |
| Person, entrance, container or mechanism | npcs | npcs.yaml | ship_reactor |
| Gatherable plant or mineral | harvest | items.yaml | dawnleaf |
| Tree, dune, house or other terrain | tiles | tiles.yaml | highlands_pine |
| Teleporter or destination beam | tiles | special_tiles.yaml | ship_beam |

Save a square 128x128 RGBA PNG in
[assets/sprites/interface/atlas](../assets/sprites/interface/atlas).
Use a unique basename with the atlas_ prefix. Write that basename without
the extension under the existing section. Examples from the catalog follow.

```yaml
monsters:
  goblin: atlas_mob_goblin
locations:
  forest: atlas_map_forest
  church: atlas_npc_abandoned_church
npcs:
  abandoned_church: atlas_npc_abandoned_church
  ship_reactor: atlas_npc_ship_reactor
  culvert_valve_1: atlas_npc_culvert_valve
  culvert_valve_2: atlas_npc_culvert_valve
harvest:
  dawnleaf: atlas_harvest_dawnleaf
tiles:
  highlands_pine: atlas_land_highlands_pine
  ship_beam: atlas_land_ship_beam
```

Give every campaign map, monster and NPC definition an explicit entry,
including quest objects that appear after a story event. Use atlas_npc_
for people and interactive objects and atlas_land_ for terrain and beams.
Repeated instances of the same object can share an image. The seven sewer
valves share one wheel. The helm and watch desks need different miniatures
even though they share a model. The guild reads the same NPC entries.
Category symbols remain available for drafts and the legend.

For every item with a harvest_sprite, use the item key in harvest and
the atlas_harvest_ prefix for its miniature. Each plant has a temporary
spawn ID that changes when it regrows. Its item key stays the same.
Check the marker with a living alchemist and again without one.

List buildings, natural obstacles, freestanding props and landmarks under
tiles. A building opened by talking to an NPC belongs under npcs. A location
and its entrance can share art. Leave continuous masonry and floor detail
unlisted to keep paths readable. Teleporters use the same tile catalog
but draw in their own layer. Match the beam colour in special_tiles.yaml.

## Draw for the smallest size

1. Compare the walking animation or model and the first-person art in the
   relevant biome. Preserve the face, colour blocks, headgear and silhouette.
   Use a head and shoulders for a person, a head or complete small silhouette
   for a creature, and a compact three-quarter view for a place or tree.
2. Keep the entire subject within a square with clear space on all sides.
   Use native transparency, including gaps. Keep highlights and shadows
   broad. Omit labels, frames, status marks and fine repeating patterns.
3. For a sheet, locate the transparent gaps between rows and columns and
   check all four edges of each square before exporting. Inspect every cell
   against its source for stray pixels, clipped tips and lost openings.
   Replace a bad source. Scale each complete square uniformly to 128x128.
4. Inspect the PNG on light parchment and a dark panel, first at full size,
   then at 16, 28 and 64 pixels. Check that adjacent variants still differ.

## Verify the result

Restart after adding or renaming files. Opening the atlas in the open world
selects the party's region. Check All regions, a regional view and a dungeon.
Zoom by wheel, drag and hover the marker. Distant markers simplify as space
runs out. Living bosses stay visible. Other living monsters appear only
inside the active Wizard Eye radius. Check the same creature in the guild
ledger when its schedule is listed, and on the editor map.

The miniature never supplies a combat frame or the projectile aim point.
Follow the [monster guide](../how_to_add_a_new_monster.md#step-2-add-a-sprite)
for the required animation family. The editor uses real art for inspection.
