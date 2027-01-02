Map Viewer / Editor (Utility)
=============================

GUI tool to preview and edit maps plus browse game content and runtime previews.
Eleven top tabs (F1-F11), selectable by click or hotkey (macOS may keep F11
for Show Desktop; click the tab there):

1. **Maps** (F1) - preview/edit maps: biome-scoped legend, paint tiles and
   monsters, save back to the `.map` file. Tiles with an `abyss` show the hole
   they open into, seen from above at a slant: the far wall below its edge,
   and the bottom where the hole is wide enough for its depth.
   The palette, the Shift preview and the hover text show and name the same look.
   An object with a 3D model and no sprite shows that model, with the shape, the
   sign or the disc that floats over it. The palette, the Shift preview and the
   object's own page show the same picture.
   With a wall on the brush, **Edit wall...** in the toolbar opens a page about
   that wall type in place of the palette; painting never opens it. It asks how
   high the wall stands and shows the answer on the wall's own pictures:
   **One tile** (on a map with a ceiling the game mirrors it up to the ceiling),
   **Two tiles, mirrored** (the picture upside down on the second tile) or
   **Two tiles, another picture on top** (a second square picture, picked from
   those walls take already and every new one in
   `assets/sprites/environment/walls`; restart the editor to see it). A wall
   whose picture is twice as high as wide covers both tiles with it (one that is
   still set to one tile offers **Two tiles**), and a wall
   without a picture chooses between one tile and two. The wall type looks the
   same on every map that has it, so the page names those maps and the number of
   places. **Save wall type** writes `wall_height_multiplier`,
   `wall_upper_mirror_y` and `wall_upper_sprite` of that wall into
   `assets/tiles.yaml` and nothing else, and refuses a wall that changed on disk
   meanwhile. **< Palette** and Esc leave the page, and an unsaved change asks
   first; another tab keeps the page and the change for your return.
   What quests put on a map stands on the grid too, in a purple frame (with a
   `Q` in a large cell): beams and other tiles, monsters that come with a quest, story props. The
   hover text names the quest and when the thing appears, and for a teleport
   beam where it leads. Selecting a beam on the Overlay page also draws an arrow
   to its other end on the same map.
2. **Items** (F2) - every weapon and item, grouped by category, full stats on hover.
3. **Spells** (F3) - every spell grouped by school and level.
4. **Characters** (F4) - every shipped starting hero, captive and tavern recruit:
   stats, skills, magic schools + known spells, starting equipment.
5. **Skills** (F5) - all skills with detailed descriptions of what they do.
6. **FX** (F6) - live previews of combat and environment effects, on shelves:
   Abysses (the looks of `assets/abysses.yaml`), Flasks, Gear, Hero cards,
   Monster cards, Monsters, Spells by school, Talking portraits, Techniques by
   class, Telegraphs, Tile marks, Traps and Weapons by kind. The category
   button shows one shelf or one part of it; the search reads names, keys and
   shelves.
   - Telegraphs holds every announced attack, the warning and the strike:
     `Monster abilities` are the attacks of `assets/monsters.yaml` with their
     owner, `Hard and Impossible` the casts of `assets/balance.yaml` with
     the seal each one puts over its caster (`cast_<move>` in
     `assets/stack_badges.yaml`).
   - Hero cards are what the party strip shows on a hero, Monster cards the
     powers of collected cards. `Not in the game yet` are hero states that
     nothing applies (`party_unused` in `assets/statuses.yaml`).
   - Monsters - Attacks shows the bell, Arc in each caster school, Life Tap,
     Shockwave, Rend, Shield Breaker, Follow Through and Hunting Cry. Rend
     alternates between a healthy and a wounded target. Two companions
     answer the call. Watch the portraits for the mark, wounds and Arc's leap.
   - Monsters - Glow stages every monster that can become an elite. An ordinary
     copy stands on the left. On the right, a reflection runs across the
     promoted copy and lights spiral around it until it dies;
     `graphics.elite_reflection` in `config.yaml` holds their number, size and
     opacity. The Golden Thief Bug shows its gold.
7. **Mobs** (F7) - effective runtime stats, abilities, drops, and a live
   animation/AI preview. Champion values are mirrored from their real build.
   Identity shows the elite paint (`reflection_color`) and any range
   multiplier (`reflection_reach`) authored in `assets/monsters.yaml`.
   Wheel over the right panel to scroll long monster stat sheets. Abilities
   has one section per difficulty, laid out alike. Normal is the monster as
   authored: its attack and its own abilities, each with its chance or size on
   the right. Behavior holds on every difficulty. Hard and Impossible list what
   they add: traits that always apply, then one table of rolls. There `Base`
   covers ordinary attacks and elites in recovery, `Elite ready` includes the
   assigned cast, and a second table shows the shares across all attacks when
   the monster's own skills can take the attack first. An elite draws one cast
   from the shared pool at spawn and keeps it, so that draw stands apart from
   the repeat chance and recovery. Search finds a monster by its name, map,
   ability or move.
8. **Save Stashes** (F8) - inspect save slots, party inventories, and stashes.
9. **Open World** (F9) - edit the unified-world map layout. S saves
   open_world.yaml only when Validate's boot checks pass on the new layout and
   the file is as the page loaded it, rewriting only the placements that
   changed (comments and the rest stay; a placement reusing their YAML anchor
   gets its own copy); L reloads it from disk, asking first over unsaved edits.
10. **Overlay** (F10) - author interactive zones, switches, notices, guardian wards and boss patterns.
11. **Actionables** (F11) - the rules sheet: every status from
    `assets/statuses.yaml` with what it does to the party and to monsters, and
    the auto-level HP of regular monsters and bosses (levels 5-100).

Content tabs are read-only catalogs built from the YAML configs and shared game
mechanics. Hover item, spell, skill, equipment, monster, NPC, and map elements
for detailed information.

Shop and editor tooltips use `game.GetItemTooltip` / `game.GetSpellTooltip`
with a nil bearer. They show base values and stat scaling without party buffs,
skills or active equipment bonuses. The inventory supplies the actual bearer
to the same builders. The editor always requests the full detail view.
Character equipment hovers and saved-item hovers use this same base path;
saved HP/SP are labeled as saved values, while item definitions use current YAML.
The card collection follows game-load validation: eight slots, collectible cards
only, physical-item precedence over legacy keys, and shared-stash ownership.
Pending stash transfers use the same recovery decision as the game, but browsing
never writes saves, migrates the stash, or clears its transaction journal.
Mechanics appear before description and flavor text. The Mobs and
FX 3D previews have no world hover selection. Map selection and dragging remain
available. The caravan preview follows a local loop without campaign trading
or route changes.

The legend is biome-aware: it shows only the tiles and monsters valid for the
current map's biome (universal ones plus that biome's own), rebuilding when you
switch maps. Each entry shows a picture or a color swatch matching how it's drawn
on the map grid, so the letter isn't the only cue.

Run from the repo root:

```
go run ./assets/map_viewer
```

Build a local binary:

```
mkdir -p bin
go build -o bin/map_viewer ./assets/map_viewer
```

Release archives include the viewer next to the game executable as `RaysAndMagicMapViewer` (macOS) or `RaysAndMagicMapViewer.exe` (Windows).

Controls:
- F1-F11 to switch top-level pages
- Left/Right (or A/D) to switch maps
- Tab or 1/2 to switch Info/Legend panel
- Mouse wheel or PgUp/PgDn/Up/Down to scroll legend
- Mouse wheel to zoom the map; right-drag to pan
- Click legend entry to choose a brush
- Click on the map to paint (in-memory only); HOLD to paint a stroke (tile/decor/eraser brushes)
- Hold the left button on a monster, NPC, special tile or prop to DRAG it to another cell
  (drop on the source cell changes nothing, Esc cancels the drag). What a quest
  puts here is dragged the same way and is saved into `quests.yaml` together
  with the map; it cannot be copied. An object that hangs over its beam (the
  warship) takes the beam along. A cell where a quest puts something takes
  nothing that would be in its way; a building counts with all the cells it
  covers
- Hold Shift while releasing a drag to COPY instead of move (ghost turns green)
- Point at a 3D object and press R to turn it where it stands, clockwise by 45
  degrees (a building by 90), Shift+R to turn it back. The yellow arrow on its
  cell shows which side it looks to, and the tooltip names it; an object that
  looks alike from all round shows the arrow only under the pointer. A building
  needs all its cells free on open ground, or the turn is refused. The map
  file keeps the turn of each placement (`[npc:key^180]`), and Overlay types any
  other angle under Placement
- The start (+) cell takes floor only: paint + elsewhere before putting a tile
  or anything else there, since the file keeps one marker per cell
- E to select the eraser quickly
- Toolbar buttons for Brush/Eraser/Save (bottom of map panel)
- Save opens a path prompt; Enter saves, Esc cancels. It writes into a folder
  that exists, and never over a folder, a link to one, or a link whose target
  does not exist. Saving over a configured
  map, through a link included, or under another spelling of its file where the
  file system folds case, first runs Validate's boot checks on the new file
  (as split maps, and as the unified world when open_world.yaml exists) and
  refuses a file that fails them. The other files it writes count as on disk,
  the rest as at the editor's start. A name that may be a configured map's
  file, where a folder cannot be listed or searched, is refused, and so is
  every name while a lookup on the way to a configured map's file fails for
  another reason than a missing name or folder
- Esc to quit

Interactive scene editing (Overlay, F10):
- Choose a map at the upper left. Each map retains its own unsaved draft.
- Select Trap, Hazard, Transfer or Lane and drag a rectangle over the map.
  Drag a selected zone to move it. Use Redraw area to resize it. Click again
  to cycle through overlapping zones or select one in the left list. Duplicate
  selects the copy so you can drag it away from the original.
- The indented scene tree groups boss settings, areas, switches and objects.
  Click a group heading to collapse it. Scroll either side panel independently.
- The inspector separates buttons, navigation cards, editable fields and inline
  toggles. Tab/Shift+Tab moves through editable controls. Enter activates the
  focused control. In a picker, type to filter and use Up/Down to focus a row.
  In multi-select lists, Tab toggles the focused row. Enter and Apply confirm
  the selection. For a single choice, filtering to one result is enough.
- + Notice shows an illustrated message once per campaign. Choose the first
  map entry or mark walkable tiles. Click again to unmark a tile and press
  Esc to finish. Reaching any one of the marked tiles disables the whole group.
  Edit a group under Notices. Switching to entry mode clears the marked tiles.
  Landmarks and the whole footprint of a building block placement. Use Skip
  after use to retire a hint when the party has already used a particular
  loot object or spell book. Moving that object in Overlay keeps the link.
- Set the title, illustration, optional opening quote and message. Preview game
  window checks the layout. Test scene starts a fresh visit with entry notices
  and lets you click marked tiles. A failed preview leaves the trigger armed.
  Reset preview rearms all notices. Keep the generated ID stable for edits.
  Reusing a deleted ID also reuses its history in existing saves.
  Examples are A Glint of Gold in forest and The Abandoned Church in church.
- + Ward links one placed spell book or loot object to its guardians. You can
  also select the object and choose + Guardian ward. Check its coordinates
  when a map contains several copies. Select non-boss combat monster kinds on
  this map. Each kind can guard one object. Gold marks the object and mint
  marks its guardians. Moving the object in Overlay keeps the link.
- Pick a particle effect and check both live previews. Set the status name,
  title, story illustration, optional opening quote, warning and confirmation
  label. Preview game window opens the real dialog without invoking its actions.
  Click or press Esc to close it. Validate before saving. For a complete example,
  open forest and select Enchanted by Pixies
  under Guardian wards.
- Guardians stay neutral and invulnerable until the party learns a spell from
  that book or uses that loot object. Refusing, failing to reach it or having
  nobody able to learn leaves the ward intact. Normal patrols and guard posts
  continue. Successful use restores ordinary detection without alerting the
  guardians. The object's saved use state determines whether the ward is active.
- Transfers have a Pick receiver tool. + Switch creates a placed mechanism with
  an operate action. Enable zones sets the same condition as Requires switch on
  a zone. Disable zones stops selected areas for this visit. Mint arrows show
  activation, red arrows show deactivation and gold marks terrain edits.
  Edit switch object opens appearance and dialogue, including trap-disarm actions.
- Test scene uses a temporary visit. Click a switch or a trap disarm object to
  toggle it. Click a book, chest or NPC to inspect its interaction. Bright zones
  are active. Change Boss HP and use Next volley to step through attack patterns.
  The preview runs one real-time timeline that only moves forward, with the
  game's own effect clocks. Next volley waits out the lane cooldown the
  previous volley armed (at the HP it had then), lands the boss's next attack
  and waits out its warnings: fields still standing keep their lanes busy, and
  a pattern with a busy or disabled lane is skipped. Fields and other warnings
  run on meanwhile, and the report names what struck, ended or passed its
  threshold in that time. As in a fight, HP changes and switches keep the
  pattern turn, the armed cooldown and standing fields. A zone gated by HP
  charges its warning once, the first time it is enabled at or below that HP
  (an HP change or a switch can be that moment); the preview then waits its
  warning out. A warning runs only while its zone is enabled, so a transfer
  tied to a lane keeps charging only while that lane is live.
  Damage uses the boss's native level before resistance. This checks conditions
  and links without running combat, granting rewards or changing history.
  End test or Esc returns to editing.
- + Boss chooses and places a boss from any biome. Its encounter page leads to
  Movement area, Mechanics and Attack patterns. The violet outline is the boss
  movement boundary, with a labeled edit button above the map. Movement area
  exposes tile width, height and position, plus redraw and remove controls.
- Mechanics has one editor each for regeneration, armor reduction, critical chance
  and perfect dodge. Switch pages show summaries and link to these editors.
  Regeneration requires a linked switch and stops after all its linked switches
  are operated. Critical/dodge reductions subtract percentage points down to the
  minimum; armor reductions subtract armor down to the armor minimum.
- Attack patterns contains cadence, lanes and nested health phases with volleys.
  Use Draw default lane to draw and link the first attack in one step. Bosses
  with Push need a default lane even when they have additional HP phases.
- + Object creates an interactive object or places an existing NPC, spell book,
  loot object or teleporter. Select a placement to see its interaction first.
  Expand Identity for the name and prompt verb, Availability for conditions
  and interaction tags, and Placement for a ground override on just this tile.
  Clicking the same cell again selects the next thing on it: the beam under the
  warship is the second click.
- Special tiles and what quests put on the map are in the scene tree too
  (Special tiles, Put here by quests). Move on map picks a new cell. A teleport
  beam shows its Route: every end it leads to with the map and the cell, and an
  arrow when that end is on this map. A beam that only receives says so. Beam
  changes its kind. Appears chooses when it is there: From the start keeps it in
  the .map file, a quest keeps it under that quest's `on_complete_tiles`.
  Save overlay writes both files and refuses a beam with no other end, two
  quests that change one cell, and a map that a quest needs and no way leads to.
- Loot object changes this placement's catalog key. The rewards, trap and any
  buff are read from loots.yaml. A spell book teaches a fixed spell or one
  from a pool. Choosing a fixed spell replaces the pool.
- Select a dialogue action to edit its targets and parameters. Info actions
  can contain nested follow-ups. Available actions include travel, schedules,
  quests, quest props,
  encounters and rewards, exchanges, buffs, spell teaching and party services.
  Quest objectives and shop stock reuse the existing catalogs. Use Make local
  copy before changing a definition shared with another map. Appearance includes
  sprite, wall/floor presentation, size class and visibility conditions.
- Triggers retain their game semantics: traps fire on entry, hazards damage during
  occupation, transfers move the party, and lanes fire through boss actions or HP
  thresholds. Special trap tiles from the legacy catalog are decorative; use the
  Trap tool for a working trap. Arbitrary scripts and new event kinds need engine
  code. The engine currently supports one adventure boss policy per map.
- Trigger damage is either flat or a percent of the boss's attack at the visit's
  level, so it grows with the chamber. Boss regeneration restores a percent of
  max HP every round while the boss is below its ceiling; armor switches remove a
  percent of the boss's armor, and the percents of several switches add up.
- Stitched regions project local authored coordinates using their own rotation
  and reflection. The same files serve the split and the unified world, so a
  save judges a map open_world.yaml merges as the open world stitches it,
  whichever world the game is set to play: the objects and tiles open_world.yaml removes must stay on the map, and
  its switches must keep their objects without them. Boss archetypes must be
  unique among merged regions, judged against the other maps as saved. The
  layout is assets/open_world.yaml as on disk, not the Open World page's
  unsaved edits.
  Operate a mechanism from inside its owning region, not across a region
  boundary.
- Map rules includes elemental visit ownership and the day/night entrance
  schedule. Jump links use two walkable endpoints two tiles apart.
- Wheel zooms the map or scrolls the panel under the pointer; right-drag pans.
  Escape cancels a tool. Ctrl/Cmd+S saves, Ctrl/Cmd+Z undoes, and
  Ctrl/Cmd+Shift+Z or Ctrl/Cmd+Y redoes, including objects, boss mechanics and placement.
- Validate runs every check of a save and writes nothing. Last, it runs these
  boot checks of the game on the files the save would leave, the other files
  it writes as on disk, as split maps and, when open_world.yaml exists, as the unified world
  (the file must exist while config.yaml plays the unified world): npcs.yaml
  passes the checks of a game start, every map loads, openings stay clear,
  wards, quest props, caravan routes, reward chest IDs, NPC arrival tiles,
  NPC art, the world atlas's objects, the story beats' quests and the story
  art check as at game start. Start checks on content the editor does not author
  (rumors, camp scenes and camp talk, the watcher) are not run; the game
  reports those when it starts. Files the editor never writes (config.yaml, ecology.yaml,
  world_atlas.yaml, story_events.yaml, the other catalogs and the sprites)
  count as they were when the editor started: restart it after changing one.
  Every object placed on the edited map needs its entry in npcs.yaml as on
  disk or as the draft writes it; if npcs.yaml does not read or decode, the page says so
  and the draft cannot be saved. Invalid drafts stay editable. Linked objects must be unlinked before deletion. Renaming IDs
  updates their local references automatically.
- Save writes the selected map's adventure block in map_configs.yaml and only
  changed object entries in npcs.yaml; placement changes also update its .map.
  Critical/dodge rules use the optional boss_mechanics.yaml, keyed by map. Monster
  placements that cannot use the current biome's letter are encoded as
  [monster:exact_key@ground_tile], preserving both archetype and ground.
  Unrelated YAML entries and comments are preserved. Concurrent changes to the
  same entries or map are rejected. A failed write rolls back earlier writes.
  Undo and Redo also work across Save. Reload discards this map's in-memory edits
  in both Maps and Overlay and reads the files again; every Maps grid takes its
  objects' ground from the reloaded npcs.yaml.
- After Save map an overlay without unsaved edits opens again on what was saved.
  One with unsaved edits is kept, and its Save asks for a Reload.
- Switching tabs does not save or discard drafts. Closing with unsaved maps,
  overlays, a wall or an open-world layout asks before discarding them.
