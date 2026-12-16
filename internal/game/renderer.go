package game

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// TransparentSpriteData holds cached data for transparent environment sprites
type TransparentSpriteData struct {
	tileX            int
	tileY            int
	worldX           float64
	worldY           float64
	tileType         world.TileType3D
	spriteName       string
	nightMotePalette nightMotePalette
	emitsNightMotes  bool
	// panelArms is set on linked-panel tiles of the crossed-tile cache.
	panelArms panelArms
}

type LightSource struct {
	X         float64
	Y         float64
	Radius    float64
	Intensity float64
	Seed      int
	Firefly   bool
}

type floorTexture struct {
	name   string
	width  int
	height int
	pixels []byte
}

type floorTextureGroup struct {
	start int
	count int
}

type standeeKeyNameParts struct {
	prefix string
	name   string
}

// Renderer handles all 3D rendering functionality
type Renderer struct {
	statusGlyphs       statusGlyphBatch
	statusGlyphsWarmed bool
	worldBadgeImages   map[worldBadgeKey]*ebiten.Image
	floorPreparation   *floorPreparation

	rangedPoser        rangedPoser
	rangedSunFlame     rangedSunFlameRenderer
	rangedMaterialOpts ebiten.DrawTrianglesShaderOptions
	rangedMaterialTime [1]float32
	rangedDepthStage   [1]float32
	rangedDepthLayers  [2]*ebiten.Image
	game               *MMGame
	// floorColorCache is each tile's floor colour, row-major over the world it
	// was built for (floorColorWidth wide); read it through floorColorAt.
	floorColorCache          []color.RGBA
	floorColorWidth          int
	whiteImg                 *ebiten.Image   // 1x1 white image for untextured polygons
	renderedSpritesThisFrame map[[2]int]bool // Track which environment sprites have been rendered this frame
	// GPU floor rendering - a Kage shader replaces the per-pixel CPU loop.
	// floorColorMap is a worldWxworldH RGBA8 image with base tile colors.
	// floorTextureIndexMap stores base/shore atlas indices and a transition profile.
	// floorShoreMap stores distance to water at tile vertices. floorTexAtlas is a horizontal
	// strip of all configured floor material variants.
	floorShader             *ebiten.Shader
	floorColorMap           *ebiten.Image
	floorTextureIndexMap    *ebiten.Image
	floorTextureIndexPixels []byte // Retained for event-driven ice material updates.
	frozenFloorTiles        [][2]int
	actorSpell              actorSpellRenderer
	floorShoreMap           *ebiten.Image
	floorTexAtlas           *ebiten.Image
	floorTexGroups          map[string]floorTextureGroup
	floorTexCount           int
	floorTexTileW           int
	floorTexTileH           int
	floorTexMaxMip          int    // deepest mip level packed into floorTexAtlas
	floorTexturesKey        string // biome the floor textures were loaded for (cache key)
	canopyShadeFactors      []float64
	canopyShadeW            int
	canopyShadeH            int
	canopyViewerShade       float64 // smoothed PURE viewer shade factor (no ambient - see viewerShadeSmoothed)
	canopyViewerFrame       int64
	canopyViewerReady       bool
	// Per-frame reusable uniform buffer for floor shader light data, avoids
	// a 64-float allocation each draw call.
	floorLightsBuf [maxFloorShaderLights * 4]float32
	// Fire zones' heat glow on the floor (x, y, radius, intensity per source).
	floorHeatBuf [maxFloorHeatSources * 4]float32
	heatSources  []LightSource
	// Reusable uniforms map for the floor shader (values mutated in place).
	floorUniforms map[string]any
	// Shared DrawImageOptions for per-column/per-sprite draws (see sharedDrawOpts).
	spriteOpts ebiten.DrawImageOptions
	// Current map's ambient light level (1.0 = daylight), cached per frame.
	ambientLight float64
	// Wood-silhouette cache for standee token cores, keyed per sprite frame.
	standeeCoreCache map[standeeCoreKey]*ebiten.Image
	// Oversized authored standees are reduced once before core/mip generation.
	// The original source remains SpriteManager-owned; this bounded render copy
	// follows the same region ownership and eviction key as its derived caches.
	standeeRenderSourceCache map[standeeCoreKey]*ebiten.Image
	// Stable prefixed names used by standeeCoreKey. Constructing "mob:"+key,
	// "npc:"+key, etc. for every visible object every frame showed up as
	// allocator churn; the identity set is tiny and immutable after load.
	standeeKeyNames map[standeeKeyNameParts]string
	// Mob standee key names whose core uses the silhouette-edge colour.
	standeeEdgeCores map[string]bool
	// Standee mip chains are immutable, normalized copies of immutable sprite
	// frames. Adjacent levels are blended by the trilinear shader so Ebitengine's
	// integer mip selection cannot make a whole token flash sharp/soft at range.
	standeeMipCache        map[standeeMipKey]*mipChain
	crystalShimmerShader   *ebiten.Shader
	auraCurtainShader      *ebiten.Shader
	telegraphFX            telegraphRenderer
	groundFX               groundRenderer
	castOverlay            castOverlayRenderer
	auraCurtainWarmed      bool
	auraCurtainCoverage    bool
	auraCurtainOpts        ebiten.DrawTrianglesShaderOptions
	auraCurtainPhase       [1]float32
	auraCurtainVerts       []ebiten.Vertex
	auraCurtainIndices     []uint32
	auraCurtainEdges       []auraCurtainEdge
	combatAura             combatAuraScratch
	auraSceneDepths        []float64
	standeeTrilinearShader *ebiten.Shader
	standeeTrilinearOpts   ebiten.DrawTrianglesShaderOptions
	standeeVolumeShader    *ebiten.Shader
	standeeVolumeOpts      ebiten.DrawTrianglesShaderOptions
	standeeSheetShader     *ebiten.Shader
	standeeSheetOpts       ebiten.DrawTrianglesShaderOptions
	standeeSheets          map[standeeCoreKey]*standeeSheet
	// Released allocations waiting for their bounded per-Update disposal.
	mapRenderReleases []*ebiten.Image
	// Worker-side loading limits, switched by applyLoadingPace.
	decodeGate, standeeGate *graphics.WorkerGate
	// Reusable vertex/index buffers for batched standee surface draws.
	standeeVerts []ebiten.Vertex
	standeeIdx   []uint16
	// Thick standee slabs can exceed uint16 when a close full-screen face has
	// many core shells. The material shader batches the whole slab with 32-bit
	// indices instead of splitting every surface into a separate draw command.
	standeeMaterialIdx []uint32
	// Reusable slab-surface buffers: every plane of a cross drawn whole stays
	// live for the interleaved arm draw.
	standeeSurfaces []standeeSurface
	// standeeEndWallScratch holds the end walls one slab draws.
	standeeEndWallScratch []standeeEndWall
	// standeeLayers take a fading slab with end walls before its one fade
	// (drawStandeeFadeLayer) or a crossed plane's two readings before their
	// mix (drawStandeeFlipBlend); standeeLayerRaster projects into them under
	// Panini; standeeFlipSurfaces holds the mirrored reading's surfaces.
	standeeLayers          [standeeLayerSlots]*ebiten.Image
	standeeLayerRaster     paniniRasterizer
	standeeFlipSurfaces    []standeeSurface
	standeeFlipBlendShader *ebiten.Shader
	standeeFlipBlendOpts   ebiten.DrawRectShaderOptions
	// crossReadings holds the reading each crossed plane shows
	// (crossPlaneReading); crossArmPlaces the order the arms of each cross
	// last painted in, by its centre (crossArmPaintOrder).
	crossReadings  crossMemory[crossPlaneID, crossReading]
	crossArmPlaces crossMemory[[2]float64, crossArmPlace]
	// One surface buffer per further plane of a cross drawn whole.
	standeeSurfacesMore [maxCrossPlanes - 1][]standeeSurface
	crossedGeometry     crossedFrameGeometry
	hoverHalo           hoverHaloPass
	goldSpriteShader    *ebiten.Shader
	goldSprites         map[*ebiten.Image][]goldSprite // shaded copies per source frame
	goldBySprite        map[string]float32             // spriteGoldStrength's table
	goldBySpriteOf      *monster.MonsterYAMLConfig     // the catalog goldBySprite was built from
	goldLook            *goldLookPack                  // graphics.gold_reflection's look, packed once
	treeSpatial         renderSpatialIndex
	propSpatial         renderSpatialIndex
	loadDiagnostics     renderLoadDiagnostics

	// Per-frame draw counters surfaced in the FPS overlay (perf diagnostics).
	statTreesDrawn      int
	statStandeeCalls    int
	statStandeeVertices int
	statAuraTiles       int
	// Per-frame sprite-pass sub-phase timings (ms) for the perf overlay.
	statFloorMs   float64
	statWallsMs   float64
	statSpritesMs float64
	// Wall-torch corners for the current map (flag wall_torches), rebuilt on
	// world change alongside the other per-map caches.
	wallTorches     []wallTorchPoint
	wallTorchModels wallTorchModelSet
	// teleporterTiles caches every teleporter tile on the current map (+ its glow
	// colour), collected during precomputeFloorColorCache's per-map tile scan so
	// prepareGroundFields does not rescan the world each frame.
	teleporterTiles []teleporterTileFx
	// Eased facing of scenery tokens (they slowly turn toward the camera),
	// keyed by tile - environment sprites have no entity struct to carry it.
	standeeEnvYaw map[[2]int]standeeEnvYawState
	// Same for animated NPC tokens (people turn to face the party; static
	// objects keep the showcase spin instead). NPC pointers are stable.
	standeeNPCYaw map[*character.NPC]standeeEnvYawState
	// standeeWallOcclusion is scoped to the current standee draw. Wall-mounted
	// tokens identify their exact backing wall plane, while doors use only a
	// small seam allowance. Normal standees keep its zero value.
	standeeWallOcclusion standeeWallOcclusion
	// Transparent environment sprite cache for performance
	transparentSpritesCache []TransparentSpriteData // Cached list of transparent sprites
	// treeTilesCache lists every tree tile (one entry per tile) for the
	// crossed-standee billboard mode (config.Graphics.TreesAsBillboards). Built
	// alongside transparentSpritesCache; unused in the per-column tree mode.
	treeTilesCache []TransparentSpriteData
	// Shared by cached standees and per-column ray hits; rebuilt with the map.
	environmentSpriteNames map[[3]int]string
	// mapRenderTileTypes is the unique authored tile inventory discovered by the
	// same map scan that builds the sprite caches. The map-resource prewarmer uses
	// it instead of rescanning the world or maintaining a parallel asset list.
	mapRenderTileTypes              []world.TileType3D
	processedSpriteOrigins          map[*ebiten.Image]processedSpriteKey
	animFrameOrigins                map[*ebiten.Image]*ebiten.Image
	mapRenderRegistry               *renderResourceRegistry
	mapRenderGeneration             uint64
	mapRenderResourcePrewarmPending bool
	mapRenderResourcePrewarmMapKeys []string
	mapRenderResourcePrewarmActive  *mapRenderPrewarmTask
	mapRenderResidentMapKeys        []string
	residencyWorld                  *world.World3D // world the residency was inventoried for
	mapRenderResourcesByMap         map[string]*mapRenderRegionResources
	mapRenderUploadQueue            []mapRenderUpload
	mapRenderUploadQueued           map[*ebiten.Image]struct{}
	mapRenderShaderWarmTasks        []*mapRenderPrewarmTask
	mapRenderLastCameraX            float64
	mapRenderLastCameraY            float64
	mapRenderLastCameraValid        bool
	// lazySpriteCPUPixels holds the decoded pixels of resources lazily loaded
	// during the current world pass, keyed by their root images (plus bounded
	// standee copies), so same-frame derived builders skip ReadPixels. Cleared
	// when the pass ends - lifetime is one Draw, RAM cost one cold viewport.
	// Streamed loads land here from Update and wait for the next pass; a
	// residency reset drops them with the images they belong to.
	lazySpriteCPUPixels map[*ebiten.Image]*image.RGBA
	// Cached tile light sources (world-space)
	tileLightCache []LightSource
	// Active light sources for current frame (world-space)
	activeLights []LightSource
	// Short-lived solitary motes emitted by actual forest/highland tree tiles at
	// night. They are visual-only renderer state and reset on every map switch.
	nightMotes          []nightMote
	nightMoteNextByTree map[nightMoteTreeID]int64
	nightMoteScanTick   int64
	nightMoteLastTick   int64
	nightMoteDraws      []nightMoteDraw
	nightMoteCandidates []nightMoteCandidate
	nightMoteActive     map[nightMoteTreeID]int
	nightMoteSeen       map[nightMoteTreeID]struct{}
	// Precomputed ray direction cache for performance
	rayDirectionsX []float64 // Cached cos values for rays
	rayDirectionsY []float64 // Cached sin values for rays
	// Camera-plane basis used to build ray-boundary directions for minified
	// textured walls. Set alongside rayDirections every frame; keeping it here
	// avoids recalculating sin/cos/tan once per rendered wall column.
	rayDirX, rayDirY     float64
	rayPlaneX, rayPlaneY float64
	// Per-ray result storage, pre-allocated to avoid both hit-slice allocation
	// and boxing MultiRaycastHit into an interface on every ray. Each worker
	// writes to a disjoint slot; RenderRaycastInto keeps only a pointer to it.
	rayHitResults []MultiRaycastHit
	// Sprite cache for brightness-adjusted alpha variants. The composite key
	// avoids a per-frame fmt.Sprintf allocation that showed up in the hot draw
	// path (one call per visible transparent sprite per frame).
	processedSpriteCache map[processedSpriteKey]*ebiten.Image
	// Per-sprite 1px column SubImages for near sprite-textured wall slices -
	// SubImage allocates a new *ebiten.Image per call (one per wall column per
	// frame). Sprites come from the SpriteManager and live for the whole game.
	wallSliceColumns map[*ebiten.Image][]*ebiten.Image
	// Ripmap grids of the tileable wall textures, keyed by sprite - see
	// render_wall_mip.go for why walls need their own anisotropic levels.
	wallRipmaps      map[*ebiten.Image]*wallRipmap
	wallRipmapBytes  int64
	wallSliceVerts   [4]ebiten.Vertex
	wallSliceTriOpts ebiten.DrawTrianglesOptions
	// Minified opaque wall slices are independent screen columns, so slices
	// sharing a source can be submitted in one draw. This preserves the exact
	// per-column rectangle geometry while avoiding one DrawTriangles call per
	// ray on long distant walls.
	// Slot order (base, crossX, crossY) is the flush order - the crossover
	// levels of a slice mid-fade always land on top of its base level.
	wallMipBatches [wallMipBatchSlots]wallMipBatch
	// Per-sprite animation-frame SubImages (see selectAnimatedSpriteFrame),
	// same per-frame SubImage churn for animated NPC sheets.
	animFrameCache map[*ebiten.Image][]*ebiten.Image
	// Reusable buffer for tree hits to avoid allocation per frame
	treeHits []treeHitData
	// Unified sprite buffer for sorted rendering of all sprite types
	monsterPick    monsterPickFrame
	hover          worldHover // the one object rimmed this frame (selectWorldHover)
	unifiedSprites []UnifiedSpriteRenderData
	// The painter sort's keys, and the list it reorders into: the collected
	// list and this one swap roles every frame.
	spritePaintKeys []spritePaintKey
	sortedSprites   []UnifiedSpriteRenderData
	// Scenery props drawn this frame, for paintMonstersOverSceneryProps.
	sceneryPropFronts []sceneryPropFront
	zoneVisuals       []zoneVisual
	// Reused draw options for glow quads (bubbles, projectile/arrow/slash glows).
	// Thousands of glow draws per frame would otherwise allocate one options
	// struct each; reset-and-reuse keeps the hot path allocation-free. Safe
	// because rendering is single-threaded and DrawImage reads it synchronously.
	glowOpts ebiten.DrawImageOptions
	// Unique melee ribbons reuse the standee vertex/index scratch buffers and
	// this options value. Those effects can emit several ribbons per frame, so
	// reusing the geometry and options avoids transient GC churn.
	weaponRibbonShader   *ebiten.Shader
	impactMaterialShader *ebiten.Shader
	weaponOrbShader      *ebiten.Shader
	spellBodyShader      *ebiten.Shader
	zonePlumeShader      *ebiten.Shader
	// firePlumeOpts draws every fire plume; firePlumeShape backs its
	// BurnShape uniform (burningShape).
	firePlumeOpts        ebiten.DrawTrianglesShaderOptions
	firePlumeShape       [40]float32
	fireNoise            *ebiten.Image
	weaponBodyShader     *ebiten.Shader
	relicMaterialShader  *ebiten.Shader
	relicMaterialOpts    ebiten.DrawTrianglesShaderOptions
	relicMaterialTime    [1]float32
	bubbleShader         *ebiten.Shader
	rangedFlameShader    *ebiten.Shader
	wardParticles        WardParticles
	fireflyShader        *ebiten.Shader
	weaponMaterialWarmed bool
	weaponMaterialState  weaponMaterialState
	weaponMaterialOpts   ebiten.DrawTrianglesShaderOptions
	weaponMaterialQuad   [4]ebiten.Vertex
	spellBoltShader      *ebiten.Shader
	spellBoltOpts        ebiten.DrawTrianglesShaderOptions
	spellBoltTime        [1]float32
	litVolumeFaces       []litVolumeFace
	litVolumePoints      []projectedVolumePoint
	litVolumeOrder       []volumeFaceOrder
	litVolumeLayer       *ebiten.Image
	volumeLayerView      image.Point
	volumeLayerExtent    [2]float64
	volumeQuad           [4]ebiten.Vertex
	volumeClearOpts      ebiten.DrawImageOptions
	volumeCompositeOpts  ebiten.DrawTrianglesOptions
	worldMesh            worldMeshRenderer
	weaponShardVertices  [3]ebiten.Vertex
	// softGlowImg is a radial-gradient (opaque centre -> transparent edge) white
	// texture for soft glows, halos and motion ribbons. Built lazily.
	softGlowImg *ebiten.Image
}

// NewRenderer creates a new renderer
func NewRenderer(game *MMGame) *Renderer {
	r := &Renderer{
		game:                     game,
		renderedSpritesThisFrame: make(map[[2]int]bool),
		processedSpriteCache:     make(map[processedSpriteKey]*ebiten.Image),
		nightMotes:               make([]nightMote, 0, game.config.Graphics.NightMotes.MaxActive),
	}
	r.precomputeFloorColorCache()
	// Create a 1x1 white image for DrawTriangles
	r.whiteImg = ebiten.NewImage(1, 1)
	r.whiteImg.Fill(color.White)
	_ = r.statusGlyphs.ensureShader()

	screenWidth := game.worldWidth()

	// Initialize transparent sprite cache
	r.buildTransparentSpriteCache()

	// Initialize ray direction cache
	rayWidth := game.config.Graphics.RaysPerScreenWidth
	numRays := (screenWidth + rayWidth - 1) / rayWidth // Round up to cover entire screen
	r.rayDirectionsX = make([]float64, numRays)
	r.rayDirectionsY = make([]float64, numRays)
	r.ensureRayHitBuffers(numRays)

	return r
}

// ensureRayHitBuffers (re)allocates the per-ray hit buffer array so each ray
// has its own backing slice. Workers write to disjoint indices, so no locks
// are needed. Initial capacity 8 covers typical hit counts; capacity grows
// once per ray if needed and is reused on subsequent frames.
func (r *Renderer) ensureRayHitBuffers(numRays int) {
	if len(r.rayHitResults) == numRays {
		return
	}
	r.rayHitResults = make([]MultiRaycastHit, numRays)
	for i := range r.rayHitResults {
		r.rayHitResults[i].Hits = make([]RaycastHit, 0, 8)
	}
}

// handleResize reallocates fixed-size rendering buffers when the viewport
// size changes (e.g. fullscreen toggle, window resize). Callers must also
// update the depth buffer + sky/ground images on MMGame - see
// MMGame.handleResize.
func (r *Renderer) handleResize(screenWidth, screenHeight int) {
	if screenWidth <= 0 || screenHeight <= 0 {
		return
	}
	if r.litVolumeLayer != nil {
		r.resizeVolumeLayer(image.Pt(screenWidth, screenHeight))
	}

	rayWidth := r.game.config.Graphics.RaysPerScreenWidth
	if rayWidth <= 0 {
		rayWidth = 1
	}
	numRays := (screenWidth + rayWidth - 1) / rayWidth
	if numRays <= 0 {
		numRays = 1
	}
	r.rayDirectionsX = make([]float64, numRays)
	r.rayDirectionsY = make([]float64, numRays)
	r.ensureRayHitBuffers(numRays)
}

// buildTransparentSpriteCache scans the world once to cache all transparent environment sprites
func (r *Renderer) buildTransparentSpriteCache() {
	r.environmentSpriteNames = nil
	r.treeSpatial = renderSpatialIndex{}
	r.propSpatial = renderSpatialIndex{}
	// A physical world switch is a real render-resource boundary. Generated
	// standee cores/mips from the old world cannot become visible again until a
	// later map load, so release that residency before inventorying the new map.
	// A rebuild on the same world (a save load, changed tiles) keeps it: the
	// party will see those resources again.
	if current := r.game.GetCurrentWorld(); current != r.residencyWorld {
		r.resetMapRenderResourceResidency()
		r.processedSpriteCache = make(map[processedSpriteKey]*ebiten.Image)
		r.residencyWorld = current
	}

	if world.GlobalTileManager == nil || r.game.GetCurrentWorld() == nil {
		r.transparentSpritesCache = nil
		r.treeTilesCache = nil
		r.mapRenderTileTypes = nil
		r.mapRenderResourcePrewarmPending = false
		r.mapRenderResourcePrewarmMapKeys = nil
		r.tileLightCache = nil
		r.resetNightMotes()
		r.clearCanopyShadeCache()
		return
	}

	var cache []TransparentSpriteData
	var treeCache []TransparentSpriteData
	var lights []LightSource
	tileTypes := make([]world.TileType3D, 0, 32)
	seenTileTypes := make(map[world.TileType3D]struct{}, 32)
	worldWidth := r.game.GetCurrentWorld().Width
	worldHeight := r.game.GetCurrentWorld().Height
	tileSize := float64(r.game.config.GetTileSize())

	// Scan world once to find all transparent environment sprites
	for tileY := 0; tileY < worldHeight; tileY++ {
		for tileX := 0; tileX < worldWidth; tileX++ {
			// Calculate tile center world coordinates
			worldX, worldY := TileCenterFromTile(tileX, tileY, tileSize)

			// Get tile type at this position
			tileType := r.game.GetCurrentWorld().GetTileAt(worldX, worldY)
			if _, seen := seenTileTypes[tileType]; !seen {
				seenTileTypes[tileType] = struct{}{}
				tileTypes = append(tileTypes, tileType)
			}

			if tileData := world.GlobalTileManager.GetTileData(tileType); tileData != nil && tileData.Light != nil && tileData.Light.Enabled {
				radius := tileData.Light.RadiusTiles * tileSize
				intensity := tileData.Light.Intensity
				if radius > 0 && intensity > 0 {
					light := LightSource{
						X:         worldX,
						Y:         worldY,
						Radius:    radius,
						Intensity: intensity,
					}
					if isFireflySwarmTile(tileType) {
						light.Seed = fireflySwarmSeed(tileX, tileY)
						light.Firefly = true
					}
					lights = append(lights, light)
				}
			}

			// Crossed tiles: cache one entry per tile for the crossed sprite pass.
			if config.IsCrossedRenderType(world.GlobalTileManager.GetRenderType(tileType)) {
				spriteName := r.selectEnvironmentSpriteName(tileType, tileX, tileY)
				palette, emitsNightMotes := nightMotePaletteForConfig(world.GlobalTileManager.GetTileData(tileType))
				treeCache = append(treeCache, TransparentSpriteData{
					tileX: tileX, tileY: tileY, worldX: worldX, worldY: worldY,
					tileType: tileType, spriteName: spriteName,
					nightMotePalette: palette, emitsNightMotes: emitsNightMotes,
				})
			}

			// Check if it's a transparent environment sprite (trees are rendered separately via raycasting).
			// Landmark tiles (e.g. the city fountain) share this sprite pass - they're
			// drawn as a tall crossed standee in drawEnvironmentSprite.
			if rt := world.GlobalTileManager.GetRenderType(tileType); (rt == config.TileRenderStandee || rt == config.TileRenderLandmarkStandee) &&
				world.GlobalTileManager.IsTransparent(tileType) {

				// Pick a stable variant now; load/process the image lazily in Draw.
				spriteName := r.selectEnvironmentSpriteName(tileType, tileX, tileY)
				if spriteName == "" {
					continue // Skip tiles without sprites
				}

				cache = append(cache, TransparentSpriteData{
					tileX:      tileX,
					tileY:      tileY,
					worldX:     worldX,
					worldY:     worldY,
					tileType:   tileType,
					spriteName: spriteName,
				})
			}
		}
	}

	r.linkPanels(treeCache)
	r.transparentSpritesCache = cache
	r.treeTilesCache = treeCache
	r.treeSpatial.rebuild(treeCache, tileSize)
	r.propSpatial.rebuild(cache, tileSize)
	r.mapRenderTileTypes = tileTypes
	r.tileLightCache = lights
	r.resetNightMotes()
	// Defer heavyweight PNG decode/mip/upload work until the game has actually
	// entered play. GameLoop.Update consumes this once after map load/switch.
	r.scheduleMapRenderResourcePrewarm(currentMapKey())
	r.buildCanopyShadeCache()
	r.buildWallTorches()
	r.reserveUnifiedSpriteCapacity()
}

// reserveUnifiedSpriteCapacity sizes the per-frame collector from the current
// map's authored/runtime population. Without this, the first walk into a dense
// tree corridor repeatedly grows the slice while later passes reuse it.
func (r *Renderer) reserveUnifiedSpriteCapacity() {
	currentWorld := r.game.GetCurrentWorld()
	if currentWorld == nil {
		r.unifiedSprites, r.sortedSprites, r.spritePaintKeys = nil, nil, nil
		return
	}
	// A crossed tree normally contributes one entry. Near another standee it
	// can expand to four arm entries so painter order can interleave them.
	needed := len(r.transparentSpritesCache) + 4*len(r.treeTilesCache) +
		len(currentWorld.Monsters) + len(r.game.groundContainers) + len(r.wallTorches)
	for _, npc := range currentWorld.NPCs {
		if npc == nil {
			continue
		}
		if npc.GridSpanTiles >= 2 && r.game.config.Graphics.Standee.Enabled {
			needed += npc.GridSpanTiles
		} else {
			needed++
		}
	}
	if cap(r.unifiedSprites) < needed {
		r.unifiedSprites = make([]UnifiedSpriteRenderData, 0, needed)
		return
	}
	r.unifiedSprites = r.unifiedSprites[:0]
}

func (r *Renderer) selectEnvironmentSpriteName(tileType world.TileType3D, tileX, tileY int) string {
	key := [3]int{int(tileType), tileX, tileY}
	if name, ok := r.environmentSpriteNames[key]; ok {
		return name
	}
	name := r.resolveEnvironmentSpriteName(tileType, tileX, tileY)
	if r.environmentSpriteNames == nil {
		r.environmentSpriteNames = make(map[[3]int]string)
	}
	r.environmentSpriteNames[key] = name
	return name
}

func (r *Renderer) resolveEnvironmentSpriteName(tileType world.TileType3D, tileX, tileY int) string {
	if world.GlobalTileManager == nil {
		return ""
	}
	baseName := world.GlobalTileManager.GetSprite(tileType)
	if data := world.GlobalTileManager.GetTileData(tileType); data != nil && len(data.SpriteVariants) > 0 {
		return r.game.GetCurrentWorld().EnvironmentSprite(tileType, tileX, tileY)
	}
	if r.game.sprites == nil {
		return baseName
	}
	variants := r.game.sprites.GetSpriteVariants(baseName)
	if len(variants) == 0 {
		return baseName
	}
	index := tileX + tileY*31 + int(tileType)
	if index < 0 {
		index = -index
	}
	return variants[index%len(variants)]
}

func (r *Renderer) prefixedStandeeKeyName(prefix, name string) string {
	parts := standeeKeyNameParts{prefix: prefix, name: name}
	if cached := r.standeeKeyNames[parts]; cached != "" {
		return cached
	}
	if r.standeeKeyNames == nil {
		r.standeeKeyNames = make(map[standeeKeyNameParts]string)
	}
	key := prefix + ":" + name
	r.standeeKeyNames[parts] = key
	return key
}

// computeNumRays derives the per-frame ray count from the configured screen
// width and ray width, ceil-divided so all pixels are covered, with safety
// guards against zero/negative config values.
func (r *Renderer) computeNumRays() int {
	rayWidth := r.game.config.Graphics.RaysPerScreenWidth
	if rayWidth <= 0 {
		rayWidth = 1
	}
	screenWidth := r.game.worldWidth()
	if screenWidth <= 0 {
		screenWidth = 800
	}
	numRays := (screenWidth + rayWidth - 1) / rayWidth
	if numRays <= 0 {
		numRays = 1
	}
	return numRays
}

// precomputeRayDirections calculates ray directions once per frame for performance
func (r *Renderer) precomputeRayDirections() {
	// Safety check: ensure ray direction cache is allocated
	if len(r.rayDirectionsX) == 0 || len(r.rayDirectionsY) == 0 {
		numRays := r.computeNumRays()
		r.rayDirectionsX = make([]float64, numRays)
		r.rayDirectionsY = make([]float64, numRays)
	}

	numRays := len(r.rayDirectionsX)
	if numRays <= 0 {
		return // Safety guard against zero-length cache
	}

	camAngle := r.game.camera.Angle
	fov := r.game.viewFOV()

	dirX := math.Cos(camAngle)
	dirY := math.Sin(camAngle)
	planeScale := math.Tan(fov / 2)
	planeX := -dirY * planeScale
	planeY := dirX * planeScale
	r.rayDirX, r.rayDirY = dirX, dirY
	r.rayPlaneX, r.rayPlaneY = planeX, planeY

	for i := 0; i < numRays; i++ {
		// Use the camera plane for ray directions so walls/floor/sprites align.
		cameraX := 2*(float64(i)+0.5)/float64(numRays) - 1
		r.rayDirectionsX[i] = dirX + planeX*cameraX
		r.rayDirectionsY[i] = dirY + planeY*cameraX
	}
}

// sharedDrawOpts returns the renderer's reusable DrawImageOptions, fully reset.
// Wall slices, trees and billboards draw hundreds of times per frame; a fresh
// options struct per draw was pure allocator churn. Callers must finish their
// DrawImage before any other code path grabs the shared struct.
func (r *Renderer) sharedDrawOpts() *ebiten.DrawImageOptions {
	o := &r.spriteOpts
	o.GeoM.Reset()
	o.ColorScale.Reset()
	o.Blend = ebiten.Blend{}        // zero value = source-over
	o.Filter = ebiten.FilterNearest // sites opt into linear for minification
	return o
}

func (r *Renderer) updateActiveLights() {
	r.activeLights = r.activeLights[:0]

	// Cache the current map's ambient level for this frame: every brightness
	// path multiplies by it, making dark maps (low ambient_light) genuinely
	// dark until a torch / spell glow lifts them. Flows into the floor shader's
	// Ambient uniform and every CPU brightness path via mapAmbient().
	r.ambientLight = 1.0
	if r.game.dayNightOutdoor {
		// Day/night maps light STRICTLY by the day/night clock (day_light noon
		// -> night_light midnight); their authored ambient_light (an interior
		// darkening knob) is ignored so the cycle alone sets brightness.
		r.ambientLight = r.game.dayNightLightScaleNow()
	} else if world.GlobalWorldManager != nil {
		if mc := world.GlobalWorldManager.GetCurrentMapConfig(); mc != nil && mc.AmbientLight > 0 {
			r.ambientLight = mc.AmbientLight
		}
	}

	camX := r.game.camera.X
	camY := r.game.camera.Y
	viewDist := r.game.camera.ViewDist

	for _, light := range r.tileLightCache {
		radius := light.Radius
		if radius <= 0 || light.Intensity <= 0 {
			continue
		}
		maxDist := viewDist + radius
		dx := light.X - camX
		dy := light.Y - camY
		if dx*dx+dy*dy <= maxDist*maxDist {
			if light.Firefly {
				light.Intensity *= fireflySwarmFlicker(light.Seed, r.game.worldSeconds())
			}
			r.activeLights = append(r.activeLights, light)
		}
	}

	if world := r.game.GetCurrentWorld(); world != nil {
		for _, mon := range world.Monsters {
			if !mon.IsAlive() {
				continue
			}
			if mon.LightRadius <= 0 || mon.LightIntensity <= 0 {
				continue
			}
			maxDist := viewDist + mon.LightRadius
			dx := mon.X - camX
			dy := mon.Y - camY
			if dx*dx+dy*dy <= maxDist*maxDist {
				r.activeLights = append(r.activeLights, LightSource{
					X:         mon.X,
					Y:         mon.Y,
					Radius:    mon.LightRadius,
					Intensity: mon.LightIntensity,
				})
			}
		}
	}

	r.collectPropLights()

	if r.game.torchLightActive && r.game.torchLightRadius > 0 {
		// torchLightRadius is stored in TILES (TorchLightRadiusTiles); light
		// sources work in world units - without the conversion the torch lit a
		// 4-PIXEL circle (invisible; unnoticed until dark maps existed).
		r.activeLights = append(r.activeLights, LightSource{
			X:         camX,
			Y:         camY,
			Radius:    r.game.torchLightRadius * float64(r.game.config.GetTileSize()),
			Intensity: 1.0, // restores full daylight at the player; capped at 1 everywhere
		})
	}

	// Spell projectiles and thrown flasks glow in flight: the floor shader
	// pools light under them (and calculateBrightnessWithTorchLight lifts
	// nearby sprites), so a fireball lights its way down a dark corridor.
	tile := float64(r.game.config.GetTileSize())
	radius := tile * 2.2
	glow := func(x, y float64) {
		dx, dy := x-camX, y-camY
		if maxDist := viewDist + radius; dx*dx+dy*dy <= maxDist*maxDist {
			r.activeLights = append(r.activeLights, LightSource{X: x, Y: y, Radius: radius, Intensity: 0.45})
		}
	}
	for i := range r.game.magicProjectiles {
		if p := &r.game.magicProjectiles[i]; p.Active {
			glow(p.X, p.Y)
		}
	}
	for i := range r.game.flasks {
		if f := &r.game.flasks[i]; f.Active {
			glow(f.X, f.Y)
		}
	}

	// Impact flashes fade out with their remaining life.
	for _, il := range r.game.impactLights {
		if il.MaxLife <= 0 {
			continue
		}
		f := float64(il.Life) / float64(il.MaxLife)
		r.activeLights = append(r.activeLights, LightSource{
			X: il.X, Y: il.Y, Radius: il.Radius, Intensity: il.Intensity * f,
		})
	}

	// Wall torches: flickering corner lights (map flag wall_torches).
	torches := r.game.config.Graphics.WallTorches
	torchRadius := torches.LightRadiusTiles * tile
	for _, tp := range r.wallTorches {
		dx := tp.X - camX
		dy := tp.Y - camY
		if maxDist := viewDist + torchRadius; dx*dx+dy*dy > maxDist*maxDist {
			continue
		}
		r.activeLights = append(r.activeLights, LightSource{
			X: tp.X, Y: tp.Y, Radius: torchRadius,
			Intensity: torches.LightIntensity * wallTorchFlicker(tp.seed, r.game.worldSeconds()),
		})
	}

	r.collectFireHeat(tile)

	// The floor shader takes at most maxFloorShaderLights; with torch-lined
	// halls the list can exceed that, and blind truncation would drop the
	// NEAREST lights as easily as the farthest. Keep the closest ones first.
	if len(r.activeLights) > maxFloorShaderLights {
		slices.SortFunc(r.activeLights, func(a, b LightSource) int {
			da := (a.X-camX)*(a.X-camX) + (a.Y-camY)*(a.Y-camY)
			db := (b.X-camX)*(b.X-camX) + (b.Y-camY)*(b.Y-camY)
			return cmp.Compare(da, db)
		})
	}
}

func (r *Renderer) applyLocalLight(brightness float64, sourceX, sourceY, worldX, worldY, radius, intensity float64) float64 {
	if radius <= 0 || intensity <= 0 {
		return brightness
	}
	// Squared-distance reject before the sqrt: most lights are out of range.
	dx := worldX - sourceX
	dy := worldY - sourceY
	distSq := dx*dx + dy*dy
	if distSq > radius*radius {
		return brightness
	}
	falloff := 1.0 - (math.Sqrt(distSq) / radius)
	brightness += intensity * falloff
	if brightness > 1.0 {
		brightness = 1.0
	}
	return brightness
}

// calculateBrightnessWithTorchLight calculates brightness with torch light effects
func (r *Renderer) calculateBrightnessWithTorchLight(worldX, worldY, distance float64) float64 {
	// Base brightness: distance falloff scaled by the map's ambient level
	// (dark maps stay dark until a light source lifts them).
	brightness := 1.0 - (distance / r.game.camera.ViewDist)
	if brightness < r.game.config.Graphics.BrightnessMin {
		brightness = r.game.config.Graphics.BrightnessMin
	}
	brightness *= r.localAmbientAt(worldX, worldY)

	for _, light := range r.activeLights {
		brightness = r.applyLocalLight(brightness, light.X, light.Y, worldX, worldY, light.Radius, light.Intensity)
		if brightness == 1.0 {
			break // clamp ceiling reached: every further light returns 1.0 unchanged
		}
	}

	return brightness
}

// wallPointBrightness lights one raycast-column surface (wall slice, tree,
// raycast env sprite): it reconstructs the column's world point from the
// cached ray direction (point = cam + ray-distance, the rays are built as
// dir + plane-s so the ray parameter IS the perpendicular distance) and runs
// the full light-aware brightness. Without this, dark maps would have lit
// floors and pitch-black walls - the torch must land on walls too.
func (r *Renderer) wallPointBrightness(screenX int, distance float64) float64 {
	n := len(r.rayDirectionsX)
	if n == 0 {
		return r.calculateBrightnessWithTorchLight(r.game.camera.X, r.game.camera.Y, distance)
	}
	idx := screenX * n / r.game.worldWidth()
	if idx < 0 {
		idx = 0
	} else if idx >= n {
		idx = n - 1
	}
	wx := r.game.camera.X + r.rayDirectionsX[idx]*distance
	wy := r.game.camera.Y + r.rayDirectionsY[idx]*distance
	return r.calculateBrightnessWithTorchLight(wx, wy, distance)
}

// applyTreeDepthShading adds extra depth contrast for tree-like sprites.
func (r *Renderer) applyTreeDepthShading(brightness, distance float64) float64 {
	viewDist := r.game.camera.ViewDist
	if viewDist <= 0 {
		return brightness
	}

	depth := 1.0 - (distance / viewDist)
	if depth < 0 {
		depth = 0
	} else if depth > 1.0 {
		depth = 1.0
	}

	// Slightly brighten near trees and darken distant ones for added depth.
	brightness += (depth - 0.5) * 0.2 // +/-0.1

	if brightness < r.game.config.Graphics.BrightnessMin {
		brightness = r.game.config.Graphics.BrightnessMin
	}
	if brightness > 1.0 {
		brightness = 1.0
	}
	return brightness
}

// floorColorAt is a tile's precomputed floor colour; zero off the cached world
// or before the first build.
func (r *Renderer) floorColorAt(x, y int) color.RGBA {
	w := r.floorColorWidth
	if x < 0 || y < 0 || x >= w || y*w+x >= len(r.floorColorCache) {
		return color.RGBA{}
	}
	return r.floorColorCache[y*w+x]
}

// precomputeFloorColorCache precalculates the floor color for every tile in the world
func (r *Renderer) precomputeFloorColorCache() {
	r.combatAura.valid = false
	r.combatAura.world = nil
	r.game.world.RebuildInheritedFloors()
	r.loadCurrentMapFloorTextures()

	// Get map-specific default floor color
	var defaultFloorColor [3]int
	if world.GlobalWorldManager != nil {
		if mapConfig := world.GlobalWorldManager.GetCurrentMapConfig(); mapConfig != nil {
			defaultFloorColor = mapConfig.DefaultFloorColor
		} else {
			defaultFloorColor = [3]int{60, 180, 60} // Fallback green
		}
	} else {
		defaultFloorColor = [3]int{60, 180, 60} // Fallback green
	}

	defaultMapFloor := color.RGBA{uint8(defaultFloorColor[0]), uint8(defaultFloorColor[1]), uint8(defaultFloorColor[2]), 255}
	// The unified world blends several maps: each tile's default floor color
	// comes from ITS region's config, not the party's current one.
	defaultFloorAt := func(tx, ty int) color.RGBA {
		if r.game.openWorldActive() {
			if mc := world.GlobalWorldManager.MapConfigAtTile(tx, ty); mc != nil {
				return color.RGBA{uint8(mc.DefaultFloorColor[0]), uint8(mc.DefaultFloorColor[1]), uint8(mc.DefaultFloorColor[2]), 255}
			}
		}
		return defaultMapFloor
	}
	w := r.game.GetCurrentWorld()
	worldWidth, worldHeight := w.Width, w.Height
	cache := make([]color.RGBA, worldWidth*worldHeight)

	// The colour each tile casts on the floor around it; zero alpha = none.
	// Without a tile manager no tile casts one.
	nearColor := make([]color.RGBA, worldWidth*worldHeight)
	if tm := world.GlobalTileManager; tm != nil {
		for tileY := 0; tileY < worldHeight; tileY++ {
			for tileX := 0; tileX < worldWidth; tileX++ {
				if rgb, ok := tm.FloorNearColor(w.GetTileAtGrid(tileX, tileY)); ok {
					nearColor[tileY*worldWidth+tileX] = color.RGBA{uint8(rgb[0]), uint8(rgb[1]), uint8(rgb[2]), 255}
				}
			}
		}
	}

	// For each floor tile, check neighbors and determine color
	var teleporterTiles []teleporterTileFx
	for tileY := 0; tileY < worldHeight; tileY++ {
		for tileX := 0; tileX < worldWidth; tileX++ {
			currentTile := w.GetTileAtGrid(tileX, tileY)

			baseColor := defaultFloorAt(tileX, tileY)
			var tileData *config.TileData
			if world.GlobalTileManager != nil {
				tileData = world.GlobalTileManager.GetTileData(currentTile)
			}
			// Markers and objects that inherit a floor use the dominant surrounding
			// floor as their base. Only explicit marker inheritance also receives
			// floor-near effects below; ordinary props should match that floor exactly.
			inheritsFloor := tileData.InheritsNeighbourFloor()
			markerInherit := tileData != nil && tileData.InheritFloor
			if inheritsFloor {
				if inherited := r.inheritedFloorColor(tileX, tileY, currentTile); inherited != ([3]int{0, 0, 0}) {
					baseColor = color.RGBA{uint8(inherited[0]), uint8(inherited[1]), uint8(inherited[2]), 255}
				}
			}
			if tileData != nil && strings.EqualFold(tileData.Type, "teleporter") {
				teleporterTiles = append(teleporterTiles, teleporterTileFx{tx: tileX, ty: tileY, color: tileData.FloorColor})
			}
			// Only use tile-specific floor colors for non-empty, non-inheriting tiles.
			if currentTile != world.TileEmpty && !inheritsFloor && tileData != nil {
				if colorConfig := tileData.FloorColor; colorConfig != [3]int{0, 0, 0} {
					baseColor = color.RGBA{uint8(colorConfig[0]), uint8(colorConfig[1]), uint8(colorConfig[2]), 255}
				}
			}
			// For TileEmpty, keep using defaultMapFloor (map-specific color).

			// The first neighbour (row by row) that casts a floor colour.
			var nearTileColor color.RGBA
			for ny := tileY - 1; ny <= tileY+1 && nearTileColor.A == 0; ny++ {
				for nx := tileX - 1; nx <= tileX+1 && nearTileColor.A == 0; nx++ {
					if nx >= 0 && nx < worldWidth && ny >= 0 && ny < worldHeight {
						nearTileColor = nearColor[ny*worldWidth+nx]
					}
				}
			}

			clr := baseColor
			// Apply nearby tile effect to empty '.' tiles and explicit marker tiles.
			// Generic objects inherit the real surrounding floor without its tint.
			if nearTileColor.A != 0 && (currentTile == world.TileEmpty || markerInherit) {
				clr = nearTileColor
			}
			cache[tileY*worldWidth+tileX] = clr
		}
	}

	// The spawn tile and teleporters now inherit the biome floor (inherit_floor)
	// - no coloured-square override here. Their colour shows as a decoration
	// drawn over the floor (spawn border / teleporter glow). Cache the teleporter
	// tiles found during this per-map scan so the glow pass doesn't rescan.
	r.teleporterTiles = teleporterTiles

	r.floorColorCache, r.floorColorWidth = cache, worldWidth
	// The asynchronous atlas commit publishes material maps with its matching
	// group indices. Building against the previous atlas here is wasted work.
	if r.floorPreparation == nil {
		r.buildFloorColorMap(worldWidth, worldHeight)
	}
}

// defaultFloorTextureGroup is the biome floor group used for any tile that
// doesn't name its own group - see floorTextureGroupForTile.
const defaultFloorTextureGroup = "default"

// floorTextureGroupForTile returns the floor-texture group name for a tile.
// Resolve authored and inherited ground before adding any shoreline layer.
func (r *Renderer) floorTextureGroupForTile(tileX, tileY int, tileType world.TileType3D) string {
	if world.GlobalTileManager == nil {
		return ""
	}
	tileData := world.GlobalTileManager.GetTileData(tileType)
	if tileData == nil {
		return ""
	}
	group := tileData.FloorTextureGroup
	if group == "" {
		if world.GlobalTileManager.InheritsFloor(tileType) {
			group = r.inheritedFloorTextureGroup(tileX, tileY, tileType)
			if group == "" {
				group = defaultFloorTextureGroup
			}
		} else if tileData.FloorColor != ([3]int{0, 0, 0}) {
			// No group + a set floor_color means the color IS the look
			// (trap, etc.) - leave it untextured.
			return ""
		} else {
			group = defaultFloorTextureGroup
		}
	}

	return group
}

func (r *Renderer) inheritedFloorTextureGroup(tileX, tileY int, tileType world.TileType3D) string {
	data := r.inheritedFloorTileData(tileX, tileY, tileType)
	if data == nil {
		return ""
	}
	return data.FloorTextureGroup
}

func (r *Renderer) inheritedFloorColor(tileX, tileY int, tileType world.TileType3D) [3]int {
	data := r.inheritedFloorTileData(tileX, tileY, tileType)
	if data == nil {
		return [3]int{0, 0, 0}
	}
	return data.FloorColor
}

// inheritedFloorTileData picks the floor an inherited marker or object blends
// into, using the same weighted dominant-neighbour vote as under-entity floors.
// This makes a prop in a multi-floor room take that room's dominant floor, not
// an arbitrary first neighbour.
func (r *Renderer) inheritedFloorTileData(tileX, tileY int, tileType world.TileType3D) *config.TileData {
	if r.game == nil || r.game.world == nil || world.GlobalTileManager == nil {
		return nil
	}
	t, ok := r.game.world.InheritedFloorAt(tileX, tileY)
	if !ok {
		return nil
	}
	return world.GlobalTileManager.GetTileData(t)
}

func stableFloorTextureIndex(tileX, tileY, tileType, count int) int {
	if count <= 1 {
		return 0
	}
	hash := uint32(tileX)*73856093 ^ uint32(tileY)*19349663 ^ uint32(tileType)*83492791
	// Avalanche the low bits before modulo: coordinate parity otherwise makes
	// two- and four-texture groups repeat in a checkerboard.
	hash ^= hash >> 16
	hash *= 0x7feb352d
	hash ^= hash >> 15
	hash *= 0x846ca68b
	hash ^= hash >> 16
	return int(hash % uint32(count))
}

func (r *Renderer) loadCurrentMapFloorTextures() {
	if world.GlobalWorldManager == nil {
		r.clearFloorAtlas()
		return
	}
	mapConfig := world.GlobalWorldManager.GetCurrentMapConfig()
	if mapConfig == nil {
		r.clearFloorAtlas()
		return
	}
	// Floor textures are biome-driven: every map of a biome shares the same
	// groups, so the atlas is cached per biome rather than per map file. The
	// unified world spans several biomes at once - its atlas combines them all
	// under "biome/group" keys (see floorTextureGroupKey).
	cacheKey := mapConfig.Biome
	groupSources := world.GlobalWorldManager.GetCurrentBiomeFloorTextureGroups()
	if r.game.openWorldActive() {
		cacheKey = world.OpenWorldKey
		groupSources = openWorldFloorTextureGroups()
	}
	if len(groupSources) == 0 {
		r.clearFloorAtlas()
		return
	}
	if cacheKey == r.floorTexturesKey && r.floorTexAtlas != nil {
		r.cancelFloorPreparation()
		return // same biome (or same combined set), atlas already built
	}
	if r.game.gameLoop != nil && r.game.gameLoop.loading != nil && r.game.appScreen == AppScreenInGame {
		r.startFloorPreparation(cacheKey, groupSources)
		return
	}
	textures, groups := prepareFloorTextureGroups(groupSources)

	r.buildFloorTexAtlas(textures)
	r.floorTexGroups = groups
	r.floorTexturesKey = cacheKey
}

func prepareFloorTextureGroups(groupSources map[string][]string) ([]floorTexture, map[string]floorTextureGroup) {
	groupNames := floorTextureGroupLoadOrder(groupSources)
	rawGroups := make(map[string][]floorTexture, len(groupNames))
	for _, name := range groupNames {
		texs := make([]floorTexture, 0, len(groupSources[name]))
		for _, texName := range groupSources[name] {
			tex, err := loadFloorTexture(texName)
			if err != nil {
				fmt.Printf("[FloorTextures] failed to load %q: %v\n", texName, err)
				continue
			}
			texs = append(texs, tex)
		}
		if len(texs) > 0 {
			rawGroups[name] = texs
		}
	}

	// Pick canonical dimensions from the first non-empty group; drop any
	// group containing a mismatched texture so we never leave black slots in
	// the atlas (every group is either fully present or fully absent).
	canonicalW, canonicalH := 0, 0
	for _, name := range groupNames {
		if texs := rawGroups[name]; len(texs) > 0 {
			canonicalW, canonicalH = texs[0].width, texs[0].height
			break
		}
	}
	textures := make([]floorTexture, 0)
	groups := make(map[string]floorTextureGroup)
	for _, name := range groupNames {
		texs := rawGroups[name]
		if len(texs) == 0 {
			continue
		}
		valid := true
		for _, t := range texs {
			if t.width != canonicalW || t.height != canonicalH {
				fmt.Printf("[FloorTextures] dropping group %q: %q is %dx%d, expected %dx%d\n",
					name, t.name, t.width, t.height, canonicalW, canonicalH)
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		start := len(textures)
		textures = append(textures, texs...)
		groups[name] = floorTextureGroup{start: start, count: len(texs)}
	}

	return textures, groups
}

// openWorldFloorTextureGroups combines every merged region's biome floor
// groups under namespaced "biome/group" keys for the unified world's atlas.
func openWorldFloorTextureGroups() map[string][]string {
	wm := world.GlobalWorldManager
	out := make(map[string][]string)
	seen := make(map[string]bool)
	for _, region := range wm.OpenWorldRegions {
		mc, ok := wm.MapConfigs[region.MapKey]
		if !ok || seen[mc.Biome] {
			continue
		}
		seen[mc.Biome] = true
		biome, ok := wm.Biomes[mc.Biome]
		if !ok {
			continue
		}
		for group, texs := range biome.FloorTextureGroups {
			out[floorTextureGroupKey(mc.Biome, group, true)] = texs
		}
	}
	return out
}

// floorTextureGroupKey is shared by atlas creation and material lookup. Callers
// resolving several groups in one cell can reuse the already resolved biome.
func floorTextureGroupKey(biome, group string, unified bool) string {
	if group == "" || !unified {
		return group
	}
	return biome + "/" + group
}

func (r *Renderer) clearFloorAtlas() {
	r.cancelFloorPreparation()
	r.floorTexAtlas = nil
	r.floorTexGroups = nil
	r.floorTexCount = 0
	r.floorTexTileW = 0
	r.floorTexTileH = 0
	r.floorTexMaxMip = 0
	r.floorTexturesKey = ""
}

// floorTextureGroupLoadOrder returns group names sorted alphabetically. Order
// only affects atlas layout (start offset per group), not visuals - sorting is
// purely for deterministic atlas placement across runs.
func floorTextureGroupLoadOrder(groups map[string][]string) []string {
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// maxFloorMipLevels caps the floor atlas mip chain; level 6 turns a 64px tile
// into 1px, far past where the per-pixel footprint stops growing usefully.
const maxFloorMipLevels = 6

// buildFloorTexAtlas packs the given source textures into a horizontal strip
// (tex[0] occupies x in [0, tileW), tex[1] in [tileW, 2*tileW), ...) plus a
// manual mip chain stacked below it: level k sits at y = tileH*2*(1-0.5^k)
// with tileW>>k wide cells. Kage samples nearest-only with no automatic mip
// selection, so minified floor rows shimmer while the camera moves unless the
// shader can blend pre-averaged levels chosen from the pixel's texel
// footprint. All textures must share dimensions - the caller pre-validates
// this so we never leave black slots in the atlas. The source slice is
// consumed here and not retained; the pixel data lives on the GPU once the
// atlas is built.
func (r *Renderer) buildFloorTexAtlas(textures []floorTexture) {
	if len(textures) == 0 {
		r.clearFloorAtlas()
		return
	}
	atlas, tileW, tileH, maxMip := prepareFloorAtlas(textures)

	r.floorTexAtlas = ebiten.NewImageFromImage(atlas)
	r.floorTexCount = len(textures)
	r.floorTexTileW = tileW
	r.floorTexTileH = tileH
	r.floorTexMaxMip = maxMip
}

func prepareFloorAtlas(textures []floorTexture) (*image.RGBA, int, int, int) {
	if len(textures) == 0 {
		return nil, 0, 0, 0
	}
	tileW, tileH, maxMip, atlasH := floorAtlasLayout(textures)
	atlas := image.NewRGBA(image.Rect(0, 0, tileW*len(textures), atlasH))
	for i, tex := range textures {
		for y := 0; y < tileH; y++ {
			srcRow := tex.pixels[y*tileW*4 : (y+1)*tileW*4]
			dstStart := y*atlas.Stride + i*tileW*4
			copy(atlas.Pix[dstStart:dstStart+tileW*4], srcRow)
		}
		prev, pw, ph := tex.pixels, tileW, tileH
		yOff := tileH
		for level := 1; level <= maxMip; level++ {
			cur, cw, ch := boxHalve(prev, pw, ph)
			for y := 0; y < ch; y++ {
				srcRow := cur[y*cw*4 : (y+1)*cw*4]
				dstStart := (yOff+y)*atlas.Stride + i*cw*4
				copy(atlas.Pix[dstStart:dstStart+cw*4], srcRow)
			}
			prev, pw, ph = cur, cw, ch
			yOff += ch
		}
	}
	return atlas, tileW, tileH, maxMip
}

// boxHalve downsamples an RGBA buffer to half size by averaging each 2x2
// block - one mip level step. Averaging stays inside the tile, so every level
// tiles as seamlessly as the source.
func boxHalve(pix []byte, w, h int) ([]byte, int, int) {
	hw, hh := w/2, h/2
	out := make([]byte, hw*hh*4)
	for y := 0; y < hh; y++ {
		r0 := (y * 2) * w * 4
		r1 := (y*2 + 1) * w * 4
		for x := 0; x < hw; x++ {
			c0 := r0 + x*8
			c1 := r1 + x*8
			o := (y*hw + x) * 4
			for ch := 0; ch < 4; ch++ {
				sum := int(pix[c0+ch]) + int(pix[c0+4+ch]) + int(pix[c1+ch]) + int(pix[c1+4+ch])
				out[o+ch] = byte((sum + 2) / 4)
			}
		}
	}
	return out, hw, hh
}

func loadFloorTexture(name string) (floorTexture, error) {
	src, err := decodePNG(resolveNamedPNG("assets/sprites/floor", name))
	if err != nil {
		return floorTexture{}, err
	}
	bounds := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)

	return floorTexture{
		name:   name,
		width:  rgba.Bounds().Dx(),
		height: rgba.Bounds().Dy(),
		pixels: rgba.Pix,
	}, nil
}

// RenderFirstPersonView renders the complete first-person 3D view
func (r *Renderer) RenderFirstPersonView(screen *ebiten.Image) {
	r.withMapRenderSourceTracking(func() {
		r.renderFirstPerson3D(screen)
	})
}

// withMapRenderSourceTracking scopes synchronous SpriteManager fallback loads
// to the 3D world pass. UI, menus, and other global consumers draw after this
// returns and therefore never become owned by an arbitrary map region.
func (r *Renderer) withMapRenderSourceTracking(draw func()) {
	if draw == nil {
		return
	}
	if r == nil || r.game == nil || r.game.sprites == nil {
		draw()
		return
	}
	if gl := r.game.gameLoop; gl != nil && gl.loading != nil {
		loading := gl.loading
		loading.worldPass = true
		defer func() { loading.worldPass = false }()
	}
	r.game.sprites.SetLazyResourceObserver(r.observeLazySpriteLoad)
	complete := false
	defer func() {
		r.game.sprites.SetLazyResourceObserver(nil)
		// An incomplete loading frame may discover several dependencies in
		// succession. Keep decoded sources until one world pass finishes.
		if complete || r.game.gameLoop == nil || r.game.gameLoop.loading == nil || !r.game.gameLoop.loading.rendering {
			clear(r.lazySpriteCPUPixels)
		}
	}()
	draw()
	complete = true
}

// observeLazySpriteLoad attributes a synchronous fallback load to the current
// region and keeps its decoded pixels for the rest of the world pass, so the
// standee builders that fire in the same Draw build from CPU instead of a
// GPU readback.
func (r *Renderer) observeLazySpriteLoad(request graphics.SpriteResourceRequest, images map[*ebiten.Image]*image.RGBA) {
	r.trackResidentSourceRequest(request)
	for img, cpu := range images {
		if img == nil || cpu == nil {
			continue
		}
		if r.lazySpriteCPUPixels == nil {
			r.lazySpriteCPUPixels = make(map[*ebiten.Image]*image.RGBA)
		}
		r.lazySpriteCPUPixels[img] = cpu
	}
}

// renderFirstPerson3D performs the main 3D rendering using raycasting
func (r *Renderer) renderFirstPerson3D(screen *ebiten.Image) {
	// Clear environment sprite tracking for this frame
	clear(r.renderedSpritesThisFrame)

	r.updateActiveLights()

	// Sky is independent of the opaque perspective-floor shader below.
	r.game.renderHelper.RenderSkyBackground(screen)

	// Clear depth buffer for this frame - optimized with slice header manipulation
	viewDist := r.game.camera.ViewDist
	depthBuf := r.game.depthBuffer
	actorBuf := r.game.actorDepthBuffer
	wallTopBuf := r.game.wallTopBuffer
	for i := range actorBuf {
		actorBuf[i] = viewDist
	}
	for i := range depthBuf {
		depthBuf[i] = viewDist
		// Default wall top = 0 (screen top) = "occlude fully". This is the
		// fail-SAFE default: any opaque depth-writer that doesn't record a real
		// wall top leaves a sprite behind it fully clipped (the old behavior),
		// never drawn through. Only a floor-anchored wall lowers it to reveal a
		// taller sprite's canopy above the wall.
		if i < len(wallTopBuf) {
			wallTopBuf[i] = 0
		}
	}

	// Calculate ray parameters first
	numRays := r.computeNumRays()

	// Ensure precomputed ray directions match numRays BEFORE precomputing
	if len(r.rayDirectionsX) != numRays {
		r.rayDirectionsX = make([]float64, numRays)
		r.rayDirectionsY = make([]float64, numRays)
	}
	r.ensureRayHitBuffers(numRays)

	// Precompute ray directions AFTER ensuring correct array size
	r.precomputeRayDirections()

	// Perform raycasting in parallel with performance monitoring using precomputed directions
	raycastTimer := r.game.threading.PerformanceMonitor.StartRaycast()
	results := r.game.threading.ParallelRenderer.RenderRaycastInto(
		numRays,
		r.castRayWithPrecomputedDirectionInto,
	)
	raycastTimer.EndRaycast()

	// Draw simple floor and ceiling before walls/trees so trees are visible above floor
	r.statTreesDrawn, r.statStandeeCalls, r.statAuraTiles = 0, 0, 0
	r.statStandeeVertices = 0
	r.game.threading.PerformanceMonitor.ProfiledFunction("sprite_render", func() {
		tf := time.Now()
		r.drawSimpleFloorCeiling(screen)
		r.statFloorMs = float64(time.Since(tf).Microseconds()) / 1000.0

		// Render the results and update depth buffer
		tw := time.Now()
		r.renderRaycastResults(screen, results)
		r.statWallsMs = float64(time.Since(tw).Microseconds()) / 1000.0

		// Draw all sprites (trees, ferns, monsters, NPCs) sorted by depth
		ts := time.Now()
		r.drawAllSpritesSorted(screen)
		r.statSpritesMs = float64(time.Since(ts).Microseconds()) / 1000.0
		r.drawNightMotes(screen)

		// Draw slash effects
		r.drawSlashEffects(screen)
		r.drawRangedHeld(screen)

		// Draw hit effects (spell particles, arrow bursts)
		r.drawHitEffects(screen)
		r.drawElementalAttackFX(screen)

		// Buff-cast overlay animation, centred in the party's view.
		r.drawBuffFx(screen)
	})
}

// RaycastHit contains the result of a DDA raycast operation.
// This follows the Digital Differential Analysis algorithm for efficient grid traversal.
type RaycastHit struct {
	TileX, TileY    int              // Authored cell identity, including the flat tree fallback.
	Distance        float64          // Perpendicular distance to the wall (prevents fisheye effect)
	TileType        world.TileType3D // Type of tile that was hit
	WallSide        int              // 0 for north-south walls, 1 for east-west walls (used for shading)
	TextureCoord    float64          // Wall hit position for texture mapping (0.0 to 1.0)
	WallGridLine    float64          // X (side 0) or Y (side 1) grid line of the hit plane
	HasWallGridLine bool             // False only for synthetic/legacy hits without a DDA plane
	IsTransparent   bool             // Whether this hit should be rendered transparently
}

// wallRaySurfaceHitAtGridLine is the single wall-plane intersection used by
// DDA and by the distant wall rasterizer. surfaceCoord is deliberately NOT
// wrapped: pixel-boundary sampling needs its continuous texture interval, not
// two unrelated fractional coordinates at a tile seam. Coordinates are in
// tile/grid units, not world pixels.
func wallRaySurfaceHitAtGridLine(cameraX, cameraY, rayX, rayY float64, wallSide int, wallGridLine float64) (distance, surfaceCoord float64, mirrored, ok bool) {
	const epsilon = 1e-9
	switch wallSide {
	case 0:
		if math.Abs(rayX) < epsilon {
			return 0, 0, false, false
		}
		distance = (wallGridLine - cameraX) / rayX
		surfaceCoord = cameraY + distance*rayY
		mirrored = rayX > 0
	case 1:
		if math.Abs(rayY) < epsilon {
			return 0, 0, false, false
		}
		distance = (wallGridLine - cameraY) / rayY
		surfaceCoord = cameraX + distance*rayX
		mirrored = rayY < 0
	default:
		return 0, 0, false, false
	}
	if distance <= epsilon {
		return 0, 0, false, false
	}
	return distance, surfaceCoord, mirrored, true
}

// wallTextureCoordFromSurface reproduces the legacy facing/mirroring rule for
// a single centre ray. It is separate from the continuous helper below so
// regular DDA hits preserve their existing source-column choice exactly.
func wallTextureCoordFromSurface(surfaceCoord float64, mirrored bool) float64 {
	textureCoord := surfaceCoord - math.Floor(surfaceCoord)
	if mirrored {
		textureCoord = 1 - textureCoord
	}
	// The old integer-column path clamped an exact 1 to its final texel. Keep
	// that convention while making a seam-safe mesh coordinate for the far path.
	if textureCoord >= 1 {
		textureCoord = math.Nextafter(1, 0)
	}
	return textureCoord
}

// wallRayHitAtGridLine returns the legacy wrapped U used by DDA hits.
func wallRayHitAtGridLine(cameraX, cameraY, rayX, rayY float64, wallSide int, wallGridLine float64) (distance, textureCoord float64, ok bool) {
	distance, surfaceCoord, mirrored, ok := wallRaySurfaceHitAtGridLine(cameraX, cameraY, rayX, rayY, wallSide, wallGridLine)
	if !ok {
		return 0, 0, false
	}
	return distance, wallTextureCoordFromSurface(surfaceCoord, mirrored), true
}

// wallTextureIntervalFromSurface keeps a ray column's source U continuous
// relative to its left edge. Unlike a shortest-distance seam heuristic, this
// also remains correct when an oblique one-pixel column truly spans a large
// section of the wall texture.
func wallTextureIntervalFromSurface(left, right float64, mirrored bool) (float64, float64) {
	if mirrored {
		left, right = -left, -right
	}
	base := math.Floor(left)
	return left - base, right - base
}

// MultiRaycastHit contains multiple hits for a single ray (for transparency support)
type MultiRaycastHit struct {
	Hits []RaycastHit
}

// castRayWithType casts a single ray and returns distance and hit information.
// Cold fallback path - passes nil so the raycast allocates its own slice; the
// per-ray buffer reuse path goes through castRayWithPrecomputedDirection.
func (r *Renderer) castRayWithType(angle float64) (float64, interface{}) {
	hits := r.performMultiHitRaycast(angle, nil)
	// If there are no hits, it means the ray went into the void.
	if len(hits.Hits) == 0 {
		return r.game.camera.ViewDist, hits
	}

	// The primary distance for depth sorting should be the first solid object hit.
	// If no solid object is hit, we use the distance of the furthest transparent object,
	// but this is less ideal. A better approach is to ensure a "skybox" or max distance wall is always hit.
	// For now, we find the first solid hit from the front.
	for _, hit := range hits.Hits {
		if !hit.IsTransparent {
			return hit.Distance, hits
		}
	}

	// If no solid wall was hit, return the distance of the closest transparent object.
	// This prevents sprites from appearing behind transparent things when there's no wall.
	return hits.Hits[0].Distance, hits
}

// castRayWithPrecomputedDirectionInto casts a single ray using precomputed
// sin/cos values and writes into reused result storage.
func (r *Renderer) castRayWithPrecomputedDirectionInto(rayIndex int, result *rendering.RaycastResult) {
	// Safety guard: check ray index bounds
	if rayIndex < 0 || rayIndex >= len(r.rayDirectionsX) || rayIndex >= len(r.rayDirectionsY) {
		// Fallback to angle-based calculation
		camAngle := r.game.camera.Angle
		fov := r.game.viewFOV()
		totalRays := len(r.rayDirectionsX)
		if totalRays <= 0 {
			totalRays = 1
		}
		angle := camAngle - fov/2 + (float64(rayIndex)/float64(totalRays))*fov
		result.Distance, result.TileType = r.castRayWithType(angle)
		return
	}

	// Use precomputed ray directions instead of recalculating sin/cos
	rayDirectionX := r.rayDirectionsX[rayIndex]
	rayDirectionY := r.rayDirectionsY[rayIndex]

	// Reuse this ray's pre-allocated hit buffer (different rayIndex per worker
	// -> no race). Capacity is retained across frames; only first few frames
	// may grow the slice's backing.
	slot := &r.rayHitResults[rayIndex]
	buf := slot.Hits[:0]
	hits := r.performMultiHitRaycastWithDirection(rayDirectionX, rayDirectionY, buf)
	slot.Hits = hits.Hits
	result.TileType = slot
	// If there are no hits, it means the ray went into the void.
	if len(hits.Hits) == 0 {
		result.Distance = r.game.camera.ViewDist
		return
	}

	// The primary distance for depth sorting should be the first solid object hit.
	for _, hit := range hits.Hits {
		if !hit.IsTransparent {
			result.Distance = hit.Distance
			return
		}
	}

	// If no solid wall was hit, return the distance of the closest transparent object.
	result.Distance = hits.Hits[0].Distance
}

// performMultiHitRaycast performs DDA raycasting that can return multiple hits for transparency
func (r *Renderer) performMultiHitRaycast(angle float64, hits []RaycastHit) MultiRaycastHit {
	// Calculate ray direction vector from the given angle
	rayDirectionX := math.Cos(angle)
	rayDirectionY := math.Sin(angle)

	return r.performMultiHitRaycastWithDirection(rayDirectionX, rayDirectionY, hits)
}

// performMultiHitRaycastWithDirection performs DDA raycasting using precomputed
// ray directions. The hits parameter is a pre-allocated slice to append into;
// pass nil to allocate fresh (cold path only).
func (r *Renderer) performMultiHitRaycastWithDirection(rayDirectionX, rayDirectionY float64, hits []RaycastHit) MultiRaycastHit {
	// Get starting position in world coordinates
	startWorldX := r.game.camera.X
	startWorldY := r.game.camera.Y

	// Convert world coordinates to tile/grid coordinates for DDA algorithm
	tileSize := r.game.config.GetTileSize()
	currentTileX := TileIndex(startWorldX, tileSize)
	currentTileY := TileIndex(startWorldY, tileSize)

	// Calculate position within the current tile (normalized to 0.0-1.0 range)
	positionInTileX := (startWorldX / tileSize) - float64(currentTileX)
	positionInTileY := (startWorldY / tileSize) - float64(currentTileY)

	// Calculate delta distances - how far the ray travels to cross one grid line
	var deltaDistanceX, deltaDistanceY float64
	if rayDirectionX == 0 {
		deltaDistanceX = 1e30
	} else {
		deltaDistanceX = math.Abs(1 / rayDirectionX)
	}
	if rayDirectionY == 0 {
		deltaDistanceY = 1e30
	} else {
		deltaDistanceY = math.Abs(1 / rayDirectionY)
	}

	// Calculate step directions and initial distances to next grid lines
	var stepDirectionX, stepDirectionY int
	var distanceToNextGridLineX, distanceToNextGridLineY float64

	if rayDirectionX < 0 {
		stepDirectionX = -1
		distanceToNextGridLineX = positionInTileX * deltaDistanceX
	} else {
		stepDirectionX = 1
		distanceToNextGridLineX = (1.0 - positionInTileX) * deltaDistanceX
	}

	if rayDirectionY < 0 {
		stepDirectionY = -1
		distanceToNextGridLineY = positionInTileY * deltaDistanceY
	} else {
		stepDirectionY = 1
		distanceToNextGridLineY = (1.0 - positionInTileY) * deltaDistanceY
	}

	// Execute the DDA algorithm. `hits` was passed in (possibly nil for the
	// cold path or a reused per-ray buffer for hot path).
	maxSteps := int(r.game.camera.ViewDist/tileSize) + 2 // A little margin
	wallSide := 0
	// One world resolve per ray, not per step: GetCurrentWorld is a string-map
	// lookup and the world cannot change mid-frame.
	currentWorld := r.game.GetCurrentWorld()

	for steps := 0; steps < maxSteps; steps++ {
		// Choose which direction to step
		if distanceToNextGridLineX < distanceToNextGridLineY {
			distanceToNextGridLineX += deltaDistanceX
			currentTileX += stepDirectionX
			wallSide = 0
		} else {
			distanceToNextGridLineY += deltaDistanceY
			currentTileY += stepDirectionY
			wallSide = 1
		}

		// Check what tile we've stepped into
		tileType := currentWorld.GetTileAtGrid(currentTileX, currentTileY)

		// If we hit an empty tile, we can just continue
		if tileType == world.TileEmpty {
			continue
		}

		// Crossed-standee tree mode: tree tiles don't block the ray and aren't
		// drawn per-column here - they render as two crossed standees in the
		// sprite pass (drawCrossedTreeStandees), so the forest shows through the
		// gaps between the planes. Skip the tile entirely.
		if world.GlobalTileManager != nil &&
			r.crossedTileDrawsAsStandee(world.GlobalTileManager.GetRenderType(tileType)) {
			continue
		}

		// The DDA tells us the exact grid line we crossed. Preserve it in the
		// hit so the renderer can reconstruct the two pixel-boundary rays from
		// this same plane for mipmapped wall texture sampling.
		wallGridLine := float64(currentTileX)
		if wallSide == 0 {
			if stepDirectionX < 0 {
				wallGridLine++
			}
		} else {
			wallGridLine = float64(currentTileY)
			if stepDirectionY < 0 {
				wallGridLine++
			}
		}
		perpendicularDistance, textureCoordinate, ok := wallRayHitAtGridLine(
			startWorldX/tileSize, startWorldY/tileSize,
			rayDirectionX, rayDirectionY, wallSide, wallGridLine)
		if !ok {
			continue
		}

		// If distance is too far, stop here.
		if perpendicularDistance*tileSize > r.game.camera.ViewDist {
			return MultiRaycastHit{Hits: hits}
		}

		// Check what type of tile this is and use tile manager for properties
		isTransparent := false
		if world.GlobalTileManager != nil {
			isTransparent = world.GlobalTileManager.IsTransparent(tileType)
		}
		// Note: If tile manager is not available, default to solid (non-transparent)

		if isTransparent {
			// Skip transparent tiles that are floor-only (they never render in the ray pass).
			if world.GlobalTileManager != nil {
				renderType := world.GlobalTileManager.GetRenderType(tileType)
				if renderType == config.TileRenderFloor {
					continue
				}
			}
			// Transparent tiles: add as transparent hit but continue ray
			hits = append(hits, RaycastHit{
				TileX: currentTileX, TileY: currentTileY,
				Distance:        perpendicularDistance * tileSize,
				TileType:        tileType,
				WallSide:        wallSide,
				TextureCoord:    textureCoordinate,
				WallGridLine:    wallGridLine,
				HasWallGridLine: true,
				IsTransparent:   true,
			})
		} else {
			// Solid tile: add hit and stop ray
			hits = append(hits, RaycastHit{
				TileX: currentTileX, TileY: currentTileY,
				Distance:        perpendicularDistance * tileSize,
				TileType:        tileType,
				WallSide:        wallSide,
				TextureCoord:    textureCoordinate,
				WallGridLine:    wallGridLine,
				HasWallGridLine: true,
				IsTransparent:   false,
			})
			return MultiRaycastHit{Hits: hits}
		}
	}

	return MultiRaycastHit{Hits: hits}
}

// treeHitData stores tree hit information for sorted rendering
type treeHitData struct {
	tileX, tileY int
	screenX      int
	distance     float64
	tileType     world.TileType3D
}

// renderRaycastResults processes and renders the results from parallel raycasting.
// Each result contains distance and hit information for one vertical screen column.
// Tree sprites are collected and rendered in the unified sprite pass for proper transparency.
// writeWallColumns records an opaque wall hit across its screen columns into
// BOTH the depth buffer and the wall-top buffer (screen-Y of the wall's top), so
// a tall sprite (tree standee) behind this wall clips at the wall's top edge and
// still renders the canopy that rises above it. This is the single place an
// opaque wall's occlusion is recorded - keeping both writes together prevents
// the buffers from drifting out of sync.
func (r *Renderer) writeWallColumns(screenX, width int, distance float64, tileType world.TileType3D) {
	height, bottom := r.game.renderHelper.CalculateWallDimensionsWithHeightF(distance, world.GetTileHeight(tileType))
	wallTop := bottom - height
	if !r.game.dayNightOutdoor {
		// Under a roof a wall hides everything behind it; only under the open
		// sky does something taller show above it. Wall top 0 is "occlude fully".
		wallTop = 0
	}
	for dx := 0; dx < width; dx++ {
		x := screenX + dx
		if x >= 0 && x < len(r.game.depthBuffer) {
			r.game.depthBuffer[x] = distance
			r.game.wallTopBuffer[x] = wallTop
		}
	}
}

func (r *Renderer) renderRaycastResults(screen *ebiten.Image, results []rendering.RaycastResult) {
	rayWidth := r.game.config.Graphics.RaysPerScreenWidth
	screenWidth := r.game.worldWidth()
	for slot := range r.wallMipBatches {
		b := &r.wallMipBatches[slot]
		*b = wallMipBatch{verts: b.verts[:0], indices: b.indices[:0]}
	}

	for columnIndex, rayResult := range results {
		screenX := columnIndex * rayWidth

		// Clamp the last slice width to remaining screen pixels
		currentRayWidth := rayWidth
		if screenX+rayWidth > screenWidth {
			currentRayWidth = screenWidth - screenX
			if currentRayWidth <= 0 {
				break // No more screen space to draw
			}
		}

		// Handle both single hits and multi-hits for transparency
		switch hitData := rayResult.TileType.(type) {
		case *MultiRaycastHit:
			if hitData != nil {
				r.renderRaycastHitStack(screen, screenX, currentRayWidth, hitData.Hits)
			}
		case MultiRaycastHit:
			r.renderRaycastHitStack(screen, screenX, currentRayWidth, hitData.Hits)
		case RaycastHit:
			// This case should ideally not be hit with the new system, but as a fallback:
			hitInfo := hitData

			// Record depth + wall-top for proper sprite occlusion.
			r.writeWallColumns(screenX, currentRayWidth, rayResult.Distance, hitInfo.TileType)

			// Collect tree hits for later sorted rendering
			if world.GlobalTileManager != nil && world.GlobalTileManager.GetRenderType(hitInfo.TileType) == config.TileRenderCrossedStandee {
				r.treeHits = append(r.treeHits, treeHitData{
					screenX:  screenX,
					distance: hitInfo.Distance,
					tileType: hitInfo.TileType,
					tileX:    hitInfo.TileX, tileY: hitInfo.TileY,
				})
				continue
			}

			// Render this hit
			r.renderSingleHit(screen, screenX, hitInfo, currentRayWidth)
		}
	}
	r.flushMipmappedWallBatch(screen)
}

func (r *Renderer) renderRaycastHitStack(screen *ebiten.Image, screenX, width int, hits []RaycastHit) {
	// Render all hits from back to front for proper transparency.
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]

		// Record depth + wall-top for solid objects (tall sprites clip on the
		// wall's top edge so their canopy shows above shorter walls).
		if !hit.IsTransparent {
			r.writeWallColumns(screenX, width, hit.Distance, hit.TileType)
		}

		// Collect tree hits for later sorted rendering.
		if world.GlobalTileManager != nil && world.GlobalTileManager.GetRenderType(hit.TileType) == config.TileRenderCrossedStandee {
			r.treeHits = append(r.treeHits, treeHitData{
				screenX:  screenX,
				distance: hit.Distance,
				tileType: hit.TileType,
				tileX:    hit.TileX, tileY: hit.TileY,
			})
			continue
		}

		r.renderSingleHit(screen, screenX, hit, width)
	}
}

// renderSingleHit renders a single raycast hit
func (r *Renderer) renderSingleHit(screen *ebiten.Image, screenX int, hit RaycastHit, rayWidth int) {
	tileType := hit.TileType

	// Do not render empty tiles
	if tileType == world.TileEmpty {
		return
	}

	// Render different tile types using tile manager configuration
	if world.GlobalTileManager != nil {
		renderType := world.GlobalTileManager.GetRenderType(tileType)
		switch renderType {
		case config.TileRenderCrossedStandee:
			r.flushMipmappedWallBatch(screen)
			r.drawTreeSprite(screen, screenX, hit.Distance, tileType, r.selectEnvironmentSpriteName(tileType, hit.TileX, hit.TileY))
		case config.TileRenderCrossedProp:
			// Always drawn as a cross by the sprite pass; the flat fallback would
			// face the camera, which this class exists to prevent.
			return
		case config.TileRenderStandee, config.TileRenderLandmarkStandee:
			// Skip transparent environment sprites in raycasting - they'll be rendered in sprite phase
			// Use both hit.IsTransparent flag and tile manager check for safety
			if hit.IsTransparent {
				return // Skip transparent environment sprites - rendered in unified sprite pass
			}
			r.flushMipmappedWallBatch(screen)
			r.drawEnvironmentSpriteOnce(screen, screenX, hit.Distance, tileType)
		case config.TileRenderWall:
			r.drawTexturedWallSlice(screen, screenX, hit.Distance, tileType, rayWidth,
				hit.WallSide, hit.TextureCoord, hit.WallGridLine, hit.HasWallGridLine, !hit.IsTransparent)
		case config.TileRenderFloor:
			// Floor-only tiles don't render anything here, just floor
			// These should be transparent so rays continue through them
			return
		}
	} else {
		// If tile manager not available, render as textured wall by default
		r.drawTexturedWallSlice(screen, screenX, hit.Distance, tileType, rayWidth,
			hit.WallSide, hit.TextureCoord, hit.WallGridLine, hit.HasWallGridLine, !hit.IsTransparent)
	}
}

// maxFloorShaderLights must match the Lights array length in floor.kage.
// 16 starved torch-lined maps (distant pools popped in only at point-blank);
// the shader's squared-distance early-out makes 32 affordable.
const maxFloorShaderLights = 32

// maxFloorHeatSources bounds the fire cells whose heat tints the floor; the
// nearest are kept.
const maxFloorHeatSources = 8

// Fire zones glow warm on the floor around them instead of drawing flames on
// neighbouring tiles: radius in tiles past the cell, peak strength.
const (
	fireHeatGlowTiles    = 1.9
	fireHeatGlowStrength = .42
)

// drawSimpleFloorCeiling renders the perspective floor entirely on the GPU
// via a Kage shader (see floor.kage). Per-fragment work: reverse-project
// screen -> world -> tile, look up base color, optionally blend a hash-selected
// floor texture, then apply distance shading plus up to maxFloorShaderLights
// point lights.
func (r *Renderer) drawSimpleFloorCeiling(screen *ebiten.Image) {
	r.prepareGroundFields()
	shader, err := r.ensureFloorShader()
	if err != nil || shader == nil || r.floorColorMap == nil || r.floorTextureIndexMap == nil || r.game.world == nil {
		r.game.renderHelper.DrawGroundFallback(screen)
		return
	}

	screenWidth := r.game.worldWidth()
	screenHeight := r.game.worldHeight()
	tileSize := r.game.config.GetTileSize()
	camX := r.game.camera.X
	camY := r.game.camera.Y
	camAngle := r.game.camera.Angle
	fov := r.game.viewFOV()
	horizon := r.game.viewHorizon()

	cosA := math.Cos(camAngle)
	sinA := math.Sin(camAngle)
	planeX := math.Cos(camAngle+math.Pi/2) * math.Tan(fov/2)
	planeY := math.Sin(camAngle+math.Pi/2) * math.Tan(fov/2)

	worldW := r.floorColorMap.Bounds().Dx()
	worldH := r.floorColorMap.Bounds().Dy()
	if len(r.canopyShadeFactors) == 0 ||
		r.canopyShadeW != worldW ||
		r.canopyShadeH != worldH {
		r.buildCanopyShadeCache()
	}

	texAtlas := r.floorTexAtlas
	if texAtlas == nil {
		texAtlas = r.whiteImg // dummy; shader skips sampling when TexCount == 0
	}

	lights := r.floorLightsBuf[:]
	lightCount := len(r.activeLights)
	if lightCount > maxFloorShaderLights {
		lightCount = maxFloorShaderLights
	}
	for i := 0; i < lightCount; i++ {
		l := r.activeLights[i]
		lights[i*4] = float32(l.X)
		lights[i*4+1] = float32(l.Y)
		lights[i*4+2] = float32(l.Radius)
		lights[i*4+3] = float32(l.Intensity)
	}
	// Zero out unused slots so previous frame's data doesn't bleed in.
	for i := lightCount * 4; i < len(lights); i++ {
		lights[i] = 0
	}
	heat := r.floorHeatBuf[:]
	heatCount := min(len(r.heatSources), maxFloorHeatSources)
	for i := range heat {
		heat[i] = 0
	}
	for i := 0; i < heatCount; i++ {
		h := r.heatSources[i]
		heat[i*4], heat[i*4+1], heat[i*4+2], heat[i*4+3] = float32(h.X), float32(h.Y), float32(h.Radius), float32(h.Intensity)
	}

	// Reuse the uniforms map and its nested slices across frames - rebuilding
	// a ~20-key map[string]any (plus five small slices) every frame was pure
	// allocator churn in the hottest draw call.
	if r.floorUniforms == nil {
		r.floorUniforms = map[string]any{
			"CamPos":        make([]float32, 2),
			"ScreenSize":    make([]float32, 2),
			"WorldSize":     make([]float32, 2),
			"TexTileSize":   make([]float32, 2),
			"DirCos":        make([]float32, 1),
			"DirSin":        make([]float32, 1),
			"PlaneCos":      make([]float32, 1),
			"PlaneSin":      make([]float32, 1),
			"Horizon":       make([]float32, 1),
			"RowDistFactor": make([]float32, 1),
			"TileSize":      make([]float32, 1),
			"ViewDist":      make([]float32, 1),
			"MinBrightness": make([]float32, 1),
			"Ambient":       make([]float32, 1),
			"ViewerAmbient": make([]float32, 1),
			"TexCount":      make([]float32, 1),
			"MaxMip":        make([]float32, 1),
			"LightCount":    make([]float32, 1),
			"Lights":        r.floorLightsBuf[:],
			"HeatCount":     make([]float32, 1),
			"SurfClock":     make([]float32, 1),
			"Heat":          r.floorHeatBuf[:],
		}
	}
	uniforms := r.floorUniforms
	setVec2 := func(key string, a, b float32) {
		v := uniforms[key].([]float32)
		v[0], v[1] = a, b
	}
	setFloat := func(key string, value float32) {
		uniforms[key].([]float32)[0] = value
	}
	setVec2("CamPos", float32(camX), float32(camY))
	setVec2("ScreenSize", float32(screenWidth), float32(screenHeight))
	setVec2("WorldSize", float32(worldW), float32(worldH))
	setVec2("TexTileSize", float32(r.floorTexTileW), float32(r.floorTexTileH))
	setFloat("DirCos", float32(cosA))
	setFloat("DirSin", float32(sinA))
	setFloat("PlaneCos", float32(planeX))
	setFloat("PlaneSin", float32(planeY))
	setFloat("Horizon", float32(horizon))
	rowFactor := eyeHeightTiles * r.game.viewFocal() * float64(tileSize)
	setFloat("RowDistFactor", float32(rowFactor))
	setFloat("TileSize", float32(tileSize))
	setFloat("ViewDist", float32(r.game.camera.ViewDist))
	setFloat("MinBrightness", float32(r.game.config.Graphics.BrightnessMin))
	ambient := r.ambientLight
	if ambient <= 0 {
		ambient = 1
	}
	setFloat("Ambient", float32(ambient))
	setFloat("ViewerAmbient", float32(r.viewerAmbient()))
	setFloat("TexCount", float32(r.floorTexCount))
	setFloat("MaxMip", float32(r.floorTexMaxMip))
	setFloat("LightCount", float32(lightCount))
	setFloat("HeatCount", float32(heatCount))
	setFloat("SurfClock", float32(math.Mod(r.game.worldSeconds()/floorSurfPeriodSeconds, floorSurfWaveCycle)))

	x0 := float32(0)
	x1 := float32(screenWidth)
	y0 := float32(horizon)
	y1 := float32(screenHeight)
	vertices := [4]ebiten.Vertex{
		{DstX: x0, DstY: y0, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
		{DstX: x1, DstY: y0, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
		{DstX: x0, DstY: y1, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
		{DstX: x1, DstY: y1, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
	}
	indices := [6]uint16{0, 1, 2, 1, 3, 2}
	op := &ebiten.DrawTrianglesShaderOptions{Uniforms: uniforms}
	op.Images[0] = r.floorColorMap
	op.Images[1] = texAtlas
	op.Images[2] = r.floorTextureIndexMap
	op.Images[3] = r.floorShoreMap
	worldDrawFloorShader(screen, vertices[:], indices[:], shader, op)
	view := floorViewport{float64(screenWidth), float64(screenHeight), horizon, rowFactor, worldProjectionOf(screen)}
	r.drawGroundFields(screen, view, vertices[:], indices[:])
	r.drawTelegraphFloor(screen, view, vertices[:], indices[:])
}

func (r *Renderer) ensureFloorShader() (*ebiten.Shader, error) {
	err := compileShader(&r.floorShader, "floor.kage")
	return r.floorShader, err
}

const flatTreeFallbackWidthTiles = 1.0

// drawTreeSprite draws tree sprites in the 3D world.
func (r *Renderer) drawTreeSprite(screen *ebiten.Image, x int, distance float64, tileType world.TileType3D, spriteName string) {
	// Division guard only (collision keeps the camera farther out). A larger
	// clamp freezes the projection for near rays and creases against the
	// still-perspective far ones - same fix as walls.
	if distance < 1.0 {
		distance = 1.0
	}

	// Get the source before sizing: the flat fallback interprets a tree class as
	// frame width, then derives height from the source aspect just like the
	// crossed-standee path.
	if spriteName == "" {
		spriteName = treeStandeeSpriteName(tileType)
	}
	sprite := r.game.sprites.GetSprite(spriteName)
	widthTiles := flatTreeFallbackWidthTiles
	if world.GlobalTileManager != nil {
		widthTiles = r.game.renderHelper.envHeightMultiplier(tileType, 1)
	}
	spriteWidth, spriteHeight := r.flatTreeFallbackSize(distance, widthTiles, sprite)

	// Anchor tree's bottom to the floor at its distance
	// Use the same floor projection formula as other sprites for consistency
	floorScreenY := r.game.renderHelper.calculateFloorScreenY(distance)
	spriteTop := floorScreenY - spriteHeight
	spriteLeft := x - spriteWidth/2

	scaleX := float64(spriteWidth) / float64(sprite.Bounds().Dx())
	scaleY := float64(spriteHeight) / float64(sprite.Bounds().Dy())
	opts := r.scaledWorldSpriteOpts(scaleX, scaleY)
	opts.GeoM.Translate(float64(spriteLeft), float64(spriteTop))

	// Light the tree at its own column world point (not the camera), so torches
	// and spell glows reach it like any other raycast surface.
	brightness := r.wallPointBrightness(x, distance)
	brightness = r.applyTreeDepthShading(brightness, distance)
	opts.ColorScale.Scale(float32(brightness), float32(brightness), float32(brightness), 1.0)

	// Use composite mode to ensure opaque rendering (no blending with background)
	opts.Blend = ebiten.BlendSourceOver

	worldDrawImage(screen, sprite, opts)
}

func (r *Renderer) flatTreeFallbackSize(distance, widthTiles float64, sprite *ebiten.Image) (int, int) {
	width := r.game.renderHelper.calculateSpriteSizeWithHeightMultiplier(distance, widthTiles)
	if width < 1 {
		width = 1
	}
	bounds := sprite.Bounds()
	height := max(1, int(math.Round(float64(width)*float64(bounds.Dy())/float64(bounds.Dx()))))
	if height < 8 {
		width = max(1, int(math.Round(float64(width)*8/float64(height))))
		height = 8
	}
	maxHeight := r.game.worldHeight() * 64
	if height > maxHeight {
		width = max(1, int(math.Round(float64(width)*float64(maxHeight)/float64(height))))
		height = maxHeight
	}
	return width, height
}

// processedSpriteKey identifies a (tileType, spriteName) pair without the
// allocation that fmt.Sprintf would impose on every cache lookup.
type processedSpriteKey struct {
	tileType   world.TileType3D
	spriteName string
}

func (r *Renderer) getProcessedSpriteByName(tileType world.TileType3D, spriteName string) *ebiten.Image {
	if spriteName == "" {
		return nil
	}
	sprite := r.game.sprites.GetSprite(spriteName)
	if world.GlobalTileManager == nil {
		return sprite
	}
	tileData := world.GlobalTileManager.GetTileData(tileType)
	if tileData == nil || tileData.AlphaFromBrightness <= 0 {
		return sprite
	}

	cacheKey := processedSpriteKey{tileType: tileType, spriteName: spriteName}
	if cached, ok := r.processedSpriteCache[cacheKey]; ok {
		r.trackResidentProcessedKey(cacheKey)
		return cached
	}
	processed := applyBrightnessToAlpha(sprite, tileData.AlphaFromBrightness)
	r.cacheProcessedSprite(cacheKey, processed)
	r.trackResidentProcessedKey(cacheKey)
	return processed
}

func applyBrightnessToAlpha(sprite *ebiten.Image, strength float64) *ebiten.Image {
	if sprite == nil || strength <= 0 {
		return sprite
	}
	w, h := sprite.Bounds().Dx(), sprite.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return sprite
	}
	pixels := image.NewRGBA(image.Rect(0, 0, w, h))
	sprite.ReadPixels(pixels.Pix)
	processed, _ := applyBrightnessToAlphaCPU(pixels, strength)
	return processed
}

func applyBrightnessToAlphaCPU(source *image.RGBA, strength float64) (*ebiten.Image, *image.RGBA) {
	pixels := brightnessToAlphaPixels(source, strength)
	if pixels == nil {
		return nil, nil
	}
	return ebiten.NewImageFromImage(pixels), pixels
}

func brightnessToAlphaPixels(source *image.RGBA, strength float64) *image.RGBA {
	if source == nil {
		return nil
	}
	bounds := source.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	pixels := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(pixels, pixels.Bounds(), source, bounds.Min, draw.Src)
	if strength <= 0 {
		return pixels
	}
	if strength > 1 {
		strength = 1
	}
	for i := 0; i < len(pixels.Pix); i += 4 {
		a := pixels.Pix[i+3]
		if a == 0 {
			continue
		}
		rv := float64(pixels.Pix[i])
		gv := float64(pixels.Pix[i+1])
		bv := float64(pixels.Pix[i+2])
		maxv := math.Max(rv, math.Max(gv, bv))
		minv := math.Min(rv, math.Min(gv, bv))
		brightness := (rv + gv + bv) / (3.0 * 255.0)
		saturation := 0.0
		if maxv > 0 {
			saturation = (maxv - minv) / maxv
		}
		whiteness := brightness * (1.0 - saturation)
		whiteness = math.Min(1.0, whiteness*1.15)
		alphaScale := 0.0
		if rv >= 230 && gv >= 230 && bv >= 230 {
			alphaScale = 0
		} else {
			alphaScale = 1.0 - whiteness*strength
		}
		if alphaScale < 0 {
			alphaScale = 0
		}
		pixels.Pix[i] = uint8(rv*alphaScale + 0.5)
		pixels.Pix[i+1] = uint8(gv*alphaScale + 0.5)
		pixels.Pix[i+2] = uint8(bv*alphaScale + 0.5)
		pixels.Pix[i+3] = uint8(float64(a)*alphaScale + 0.5)
	}
	return pixels
}

// drawEnvironmentSprite draws environment sprites in the 3D world
func (r *Renderer) drawEnvironmentSprite(screen *ebiten.Image, x int, distance float64, tileType world.TileType3D) {
	// Resolve the source before sizing: the authored class is this billboard's
	// visible HEIGHT, and the width follows the texture aspect - same contract as
	// the crossed-standee and flat-tree paths.
	var spriteName string
	if world.GlobalTileManager != nil {
		spriteName = world.GlobalTileManager.GetSprite(tileType)
	}
	if spriteName == "" {
		return // No sprite defined for this tile type
	}
	sprite := r.game.sprites.GetSprite(spriteName)

	sizeTiles := r.game.renderHelper.flatEnvHeightMultiplier(tileType, 1)
	spriteHeight := r.game.renderHelper.calculateSpriteSizeWithHeightMultiplier(distance, sizeTiles)
	if spriteHeight > r.game.worldHeight() {
		spriteHeight = r.game.worldHeight()
	}
	if spriteHeight < 8 {
		spriteHeight = 8
	}

	spriteWidth := max(1, int(math.Round(spriteWidthForHeight(
		float64(spriteHeight), sprite.Bounds().Dx(), sprite.Bounds().Dy()))))
	spriteTop := int(r.game.viewHorizon()) - spriteHeight/2

	// Update depth buffer for central 85% of sprite width only if this tile is opaque
	// This prevents transparent edges from occluding objects behind them
	// Transparent floor objects like clearings should not occlude monsters/NPCs at all
	spriteLeft := x - spriteWidth/2
	spriteRight := x + spriteWidth/2
	isOpaque := true
	if world.GlobalTileManager != nil {
		isOpaque = !world.GlobalTileManager.IsTransparent(tileType)
	}
	if isOpaque {
		depthMargin := spriteWidth * 7 / 100 // 7% margin on each side
		depthLeft := spriteLeft + depthMargin
		depthRight := spriteRight - depthMargin
		for px := depthLeft; px <= depthRight && px >= 0 && px < len(r.game.depthBuffer); px++ {
			if distance < r.game.depthBuffer[px] {
				r.game.depthBuffer[px] = distance
				// Opaque billboard: fully occlude a standee behind it (wall top 0).
				// These sprites are screen-CENTERED, not floor-anchored, so their
				// top is not a valid clip line; full-occlude matches the prior
				// behavior and overrides any stale wall top from this column.
				if px < len(r.game.wallTopBuffer) {
					r.game.wallTopBuffer[px] = 0
				}
			}
		}
	}

	scaleX := float64(spriteWidth) / float64(sprite.Bounds().Dx())
	scaleY := float64(spriteHeight) / float64(sprite.Bounds().Dy())
	opts := r.scaledWorldSpriteOpts(scaleX, scaleY)
	opts.GeoM.Translate(float64(spriteLeft), float64(spriteTop))

	// Distance shading, light-aware: torch / spell glow reaches raycast sprites
	// (and the map's ambient_light darkens them).
	brightness := r.wallPointBrightness(x, distance)
	opts.ColorScale.Scale(float32(brightness), float32(brightness), float32(brightness), 1.0)

	// Use composite mode to ensure opaque rendering
	opts.Blend = ebiten.BlendSourceOver

	worldDrawImage(screen, sprite, opts)
}

// drawEnvironmentSpriteOnce draws environment sprites only once per frame per tile location
func (r *Renderer) drawEnvironmentSpriteOnce(screen *ebiten.Image, x int, distance float64, tileType world.TileType3D) {
	// Calculate tile coordinates for tracking
	tileSize := r.game.config.GetTileSize()
	camX := r.game.camera.X
	camY := r.game.camera.Y
	// FIXED: Use ray index instead of pixel x to compute angle correctly when rayWidth > 1
	rayWidth := r.game.config.Graphics.RaysPerScreenWidth
	if rayWidth <= 0 {
		rayWidth = 1
	}
	screenWidth := r.game.worldWidth()
	rayIndex := x / rayWidth
	numRays := (screenWidth + rayWidth - 1) / rayWidth // Use ceil-division consistently
	angle := r.game.camera.Angle - r.game.viewFOV()/2 + (float64(rayIndex)/float64(numRays))*r.game.viewFOV()

	// Calculate the world position where this ray hits
	// FIXED: Convert perpendicular distance to ray length for correct world coordinates
	rayDirX := math.Cos(angle)
	rayDirY := math.Sin(angle)
	// Convert perpendicular distance to actual ray length
	rayLength := distance / math.Cos(angle-r.game.camera.Angle)
	hitWorldX := camX + rayDirX*rayLength
	hitWorldY := camY + rayDirY*rayLength

	// Convert to tile coordinates
	tileX := int(hitWorldX / float64(tileSize))
	tileY := int(hitWorldY / float64(tileSize))
	tileKey := [2]int{tileX, tileY}

	// Check if we've already rendered this sprite this frame
	if r.renderedSpritesThisFrame[tileKey] {
		return // Skip rendering - already done this frame
	}

	// Mark this sprite as rendered for this frame
	r.renderedSpritesThisFrame[tileKey] = true

	// Render the sprite using the existing function
	r.drawEnvironmentSprite(screen, x, distance, tileType)
}

// drawTexturedWallSlice renders a single vertical wall slice with texturing and proper shading.
// This is optimized with caching to avoid recreating similar wall slices every frame.
func (r *Renderer) drawTexturedWallSlice(screen *ebiten.Image, screenX int, distance float64, tileType world.TileType3D, width, wallSide int, textureCoord, wallGridLine float64, hasWallGridLine, queueMipmapped bool) {
	heightMultiplier := world.GetTileHeight(tileType)

	// Sprite-textured walls bypass the WallSliceCache: every ray has its own
	// continuous textureCoord (float), so cache keys never collide and caching
	// would just allocate one new image per ray. Draw the strip directly.
	if world.GlobalTileManager != nil {
		if spriteName := world.GlobalTileManager.GetSprite(tileType); spriteName != "" {
			sprite := r.game.sprites.GetSprite(spriteName)
			if sprite != nil {
				if data := world.GlobalTileManager.GetTileData(tileType); data != nil && data.WallUpperMirrorY {
					r.drawMirroredUpperWallSlice(screen, sprite, screenX, width, wallSide, textureCoord,
						distance, wallGridLine, hasWallGridLine, queueMipmapped)
					return
				}
				r.drawSpriteTexturedWallSlice(screen, sprite, screenX, width, wallSide, textureCoord,
					distance, heightMultiplier, wallGridLine, hasWallGridLine, queueMipmapped)
				return
			}
		}
	}

	// Cached path for procedural / color-only walls. Discrete TileType + integer
	// width/height/side/wallX make cache hits useful here.
	wallHeight, wallBottom := r.game.renderHelper.CalculateWallDimensionsWithHeightF(distance, heightMultiplier)
	cacheKey := rendering.WallSliceKey{
		Height:   int(wallHeight),
		Width:    width,
		TileType: int(tileType),
		Side:     wallSide,
	}

	wallSliceImage := r.game.threading.WallSliceCache.GetOrCreate(cacheKey, func(quantizedHeight int) *ebiten.Image {
		return r.game.renderHelper.CreateBaseTexturedWallSlice(tileType, width, quantizedHeight, wallSide)
	})

	drawOptions := r.sharedDrawOpts()
	cachedHeight := wallSliceImage.Bounds().Dy()
	if cachedHeight > 0 && wallHeight != float64(cachedHeight) {
		scaleY := wallHeight / float64(cachedHeight)
		drawOptions.GeoM.Scale(1.0, scaleY)
	}
	drawOptions.GeoM.Translate(float64(screenX), wallBottom-wallHeight)

	// Distance-based shading at draw time (cache stays brightness-agnostic),
	// light-aware so torches land on walls - vital on dark (ambient_light) maps.
	brightness := r.wallPointBrightness(screenX, distance)
	drawOptions.ColorScale.Scale(float32(brightness), float32(brightness), float32(brightness), 1.0)

	r.flushMipmappedWallBatch(screen)
	worldDrawImage(screen, wallSliceImage, drawOptions)
}

// drawSpriteTexturedWallSlice keeps close pixel-art walls on the original
// one-source-column path. At range, one screen column covers several texture
// texels: then it instead maps the two ray boundaries to a mesh quad, exposing
// the source footprint required for linear mipmap filtering.
func (r *Renderer) drawSpriteTexturedWallSlice(screen *ebiten.Image, sprite *ebiten.Image, screenX, width, wallSide int, textureCoord, distance, heightMultiplier, wallGridLine float64, hasWallGridLine, queueMipmapped bool) {
	wallHeightF, floorBottomF := r.game.renderHelper.CalculateWallDimensionsWithHeightF(distance, heightMultiplier)
	r.drawSpriteWallLayer(screen, sprite, screenX, width, wallSide, textureCoord, distance,
		floorBottomF-wallHeightF, wallHeightF, wallGridLine, hasWallGridLine, queueMipmapped)
}

// Both layers sample the same source and resident ripmap. A negative height
// reflects the upper layer around their shared seam without copying pixels.
func (r *Renderer) drawMirroredUpperWallSlice(screen *ebiten.Image, sprite *ebiten.Image, screenX, width, wallSide int, textureCoord, distance, wallGridLine float64, hasWallGridLine, queueMipmapped bool) {
	height, bottom := r.game.renderHelper.CalculateWallDimensionsWithHeightF(distance, 1)
	seam := bottom - height
	r.drawSpriteWallLayer(screen, sprite, screenX, width, wallSide, textureCoord, distance,
		seam, height, wallGridLine, hasWallGridLine, queueMipmapped)
	r.drawSpriteWallLayer(screen, sprite, screenX, width, wallSide, textureCoord, distance,
		seam, -height, wallGridLine, hasWallGridLine, queueMipmapped)
}

func (r *Renderer) drawSpriteWallLayer(screen *ebiten.Image, sprite *ebiten.Image, screenX, width, wallSide int, textureCoord, distance, wallTopF, wallHeightF, wallGridLine float64, hasWallGridLine, queueMipmapped bool) {
	spriteBounds := sprite.Bounds()
	spriteWidth := spriteBounds.Dx()
	spriteHeight := spriteBounds.Dy()
	if spriteWidth <= 0 || spriteHeight <= 0 || width <= 0 {
		return
	}
	if wallHeightF == 0 {
		return
	}

	if hasWallGridLine {
		leftU, rightU, ok := r.wallTextureCoordsAtSliceBoundaries(screenX, wallSide, wallGridLine)
		if ok {
			if worldRaster(screen) != nil || wallTextureUsesMipmappedSlice(spriteWidth, spriteHeight, width, leftU, rightU, wallHeightF) {
				if queueMipmapped && r.queueMipmappedSpriteWallSlice(screen, sprite, screenX, width, wallSide, distance,
					wallTopF, wallHeightF, leftU, rightU) {
					return
				}
				r.flushMipmappedWallBatch(screen)
				if r.drawMipmappedSpriteWallSlice(screen, sprite, screenX, width, wallSide, distance,
					wallTopF, wallHeightF, leftU, rightU) {
					return
				}
			}
		}
	}

	// Perspective close walls retain nearest-column sampling. Direct Panini
	// uses continuous surface UVs above; an unavailable ripmap falls back here.
	// Sampling can be nearest without rounding the shared geometric boundary.
	r.flushMipmappedWallBatch(screen)
	r.drawNearestSpriteWallSlice(screen, sprite, screenX, width, wallSide, wallTopF, wallHeightF, textureCoord, distance)
}

// wallTextureCoordsAtSliceBoundaries reconstructs the two ray directions for
// the logical ray column at screenX. The final physical screen slice can be
// narrower after a resize, but its ray still spans one full logical interval.
func (r *Renderer) wallTextureCoordsAtSliceBoundaries(screenX, wallSide int, wallGridLine float64) (leftU, rightU float64, ok bool) {
	if r.game == nil || r.game.camera == nil {
		return 0, 0, false
	}
	rayWidth := r.game.config.Graphics.RaysPerScreenWidth
	if rayWidth <= 0 {
		rayWidth = 1
	}
	numRays := len(r.rayDirectionsX)
	if numRays <= 0 {
		numRays = r.computeNumRays()
	}
	if numRays <= 0 {
		return 0, 0, false
	}
	rayIndex := screenX / rayWidth
	rayAtEdge := func(edge float64) (float64, float64) {
		cameraX := 2*edge/float64(numRays) - 1
		return r.rayDirX + r.rayPlaneX*cameraX, r.rayDirY + r.rayPlaneY*cameraX
	}
	tileSize := r.game.config.GetTileSize()
	camX := r.game.camera.X / tileSize
	camY := r.game.camera.Y / tileSize
	leftX, leftY := rayAtEdge(float64(rayIndex))
	rightX, rightY := rayAtEdge(float64(rayIndex + 1))
	_, leftSurface, leftMirrored, leftOK := wallRaySurfaceHitAtGridLine(camX, camY, leftX, leftY, wallSide, wallGridLine)
	_, rightSurface, rightMirrored, rightOK := wallRaySurfaceHitAtGridLine(camX, camY, rightX, rightY, wallSide, wallGridLine)
	if !leftOK || !rightOK || leftMirrored != rightMirrored {
		return 0, 0, false
	}
	leftU, rightU = wallTextureIntervalFromSurface(leftSurface, rightSurface, leftMirrored)
	return leftU, rightU, true
}

// drawNearestSpriteWallSlice is the original close-range path: one source
// column per ray, stretched across that ray's logical screen width.
func (r *Renderer) drawNearestSpriteWallSlice(screen *ebiten.Image, sprite *ebiten.Image, screenX, width, wallSide int, wallTop, wallHeight, textureCoord, distance float64) {
	spriteBounds := sprite.Bounds()
	spriteWidth := spriteBounds.Dx()
	spriteHeight := spriteBounds.Dy()
	if spriteWidth <= 0 || spriteHeight <= 0 || width <= 0 || wallHeight == 0 {
		return
	}

	textureX := int(textureCoord * float64(spriteWidth))
	if textureX < 0 {
		textureX = 0
	}
	if textureX >= spriteWidth {
		textureX = spriteWidth - 1
	}

	xScale := float64(width)
	yScale := wallHeight / float64(spriteHeight)

	brightness := r.wallPointBrightness(screenX, distance)
	if wallSide == 1 {
		brightness *= 0.7
	}

	src := r.spriteColumn(sprite, textureX, spriteWidth, spriteHeight)
	opts := r.sharedDrawOpts()
	opts.GeoM.Scale(xScale, yScale)
	opts.GeoM.Translate(float64(screenX), wallTop)
	opts.ColorScale.Scale(float32(brightness), float32(brightness), float32(brightness), 1.0)
	worldDrawImage(screen, src, opts)
}

// spriteColumn returns the cached 1px-wide column SubImage of a wall sprite.
// textureX is one of spriteWidth discrete values, so columns are built lazily
// once per sprite instead of allocating a SubImage per wall column per frame.
func (r *Renderer) spriteColumn(sprite *ebiten.Image, textureX, spriteWidth, spriteHeight int) *ebiten.Image {
	cols := r.wallSliceColumns[sprite]
	if cols == nil {
		if r.wallSliceColumns == nil {
			r.wallSliceColumns = make(map[*ebiten.Image][]*ebiten.Image)
		}
		cols = make([]*ebiten.Image, spriteWidth)
		r.wallSliceColumns[sprite] = cols
	}
	if cols[textureX] == nil {
		cols[textureX] = sprite.SubImage(image.Rect(textureX, 0, textureX+1, spriteHeight)).(*ebiten.Image)
	}
	return cols[textureX]
}

// spellFxMinClusterSize is the floor (in screen px) for a spell projectile's
// particle-cluster size, so distant/small bolts still render as a recognizable
// puff instead of a single dot. Close bolts are far larger and unaffected.
const spellFxMinClusterSize = 10.0

type projectileFxProfile struct {
	glowColor        [3]int
	trailColor       [3]int
	glowScale        float64
	trailLengthScale float64
	trailWidthScale  float64
	pulseSpeed       float64
	spark            bool
	sparkColor       [3]int
	// style selects the procedural pixel-particle body/trail: "ember" (fire -
	// rising flame motes), "shard" (water/ice - crisp falling crystals), or ""
	// (legacy solid-core + line trail). Set by school in spellFxProfile.
	style string
}

func mixColor(a, b [3]int, t float64) [3]int {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	out := [3]int{}
	for i := 0; i < 3; i++ {
		out[i] = int(float64(a[i])*(1-t) + float64(b[i])*t)
		if out[i] < 0 {
			out[i] = 0
		}
		if out[i] > 255 {
			out[i] = 255
		}
	}
	return out
}

func (r *Renderer) spellFxProfile(spellKey string, base [3]int) projectileFxProfile {
	profile := projectileFxProfile{
		glowColor:        mixColor(base, [3]int{255, 255, 255}, 0.35),
		trailColor:       mixColor(base, [3]int{255, 255, 255}, 0.2),
		glowScale:        1.4,
		trailLengthScale: 1.2,
		trailWidthScale:  0.35,
		pulseSpeed:       1.0,
		spark:            false,
		sparkColor:       [3]int{255, 255, 255},
	}

	if def, ok := config.GetSpellDefinition(spellKey); ok {
		switch convertToMonsterDamageType(def.School) {
		case monster.DamageFire:
			profile.glowColor = [3]int{255, 140, 60}
			profile.trailColor = [3]int{255, 210, 120}
			profile.glowScale = 1.8
			profile.trailLengthScale = 1.6
			profile.trailWidthScale = 0.4
			profile.pulseSpeed = 1.4
			profile.spark = true
			profile.sparkColor = [3]int{255, 220, 160}
			profile.style = "ember"
		case monster.DamageWater:
			profile.style = "shard"
			profile.glowColor = [3]int{90, 170, 255}
			profile.trailColor = [3]int{150, 220, 255}
			profile.glowScale = 1.5
			profile.trailLengthScale = 1.2
			profile.trailWidthScale = 0.4
			profile.pulseSpeed = 1.0
		case monster.DamageAir:
			profile.glowColor = [3]int{210, 240, 255}
			profile.trailColor = [3]int{230, 255, 255}
			profile.glowScale = 1.6
			profile.trailLengthScale = 1.4
			profile.trailWidthScale = 0.3
			profile.pulseSpeed = 1.3
			profile.spark = true
			profile.sparkColor = [3]int{240, 255, 255}
		case monster.DamageEarth:
			profile.glowColor = [3]int{140, 200, 120}
			profile.trailColor = [3]int{190, 220, 140}
			profile.glowScale = 1.4
			profile.trailLengthScale = 1.1
			profile.trailWidthScale = 0.45
			profile.pulseSpeed = 0.9
		case monster.DamageDark:
			profile.glowColor = [3]int{170, 90, 220}
			profile.trailColor = [3]int{210, 140, 255}
			profile.glowScale = 1.7
			profile.trailLengthScale = 1.3
			profile.trailWidthScale = 0.35
			profile.pulseSpeed = 1.5
			profile.spark = true
			profile.sparkColor = [3]int{210, 160, 255}
			profile.style = "dark" // sinking violet motes (not the legacy square)
		case monster.DamageLight:
			profile.glowColor = [3]int{255, 240, 150}
			profile.trailColor = [3]int{255, 255, 210}
			profile.glowScale = 1.7
			profile.trailLengthScale = 1.3
			profile.trailWidthScale = 0.35
			profile.pulseSpeed = 1.2
			profile.spark = true
			profile.sparkColor = [3]int{255, 255, 220}
		case monster.DamageBody:
			profile.glowColor = [3]int{160, 255, 180}
			profile.trailColor = [3]int{210, 255, 220}
			profile.glowScale = 1.4
			profile.trailLengthScale = 1.1
			profile.trailWidthScale = 0.4
			profile.pulseSpeed = 1.0
		case monster.DamageMind:
			profile.glowColor = [3]int{180, 200, 255}
			profile.trailColor = [3]int{210, 230, 255}
			profile.glowScale = 1.5
			profile.trailLengthScale = 1.2
			profile.trailWidthScale = 0.35
			profile.pulseSpeed = 1.1
		case monster.DamageSpirit:
			profile.glowColor = [3]int{220, 190, 255}
			profile.trailColor = [3]int{235, 210, 255}
			profile.glowScale = 1.6
			profile.trailLengthScale = 1.2
			profile.trailWidthScale = 0.35
			profile.pulseSpeed = 1.2
			profile.spark = true
			profile.sparkColor = [3]int{240, 220, 255}
		}
		// Signature spells override the school default with a bespoke body
		// renderer (graphics.projectile_fx -> spellFxStyleKinds).
		if def.Graphics != nil && def.Graphics.ProjectileFx != "" {
			profile.style = def.Graphics.ProjectileFx
		}
	}
	return profile
}

func (r *Renderer) weaponFxProfile(weaponDef *config.WeaponDefinitionConfig) projectileFxProfile {
	base := [3]int{200, 200, 200}
	if weaponDef != nil && weaponDef.Graphics != nil {
		base = weaponDef.Graphics.Color
	}
	profile := projectileFxProfile{
		glowColor:        mixColor(base, [3]int{255, 255, 255}, 0.3),
		trailColor:       mixColor(base, [3]int{255, 255, 255}, 0.15),
		glowScale:        1.2,
		trailLengthScale: 1.3,
		trailWidthScale:  0.3,
		pulseSpeed:       0.9,
		spark:            false,
		sparkColor:       [3]int{255, 255, 255},
	}

	if weaponDef != nil {
		switch strings.ToLower(strings.TrimSpace(weaponDef.Category)) {
		case "bow":
			profile.trailLengthScale = 1.8
			profile.trailWidthScale = 0.25
			profile.glowScale = 1.1
		case "throwing", "dagger", "knife":
			profile.trailLengthScale = 1.0
			profile.trailWidthScale = 0.4
			profile.glowScale = 1.3
			profile.spark = true
		case "staff":
			profile.glowScale = 1.8
			profile.trailLengthScale = 1.3
			profile.trailWidthScale = 0.45
			profile.pulseSpeed = 1.3
			profile.spark = true
		}
		switch strings.ToLower(weaponDef.BonusStat) {
		case "might":
			profile.glowColor = mixColor(profile.glowColor, [3]int{255, 100, 80}, 0.35)
			profile.trailColor = mixColor(profile.trailColor, [3]int{255, 150, 120}, 0.25)
		case "accuracy":
			profile.glowColor = mixColor(profile.glowColor, [3]int{220, 240, 255}, 0.35)
			profile.trailColor = mixColor(profile.trailColor, [3]int{230, 245, 255}, 0.25)
		case "intellect":
			profile.glowColor = mixColor(profile.glowColor, [3]int{180, 140, 255}, 0.35)
			profile.trailColor = mixColor(profile.trailColor, [3]int{200, 170, 255}, 0.25)
		case "personality":
			profile.glowColor = mixColor(profile.glowColor, [3]int{255, 180, 220}, 0.35)
			profile.trailColor = mixColor(profile.trailColor, [3]int{255, 200, 230}, 0.25)
		}
		// Magical weapons share the authored palette between flight and impact.
		// The school supplies a fallback when no colour was authored.
		if weaponDef.ProjectileSchool != "" {
			c := weaponImpactColor(weaponDef)
			profile.glowColor = mixColor(c, [3]int{255, 255, 255}, 0.25)
			profile.trailColor = mixColor(c, [3]int{255, 255, 255}, 0.45)
			profile.sparkColor = mixColor(c, [3]int{255, 255, 255}, 0.55)
			profile.spark = true
			profile.style = "arcane"
		}
	}
	return profile
}

// additiveGlowBlend accumulates light for non-premultiplied glow effects.
// Solid bodies and mirror debris use source-over; premultiplied shaders use
// weaponShaderBlend to select BlendLighter for emission:
// src-srcAlpha + dst, so overlapping glows accumulate into brighter light.
var additiveGlowBlend = ebiten.Blend{
	BlendFactorSourceRGB:        ebiten.BlendFactorSourceAlpha,
	BlendFactorSourceAlpha:      ebiten.BlendFactorSourceAlpha,
	BlendFactorDestinationRGB:   ebiten.BlendFactorOne,
	BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
	BlendOperationRGB:           ebiten.BlendOperationAdd,
	BlendOperationAlpha:         ebiten.BlendOperationAdd,
}

// softGlowSize is the resolution of the radial-gradient glow texture.
const softGlowSize = 64

// ensureSoftGlow lazily builds the radial-gradient white texture (premultiplied
// alpha: opaque centre fading smoothly to transparent at the edge).
func (r *Renderer) ensureSoftGlow() *ebiten.Image {
	if r.softGlowImg != nil {
		return r.softGlowImg
	}
	const n = softGlowSize
	buf := make([]byte, 4*n*n)
	c := float64(n-1) / 2
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			dx := (float64(x) - c) / c
			dy := (float64(y) - c) / c
			d := math.Hypot(dx, dy)
			f := 1.0 - d
			if f < 0 {
				f = 0
			}
			f = f * f // soft falloff
			v := byte(f * 255)
			i := (y*n + x) * 4
			buf[i], buf[i+1], buf[i+2], buf[i+3] = v, v, v, v // premultiplied white
		}
	}
	img := ebiten.NewImage(n, n)
	img.WritePixels(buf)
	r.softGlowImg = img
	return img
}

// drawGlowSprite draws a soft ROUND glow of diameter `size` centred at (x,y),
// tinted by rgb at the given alpha. Same additive convention as drawGlowRect but
// with the radial-gradient texture so it isn't a hard square.
//
// FILTERING IS LOAD-BEARING: small particles shrink this 64px gradient to a
// handful of pixels, and the default nearest sampler then picks single texels -
// the soft falloff is gone and every mote renders as a flat square block. Linear
// (mipmapped on the downscale) is what keeps a 4px glow round.
func (r *Renderer) drawGlowSprite(screen *ebiten.Image, x, y, size float64, rgb [3]int, alpha float64, blend ebiten.Blend) {
	if size <= 0 || alpha <= 0 {
		return
	}
	src := r.ensureSoftGlow()
	s := size / float64(softGlowSize)
	opts := &r.glowOpts
	opts.GeoM.Reset()
	opts.GeoM.Scale(s, s)
	opts.GeoM.Translate(x-size/2, y-size/2)
	opts.ColorScale.Reset()
	opts.ColorScale.Scale(
		float32(rgb[0])/255,
		float32(rgb[1])/255,
		float32(rgb[2])/255,
		float32(alpha),
	)
	opts.Blend = blend
	opts.Filter = ebiten.FilterLinear
	worldDrawImage(screen, src, opts)
}

func (r *Renderer) drawGlowRect(screen *ebiten.Image, x, y, size float64, rgb [3]int, alpha float64, blend ebiten.Blend) {
	if size <= 0 || alpha <= 0 {
		return
	}
	opts := &r.glowOpts // reused; reset the fields we set below
	opts.GeoM.Reset()
	opts.GeoM.Scale(size, size)
	opts.GeoM.Translate(x-size/2, y-size/2)
	opts.ColorScale.Reset()
	opts.ColorScale.Scale(
		float32(rgb[0])/255,
		float32(rgb[1])/255,
		float32(rgb[2])/255,
		float32(alpha),
	)
	opts.Blend = blend
	opts.Filter = ebiten.FilterNearest // 1x1 quad: pin it so glowOpts cannot inherit a filter
	worldDrawImage(screen, r.whiteImg, opts)
}

func (r *Renderer) getMonsterSprite(mon *monster.Monster3D) (*ebiten.Image, bool) {
	if sprite, flip := r.specialMotionSprite(mon, false); sprite != nil {
		return sprite, flip
	}
	spriteName := mon.GetSpriteType()
	// A striking monster with a dedicated attack sheet plays it as a one-shot
	// over the strike window; monsters without one hold the resting walk frame.
	if mon.AttackAnimFrames > 0 {
		if anim, flip := r.getMonsterDirectionalAnimation(spriteName, mon, "attacking"); anim != nil && len(anim.Frames) > 0 {
			return r.attackAnimFrameImage(anim, mon), flip
		}
	}
	anim, flip := r.getMonsterDirectionalAnimation(spriteName, mon, "walking")
	if anim != nil && len(anim.Frames) > 0 {
		return r.monsterAnimFrameImage(anim, mon), flip
	}
	return r.game.sprites.GetSprite(spriteName), false
}

// monsterStrikeProgress is how far a monster is through its attack animation,
// 0 at rest.
func (r *Renderer) monsterStrikeProgress(mon *monster.Monster3D) float64 {
	if mon.AttackAnimFrames <= 0 {
		return 0
	}
	total := max(1, r.game.monsterAttackAnimationDuration(mon))
	return math.Max(0, 1-float64(mon.AttackAnimFrames)/float64(total))
}

// attackAnimFrameImage sweeps an attack animation ONCE across the strike window:
// AttackAnimFrames counts down from MonsterAttackAnimFrames to 0, mapped to
// frames 0..n-1. Like a TB walk cycle, the strike plays start to
// finish so a wind-up/release reads correctly.
func (r *Renderer) attackAnimFrameImage(anim *graphics.SpriteAnimation, mon *monster.Monster3D) *ebiten.Image {
	n := len(anim.Frames)
	if n <= 1 {
		return anim.Frames[0]
	}
	total := int64(r.game.monsterAttackAnimationDuration(mon))
	if total < 1 {
		total = 1
	}
	elapsed := total - int64(mon.AttackAnimFrames)
	if elapsed < 0 {
		elapsed = 0
	}
	idx := int(elapsed * int64(n) / total)
	if idx >= n {
		idx = n - 1
	}
	return anim.Frames[idx]
}

// monsterAnimFrameImage plays actual movement as an RT loop or one TB step.
// A full step takes priority over either kind of resting animation.
func (r *Renderer) monsterAnimFrameImage(anim *graphics.SpriteAnimation, mon *monster.Monster3D) *ebiten.Image {
	elapsed, moving := r.monsterWalkElapsed(mon)
	period := int64(r.monsterWalkTicksPerFrame())
	frame := elapsed / period
	if moving && (!r.game.turnBasedMode || frame < int64(len(anim.Frames))) {
		return anim.Frames[int(frame%int64(len(anim.Frames)))]
	}
	if mon.TBIdle != nil && r.game.turnBasedMode {
		rest := r.game.monsterGlides[mon]
		waited := r.game.frameCount - rest.restSince
		if moving {
			// A TB step may finish after the positional slide.
			waited = min(waited, elapsed-period*int64(len(anim.Frames)))
		}
		if rest.seen == r.game.frameCount && r.game.monsterAtRest(mon) {
			if idle := r.monsterIdleFrame(mon, anim, waited); idle != nil {
				return idle
			}
		}
	}
	// An attack without its own sheet still holds the first walking frame.
	// Fish and scripted set pieces retain their separate presentation rules;
	// an authored inert prop keeps its idle loop.
	if mon.AnimateWhenIdle && mon.IsAlive() && (mon.Inert || !mon.IsInertSetPiece()) && !mon.IsFish() && mon.AttackAnimFrames == 0 {
		frame = r.game.frameCount / period
		return anim.Frames[int(frame%int64(len(anim.Frames)))]
	}
	return anim.Frames[0]
}

// getMonsterStandeeSprite returns the current walk frame from a fixed,
// world-deterministic animation set plus whether that art is drawn facing
// left. Picking walking_l vs walking_r by screen slide is the billboard
// path's trick; a standee uses ONE art set and mirrors by world heading,
// otherwise the two independent flips combine into backwards walking.
func (r *Renderer) getMonsterStandeeSprite(mon *monster.Monster3D) (*ebiten.Image, bool) {
	if sprite, left := r.specialMotionSprite(mon, true); sprite != nil {
		return sprite, left
	}
	name := mon.GetSpriteType()
	// A striking monster with an attack sheet sweeps it once over the strike;
	// otherwise the walk set (mirrored by world heading upstream).
	if mon.AttackAnimFrames > 0 {
		if anim := r.game.sprites.GetAnimation(name, "attacking_r"); anim != nil && len(anim.Frames) > 0 {
			return r.attackAnimFrameImage(anim, mon), false
		}
		if anim := r.game.sprites.GetAnimation(name, "attacking_l"); anim != nil && len(anim.Frames) > 0 {
			return r.attackAnimFrameImage(anim, mon), true
		}
	}
	if anim := r.game.sprites.GetAnimation(name, "walking_r"); anim != nil && len(anim.Frames) > 0 {
		return r.monsterAnimFrameImage(anim, mon), false
	}
	if anim := r.game.sprites.GetAnimation(name, "walking_l"); anim != nil && len(anim.Frames) > 0 {
		return r.monsterAnimFrameImage(anim, mon), true
	}
	return r.game.sprites.GetSprite(name), false
}

// standeeMirrorFor decides whether a standee's texture must be mirrored so the
// depicted creature faces its walk direction on screen: it compares the token
// plane's on-screen U direction (sDot) with the heading's on-screen direction
// (dDot). decisive=false while the heading points at/away from the camera
// (|dDot| small) - the caller keeps the previous mirror so it can't flicker
// mid-charge.
func standeeMirrorFor(camAngle, standeeYaw, direction float64, artFacesLeft bool) (mirror, decisive bool) {
	camRightX := -math.Sin(camAngle)
	camRightY := math.Cos(camAngle)
	sDot := math.Cos(standeeYaw)*camRightX + math.Sin(standeeYaw)*camRightY
	dDot := math.Cos(direction)*camRightX + math.Sin(direction)*camRightY
	if math.Abs(dDot) <= 0.1 {
		return false, false
	}
	return ((sDot > 0) != (dDot > 0)) != artFacesLeft, true
}

func (r *Renderer) monsterScreenDir(mon *monster.Monster3D) (int, bool) {
	moveX := math.Cos(mon.Direction)
	moveY := math.Sin(mon.Direction)
	if moveX == 0 && moveY == 0 {
		return 0, false
	}
	camRightX := -math.Sin(r.game.camera.Angle)
	camRightY := math.Cos(r.game.camera.Angle)
	right := moveX*camRightX + moveY*camRightY
	if math.Abs(right) < 0.01 {
		return 0, false
	}
	if right > 0 {
		return 1, true
	}
	return -1, true
}

// getMonsterDirectionalAnimation returns the "<animType>_r"/"<animType>_l"
// animation (walking, attacking, ...) picked by which way the monster slides on
// screen, plus whether the art must be mirrored. Falls back to either direction
// when the monster has no clear left/right on-screen motion.
func (r *Renderer) getMonsterDirectionalAnimation(spriteName string, mon *monster.Monster3D, animType string) (*graphics.SpriteAnimation, bool) {
	rKey, lKey := animType+"_r", animType+"_l"
	if dir, ok := r.monsterScreenDir(mon); ok {
		if dir > 0 {
			if anim := r.game.sprites.GetAnimation(spriteName, rKey); anim != nil && len(anim.Frames) > 0 {
				return anim, false
			}
			if anim := r.game.sprites.GetAnimation(spriteName, lKey); anim != nil && len(anim.Frames) > 0 {
				return anim, true
			}
		} else {
			if anim := r.game.sprites.GetAnimation(spriteName, lKey); anim != nil && len(anim.Frames) > 0 {
				return anim, false
			}
			if anim := r.game.sprites.GetAnimation(spriteName, rKey); anim != nil && len(anim.Frames) > 0 {
				return anim, true
			}
		}
	}
	// No clear left/right direction: fall back to any available directional animation.
	if anim := r.game.sprites.GetAnimation(spriteName, rKey); anim != nil && len(anim.Frames) > 0 {
		return anim, false
	}
	if anim := r.game.sprites.GetAnimation(spriteName, lKey); anim != nil && len(anim.Frames) > 0 {
		return anim, false
	}
	return nil, false
}

// SpriteType identifies the type of sprite for unified rendering
type SpriteType int

const (
	SpriteTypeEnvironment SpriteType = iota
	SpriteTypeTree
	SpriteTypeMonster
	SpriteTypeNPC
	SpriteTypeGroundContainer
	SpriteTypeWallTorch
	SpriteTypeMonsterCorpse
	SpriteTypeZoneEffect
	SpriteTypeTileCurtain
	SpriteTypeProjectile
	SpriteTypeTechniqueHit
)

// UnifiedSpriteRenderData holds data for rendering any sprite type in a unified sorted pass
type UnifiedSpriteRenderData struct {
	spriteType SpriteType
	screenX    int
	screenY    int
	spriteSize int
	// Float-precision metrics (screen-X center, size, floor-anchor BOTTOM).
	// Draw paths use these so distant sprites move subpixel-smoothly; the
	// truncated ints above remain for hit spans and the depth-buffer test
	// (independently truncated edges hop +/-1px out of phase - a visible
	// shake on 40-tile open-world sightlines).
	screenXF  float64
	sizeF     float64
	bottomF   float64
	depthPerp float64 // Camera-space perpendicular depth (for z-buffer comparison)
	// paintAhead moves only the painter key toward the camera (paintDepth);
	// geometry and occlusion keep depthPerp.
	paintAhead float64
	distance   float64
	sprite     *ebiten.Image
	// Resolved authored variant from the map cache. Keeping this beside sprite
	// prevents the draw path from rediscovering the same variant every frame.
	spriteName string
	// Environment/Tree specific
	tileX    int
	tileY    int
	tileType world.TileType3D
	// Every crossed tile expands into one entry per arm (four for a cross) at
	// every distance. The painter pass can place other objects between the
	// far/near arms.
	// treeCenterDepth remains the projection depth used to build every arm;
	// depthPerp becomes only that arm's global sort key.
	treeArmOnly     bool
	treeArmIndex    int
	treeArmOrder    int // treeArm.order
	treeArmSlab     int
	treeArmSide     int8 // treeArm.side
	treeArmLo       int
	treeArmHi       int
	treeCenterDepth float64
	// panelArms is non-zero on a linked-panel tile: the arms it raises.
	panelArms panelArms
	// Monster specific
	monster          *monster.Monster3D
	monsterPickIndex int  // index in this completed frame, or -1 when culled
	monsterFlip      bool // billboard fallback: mirror the chosen directional sheet
	// Standee art has one deterministic authored facing; world heading supplies
	// the runtime mirror. Keeping it beside the selected frame prevents collect
	// and draw from resolving two different animation sheets.
	monsterArtFacesLeft bool
	monsterRenderX      float64
	monsterRenderY      float64
	// NPC specific
	npc *character.NPC
	// buildingSegment indexes the footprint tile this entry draws for a
	// grid-span facade. A long slab breaks the whole-sprite painter sort (a
	// nearer dune behind the facade's center still stands in front of its far
	// end), so the collector emits one entry PER footprint tile, each sorted at
	// its own tile depth and drawn column-clipped to that tile.
	buildingSegment int
	// Ground container (loot bag / treasure chest) specific
	groundContainer *GroundContainer
	corpse          *monsterCorpse
}

// Near-tree LOD. A tree is collected once PER screen column it covers (treeHits),
// and each of those redraws the ENTIRE tree sprite (drawTreeSprite isn't a 1px
// slice). At 1 ray/pixel a point-blank tree spans the whole screen -> that many
// full-sprite redraws -> the FPS cliff when pressed into a forest tree. For trees
// within nearTreeLODTiles we keep only 1 of every `stride` columns. A FIXED stride
// isn't enough at point-blank (1-in-4 of ~1920 columns is still ~480 full-screen
// draws), so the stride GROWS as distance shrinks (~ nearTreeDist/distance): the
// columns a tree covers scale ~1/distance, so this keeps the kept-column count -
// and thus the draw count - roughly flat all the way in. Each kept draw is still
// the whole sprite, so the tree looks the same. Far trees stay at full density.
const (
	nearTreeLODTiles     = 3  // apply the thinning only within this many tiles
	nearTreeLODStride    = 4  // base stride at the near edge (nearTreeLODTiles out)
	nearTreeLODMaxStride = 32 // clamp: point-blank keeps ~screenWidth/this columns
)

const (
	tbFrontDiagonalMonsterForwardTiles = 1.05
	tbFrontDiagonalMonsterLateralTiles = 0.28
)

// monsterVisualPosition is where a monster is DRAWN: usually its true spot, but a
// turn-based front-diagonal melee neighbour is "pulled" to read as in-front-of-you
// rather than sliding to the screen edge. The pull geometry lives in ONE place -
// CombatSystem.pulledFrontSlot - shared with the combat resolver so the sprite and
// the hit can't drift apart. Only a genuinely PULLED slot moves the sprite.
func (r *Renderer) monsterVisualPosition(mon *monster.Monster3D) (float64, float64) {
	if mon == nil {
		return 0, 0
	}
	// The on-screen anchor (pulled slot + banded-stack fan) is owned by
	// combat.monsterVisualPos so impact/splash FX land on the same spot.
	if r != nil && r.game != nil && r.game.combat != nil {
		return r.game.combat.monsterVisualPos(mon)
	}
	if r != nil && r.game != nil && r.game.config != nil {
		ox, oy := r.game.monsterVisualStackOffset(mon, mon.X, mon.Y)
		return mon.X + ox, mon.Y + oy
	}
	return mon.X, mon.Y
}

// monsterHitShakeSizePx clamps the sprite size that scales the on-hit shudder so
// huge sprites don't jolt unboundedly every frame (see MonsterHitShakeMaxRefPx).
func monsterHitShakeSizePx(spriteSize int) float64 {
	if s := float64(spriteSize); s < MonsterHitShakeMaxRefPx {
		return s
	}
	return MonsterHitShakeMaxRefPx
}

// monsterHitRattle is a struck monster's sideways shudder as a fraction of its
// sprite size: it decays with the red flash and flips sides from the monster's
// own hit, so monsters struck apart do not rattle in step. Zero without a flash.
func (r *Renderer) monsterHitRattle(m *monster.Monster3D) float64 {
	if m == nil || m.HitTintFrames <= 0 {
		return 0
	}
	f := min(1, float64(m.HitTintFrames)/float64(r.game.monsterHitFlashFrames()))
	return jitterSign(float64(m.HitTintFrames)/float64(r.game.tickRate())) * f * MonsterHitShakeAmplitudeFrac
}

func cardinalForwardFromAngle(angle float64) (int, int) {
	c, s := math.Cos(angle), math.Sin(angle)
	if math.Abs(c) >= math.Abs(s) {
		if c < 0 {
			return -1, 0
		}
		return 1, 0
	}
	if s < 0 {
		return 0, -1
	}
	return 0, 1
}

// cullAndProject applies the shared sprite-collection cull: near/far distance
// against squared thresholds (minDistSq 0 disables the near cull) and
// behind-camera rejection via camera-space depth. Returns the euclidean
// distance and perpendicular depth on success.
func cullAndProject(x, y, camX, camY, camDirX, camDirY, minDistSq, viewDistSq float64) (distance, depthPerp float64, ok bool) {
	dx := x - camX
	dy := y - camY
	distanceSq := dx*dx + dy*dy
	if distanceSq < minDistSq || distanceSq > viewDistSq {
		return 0, 0, false
	}
	depthPerp = dx*camDirX + dy*camDirY
	if depthPerp <= 0 {
		return 0, 0, false
	}
	return math.Sqrt(distanceSq), depthPerp, true
}

// crossedTreeRenderData is the shared visibility/projection path for both the
// real unified-sprite collector and the one-time map-load standee warmup. The
// camera basis is supplied by the caller so a frame computes sin/cos only once.
func (r *Renderer) crossedTreeRenderData(td *TransparentSpriteData, camX, camY, camDirX, camDirY, viewDistSq float64) (UnifiedSpriteRenderData, bool) {
	if td == nil || r.game == nil {
		return UnifiedSpriteRenderData{}, false
	}
	dx, dy := td.worldX-camX, td.worldY-camY
	distanceSq := dx*dx + dy*dy
	if distanceSq > viewDistSq {
		return UnifiedSpriteRenderData{}, false
	}
	// An arm reaches ahead of the tile centre, so the tile stays while that
	// reach is in front of the camera. Its size is then measured at a point
	// pushed forward to a safe depth: the slab takes its pose from the tile and
	// only its vertical scale from (depth, size, bottom), which any depth on
	// the same sight line gives alike.
	reach := r.crossReachWorld(td)
	depthPerp := dx*camDirX + dy*camDirY
	if depthPerp <= -reach {
		return UnifiedSpriteRenderData{}, false
	}
	measureX, measureY := td.worldX, td.worldY
	if depthPerp < reach {
		push := reach - depthPerp
		measureX, measureY, depthPerp = measureX+camDirX*push, measureY+camDirY*push, reach
	}
	distance := math.Sqrt(distanceSq)
	screenXf, bottomF, sizeF, visible := r.game.renderHelper.CalculateEnvironmentSpriteMetricsF(
		measureX, measureY, math.Hypot(measureX-camX, measureY-camY), td.tileType, 1.0,
	)
	if !visible {
		return UnifiedSpriteRenderData{}, false
	}
	return UnifiedSpriteRenderData{
		spriteType: SpriteTypeTree,
		screenX:    int(screenXf),
		screenY:    int(bottomF) - int(sizeF),
		spriteSize: int(sizeF),
		screenXF:   screenXf,
		sizeF:      sizeF,
		bottomF:    bottomF,
		depthPerp:  depthPerp,
		distance:   distance,
		spriteName: td.spriteName,
		tileX:      td.tileX,
		tileY:      td.tileY,
		tileType:   td.tileType,
		panelArms:  td.panelArms,
	}, true
}

func (r *Renderer) splitCrossedTreesForPainterOrder(sprites []UnifiedSpriteRenderData, start, end int) []UnifiedSpriteRenderData {
	if start < 0 {
		start = 0
	}
	if end > len(sprites) {
		end = len(sprites)
	}
	if start >= end {
		return sprites
	}

	tileSize := float64(r.game.config.GetTileSize())
	for i := start; i < end; i++ {
		tree := sprites[i]
		if tree.spriteType != SpriteTypeTree {
			continue
		}
		worldX, worldY := TileCenterFromTile(tree.tileX, tree.tileY, tileSize)
		layout := r.crossLayoutOf(tree, r.spriteFootprintWorld(r.crossedProjectedWidth(tree), tree.depthPerp))
		// EVERY cross splits, unconditionally: the four center-to-corner arms
		// are disjoint in 3D, so with each arm depth-sorted globally, crosses
		// occlude each other (and everything else) exactly. Gating the split on
		// a nearby-overlap scan left cross-vs-cross order to one whole-entry
		// depth key, which is wrong the moment two crowns overlap on screen.
		arms, count, ok := r.crossedStandeeArms(worldX, worldY, layout)
		if !ok {
			continue
		}

		tree.treeCenterDepth = tree.depthPerp
		for armIndex, arm := range arms[:count] {
			part := tree
			part.treeArmOnly = true
			part.treeArmIndex = armIndex
			part.treeArmOrder = arm.order
			part.treeArmSlab = arm.slabIdx
			part.treeArmSide = arm.side
			part.treeArmLo, part.treeArmHi = arm.lo, arm.hi
			part.depthPerp = arm.depth
			if armIndex == 0 {
				sprites[i] = part
			} else {
				sprites = append(sprites, part)
			}
		}
	}
	return sprites
}

// paintDepth is the painter sort key; see paintAhead.
func (s *UnifiedSpriteRenderData) paintDepth() float64 {
	return s.depthPerp - s.paintAhead
}

// paintDepthTie is how far apart, in world pixels, two painter depths may lie
// and still be one depth. Geometry that is level in depth (a view along a grid
// axis, as turn-based mode always has, puts a column of tile-centred scenery
// and the paired arms of every cross at one depth) comes out of the float
// maths a few last bits apart, and those bits change with each camera
// position: compared exactly, such pairs swap back and forth while the party
// glides. Far below any visible depth difference.
//
// The tie is not transitive: objects strung 1e-6 apart in a chain may order
// differently from frame to frame. Only depths that close can, and no draw
// shows which of them is in front. Rounding depths to a grid would be
// transitive but splits a level group whenever its float bits straddle a grid
// line, which brings the swapping back.
const paintDepthTie = 1e-6

// comparePaintDepth orders two painter depths: negative when a is farther and
// paints first, zero when they lie within paintDepthTie.
func comparePaintDepth(a, b float64) int {
	if math.Abs(a-b) <= paintDepthTie {
		return 0
	}
	return cmp.Compare(b, a)
}

// spritePaintKey is what the painter order reads of a sprite, with its place
// in the collected list.
type spritePaintKey struct {
	paint, depth               float64
	tileY, tileX, screenX, arm int
	index                      int
}

// compareSpritePaintKeys is the painter order, far to near. What the depths
// leave equal is settled by the tile, the screen column, the arm's order in
// its cross (treeArm.order) and the place in the list. A move without a turn
// reverses none of them, since two objects at one depth keep their
// left-to-right order - but for the level arms of a cross, which change
// places once the camera has passed dead ahead of it.
func compareSpritePaintKeys(a, b spritePaintKey) int {
	if c := comparePaintDepth(a.paint, b.paint); c != 0 {
		return c
	}
	// Monsters pulled onto one key keep their own depth order.
	if c := comparePaintDepth(a.depth, b.depth); c != 0 {
		return c
	}
	if c := cmp.Compare(a.tileY, b.tileY); c != 0 {
		return c
	}
	if c := cmp.Compare(a.tileX, b.tileX); c != 0 {
		return c
	}
	if c := cmp.Compare(a.screenX, b.screenX); c != 0 {
		return c
	}
	if c := cmp.Compare(a.arm, b.arm); c != 0 {
		return c
	}
	return cmp.Compare(a.index, b.index)
}

// sortSpritesForPainting returns the sprites back to front by
// compareSpritePaintKeys. It sorts small keys and moves each sprite record
// once: a record is several hundred bytes, and the sort used to copy two per
// comparison.
func (r *Renderer) sortSpritesForPainting(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	keys := r.spritePaintKeys[:0]
	for i := range sprites {
		s := &sprites[i]
		keys = append(keys, spritePaintKey{s.paintDepth(), s.depthPerp, s.tileY, s.tileX, s.screenX, s.treeArmOrder, i})
	}
	slices.SortFunc(keys, compareSpritePaintKeys)
	sorted := r.sortedSprites[:0]
	for _, key := range keys {
		sorted = append(sorted, sprites[key.index])
	}
	r.spritePaintKeys, r.sortedSprites = keys, sprites[:0]
	return sorted
}

// drawAllSpritesSorted collects scenery, actors, fields and tile markers
// and renders them together by depth for proper transparency and occlusion.
func (r *Renderer) drawAllSpritesSorted(screen *ebiten.Image) {
	r.crossedGeometry.begin()
	defer r.crossedGeometry.end()
	// Reuse pre-allocated buffer
	r.beginMonsterPickFrame()
	sprites := r.unifiedSprites[:0]
	r.sceneryPropFronts = r.sceneryPropFronts[:0]

	// Camera properties for frustum culling
	camX := r.game.camera.X
	camY := r.game.camera.Y
	camAngle := r.game.camera.Angle
	viewDistSq := r.game.camera.ViewDist * r.game.camera.ViewDist

	// Precompute camera direction for camera-space depth calculations
	camDirX := math.Cos(camAngle)
	camDirY := math.Sin(camAngle)

	// Get player's current tile for sprite culling
	playerTileX, playerTileY := r.game.GetPlayerTilePosition()
	tileSize := float64(r.game.config.GetTileSize())
	fadeEnd := r.game.config.Graphics.WalkablePropFade.ToTiles * tileSize

	// 1. Collect transparent environment sprites (ferns, mushrooms)
	if world.GlobalTileManager != nil {
		for _, i := range r.propSpatial.query(r.transparentSpritesCache, camX, camY, r.game.camera.ViewDist, tileSize) {
			spriteData := &r.transparentSpritesCache[i]

			// Wall-mounted decorations render on the ADJACENT wall, so the party
			// standing in their own tile is within one tile of the anchor - same
			// exemption wall-mounted NPCs get: no on-tile skip, no near-cull, or the
			// decoration vanishes the moment you walk up to it.
			wallMounted := world.GlobalTileManager != nil && world.GlobalTileManager.IsWallMounted(spriteData.tileType)
			if !wallMounted && spriteData.tileX == playerTileX && spriteData.tileY == playerTileY {
				continue
			}
			// Walkable scenery has faded out by fadeEnd and is culled there, so it
			// never smears across the screen. Solid and wall-mounted props never
			// near-cull: an impassable object that vanishes at point-blank reads
			// as an invisible wall (the planks pile).
			near := 0.0
			if walkablePropFades(spriteData.tileType) {
				near = fadeEnd * fadeEnd
			}
			// Wall-mounted decorations are drawn on the adjacent wall (wallStickPose),
			// so cull/size from there - the tile centre culls when you stand on it.
			// Same effective-position rule as npcEffectivePos.
			ex, ey := spriteData.worldX, spriteData.worldY
			if wallMounted {
				if r.game.config.Graphics.Standee.Enabled {
					if wx, wy, _, ok := r.game.wallStickPose(ex, ey); ok {
						ex, ey = wx, wy
					}
				}
			}
			distance, depthPerp, ok := cullAndProject(ex, ey, camX, camY, camDirX, camDirY, near, viewDistSq)
			if !ok {
				continue
			}

			screenXf, bottomF, sizeF, visible := r.game.renderHelper.CalculateEnvironmentSpriteMetricsF(ex, ey, distance, spriteData.tileType, 1.0)
			if !visible {
				continue
			}

			var sprite *ebiten.Image
			if !isFireflySwarmTile(spriteData.tileType) {
				sprite = r.getProcessedSpriteByName(spriteData.tileType, spriteData.spriteName)
				if sprite == nil {
					continue
				}
			}

			spriteSize := int(sizeF)
			sprites = append(sprites, UnifiedSpriteRenderData{
				spriteType: SpriteTypeEnvironment,
				screenX:    int(screenXf),
				screenY:    int(bottomF) - spriteSize,
				spriteSize: spriteSize,
				screenXF:   screenXf,
				sizeF:      sizeF,
				bottomF:    bottomF,
				depthPerp:  depthPerp,
				sprite:     sprite,
				spriteName: spriteData.spriteName,
				tileX:      spriteData.tileX,
				tileY:      spriteData.tileY,
				tileType:   spriteData.tileType,
			})
		}
	}

	// 2. Add tree hits collected during raycasting. Near trees are thinned with a
	// distance-adaptive stride (see the nearTreeLOD note above): the closer the
	// tree, the more columns it covers and the harder we thin, so the draw count
	// stays bounded even pressed point-blank into it. Far trees keep every column.
	nearTreeDist := float64(nearTreeLODTiles) * float64(r.game.config.GetTileSize())
	for _, tree := range r.treeHits {
		if tree.distance <= nearTreeDist {
			stride := nearTreeLODStride
			if tree.distance > 1 {
				// ~ 1/distance; == nearTreeLODStride at the near edge, grows as you close in.
				if s := int(float64(nearTreeLODStride) * nearTreeDist / tree.distance); s > stride {
					stride = s
				}
			} else {
				stride = nearTreeLODMaxStride // point-blank (distance ~0): max thinning
			}
			if stride > nearTreeLODMaxStride {
				stride = nearTreeLODMaxStride
			}
			if tree.screenX%stride != 0 {
				continue
			}
		}
		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType: SpriteTypeTree,
			screenX:    tree.screenX,
			depthPerp:  tree.distance,
			tileType:   tree.tileType,
			tileX:      tree.tileX, tileY: tree.tileY,
			spriteName: r.selectEnvironmentSpriteName(tree.tileType, tree.tileX, tree.tileY),
		})
	}
	r.treeHits = r.treeHits[:0]

	// 2b. Crossed-standee trees (one entry per tree TILE). In this mode the DDA
	// skipped tree tiles, so treeHits is empty; trees are drawn as two crossed
	// standees, depth-sorted with everything else.
	crossedTreeStart := len(sprites)
	for _, i := range r.treeSpatial.query(r.treeTilesCache, camX, camY, r.game.camera.ViewDist, tileSize) {
		td := &r.treeTilesCache[i]
		// The per-tile test must match the DDA's skip, or a tile skipped there
		// and rejected here vanishes.
		if world.GlobalTileManager == nil ||
			!r.crossedTileDrawsAsStandee(world.GlobalTileManager.GetRenderType(td.tileType)) {
			continue
		}
		// No NEAR cull (unlike other standees): a tree must stay visible when
		// the player walks right up to it. Only the far view-distance cull
		// applies, and a tile whose arms all lie behind the camera drops.
		tree, ok := r.crossedTreeRenderData(td, camX, camY, camDirX, camDirY, viewDistSq)
		if !ok {
			continue
		}
		sprites = append(sprites, tree)
	}
	crossedTreeEnd := len(sprites)

	// 3. Collect monsters
	for _, mon := range r.game.GetCurrentWorld().Monsters {
		if !mon.IsAlive() {
			continue
		}

		renderX, renderY := r.monsterVisualPosition(mon)

		distance, depthPerp, ok := cullAndProject(renderX, renderY, camX, camY, camDirX, camDirY, 0, viewDistSq)
		if !ok {
			continue
		}

		sizeTiles := mon.GetSizeGameMultiplier()
		screenXf, bottomF, sizeF, visible := r.game.renderHelper.CalculateMonsterSpriteMetricsF(renderX, renderY, distance, sizeTiles)
		if !visible {
			continue
		}
		r.game.measureMonsterBody(mon)
		bottomF = visualAnchorFor(mon).bottom(r.game, depthPerp, bottomF, sizeF, screenXf)

		var sprite *ebiten.Image
		var flip, artFacesLeft bool
		if r.game.config.Graphics.Standee.Enabled {
			sprite, artFacesLeft = r.getMonsterStandeeSprite(mon)
		} else {
			sprite, flip = r.getMonsterSprite(mon)
		}

		spriteSize := int(sizeF)
		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType:          SpriteTypeMonster,
			screenX:             int(screenXf),
			screenY:             int(bottomF) - spriteSize,
			spriteSize:          spriteSize,
			screenXF:            screenXf,
			sizeF:               sizeF,
			bottomF:             bottomF,
			depthPerp:           depthPerp,
			sprite:              sprite,
			monster:             mon,
			monsterFlip:         flip,
			monsterArtFacesLeft: artFacesLeft,
			monsterRenderX:      renderX,
			monsterRenderY:      renderY,
		})
	}

	sprites = r.collectMonsterCorpses(sprites, camX, camY, camDirX, camDirY, viewDistSq)

	// 4. Collect NPCs
	for _, npc := range r.game.GetCurrentWorld().NPCs {
		if r.game.usesPropModel(npc) {
			continue // solid props enter the shared world-mesh painter
		}
		// Spriteless NPCs (e.g. invisible portal gates) render nothing - they
		// exist only as an interaction anchor; their tile shows through instead.
		if npc.Sprite == "" || npc.Sprite == "none" {
			continue
		}
		// Spent statues (hide_when_visited) vanish once used; kept in the world
		// only so their Visited state persists across saves.
		if r.game.npcAbsent(npc) {
			continue
		}
		// An open door is invisible (portcullis raised) - and non-interactive,
		// the focus/click resolvers share this same test.
		if r.game.npcDoorOpen(npc) {
			continue
		}
		// A grid-span facade (clock tower, pyramid) enters the painter sort PER
		// FOOTPRINT TILE (see UnifiedSpriteRenderData.buildingSegment) and is
		// NEVER gated on its anchor: standing on the footprint and turning the
		// anchor out of view must not vanish the building - like walls, it
		// culls per segment. A segment stays while ANY part of its slice lies
		// in front of the camera plane; its tile CENTER can sit at zero depth
		// with half the slice still visible, so the gate tests the slice's two
		// EDGE points. ONLY in standee mode - the billboard fallback draws the
		// whole facade per entry, so segmenting there would stack N copies.
		if npc.GridSpanTiles >= 2 && r.game.config.Graphics.Standee.Enabled {
			if _, _, byaw, okPose := r.game.buildingPose(npc); okPose {
				// Anchor-projected fields feed only sort tie-breaks; zero is
				// fine when the anchor sits behind the camera.
				var screenXf, bottomF, sizeF float64
				var screenX, screenY, spriteSize int
				ex, ey := r.game.npcEffectivePos(npc)
				if distance, _, okA := cullAndProject(ex, ey, camX, camY, camDirX, camDirY, 0, viewDistSq); okA {
					if sxf, bf, szf, vis := r.game.renderHelper.NPCSpriteMetricsF(npc, ex, ey, distance); vis {
						screenXf, bottomF, sizeF = sxf, bf, szf
						screenX, spriteSize = int(sxf), int(szf)
						screenY = int(bf) - spriteSize
					}
				}
				// Fetched for the first drawn segment only: a building out of
				// view must not request art of a region that is not resident.
				var sprite *ebiten.Image
				ts := float64(r.game.config.GetTileSize())
				dirX, dirY := math.Cos(byaw), math.Sin(byaw)
				for i, c := range r.game.buildingFootprintTiles(npc) {
					ddx, ddy := c[0]-camX, c[1]-camY
					if ddx*ddx+ddy*ddy > viewDistSq {
						continue
					}
					d1 := (ddx-dirX*ts/2)*camDirX + (ddy-dirY*ts/2)*camDirY
					d2 := (ddx+dirX*ts/2)*camDirX + (ddy+dirY*ts/2)*camDirY
					if d1 < 1.0 && d2 < 1.0 {
						continue // whole slice behind the camera plane
					}
					if sprite == nil {
						sprite = r.game.sprites.GetSprite(r.game.activityNPCSprite(npc))
					}
					sprites = append(sprites, UnifiedSpriteRenderData{
						spriteType:      SpriteTypeNPC,
						screenX:         screenX,
						screenY:         screenY,
						spriteSize:      spriteSize,
						screenXF:        screenXf,
						sizeF:           sizeF,
						bottomF:         bottomF,
						depthPerp:       math.Max(1.0, ddx*camDirX+ddy*camDirY),
						sprite:          sprite,
						npc:             npc,
						buildingSegment: i,
					})
				}
				continue
			}
		}

		// Cull/project from where the NPC is drawn (wall face for wall tokens).
		// NPCs never use a near-cull: like loot containers, they must remain
		// visible when the party walks into their tile.
		ex, ey := r.game.npcEffectivePos(npc)
		distance, depthPerp, ok := cullAndProject(ex, ey, camX, camY, camDirX, camDirY, 0, viewDistSq)
		if !ok {
			continue
		}

		screenXf, bottomF, sizeF, visible := r.game.renderHelper.NPCSpriteMetricsF(npc, ex, ey, distance)
		if !visible {
			continue
		}
		screenX, spriteSize := int(screenXf), int(sizeF)
		screenY := int(bottomF) - spriteSize

		sprite := r.game.sprites.GetSprite(r.game.activityNPCSprite(npc))

		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType: SpriteTypeNPC,
			screenX:    screenX,
			screenY:    screenY,
			spriteSize: spriteSize,
			screenXF:   screenXf,
			sizeF:      sizeF,
			bottomF:    bottomF,
			depthPerp:  depthPerp,
			sprite:     sprite,
			npc:        npc,
		})
		if npcIsSceneryProp(npc) {
			r.sceneryPropFronts = append(r.sceneryPropFronts, sceneryPropFront{npc: npc, depth: depthPerp})
		}
	}

	// 5. Collect ground containers (loot bags + treasure chests)
	for i := range r.game.groundContainers {
		c := &r.game.groundContainers[i]
		if c.hop.waiting(r.game.frameCount) {
			continue
		}
		if !c.onCurrentWorld() {
			continue
		}
		// Loot containers are interactable, so they do NOT use the one-tile
		// near-cull that scenery does. Keep them visible when the party steps
		// into their tile; project from the same fanned position the draw/hit
		// test uses for stacked containers.
		ox, oy := r.game.groundContainerRenderOffset(c)
		distance, depthPerp, ok := cullAndProject(c.X+ox, c.Y+oy, camX, camY, camDirX, camDirY, 0, viewDistSq)
		if !ok {
			continue
		}
		info := r.game.groundContainerRenderInfo(c, distance)
		if !info.Visible {
			continue
		}
		sprite := r.game.sprites.GetSprite(c.effectiveSprite())
		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType:      SpriteTypeGroundContainer,
			screenX:         info.ScreenX,
			screenY:         info.ScreenY,
			spriteSize:      info.SpriteSize,
			screenXF:        info.ScreenXF,
			sizeF:           info.SizeF,
			bottomF:         info.BottomF,
			depthPerp:       depthPerp,
			distance:        info.Distance,
			sprite:          sprite,
			groundContainer: c,
		})
	}

	// 6. Collect wall torches so their glow depth-sorts against billboards
	// and standees (the effects pass only tests the WALL depth buffer, which
	// let it shine through trees and tokens). The torch itself is a world mesh.
	for ti := range r.wallTorches {
		tp := &r.wallTorches[ti]
		_, depthPerp, ok := cullAndProject(tp.X, tp.Y, camX, camY, camDirX, camDirY, 0, viewDistSq)
		if !ok {
			continue
		}
		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType: SpriteTypeWallTorch,
			depthPerp:  depthPerp,
			tileX:      ti, // index into r.wallTorches
		})
	}

	sprites = r.collectProjectiles(sprites, camX, camY, camDirX, camDirY, viewDistSq)
	sprites = r.collectPersistentDamageZoneEffects(sprites)
	sprites = r.collectTechniqueHits(sprites, camX, camY, camDirX, camDirY, viewDistSq)
	sprites = r.collectBossFireTrapBorders(sprites)

	// Models first: their faces are scenery-prop fronts too. Curtains then
	// split at the resolved paint keys.
	r.collectWorldModels()
	r.paintMonstersOverSceneryProps(sprites)

	// Split crosses before curtains so the latter use individual arm depths.
	sprites = r.splitCrossedTreesForPainterOrder(sprites, crossedTreeStart, crossedTreeEnd)
	sprites = r.collectTileCurtains(sprites)

	// Sort all sprites by depth (back to front). Depth ties are REAL and
	// common: a view along a grid axis puts rows of scenery and the paired
	// arms of every cross at one depth, a few float bits apart that change
	// with the camera (paintDepthTie). Ordered by those bits, overlapping
	// crosses flicker and a treeline shudders. Ties break by stable identity,
	// with the collected order covering identity-less entries (monsters, NPCs);
	// the level arms of one cross by how they turn to the camera (treeArm.order).
	sprites = r.sortSpritesForPainting(sprites)

	// Update buffer for next frame
	r.unifiedSprites = sprites

	// Resolve every actor before choosing the hover target. Reusing these
	// poses for draw avoids mixing last frame's hit boxes with new wall depth.
	for i := range sprites {
		if sprites[i].spriteType != SpriteTypeMonster {
			continue
		}
		sprites[i].monsterPickIndex = -1
		if hit, ok := r.prepareMonsterPick(sprites[i]); ok {
			sprites[i].monsterPickIndex = len(r.monsterPick.hits)
			r.monsterPick.hits = append(r.monsterPick.hits, hit)
		}
	}
	r.selectWorldHover()

	// Render all sprites in sorted order
	for _, s := range sprites {
		r.drawWorldFacesBefore(screen, s.paintDepth())
		if s.spriteType == SpriteTypeTileCurtain {
			r.appendAuraCurtain(screen, s)
			continue
		}
		r.flushAuraCurtains(screen)
		switch s.spriteType {
		case SpriteTypeEnvironment:
			r.drawUnifiedEnvironmentSprite(screen, s)
		case SpriteTypeTree:
			if !s.treeArmOnly || s.treeArmIndex == 0 {
				r.statTreesDrawn++
			}
			renderType := ""
			if world.GlobalTileManager != nil {
				renderType = world.GlobalTileManager.GetRenderType(s.tileType)
			}
			if r.crossedTileDrawsAsStandee(renderType) {
				r.drawCrossedTreeStandees(screen, s)
			} else {
				r.drawTreeSprite(screen, s.screenX, s.depthPerp, s.tileType, s.spriteName)
			}
		case SpriteTypeMonster:
			r.drawUnifiedMonsterSprite(screen, s)
		case SpriteTypeNPC:
			r.drawUnifiedNPCSprite(screen, s)
		case SpriteTypeWallTorch:
			if s.tileX >= 0 && s.tileX < len(r.wallTorches) {
				r.drawWallTorchGlow(screen, r.wallTorches[s.tileX])
			}
		case SpriteTypeGroundContainer:
			r.drawUnifiedGroundContainerSprite(screen, s)
		case SpriteTypeMonsterCorpse:
			r.drawMonsterCorpse(screen, s)
		case SpriteTypeTechniqueHit:
			r.drawTechniqueHit(screen, s)
		case SpriteTypeZoneEffect:
			r.drawZoneVisual(screen, r.zoneVisuals[s.tileX])
		case SpriteTypeProjectile:
			switch s.tileX {
			case projectileEntryArrow:
				r.drawArrow(screen, s.tileY)
			case projectileEntryFlask:
				r.drawFlaskProjectile(screen, s.tileY)
			default:
				r.drawMagicProjectile(screen, s.tileY)
			}
		}
	}
	r.drawWorldFacesBefore(screen, math.Inf(-1))
	r.flushAuraCurtains(screen)
}

// stampActorDepth records this creature's distance across the central band of the
// columns it covers (the same 7% margin opaque billboards use, so transparent
// edges do not occlude).
func (r *Renderer) stampActorDepth(s UnifiedSpriteRenderData) {
	buf := r.game.actorDepthBuffer
	if len(buf) == 0 {
		return
	}
	screenXF, sizeF := s.screenXF, s.sizeF
	if sizeF <= 0 {
		screenXF, sizeF = float64(s.screenX), float64(s.spriteSize)
	}
	margin := sizeF * 0.07
	left := int(math.Floor(screenXF - sizeF/2 + margin))
	right := int(math.Ceil(screenXF + sizeF/2 - margin))
	if left < 0 {
		left = 0
	}
	if right >= len(buf) {
		right = len(buf) - 1
	}
	for x := left; x <= right; x++ {
		if s.depthPerp < buf[x] {
			buf[x] = s.depthPerp
		}
	}
}

// spriteDepthBufferVisible returns true if the sprite's screen-X span has at
// least one column where the sprite is in front of the wall depth buffer.
// For sprites drawn whole (flat billboards, effects): they cannot be clipped
// at a wall's top, so a wall in every column hides them.
func (r *Renderer) spriteDepthBufferVisible(s UnifiedSpriteRenderData) bool {
	return r.spriteShowsPastWalls(s, math.Inf(1))
}

// standeeShowsPastWalls reports whether walls leave any of a standee to draw.
// A wall hides only what stands behind it and below its top: a standee is
// clipped per pixel (standeeClipSample), so it also shows in a column where
// it rises above the wall - a fountain behind a house.
func (r *Renderer) standeeShowsPastWalls(s UnifiedSpriteRenderData) bool {
	return r.spriteShowsPastWalls(s, standeeTop(s))
}

// tokenShowsPastWalls is the wall test for anything drawn as a standee token
// when standees are on and as a whole flat sprite otherwise.
func (r *Renderer) tokenShowsPastWalls(s UnifiedSpriteRenderData) bool {
	if r.game.config.Graphics.Standee.Enabled {
		return r.standeeShowsPastWalls(s)
	}
	return r.spriteDepthBufferVisible(s)
}

// standeeTop is the screen row no pixel of the standee rises above: its frame
// top, or for art taller than wide the top of a monument drawn at the art's
// own height (drawLandmarkStandee).
func standeeTop(s UnifiedSpriteRenderData) float64 {
	if s.sizeF <= 0 {
		return float64(s.screenY)
	}
	height := s.sizeF
	if s.sprite != nil {
		if b := s.sprite.Bounds(); b.Dy() > b.Dx() {
			height = standeeHeightForWidth(s.sizeF, b.Dx(), b.Dy())
		}
	}
	return s.bottomF - height
}

// spriteShowsPastWalls: some column of the sprite's span has it in front of
// the wall, or has its top row above that wall's top.
func (r *Renderer) spriteShowsPastWalls(s UnifiedSpriteRenderData, top float64) bool {
	screenXF, sizeF := s.screenXF, s.sizeF
	if sizeF <= 0 {
		screenXF, sizeF = float64(s.screenX), float64(s.spriteSize)
	}
	wallTops := r.game.wallTopBuffer
	top = math.Max(top, 0) // a wall top of 0 hides everything, a sprite reaching past the screen top too
	left := int(math.Floor(screenXF - sizeF/2))
	right := int(math.Ceil(screenXF + sizeF/2))
	if left < 0 {
		left = 0
	}
	if right >= len(r.game.depthBuffer) {
		right = len(r.game.depthBuffer) - 1
	}
	for x := left; x <= right; x++ {
		if s.depthPerp < r.game.depthBuffer[x] || x < len(wallTops) && top < wallTops[x] {
			return true
		}
	}
	return false
}

func (r *Renderer) scaledWorldSpriteOpts(scaleX, scaleY float64) *ebiten.DrawImageOptions {
	opts := r.sharedDrawOpts()
	if math.Abs(scaleX) < 0.5 || math.Abs(scaleY) < 0.5 {
		// Mipmapped shrink only when well below source resolution: it kills the
		// nearest-sample mush at range, while the 0.5-1.0 band stays nearest.
		opts.Filter = ebiten.FilterLinear
	}
	opts.GeoM.Scale(scaleX, scaleY)
	return opts
}

// drawTintedSpriteF draws a sprite scaled to spriteSize at (drawLeft, screenY)
// with the given RGBA tint applied via ColorScale - the brightness pass and the
// hover-highlight overlay share it. Metrics are FLOAT on purpose: the GPU
// rasterizes the float rect, so a distant sprite glides subpixel-smoothly
// instead of hopping whole pixels (an int draw path is how the far-object
// jitter got in). mirror flips the picture within the same rect.
func (r *Renderer) drawTintedSpriteF(screen *ebiten.Image, sprite *ebiten.Image, drawLeft, screenY, spriteSize float64, mirror bool, tintR, tintG, tintB, tintA float32) {
	if sprite == nil || spriteSize <= 0 {
		return
	}
	scaleX := spriteSize / float64(sprite.Bounds().Dx())
	scaleY := spriteSize / float64(sprite.Bounds().Dy())
	if mirror {
		scaleX = -scaleX
		drawLeft += spriteSize
	}
	opts := r.scaledWorldSpriteOpts(scaleX, scaleY)
	opts.GeoM.Translate(drawLeft, screenY)
	opts.ColorScale.Scale(tintR, tintG, tintB, tintA)
	worldDrawImage(screen, sprite, opts)
}

// drawUnifiedGroundContainerSprite draws a ground container (loot bag or
// treasure chest) as a slowly spinning standee token (falling back to a
// billboard when standee mode is off). A loot bag holding items shows its
// rarity-specific sack SPRITE (bag_<rarity>.png via effectiveSprite - no
// runtime recolor); a gold-only bag shows the plain gold pile, chests their
// chest art.
func (r *Renderer) drawUnifiedGroundContainerSprite(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	if !r.tokenShowsPastWalls(s) || s.groundContainer == nil {
		return
	}
	c := s.groundContainer
	spriteName := c.effectiveSprite()
	hovered := c == r.hover.container

	brightness := r.calculateBrightnessWithTorchLight(c.X, c.Y, s.distance)
	b := float32(brightness)

	halo := r.game.config.Graphics.ContainerHoverHalo

	// Standee: draw as a wooden token spinning idly in place (same path as
	// scenery/NPC tokens), positioned by the band fan so a pile of bags on one
	// tile reads as several.
	if r.game.config.Graphics.Standee.Enabled {
		ox, oy := r.game.groundContainerRenderOffset(c)
		phase := auraHash(int(c.X), int(c.Y), 0, 0) * 2 * math.Pi
		yaw := standeeStaticYaw + phase + containerSpinDegSec*math.Pi/180*r.game.worldSeconds()
		key := makeStandeeCoreKey(r.prefixedStandeeKeyName("container", spriteName), s.sprite, false)
		draw := func(dst *ebiten.Image, br float32) bool {
			return r.drawStandeeSprite(dst, s.sprite, key, c.X+ox, c.Y+oy, yaw,
				s.depthPerp, s.sizeF, s.bottomF, br, br, br, true, false, 0, 0, goldMaterial{})
		}
		if draw(screen, b) {
			if hovered {
				r.drawHoverHalo(screen, halo, c, nil, hoverHaloColumns{}, func(mask *ebiten.Image) { draw(mask, 1) })
			}
			return
		}
	}

	// Billboard fallback (standee off or off-screen).
	left, top := s.screenXF-s.sizeF/2, s.bottomF-s.sizeF
	r.drawTintedSpriteF(screen, s.sprite, left, top, s.sizeF, false, b, b, b, 1.0)
	if hovered {
		flat := &hoverHaloFlat{left: left, top: top, right: left + s.sizeF, bottom: s.bottomF, depth: s.depthPerp}
		r.drawHoverHalo(screen, halo, c, flat, hoverHaloColumns{}, func(mask *ebiten.Image) {
			r.drawTintedSpriteF(mask, s.sprite, left, top, s.sizeF, false, 1, 1, 1, 1)
		})
	}
}

// smoothYaw eases a standee's stored yaw toward target at speed (deg/sec).
// First sighting (or long unseen, > 1s) snaps to the target at once.
func (r *Renderer) smoothYaw(st standeeEnvYawState, seen bool, target, speed float64) standeeEnvYawState {
	tps := r.game.config.GetTPS()
	dt := r.game.frameCount - st.tick
	if !seen || dt > int64(tps) {
		st.yaw = target
	} else if dt > 0 {
		maxStep := speed * math.Pi / 180 * float64(dt) / float64(tps)
		st.yaw = approachAngle(st.yaw, target, maxStep)
	}
	st.tick = r.game.frameCount
	return st
}

// walkablePropFades: scenery the party walks through. Solid props are never
// walked through and wall-mounted ones are drawn on their wall.
func walkablePropFades(tileType world.TileType3D) bool {
	tiles := world.GlobalTileManager
	return tiles != nil && !tiles.IsSolid(tileType) && !tiles.IsWallMounted(tileType)
}

// drawUnifiedEnvironmentSprite draws an environment sprite from unified data
func (r *Renderer) drawUnifiedEnvironmentSprite(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	tileSize := float64(r.game.config.GetTileSize())
	worldX, worldY := TileCenterFromTile(s.tileX, s.tileY, tileSize)
	distance := Distance(worldX, worldY, r.game.camera.X, r.game.camera.Y)
	opacity := 1.0
	if walkablePropFades(s.tileType) {
		opacity = r.game.config.Graphics.WalkablePropFade.Opacity(distance / tileSize)
		if opacity <= 0 {
			return // faded out: the near cull keeps tiles exactly to_tiles away
		}
	}
	if isFireflySwarmTile(s.tileType) {
		if !r.spriteDepthBufferVisible(s) {
			return
		}
		r.drawFireflySwarmEffect(screen, s, opacity)
		return
	}
	if s.sprite == nil {
		return
	}
	brightness := r.calculateBrightnessWithTorchLight(worldX, worldY, distance)
	b := float32(brightness)

	// Animate ordinary standee tiles: a sprite whose sheet is w == h*4 cycles
	// frames like an NPC idle; single-frame sprites come back unchanged. Every
	// draw path below uses the current frame.
	frame, _, _ := r.selectAnimatedSpriteFrame(s.sprite, r.game.frameCount)

	// Standee mode: scenery tokens slowly turn to face the camera (a lazy
	// billboard - the turn rate makes them feel like propped-up cutouts being
	// nudged, not glued to the view). Rate 0 = fixed diagonal.
	if r.game.config.Graphics.Standee.Enabled {
		name := s.spriteName
		if name == "" {
			name = r.selectEnvironmentSpriteName(s.tileType, s.tileX, s.tileY)
		}
		// Wall-mounted decoration tile: stick flush to the nearest solid neighbour
		// and orient along that wall (the tile twin of NPC wall_mounted). Falls
		// through to a centred standee when no wall is adjacent.
		if world.GlobalTileManager != nil && world.GlobalTileManager.IsWallMounted(s.tileType) {
			if wx, wy, wyaw, ok := r.game.wallStickPose(worldX, worldY); ok {
				wkey := makeStandeeCoreKey(r.prefixedStandeeKeyName("wallprop", name), frame, false)
				// Centre on the wall, not floor-anchored: bottom = horizon + half
				// height puts the sprite centre on the horizon (the wall's mid-line).
				centeredBottom := r.game.viewHorizon() + s.sizeF/2
				if r.drawWallStandee(screen, frame, wkey, wx, wy, wyaw, s.depthPerp, s.sizeF, centeredBottom, b, 0, wallMountedDepthAllowanceWorld(r.game.config.GetTileSize(), r.game.config.Graphics.Standee.ThicknessTiles), true) {
					return
				}
			}
		}
		// Normal props use the cheap span prefilter. Wall-mounted props must
		// bypass it just like wall-mounted NPCs: their anchor is coplanar with
		// the backing wall, so only drawWallStandee's per-column test can
		// distinguish that wall from a true foreground occluder.
		if !r.standeeShowsPastWalls(s) {
			return
		}
		yaw := standeeStaticYaw
		// Landmark tiles (e.g. the city fountain) render as a TALL crossed standee
		// spinning in place - same monument treatment as the landmark NPCs (they
		// spin, unlike ordinary scenery which only faces the camera).
		if world.GlobalTileManager != nil && world.GlobalTileManager.GetRenderType(s.tileType) == config.TileRenderLandmarkStandee {
			td := world.GlobalTileManager.GetTileData(s.tileType)
			if spin := r.game.config.Graphics.Standee.NPCSpinDegPerSec; spin != 0 && (td == nil || !td.NoSpin) {
				phase := auraHash(s.tileX, s.tileY, 0, 0) * 2 * math.Pi
				yaw += phase + spin*math.Pi/180*r.game.worldSeconds()
			}
			if r.drawLandmarkStandee(screen, frame, r.prefixedStandeeKeyName("landmark", name), worldX, worldY, yaw, s.depthPerp, s.sizeF, s.bottomF, b) {
				return
			}
		}
		// no_spin pins the pose; before this gate the flag was honored only by
		// landmarks while ordinary standees ignored it.
		var td *config.TileData
		if world.GlobalTileManager != nil {
			td = world.GlobalTileManager.GetTileData(s.tileType)
		}
		if speed := r.game.config.Graphics.Standee.EnvFaceDegPerSec; speed > 0 && (td == nil || !td.NoSpin) {
			target := math.Atan2(r.game.camera.Y-worldY, r.game.camera.X-worldX) + math.Pi/2
			tileKey := [2]int{s.tileX, s.tileY}
			if r.standeeEnvYaw == nil {
				r.standeeEnvYaw = make(map[[2]int]standeeEnvYawState)
			}
			st, seen := r.standeeEnvYaw[tileKey]
			st = r.smoothYaw(st, seen, target, speed)
			r.standeeEnvYaw[tileKey] = st
			yaw = st.yaw
		}
		// Key the silhouette by the tile's RESOLVED sprite variant (grass0/1/...),
		// not the base name: variants share dimensions, and a base-name key let
		// whichever variant rendered first stamp its wood slab onto all of them
		// (short grass tuft wearing the tall variant's silhouette).
		key := makeStandeeCoreKey(r.prefixedStandeeKeyName("tile", name), frame, false)
		if r.drawStandeeSprite(screen, frame, key, worldX, worldY, yaw,
			s.depthPerp, s.sizeF, s.bottomF, b, b, b, true, false, 0, float32(1-opacity), goldMaterial{}) {
			return
		}
	}
	if !r.spriteDepthBufferVisible(s) {
		return
	}

	// ColorScale applies to premultiplied colour: a fade scales all four.
	fade := float32(opacity)
	r.drawTintedSpriteF(screen, frame, s.screenXF-s.sizeF/2, s.bottomF-s.sizeF, s.sizeF, false, b*fade, b*fade, b*fade, fade)
}

// prepareMonsterPick computes the pose once, before hover selection and draw.
// Input keeps the completed frame; hover uses this frame's camera and geometry.
func (r *Renderer) prepareMonsterPick(s UnifiedSpriteRenderData) (monsterPickHit, bool) {
	if !r.tokenShowsPastWalls(s) || s.sprite == nil {
		return monsterPickHit{}, false
	}
	// drawAllSpritesSorted always stamps the visual position (true or pulled).
	renderX, renderY := s.monsterRenderX, s.monsterRenderY

	drawLeftF := s.screenXF - s.sizeF/2
	// Hit shake: while the red flash timer runs, rattle the sprite left-right in
	// place (amplitude decays with the timer). Reads as a struck shudder without
	// moving the monster's actual position - replaces the old knockback.
	drawLeftF += r.monsterHitRattle(s.monster) * monsterHitShakeSizePx(s.spriteSize)
	screenYF := s.bottomF - s.sizeF

	if r.game.config.Graphics.Standee.Enabled {
		m := s.monster
		target := m.Direction + math.Pi/2
		// A monster fighting the PARTY squares up to the camera (plane across
		// the sight line - the art reads in full, never a sliver mid-brawl).
		// Bound allies fight other monsters, so they keep their travel facing.
		// The logical camera keeps the target free of Draw-time shake jitter.
		fightingParty := m.TargetsParty()
		if fightingParty && r.game.combat != nil {
			camX, camY := r.game.partyPos()
			target = math.Atan2(renderY-camY, renderX-camX) + math.Pi/2
		}
		// Readability clamp: a monster crossing the view would turn its slab
		// edge-on to the camera and vanish into a sliver - keep the plane a
		// minimum angle away from the sight line. Clamping the TARGET (before
		// easing) keeps the correction itself smooth. (Facing the camera is
		// never edge-on, so the clamp is a no-op for fighters.)
		if minDeg := r.game.config.Graphics.Standee.MinViewAngleDeg; minDeg > 0 {
			viewAngle := math.Atan2(renderY-r.game.camera.Y, renderX-r.game.camera.X)
			target = clampYawFromEdgeOn(target, viewAngle, minDeg*math.Pi/180)
		}
		if m.StandeeYawTick == 0 {
			m.StandeeYaw = target // first sighting: face the heading immediately
		} else if dt := r.game.frameCount - m.StandeeYawTick; dt > 0 {
			turn := r.game.config.Graphics.Standee.TurnSpeedDegPerSec
			if turn <= 0 {
				turn = standeeTurnDefault
			}
			maxStep := turn * math.Pi / 180 * float64(dt) / float64(r.game.config.GetTPS())
			m.StandeeYaw = approachAngle(m.StandeeYaw, target, maxStep)
		}
		m.StandeeYawTick = r.game.frameCount

		// World-deterministic art: one animation set, flipped so the figure
		// faces its heading as it slides across the screen. The flip compares
		// the token's on-screen U direction with the heading's on-screen
		// direction; held while the heading points at/away from the camera
		// (|dDot| small) so it can't flicker mid-charge.
		sprite, artFacesLeft := s.sprite, s.monsterArtFacesLeft
		if sprite == nil {
			return monsterPickHit{}, false
		}
		if mirror, decisive := standeeMirrorFor(r.game.camera.Angle, m.StandeeYaw, m.Direction, artFacesLeft); decisive {
			m.StandeeMirror = mirror
		}

		// Hit shake, standee edition: rattle the token along its own axis in
		// world space (same amplitude/phase as the billboard's screen shake).
		entX, entY := renderX, renderY
		if rattle := r.monsterHitRattle(m); rattle != 0 {
			off := rattle * r.spriteFootprintWorld(monsterHitShakeSizePx(s.spriteSize), s.depthPerp)
			entX += math.Cos(m.StandeeYaw) * off
			entY += math.Sin(m.StandeeYaw) * off
		}

		return r.makeMonsterPick(s, entX, entY, m.StandeeYaw, drawLeftF, screenYF, true), true
	}
	return r.makeMonsterPick(s, renderX, renderY, 0, drawLeftF, screenYF, false), true
}

func (r *Renderer) drawUnifiedMonsterSprite(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	if s.monsterPickIndex < 0 || s.monsterPickIndex >= len(r.monsterPick.hits) {
		return
	}
	h := r.monsterPick.hits[s.monsterPickIndex]
	r.stampActorDepth(s)
	renderX, renderY := s.monsterRenderX, s.monsterRenderY
	drawLeftF, screenYF := h.left, h.top
	screenY := int(screenYF)
	distance := Distance(renderX, renderY, r.game.camera.X, r.game.camera.Y)
	brightness := r.calculateBrightnessWithTorchLight(renderX, renderY, distance)
	br := float32(brightness)
	rr, gg, bb := br, br, br
	// Hit flash: when just struck, flash red (boost red, cut green/blue), fading
	// over MonsterHitFlashSeconds so the impact reads clearly.
	if s.monster != nil && s.monster.HitTintFrames > 0 {
		f := float32(s.monster.HitTintFrames) / float32(r.game.monsterHitFlashFrames())
		if f > 1 {
			f = 1
		}
		rr = br + (1.7-br)*f
		gg = br * (1 - 0.75*f)
		bb = br * (1 - 0.75*f)
	}

	frame := mobFrame{sprite: h.sprite, key: s.monster.Key, standee: h.standee,
		x: h.p0x + h.dx/2, y: h.p0y + h.dy/2, yaw: s.monster.StandeeYaw, left: drawLeftF, top: screenYF,
		mirror: h.flipped, rr: rr, gg: gg, bb: bb, gleam: r.monsterGleam(s.monster, renderX, renderY)}
	ward := s.monster.ActiveWard()
	if ward != nil {
		r.drawParticles(screen, s, ward.Effect, true)
	}
	r.drawMob(screen, s, frame)
	if ward != nil {
		r.drawParticles(screen, s, ward.Effect, false)
	}
	// The hover cue is a rim: the monster keeps its own colours.
	if s.monster == r.hover.monster {
		var flat *hoverHaloFlat
		if !h.standee {
			flat = &hoverHaloFlat{left: h.left, top: h.top, right: h.left + h.size, bottom: h.bottom, depth: s.depthPerp}
		}
		silhouette := frame
		silhouette.rr, silhouette.gg, silhouette.bb, silhouette.fade = 1, 1, 1, 0
		r.drawHoverHalo(screen, r.game.config.Graphics.Monster.HoverHalo, s.monster, flat, hoverHaloColumns{}, func(mask *ebiten.Image) {
			r.drawMob(mask, s, silhouette)
		})
	}
	r.drawMonsterStatusFX(screen, s, screenY)
}

// mobFrame is one mob picture to paint: the live actor or its corpse.
type mobFrame struct {
	sprite     *ebiten.Image
	key        string // monster key: the standee core cache
	standee    bool
	x, y, yaw  float64 // token pose (standee)
	left, top  float64 // sprite corner (standee off)
	mirror     bool
	rr, gg, bb float32
	fade       float32 // 0 = opaque
	gleam      float64 // gold gleam phase, in passes across the body
}

// drawMob paints a mob frame at s's depth and size: the token, or the flat
// sprite with standee off. Live mobs and corpses share it, so a corpse keeps
// the live token's thickness.
func (r *Renderer) drawMob(screen *ebiten.Image, s UnifiedSpriteRenderData, f mobFrame) {
	if f.standee {
		key := makeStandeeCoreKey(r.prefixedStandeeKeyName("mob", f.key), f.sprite, true)
		r.drawStandeeSprite(screen, f.sprite, key, f.x, f.y, f.yaw, s.depthPerp, s.sizeF, s.bottomF,
			f.rr, f.gg, f.bb, false, f.mirror, 0, f.fade, r.mobGold(s, f))
		return
	}
	// ColorScale applies to premultiplied colour: a fade scales all four.
	alpha := 1 - f.fade
	sprite := r.goldSpriteFrame(f.sprite, monsterGoldStrength(f.key), f.mirror)
	r.drawTintedSpriteF(screen, sprite, f.left, f.top, s.sizeF, f.mirror, f.rr*alpha, f.gg*alpha, f.bb*alpha, alpha)
}

// drawMonsterStatusFX overlays a monster's status indicators (stun stars,
// poison bubbles). Mandatory in the standee path (the shipped default) and
// shared with the deprecated billboard fallback so the two can't drift -
// call this for any new per-monster overlay instead of adding it to one path.
func (r *Renderer) drawMonsterStatusFX(screen *ebiten.Image, s UnifiedSpriteRenderData, screenY int) {
	if s.monster == nil || !s.monster.IsAlive() {
		return
	}
	v := monsterStatusVisuals(s.monster, r.game.turnBasedMode && r.game.currentTurn == 1)
	r.drawMonsterHeadBadges(screen, s, screenY, v)
	r.drawAdditionalMonsterStatusFX(screen, s, screenY, v)
	r.drawMonsterSpellVisuals(screen, s, screenY)
	// Glyphs hide behind terrain like the head badges, and each monster runs
	// its own phase.
	phase := float64(monsterFXSalt(s.monster.ID)) * fxSaltSeconds
	if s.monster.Stun.Active() {
		r.drawMonsterStunStars(screen, s, float64(screenY), phase)
	}
	if s.monster.PoisonedFramesRemaining > 0 {
		r.drawMonsterPoisonBubbles(screen, float64(s.screenX), float64(screenY), float64(s.spriteSize), s.depthPerp, phase)
	}
	if s.monster.BurnFramesRemaining > 0 {
		r.drawMonsterBurnFlames(screen, s)
	}
}

// poisonBubbleSeconds is one poison bubble's rise, over a monster and on a
// party card alike.
const poisonBubbleSeconds = 0.6

// drawMonsterPoisonBubbles rises a column of small green bubbles past a
// poisoned monster at depth - the world-space sibling of the character HUD's
// drawCardPoisonBubbles (ui_hud.go). They rise from the feet, so each bubble
// takes its own wall test: behind a low wall only those above its top show.
func (r *Renderer) drawMonsterPoisonBubbles(screen *ebiten.Image, centerX, topY, spriteSize, depth, phase float64) {
	r.statusGlyphs.reset()
	defer r.statusGlyphs.flushWorld(screen)
	t := r.game.worldSeconds() + phase
	const n = 6
	w := spriteSize * 0.5
	left := centerX - w/2
	for k := 0; k < n; k++ {
		phase := math.Mod(t/poisonBubbleSeconds+float64(k)/n, 1) // 0..1 rising loop
		bx := left + (float64(k)+0.5)/float64(n)*w + math.Sin(t*9.6+float64(k))*spriteSize*0.02
		by := topY + spriteSize*(1-phase)
		a := uint8(170 * (1 - phase)) // fade as it nears the top ("pops")
		if a < 12 {
			continue
		}
		rad := float32(spriteSize * (0.015 + 0.02*phase)) // swells as it rises
		if !r.cueSpanVisible(depth, bx, 2*float64(rad), by+float64(rad), false) {
			continue
		}
		r.statusGlyphs.quad(bx, by, float64(rad), float64(rad), 1, 0, statusShapeBubble, color.RGBA{70, 210, 90, a})
	}
}

// drawMonsterBurnFlames uses the zone fire material at actor scale, after the
// actor body in the painter pass. The collected visual position also follows
// turn-based front-row presentation rather than the monster's simulation tile.
func (r *Renderer) drawMonsterBurnFlames(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	tile := float64(r.game.config.GetTileSize())
	maxDepth := monsterFlameMaxDepth(tile)
	salt := monsterFXSalt(s.monster.ID)
	r.drawFirePlume(screen, s.monsterRenderX, s.monsterRenderY,
		monsterFlameHalfWidth, auraRiseFraction*monsterFlameRiseMultiplier, maxDepth, flameBaseAlpha,
		flameCoreColor, salt, 0, firePlumeBurning)
}

// fxSaltSeconds is one step of a monsterFXSalt phase offset: one tick of the
// shipped rate.
const fxSaltSeconds = 1.0 / config.DefaultTPS

const monsterFXSaltRange = 4096

// monsterFXSalt derives a stable per-monster hash salt from its ID, so status
// animations run out of step from one monster to the next.
func monsterFXSalt(id string) int {
	salt := 31
	for i := 0; i < len(id); i++ {
		salt = salt*17 + int(id[i])
	}
	if salt < 0 {
		salt = -salt
	}
	return salt % monsterFXSaltRange
}

// stunStarRingGeometry places the stun ring above the monster's head. A
// point-blank monster is raised above the HUD bar, pushing its head (and this
// ring) past the top of the screen - the clamp keeps the ring in view so a
// stunned melee-range monster still shows its stars where they are finally shown.
func stunStarRingGeometry(proj paniniProjection, centerX, topY, spriteSize float64) (cy, rx, ry float64) {
	rx, ry = spriteSize*0.30, spriteSize*0.12
	cy = topY - spriteSize*0.08
	if minCy := proj.sourceEdgeY(centerX-rx, centerX+rx, 0) + ry + spriteSize*0.05; cy < minCy {
		cy = minCy
	}
	return cy, rx, ry
}

// drawMonsterStunStars wheels a ring of twinkling four-point stars above a
// stunned monster - the world-space sibling of the character HUD's
// drawCardStunStars (ui_hud.go), same visual, anchored over a monster sprite
// instead of a portrait card. The ring hides behind a wall reaching above its
// lowest row.
func (r *Renderer) drawMonsterStunStars(screen *ebiten.Image, s UnifiedSpriteRenderData, topY, phase float64) {
	centerX, spriteSize := float64(s.screenX), float64(s.spriteSize)
	cy, rx, ry := stunStarRingGeometry(worldProjectionOf(screen), centerX, topY, spriteSize)
	armBase, armTwinkle := spriteSize*0.02, spriteSize*0.03
	arm := armBase + armTwinkle // a star's longest reach past the ring
	if !r.cueSpanVisible(s.depthPerp, centerX, 2*(rx+arm), cy+ry+arm, false) {
		return
	}
	r.statusGlyphs.reset()
	defer r.statusGlyphs.flushWorld(screen)
	r.statusGlyphs.stunStars(r.game.worldSeconds()+phase, centerX, cy, rx, ry, armBase, armTwinkle)
}

// stunStars is the dazed ring the portrait card and the world share:
// five four-point stars orbit the ellipse at time t (seconds), each twinkling on its
// own phase with a faint diagonal sparkle.
func (b *statusGlyphBatch) stunStars(t, cx, cy, rx, ry, armBase, armTwinkle float64) {
	const n = 5
	for k := 0; k < n; k++ {
		ang := t*7.2 + mathutil.RingAngle(k, n)
		sx := cx + math.Cos(ang)*rx
		sy := cy + math.Sin(ang)*ry
		tw := 0.5 + 0.5*math.Sin(t*30+float64(k)*1.7) // twinkle
		a := uint8(120 + 135*tw)
		arm := armBase + armTwinkle*tw
		col := color.RGBA{255, 240, 120, a}
		b.quad(sx, sy, arm, arm, 1, 0, statusShapeStar, col)
	}
}

// drawUnifiedNPCSprite draws an NPC sprite from unified data
func (r *Renderer) drawUnifiedNPCSprite(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	sprite, _, _ := r.selectNPCIdleSpriteFrame(s.sprite, r.game.frameCount)
	npcName := r.game.activityNPCSprite(s.npc)
	t := npcToken{
		s:       s,
		sprite:  sprite,
		cat:     npcRenderCatOf(s.npc), // shared with the map editor
		name:    npcName,
		keyName: r.prefixedStandeeKeyName("npc", npcName),
		visible: r.tokenShowsPastWalls(s),
	}
	if t.cat == catNPC && t.visible {
		r.stampActorDepth(s)
	}

	distance := Distance(s.npc.X, s.npc.Y, r.game.camera.X, r.game.camera.Y)
	br := float32(r.calculateBrightnessWithTorchLight(s.npc.X, s.npc.Y, distance))
	ward := s.npc.ActiveWard()
	if t.visible && ward != nil {
		r.drawParticles(screen, s, ward.Effect, true)
	}
	flat, cols, drew := r.drawNPCToken(screen, &t, br, false)
	if drew && ward != nil {
		r.drawParticles(screen, s, ward.Effect, false)
	}

	if drew {
		r.drawValveCondensation(screen, s.npc, s.screenXF, s.bottomF, s.sizeF, flat, cols, func(mask *ebiten.Image) { r.drawNPCToken(mask, &t, 1, true) })
	}

	// The hover cue: the glowing rim, on the NPC a click would open.
	if drew && s.npc == r.hover.npc {
		r.drawHoverHalo(screen, r.game.config.Graphics.NPC.HoverHalo, s.npc, flat, cols, func(mask *ebiten.Image) {
			r.drawNPCToken(mask, &t, 1, true)
		})
	}
}

// npcToken is an NPC's draw state resolved once a frame: the screen draw and
// the hover mask's draw share it.
type npcToken struct {
	s             UnifiedSpriteRenderData
	sprite        *ebiten.Image
	cat           npcRenderCat
	name, keyName string
	visible       bool
	// yaw is the free-standing token's turn, eased once a frame (yawSet).
	yaw    float64
	yawSet bool
}

// drawNPCToken draws t onto dst at brightness br. The hover mask's draw
// (mask) skips the crystal shimmer and takes a facade whole. It reports
// whether the token was drawn and what its hover rim needs: the extent of a
// token no slab draws, and a facade segment's rim columns.
func (r *Renderer) drawNPCToken(dst *ebiten.Image, t *npcToken, br float32, mask bool) (flat *hoverHaloFlat, cols hoverHaloColumns, drew bool) {
	s, sprite, cat, npcKeyName := t.s, t.sprite, t.cat, t.keyName

	// Standee mode: animated NPCs (people) slowly turn to face the party, like
	// figures attending to a visitor; static objects (statues, valves,
	// buildings) spin slowly in place, showcase-style, with the spin phase
	// hashed from position so neighbours don't rotate in lockstep.
	if r.game.config.Graphics.Standee.Enabled {
		// Wall-mounted: slide the token to the nearest solid (wall) neighbour and
		// face along that wall, so gates/grates sit flush ON the wall instead of
		// floating (and spinning) mid-tile. Falls through to the normal standee if
		// no wall is adjacent.
		//
		// This must run BEFORE the generic spriteDepthBufferVisible prefilter:
		// a wall-mounted anchor sits on the backing wall, so the coarse
		// sprite-vs-wall test can see the NPC at the same depth as that wall and
		// reject it before the wall-mounted draw path gets to apply its backing
		// wall bias.
		if r.game.npcIsWall(s.npc) {
			if wx, wy, wyaw, ok := r.game.wallStickPose(s.npc.X, s.npc.Y); ok {
				wkey := makeStandeeCoreKey(npcKeyName, sprite, false)
				// Full NPC gates stay floor-anchored (bottom at the tile's floor).
				drew = r.drawWallStandee(dst, sprite, wkey, wx, wy, wyaw, s.depthPerp, s.sizeF, s.bottomF, br, 0, wallMountedDepthAllowanceWorld(r.game.config.GetTileSize(), r.game.config.Graphics.Standee.ThicknessTiles), true)
				return nil, cols, drew
			}
		}
		// Closed door: a slab centered on the doorway tile, spanning the two
		// flanking walls (doorPose) - perpendicular to a wall standee. Same
		// backing-bias draw as walls so the slab ends aren't depth-rejected
		// against the walls they touch. Falls through when mis-authored (no
		// flanking wall pair).
		// Grid-span building (clock tower, pyramid): ONE grid-aligned facade slab that
		// owns its whole footprint - length forced to the span, pixel height
		// from the walls' formula scaled by the art's aspect, bottom on the floor
		// line. It is free-standing, so it must NOT borrow a wall's depth bias.
		if s.npc.GridSpanTiles >= 2 {
			if bx, by, byaw, ok := r.game.buildingPose(s.npc); ok {
				wkey := makeStandeeCoreKey(npcKeyName, sprite, false)
				ts := float64(r.game.config.GetTileSize())
				span := float64(s.npc.GridSpanTiles) * ts
				// Facade height is AUTHORED via size_class (wide_landmark validates
				// one); the art-aspect height stays only as the defensive fallback
				// for hand-built test NPCs.
				heightTiles, okHeight := config.ResolveSizeClassTiles(r.game.config.Graphics.SizeClasses, s.npc.SizeClass)
				if !okHeight {
					heightTiles = float64(s.npc.GridSpanTiles) *
						float64(sprite.Bounds().Dy()) / math.Max(1, float64(sprite.Bounds().Dx()))
				}
				// The facade's geometry comes from the FOOTPRINT CENTER depth for
				// every segment - a per-segment depth would step the height at
				// each tile boundary. The entry's own depthPerp is the sort key.
				// Camera-plane depth directly: a projection would FAIL with the
				// center behind the camera (standing on the footprint, looking
				// away from it) and drop still-visible segments. The clamp is
				// safe - the column formula uses only the size*depth product,
				// which is depth-invariant - but its floor must clear the
				// height-sanity cap in CalculateWallDimensionsWithHeightF: below
				// ~span*aspect world units the capped height squashes the whole
				// facade by that factor. One tile is comfortably above it (and
				// keeps the volumetric shell count sane).
				cam := r.game.camera
				camDX, camDY := math.Cos(cam.Angle), math.Sin(cam.Angle)
				centerDepth := (bx-cam.X)*camDX + (by-cam.Y)*camDY
				if centerDepth < ts {
					centerDepth = ts
				}
				// Whole-pixel height/bottom quantization would make the
				// facade bob 1px up and down while the camera approaches.
				bhF, bBottomF := r.game.renderHelper.CalculateWallDimensionsWithHeightF(centerDepth, heightTiles)
				slab, okSlab := r.prepareStandeeSlab(sprite, wkey, bx, by, byaw, centerDepth, bhF, bBottomF, br, br, br, true, false, span, r.standeeSurfaces[:0], -1)
				if okSlab {
					// Column-clip the shared slab to THIS entry's footprint tile
					// (the painter sort placed the segment at its own tile depth);
					// an end segment also keeps what lies past its outer end.
					// A boundary behind the camera plane is CLAMPED to just in
					// front of it along the segment edge - never widened to the
					// whole facade, which would re-break the per-segment sort.
					tiles := r.game.buildingFootprintTiles(s.npc)
					if s.buildingSegment >= 0 && s.buildingSegment < len(tiles) {
						c := tiles[s.buildingSegment]
						dx, dy := r.game.buildingWallOffset(s.npc)
						c[0], c[1] = c[0]+dx, c[1]+dy
						dirX, dirY := math.Cos(byaw), math.Sin(byaw)
						e1x, e1y := c[0]-dirX*ts/2, c[1]-dirY*ts/2
						e2x, e2y := c[0]+dirX*ts/2, c[1]+dirY*ts/2
						// An end segment owns all the facade past its outer
						// end (the farther from the centre): the slab's ends
						// stick out past the centre line by its thickness.
						end := s.buildingSegment == 0 || s.buildingSegment == len(tiles)-1
						outer1 := end && math.Hypot(e1x-bx, e1y-by) > math.Hypot(e2x-bx, e2y-by)
						outer2 := end && !outer1
						depthOf := func(x, y float64) float64 { return (x-cam.X)*camDX + (y-cam.Y)*camDY }
						const nearEps = 1.0 // world px in front of the camera plane
						d1, d2 := depthOf(e1x, e1y), depthOf(e2x, e2y)
						if d1 >= nearEps || d2 >= nearEps { // both behind = segment invisible
							if d1 < nearEps {
								t := (nearEps - d1) / (d2 - d1)
								e1x, e1y = e1x+(e2x-e1x)*t, e1y+(e2y-e1y)*t
							} else if d2 < nearEps {
								t := (nearEps - d2) / (d1 - d2)
								e2x, e2y = e2x+(e1x-e2x)*t, e2y+(e1y-e2y)*t
							}
							x1, _, ok1 := r.game.renderHelper.projectToScreenX(e1x, e1y)
							x2, _, ok2 := r.game.renderHelper.projectToScreenX(e2x, e2y)
							if ok1 && ok2 {
								if x1 > x2 {
									x1, x2, outer1, outer2 = x2, x1, outer2, outer1
								}
								// The segment draws, shimmers and rims its own
								// columns [x1,x2) - a neighbour owns x2, and one
								// wholly off-screen draws nothing; the whole
								// facade masks the rim, so no seam rims a cut.
								drew = true
								cols = hoverHaloColumns{lo: x1, hi: x2 - 1, set: true}
								if outer1 {
									cols.lo = math.MinInt
								}
								if outer2 {
									cols.hi = math.MaxInt
								}
								if mask {
									r.drawStandeeSlabColumns(dst, slab, math.MinInt, math.MaxInt)
								} else {
									r.drawStandeeSlabColumns(dst, slab, cols.lo, cols.hi)
									r.drawFacadeCrystalShimmer(dst, s.npc, slab, cols.lo, cols.hi)
								}
							}
						}
					}
				}
				r.standeeSurfaces = slab.surfaces[:0]
				return nil, cols, drew
			}
		}
		if cat == catDoor {
			if wx, wy, wyaw, ok := r.game.doorPose(s.npc.X, s.npc.Y); ok {
				wkey := makeStandeeCoreKey(npcKeyName, sprite, false)
				// The gate art is square and the doorway is exactly one tile:
				// force the slab to 1 tile of world span and measure its pixel
				// height with the WALLS' own formula at the same depth, so the
				// door meets the flanking walls and the lintel line precisely -
				// no billboard rounding, no overscan, no art stretch.
				doorSpan := float64(r.game.config.GetTileSize())
				// Float twin: the int wall formula quantizes height and bottom to
				// whole pixels independently, so a distant door bobs 1px up and
				// down while the camera approaches (walls hide it - each column
				// creeps alone; a single sprite hops as one piece).
				doorHF, doorBottomF := r.game.renderHelper.CalculateWallDimensionsWithHeightF(s.depthPerp, 1.0)
				drew = r.drawWallStandee(dst, sprite, wkey, wx, wy, wyaw, s.depthPerp, doorHF, doorBottomF, br, doorSpan, doorDepthAllowanceWorld(r.game.config.GetTileSize()), false)
				return nil, cols, drew
			}
		}
	}

	if !t.visible {
		return nil, cols, false
	}

	if r.game.config.Graphics.Standee.Enabled {
		// The eased turn advances once a frame: the mask's draw reuses it.
		if !t.yawSet {
			t.yaw, t.yawSet = r.npcTokenYaw(s.npc, cat), true
		}
		// Landmarks (towers, churches, the city gate, the lich nexus) render as a
		// TALL crossed standee spinning with the same showcase yaw - a 3D monument
		// instead of a flat token.
		if cat == catLandmark {
			if r.drawLandmarkStandee(dst, sprite, r.prefixedStandeeKeyName("landmark", t.name), s.npc.X, s.npc.Y, t.yaw, s.depthPerp, s.sizeF, s.bottomF, br) {
				return nil, cols, true
			}
		}
		key := makeStandeeCoreKey(npcKeyName, sprite, false)
		if r.drawStandeeSprite(dst, sprite, key, s.npc.X, s.npc.Y, t.yaw,
			s.depthPerp, s.sizeF, s.bottomF, br, br, br, true, false, 0, 0, goldMaterial{}) {
			return nil, cols, true
		}
	}

	// Billboard fallback.
	left, top := s.screenXF-s.sizeF/2, s.bottomF-s.sizeF
	r.drawTintedSpriteF(dst, sprite, left, top, s.sizeF, false, br, br, br, 1.0)
	if !mask {
		r.drawBillboardCrystalShimmer(dst, s.npc, sprite, left, top, s.sizeF)
	}
	return &hoverHaloFlat{left: left, top: top, right: left + s.sizeF, bottom: s.bottomF, depth: s.depthPerp}, cols, true
}

// npcTokenYaw eases or spins a free-standing NPC token's turn for this frame.
// People attend to the visitor; props spin showcase-style.
func (r *Renderer) npcTokenYaw(npc *character.NPC, cat npcRenderCat) float64 {
	yaw := standeeStaticYaw
	facesParty := cat == catNPC
	if speed := r.game.config.Graphics.Standee.EnvFaceDegPerSec; facesParty && speed > 0 {
		target := math.Atan2(r.game.camera.Y-npc.Y, r.game.camera.X-npc.X) + math.Pi/2
		if r.standeeNPCYaw == nil {
			r.standeeNPCYaw = make(map[*character.NPC]standeeEnvYawState)
		}
		st, seen := r.standeeNPCYaw[npc]
		st = r.smoothYaw(st, seen, target, speed)
		r.standeeNPCYaw[npc] = st
		yaw = st.yaw
	} else if spin := r.game.config.Graphics.Standee.NPCSpinDegPerSec; !facesParty && spin != 0 && !npc.NoSpin {
		phase := auraHash(int(npc.X), int(npc.Y), 0, 0) * 2 * math.Pi
		yaw += phase + spin*math.Pi/180*r.game.worldSeconds()
	}
	return yaw
}

// animationFrames returns the cached per-frame SubImages of a w==h*4 sheet;
// a non-sheet image comes back as a single frame. Shared by the looping NPC
// animation and one-shot players (buff overlay), which index frames themselves.
func (r *Renderer) animationFrames(sprite *ebiten.Image) []*ebiten.Image {
	if frames := r.animFrameCache[sprite]; frames != nil {
		return frames
	}
	bounds := sprite.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if r.animFrameCache == nil {
		r.animFrameCache = make(map[*ebiten.Image][]*ebiten.Image)
	}
	if !graphics.IsSpriteSheet(w, h) {
		frames := []*ebiten.Image{sprite}
		r.animFrameCache[sprite] = frames
		r.indexAnimationViews(sprite, frames)
		return frames
	}

	frames := make([]*ebiten.Image, graphics.SpriteSheetFrameCount)
	for i := range frames {
		rect := image.Rect(
			bounds.Min.X+i*h, bounds.Min.Y,
			bounds.Min.X+(i+1)*h, bounds.Min.Y+h,
		)
		frames[i] = sprite.SubImage(rect).(*ebiten.Image)
	}
	r.animFrameCache[sprite] = frames
	r.indexAnimationViews(sprite, frames)
	return frames
}

// selectAnimatedSpriteFrame picks an animation frame from a horizontal sprite
// sheet (graphics.IsSpriteSheet) by frameCount; the returned image is a cached
// SubImage and the returned width/height are the per-frame dimensions. Any
// other sprite is returned unchanged.
func (r *Renderer) selectAnimatedSpriteFrame(sprite *ebiten.Image, frameCount int64) (*ebiten.Image, int, int) {
	return r.selectAnimatedSpriteFrameWithStride(sprite, frameCount, r.game.framesForSeconds(SpriteFrameSeconds))
}

func (r *Renderer) selectNPCIdleSpriteFrame(sprite *ebiten.Image, frameCount int64) (*ebiten.Image, int, int) {
	var g *MMGame
	if r != nil {
		g = r.game
	}
	return r.selectAnimatedSpriteFrameWithStride(sprite, frameCount, animationTicksPerFrame(g.tickRate(), NPCIdleAnimationFPS))
}

func (r *Renderer) selectAnimatedSpriteFrameWithStride(sprite *ebiten.Image, frameCount int64, stride int) (*ebiten.Image, int, int) {
	bounds := sprite.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if !graphics.IsSpriteSheet(w, h) {
		return sprite, w, h
	}
	if stride < 1 {
		stride = 1
	}
	frame := int((frameCount / int64(stride)) % graphics.SpriteSheetFrameCount)
	return r.animationFrames(sprite)[frame], h, h
}

// collectProjectiles adds every flying shot to the painter pass at its drawn
// depth; a wall-depth test alone let shots shine through trees and actors.
// A prismatic ray spans from the caster to its target, and a shrapmetal shard
// still leaving the hand fan is drawn near the camera; both stay in front.
func (r *Renderer) collectProjectiles(sprites []UnifiedSpriteRenderData, camX, camY, camDirX, camDirY, viewDistSq float64) []UnifiedSpriteRenderData {
	w := float64(r.game.worldWidth())
	reach := w * projectileViewMargin
	add := func(kind, idx int, launch projectileLaunch, x, y, vx, vy float64) {
		x, y, _, _ = launch.renderMotion(r.game.combat, x, y, vx, vy)
		if _, _, ok := cullAndProject(x, y, camX, camY, camDirX, camDirY, 0, viewDistSq); !ok {
			return
		}
		if screenX, depth, ok := r.game.renderHelper.projectToScreenXF(x, y); ok && screenX > -reach && screenX < w+reach {
			sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeProjectile, depthPerp: depth, tileX: kind, tileY: idx})
		}
	}
	front := func(kind, idx int) {
		sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeProjectile, tileX: kind, tileY: idx})
	}
	for i := range r.game.magicProjectiles {
		p := &r.game.magicProjectiles[i]
		if !p.Active {
			continue
		}
		graphics, ok := r.game.magicProjectileGraphics(*p)
		if !ok {
			continue
		}
		switch spellFxStyleKinds[graphics.ProjectileFx] {
		case spellPrismaticRay:
			front(projectileEntryMagic, i)
			continue
		case spellShrapmetal:
			if _, fromFan := shrapmetalFlight(*p); fromFan < 1 {
				front(projectileEntryMagic, i) // still leaving the hand fan
				continue
			}
		}
		add(projectileEntryMagic, i, p.Launch, p.X, p.Y, p.VelX, p.VelY)
	}
	for i := range r.game.arrows {
		if a := &r.game.arrows[i]; a.Active {
			add(projectileEntryArrow, i, a.Launch, a.X, a.Y, a.VelX, a.VelY)
		}
	}
	for i := range r.game.flasks {
		if f := &r.game.flasks[i]; f.Active {
			add(projectileEntryFlask, i, f.Launch, f.X, f.Y, f.VelX, f.VelY)
		}
	}
	return sprites
}

// Painter entries name their projectile list in tileX and the index in tileY.
const (
	projectileEntryMagic = iota
	projectileEntryArrow
	projectileEntryFlask
)

// projectileViewMargin keeps a shot just outside the view in the painter pass
// while its glow or hand offset can still reach the view, as a view-width share.
const projectileViewMargin = .2

// visibleColumnRuns calls run(a, b) for each maximal run of screen columns
// a..b-1 in [lo, end) that visible accepts (columnLimitRuns).
func visibleColumnRuns(lo, end int, visible func(x int) bool, run func(a, b int)) {
	columnLimitRuns(lo, end, func(x int) float64 {
		if visible(x) {
			return math.Inf(1)
		}
		return math.Inf(-1)
	}, func(a, b int, _ float64) { run(a, b) })
}

// columnLimitRuns calls run(a, b, limit) for each maximal run of screen
// columns a..b-1 in [lo, end) that share one limit, the screen Y a piece shows
// above in that column (+Inf: all of it), and skips columns limited to -Inf:
// the one splitter of a depth-clipped span into the pieces worth drawing.
func columnLimitRuns(lo, end int, limit func(x int) float64, run func(a, b int, limit float64)) {
	start, runLimit := -1, 0.
	for x := lo; x <= end; x++ {
		l := math.Inf(-1)
		if x < end {
			l = limit(x)
		}
		if start >= 0 && l == runLimit {
			continue
		}
		if start >= 0 {
			run(start, x, runLimit)
		}
		start, runLimit = -1, l
		if !math.IsInf(l, -1) {
			start = x
		}
	}
}

// wallHides reports whether the nearest wall in screen column x hides a point
// at depth whose screen Y is y (wallLimit).
func (g *MMGame) wallHides(x int, depth, slack, y float64) bool {
	return y >= g.wallLimit(x, depth, slack)
}

// wallLimit is the screen Y from which the nearest wall in screen column x
// hides a point at depth: that wall's top once the point lies more than slack
// beyond the wall, +Inf while it does not.
func (g *MMGame) wallLimit(x int, depth, slack float64) float64 {
	if x < 0 || x >= len(g.depthBuffer) || depth <= g.depthBuffer[x]+slack {
		return math.Inf(1)
	}
	if x >= len(g.wallTopBuffer) {
		return math.Inf(-1)
	}
	return g.wallTopBuffer[x]
}

// projectileProjection bundles the camera-space projection of a point-like
// moving projectile. Returned by projectMovingEntity when the entity passes
// the range and FOV culls.
type projectileProjection struct {
	screenX int
	screenY int
	size    int
	depth   float64
	centerY float64
}

type projectileRenderMotion struct{ x, y, vx, vy float64 }

// Body, shaft tangent and wake samples all pass through this projection.
// Samples remain on the physical ray until both presentation axes are applied.
// A nearer wall hides a shot whose centre is below that wall's top, so a lob
// shows above the walls it clears.
func (r *Renderer) projectLaunchedEntity(launch projectileLaunch, x, y, vx, vy float64, baseSize, minSize, maxSize int) (projectileProjection, projectileRenderMotion, bool) {
	rx, ry, rvx, rvy := launch.renderMotion(r.game.combat, x, y, vx, vy)
	proj, ok := r.projectMovingEntity(rx, ry, launch.eyeDrop(r.game, x, y), baseSize, minSize, maxSize)
	if ok && r.game.wallHides(proj.screenX, proj.depth, 0, proj.centerY) {
		ok = false
	}
	return proj, projectileRenderMotion{rx, ry, rvx, rvy}, ok
}

// projectMovingEntity culls and projects a point-like entity at world (x, y),
// drawn drop world units below eye level, against the camera frustum.
// baseSize/minSize/maxSize come from the entity's graphics config (spell or
// weapon). Returns ok=false if the entity should be skipped this frame.
func (r *Renderer) projectMovingEntity(x, y, drop float64, baseSize, minSize, maxSize int) (projectileProjection, bool) {
	cam := r.game.camera
	dx := x - cam.X
	dy := y - cam.Y
	distSq := dx*dx + dy*dy
	viewDistSq := cam.ViewDist * cam.ViewDist
	if distSq > viewDistSq || distSq < 100 { // 10 unit near clip, squared
		return projectileProjection{}, false
	}

	basis := r.cameraBasis()
	depthPerp := dx*basis.dirX + dy*basis.dirY
	side := -dx*basis.dirY + dy*basis.dirX
	if depthPerp <= 0 || math.Abs(side) > depthPerp*basis.halfFovTan {
		return projectileProjection{}, false
	}

	halfW := float64(r.game.worldWidth()) / 2
	screenX := int(halfW * (1 + side/(depthPerp*basis.halfFovTan)))
	centerY := r.game.viewHorizon() + drop*r.game.viewFocal()/depthPerp

	zoom := r.game.viewFocal() / float64(r.game.worldHeight())
	size := int(float64(baseSize) * zoom / depthPerp * float64(r.game.config.GetTileSize()))
	if size > maxSize {
		size = maxSize
	}
	if size < minSize {
		size = minSize
	}

	return projectileProjection{
		screenX: screenX,
		screenY: int(centerY) - size/2,
		size:    size,
		depth:   depthPerp,
		centerY: centerY,
	}, true
}

// Spell-hit particle sizing. The view focal length divided by perpendicular
// depth and the logical FOV gives the same
// perspective factor used for screen position, so size falls off linearly with
// distance (true perspective). spellParticleSizeFactor < 1 keeps the max cap a
// genuine point-blank-only ceiling: a fresh particle only hits it within ~1 tile,
// so across normal combat range the size visibly shrinks with distance instead
// of pinning to the cap everywhere.
const (
	spellParticleSizeFactor = 0.55
	spellParticleMinSize    = 0.75
	spellParticleMaxSize    = 40.0
)

// spellParticleScreenSize projects a spell-hit particle to its on-screen size:
// bigger up close, shrinking with distance (perspective via `scale`), faded by
// remaining life, clamped to [min, max]. Pure so it can be unit-tested.
func spellParticleScreenSize(particleSize int, lifeRatio, scale float64) float64 {
	size := float64(particleSize) * (0.18 + 0.82*lifeRatio) * scale * spellParticleSizeFactor
	if size < spellParticleMinSize {
		size = spellParticleMinSize
	}
	if size > spellParticleMaxSize {
		size = spellParticleMaxSize
	}
	return size
}

// drawProjectileCollisionBox draws the debug collision box for a flying
// projectile (magic bolt or arrow), scaled and centered on its on-screen sprite.
// No-op for non-positive dimensions. Shared by the projectile and arrow renderers.
func (r *Renderer) drawProjectileCollisionBox(screen *ebiten.Image, screenX, screenY, spriteSize, screenColW, screenColH int, boxColor color.RGBA) {
	if screenColW <= 0 || screenColH <= 0 {
		return
	}
	boxX := screenX - screenColW/2
	boxY := screenY + (spriteSize-screenColH)/2
	boxOpts := &ebiten.DrawImageOptions{}
	boxOpts.GeoM.Scale(float64(screenColW), float64(screenColH))
	boxOpts.GeoM.Translate(float64(boxX), float64(boxY))
	boxOpts.ColorScale.Scale(
		float32(boxColor.R)/255,
		float32(boxColor.G)/255,
		float32(boxColor.B)/255,
		float32(boxColor.A)/255*0.5,
	)
	worldDrawImage(screen, r.whiteImg, boxOpts)
}

// spellGhostSpacingSeconds is the flight time between a spell bolt's trailing
// ghosts.
const spellGhostSpacingSeconds = 1.0 / 30

// drawMagicProjectile draws one spell or visual-only flight. The sorted sprite
// pass calls it at the shot's depth, so trees and actors in front hide it.
func (r *Renderer) drawMagicProjectile(screen *ebiten.Image, idx int) {
	glowBlend := additiveGlowBlend
	magicProjectile := r.game.magicProjectiles[idx]
	if !magicProjectile.Active {
		return
	}
	// The SpellType string is actually the SpellID (e.g., "firebolt", "fireball").
	spellConfigName := magicProjectile.SpellType
	spellGraphicsConfig, found := r.game.magicProjectileGraphics(magicProjectile)
	if !found {
		return // Skip rendering if no graphics config
	}
	switch spellFxStyleKinds[spellGraphicsConfig.ProjectileFx] {
	case spellPrismaticRay:
		r.drawPrismaticTargetRay(screen, magicProjectile, spellGraphicsConfig)
		return
	case spellShrapmetal:
		r.drawShrapmetalFragment(screen, magicProjectile, spellGraphicsConfig)
		return
	}

	physical := magicProjectile
	proj, motion, ok := r.projectLaunchedEntity(physical.Launch, physical.X, physical.Y, physical.VelX, physical.VelY,
		spellGraphicsConfig.BaseSize, spellGraphicsConfig.MinSize, spellGraphicsConfig.MaxSize)
	if !ok {
		return
	}
	magicProjectile.X, magicProjectile.Y, magicProjectile.VelX, magicProjectile.VelY = motion.x, motion.y, motion.vx, motion.vy
	screenX := proj.screenX
	screenY := proj.screenY
	projectileSize := proj.size

	// Draw collision box if enabled (draw first, so it's behind the projectile)
	if r.game.showCollisionBoxes {
		// Get world-space collision box dimensions
		var worldColW, worldColH float64
		if r.game.collisionSystem != nil {
			// Use unique ID for direct lookup
			if entity := r.game.collisionSystem.GetEntityByID(magicProjectile.ID); entity != nil && entity.BoundingBox != nil {
				worldColW = entity.BoundingBox.Width
				worldColH = entity.BoundingBox.Height
			} else {
				worldColW, worldColH = float64(spellGraphicsConfig.BaseSize), float64(spellGraphicsConfig.BaseSize)
			}
		} else {
			worldColW, worldColH = float64(spellGraphicsConfig.BaseSize), float64(spellGraphicsConfig.BaseSize)
		}

		// Apply the same distance-based scaling as the projectile visual
		scaleFactor := float64(projectileSize) / float64(spellGraphicsConfig.BaseSize)
		screenColW := int(worldColW * scaleFactor)
		screenColH := int(worldColH * scaleFactor)

		// Green box for magic projectiles.
		r.drawProjectileCollisionBox(screen, screenX, screenY, projectileSize, screenColW, screenColH, color.RGBA{0, 255, 0, 120})
	}

	// Use spell-specific color from config (no more hardcoded colors!)
	projectileColor := spellGraphicsConfig.Color

	centerX := float64(screenX)
	centerY := float64(screenY) + float64(projectileSize)/2
	fxProfile := r.spellFxProfile(spellConfigName, projectileColor)
	if magicProjectile.VisualFx != "" {
		fxProfile.style = magicProjectile.VisualFx
	}
	if magicProjectile.VisualColor != nil {
		fxProfile.glowColor = projectileColor
		fxProfile.trailColor = projectileColor
		fxProfile.sparkColor = projectileColor
	}
	view := r.projectileView(magicProjectile.X, magicProjectile.Y, magicProjectile.VelX, magicProjectile.VelY)
	handX, handY, convergence := r.spellHandOffset(magicProjectile, fxProfile, view, r.game.worldWidth(), r.game.worldHeight())
	centerX, centerY = centerX+handX, centerY+handY
	pulse := 0.85 + 0.15*math.Sin(r.game.worldSeconds()*fxProfile.pulseSpeed*18)
	critBoost := 1.0
	if magicProjectile.Crit {
		critBoost = 1.2
	}
	// Sample the physical ray, then apply the complete presentation path
	// to every ghost. Extrapolating the bent velocity would detach the wake
	// around target crossings and continuation departures.
	for gi := 1; gi <= 3; gi++ {
		k := float64(gi) * spellGhostSpacingSeconds * float64(r.game.tickRate()) // ticks of travel back
		gproj, gm, gok := r.projectLaunchedEntity(physical.Launch,
			physical.X-physical.VelX*k, physical.Y-physical.VelY*k, physical.VelX, physical.VelY,
			spellGraphicsConfig.BaseSize, spellGraphicsConfig.MinSize, spellGraphicsConfig.MaxSize)
		if !gok {
			continue
		}
		fade := 1.0 - float64(gi)*0.28
		ghost := magicProjectile
		ghost.X, ghost.Y, ghost.VelX, ghost.VelY = gm.x, gm.y, gm.vx, gm.vy
		ghostView := r.projectileView(gm.x, gm.y, gm.vx, gm.vy)
		gx, gy, _ := r.spellHandOffset(ghost, fxProfile, ghostView, r.game.worldWidth(), r.game.worldHeight())
		r.drawGlowSprite(screen,
			float64(gproj.screenX)+gx, float64(gproj.screenY)+float64(gproj.size)/2+gy,
			float64(gproj.size)*fxProfile.glowScale*0.8*fade,
			fxProfile.glowColor, 0.35*fade, glowBlend)
	}

	// Soft ambient glow under the projectile (all styles).
	glowSize := float64(projectileSize) * fxProfile.glowScale * pulse * critBoost
	r.drawGlowSprite(screen, centerX, centerY, glowSize, fxProfile.glowColor, 0.6*critBoost, glowBlend)

	// Spells are always magical -> particle body + evaporating trail (never the
	// old solid square). Drift/mirror come from the school's style; colour comes
	// from the projectile colour, so every school looks distinct.

	r.drawSpellProjectileFxForView(screen, centerX, centerY, float64(projectileSize),
		view, projectileColor, fxProfile, critBoost, idx, convergence)
}

// A spell is submitted once: material silhouettes interpolate end/side shape
// in the shader, while faceted bodies project their actual flight axis.
func (r *Renderer) drawSpellProjectileFxForView(screen *ebiten.Image, cx, cy, size float64, view projectileView, core [3]int, p projectileFxProfile, critBoost float64, id int, convergence float64) {
	kind, ok := spellFxStyleKinds[p.style]
	if !ok {
		kind = spellPsyshock
		switch p.style {
		case "ember":
			kind = spellFireball
		case "shard":
			kind = spellIce
		case "dark":
			kind = spellShadow
		}
	}
	r.drawSpellMaterialProjected(screen, cx, cy, math.Max(size, spellFxMinClusterSize), core, critBoost, id, kind, 1, view.spellProjection(convergence))
}

// arrowLookBackSeconds is how far back along its flight an arrow samples its
// shaft angle and arc.
const arrowLookBackSeconds = 1.0 / 40

// drawArrow draws one arrow, bolt or slug. The sorted sprite pass calls it at
// the shot's depth, so trees and actors in front hide it.
func (r *Renderer) drawArrow(screen *ebiten.Image, idx int) {
	arrow := r.game.arrows[idx]
	if !arrow.Active {
		return
	}

	bowDef := lookupWeaponConfigByKey(arrow.BowKey)
	if bowDef == nil || bowDef.Graphics == nil {
		return // Skip rendering if weapon config missing
	}

	physical := arrow
	proj, motion, ok := r.projectLaunchedEntity(physical.Launch, physical.X, physical.Y, physical.VelX, physical.VelY,
		bowDef.Graphics.BaseSize, bowDef.Graphics.MinSize, bowDef.Graphics.MaxSize)
	if !ok {
		return
	}
	arrow.X, arrow.Y, arrow.VelX, arrow.VelY = motion.x, motion.y, motion.vx, motion.vy
	screenX := proj.screenX
	screenY := proj.screenY
	arrowSize := proj.size
	visualVX, visualVY := arrow.VelX, arrow.VelY
	if arrow.Signature.ReturnLeg {
		// Rotate the complete centered knife through a half-turn. Travel owns
		// the phase, so pausing or changing Draw frequency cannot advance it.
		speed := math.Hypot(visualVX, visualVY)
		progress := mathutil.SmoothStep((physical.DistanceTraveled - physical.Signature.TurnAtDistance) / math.Max(1, speed*float64(r.game.config.GetTPS())*.22))
		from := physical.Signature.TurnFromAngle
		// Keep one turn direction across the +/-pi seam as the party moves.
		delta := math.Mod(math.Atan2(visualVY, visualVX)-from+2*math.Pi, 2*math.Pi)
		angle := from + delta*progress
		visualVX, visualVY = math.Cos(angle)*speed, math.Sin(angle)*speed
	}
	view := r.projectileView(arrow.X, arrow.Y, visualVX, visualVY)

	// Draw collision box if enabled (draw first, so it's behind the arrow)
	if r.game.showCollisionBoxes {
		// Get world-space collision box dimensions
		var worldColW, worldColH float64
		if r.game.collisionSystem != nil {
			// Use unique ID for direct lookup
			if entity := r.game.collisionSystem.GetEntityByID(arrow.ID); entity != nil && entity.BoundingBox != nil {
				worldColW = entity.BoundingBox.Width
				worldColH = entity.BoundingBox.Height
			} else {
				worldColW, worldColH = float64(bowDef.Graphics.BaseSize), float64(bowDef.Graphics.BaseSize)
			}
		} else {
			worldColW, worldColH = float64(bowDef.Graphics.BaseSize), float64(bowDef.Graphics.BaseSize)
		}
		// Apply the same distance-based scaling as the arrow visual
		scaleFactor := float64(arrowSize) / float64(bowDef.Graphics.BaseSize)
		screenColW := int(worldColW * scaleFactor)
		screenColH := int(worldColH * scaleFactor)
		// Cyan box for arrows.
		r.drawProjectileCollisionBox(screen, screenX, screenY, arrowSize, screenColW, screenColH, color.RGBA{0, 255, 255, 120})
	}

	// Draw arrow using bow-specific color from config
	arrowColor := bowDef.Graphics.Color

	centerX := float64(screenX)
	centerY := float64(screenY) + float64(arrowSize)/2
	fxProfile := r.weaponFxProfile(bowDef)
	critBoost := 1.0
	if arrow.Crit {
		critBoost = 1.2
	}
	if draw := weaponProjectileFxStyles[bowDef.Graphics.ProjectileFx].volume; draw != nil {
		convergence := 0.0
		if !view.incoming() && arrow.Owner == ProjectileOwnerPlayer && arrow.Attacker != nil && !arrow.Signature.ReturnLeg {
			convergence = bowHandConvergence(arrow.DistanceTraveled, r.game.config.GetTileSize()) * view.faceWeight()
			hx, hy := bowLaunchHandOffset(float64(r.game.worldWidth()), float64(r.game.worldHeight()), convergence)
			centerX, centerY = centerX+hx, centerY+hy
		}
		draw(r, screen, centerX, centerY, float64(arrowSize), view, critBoost, convergence, seedFromID(arrow.ID))
		return
	}
	if strings.EqualFold(bowDef.Category, "blaster") {
		// Blasters fire slugs with a tracer streak, not fletched arrows.
		// The weapon's signature overlay goes UNDER the tracer so the rod
		// stays the readable silhouette. This branch used to `continue`
		// before the hook, which made projectile_fx dead data on every
		// blaster (clock pistol, Suppressor, Longlance).
		if style := bowDef.Graphics.ProjectileFx; style != "" {
			r.drawWeaponProjectileFxForView(style, screen, centerX, centerY, float64(arrowSize),
				view, critBoost, idx)
		}
		r.drawBulletTracer(screen, centerX, centerY, float64(arrowSize),
			view, arrowColor, critBoost, idx)
		return
	}
	if fxProfile.style != "" {
		r.drawWeaponCharge(screen, centerX, centerY, float64(arrowSize), view.side, 0, fxProfile.glowColor, critBoost, 1, seedFromID(arrow.ID))
		if style := bowDef.Graphics.ProjectileFx; style != "" {
			r.drawWeaponProjectileFxForView(style, screen, centerX, centerY, float64(arrowSize), view, critBoost, idx)
		}
		return
	}

	screenDir, hasScreenDir := view.screenDir()
	sideWeight, faceWeight := view.sideWeight(), view.faceWeight()
	// Plain arrow: a fletched shaft with a triangular head, rotated along
	// its on-screen flight direction, lobbed on a shallow arc so its
	// profile shows in flight (a dead-straight arrow shot forward reads as
	// just its tail). The arc is applied to both the current and the
	// one-step-back sample, so the shaft angle follows the arc's tangent -
	// the arrow noses up on the rise and tips down on the fall.
	arcAmp := float64(arrowSize) * 1.3 * sideWeight
	maxLife := 1.0
	if bowDef.Physics != nil {
		maxLife = float64(bowDef.Physics.GetLifetimeFrames()) // arrows spawn with exactly this
	}
	flightT := func(lifeLeft float64) float64 {
		t := 1 - lifeLeft/maxLife
		return math.Min(math.Max(t, 0), 1)
	}
	tNow := flightT(float64(arrow.LifeTime))
	lookBack := arrowLookBackSeconds * float64(r.game.tickRate()) // ticks of flight back
	tPrev := flightT(float64(arrow.LifeTime) + lookBack)
	arcNow := arcAmp * 4 * tNow * (1 - tNow)
	centerY -= arcNow

	incoming := view.incoming()
	convergence := 0.0
	if !incoming && arrow.Owner == ProjectileOwnerPlayer && arrow.Attacker != nil && arrow.SkipMonster == nil {
		convergence = bowHandConvergence(arrow.DistanceTraveled, r.game.config.GetTileSize()) * faceWeight
	}
	handX, handY := bowLaunchHandOffset(float64(r.game.worldWidth()), float64(r.game.worldHeight()), convergence)
	centerX, centerY = centerX+handX, centerY+handY
	if faceWeight > 0 {
		// Along the sightline, an outgoing arrow shows its nock and
		// fletching while an incoming arrow shows its steel head.
		fromHand := r.drawOutgoingBowFromHand(bowDef.Graphics.ProjectileFx, screen, centerX, centerY,
			float64(arrowSize), arrowColor, critBoost, idx, convergence, faceWeight)
		if !fromHand {
			if style := bowDef.Graphics.ProjectileFx; style != "" {
				r.drawBowWeaponProjectileFxHeadOn(style, screen, centerX, centerY, float64(arrowSize),
					critBoost, faceWeight, idx, incoming)
			}
			r.drawArrowHeadOn(screen, centerX, centerY, float64(arrowSize), arrowColor, faceWeight, incoming)
		}
	}
	if !hasScreenDir {
		return
	}

	// Shaft angle from the projected flight delta - but only once the arrow
	// is clear of the camera: right after launch the one-step-back sample
	// sits at/behind the camera plane, where projections swing wildly and
	// made the arrow tumble. The displayed angle is additionally eased
	// per-arrow so a noisy frame can't flip the shaft.
	target := arrowFallbackScreenAngle(screenDir)
	camDx := arrow.X - r.game.camera.X
	camDy := arrow.Y - r.game.camera.Y
	if camDx*camDx+camDy*camDy > arrowAngleMinDist*arrowAngleMinDist {
		if prev, _, pok := r.projectLaunchedEntity(physical.Launch, physical.X-physical.VelX*lookBack, physical.Y-physical.VelY*lookBack, physical.VelX, physical.VelY,
			bowDef.Graphics.BaseSize, bowDef.Graphics.MinSize, bowDef.Graphics.MaxSize); pok {
			arcPrev := arcAmp * 4 * tPrev * (1 - tPrev)
			pdx := centerX - handX - float64(prev.screenX)
			pdy := centerY - handY - (float64(prev.screenY) + float64(prev.size)/2 - arcPrev)
			if pdx*pdx+pdy*pdy > 4 {
				target = math.Atan2(pdy, pdx)
			}
		}
	}
	ar := &r.game.arrows[idx]
	if !ar.RenderAngleSet {
		ar.RenderAngle = target
		ar.RenderAngleSet = true
	} else {
		ar.RenderAngle = approachAngle(ar.RenderAngle, target, arrowAngleMaxStep)
	}
	angle := ar.RenderAngle
	axialScale := math.Abs(view.side)
	if style := bowDef.Graphics.ProjectileFx; style != "" {
		r.drawWeaponProjectileFx(style, screen, centerX, centerY, float64(arrowSize), math.Cos(angle)*axialScale, math.Sin(angle)*axialScale, critBoost, sideWeight, idx)
	}
	shaftLen := float64(arrowSize) * 1.7 * axialScale
	for g := 2; g >= 1; g-- {
		off := shaftLen * 0.5 * float64(g)
		r.drawArrowQuadForeshortened(screen,
			centerX-math.Cos(angle)*off, centerY-math.Sin(angle)*off,
			float64(arrowSize), angle, axialScale, arrowColor, (0.4-0.16*float64(g))*sideWeight)
	}
	r.drawArrowQuadForeshortened(screen, centerX, centerY, float64(arrowSize), angle, axialScale, arrowColor, sideWeight)
}

// arrowScreenTilt is the small upward pitch used until the projected flight
// delta stabilizes. Its horizontal sign follows the real screen direction.
const arrowScreenTilt = 0.44

func bowHandConvergence(distance, tileSize float64) float64 {
	if tileSize <= 0 || distance >= 3*tileSize {
		return 0
	}
	return 1 - mathutil.SmoothStep(distance/(3*tileSize))
}

func arrowFallbackScreenAngle(dirX float64) float64 {
	if dirX >= 0 {
		return -arrowScreenTilt
	}
	return -math.Pi + arrowScreenTilt
}

// arrowAngleMinDist gates the projection-derived shaft angle: closer to the
// camera than this (world units), projections of the one-step-back sample swing
// wildly and the fixed tilt is used instead.
const arrowAngleMinDist = 48.0

// arrowAngleMaxStep caps how fast the displayed shaft angle may turn per frame
// (radians) - the easing that keeps one noisy frame from flipping the arrow.
const arrowAngleMaxStep = 0.12

// drawArrowHeadOn renders the correct end of an arrow travelling along the
// sightline: the steel head when incoming, or the fletching when outgoing.
func (r *Renderer) drawArrowHeadOn(screen *ebiten.Image, cx, cy, size float64, col [3]int, alpha float64, incoming bool) {
	if size < 2 || alpha <= 0 {
		return
	}
	if incoming {
		r.drawArrowHeadOnIncoming(screen, cx, cy, size, col, alpha)
		return
	}

	feather := mixColor(col, [3]int{255, 255, 255}, 0.4)
	nock := mixColor(col, [3]int{235, 235, 235}, 0.55)
	radius := size * 0.72
	halfRoot := math.Max(0.8, size*0.1)

	a := float32(alpha)
	verts := r.standeeVerts[:0]
	idx := r.standeeIdx[:0]
	vert := func(x, y float64, c [3]int) {
		verts = append(verts, ebiten.Vertex{
			DstX: float32(cx + x), DstY: float32(cy + y),
			SrcX: 0.5, SrcY: 0.5,
			ColorR: float32(c[0]) / 255 * a, ColorG: float32(c[1]) / 255 * a,
			ColorB: float32(c[2]) / 255 * a, ColorA: a,
		})
	}
	tri := func(x0, y0, x1, y1, x2, y2 float64) {
		base := uint16(len(verts))
		vert(x0, y0, feather)
		vert(x1, y1, feather)
		vert(x2, y2, feather)
		idx = append(idx, base, base+1, base+2)
	}
	tri(-halfRoot, -halfRoot, halfRoot, -halfRoot, 0, -radius)
	tri(-halfRoot, halfRoot, 0, radius, halfRoot, halfRoot)
	tri(-halfRoot, -halfRoot, -radius, 0, -halfRoot, halfRoot)
	tri(halfRoot, -halfRoot, halfRoot, halfRoot, radius, 0)
	r.drawWeaponFacets(screen, verts, idx)
	r.standeeVerts = verts[:0]
	r.standeeIdx = idx[:0]

	r.drawGlowRect(screen, cx, cy, math.Max(2, size*0.22), col, alpha, ebiten.BlendSourceOver)
	r.drawGlowRect(screen, cx, cy, math.Max(1.5, size*0.1), nock, alpha, ebiten.BlendSourceOver)
}

func (r *Renderer) drawArrowHeadOnIncoming(screen *ebiten.Image, cx, cy, size float64, col [3]int, alpha float64) {
	steel := mixColor(col, [3]int{205, 215, 225}, 0.72)
	highlight := mixColor(steel, [3]int{255, 255, 255}, 0.7)
	shadow := mixColor(steel, [3]int{55, 65, 75}, 0.48)
	radius := size * 0.62
	a := float32(alpha)

	verts := r.standeeVerts[:0]
	idx := r.standeeIdx[:0]
	vert := func(x, y float64, c [3]int) {
		verts = append(verts, ebiten.Vertex{
			DstX: float32(cx + x), DstY: float32(cy + y),
			SrcX: 0.5, SrcY: 0.5,
			ColorR: float32(c[0]) / 255 * a, ColorG: float32(c[1]) / 255 * a,
			ColorB: float32(c[2]) / 255 * a, ColorA: a,
		})
	}
	const facets = 8
	for k := 0; k < facets; k++ {
		angle0 := -math.Pi/2 + mathutil.RingAngle(k, facets)
		angle1 := -math.Pi/2 + mathutil.RingAngle(k+1, facets)
		rim := steel
		if k%2 == 0 {
			rim = shadow
		}
		base := uint16(len(verts))
		vert(0, 0, highlight)
		vert(math.Cos(angle0)*radius, math.Sin(angle0)*radius, rim)
		vert(math.Cos(angle1)*radius, math.Sin(angle1)*radius, rim)
		idx = append(idx, base, base+1, base+2)
	}
	r.drawWeaponFacets(screen, verts, idx)
	r.standeeVerts = verts[:0]
	r.standeeIdx = idx[:0]

	r.drawGlowRect(screen, cx, cy, math.Max(1.5, size*0.12), highlight, alpha, ebiten.BlendSourceOver)
}

// drawArrowQuadForeshortened collapses the visible shaft along its axis while
// preserving one screen-space anchor. It is the continuous turn from the
// right-hand release profile into the rear head-on silhouette.
func (r *Renderer) drawArrowQuadForeshortened(screen *ebiten.Image, cx, cy, size, angle, axialScale float64, col [3]int, alpha float64) {
	if size < 2 || alpha <= 0 || axialScale <= 0 {
		return
	}
	axialScale = math.Min(1, axialScale)
	ca, sa := math.Cos(angle), math.Sin(angle)
	crossScale := math.Sqrt(axialScale)
	half := size * 0.85 * axialScale             // half length of the whole arrow
	w := math.Max(0.45, size*0.10*crossScale)    // half width of the shaft
	headLen := size * 0.45 * axialScale          // arrowhead length
	headW := math.Max(0.6, size*0.22*crossScale) // arrowhead half width
	flLen := size * 0.45 * axialScale            // fletching length along the shaft
	flW := math.Max(0.55, size*0.26*crossScale)  // fletching height off the shaft

	steel := mixColor(col, [3]int{235, 235, 235}, 0.55)
	feather := mixColor(col, [3]int{255, 255, 255}, 0.35)

	a := float32(alpha)
	verts := r.standeeVerts[:0]
	idx := r.standeeIdx[:0]
	vert := func(lx, ly float64, c [3]int) {
		verts = append(verts, ebiten.Vertex{
			DstX: float32(cx + lx*ca - ly*sa), DstY: float32(cy + lx*sa + ly*ca),
			SrcX: 0.5, SrcY: 0.5,
			ColorR: float32(c[0]) / 255 * a, ColorG: float32(c[1]) / 255 * a,
			ColorB: float32(c[2]) / 255 * a, ColorA: a,
		})
	}
	tri := func(x0, y0, x1, y1, x2, y2 float64, c [3]int) {
		base := uint16(len(verts))
		vert(x0, y0, c)
		vert(x1, y1, c)
		vert(x2, y2, c)
		idx = append(idx, base, base+1, base+2)
	}

	// Shaft: from the tail to the head's base.
	shaftEnd := half - headLen
	tri(-half, -w, shaftEnd, -w, shaftEnd, w, col)
	tri(-half, -w, shaftEnd, w, -half, w, col)
	// Triangular head.
	tri(shaftEnd, -headW, half, 0, shaftEnd, headW, steel)
	// Two fletching triangles swept back off the tail.
	tri(-half+flLen, -w, -half, -w-flW, -half, -w, feather)
	tri(-half+flLen, w, -half, w+flW, -half, w, feather)

	r.drawWeaponFacets(screen, verts, idx)
	r.standeeVerts = verts[:0]
	r.standeeIdx = idx[:0]
}

// drawSlashEffects draws slash animations for melee weapons
func (r *Renderer) drawSlashEffects(screen *ebiten.Image) {
	// Held equipment and its complete trail share one camera-local frame.
	// Panini changes world rays, not the party's weapon size or swing path.
	previous := activeWorldRaster
	activeWorldRaster = nil
	defer func() { activeWorldRaster = previous }()
	if len(r.game.slashEffects) == 0 {
		return
	}
	cx := float64(r.game.worldWidth()) / 2
	screenH := float64(r.game.worldHeight())
	cy := screenH * meleeAnchorYFrac // lower on screen - it's the party's own weapon
	// Shared materials preserve the authored swing and weapon silhouette.
	for _, slash := range r.game.slashEffects {
		if !slash.Active || slash.MaxFrames <= 0 {
			continue
		}
		r.drawMeleeParticles(screen, slash, cx, cy, screenH)
	}
}

// drawHitEffects draws spell impact particles.
func (r *Renderer) drawHitEffects(screen *ebiten.Image) {
	screenWidth := r.game.worldWidth()
	centerY := r.game.viewHorizon()

	// Draw spell hit particles
	for i := range r.game.spellHitEffects {
		effect := &r.game.spellHitEffects[i]
		if !effect.Active {
			continue
		}

		if effect.BurstLife > 0 && effect.BurstAge < effect.BurstLife && len(effect.Particles) > 0 {
			anchor := effect.Particles[0]
			x, depth, ok := r.game.renderHelper.projectToScreenX(anchor.X, anchor.Y)
			if ok && depth >= 10 && depth <= r.game.camera.ViewDist {
				scale := r.game.viewFocal() / (depth * r.game.camera.FOV)
				radius := effect.BurstRadius * scale
				r.drawImpactCloud(screen, float64(x), centerY+effect.Anchor.centerOffset(r.game, depth, float64(x)), radius, radius*.85, float64(effect.BurstAge)/float64(effect.BurstLife), effect.BurstColor, .85, int(anchor.X*31+anchor.Y*19), effect.BurstDust)
			}
		}

		for j := range effect.Particles {
			particle := &effect.Particles[j]
			if !particle.Active {
				continue
			}

			// Anchor the burst on the SAME horizontal projection the sprite uses
			// (camera-plane, via projectToScreenX) - the old centerX+relX*scale
			// used a screenHeight/fov lateral coefficient that disagreed with the
			// sprite's screenW/(2*tan(fov/2)), so off-axis impacts (e.g. an AoE
			// splash on a mob to the side) drew pulled toward screen center.
			anchorX, depth, ok := r.game.renderHelper.projectToScreenX(particle.X, particle.Y)
			if !ok || depth < 10 || depth > r.game.camera.ViewDist {
				continue
			}

			fov := r.game.camera.FOV
			// Particle size, spread and cloud radius are authored in the same
			// impact-plane units. Project all of them at the actual hit depth;
			// projectile sprite base sizes use a different unit convention.
			scale := r.game.viewFocal() / (depth * fov)
			screenX := float64(anchorX) + particle.OffsetX*scale
			screenY := centerY + effect.Anchor.centerOffset(r.game, depth, float64(anchorX)) + particle.OffsetY*scale

			if particle.DepthTest {
				if depth < 10 || depth > r.game.camera.ViewDist || r.game.wallHides(int(screenX), depth, 2, screenY) {
					continue
				}
			}

			if screenX < -20 || screenX > float64(screenWidth)+20 {
				continue
			}

			if particle.MaxLife <= 0 {
				continue
			}
			lifeRatio := math.Max(0, math.Min(1, float64(particle.LifeTime)/float64(particle.MaxLife)))
			if particle.Star {
				size := spellParticleScreenSize(particle.Size, lifeRatio, scale)
				tw := 0.7 + 0.3*math.Sin(r.game.worldSeconds()*54+float64(j))
				r.drawSparkStar(screen, screenX, screenY, size*0.9,
					particle.Color, mixColor(particle.Color, [3]int{255, 255, 255}, .6), lifeRatio*tw, 1)
				continue
			}
			// Convert the projected full-face diameter to the shard mesh scale.
			// drawWeaponShard expands by this same factor; it is not an extra
			// distance reduction. Erosion keeps the face readable during fade.
			size := spellParticleScreenSize(particle.Size, .72+.28*lifeRatio, scale) / weaponShardDiameter
			seed := int(particle.X*31+particle.Y*19) + j*47 + particle.MaxLife*13
			r.drawWeaponShard(screen, screenX, screenY, size, particle.Color, math.Sqrt(lifeRatio), 1-lifeRatio, seed, particle.Solid)
		}
	}
}

// floorAtlasLayout is shared by preparation and exact disk-cache validation.
func floorAtlasLayout(textures []floorTexture) (int, int, int, int) {
	tileW := textures[0].width
	tileH := textures[0].height
	// Levels halve cleanly only while both dimensions stay even.
	maxMip := 0
	for w, h := tileW, tileH; w%2 == 0 && h%2 == 0 && maxMip < maxFloorMipLevels; w, h = w/2, h/2 {
		maxMip++
	}
	atlasH := tileH
	if maxMip > 0 {
		atlasH = tileH * 2
	}
	return tileW, tileH, maxMip, atlasH
}
