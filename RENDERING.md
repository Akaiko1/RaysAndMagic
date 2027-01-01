# Rendering and resource loading

Floor texture blending and authoring rules are documented in
[Floor texture transitions](docs/floor-transitions.md), including profile
compatibility, shorelines, and directional rims.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| A/B | Two variants measured the same way, one against the other. |
| API | Application programming interface. |
| BSP | Binary space partitioning: a tree of planes that orders faces far to near from any eye. |
| CPU | Central processing unit (processor). |
| DXBC | DirectX bytecode: compiled Windows shaders. |
| FIFO | First in, first out. |
| FPS | Frames per second. |
| FXC | The DirectX shader compiler, `fxc.exe`. |
| GC | Go's garbage collector. |
| GLSL | OpenGL Shading Language. |
| GPU | Graphics processing unit (graphics processor). |
| HUD | Heads-up display: the party cards drawn over the bottom of the view. |
| ID | Identifier. |
| I/O | Input and output: file reads and writes. |
| IR | Intermediate representation: a shader between Kage source and backend code. |
| KiB, MiB, GiB | Kibibyte, mebibyte, gibibyte: 1024, 1024^2, 1024^3 bytes. |
| LOD | Level of detail. |
| MSL | Metal Shading Language. |
| NPC | Non-player character: a person or prop placed on a map. |
| NRGBA, RGBA | Pixel formats with red, green, blue and alpha channels; NRGBA stores colour not premultiplied by alpha. |
| PNG | Portable Network Graphics, the image file format of the art. |
| RAM | Random-access memory. |
| RT, TB | Real-time and turn-based combat modes. |
| SDK | Software development kit. |
| TPS | Ticks per second: simulation updates. |
| UI | User interface. |
| VM | Virtual machine: Ebitengine's `ebitenginevmguest` test guest. |
| VSync | Vertical synchronization: presenting frames with the display refresh. |

## Engine and build

The game and map editor use Ebitengine 2.10.6 and Go 1.27 or newer. Desktop
builds are pure Go; Cgo is not required. The module also pins the engine's
shadercollector as a Go tool, so collection and runtime use the same version.

`./build_bin.sh`, `./build_mac_release.sh`, and the Windows PowerShell build
scripts run `go run ./tools/shadergen` before building the executables.
The generator discovers marked Kage constants and engine built-ins, emits GLSL,
and compiles Metal or Windows DXBC when the host's native compiler is available.

- macOS: Xcode plus the Metal Toolchain (`xcodebuild -downloadComponent MetalToolchain`).
- Windows: Windows SDK `fxc.exe` on PATH, for example from a Developer Command Prompt.
- Cross-building Windows on macOS leaves DirectX to runtime compilation unless
  FXC is available or the archive already holds current DirectX binaries from a
  Windows host. It does not turn Metal libraries into DirectX binaries.

The GitHub release workflow first generates DirectX binaries on a Windows
runner with FXC, then downloads that artifact to the macOS job. The release
build adds Metal libraries and embeds both platforms. A binary is kept only
while the generated source and the compiler command behind it stay the same, so
changed shaders, options or engine versions cannot reuse stale ones; a host that
has the compiler also rebuilds when the compiler's files (for Metal, also the
SDK version) change. Both jobs set `RAM_REQUIRE_SHADERS` to the backends they
must deliver, and the generator fails when a shader lacks one of them. The macOS
job ensures the Metal Toolchain is available. No generated archive is committed
and no player-side developer tools are required.

Ebitengine 2.10 does not expose an API for exporting runtime-compiled GPU
shaders into an application-owned disk cache. The release therefore ships
precompiled artifacts; missing entries compile normally at runtime. One shader
is left out on purpose: `floor_loop.kage`, the looped floor that OpenGL and
some Metal targets draw. FXC cannot compile it, and the startup probe draws
every archive entry on every backend, so those targets compile it at startup.
Do not confuse this with the self-populating pixel cache described below.

The generated `internal/shadercache/data/shaders.json.gz` is ignored by Git and
embedded in built executables. It is not a runtime dependency beside the app.
A clean checkout with no generated archive works with `go run .` or `go build`:
Ebitengine compiles shaders normally. Regenerate after changing shaders or the
engine; SourceIDs intentionally invalidate stale artifacts. Build generation
publishes only after successful compilation and reports the included backends.

Both executable entry points validate the embedded archive before loading game
content. A hidden child process draws every archived Kage program with the
archive registered, then forces GPU submission. Only a successful probe allows
the main process to register the artifacts. Malformed archives, rejected native
binaries, probe failures and a 30-second timeout leave runtime compilation in
place. Registration is all-or-nothing: Ebitengine cannot unregister an invalid
native binary after registration. The archive retains the original Kage sources
for this check; it does not require external compilers on the player's machine.

Validation runs once per launch and adds a small startup cost; it never runs on
a region transition or reads GPU pixels during gameplay. No compatibility
verdict is persisted across driver or device changes. A missing archive skips
validation entirely.

Precompilation preserves Kage code, uniforms and sampling. Metal libraries skip
runtime MSL compilation; GLSL skips source conversion, but the OpenGL driver
still compiles and links it. Kage-to-IR work and backend pipeline setup remain.
See the [official 2.10 notes](https://ebitengine.org/en/documents/2.10.html) and
[shaderprecomp API](https://pkg.go.dev/github.com/hajimehoshi/ebiten/v2/exp/shaderprecomp).

## Loading invariant and scheduling

A playable frame is published only after its required regions, demand images,
floor atlas, uploads and shader warm-up are ready. Preparation may change its
schedule, never the frame's art, camera, filtering, LOD or resident region set.

CPU decoding and standee preparation run in background workers. Ebitengine
image creation/publication stays with the owner. One region owns in-flight GPU
allocations. The preparation reservation (32 MiB in play) is a queue
reservation, not a limit on all process RAM. Cancellation and generation
checks prevent a previous world's jobs from publishing into a new one.
Sprite decoding and standee sheet building run on background workers, with
byte reservations and result delivery kept in request order so smaller distant
images cannot overtake nearby ones (`graphics.PrepareOrdered`). Queued results
stay bounded and cancellation releases their reservations.

### Two paces: play and the loading screen

Play has frames to keep smooth; a held frame - the loading screen - has none.
`Renderer.loadingPace` is the one place that says how fast region loading may
run in each mode, and `applyLoadingPace` switches every limit each Update, so
a region that began loading in play speeds up the moment the frame is held.

| Limit | Play | Loading screen (`graphics.streaming.loading_screen`) |
|---|---|---|
| Scheduling passes per Update | `background_steps_per_tick`, within 1.5 ms | until 4 ms have passed |
| Empty worker queue | leave | wait for the worker until the deadline |
| Sprite decoders | 2 | `workers` (0 = logical CPUs minus 2, from 2 to 8) |
| Standee sheet builders | 1 | `workers` |
| Decoded pixels queued | 32 MiB | `queue_megabytes` |
| Texture uploads per Draw | 8 MiB, 32 images | `upload_megabytes_per_frame`, `upload_images_per_frame` |

The loading screen never runs below the play limits. The owner advances
resource preparation in 256 KiB pixel chunks. A pass cannot interrupt an
individual operation, so the time budgets are cooperative. Floor, demand and
region preparation all participate. The pass count bounds play because pixel
writes are cheap on the CPU while their GPU cost may be deferred until Draw.
Publishing a region defers the next region's planning until the following
Update, including during a pause. A held Update longer than 4 ms loads more
neighbour regions before the frame is released and ends later.

Measured on an 8-core laptop entering the forest (412 sprites, 578 standee
sheets, 1.8 GiB of textures): 5.0 s at the play quotas, where the decoders sat
3 s waiting for a game loop that polled once per tick; 2.4 s at the loading
pace. No single limit moves the time alone.

Lookups from the game loop never decode on its goroutine: during a tick a
missing source is queued through the deferred resource handler, and code that
runs after the handler is cleared (the deferred tail of Update) reads the
loading state instead of evaluating readiness.

### Open-world regions

A region is required, and its absence pauses the game, once the view sector
can reach it: view distance plus 4 tiles. Residency loads it
`graphics.streaming.prefetch_lead_tiles` earlier, in every direction, so a
walking party meets it already resident; it is retained 4 tiles further still
and evicted beyond. Measured on a straight walk across three regions at 6
tiles per second: 258 paused ticks and six "Loading area..." banners with no
lead, none with a lead of 24 tiles and 4 background steps.

A paused frame requires every region the view polygon sees as well as the
nearby batch. The polygon circumscribes its arc, so it reaches slightly past
the nearby radius; dropping such a region lifted the pause on Draw and raised
it again on the next Update.

Every tile has one owning region for preparation: its own footprint, or for
corridors and the void between maps the nearest footprint. Art that only
exists there is otherwise never planned and loads on first sight.

Lookups that run every frame must not request art for what the frame cannot
draw: an NPC past the view distance or behind the camera is rejected before
its size is resolved (`NPCSpriteMetrics`, shared by the hover hit test and the
renderer), and a building fetches its sprite only for a segment it draws. An
NPC in front of the camera but off to the side still has to be measured: its
size decides whether it reaches the screen. A request for a region that is not
resident is a pause with a banner.

An evicted region releases hundreds of textures. They are queued and disposed
`graphics.streaming.release_images_per_tick` (16) per Update; disposing them
in the eviction frame stalled presentation for 50 to 120 ms. A world switch
disposes the queue at once behind its barrier.

Demand uploads and region prewarm uploads use the same per-Draw quota of the
current pace, per queue. A standee sheet is queued once, in place of the
level views it holds. A first oversized image is admitted alone to
avoid starvation. Tiny demand images no longer consume a whole Draw each.
Transparent submission uses no GPU readback fence. Both queues must finish
before gameplay resumes. The loading banner and small-UI policy are unchanged.

## Per-frame worker pools

Two pools fan work out inside a frame and join before it ends. The
render pool (`ParallelRenderer`) runs the raycast in up to two chunks per
worker, each at least four rays except the last, which takes the remainder
(eight rays or fewer run in a loop), the grid of what near trees hide in up to
four lanes (`RunLanes`), and the projection of the changed prop models in up
to three, with one lane more for what grows at the feet of obstacles
(`footEdges`: projected, sorted and bent for Panini there). These lanes run
beside the floor and the walls (`startPropModels`), since the game goroutine
only waited for them before; `collectPropModels` joins them. The props' lanes
read the walls' depths, so those are written once, right after the raycast
(`writeWallDepths`); the feet's lane reads its own list of jobs and nothing of
the game. Publication and every GPU call stay on the game goroutine. The
monster update (`EntityUpdater`) has its own pool. Work goes to a pool only
when it costs more than waking the workers:

- Raycast, 1920 rays: 155 us on the pool, 502 us in a loop.
- Monsters: the pool pays from `engine.parallel_monster_minimum` (64) on; with
  4 monsters a loop takes 6 us and the pool 23 us. A smaller batch runs the
  same two phases (update against the frozen collision snapshot, then publish)
  on the game goroutine.
- Projectiles always move in a loop: one move is a few additions and a tile
  lookup, 4 to 10 times cheaper than its dispatch.

In the real game the pools change the frame by about 0.1 ms; more fan-out per
frame needs a measurement on the target machine first. A job's panic is raised
on the goroutine that waits for the batch (`core.JobPanic`), so it stops the
game like any other panic instead of repeating every tick. The per-tick
collision snapshot refills storage the collision system keeps
(`FrameSnapshot`); it is valid until the next one is taken.

Go's CPU profile on macOS attributes a large share to
`runtime.pthread_cond_signal`; process CPU time from `getrusage` and an A/B run
are the reliable measures of what waking threads costs.

## Disposable pixel cache

The cache stores exact premultiplied RGBA bytes using lossless compression:
standee stickers, wood cores and their mip chains, plus derived floor atlases.
It neither quantizes nor filters art differently. It retains no GPU images and
no extra decoded images after a preparation job finishes.

- Local runs: `.render-cache/` under the runtime working directory.
- macOS bundles: `.render-cache/` under the existing per-user runtime root,
  normally `~/Library/Application Support/RaysAndMagic/`.
- Tests: a private temporary root, or an explicitly disabled cache.

The key hashes source pixels and dimensions, ordered inputs, relevant settings
and an algorithm version. File timestamps are not trusted. Increment the
corresponding cache version when changing preparation, wood color, source-size
or mip algorithms. A fresh cache still decodes/prepares source art; subsequent
loads skip the cached derived work. PNG decoding and GPU uploads remain.

Entries validate their expected dimensions/count, key and compression checksum
before use. Corrupt, missing, cancelled, oversized or unwritable entries fall
back to preparation. Reads and compressed writes use 64 KiB I/O buffers; flush
and close must succeed before atomic publication. This prevents small deflate
writes from becoming individual filesystem calls. Each
entry is limited to 32 MiB of decoded pixels; larger resources simply bypass
this optional cache. After writes, old generated entries are pruned to 256 MiB
of disk space (another process can temporarily add entries concurrently).
Only `.rgba` entries in this private directory are candidates for removal.
Deleting the directory is safe and does not reset saves or statistics.

## Frame pacing and pixel metadata

The shipped game enables VSync on macOS as well as other desktop platforms.
Simulation still runs at the configured 120 TPS. With Ebitengine 2.10's unsynced
Metal path, a full drawable queue skips presentation without skipping offscreen
rendering. On the fullscreen river route this produced over 120 Draw calls per
second but single-digit drawable presentations. Keep
`display.disable_vsync_on_mac: false` for normal gameplay. The opt-out remains
available for diagnostics; it is not a performance optimization.

FPS reported by Ebitengine counts engine frames, not successful display
presentations. CPU Draw intervals, GC pauses and GPU fences alone cannot prove
smooth motion. Verify the user's fullscreen mode and display scale; compare
actual drawable presentations when displayed motion contradicts the counter.
VSync caps output to the display and applies backpressure under GPU load; it
does not promise that every scene reaches the monitor's refresh rate.

Camera presentation follows one fixed simulation timeline. Ebitengine 2.10 can
round a tick up before its nominal time. Keep the preceding pose segment so an
early Update does not reset interpolation or snap to the next segment. Loading,
TB, overlays, teleports and save loads retain their existing reset rules; only
RT presentation interpolates, never logical collision or gameplay positions.

Bounds and hit-test masks share an alpha reader. Common RGBA/NRGBA/Alpha sources
read their bytes directly, honoring origin and stride; other image types use
the original image.Image alpha contract. This avoids one allocated boxed color
per pixel during source preparation without changing pixels or alpha thresholds.

## Temporary image views

Incremental uploads share `graphics.WritePixelsRegion`. Text scratch strips,
nine-slice frames and journal material tiles use `RecyclableSubImage` and return
the wrapper after their last synchronous draw submission. Cached animation
frames, source images and retained UI patterns keep normal ownership. Never
recycle those long-lived objects or retain a recyclable wrapper in a cache.
The common `graphics.DrawImageScaled` filtering rule is unchanged.

## Holes in the ground

A tile with an `abyss` opens into a pit or gorge drawn in depth. Its look is a
row of `assets/abysses.yaml` (see
[Holes in the ground](how_to_add_a_new_tile.md#holes-in-the-ground-abysses)).
`drawAbysses` (`render_abyss.go`) runs after the floor and before walls and
props, one draw a hole. Where the columns of one hole can hide another,
`abyssesFarToNear` draws the hidden one first; the rest keep the order they were
found in. The floor shader draws only the broken lip.

- `findAbysses` joins tiles of one look that touch by a side or a corner, the
  bridges over them included, and writes a mask that says which hole a tile belongs to. It is
  rebuilt with the floor maps and never saved.
- `internal/shaders/abyss.kage` carries the view ray on below the floor plane,
  from tile to tile of the mask, until it meets a wall of the hole, the side of
  a bridge or the bottom. The numbers of the look and of the hole arrive as
  uniforms, so no two holes share a draw command.
- The columns of `terrain_edge: columns` are walked by the same ray over a
  small honeycomb texture (`render_abyss_columns.go`): the height of a column's
  top, its share of chance, and how far the next column is at least. As meshes
  they added 3 to 4 ms to a frame at 4K, in the shader they take 0.2 to 0.35.
- Holes whose rectangles overlap share one such texture (`overlappingPits`),
  since a column of one can stand before another. Each column carries the number
  of its hole, and the texture's last row the wall and ledge colours by that
  number. A hole draws every column that stands before its own opening, and over
  solid ground only its own; it leaves the open tiles of the others to them. So
  no pixel gets one column twice, and the draw order within the group matters
  only behind a column that is fading out at the limit of `abyss_rim_tiles`: the
  light another hole sheds on the paving there is dimmed by it once or twice.
- The map editor draws the same shader with a slanted parallel ray for every
  pixel of the plan (`AbyssPlan`, `render_abyss_plan.go`): an eye very far up and
  as far to the south. A tile keeps its place on the plan, the far wall lies below
  the edge, and the bottom shows only where the hole is wide enough for its depth.

## Draw commands, standee sheets and Panini cuts

The engine merges consecutive shader draws into one GPU command only when the
shader, blend, destination, backing textures and every uniform it reads are
equal. A shader that calls `imageSrcNOrigin`/`imageSrcNSize`, or samples
sources 1-3, reads per-image region uniforms, so draws of different sprites
never merge even on one atlas. Count commands, not triangles, when a scene is
slow: run with `-tags ebitenginedebug` and read the per-frame command list.

Each standee token keeps its reduced mip levels in one rectangle
(`render_standee_sheet.go`). Each level has a two-texel header with the
full size and level size, the sticker, and the core on its right. Both
synchronous and streamed uploads write these levels from CPU pixels.

During streaming each region packs equal-sized rectangles from different
sprites into managed 2x2 pages in arrival order, regardless of sprite type.
Only the first eligible frame per sprite name uses a shared page. Keeping
the remaining poses separate limits atlas growth as regions stream in.
Large rectangles and synchronous uploads keep individual sheets. A cell is
committed only after its writes finish. Each queued upload retains its root
until submission, and eviction releases the page with its last owner.

`standee_sheet.kage` takes the block origin from
the vertex source position (the engine translates it to the atlas), the surface
and the mip blend from its fractions, and the sizes from the vertex colour (a
neutral tint on square art) or the header; it reads no source-region uniform. A slab
the one-pass volume compositor can draw takes that first. Level 0, a core on
another level and chains that do not pack keep `standee_trilinear.kage` with
four image slots, several of them the same level outside a crossover. Both
paths sample at texel centres and agree within two levels in 255.

A promoted campaign elite takes neither the compositor nor the sheet: its shells
draw through `standee_trilinear.kage` and its near face through
`standee_elite.kage`, with the paint that shines cut out of the frame once
(`render_elite_reflection.go`). Two rings of alpha-weighted pigment
samples soften the transition into bare paint before mip reduction. With
`reflection_reach` the surrounding surface can carry the match across a
fold. The outer samples suppress stray flecks. Nearby paints in `keep`
compete by lightness as well as hue. The gleam runs by the world clock
(`seconds_per_pass`), with the same broad shoulder on every surface.

The lights use the glimmer spiral and buffers in `render_ward.go`. Each
living promoted enemy sets its own phase. Each light has a bright head,
a forked tail and a bead shed from the longer fork. The glow adds light
over a translucent core so the pigment shows on snow. A ward dims the
elite lights and paints its own sparks last on either side of the body.
The lights stay out of hover masks, corpses and portraits.

Measured on the forest start, 1920x1080, Wide: 824 commands per frame before,
229 after; the rest is the painter interleave with world-model faces.

Tile warnings share the mask and arrow pass in `warning_floor.kageinc`.
The strip along the lower edge of the view is lit only while the party
stands in a warning and sees none of its tiles (`marksShow`). It samples
the same material as the floor, including the direction of a marked line.
The two families use separate programs and
share each pattern between its floor and strip. Round signs follow the
casting actors and skip both arrows and strip. Both families share the
foot, near lip and sparks in `warning_edge.kageinc`, and every edge has
one height and one drawing, seen from inside its mark or from outside.
At the release of a campaign move the same mask or circle and its edge
burn out in place, and the arrows withdraw; a native mark goes out with
its strike. The paving and faults split under the spray at
the mouths in `sprayBeds`. The curtain painter clips and sorts the spray
and travelling currents at the same scene depths as ordinary edges.
Take Aim keeps the shooter's launch point. Its tracer and forward spray
use the depth-sorted impact pass, including a shot seen end on.
The world clock advances these effects. Only the warning survives a save.

Arc carries a second charge in the bolt batch. With two heroes standing
on arrival, a second blow links the two recipients through the same
crossing pass as Pack Call and Share Life. Life Tap bows a cord between
the bolt and its caster in the curtain pass. Only actual healing sends
light back along it. The caster's silhouette briefly uses the hover
pass, with an actual hover taking priority.

Shockwave travels in sections stopped by attack lines from the caster.
It shares the curtain pass and the release clock with Follow Through
and Hunting Cry. The pack answers along each companion's silhouette.
A crossing with both ends on one hero draws on that portrait below the
frame and seals. Rend, Shield Breaker and the cry use this path.

Panini projects geometry on the CPU. A column-material quad (vertical sides,
attributes constant along each) is cut once per X knot it crosses, two shared
vertices per cut; other geometry goes through the triangle clipper, which
halves an edge while the projection of its midpoint lies more than a tenth of
a pixel (`surfaceSplitError`) from the midpoint of its projected corners, at
most sixteen times. Inside a strip the edge stays straight, but the GPU
spreads attributes evenly along it and the map does not: the split bounds
that drift. A triangle too small to drift that far in its strip (`keepsWhole`,
a closed bound) skips the midpoint test: nineteen in twenty of a stand's do.
Grass tufts and root shadows (`worldProjectiveCover`) skip the
clipper when one slightly enlarged chord triangle holds the curved one
(`appendCoverTriangle`): the vertices carry the affine u/z, v/z and 1/z planes,
and `world_material.kageinc` clips to the original UV half at the exact
inverse-projected ray. Near cuts and ill-conditioned projections keep the
strips. Smoke, flame and light (`worldDrawSoftShader`) have no texture
to betray it and split only past `softSurfaceDrift`, 1.5 pixels; a magic
material with relief or facets (`magicInk.detailed`) keeps the tenth. An
analytic column (a column-material triangle whose vertical
edge keeps its attributes) never splits, since its shader reads its rows
back itself. Each strip cuts the triangle's own sides at its two knots
(`clipVertexSlab`, `vertexCut` reading a side's corners in one order), so
neighbouring strips share the vertex on their knot and meet without a
pinhole. A strip's
polygon is a fan whose unsplit triangles share its vertices. Shared vertices
round a few interior pixels one level in 255 apart from unshared ones on the
GPU, the same in every frame.

Between two X knots the reciprocal of the Panini magnification runs linearly
in x (`columnMagnification`), which makes the map projective inside a strip:
a straight edge stays straight, and a corner that lies on a neighbour's edge
(the end of a face-tree cut) lands on that edge. Placing every vertex by the
exact projection bent such an edge away from the corner and left single
see-through pixels along the cuts of a prop model. The map equals the exact
projection at the knots; `configure` halves a strip until the map stays
within `paniniKnotError` (0.08 px) of it on the view's top and bottom rows;
a strip no wider than 1/64 px is not halved. It checks every sixteenth of a strip against 99%
of the bound, since the miss rises under 1% between two checks. Views up to
172 degrees (focal ratio 1/24, the widest the tests cover) hold the bound;
the config accepts wider ones, where the narrowest strips can miss more, and
so can the prop face order, which takes the bound as its slack on the rows
Panini shows. On the forest start it moves 1.4-3.1% of the pixels, nearly all
by one or two levels in 255.

Column materials (standee slabs, the aura curtain) keep the exact projection
(`columnPoint`; `worldPixelScale` measures their footprint through it), and so do the hover rim and layer band
that follow a standee's columns. Their shaders read rows back through the
exact inverse (`paniniSourcePoint`); on the strip map a standee's rows landed
up to a few hundredths of a pixel off its geometry, and its packed-sheet and
level-image paths drew 3 levels in 255 apart. Column quads and clipped
column triangles share a separate set of cuts. Each strip extends to the
furthest passing cut found by binary search at 1/64 px resolution, using
the same projection error check. The projection caches the position and
scale at each cut. Across a sloped foreground wall, a standee can trim
empty rows but must preserve the run's horizontal endpoints. An extra
cut between knots can move the wall across a pixel center in either the
surface or volume path. Ordinary meshes retain their original
subdivision because their interpolated texture coordinates must also
agree with picking near the sides of the view.

The hovered prop model is projected once a frame: its faces queue for the
scene in painter order and the hover rim's mask draws the same buffer. The
queue paints exactly what the faces' own path paints.

## Prop model face order

Ebitengine draws without a depth buffer. World-model faces are sorted by
painter depth (`comparePaintDepth`) and drawn far to near, and a depth taken
from a face's centre lets a long face paint over a short one in front of it:
a crate's diagonal brace, the guild's door jamb. A prop model therefore draws
its faces in the order of a BSP tree (`render_face_tree.go`):

- Faces are grouped into convex pieces. The faces of a convex solid that face
  the eye never overlap, so only the order between pieces matters. Parts of a
  solid lying inside another solid are clipped away (`worldClipHidden`); a
  flame is a volume and hides nothing standing inside it.
- A node splits on the cheapest face plane of a sample of its pieces (every
  (pieces / 24)-th one); only if none of those splits does it take the
  cheapest plane of the first other piece that does. The cost counts
  polygons cut, length of level cuts (a level cut draws a wall's width twice,
  and Panini tessellates by width) and balance. Pieces that no face plane splits are laid
  out on their own face planes, uncut.
- The tree cuts what bites into its neighbour, so build a model out of parts
  that stand on planes: a claw set on the stand's level top costs its own
  faces, the same claw sunk into the rounded edge ten times as many. Count
  the tree's faces against the authored ones after building a model; twice as
  many is usual for the older ones, 1.3 times for those built from the kit.
- Cut faces, walls joined from panels and faces covering more ground than a
  strip go out in strips (`appendWorldStrips`): no triangle reaches over
  `worldFaceStripWidth` (0.25 tile) of ground along its face's level
  direction, nor, on a floor or a slope, across it. A layered model (below)
  paints as one body and stays uncut (`propModel.faceStrip`). Strips run between the
  face's own corners; a stretch without corners is cut evenly. A face drawn
  nearer hands its depth to the faces over it, and the guild's plinth, one
  face 1.7 tiles long, painted a line across tree roots standing before its
  far end.
- `collectPropModels` walks the tree from `modelEye`; `worldOverlapScratch.order`
  keeps the walk's order only between faces that overlap inside the view: a
  face's painter depth drops to the nearest depth among the earlier faces it
  overlaps there, and the rest keep their own. A face thinner on screen than
  `worldOverlapSlack` only touches what it crosses; a face cut at the view's
  edge is cut in float64 and judged thin only after the cut. The view is the screen's
  columns and, under Panini, the perspective rows some column of the face
  shows (`worldOverlapView`, `paniniProjection.sourceRows`): Panini moves rows
  near the centre column off screen, and an overlap there is never seen.
  `worldOverlapView.shows` tests the overlap itself, so two faces each shown
  at one end that meet only in the hidden rows keep their own depths.
- A burning campfire draws from a tree that holds its flame too
  (`propTreeLit`), so the flame paints after the logs behind it and before
  those in front. Built once, it costs about 0.05 ms a frame over the
  burnt-out fire; cutting the flame through the tree every frame cost 2.8 ms.
  A burning prop's moving parts go through the flame's own tree
  (`propTreeFlame`) before the base tree, so they keep their order with the
  flame too.

Sprites sort among the faces by painter depth, so no face is drawn farther
than it lies. Pooling the whole walk into one non-increasing sequence (adjacent
violators) moved guild faces up to 1.4 tiles, 0.56 at the 90th percentile, and
tree roots painted over the guild's plinth. The overlap fit leaves 85% of the
guild's faces at their own depth and moves its 99th percentile 0.11 tiles
nearer, the worst face 0.43. A grid of screen cells, each listing its faces
nearest last, finds the overlaps. The grid lies over the view: a face cut at
the camera plane reaches far off screen (`projectTriangle`), and the edge
cells take what lies beyond. On an M3 the fit takes a median of 0.1 ms a
frame for the guild at 0.7 tiles, 0.2 at 1.1-1.6 and 0.5 at 4 tiles, where
the most faces are in view (0.8 ms at worst), and about 0.15 ms for the crate
pile or the campfire.

Trees are cached per model, scale and yaw (`propModel.trees`): the unopened
and the spent pose, the unopened pose with its flame, and for a model with
moving parts its still faces and each part. The map-render prewarm plans one
set per model, scale and yaw in its region (`mapRenderPrewarmPlan.propPoses`),
whether or not props draw in 3D, so turning them on draws at once, and builds
them on the standee workers (`prepareMapRenderPropTrees`). The region is
published, and the loading screen released, only once they are built. A
region dropped from the retained set (left past the residency hysteresis, or
a world reset) cancels the trees not yet started. A draw that needs a tree
still being built waits on the same `sync.Once`. The guild takes about
220 ms, the crates 37 ms. While a crate opens, its moving faces pass through
each moving part's tree in that part's axes, then through the still faces'
tree (`eachBackToFrontAmong`), cut where they cross a node plane.

At 2.25 tiles from the guild, Panini projects about 40k vertices for the tree
against 28k for the unordered model. The ordered guild costs 1.0-1.5 ms of
Draw a frame more than the unordered one in Wide and Panini at 1.1 tiles, and
0.3 ms in Classic (M3, 3840x2160, one thread). The glacier, wall torches,
sun pyres and solar flares keep the centre sort.

Traps are prop models too (`render_trap_models.go`): the same trees, moving
parts, projection slots and prewarm. Their mechanism draws on the 2x
supersampled layer (`worldLayered`, `drawWorldLayer`), and every other face
painted between two mechanism faces ends that layer pass. So the mechanism
paints at two depths only, one beyond the trap's middle and one before it
(`worldLayerBand`): grass on the tile splits a trap into two passes at most.
The shadow lies under everything at an infinite depth, which the overlap fit
leaves alone; the flame and sparks draw straight to the scene.

A whole model can ask for that layer (`propModel.layered`; the quest devices
`receiver`, `stand` and `wide_stand`, the warship's fittings and its guns do), and
an overhead one, the warship, always has it. All its faces paint at one depth, in
one pass, so the overlap fit skips it: at its middle, or at its far edge when it
hangs overhead. What floats over it paints just
after it (`floatingShape.paint`): the elements' shapes (`element_shape.kage`), the
sun and the moon (`shift_mark.kage`), and the level disc (`hover_disc.kage`),
which draws on the finer layer too because its lamps stand before its plates. Its shader (`temple_materials.kageinc`) takes a
pixel's reach along each surface coordinate: every pattern fades to its mean
before its cells narrow to pixels, and every hard edge is a pixel soft.

### Layered models and the warship's fittings

A layered model is one mesh, not a list of faces (`layerBody`). The lane that
projects it walks its trees, bends the triangles through the view, shares the
corners neighbours have in common and drops the triangles that fall between
the layer's samples. The frame then draws the bodies lying next to each other
in painter order in one pass. So a detailed model costs lane time, about 0.1
microsecond a face after the trees, and little on the game's own goroutine.

The fittings are built from a kit (`render_fittings.go`), one file a model
(`render_ship_*.go`):

- A fitted face carries its half size, finish and wear seed in the whole part
  of its vertex colours (`faceFit.pack`), and `ship_fittings.kageinc` draws
  the chamfer, bolts, joints, vents, keys and chipped paint from them. Curved
  parts carry a direction at every corner and are lit as the round they stand
  for (`fittingLight`).
- Every piece is a convex part (`worldModelTriangle.part`), and parts touch
  without going into each other. A part inside another costs cuts; the kit
  splits a turned profile with a hollow into convex runs and cuts a pipe on
  its mitres for that reason. Built so, a model's trees hold about 1.3 times
  its faces.
- A face that stands on something is `buried`: the tree uses its plane and
  drops the face. What stands there must cover it whole, or the hole shows.
- `propModel.far` is the same model built with `worldModelBuilder.coarse`
  set, drawn and picked beyond `farModelTiles` (`shownBuild`). It leaves out bevels, studs and sides
  narrower than about two pixels there and counts its parts as the near one
  does (`upClose`, `partsTo`), so the paint wears alike and the change does not show.
- `propModel.backdrop` is a model hung on a wall (the bridge's `monitors`): it
  paints before everything that stands in front of that wall. Its screens
  read one sheet of pictures, the third image of the mesh shader
  (`Renderer.monitorSheet`).

A billboard sprite is one plane at its own depth; a crossed tree is four
arms, each at its own depth (`splitCrossedTreesForPainterOrder`). Each is
compared with every prop face's painter key, the key `worldOverlapScratch.order`
fitted. Where a plane or an arm passes through a model (a tree beside the
guild, seen along the wall), the faces keyed nearer paint over it and the
rest under it; the painter has no other answer there. A model is authored closed wherever the eye can reach:
the guild's bay windows carry reveals back to the wall, and its overhanging
storey an underside.

A spell's floor art (`magicBatch.patch`) lies under everything that stands,
whatever the depth of its tile. A visual lays its patches through
`magicBatch.floorArt` and draws what stands of it in its own entry; one entry
at the view distance (`zoneVisualFloor`) paints all the patches. Sorted by tile
instead, the patch of one tile painted over the steam of its neighbour at the
same depth. A patch is clipped by its own outline, so it stays in view after
its centre has passed behind the camera.

## Windows GPU choice

A cgo-free executable cannot export the `NvOptimusEnablement` /
`AmdPowerXpressRequestHighPerformance` symbols that make hybrid laptops pick
the discrete GPU. With `display.prefer_discrete_gpu_on_windows: true` the game
stores "High performance" for its executable in the per-user Graphics settings
(`internal/gpupref`) when the player has no entry there; an existing entry is
never changed. Windows applies it to processes started afterwards.

## Compass and crossed-standee geometry

The compass caches its static background and outlines separately, preserving
their order below and above the live minimap. Circles are built in local image
coordinates once per radius. Camera turns, RT/TB, world changes and save loads
do not invalidate this world-independent frame. Resizing replaces the images;
shutdown releases them. NPC dots, the heading pointer and minimap remain live.
The minimap uses a fixed six-pixel tile scale: increasing the viewport radius
reveals more terrain. It draws partial edge tiles and applies a cached circular
alpha mask, filling the disk up to its colored frame without a dark annulus or
stair-step edge. The old external black shadow is omitted. NPC markers share
this scale and stay wholly inside the disk. Out-of-world areas remain empty.
Local stroke tessellation can change a few pixels at the old circle-closing
seam; the rest is checked against the uncached draw with alpha-rounding tolerance.

The standee volume compositor (crossed trees, and fading tokens such as a
corpse, which it fades as one solid) groups adjacent screen columns with the
same effective wall clipping. Walls conservatively behind all layers are
irrelevant to that grouping. It interpolates reciprocal depth and U/depth for
both outer faces, then reconstructs depth and U per fragment. This preserves
perspective over a wide quad without skipping columns or changing shell counts,
texture sampling, art, LOD or alpha compositing. Genuine wall-depth or
wall-height changes still split spans. Conservative outer geometry is clipped by
the existing per-layer coverage tests in the shader.

Tinted tokens, single-face LOD, grazing faces and invalid volume intersections
retain the material renderer; a fading token there is drawn as its front face,
since translucent layers would stack into an opaque body. Both compass images
and standee meshes are derived render state and are never serialized.

## Wall edges

The raycast finds one wall per ray column, but a wall is drawn to its true
outline. Drawn in whole columns and rows, its edges stepped while the party
walked, each in a moment of its own, and long walls seemed to shake.

- **Top and bottom.** Reciprocal depth runs straight in screen X along a face,
  so each slice takes its height at both sides (`placeWalls`, once a frame
  before anything is drawn), and neighbours on one plane or at a shared corner
  agree on it (`wallSideDepth`). The edge itself is a ramp one final pixel
  high, or as high as a steep edge rises across one (`wallEdgeRamps`). The
  foot's ramp lies wholly below the edge: a pixel of floor there reaches in
  under the wall and would show the ground hidden beneath it.
  `wallRamps.apply` draws a slice as one strip of rows. The lowest mip level
  carries the coverage; the levels blended over it only add their light, so the
  sum stays even.
- **Sides.** `addWallEnds` follows the nearer wall from its last whole column
  to its last corner in sight and draws the rest (`wallEnd`): whole up to half
  a column past the corner, where the next ray takes over, then a ramp one
  final pixel wide. The end and the last slice's side stand at the depth the
  wall has half a column before that corner, so no height jumps when a ray
  changes hands or a second face turns up. Wall depth stays by whole columns.
  An end is painted among the sprites at its own depth. The shafts of light and
  the mist plane behind it were drawn by then, so they are laid on it once more
  at that depth (`drawAirOverWallEnd`). Two faces that share a corner between
  two rays go on to it, on the outline of the slice under them, and are drawn
  with the walls.
- **Scenery and ceilings** are cut where the ramp has become opaque
  (`standeeWallClip`, `ceilingStripBottom`).

The front of a lintel over a door ends the same way, on the jambs. Transparent
walls and vault courses keep whole columns at their sides.

## Standee edges and spinning art

- **Rows.** The first and last row of every standee's frame cover their pixels
  by their share (`standeeRowCoverage`): a whole row would come and go while the
  party walks.
- **Framed art.** Art that is solid up to the left or right side of its frame
  (`standeeLevelRows.framed`: doors, wall gates, stairs, paper screens,
  pictures) shows the slab's own end as its border. Whole columns held that
  border still and then let it jump, up to 4 pixels of a 4K screen in Panini,
  while the picture inside glided: the door shook between its walls. Such an
  end takes the walls' soft edge (`softEdgePast`, `standeeSidesOf`): whole for
  half a column past the end, then gone within one displayed pixel. It lies on
  the wall that stands square to the slab at that end (`jambAt`), however far
  that wall comes out before it; any other nearer wall stops it. The joint of
  two halves keeps its column, and a face under three columns wide is drawn by
  whole columns.
- **What spins.** `showcaseSpin` is the one owner of an idle spin and returns
  it with `standeePose.spins` set, so scenery, landmarks and ground loot whose
  data gives them a spin rate and no `no_spin` get the next two rules by
  themselves. Art that stands still keeps its own footprint and four taps, and
  whole columns where it is not framed: the same treatment of the river's trees
  cost 0.6 ms of the frame and showed nothing.
- **Sides.** The two sides of a spinning face cover their pixels by their share
  too (`standeeSideCoverage`, `standeeRaisedColumns`), and a face narrower than
  `standeeNarrowFace` pixels is drawn by displayed pixels. The joint of a cross
  stays whole.
- **Fine lines.** A line of the art about as wide as a pixel is bright inside
  one pixel and dim between two, so it twinkles while the token spins.
  `steadyFootprint` spreads the taps of a minified token over at least one
  texel of its mip level beyond the level's own filter, and averages a face
  squeezed to half its width over two pixels. `standeeTaps` takes 4 to 16 taps
  over that span: they lie at most a texel of the level apart until the span is
  longer than 16 texels.

## What near trees hide

In a forest the near trees cover most of the floor, the walls and the trees
behind them, and blending every layer in turn took more than a frame at 4K.
`treeCover` (`render_tree_cover.go`) finds what is hidden before anything of
the world is drawn, and those parts are not submitted. It is an 8x8-pixel grid
of the presented picture, filled on the CPU from the frame's crossed trees at
least 64 columns wide, nearest first.

A cell counts as hidden only when the arm's near sticker is opaque in every
texel its shaders can read for the cell: the filter taps, the coarser mip level
of a blend, the projection's error in Panini. The art's opaque squares are
counted once per token (`solidArt`) from its full-size pixels. The arm must
also stand wholly in front of the camera plane and of every wall in those
columns, show its own half there, and be neither fading nor turning over. When
in doubt a cell stays open: that costs time and never a hole in the picture.
A frame whose trees hide less than a hundredth of the picture is drawn without
the grid (`treeCoverMinShare`): asking it would cost more than it saves.

| Layer | What is left out | Where |
| --- | --- | --- |
| Floor | Hidden cells: it is drawn as runs of open ones | `openFloor` |
| Walls | A slice wholly in hidden cells | `hides`, `drawWallMipLayers` |
| Farther tree arms | Their hidden rows, or the whole arm | `appendStrip`, `armHidden` |

Everything drawn before the trees may use any hidden cell. A tree arm may use
only cells hidden by an arm painted over it, so the grid holds painter places
from the sort on (`orderBy`). Arms keep their entries in the painter order;
only their submission is skipped. A strip is cut only inside its hidden rows:
its attributes run with X alone, so the rest does not move.

At the river in Panini this took the vertices of a frame from about 102,700
to 54,300, 70,500 of the former being forest walls behind the trees; an
ordinary Panini wall column also shares its four corners now
(`appendWallColumn`). Ebitengine copies every vertex twice, so fewer of them
save time on both the game and the render thread.

## Verification cases

| Rule | Cases | Expected result |
| --- | --- | --- |
| Loading barrier | RT/TB, Update/Draw discovery, world/UI misses | No simulation or input escapes before a complete frame; banner animates |
| Scheduling | Background / loading pause, floor / demand / region | Bounded progress; same publication and cancellation owners |
| Upload batches | Empty / many tiny / byte limit / oversized | FIFO, exactly once, finite progress, no visible upload pixels |
| Region lifecycle | New world / generation reset / eviction / reload | Stale jobs cannot publish; shared retained resources survive |
| Pixel cache | Cold / new owner / edited pixels / changed tint or version | Same exact pixels; changed inputs cannot reuse stale data |
| Cache failure | Corrupt / unavailable / cancelled / size limit | Fall back safely without affecting saves or rendering |
| Shader backend | Accepted archive / rejected native binary / absent artifacts | Validate before registration; rejected or missing artifacts use runtime compilation |
| Shader archive | Corrupt checksum / invalid or duplicate ID / missing source / incomplete DXBC pair | No partial registration and no startup panic |
| Camera timing | Early / on-time / catch-up ticks, RT walk/run at 90/120/144/240 FPS; TB / pause / save load | Continuous fixed-timeline presentation; gameplay coordinates unchanged |
| Display pacing | Fullscreen / windowed, river / land, saved scene, VSync / explicit opt-out | Shipped synchronized output presents frames instead of free-running past a full Metal drawable queue; simulation stays at 120 TPS |
| Alpha metadata | RGBA / NRGBA / Alpha / generic, offset stride / sheet / transparent | Bounds and hit masks match the generic reference |
| Views | Full image / nonzero-origin subimage / recycled wrapper | Same pixels, correct ownership after submission |
| Compass frame | First/repeated draw, RT/TB heading, world replacement, resize, release/rebuild | Same layer order and live contents; reuse by radius only |
| Compass map | Small/medium/large radius, world interior/edge, near/far/diagonal/outside NPCs | Full in-world disk, circular clipping, more terrain at larger sizes, bounded live markers |
| Standee spans | Clear/distant/low/high/sloped walls, mirrored cutouts, 2-16 shells, screen edge | Perspective and openings preserved; irrelevant walls do not split spans |
| Wall edges | Blocks before a wall and before open sky, two headings, a walk in small steps | Every end lies half a column past its block's projected corner; a slice's sides stay between the depths of its own block; past the corner of a near block the drawn edge never jumps |
| Tree cover | A stand of trees before a wall, four poses, plain and Panini | The frame with the grid is the one without it, within 6/255 |
| Standee contact | Scenery, crosses and tokens, sheet and level images, three heights | The last row shows its share; a row of spinning art adds up to the face's projected width, any other art keeps whole the columns whose centres it covers |
| Standee fallback | Side fade, transient opacity, grazing/subpixel face | Existing material path and silhouettes preserved |
| Standee sheet | Levels 1-6, blend, tint, mirrored, single face, walls, column layout, Panini; eviction, world switch | Same pixels as the level images within 2/255; the sheet leaves with its token |
| Panini column quad | Several knots, viewport edge, varying side attributes, a column triangle through the clipper | Two triangles per strip on the projected edges; other quads stay with the clipper; every column vertex, between knots too, on the exact projection |
| Panini fan | Small / wide / mixed triangles, repeated vertex, column material; a column triangle whose vertical edge keeps or changes its attributes | The triangles the one-by-one path submits, in its order; unsplit ones share vertices; an analytic column never splits |
| Panini strip seam | A long triangle across many knots at 3840x2160, 159 degrees | No pixel between two covered ones on a row is left uncovered at a knot |
| Hovered prop queue (GPU) | Two piles overlapping on screen and interleaved in paint order, a hovered face off screen, a second frame from another eye | The same pixels as the faces' own path; drawing the piles apart changes pixels |
| Prop tree prewarm | Two props of one model, scale and yaw, 3D props off; the last tree held | The exact set of trees; the region unpublished until the held tree is built |
| Ordered preparation cancel | One worker, the first job running when the context ends | No later job starts |
| Panini strip map | Fixture, the shipped Wide view at 1920x1080, 1920x1200 and 3840x2160 with the party HUD shown and hidden, 130- and 172-degree views; knots, edges inside one strip, 31 points between each two knots | The exact projection at the knots; a corner on an edge stays on it; within `paniniKnotError` of the exact projection elsewhere |
| Overlap view | A face cut at a view edge with a corner on it, four edges, both windings; a thin wedge whose cut corners lie a hundredth of a pixel apart; an overlap in rows Panini hides, in rows it shows, in a plain view | The cut face keeps its overlaps and its visible part; an overlap only Panini hides leaves both depths, the others keep paint order |
| Prop face order | Every shipped prop model with its flame, eyes around it near and far, unopened / spent / three opening phases | Every pixel's last face is as near as the nearest of the model's own faces, projected apart from its trees, within 0.1% of 1/z either way (one pixel in 10,000 per model may miss at edges); no face drawn farther than it lies, or nearer without an earlier face sharing area with it inside the view; no tree triangle over a strip of ground |

Resource preparation is transient; save format and gameplay persistence do not
change. The disk-cache restart tests cover its separate persistence contract.

Run `go test ./...`, `go vet ./...`, and the focused live GPU tests. Finish any
code change with `./build_bin.sh`.

The native shader acceptance/rejection test uses isolated hidden GPU processes
on macOS or Windows:

```sh
RAM_SHADER_GPU_TESTS=1 go test ./internal/shadercache \
  -run '^TestShaderNativeValidationAndFallback$' -count=1 -v
```

Scripted gameplay captures were retired with the debug simulations. Measure
in the running game with the `/` FPS counter. CPU Draw duration and submitted
vertices are not GPU frame-time measurements; do not compare FPS while
concurrent builds/tests or system swapping distort it.

Ebitengine 2.10 also provides the experimental `exp/vmhost` workflow and its
`skills/run-ebitengine-app-headless/SKILL.md` in the downloaded engine module.
Use the same pinned engine for host and guest; opt in with `ebitenginevmguest`
only for test builds. Interleave Update ticks and Draw frames so loading/input
presentation barriers can advance. Use a private config/save root and record
actual image bounds; the host still needs a graphics context. VM execution is
for application verification, not representative gameplay FPS benchmarking.
