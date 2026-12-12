package game

import (
	"context"
	"image"
	"image/draw"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// mapRenderPrewarmPlan is the data-only inventory of resources that can render
// in the current world. It is built from the map caches, live/authored monster
// rosters, NPC definitions, and container sprite index. Keeping discovery
// separate from GPU preparation makes the coverage testable without a Draw
// frame and keeps the prewarmer independent of camera position.
type mapRenderPrewarmPlan struct {
	tileTypes          []world.TileType3D
	tileSprites        []string
	wallSprites        []string
	treeSprites        []string
	crossedPropSprites []string
	environmentSprites []processedSpriteKey
	npcDecodeSprites   []string
	npcSprites         []mapNPCPrewarmResource
	monsterDecode      []mapMonsterPrewarmResource
	monsterSprites     []mapMonsterPrewarmResource
	containerDecode    []string
	containerSprites   []string
	// propPoses are the prop models whose face trees the region builds off
	// the frame, one per model, scale and yaw.
	propPoses []propPose
}

type mapNPCPrewarmResource struct {
	name              string
	prefix            string
	stableImage       bool
	warmVisibleBounds bool
}

type mapMonsterPrewarmResource struct {
	key        string
	spriteName string
}

type mapRenderSourceKey struct {
	name          string
	animationType string
}

// mapRenderRegionResources is the single ownership manifest for one logical
// region. The same manifest drives retention and eviction, so resource scope
// cannot drift between source images and their derived render caches.
type mapRenderRegionResources struct {
	standees  map[standeeCoreKey]struct{}
	sources   map[mapRenderSourceKey]struct{}
	processed map[processedSpriteKey]struct{}
	walls     map[*ebiten.Image]struct{}
	skies     map[string]struct{}
}

type mapRenderPrewarmStats struct {
	spriteFiles     int
	animationSheets int
	standeeFrames   int
	wallTextures    int
	uploadImages    int
}

type mapRenderPrewarmTask struct {
	queueBudget        *graphics.PreparationBudget
	mapKey             string
	plan               mapRenderPrewarmPlan
	pendingSourceNames map[string]int
	sourcesChanged     bool
	priorities         mapRenderPrewarmPriorities
	prewarmer          *mapRenderPrewarmer
	preparedSprites    <-chan graphics.PreparedSpriteResource
	spriteCommit       *graphics.PreparedSpriteCommit
	spriteCommitReq    graphics.SpriteResourceRequest
	spriteCommitFound  bool
	preparedSkies      <-chan mapRenderPreparedSky
	skyCommit          *mapRenderSkyCommit
	spritesDone        bool
	skiesDone          bool
	steps              []mapRenderPrewarmStep
	waitingSteps       []mapRenderPrewarmStep
	nextStep           int
	ctx                context.Context
	cancel             context.CancelFunc
	state              mapRenderTaskState
	generation         uint64
	world              *world.World3D
	cpuImages          map[*ebiten.Image]*image.RGBA
	standeeJobs        []mapRenderStandeeJob
	wallRipmapBuilders []*mapRenderWallRipmapBuilder
	preparedStandees   <-chan mapRenderPreparedStandee
	standeeCommit      *mapRenderStandeeCommit
	// preparedPropTrees delivers one result per prop face tree built; nil
	// once it has closed.
	preparedPropTrees <-chan struct{}
}

type mapRenderPrewarmStep func(deadline time.Time) bool

type mapRenderStandeeJob struct {
	key    standeeCoreKey
	source *ebiten.Image
	cpu    *image.RGBA
	// Resolved on the main thread; workers never read renderer state.
	silhouetteEdge bool
}

type mapRenderPreparedStandee struct {
	lease    *graphics.PreparationLease
	key      standeeCoreKey
	source   *ebiten.Image
	prepared standeePreparedPixels
}

type mapRenderImageWrite struct {
	image *ebiten.Image
	cpu   *image.RGBA
	row   int
}

// mapRenderStandeeCommit keeps all GPU images private until every mip level is
// populated. It makes a multi-megabyte standee chain use the same bounded
// pixel writes as decoded sprites and gives cancellation an explicit owner for
// every in-flight image.
type mapRenderStandeeCommit struct {
	key           standeeCoreKey
	source        *ebiten.Image
	sticker       *ebiten.Image
	core          *ebiten.Image
	stickerLevels []*ebiten.Image
	coreLevels    []*ebiten.Image
	// sheet holds the reduced levels of both chains when they pack into one.
	sheet *standeeSheet
	// rows bounds what each level of either chain can colour.
	rows   []standeeLevelRows
	writes []mapRenderImageWrite
	owned  []*ebiten.Image
	done   bool
}

func newMapRenderStandeeCommit(prepared mapRenderPreparedStandee) *mapRenderStandeeCommit {
	defer prepared.lease.Release()
	c := &mapRenderStandeeCommit{key: prepared.key, source: prepared.source, rows: prepared.prepared.rows}
	if prepared.source == nil || prepared.prepared.sticker == nil || prepared.prepared.core == nil {
		c.done = true
		return c
	}
	makeImage := func(cpu *image.RGBA) *ebiten.Image {
		if cpu == nil || cpu.Bounds().Dx() <= 0 || cpu.Bounds().Dy() <= 0 {
			return nil
		}
		img := newStandeeTexture(cpu.Bounds())
		c.writes = append(c.writes, mapRenderImageWrite{image: img, cpu: cpu})
		c.owned = append(c.owned, img)
		return img
	}
	c.sticker = prepared.source
	if standeeMipBaseNeedsCopy(prepared.source, prepared.prepared.sticker) {
		c.sticker = makeImage(prepared.prepared.sticker)
	}
	c.core = makeImage(prepared.prepared.core)
	if c.sticker == nil || c.core == nil {
		c.cancel()
		return c
	}
	if c.sheet = newStandeeSheet(prepared.prepared.stickerMips, prepared.prepared.coreMips); c.sheet != nil {
		c.owned = append(c.owned, c.sheet.image)
	}
	reduced := func(cpu *image.RGBA, views []*ebiten.Image, k int) *ebiten.Image {
		if c.sheet == nil {
			return makeImage(cpu)
		}
		c.writes = append(c.writes, mapRenderImageWrite{image: views[k], cpu: cpu})
		return views[k]
	}
	c.stickerLevels = append(c.stickerLevels, c.sticker)
	for k, cpu := range prepared.prepared.stickerMips[1:] {
		if level := reduced(cpu, c.sheet.stickerViews(), k+1); level != nil {
			c.stickerLevels = append(c.stickerLevels, level)
		}
	}
	c.coreLevels = append(c.coreLevels, c.core)
	for k, cpu := range prepared.prepared.coreMips[1:] {
		if level := reduced(cpu, c.sheet.coreViews(), k+1); level != nil {
			c.coreLevels = append(c.coreLevels, level)
		}
	}
	return c
}

func (c *mapRenderStandeeCommit) advance(r *Renderer, maxBytes int) (*ebiten.Image, *ebiten.Image, bool) {
	if c == nil || c.done {
		if c == nil {
			return nil, nil, true
		}
		return c.sticker, c.core, true
	}
	budget := maxBytes
	for len(c.writes) > 0 && (maxBytes <= 0 || budget > 0) {
		write := &c.writes[0]
		bounds := write.cpu.Bounds()
		width, height := bounds.Dx(), bounds.Dy()
		rowBytes := 4 * width
		rows := height - write.row
		if maxBytes > 0 {
			rows = min(rows, max(1, budget/rowBytes))
		}
		start := write.cpu.PixOffset(bounds.Min.X, bounds.Min.Y+write.row)
		end := start + rows*write.cpu.Stride
		// A sheet view keeps its position on the sheet.
		region := image.Rect(0, write.row, width, write.row+rows).Add(write.image.Bounds().Min)
		graphics.WritePixelsRegion(write.image, region, write.cpu.Pix[start:end])
		write.row += rows
		if maxBytes > 0 {
			budget -= rows * rowBytes
		}
		if write.row < height {
			break
		}
		c.writes[0] = mapRenderImageWrite{}
		c.writes = c.writes[1:]
	}
	if len(c.writes) > 0 {
		return nil, nil, false
	}
	if existing := r.standeeCoreCache[c.key]; existing != nil {
		sticker := c.source
		if bounded := r.standeeRenderSourceCache[c.key]; bounded != nil {
			sticker = bounded
		}
		c.cancel()
		c.sticker, c.core, c.done = sticker, existing, true
		r.trackResidentStandeeKey(c.key, c.source)
		return sticker, existing, true
	}
	if c.sticker != c.source {
		if r.standeeRenderSourceCache == nil {
			r.standeeRenderSourceCache = make(map[standeeCoreKey]*ebiten.Image)
		}
		r.standeeRenderSourceCache[c.key] = c.sticker
	}
	if r.standeeCoreCache == nil {
		r.standeeCoreCache = make(map[standeeCoreKey]*ebiten.Image)
	}
	r.standeeCoreCache[c.key] = c.core
	if r.standeeMipCache == nil {
		r.standeeMipCache = make(map[standeeMipKey]*mipChain)
	}
	// The chains own their images; sheet views belong to the sheet, which the
	// sticker chain owns.
	stickerOwned := append([]*ebiten.Image(nil), c.stickerLevels[1:]...)
	coreOwned := append([]*ebiten.Image(nil), c.coreLevels...)
	if c.sheet != nil {
		stickerOwned, coreOwned = []*ebiten.Image{c.sheet.image}, coreOwned[:1]
		if r.standeeSheets == nil {
			r.standeeSheets = make(map[standeeCoreKey]*standeeSheet)
		}
		r.standeeSheets[c.key] = c.sheet
	}
	if c.sticker != c.source {
		stickerOwned = append(stickerOwned, c.sticker)
	}
	r.standeeMipCache[standeeMipKey{frame: c.key, layer: standeeMipSticker}] = &mipChain{
		levels: c.stickerLevels, owned: stickerOwned, rows: c.rows,
	}
	r.standeeMipCache[standeeMipKey{frame: c.key, layer: standeeMipCore}] = &mipChain{
		levels: c.coreLevels, owned: coreOwned, rows: c.rows,
	}
	c.owned = nil
	c.done = true
	r.trackResidentStandeeKey(c.key, c.source)
	return c.sticker, c.core, true
}

func (c *mapRenderStandeeCommit) cancel() {
	if c == nil || c.done {
		return
	}
	seen := make(map[*ebiten.Image]struct{}, len(c.owned))
	for _, img := range c.owned {
		if img == nil {
			continue
		}
		if _, duplicate := seen[img]; duplicate {
			continue
		}
		seen[img] = struct{}{}
		img.Deallocate()
	}
	c.writes = nil
	c.owned = nil
	c.stickerLevels = nil
	c.coreLevels = nil
	c.sheet = nil
	c.sticker = nil
	c.core = nil
	c.done = true
}

const (
	mapRenderSpriteCommitChunkBytes = 256 << 10
	mapRenderDerivedFrameBudget     = 1500 * time.Microsecond
	mapRenderLoadMarginInTiles      = 4
	mapRenderLoadFOVMargin          = 20 * math.Pi / 180
)

type mapRenderPreparedSky struct {
	lease *graphics.PreparationLease
	name  string
	image *image.RGBA
}

type mapRenderSkyCommit struct {
	name  string
	image *ebiten.Image
	cpu   *image.RGBA
	row   int
}

func (c *mapRenderSkyCommit) cancel() {
	if c == nil {
		return
	}
	if c.image != nil {
		c.image.Deallocate()
	}
	c.image = nil
	c.cpu = nil
	c.row = 0
}

func (c *mapRenderSkyCommit) advance(maxBytes int) bool {
	if c == nil || c.image == nil || c.cpu == nil {
		return true
	}
	bounds := c.cpu.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || c.row >= height {
		return true
	}
	rowBytes := 4 * width
	rows := min(height-c.row, max(1, maxBytes/rowBytes))
	start := c.cpu.PixOffset(bounds.Min.X, bounds.Min.Y+c.row)
	end := start + rows*c.cpu.Stride
	region := image.Rect(0, c.row, width, c.row+rows)
	graphics.WritePixelsRegion(c.image, region, c.cpu.Pix[start:end])
	c.row += rows
	return c.row >= height
}

type mapRenderUpload struct {
	image *ebiten.Image
	task  *mapRenderPrewarmTask
}

type mapRenderPrewarmScope struct {
	mapKey   string
	region   *world.OpenWorldRegion
	regions  []world.OpenWorldRegion
	tileSize float64
}

// containsTile reports the tiles this region prepares: its own footprint,
// and the tiles outside every footprint (corridors, the void between maps)
// that lie nearest to it, so that art has exactly one owner too.
func (s mapRenderPrewarmScope) containsTile(tx, ty int) bool {
	if s.region == nil {
		return true
	}
	p := image.Pt(tx, ty)
	if p.In(s.region.TileBounds()) {
		return true
	}
	nearest, best := "", math.MaxInt
	for i := range s.regions {
		b := s.regions[i].TileBounds()
		if p.In(b) {
			return false
		}
		dx := max(b.Min.X-tx, 0, tx-(b.Max.X-1))
		dy := max(b.Min.Y-ty, 0, ty-(b.Max.Y-1))
		if d := dx*dx + dy*dy; d < best {
			nearest, best = s.regions[i].MapKey, d
		}
	}
	return nearest == s.mapKey
}

func (s mapRenderPrewarmScope) containsWorld(x, y float64) bool {
	if s.region == nil || s.tileSize <= 0 {
		return true
	}
	return s.containsTile(int(x/s.tileSize), int(y/s.tileSize))
}

func (r *Renderer) mapRenderPrewarmScope(mapKey string) mapRenderPrewarmScope {
	currentWorld := r.game.GetCurrentWorld()
	scope := mapRenderPrewarmScope{
		mapKey:   mapKey,
		tileSize: float64(r.game.config.GetTileSize()),
	}
	if wm := world.GlobalWorldManager; wm != nil && currentWorld == wm.OpenWorld {
		scope.region = wm.OpenWorldRegionByKey(mapKey)
		scope.regions = wm.OpenWorldRegions
	}
	return scope
}

func normalizedAuthoredSpriteName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".png")
	if name == "" || name == "none" {
		return ""
	}
	return name
}

func sortedStringSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// mapRenderPrewarmPriorities is the camera-dependent companion of a plan: the
// minimal stream score seen per normalized sprite name. Smaller warms earlier.
// The plan itself stays camera-independent; this is recomputed from the live
// camera when the task starts, so restarting a region re-aims the stream.
type mapRenderPrewarmPriorities map[string]float64

// mapRenderOffscreenStreamPenalty pushes every out-of-view use site behind all
// in-view ones while preserving distance order within each group - the player
// can turn faster than a region streams, so off-screen proximity still counts.
const mapRenderOffscreenStreamPenalty = 1e12

func wrapAngleDelta(delta float64) float64 {
	delta = math.Mod(delta+math.Pi, 2*math.Pi)
	if delta < 0 {
		delta += 2 * math.Pi
	}
	return delta - math.Pi
}

// mapRenderStreamScore ranks one authored use site for the streaming order:
// squared camera distance, penalized when the site sits outside the current
// view wedge (with the same margin the region loader uses).
func mapRenderStreamScore(camX, camY, camAngle, fov, x, y float64) float64 {
	dx, dy := x-camX, y-camY
	score := dx*dx + dy*dy
	if math.Abs(wrapAngleDelta(math.Atan2(dy, dx)-camAngle)) > fov/2+mapRenderLoadFOVMargin {
		score += mapRenderOffscreenStreamPenalty
	}
	return score
}

// observe keeps the best score per name. It is the single owner of the
// "no position, no score" rule: an unscored (or +Inf-scored) name is absent
// from the map, which score() reports as +Inf, so those resources keep the
// plan's deterministic alphabetical tail order.
func observeMinScore[K comparable](scores map[K]float64, key K, score float64) {
	if existing, known := scores[key]; !known || score < existing {
		scores[key] = score
	}
}

func (p mapRenderPrewarmPriorities) observe(name string, score float64) {
	if name == "" || math.IsInf(score, 1) {
		return
	}
	observeMinScore(p, name, score)
}

func (p mapRenderPrewarmPriorities) score(name string) float64 {
	if score, known := p[name]; known {
		return score
	}
	return math.Inf(1)
}

// orderedByStreamPriority returns items reordered so the best-scored names
// leave the stream first. Stable: unscored or tied entries keep the plan's
// deterministic alphabetical order, and the input slice is never mutated.
func orderedByStreamPriority[T any](items []T, priorities mapRenderPrewarmPriorities, name func(T) string) []T {
	if len(priorities) == 0 || len(items) < 2 {
		return items
	}
	ordered := append([]T(nil), items...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return priorities.score(name(ordered[i])) < priorities.score(name(ordered[j]))
	})
	return ordered
}

func orderedNamesByStreamPriority(names []string, priorities mapRenderPrewarmPriorities) []string {
	return orderedByStreamPriority(names, priorities, func(name string) string { return name })
}

// orderedMapRenderSourceRequests is the decode-stream order: the plan's
// deterministic request set, reordered so the camera's nearest visible
// resources leave the decode worker first.
func orderedMapRenderSourceRequests(plan mapRenderPrewarmPlan, priorities mapRenderPrewarmPriorities) []graphics.SpriteResourceRequest {
	return orderedByStreamPriority(mapRenderSourceRequests(plan), priorities,
		func(request graphics.SpriteResourceRequest) string { return request.Name })
}

// resolveMonsterPrewarmResources propagates each seed's stream score through
// the summon graph. A key may be revisited only when a strictly better score
// reaches it; this makes diamonds deterministic and still terminates cycles.
func resolveMonsterPrewarmResources(seeds map[string]float64, priorities mapRenderPrewarmPriorities) map[mapMonsterPrewarmResource]struct{} {
	type pendingMonster struct {
		key   string
		score float64
	}
	pending := make([]pendingMonster, 0, len(seeds))
	for key, score := range seeds {
		pending = append(pending, pendingMonster{key: key, score: score})
	}
	resources := make(map[mapMonsterPrewarmResource]struct{})
	bestResolved := make(map[string]float64)
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current.key == "" {
			continue
		}
		if best, resolved := bestResolved[current.key]; resolved && !(current.score < best) {
			continue
		}
		bestResolved[current.key] = current.score
		if monster.MonsterConfig == nil {
			continue
		}
		def, err := monster.MonsterConfig.GetMonsterByKey(current.key)
		if err != nil || def == nil {
			continue
		}
		if name := normalizedAuthoredSpriteName(def.GetSpriteFromConfig()); name != "" {
			resources[mapMonsterPrewarmResource{key: current.key, spriteName: name}] = struct{}{}
			priorities.observe(name, current.score)
		}
		for _, summonKey := range def.Abilities.SpawnedMonsters() {
			if summonKey != "" {
				pending = append(pending, pendingMonster{key: summonKey, score: current.score})
			}
		}
	}
	return resources
}

// collectMapRenderPrewarmPlanAndPriorities enumerates every resource the
// requested logical map can reveal later. In the unified open world, the scope
// limits both source images and derived resources to one placed region; the
// previous region stays resident across a seam. In particular it includes
// authored respawns, both day/night packs, NPC-triggered and boss-triggered
// summons, visited NPC art, encounter reward chests, and the indexed loot-bag
// family.
//
// It makes ONE walk over the authored use sites and returns both outputs of it:
// the camera-independent plan and its camera-dependent stream priorities (each
// name's best mapRenderStreamScore across the sites that were visited with a
// position in hand).
func (r *Renderer) collectMapRenderPrewarmPlanAndPriorities(scope mapRenderPrewarmScope) (mapRenderPrewarmPlan, mapRenderPrewarmPriorities) {
	var plan mapRenderPrewarmPlan
	priorities := make(mapRenderPrewarmPriorities)
	if r == nil || r.game == nil || r.game.sprites == nil {
		return plan, priorities
	}
	currentWorld := r.game.GetCurrentWorld()
	if currentWorld == nil {
		return plan, priorities
	}
	mapKey := scope.mapKey
	streamScoreAt := func(x, y float64) float64 {
		if cam := r.game.camera; cam != nil {
			return mapRenderStreamScore(cam.X, cam.Y, cam.Angle, r.game.viewFOV(), x, y)
		}
		return math.Inf(1)
	}

	tileTypes := make(map[world.TileType3D]struct{})
	tileSprites := make(map[string]struct{})
	wallSprites := make(map[string]struct{})
	treeSprites := make(map[string]struct{})
	crossedPropSprites := make(map[string]struct{})
	environmentSprites := make(map[processedSpriteKey]struct{})
	npcDecodeSprites := make(map[string]struct{})
	npcSprites := make(map[mapNPCPrewarmResource]struct{})
	propPoses := make(map[propPose]struct{})
	monsterDecode := make(map[mapMonsterPrewarmResource]struct{})
	monsterSprites := make(map[mapMonsterPrewarmResource]struct{})
	// Monster keys carry the best stream score of the sites that referenced
	// them, so the summon-chain resolver can score the sprites it discovers.
	decodeMonsterKeys := make(map[string]float64)
	monsterKeys := make(map[string]float64)
	containerDecode := make(map[string]struct{})
	containerSprites := make(map[string]struct{})

	addContainerSprite := func(name string, score float64) {
		name = normalizedAuthoredSpriteName(name)
		if name == "" {
			return
		}
		containerDecode[name] = struct{}{}
		containerSprites[name] = struct{}{}
		priorities.observe(name, score)
	}
	addRewardSprites := func(rewards *monster.EncounterRewards, inScope bool, score float64) {
		if rewards == nil || !inScope {
			return
		}
		if rewards.TreasureChest != nil {
			addContainerSprite(rewards.TreasureChest.Sprite, score)
		}
		for i := range rewards.TreasureChests {
			addContainerSprite(rewards.TreasureChests[i].Sprite, score)
		}
	}

	if tm := world.GlobalTileManager; tm != nil {
		// Classic split maps have no region rect: their tile inventory comes
		// from the cached type list without positions, so tile art there stays
		// unscored (observe drops +Inf) and keeps the alphabetical tail order.
		tileScores := make(map[world.TileType3D]float64)
		if scope.region == nil {
			for _, tileType := range r.mapRenderTileTypes {
				tileTypes[tileType] = struct{}{}
			}
		} else {
			// The stitched world caches cover every region. Inventory only tiles
			// physically placed in this logical region; the retained neighbour
			// provides the art visible across a seam.
			for ty := 0; ty < currentWorld.Height; ty++ {
				for tx := 0; tx < currentWorld.Width; tx++ {
					if !scope.containsTile(tx, ty) {
						continue
					}
					x, y := TileCenterFromTile(tx, ty, scope.tileSize)
					tileType := currentWorld.GetTileAt(x, y)
					tileTypes[tileType] = struct{}{}
					observeMinScore(tileScores, tileType, streamScoreAt(x, y))
				}
			}
		}
		for tileType := range tileTypes {
			if isFireflySwarmTile(tileType) {
				continue // procedural motes; the legacy PNG is never drawn
			}
			renderType := tm.GetRenderType(tileType)
			switch renderType {
			case config.TileRenderWall, config.TileRenderCrossedStandee, config.TileRenderCrossedProp,
				config.TileRenderStandee, config.TileRenderLandmarkStandee:
			default:
				continue
			}
			name := normalizedAuthoredSpriteName(tm.GetSprite(tileType))
			if name == "" {
				continue
			}
			tileSprites[name] = struct{}{}
			if score, known := tileScores[tileType]; known {
				priorities.observe(name, score)
			}
			if renderType == config.TileRenderWall {
				wallSprites[name] = struct{}{}
			}
		}
		for i := range r.treeTilesCache {
			if !scope.containsTile(r.treeTilesCache[i].tileX, r.treeTilesCache[i].tileY) {
				continue
			}
			name := r.treeTilesCache[i].spriteName
			if name == "" {
				name = treeStandeeSpriteName(r.treeTilesCache[i].tileType)
			}
			if name = normalizedAuthoredSpriteName(name); name == "" {
				continue
			}
			// The per-cell selection is also needed by the flat tree fallback,
			// even when crossed-standee prewarming is disabled.
			tileSprites[name] = struct{}{}
			priorities.observe(name, streamScoreAt(r.treeTilesCache[i].worldX, r.treeTilesCache[i].worldY))
			// Prop crosses are tracked apart from trees: they draw as crosses
			// whatever trees_as_billboards says, so their prewarm cannot hide
			// behind that flag.
			if tm.GetRenderType(r.treeTilesCache[i].tileType) == config.TileRenderCrossedProp {
				crossedPropSprites[name] = struct{}{}
				continue
			}
			treeSprites[name] = struct{}{}
		}
		for i := range r.transparentSpritesCache {
			resource := r.transparentSpritesCache[i]
			if !scope.containsTile(resource.tileX, resource.tileY) {
				continue
			}
			if isFireflySwarmTile(resource.tileType) {
				continue
			}
			resource.spriteName = normalizedAuthoredSpriteName(resource.spriteName)
			if resource.spriteName != "" {
				environmentSprites[processedSpriteKey{
					tileType:   resource.tileType,
					spriteName: resource.spriteName,
				}] = struct{}{}
				priorities.observe(resource.spriteName, streamScoreAt(resource.worldX, resource.worldY))
			}
		}
	}

	for _, npc := range currentWorld.NPCs {
		if npc == nil {
			continue
		}
		inScope := scope.containsWorld(npc.X, npc.Y)
		npcScore := streamScoreAt(npc.X, npc.Y)
		baseName := normalizedAuthoredSpriteName(npc.Sprite)
		visitedName := normalizedAuthoredSpriteName(npc.VisitedSprite)
		if baseName != "" || visitedName != "" {
			category := npcRenderCatOf(npc)
			prefix, stableImage := "npc", false
			// Validation guarantees a landmark never carries grid_span_tiles.
			if category == catLandmark {
				prefix, stableImage = "landmark", true
			}
			warmBounds := npc.SizeClass != "" && category != catNPC
			names := []string{baseName, visitedName}
			if _, prop := activityProp(npc); prop != nil && prop.DormantSprite != "" {
				names = append(names, prop.DormantSprite)
			}
			for _, name := range names {
				if name == "" || !inScope {
					continue
				}
				npcDecodeSprites[name] = struct{}{}
				npcSprites[mapNPCPrewarmResource{
					name: name, prefix: prefix, stableImage: stableImage,
					warmVisibleBounds: warmBounds,
				}] = struct{}{}
				priorities.observe(name, npcScore)
			}
		}
		for _, summon := range npc.Summons {
			if inScope && summon != nil && summon.Monster != "" {
				observeMinScore(decodeMonsterKeys, summon.Monster, npcScore)
				observeMinScore(monsterKeys, summon.Monster, npcScore)
			}
		}
		if encounter := npc.EncounterData; encounter != nil {
			for _, encounterMonster := range encounter.Monsters {
				if encounterMonster == nil || encounterMonster.Type == "" {
					continue
				}
				if inScope {
					observeMinScore(decodeMonsterKeys, encounterMonster.Type, npcScore)
					observeMinScore(monsterKeys, encounterMonster.Type, npcScore)
				}
			}
			addRewardSprites(encounter.Rewards, inScope, npcScore)
		}
		if inScope && npc.PropModel != nil {
			// Whatever the 3D props setting, so turning it on draws at once.
			// The trees do not depend on how far the prop has been used.
			pose := r.game.propPose(npc)
			pose.progress = 0
			if _, seen := propPoses[pose]; !seen {
				propPoses[pose] = struct{}{}
				plan.propPoses = append(plan.propPoses, pose)
			}
		}
	}

	// Corpses outlive world.Monsters and must retain their animation resources.
	for _, corpse := range r.game.monsterCorpses {
		if scope.containsWorld(corpse.x, corpse.y) {
			resource := mapMonsterPrewarmResource{key: corpse.key, spriteName: corpse.spriteName}
			monsterDecode[resource] = struct{}{}
			monsterSprites[resource] = struct{}{}
			priorities.observe(corpse.spriteName, streamScoreAt(corpse.x, corpse.y))
		}
	}
	// Seed exact live sprite overrides first, then resolve every key through the
	// YAML definition below so its potential summons are included recursively.
	for _, mon := range currentWorld.Monsters {
		if mon == nil {
			continue
		}
		inScope := scope.containsWorld(mon.X, mon.Y)
		monsterScore := streamScoreAt(mon.X, mon.Y)
		if name := normalizedAuthoredSpriteName(mon.GetSpriteType()); inScope && name != "" {
			resource := mapMonsterPrewarmResource{key: mon.Key, spriteName: name}
			monsterDecode[resource] = struct{}{}
			monsterSprites[resource] = struct{}{}
			priorities.observe(name, monsterScore)
		}
		if inScope && mon.Key != "" {
			observeMinScore(decodeMonsterKeys, mon.Key, monsterScore)
			observeMinScore(monsterKeys, mon.Key, monsterScore)
		}
		for _, key := range mon.Abilities.SpawnedMonsters() {
			if inScope && key != "" {
				observeMinScore(decodeMonsterKeys, key, monsterScore)
				observeMinScore(monsterKeys, key, monsterScore)
			}
		}
		addRewardSprites(mon.EncounterRewards, inScope, monsterScore)
	}
	for _, spawn := range currentWorld.MonsterSpawns {
		if spawn.MonsterKey == "" {
			continue
		}
		if scope.containsTile(spawn.X, spawn.Y) {
			x, y := TileCenterFromTile(spawn.X, spawn.Y, scope.tileSize)
			spawnScore := streamScoreAt(x, y)
			observeMinScore(decodeMonsterKeys, spawn.MonsterKey, spawnScore)
			observeMinScore(monsterKeys, spawn.MonsterKey, spawnScore)
		}
	}

	for _, pack := range r.game.config.DayNight.Packs {
		if pack.Map != mapKey {
			continue
		}
		for _, night := range []bool{false, true} {
			for _, member := range pack.PhaseMembers(night) {
				if member.Monster != "" {
					observeMinScore(decodeMonsterKeys, member.Monster, math.Inf(1))
					observeMinScore(monsterKeys, member.Monster, math.Inf(1))
				}
			}
		}
	}

	if ecology := config.GlobalEcology; ecology != nil {
		if ecology.Fish != nil {
			if key := ecology.Fish.Species[mapKey]; key != "" {
				observeMinScore(decodeMonsterKeys, key, math.Inf(1))
				observeMinScore(monsterKeys, key, math.Inf(1))
			}
		}
		for _, population := range ecology.Populations {
			if population.Map != mapKey {
				continue
			}
			// Every species: one absent when the plan is built (night-only, not
			// yet respawned) would otherwise load in the middle of play.
			for _, species := range population.Species() {
				observeMinScore(decodeMonsterKeys, species, math.Inf(1))
				observeMinScore(monsterKeys, species, math.Inf(1))
			}
		}
	}
	for resource := range resolveMonsterPrewarmResources(decodeMonsterKeys, priorities) {
		monsterDecode[resource] = struct{}{}
	}
	for resource := range resolveMonsterPrewarmResources(monsterKeys, priorities) {
		monsterSprites[resource] = struct{}{}
	}

	for _, defaults := range groundContainerDefaults {
		addContainerSprite(defaults.sprite, math.Inf(1))
	}
	for i := range r.game.groundContainers {
		container := &r.game.groundContainers[i]
		if scope.containsWorld(container.X, container.Y) {
			addContainerSprite(container.effectiveSprite(), streamScoreAt(container.X, container.Y))
		}
	}
	// Every rarity bag can be created by a kill on any map. Chest art is
	// discovered from authored NPC/reward/current-container data above; loading
	// unrelated chest families here only bloats the open-world residency set.
	for _, name := range r.game.sprites.SpriteNamesWithPrefix("bag_") {
		addContainerSprite(name, math.Inf(1))
	}

	for tileType := range tileTypes {
		plan.tileTypes = append(plan.tileTypes, tileType)
	}
	sort.Slice(plan.tileTypes, func(i, j int) bool { return plan.tileTypes[i] < plan.tileTypes[j] })
	plan.tileSprites = sortedStringSet(tileSprites)
	plan.wallSprites = sortedStringSet(wallSprites)
	plan.treeSprites = sortedStringSet(treeSprites)
	plan.crossedPropSprites = sortedStringSet(crossedPropSprites)
	plan.npcDecodeSprites = sortedStringSet(npcDecodeSprites)
	plan.containerDecode = sortedStringSet(containerDecode)
	plan.containerSprites = sortedStringSet(containerSprites)
	for resource := range environmentSprites {
		plan.environmentSprites = append(plan.environmentSprites, resource)
	}
	sort.Slice(plan.environmentSprites, func(i, j int) bool {
		if plan.environmentSprites[i].tileType != plan.environmentSprites[j].tileType {
			return plan.environmentSprites[i].tileType < plan.environmentSprites[j].tileType
		}
		return plan.environmentSprites[i].spriteName < plan.environmentSprites[j].spriteName
	})
	for resource := range npcSprites {
		plan.npcSprites = append(plan.npcSprites, resource)
	}
	sort.Slice(plan.npcSprites, func(i, j int) bool {
		if plan.npcSprites[i].name != plan.npcSprites[j].name {
			return plan.npcSprites[i].name < plan.npcSprites[j].name
		}
		return plan.npcSprites[i].prefix < plan.npcSprites[j].prefix
	})
	for resource := range monsterSprites {
		if resource.spriteName != "" {
			plan.monsterSprites = append(plan.monsterSprites, resource)
		}
	}
	sort.Slice(plan.monsterSprites, func(i, j int) bool {
		if plan.monsterSprites[i].key != plan.monsterSprites[j].key {
			return plan.monsterSprites[i].key < plan.monsterSprites[j].key
		}
		return plan.monsterSprites[i].spriteName < plan.monsterSprites[j].spriteName
	})
	for resource := range monsterDecode {
		if resource.spriteName != "" {
			plan.monsterDecode = append(plan.monsterDecode, resource)
		}
	}
	sort.Slice(plan.monsterDecode, func(i, j int) bool {
		if plan.monsterDecode[i].key != plan.monsterDecode[j].key {
			return plan.monsterDecode[i].key < plan.monsterDecode[j].key
		}
		return plan.monsterDecode[i].spriteName < plan.monsterDecode[j].spriteName
	})
	return plan, priorities
}

type mapRenderPrewarmer struct {
	renderer          *Renderer
	task              *mapRenderPrewarmTask
	imagesByName      map[string]*ebiten.Image
	uploads           map[*ebiten.Image]struct{}
	resources         *mapRenderRegionResources
	animations        map[[2]string]struct{}
	cpuRequested      map[graphics.SpriteResourceRequest]bool
	cpuRequests       []graphics.SpriteResourceRequest
	waitingForCPU     bool
	shaderStickerMips *mipChain
	shaderCoreMips    *mipChain
	stats             mapRenderPrewarmStats
	lastResource      string
}

func newMapRenderPrewarmer(r *Renderer, task *mapRenderPrewarmTask) *mapRenderPrewarmer {
	return &mapRenderPrewarmer{
		renderer:     r,
		task:         task,
		imagesByName: make(map[string]*ebiten.Image),
		uploads:      make(map[*ebiten.Image]struct{}),
		resources: &mapRenderRegionResources{
			standees:  make(map[standeeCoreKey]struct{}),
			sources:   make(map[mapRenderSourceKey]struct{}),
			processed: make(map[processedSpriteKey]struct{}),
			walls:     make(map[*ebiten.Image]struct{}),
			skies:     make(map[string]struct{}),
		},
		animations: make(map[[2]string]struct{}),
	}
}

func (p *mapRenderPrewarmer) addUpload(img *ebiten.Image) {
	if img == nil {
		return
	}
	if _, seen := p.uploads[img]; seen {
		return
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	p.uploads[img] = struct{}{}
	// Submit each complete resource while later sources are still decoding.
	// The task owns it until publication or cancellation, and Draw retains its
	// existing byte/count budget. Never queue a partially populated image.
	p.renderer.queueMapRenderUpload(img, p.task)
}

func (p *mapRenderPrewarmer) sprite(name string) *ebiten.Image {
	if name == "" {
		return nil
	}
	if img, resolved := p.imagesByName[name]; resolved {
		return img
	}
	p.imagesByName[name] = nil
	if !p.renderer.game.sprites.HasSprite(name) {
		return nil
	}
	img := p.renderer.game.sprites.GetSprite(name)
	p.imagesByName[name] = img
	p.resources.sources[mapRenderSourceKey{name: name}] = struct{}{}
	p.addUpload(img)
	p.stats.spriteFiles++
	return img
}

func (p *mapRenderPrewarmer) processedSprite(resource processedSpriteKey) *ebiten.Image {
	base := p.sprite(resource.spriteName)
	if base == nil || world.GlobalTileManager == nil {
		return base
	}
	data := world.GlobalTileManager.GetTileData(resource.tileType)
	if data == nil || data.AlphaFromBrightness <= 0 {
		return base
	}
	if cached, ok := p.renderer.processedSpriteCache[resource]; ok {
		return cached
	}
	cpu := p.cpuImage(base)
	if cpu == nil {
		return p.renderer.getProcessedSpriteByName(resource.tileType, resource.spriteName)
	}
	processed, processedCPU := applyBrightnessToAlphaCPU(cpu, data.AlphaFromBrightness)
	p.renderer.cacheProcessedSprite(resource, processed)
	if processed != nil && processedCPU != nil {
		p.task.cpuImages[processed] = processedCPU
	}
	return processed
}

func (p *mapRenderPrewarmer) auraTileColor(tileType world.TileType3D) bool {
	if _, cached := p.renderer.auraTileColorCache[tileType]; cached || world.GlobalTileManager == nil {
		return true
	}
	sprite := p.sprite(world.GlobalTileManager.GetSprite(tileType))
	if !p.ensureCPUImage(sprite) {
		return false
	}
	cpu := p.cpuImage(sprite)
	if cpu == nil {
		p.renderer.auraTileColor(tileType)
		return true
	}
	if p.renderer.auraTileColorCache == nil {
		p.renderer.auraTileColorCache = make(map[world.TileType3D][3]int)
	}
	if rgb, ok := computeAuraTileColorFromPixels(cpu); ok {
		p.renderer.auraTileColorCache[tileType] = rgb
	} else {
		p.renderer.auraTileColorCache[tileType] = [3]int{-1, -1, -1}
	}
	return true
}

func (p *mapRenderPrewarmer) animationFrames(name, animationType string) []*ebiten.Image {
	cacheKey := [2]string{name, animationType}
	if _, resolved := p.animations[cacheKey]; resolved {
		if anim := p.renderer.game.sprites.GetAnimation(name, animationType); anim != nil {
			return anim.Frames
		}
		return nil
	}
	p.animations[cacheKey] = struct{}{}
	anim := p.renderer.game.sprites.GetAnimation(name, animationType)
	if anim == nil || len(anim.Frames) == 0 {
		return nil
	}
	p.resources.sources[mapRenderSourceKey{name: name, animationType: animationType}] = struct{}{}
	p.stats.animationSheets++
	for _, frame := range anim.Frames {
		p.addUpload(frame)
	}
	return anim.Frames
}

func (p *mapRenderPrewarmer) cpuImage(img *ebiten.Image) *image.RGBA {
	if p == nil || p.task == nil || img == nil {
		return nil
	}
	return p.task.cpuImages[img]
}

// Materialize CPU-only derivatives explicitly, once their source is available.
// Merely checking cpuImage never creates frames, processes pixels or loads art.
func (p *mapRenderPrewarmer) prepareCPUImage(img *ebiten.Image) {
	if img == nil || p.cpuImage(img) != nil {
		return
	}
	if sheet := p.renderer.animFrameOrigins[img]; sheet != nil {
		p.prepareCPUImage(sheet)
		if p.cpuImage(sheet) != nil {
			p.rememberCPUFrames(sheet, p.renderer.animFrameCache[sheet])
		}
	} else if key, ok := p.renderer.processedSpriteOrigins[img]; ok && world.GlobalTileManager != nil {
		if data := world.GlobalTileManager.GetTileData(key.tileType); data != nil {
			if cpu := p.cpuImage(p.imagesByName[key.spriteName]); cpu != nil {
				p.task.cpuImages[img] = brightnessToAlphaPixels(cpu, data.AlphaFromBrightness)
			}
		}
	}
}

// Reused GPU sources need no decode unless a new consumer needs CPU pixels.
// Suspend the derived step and use the same bounded worker/commit path as a
// cold source. Do not read the GPU back or retain decoded pixels across regions.
func (p *mapRenderPrewarmer) ensureCPUImage(img *ebiten.Image) bool {
	if img == nil || p.task == nil {
		return true
	}
	p.prepareCPUImage(img)
	if p.cpuImage(img) != nil {
		return true
	}
	root := img
	if sheet := p.renderer.animFrameOrigins[root]; sheet != nil {
		root = sheet
	}
	origin, ok := p.renderer.resourceOrigin(root)
	if !ok {
		return true // Non-file sources keep the existing fallback.
	}
	request := graphics.SpriteResourceRequest{Name: origin.source.name, AnimationType: origin.source.animationType}
	if origin.kind == renderResourceProcessed {
		request = graphics.SpriteResourceRequest{Name: origin.processed.spriteName}
	}
	if complete, requested := p.cpuRequested[request]; requested {
		p.waitingForCPU = !complete
		return complete // Failed decodes must not stall forever.
	}
	if p.cpuRequested == nil {
		p.cpuRequested = make(map[graphics.SpriteResourceRequest]bool)
	}
	p.cpuRequested[request] = false
	p.cpuRequests = append(p.cpuRequests, request)
	p.waitingForCPU = true
	return false
}

// rememberCPUFrames mirrors Renderer.animationFrames without reading any
// newly committed Ebiten image back from the GPU. Static environment and NPC
// sheets use SubImages, while monster animations already arrive as individual
// CPU-backed frames from SpriteManager.
func (p *mapRenderPrewarmer) rememberCPUFrames(sprite *ebiten.Image, frames []*ebiten.Image) {
	if p == nil || p.task == nil || sprite == nil {
		return
	}
	sheet := p.task.cpuImages[sprite]
	if sheet == nil {
		return
	}
	sheetBounds := sprite.Bounds()
	for _, frame := range frames {
		if frame == nil {
			continue
		}
		frameBounds := frame.Bounds()
		srcMin := image.Pt(
			sheet.Bounds().Min.X+frameBounds.Min.X-sheetBounds.Min.X,
			sheet.Bounds().Min.Y+frameBounds.Min.Y-sheetBounds.Min.Y,
		)
		srcRect := image.Rectangle{Min: srcMin, Max: srcMin.Add(frameBounds.Size())}
		if !srcRect.In(sheet.Bounds()) {
			continue
		}
		cpuFrame := image.NewRGBA(image.Rect(0, 0, frameBounds.Dx(), frameBounds.Dy()))
		draw.Draw(cpuFrame, cpuFrame.Bounds(), sheet, srcRect.Min, draw.Src)
		p.task.cpuImages[frame] = cpuFrame
	}
}

func (p *mapRenderPrewarmer) standee(prefix, name string, img *ebiten.Image, stableImage bool) bool {
	if img == nil {
		return true
	}
	key := makeStandeeCoreKey(p.renderer.prefixedStandeeKeyName(prefix, name), img, stableImage)
	p.lastResource = key.name
	if _, seen := p.resources.standees[key]; seen {
		return true
	}
	if p.renderer.standeeCoreCache[key] != nil {
		p.resources.standees[key] = struct{}{}
		return true
	}
	if !p.ensureCPUImage(img) {
		return false
	}
	p.resources.standees[key] = struct{}{}
	cpu := p.cpuImage(img)
	if cpu != nil && p.task != nil {
		p.task.standeeJobs = append(p.task.standeeJobs, mapRenderStandeeJob{key: key, source: img, cpu: cpu, silhouetteEdge: p.renderer.standeeCoreFromEdge(key.name)})
		p.stats.standeeFrames++
		return true
	}
	img = p.renderer.boundedStandeeRenderSource(key, img)
	p.addUpload(img)
	core := p.renderer.standeeCoreSilhouette(key, img)
	p.addUpload(core)
	p.stats.standeeFrames++
	p.recordStandeeUploads(key)
	return true
}

func (p *mapRenderPrewarmer) recordStandeeUploads(key standeeCoreKey) {
	sheet := p.renderer.standeeSheets[key]
	for _, layer := range []standeeMipLayer{standeeMipSticker, standeeMipCore} {
		chain := p.renderer.standeeMipCache[standeeMipKey{frame: key, layer: layer}]
		if chain == nil {
			continue
		}
		if layer == standeeMipSticker && p.shaderStickerMips == nil {
			p.shaderStickerMips = chain
		}
		if layer == standeeMipCore && p.shaderCoreMips == nil {
			p.shaderCoreMips = chain
		}
		for k, level := range chain.levels {
			// A sheet is one texture: submitted once in place of its views, it
			// takes one image of the frame's upload quota for all of them.
			if sheet.views(layer, k, level) {
				level = sheet.image
			}
			p.addUpload(level)
		}
	}
}

// prepareMapRenderPropTrees builds the face trees of the region's prop
// models on the standee workers, one result per tree. A tree already being
// built for a draw is waited for (propPose.faceTree).
func prepareMapRenderPropTrees(ctx context.Context, poses []propPose, gate *graphics.WorkerGate) <-chan struct{} {
	type job struct {
		pose  propPose
		faces int
	}
	var jobs []job
	for _, pose := range poses {
		for _, faces := range pose.faceTrees() {
			jobs = append(jobs, job{pose, faces})
		}
	}
	return graphics.PrepareOrdered(ctx, jobs, gate,
		func(context.Context, job) (*graphics.PreparationLease, bool) { return nil, true },
		func(j job, _ *graphics.PreparationLease) struct{} {
			j.pose.faceTree(j.faces)
			return struct{}{}
		})
}

// Computing these pixels is cheaper than compressing or reading their disk
// cache. Keep only the shared GPU result and the bounded in-flight CPU work.
// Sheets arrive in job order, built by as many workers as the gate admits.
func prepareMapRenderStandees(ctx context.Context, jobs []mapRenderStandeeJob, tint float64, gate *graphics.WorkerGate, budget *graphics.PreparationBudget) <-chan mapRenderPreparedStandee {
	return graphics.PrepareOrdered(ctx, jobs, gate,
		func(ctx context.Context, job mapRenderStandeeJob) (*graphics.PreparationLease, bool) {
			return budget.Acquire(ctx, int64(len(job.cpu.Pix))*3)
		},
		func(job mapRenderStandeeJob, lease *graphics.PreparationLease) mapRenderPreparedStandee {
			return mapRenderPreparedStandee{
				lease:    lease,
				key:      job.key,
				source:   job.source,
				prepared: prepareStandeePixels(job.cpu, tint, true, job.silhouetteEdge),
			}
		})
}

func (r *Renderer) resetMapRenderResourceResidency() {
	if r == nil {
		return
	}
	// Inventory the old world before dropping its manifests. GPU commits remain
	// private until publication and are cancelled separately on this owner.
	r.refreshRenderResourceRegistry()
	r.mapRenderGeneration++
	if task := r.mapRenderResourcePrewarmActive; task != nil {
		r.cancelMapRenderPrewarmTask(task)
	}
	r.mapRenderResourcePrewarmActive = nil
	r.mapRenderResidentMapKeys = nil
	r.mapRenderResourcesByMap = nil
	r.mapRenderUploadQueue = nil
	r.mapRenderUploadQueued = nil
	r.mapRenderShaderWarmTasks = nil
	r.refreshRenderResourceRegistry()
	all := make(map[renderResourceID]struct{}, len(r.mapRenderRegistry.records))
	for id := range r.mapRenderRegistry.records {
		all[id] = struct{}{}
	}
	r.mapRenderRegistry.releaseResources(all)
	r.drainRenderReleases(-1)
	r.standeeCoreCache = nil
	r.standeeRenderSourceCache = nil
	r.standeeMipCache = nil
	r.standeeSheets = nil
	r.processedSpriteCache = nil
	r.processedSpriteOrigins = nil
	r.animFrameOrigins = nil
	clear(r.lazySpriteCPUPixels)
	r.wallRipmaps = nil
	r.wallRipmapBytes = 0
	r.mapRenderResourcePrewarmPending = false
	r.mapRenderResourcePrewarmMapKeys = nil
	r.mapRenderLastCameraX = 0
	r.mapRenderLastCameraY = 0
	r.mapRenderLastCameraValid = false
}

func (r *Renderer) cancelMapRenderPrewarmTask(task *mapRenderPrewarmTask) {
	if task == nil {
		return
	}
	r.dropMapRenderTaskSubmissions(task)
	if !task.isCancelled() {
		task.state = mapRenderTaskCancelled
		if task.cancel != nil {
			task.cancel()
		}
	}
	if task.spriteCommit != nil {
		task.spriteCommit.Cancel()
		task.spriteCommit = nil
	}
	if task.skyCommit != nil {
		task.skyCommit.cancel()
		task.skyCommit = nil
	}
	if task.standeeCommit != nil {
		task.standeeCommit.cancel()
		task.standeeCommit = nil
	}
	for _, builder := range task.wallRipmapBuilders {
		builder.cancel()
	}
	task.wallRipmapBuilders = nil
	task.cpuImages = nil
	task.preparedSprites = nil
	task.preparedSkies = nil
	task.preparedStandees = nil
	task.preparedPropTrees = nil
	task.standeeJobs = nil
	task.steps, task.waitingSteps = nil, nil
}

func (r *Renderer) scheduleMapRenderResourcePrewarm(mapKey string) {
	if r == nil {
		return
	}
	for _, resident := range r.mapRenderResidentMapKeys {
		if resident == mapKey {
			return
		}
	}
	if active := r.mapRenderResourcePrewarmActive; active != nil && active.mapKey == mapKey && r.mapRenderTaskCurrent(active) {
		return
	}
	for _, queued := range r.mapRenderResourcePrewarmMapKeys {
		if queued == mapKey {
			return
		}
	}
	if mapKey == currentMapKey() {
		r.mapRenderResourcePrewarmMapKeys = append(r.mapRenderResourcePrewarmMapKeys, "")
		copy(r.mapRenderResourcePrewarmMapKeys[1:], r.mapRenderResourcePrewarmMapKeys[:len(r.mapRenderResourcePrewarmMapKeys)-1])
		r.mapRenderResourcePrewarmMapKeys[0] = mapKey
	} else {
		r.mapRenderResourcePrewarmMapKeys = append(r.mapRenderResourcePrewarmMapKeys, mapKey)
	}
	r.mapRenderResourcePrewarmPending = true
}

func (r *Renderer) cancelMapRenderPrewarmOutside(keep map[string]struct{}) {
	if r == nil {
		return
	}
	mapKeys := r.mapRenderResourcePrewarmMapKeys
	queued := mapKeys[:0]
	for _, mapKey := range mapKeys {
		if _, retained := keep[mapKey]; retained {
			queued = append(queued, mapKey)
		}
	}
	clear(mapKeys[len(queued):])
	r.mapRenderResourcePrewarmMapKeys = queued
	if active := r.mapRenderResourcePrewarmActive; active != nil {
		if _, retained := keep[active.mapKey]; !retained {
			r.cancelMapRenderPrewarmTask(active)
			r.mapRenderResourcePrewarmActive = nil
			if active.prewarmer != nil {
				r.deallocateMapRenderRegion(active.prewarmer.resources, r.retainedMapRenderResources())
			}
		}
	}
	r.mapRenderResourcePrewarmPending = r.mapRenderResourcePrewarmActive != nil || len(r.mapRenderResourcePrewarmMapKeys) > 0
}

// prepareMapRenderResidency returns false when mapKey is already resident.
// Visible-region reconciliation owns eviction; this helper only touches an
// existing region or reserves a new one for the pending prewarm.
func (r *Renderer) prepareMapRenderResidency(mapKey string) bool {
	for i, resident := range r.mapRenderResidentMapKeys {
		if resident != mapKey {
			continue
		}
		copy(r.mapRenderResidentMapKeys[i:], r.mapRenderResidentMapKeys[i+1:])
		r.mapRenderResidentMapKeys[len(r.mapRenderResidentMapKeys)-1] = mapKey
		return false
	}
	return true
}

type mapRenderViewPoint struct {
	x float64
	y float64
}

const (
	mapRenderViewArcSegments       = 12
	mapRenderUnloadDistanceInTiles = 8
)

func mapRenderPointInRect(p mapRenderViewPoint, minX, minY, maxX, maxY float64) bool {
	return p.x >= minX && p.x <= maxX && p.y >= minY && p.y <= maxY
}

func mapRenderPointInPolygon(p mapRenderViewPoint, polygon []mapRenderViewPoint) bool {
	inside := false
	for i, j := 0, len(polygon)-1; i < len(polygon); j, i = i, i+1 {
		a, b := polygon[i], polygon[j]
		if (a.y > p.y) == (b.y > p.y) {
			continue
		}
		x := (b.x-a.x)*(p.y-a.y)/(b.y-a.y) + a.x
		if p.x < x {
			inside = !inside
		}
	}
	return inside
}

func mapRenderSegmentsIntersect(a, b, c, d mapRenderViewPoint) bool {
	cross := func(p, q, r mapRenderViewPoint) float64 {
		return (q.x-p.x)*(r.y-p.y) - (q.y-p.y)*(r.x-p.x)
	}
	onSegment := func(p, q, r mapRenderViewPoint) bool {
		const epsilon = 1e-9
		return math.Abs(cross(p, q, r)) <= epsilon &&
			r.x >= math.Min(p.x, q.x)-epsilon && r.x <= math.Max(p.x, q.x)+epsilon &&
			r.y >= math.Min(p.y, q.y)-epsilon && r.y <= math.Max(p.y, q.y)+epsilon
	}
	abC, abD := cross(a, b, c), cross(a, b, d)
	cdA, cdB := cross(c, d, a), cross(c, d, b)
	if (abC > 0 && abD < 0 || abC < 0 && abD > 0) &&
		(cdA > 0 && cdB < 0 || cdA < 0 && cdB > 0) {
		return true
	}
	return onSegment(a, b, c) || onSegment(a, b, d) ||
		onSegment(c, d, a) || onSegment(c, d, b)
}

func mapRenderRegionIntersectsView(region *world.OpenWorldRegion, tileSize, cameraX, cameraY, angle, fov, distance float64) bool {
	if region == nil || tileSize <= 0 || fov <= 0 || distance <= 0 {
		return false
	}
	minX, minY, maxX, maxY := region.PixelBounds(tileSize)
	camera := mapRenderViewPoint{x: cameraX, y: cameraY}
	if mapRenderPointInRect(camera, minX, minY, maxX, maxY) {
		return true
	}

	// Circumscribe each small arc segment so the polygon never misses a region
	// that touches the circular far edge of the actual camera sector.
	step := fov / mapRenderViewArcSegments
	arcDistance := distance / math.Cos(step/2)
	polygon := make([]mapRenderViewPoint, 1, mapRenderViewArcSegments+2)
	polygon[0] = camera
	for i := 0; i <= mapRenderViewArcSegments; i++ {
		a := angle - fov/2 + float64(i)*step
		polygon = append(polygon, mapRenderViewPoint{
			x: cameraX + math.Cos(a)*arcDistance,
			y: cameraY + math.Sin(a)*arcDistance,
		})
	}

	rect := [4]mapRenderViewPoint{
		{x: minX, y: minY}, {x: maxX, y: minY},
		{x: maxX, y: maxY}, {x: minX, y: maxY},
	}
	for _, p := range polygon {
		if mapRenderPointInRect(p, minX, minY, maxX, maxY) {
			return true
		}
	}
	for _, p := range rect {
		if mapRenderPointInPolygon(p, polygon) {
			return true
		}
	}
	for i, a := range polygon {
		b := polygon[(i+1)%len(polygon)]
		for j, c := range rect {
			d := rect[(j+1)%len(rect)]
			if mapRenderSegmentsIntersect(a, b, c, d) {
				return true
			}
		}
	}
	return false
}

func visibleOpenWorldMapKeys(wm *world.WorldManager, camera *FirstPersonCamera, tileSize, fovMargin, distanceMargin float64, viewFOV float64) []string {
	if wm == nil || camera == nil || tileSize <= 0 {
		return nil
	}
	fov := viewFOV
	keys := make([]string, 0, len(wm.OpenWorldRegions))
	for i := range wm.OpenWorldRegions {
		region := &wm.OpenWorldRegions[i]
		if mapRenderRegionIntersectsView(region, tileSize, camera.X, camera.Y, camera.Angle,
			fov+fovMargin, camera.ViewDist+distanceMargin) {
			keys = append(keys, region.MapKey)
		}
	}
	sort.Strings(keys)
	return keys
}

func nearbyOpenWorldMapKeys(wm *world.WorldManager, camera *FirstPersonCamera, tileSize, distanceMargin float64) []string {
	if wm == nil || camera == nil || tileSize <= 0 {
		return nil
	}
	distance := camera.ViewDist + distanceMargin
	distanceSq := distance * distance
	keys := make([]string, 0, len(wm.OpenWorldRegions))
	for i := range wm.OpenWorldRegions {
		region := &wm.OpenWorldRegions[i]
		minX, minY, maxX, maxY := region.PixelBounds(tileSize)
		closestX := math.Max(minX, math.Min(camera.X, maxX))
		closestY := math.Max(minY, math.Min(camera.Y, maxY))
		dx, dy := closestX-camera.X, closestY-camera.Y
		if dx*dx+dy*dy <= distanceSq {
			keys = append(keys, region.MapKey)
		}
	}
	sort.Strings(keys)
	return keys
}

func mapRenderRegionDistanceSq(wm *world.WorldManager, mapKey string, x, y, tileSize float64) float64 {
	if wm == nil || tileSize <= 0 {
		return math.Inf(1)
	}
	var region *world.OpenWorldRegion
	for i := range wm.OpenWorldRegions {
		if wm.OpenWorldRegions[i].MapKey == mapKey {
			region = &wm.OpenWorldRegions[i]
			break
		}
	}
	if region == nil {
		return math.Inf(1)
	}
	minX, minY, maxX, maxY := region.PixelBounds(tileSize)
	closestX := math.Max(minX, math.Min(x, maxX))
	closestY := math.Max(minY, math.Min(y, maxY))
	dx, dy := closestX-x, closestY-y
	return dx*dx + dy*dy
}

func prioritizeMapRenderKeys(wm *world.WorldManager, keys []string, current string, camera *FirstPersonCamera, tileSize, moveX, moveY float64) {
	if len(keys) < 2 || camera == nil {
		return
	}
	directionLength := math.Hypot(moveX, moveY)
	if directionLength > 0.01 {
		moveX /= directionLength
		moveY /= directionLength
	} else {
		moveX, moveY = math.Cos(camera.Angle), math.Sin(camera.Angle)
	}
	predictedX := camera.X + moveX*mapRenderLoadMarginInTiles*tileSize
	predictedY := camera.Y + moveY*mapRenderLoadMarginInTiles*tileSize
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i] == current || keys[j] == current {
			return keys[i] == current
		}
		di := mapRenderRegionDistanceSq(wm, keys[i], predictedX, predictedY, tileSize)
		dj := mapRenderRegionDistanceSq(wm, keys[j], predictedX, predictedY, tileSize)
		if di != dj {
			return di < dj
		}
		return keys[i] < keys[j]
	})
}

func (r *Renderer) prioritizeMapRenderPrewarmQueue(loadKeys []string, moveX, moveY, tileSize float64) {
	if r == nil || r.game == nil || r.game.camera == nil {
		return
	}
	load := make(map[string]struct{}, len(loadKeys))
	for _, key := range loadKeys {
		load[key] = struct{}{}
	}
	current := currentMapKey()
	wm := world.GlobalWorldManager
	sort.SliceStable(r.mapRenderResourcePrewarmMapKeys, func(i, j int) bool {
		a, b := r.mapRenderResourcePrewarmMapKeys[i], r.mapRenderResourcePrewarmMapKeys[j]
		if a == current || b == current {
			return a == current
		}
		_, aVisible := load[a]
		_, bVisible := load[b]
		if aVisible != bVisible {
			return aVisible
		}
		pair := []string{a, b}
		prioritizeMapRenderKeys(wm, pair, current, r.game.camera, tileSize, moveX, moveY)
		return pair[0] == a
	})
}

func (r *Renderer) evictMapRenderResidencyOutside(keep map[string]struct{}) {
	if r == nil || len(r.mapRenderResidentMapKeys) == 0 {
		return
	}
	evictedResources := make([]*mapRenderRegionResources, 0)
	residentKeys := r.mapRenderResidentMapKeys
	retainedKeys := residentKeys[:0]
	for _, mapKey := range residentKeys {
		if _, retained := keep[mapKey]; retained {
			retainedKeys = append(retainedKeys, mapKey)
			continue
		}
		r.dropMapRenderUploads(mapKey)
		evictedResources = append(evictedResources, r.mapRenderResourcesByMap[mapKey])
		delete(r.mapRenderResourcesByMap, mapKey)
	}
	clear(residentKeys[len(retainedKeys):])
	r.mapRenderResidentMapKeys = retainedKeys
	if len(evictedResources) == 0 {
		return
	}
	retainedResources := r.retainedMapRenderResources()
	for _, resources := range evictedResources {
		r.deallocateMapRenderRegion(resources, retainedResources)
	}
}

// syncVisibleMapRenderResidency warms nearby regions, prioritizing the view. Once a
// neighbour is warm, distance-only retention prevents camera turns from
// destroying and rebuilding it; eviction happens after the party moves beyond
// view distance plus the spatial hysteresis margin.
func (r *Renderer) syncVisibleMapRenderResidency() {
	if r == nil || r.game == nil || !r.game.openWorldActive() {
		return
	}
	wm := world.GlobalWorldManager
	tileSize := float64(r.game.config.GetTileSize())
	moveX, moveY := 0.0, 0.0
	if r.mapRenderLastCameraValid {
		moveX = r.game.camera.X - r.mapRenderLastCameraX
		moveY = r.game.camera.Y - r.mapRenderLastCameraY
	}
	r.mapRenderLastCameraX = r.game.camera.X
	r.mapRenderLastCameraY = r.game.camera.Y
	r.mapRenderLastCameraValid = true
	// Residency reaches a lead past the required margin, so a region loads in
	// the background before it can come into view.
	lead := r.game.config.Graphics.Streaming.PrefetchLeadTiles
	loadKeys := nearbyOpenWorldMapKeys(wm, r.game.camera, tileSize,
		(mapRenderLoadMarginInTiles+lead)*tileSize)
	prioritizeMapRenderKeys(wm, loadKeys, currentMapKey(), r.game.camera, tileSize, moveX, moveY)
	retainKeys := nearbyOpenWorldMapKeys(wm, r.game.camera, tileSize,
		(mapRenderUnloadDistanceInTiles+lead)*tileSize)
	keep := make(map[string]struct{}, len(retainKeys)+1)
	for _, mapKey := range retainKeys {
		keep[mapKey] = struct{}{}
	}
	keep[currentMapKey()] = struct{}{}
	r.cancelMapRenderPrewarmOutside(keep)
	r.evictMapRenderResidencyOutside(keep)
	r.scheduleMapRenderResourcePrewarm(currentMapKey())
	for _, mapKey := range loadKeys {
		r.scheduleMapRenderResourcePrewarm(mapKey)
	}
	r.prioritizeMapRenderPrewarmQueue(loadKeys, moveX, moveY, tileSize)
	r.deallocateUnusedSkyPanoramas(nil)
}

func (r *Renderer) commitMapRenderResidency(mapKey string, resources *mapRenderRegionResources) {
	if r.mapRenderResourcesByMap == nil {
		r.mapRenderResourcesByMap = make(map[string]*mapRenderRegionResources)
	}
	r.mapRenderResourcesByMap[mapKey] = resources
	r.mapRenderResidentMapKeys = append(r.mapRenderResidentMapKeys, mapKey)
	r.refreshRenderResourceRegistry()
	r.deallocateUnusedSkyPanoramas(nil)
}

// Sky retention needs only membership, not a copy of every resident texture.
func (r *Renderer) retainsMapRenderSky(name string) bool {
	for _, key := range r.mapRenderResidentMapKeys {
		if resources := r.mapRenderResourcesByMap[key]; resources != nil {
			if _, ok := resources.skies[name]; ok {
				return true
			}
		}
	}
	if task := r.mapRenderResourcePrewarmActive; r.mapRenderTaskCurrent(task) && task.prewarmer != nil && task.prewarmer.resources != nil {
		_, ok := task.prewarmer.resources.skies[name]
		return ok
	}
	return false
}

func (r *Renderer) deallocateUnusedSkyPanoramas(keep map[string]struct{}) {
	if r == nil || r.game == nil {
		return
	}
	candidates := make(map[renderResourceID]struct{})
	for name, img := range r.game.skyPanoramaCache {
		if _, retained := keep[name]; retained || r.retainsMapRenderSky(name) || img == r.game.skyPanorama || img == r.game.skyPanoramaPrev {
			continue
		}
		candidates[renderResourceID{kind: renderResourceSky, name: name}] = struct{}{}
	}
	// This check runs every open-world tick. Unchanged skies do not change any
	// ownership; inventory the full dependency graph only when releasing one.
	if len(candidates) == 0 {
		return
	}
	r.refreshRenderResourceRegistry()
	for name := range keep {
		r.mapRenderRegistry.retain(renderResourceID{kind: renderResourceSky, name: name}, renderResourceOwner{role: "retained-sky"})
	}
	r.mapRenderRegistry.releaseResources(candidates)
}

func (r *Renderer) retainedMapRenderResources() *mapRenderRegionResources {
	keep := &mapRenderRegionResources{
		standees:  make(map[standeeCoreKey]struct{}),
		sources:   make(map[mapRenderSourceKey]struct{}),
		processed: make(map[processedSpriteKey]struct{}),
		walls:     make(map[*ebiten.Image]struct{}),
		skies:     make(map[string]struct{}),
	}
	for _, mapKey := range r.mapRenderResidentMapKeys {
		retainMapRenderRegionResources(keep, r.mapRenderResourcesByMap[mapKey])
	}
	if active := r.mapRenderResourcePrewarmActive; active != nil &&
		r.mapRenderTaskCurrent(active) && active.prewarmer != nil {
		retainMapRenderRegionResources(keep, active.prewarmer.resources)
	}
	return keep
}

func retainMapRenderRegionResources(keep, resources *mapRenderRegionResources) {
	if keep == nil || resources == nil {
		return
	}
	for key := range resources.standees {
		keep.standees[key] = struct{}{}
	}
	for key := range resources.sources {
		keep.sources[key] = struct{}{}
	}
	for key := range resources.processed {
		keep.processed[key] = struct{}{}
	}
	for img := range resources.walls {
		keep.walls[img] = struct{}{}
	}
	for name := range resources.skies {
		keep.skies[name] = struct{}{}
	}
}

func (r *Renderer) deallocateMapRenderRegion(resources, keep *mapRenderRegionResources) {
	if r == nil || resources == nil {
		return
	}
	r.refreshRenderResourceRegistry()
	candidates := r.registerResourceManifest(resources, nil)
	owner := renderResourceOwner{role: "retained-manifest"}
	r.registerResourceManifest(keep, &owner)
	r.mapRenderRegistry.releaseResources(candidates)
}

func (r *Renderer) trackResidentSourceRequest(request graphics.SpriteResourceRequest) {
	if request.Name == "" {
		return
	}
	r.trackCurrentMapRenderResource(nil, &mapRenderSourceKey{
		name: request.Name, animationType: request.AnimationType,
	}, nil)
}

func (r *Renderer) trackResidentProcessedKey(key processedSpriteKey) {
	if r.processedSpriteOrigins == nil {
		r.processedSpriteOrigins = make(map[*ebiten.Image]processedSpriteKey)
	}
	if img := r.processedSpriteCache[key]; img != nil {
		r.processedSpriteOrigins[img] = key
	}
	r.trackCurrentMapRenderResource(nil, &mapRenderSourceKey{name: key.spriteName}, &key)
}

// trackResidentStandeeKey accounts for an uncommon resource that escaped the
// authored prewarm inventory and was built lazily while rendering. The derived
// key and its underlying static/animation/processed source get the same owner,
// so eviction cannot retain the source or leave an aliased mip base dangling.
func (r *Renderer) trackResidentStandeeKey(key standeeCoreKey, source ...*ebiten.Image) {
	if r == nil {
		return
	}
	mapKey := currentMapKey()
	needsOwnership := false
	if resources := r.mapRenderResourcesByMap[mapKey]; resources != nil {
		_, owned := resources.standees[key]
		needsOwnership = !owned
	}
	if active := r.mapRenderResourcePrewarmActive; active != nil && r.mapRenderTaskCurrent(active) &&
		active.mapKey == mapKey && active.prewarmer != nil {
		_, owned := active.prewarmer.resources.standees[key]
		needsOwnership = needsOwnership || !owned
	}
	if !needsOwnership {
		return
	}
	var sourceKey *mapRenderSourceKey
	var processedKey *processedSpriteKey
	if len(source) > 0 && source[0] != nil {
		img := source[0]
		if key, ok := r.processedSpriteOrigins[img]; ok {
			owned := key
			processedKey = &owned
			base := mapRenderSourceKey{name: key.spriteName}
			sourceKey = &base
		}
		if sourceKey == nil && r.game != nil && r.game.sprites != nil {
			if root := r.animFrameOrigins[img]; root != nil {
				img = root
			}
			request, ok := r.game.sprites.ResourceForImage(img)
			if ok {
				owned := mapRenderSourceKey{name: request.Name, animationType: request.AnimationType}
				sourceKey = &owned
			}
		}
	}
	r.trackCurrentMapRenderResource(&key, sourceKey, processedKey)
}

func (r *Renderer) trackCurrentMapRenderResource(standee *standeeCoreKey, source *mapRenderSourceKey, processed *processedSpriteKey) {
	if r == nil {
		return
	}
	mapKey := currentMapKey()
	track := func(resources *mapRenderRegionResources) {
		if resources == nil {
			return
		}
		if standee != nil {
			if resources.standees == nil {
				resources.standees = make(map[standeeCoreKey]struct{})
			}
			resources.standees[*standee] = struct{}{}
		}
		if source != nil {
			if resources.sources == nil {
				resources.sources = make(map[mapRenderSourceKey]struct{})
			}
			resources.sources[*source] = struct{}{}
		}
		if processed != nil {
			if resources.processed == nil {
				resources.processed = make(map[processedSpriteKey]struct{})
			}
			resources.processed[*processed] = struct{}{}
		}
	}
	track(r.mapRenderResourcesByMap[mapKey])
	if active := r.mapRenderResourcePrewarmActive; active != nil &&
		r.mapRenderTaskCurrent(active) && active.mapKey == mapKey && active.prewarmer != nil {
		track(active.prewarmer.resources)
	}
}

func mapRenderSourceRequests(plan mapRenderPrewarmPlan) []graphics.SpriteResourceRequest {
	requests := make(map[graphics.SpriteResourceRequest]struct{})
	addSprite := func(name string) {
		if name != "" {
			requests[graphics.SpriteResourceRequest{Name: name}] = struct{}{}
		}
	}
	addMonster := func(resource mapMonsterPrewarmResource) {
		if resource.spriteName == "" {
			return
		}
		addSprite(resource.spriteName)
		for _, animationType := range []string{"walking_r", "walking_l", "attacking_r", "attacking_l", "dying_r", "dying_l"} {
			requests[graphics.SpriteResourceRequest{Name: resource.spriteName, AnimationType: animationType}] = struct{}{}
		}
		for _, kind := range monsterSpecialAnimations(resource.key) {
			for _, direction := range []string{"_r", "_l"} {
				requests[graphics.SpriteResourceRequest{Name: resource.spriteName, AnimationType: kind + direction}] = struct{}{}
			}
		}
	}
	for _, names := range [][]string{plan.tileSprites, plan.wallSprites, plan.treeSprites, plan.crossedPropSprites, plan.npcDecodeSprites, plan.containerDecode, plan.containerSprites} {
		for _, name := range names {
			addSprite(name)
		}
	}
	for _, resource := range plan.environmentSprites {
		addSprite(resource.spriteName)
	}
	for _, resource := range plan.npcSprites {
		addSprite(resource.name)
	}
	for _, resource := range plan.monsterDecode {
		addMonster(resource)
	}
	for _, resource := range plan.monsterSprites {
		addMonster(resource)
	}
	out := make([]graphics.SpriteResourceRequest, 0, len(requests))
	for request := range requests {
		out = append(out, request)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].AnimationType < out[j].AnimationType
	})
	return out
}

func prepareMapRenderSkies(ctx context.Context, names []string, budgets ...*graphics.PreparationBudget) <-chan mapRenderPreparedSky {
	results := make(chan mapRenderPreparedSky, 1)
	type skyDecodeJob struct {
		name string
		path string
	}
	jobs := make([]skyDecodeJob, 0, len(names))
	for _, name := range names {
		path := resolveNamedPNG("assets/sprites/sky", name)
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		jobs = append(jobs, skyDecodeJob{name: name, path: path})
	}
	go func() {
		defer close(results)
		for _, job := range jobs {
			select {
			case <-ctx.Done():
				return
			default:
			}
			var budget *graphics.PreparationBudget
			if len(budgets) > 0 {
				budget = budgets[0]
			}
			lease, ok := graphics.ReservePNGPreparation(ctx, job.path, budget)
			if !ok {
				return
			}
			img, err := decodePNG(job.path)
			if err != nil {
				img = nil
			}
			var rgba *image.RGBA
			if img != nil {
				bounds := img.Bounds()
				rgba = image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
				draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
			}
			lease.ReleaseOnCancel(ctx)
			select {
			case results <- mapRenderPreparedSky{name: job.name, image: rgba, lease: lease}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return results
}

func (r *Renderer) startNextMapRenderPrewarm() {
	if r == nil || r.game == nil || r.game.sprites == nil || r.mapRenderResourcePrewarmActive != nil {
		return
	}
	for len(r.mapRenderResourcePrewarmMapKeys) > 0 {
		mapKey := r.mapRenderResourcePrewarmMapKeys[0]
		r.mapRenderResourcePrewarmMapKeys[0] = ""
		r.mapRenderResourcePrewarmMapKeys = r.mapRenderResourcePrewarmMapKeys[1:]
		if !r.prepareMapRenderResidency(mapKey) {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		task := &mapRenderPrewarmTask{mapKey: mapKey, ctx: ctx, cancel: cancel, generation: r.mapRenderGeneration, world: r.game.world}
		r.ensureLoadingGates()
		task.queueBudget = graphics.NewPreparationBudget(r.loadingPace(r.game.loadingStall()).queueBytes)
		task.cpuImages = make(map[*ebiten.Image]*image.RGBA)
		task.plan, task.priorities = r.collectMapRenderPrewarmPlanAndPriorities(r.mapRenderPrewarmScope(mapKey))
		task.pendingSourceNames = make(map[string]int)
		task.sourcesChanged = true
		task.prewarmer = newMapRenderPrewarmer(r, task)
		requests := orderedMapRenderSourceRequests(task.plan, task.priorities)
		missing := requests[:0]
		for _, request := range requests {
			if len(r.game.sprites.ResourceImages(request)) == 0 {
				missing = append(missing, request)
				task.pendingSourceNames[request.Name]++
				continue
			}
			// Pin reused sources before another residency update can evict
			// their previous region while this task still needs them.
			task.prewarmer.resources.sources[mapRenderSourceKey{
				name: request.Name, animationType: request.AnimationType,
			}] = struct{}{}
		}
		task.preparedSprites = r.game.sprites.PrepareResources(ctx, missing, task.queueBudget)
		var missingSkies []string
		for _, name := range skyTextureNamesForMap(mapKey) {
			if sky := r.game.skyPanoramaCache[name]; sky != nil {
				task.prewarmer.resources.skies[name] = struct{}{}
				task.prewarmer.addUpload(sky)
			} else {
				missingSkies = append(missingSkies, name)
			}
		}
		task.preparedSkies = prepareMapRenderSkies(ctx, missingSkies, task.queueBudget)
		task.preparedPropTrees = prepareMapRenderPropTrees(ctx, task.plan.propPoses, r.standeeGate)
		r.mapRenderResourcePrewarmActive = task
		break
	}
	r.mapRenderResourcePrewarmPending = r.mapRenderResourcePrewarmActive != nil || len(r.mapRenderResourcePrewarmMapKeys) > 0
}

func (r *Renderer) drainPreparedMapRenderResource(task *mapRenderPrewarmTask) bool {
	if !r.mapRenderTaskCurrent(task) {
		r.cancelMapRenderPrewarmTask(task)
		return false
	}
	if task.standeeCommit != nil {
		task.prewarmer.lastResource = "standee-write:" + task.standeeCommit.key.name
		sticker, core, done := task.standeeCommit.advance(r, mapRenderSpriteCommitChunkBytes)
		if done {
			task.prewarmer.addUpload(sticker)
			task.prewarmer.addUpload(core)
			task.prewarmer.recordStandeeUploads(task.standeeCommit.key)
			task.standeeCommit = nil
		}
		return true
	}
	if task.spriteCommit != nil {
		task.prewarmer.lastResource = "write:" + task.spriteCommitReq.Name
		if task.spriteCommitReq.AnimationType != "" {
			task.prewarmer.lastResource += ":" + task.spriteCommitReq.AnimationType
		}
		images, done := task.spriteCommit.Advance(mapRenderSpriteCommitChunkBytes)
		if done {
			for img, cpu := range images {
				task.cpuImages[img] = cpu
			}
			if task.spriteCommitFound {
				task.prewarmer.resources.sources[mapRenderSourceKey{
					name: task.spriteCommitReq.Name, animationType: task.spriteCommitReq.AnimationType,
				}] = struct{}{}
			}
			if task.pendingSourceNames[task.spriteCommitReq.Name] > 0 {
				task.pendingSourceNames[task.spriteCommitReq.Name]--
			}
			if _, requested := task.prewarmer.cpuRequested[task.spriteCommitReq]; requested {
				task.prewarmer.cpuRequested[task.spriteCommitReq] = true
			}
			task.sourcesChanged = true
			task.spriteCommit = nil
		}
		return true
	}
	if task.skyCommit != nil {
		task.prewarmer.lastResource = "sky:" + task.skyCommit.name
		if task.skyCommit.advance(mapRenderSpriteCommitChunkBytes) {
			commit := task.skyCommit
			if r.game.skyPanoramaCache == nil {
				r.game.skyPanoramaCache = make(map[string]*ebiten.Image)
			}
			if existing := r.game.skyPanoramaCache[commit.name]; existing != nil {
				commit.image.Deallocate()
				commit.image = existing
			} else {
				r.game.skyPanoramaCache[commit.name] = commit.image
			}
			task.prewarmer.resources.skies[commit.name] = struct{}{}
			task.prewarmer.addUpload(commit.image)
			task.skyCommit = nil
		}
		return true
	}
	if !task.spritesDone {
		select {
		case prepared, ok := <-task.preparedSprites:
			if r.acceptPreparedSprite(task, prepared, ok) {
				return true
			}
		default:
		}
	}
	if !task.skiesDone {
		select {
		case prepared, ok := <-task.preparedSkies:
			if r.acceptPreparedSky(task, prepared, ok) {
				return true
			}
		default:
		}
	}
	if task.preparedStandees != nil {
		select {
		case prepared, ok := <-task.preparedStandees:
			if r.acceptPreparedStandee(task, prepared, ok) {
				return true
			}
		default:
		}
	}
	if task.preparedPropTrees != nil {
		select {
		case _, ok := <-task.preparedPropTrees:
			if r.acceptPreparedPropTree(task, ok) {
				return true
			}
		default:
		}
	}
	return false
}

// The accept functions take one worker result off its queue: they start its
// commit and report true, or record that the queue has closed.
func (r *Renderer) acceptPreparedSprite(task *mapRenderPrewarmTask, prepared graphics.PreparedSpriteResource, ok bool) bool {
	if !ok {
		task.spritesDone = true
		task.sourcesChanged = true
		return false
	}
	task.prewarmer.lastResource = "begin:" + prepared.Request.Name
	if prepared.Request.AnimationType != "" {
		task.prewarmer.lastResource += ":" + prepared.Request.AnimationType
	}
	task.spriteCommit = r.game.sprites.BeginPreparedResourceCommit(prepared)
	task.spriteCommitReq = prepared.Request
	task.spriteCommitFound = prepared.Found
	return true
}

func (r *Renderer) acceptPreparedSky(task *mapRenderPrewarmTask, prepared mapRenderPreparedSky, ok bool) bool {
	prepared.lease.Release()
	if !ok {
		task.skiesDone = true
		return false
	}
	if prepared.image != nil {
		img := r.game.skyPanoramaCache[prepared.name]
		if img == nil {
			img = ebiten.NewImage(prepared.image.Bounds().Dx(), prepared.image.Bounds().Dy())
			task.skyCommit = &mapRenderSkyCommit{name: prepared.name, image: img, cpu: prepared.image}
			return true
		}
		task.prewarmer.resources.skies[prepared.name] = struct{}{}
		task.prewarmer.addUpload(img)
	}
	return true
}

func (r *Renderer) acceptPreparedPropTree(task *mapRenderPrewarmTask, ok bool) bool {
	if !ok {
		task.preparedPropTrees = nil
		return false
	}
	task.prewarmer.lastResource = "prop-tree"
	return true
}

func (r *Renderer) acceptPreparedStandee(task *mapRenderPrewarmTask, prepared mapRenderPreparedStandee, ok bool) bool {
	if !ok {
		task.preparedStandees = nil
		return false
	}
	task.prewarmer.lastResource = "standee:" + prepared.key.name
	task.standeeCommit = newMapRenderStandeeCommit(prepared)
	return true
}

// awaitMapRenderWorker blocks until a worker of the active region delivers or
// closes its queue, or the deadline passes, and reports whether the region can
// advance again. Only a held frame calls it: play never waits for a worker.
func (r *Renderer) awaitMapRenderWorker(deadline time.Time) bool {
	task := r.mapRenderResourcePrewarmActive
	if task == nil || r.floorPreparation != nil || !r.mapRenderTaskCurrent(task) {
		return false
	}
	if task.standeeCommit != nil || task.spriteCommit != nil || task.skyCommit != nil {
		return true
	}
	// A nil queue never delivers: only the live ones take part.
	var sprites <-chan graphics.PreparedSpriteResource
	var skies <-chan mapRenderPreparedSky
	if !task.spritesDone {
		sprites = task.preparedSprites
	}
	if !task.skiesDone {
		skies = task.preparedSkies
	}
	standees := task.preparedStandees
	trees := task.preparedPropTrees
	if sprites == nil && skies == nil && standees == nil && trees == nil {
		return false
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case prepared, ok := <-sprites:
		r.acceptPreparedSprite(task, prepared, ok)
	case prepared, ok := <-skies:
		r.acceptPreparedSky(task, prepared, ok)
	case prepared, ok := <-standees:
		r.acceptPreparedStandee(task, prepared, ok)
	case _, ok := <-trees:
		r.acceptPreparedPropTree(task, ok)
	case <-timer.C:
		return false
	}
	return true
}

func (p *mapRenderPrewarmer) monsterVisualFrames(resource mapMonsterPrewarmResource) []*ebiten.Image {
	if resource.spriteName == "" {
		return nil
	}
	var visualFrames []*ebiten.Image
	appendFrames := func(frames []*ebiten.Image) bool {
		if len(frames) == 0 {
			return false
		}
		visualFrames = append(visualFrames, frames...)
		return true
	}
	hasWalk := false
	if p.renderer.game.config.Graphics.Standee.Enabled {
		walk := p.animationFrames(resource.spriteName, "walking_r")
		if len(walk) == 0 {
			walk = p.animationFrames(resource.spriteName, "walking_l")
		}
		hasWalk = appendFrames(walk)
		attack := p.animationFrames(resource.spriteName, "attacking_r")
		if len(attack) == 0 {
			attack = p.animationFrames(resource.spriteName, "attacking_l")
		}
		appendFrames(attack)
		death := p.animationFrames(resource.spriteName, "dying_r")
		if len(death) == 0 {
			death = p.animationFrames(resource.spriteName, "dying_l")
		}
		appendFrames(death)
	} else {
		hasWalk = appendFrames(p.animationFrames(resource.spriteName, "walking_r"))
		hasWalk = appendFrames(p.animationFrames(resource.spriteName, "walking_l")) || hasWalk
		appendFrames(p.animationFrames(resource.spriteName, "attacking_r"))
		appendFrames(p.animationFrames(resource.spriteName, "attacking_l"))
		appendFrames(p.animationFrames(resource.spriteName, "dying_r"))
		appendFrames(p.animationFrames(resource.spriteName, "dying_l"))
	}
	for _, kind := range monsterSpecialAnimations(resource.key) {
		right := p.animationFrames(resource.spriteName, kind+"_r")
		appendFrames(right)
		if !p.renderer.game.config.Graphics.Standee.Enabled || len(right) == 0 {
			appendFrames(p.animationFrames(resource.spriteName, kind+"_l"))
		}
	}
	if !hasWalk {
		if base := p.sprite(resource.spriteName); base != nil {
			visualFrames = append(visualFrames, base)
		}
	}
	return visualFrames
}

// Take consumers only after all requested source variants for their name have
// been published. This prevents the synchronous getters used by derived work
// from decoding ahead of the worker or caching a temporary missing resource.
func takeReadyRenderConsumers[T any](remaining *[]T, pending map[string]int, name func(T) string) []T {
	var ready []T
	kept := (*remaining)[:0]
	for _, item := range *remaining {
		if pending[name(item)] == 0 {
			ready = append(ready, item)
		} else {
			kept = append(kept, item)
		}
	}
	clear((*remaining)[len(kept):])
	*remaining = kept
	return ready
}

func (task *mapRenderPrewarmTask) takeReadyPlan() mapRenderPrewarmPlan {
	remaining, pending := &task.plan, task.pendingSourceNames
	name := func(s string) string { return s }
	plan := mapRenderPrewarmPlan{
		tileSprites:        takeReadyRenderConsumers(&remaining.tileSprites, pending, name),
		wallSprites:        takeReadyRenderConsumers(&remaining.wallSprites, pending, name),
		treeSprites:        takeReadyRenderConsumers(&remaining.treeSprites, pending, name),
		crossedPropSprites: takeReadyRenderConsumers(&remaining.crossedPropSprites, pending, name),
		containerSprites:   takeReadyRenderConsumers(&remaining.containerSprites, pending, name),
		environmentSprites: takeReadyRenderConsumers(&remaining.environmentSprites, pending, func(s processedSpriteKey) string { return s.spriteName }),
		npcSprites:         takeReadyRenderConsumers(&remaining.npcSprites, pending, func(s mapNPCPrewarmResource) string { return s.name }),
		monsterSprites:     takeReadyRenderConsumers(&remaining.monsterSprites, pending, func(s mapMonsterPrewarmResource) string { return s.spriteName }),
	}
	// Aura color sampling can depend on several variants of a tile's sprite.
	// Keep that small shared tail behind the complete source inventory.
	if task.spritesDone {
		plan.tileTypes, remaining.tileTypes = remaining.tileTypes, nil
	}
	return plan
}

func (r *Renderer) buildMapRenderPrewarmSteps(task *mapRenderPrewarmTask, plan mapRenderPrewarmPlan) []mapRenderPrewarmStep {
	p := task.prewarmer
	steps := make([]mapRenderPrewarmStep, 0, len(mapRenderSourceRequests(plan))+len(plan.monsterSprites)*4)
	appendStep := func(step func()) {
		steps = append(steps, func(time.Time) bool {
			step()
			return true
		})
	}
	appendTimedStep := func(step mapRenderPrewarmStep) { steps = append(steps, step) }
	warmVisibleBounds := func(name string) {
		names := r.game.sprites.GetSpriteVariants(name)
		if len(names) == 0 {
			names = []string{name}
		}
		for _, candidate := range names {
			r.game.sprites.SpriteVisibleFrameBounds(candidate)
		}
	}

	// Every slice below iterates in stream-priority order: the camera's nearest
	// visible use sites build their derived resources first, so the lazy Draw
	// fallback has the least chance to fire during the vulnerable cold window.
	for _, name := range orderedNamesByStreamPriority(plan.tileSprites, task.priorities) {
		name := name
		appendStep(func() { p.sprite(name) })
	}
	for _, name := range orderedNamesByStreamPriority(plan.wallSprites, task.priorities) {
		name := name
		var sprite *ebiten.Image
		var builder *mapRenderWallRipmapBuilder
		nextColumn := 0
		appendTimedStep(func(deadline time.Time) bool {
			if sprite == nil {
				sprite = p.sprite(name)
				if sprite == nil {
					return true
				}
				p.resources.walls[sprite] = struct{}{}
			}
			if builder == nil {
				if r.wallRipmapNeedsPixels(sprite) && !p.ensureCPUImage(sprite) {
					return false
				}
				builder = newMapRenderWallRipmapBuilder(r, sprite, p.cpuImage(sprite))
				task.wallRipmapBuilders = append(task.wallRipmapBuilders, builder)
			}
			if builder != nil && !builder.done {
				if _, done := builder.advance(mapRenderSpriteCommitChunkBytes); !done {
					return false
				}
			}
			if builder != nil && builder.ripmap != nil {
				for _, level := range builder.ripmap.owned {
					p.addUpload(level)
				}
			}
			bounds := sprite.Bounds()
			for nextColumn < bounds.Dx() {
				r.spriteColumn(sprite, nextColumn, bounds.Dx(), bounds.Dy())
				nextColumn++
				if time.Now().After(deadline) {
					return false
				}
			}
			p.stats.wallTextures++
			return true
		})
	}
	if r.game.config.Graphics.TreesAsBillboards {
		for _, name := range orderedNamesByStreamPriority(plan.treeSprites, task.priorities) {
			name := name
			appendTimedStep(func(time.Time) bool { return p.standee("tree", name, p.sprite(name), true) })
		}
	}
	for _, name := range orderedNamesByStreamPriority(plan.crossedPropSprites, task.priorities) {
		name := name
		appendTimedStep(func(time.Time) bool {
			warmVisibleBounds(name)
			return p.standee("tree", name, p.sprite(name), true)
		})
	}
	for _, resource := range orderedByStreamPriority(plan.environmentSprites, task.priorities,
		func(resource processedSpriteKey) string { return resource.spriteName }) {
		resource := resource
		appendTimedStep(func(time.Time) bool {
			warmVisibleBounds(resource.spriteName)
			tm := world.GlobalTileManager
			if tm != nil {
				_, processed := r.processedSpriteCache[resource]
				if data := tm.GetTileData(resource.tileType); data != nil &&
					data.AlphaFromBrightness > 0 && !processed &&
					!p.ensureCPUImage(p.sprite(resource.spriteName)) {
					return false
				}
			}
			sprite := p.processedSprite(resource)
			if _, ok := r.processedSpriteCache[resource]; ok {
				p.resources.processed[resource] = struct{}{}
			}
			p.addUpload(sprite)
			if sprite == nil || tm == nil || !r.game.config.Graphics.Standee.Enabled {
				return true
			}
			renderType := world.GlobalTileManager.GetRenderType(resource.tileType)
			frames := r.animationFrames(sprite)
			p.rememberCPUFrames(sprite, frames)
			for _, frame := range frames {
				switch {
				case renderType == config.TileRenderLandmarkStandee:
					if !p.standee("landmark", resource.spriteName, frame, true) {
						return false
					}
				case world.GlobalTileManager.IsWallMounted(resource.tileType):
					if !p.standee("wallprop", resource.spriteName, frame, false) || !p.standee("tile", resource.spriteName, frame, false) {
						return false
					}
				default:
					if !p.standee("tile", resource.spriteName, frame, false) {
						return false
					}
				}
			}
			return true
		})
	}
	if tm := world.GlobalTileManager; tm != nil {
		for _, tileType := range plan.tileTypes {
			tileType := tileType
			if tileShowsImpassableAura(tm.GetTileData(tileType)) {
				appendTimedStep(func(time.Time) bool { return p.auraTileColor(tileType) })
			}
		}
	}
	for _, resource := range orderedByStreamPriority(plan.npcSprites, task.priorities,
		func(resource mapNPCPrewarmResource) string { return resource.name }) {
		resource := resource
		sprite := p.sprite(resource.name)
		if resource.warmVisibleBounds {
			appendStep(func() { warmVisibleBounds(resource.name) })
		}
		if sprite == nil || !r.game.config.Graphics.Standee.Enabled {
			continue
		}
		frames := r.animationFrames(sprite)
		p.rememberCPUFrames(sprite, frames)
		for _, frame := range frames {
			frame := frame
			appendTimedStep(func(time.Time) bool { return p.standee(resource.prefix, resource.name, frame, resource.stableImage) })
		}
	}
	for _, resource := range orderedByStreamPriority(plan.monsterSprites, task.priorities,
		func(resource mapMonsterPrewarmResource) string { return resource.spriteName }) {
		resource := resource
		// Shots and hit bursts aim at the measured body, not the frame centre.
		appendStep(func() { warmVisibleBounds(resource.spriteName) })
		seen := make(map[*ebiten.Image]struct{})
		for _, frame := range p.monsterVisualFrames(resource) {
			if frame == nil {
				continue
			}
			if _, duplicate := seen[frame]; duplicate {
				continue
			}
			seen[frame] = struct{}{}
			frame := frame
			appendTimedStep(func(time.Time) bool {
				if r.game.config.Graphics.Standee.Enabled {
					return p.standee("mob", resource.key, frame, true)
				}
				return true
			})
		}
	}
	for _, name := range orderedNamesByStreamPriority(plan.containerSprites, task.priorities) {
		name := name
		appendTimedStep(func(time.Time) bool {
			sprite := p.sprite(name)
			if r.game.config.Graphics.Standee.Enabled {
				return p.standee("container", name, sprite, false)
			}
			return true
		})
	}
	return steps
}

func (r *Renderer) finalizeMapRenderPrewarm(task *mapRenderPrewarmTask) {
	p := task.prewarmer
	p.addUpload(r.whiteImg)
	p.addUpload(r.floorColorMap)
	p.addUpload(r.floorTextureIndexMap)
	p.addUpload(r.floorShoreMap)
	p.addUpload(r.floorTexAtlas)
	if len(r.tileLightCache) > 0 {
		p.addUpload(r.ensureSoftGlow())
	}
	if p.stats.standeeFrames > 0 {
		_, _ = r.ensureStandeeTrilinearShader()
		_, _ = r.ensureStandeeVolumeShader()
		_, _ = r.ensureStandeeSheetShader()
		_, _ = r.ensureStandeeFlipBlendShader()
		r.reserveStandeeBuffers()
	}
	_, _ = r.ensureFloorShader()
	_ = compileShader(&r.hoverHalo.shader, "hover_halo.kage")
	_ = compileShader(&r.goldSpriteShader, "gold_sprite.kage")
	_, _ = r.ensureAuraCurtainShader()
	_ = r.ensureWeaponMaterialShaders()
	_, _ = statusGlyphProgram()
	_ = r.ensureWorldMaterial()
	_ = compileShader(&r.actorSpell.shader, "actor_spell.kage")
	_, _ = r.game.ensureSkyShader()
	p.stats.uploadImages = len(p.uploads)
	if !r.auraCurtainWarmed || !r.weaponMaterialWarmed || !r.statusGlyphsWarmed || !r.worldMesh.warmed || p.shaderStickerMips != nil && p.shaderCoreMips != nil {
		r.mapRenderShaderWarmTasks = append(r.mapRenderShaderWarmTasks, task)
	}
}

// prewarmPendingMapRenderResources advances at most one CPU commit or one
// derived-resource step for callers outside the gameplay scheduler.
func (r *Renderer) prewarmPendingMapRenderResources() bool {
	return r.advanceMapRenderPrewarm(time.Now().Add(mapRenderDerivedFrameBudget))
}

// advanceMapRenderPrewarm shares the scheduler deadline and reports whether
// another immediate step could be useful. It never waits for a CPU worker;
// a held frame does that between steps, in awaitMapRenderWorker.
func (r *Renderer) advanceMapRenderPrewarm(deadline time.Time) bool {
	if r == nil || r.game == nil {
		return false
	}
	if r.game.appScreen != AppScreenInGame {
		return false
	}
	r.startNextMapRenderPrewarm()
	task := r.mapRenderResourcePrewarmActive
	if task == nil {
		return false
	}
	defer r.recordRenderLoadStep(time.Now(), task)
	if !r.mapRenderTaskCurrent(task) {
		r.cancelMapRenderPrewarmTask(task)
		r.mapRenderResourcePrewarmActive = nil
		if task.prewarmer != nil {
			r.deallocateMapRenderRegion(task.prewarmer.resources, r.retainedMapRenderResources())
		}
		return false
	}
	if r.drainPreparedMapRenderResource(task) {
		return true
	}
	if task.sourcesChanged || task.steps == nil && task.spritesDone {
		task.sourcesChanged = false
		task.state = mapRenderTaskDerived
		plan := task.takeReadyPlan()
		steps := r.buildMapRenderPrewarmSteps(task, plan)
		if task.steps == nil {
			task.steps = steps
		} else {
			task.steps = append(task.steps, steps...)
		}
		if len(steps) > 0 {
			return true
		}
	}
	// Start ready standees before the rest of the region is decoded or derived.
	// Their workers share the source queue's budget and drain one batch at a
	// time; decoded pixels stay owned by this task until final publication.
	if len(task.standeeJobs) > 0 && task.preparedStandees == nil && task.standeeCommit == nil {
		jobs := task.standeeJobs
		task.standeeJobs = nil
		task.preparedStandees = prepareMapRenderStandees(task.ctx, jobs, r.game.config.Graphics.Standee.CoreTint, r.standeeGate, task.queueBudget)
		return true
	}
	if task.nextStep < len(task.steps) {
		task.prewarmer.waitingForCPU = false
		if task.steps[task.nextStep](deadline) {
			task.nextStep++
		} else if task.prewarmer.waitingForCPU {
			// Batch shared-source CPU re-decodes after the initial source stream
			// completes. Other ready consumers continue in the meantime.
			task.waitingSteps = append(task.waitingSteps, task.steps[task.nextStep])
			task.nextStep++
		}
		if task.nextStep < len(task.steps) || len(task.standeeJobs) > 0 {
			return true
		}
	}
	if !task.spritesDone || !task.skiesDone {
		return false
	}
	if len(task.waitingSteps) > 0 {
		p := task.prewarmer
		task.steps, task.waitingSteps = task.waitingSteps, nil
		task.nextStep = 0
		task.spritesDone = false
		task.preparedSprites = r.game.sprites.PrepareResources(task.ctx, p.cpuRequests, task.queueBudget)
		p.cpuRequests = nil
		return true
	}
	if task.standeeCommit != nil || task.preparedStandees != nil || task.preparedPropTrees != nil {
		return false
	}
	task.cpuImages = nil
	r.finalizeMapRenderPrewarm(task)
	task.state = mapRenderTaskPublished
	if task.cancel != nil {
		task.cancel()
	}
	r.commitMapRenderResidency(task.mapKey, task.prewarmer.resources)
	r.mapRenderResourcePrewarmActive = nil
	r.mapRenderResourcePrewarmPending = len(r.mapRenderResourcePrewarmMapKeys) > 0
	return true
}

func (r *Renderer) queueMapRenderUpload(img *ebiten.Image, task *mapRenderPrewarmTask) {
	if r == nil || img == nil || !r.mapRenderTaskCurrent(task) {
		return
	}
	if r.mapRenderUploadQueued == nil {
		r.mapRenderUploadQueued = make(map[*ebiten.Image]struct{})
	}
	if _, queued := r.mapRenderUploadQueued[img]; queued {
		return
	}
	r.mapRenderUploadQueued[img] = struct{}{}
	r.mapRenderUploadQueue = append(r.mapRenderUploadQueue, mapRenderUpload{image: img, task: task})
}

func (r *Renderer) dropMapRenderUploads(mapKey string) {
	if r == nil {
		return
	}
	uploads := r.mapRenderUploadQueue
	kept := uploads[:0]
	for _, upload := range uploads {
		if upload.task != nil && upload.task.mapKey == mapKey {
			delete(r.mapRenderUploadQueued, upload.image)
			continue
		}
		kept = append(kept, upload)
	}
	clear(uploads[len(kept):])
	r.mapRenderUploadQueue = kept
	shaderTasks := r.mapRenderShaderWarmTasks
	warmTasks := shaderTasks[:0]
	for _, task := range shaderTasks {
		if task == nil || task.mapKey == mapKey {
			continue
		}
		warmTasks = append(warmTasks, task)
	}
	clear(shaderTasks[len(warmTasks):])
	r.mapRenderShaderWarmTasks = warmTasks
}

type mapRenderUploadDestination interface {
	DrawImage(*ebiten.Image, *ebiten.DrawImageOptions)
}

// drawMapRenderPrewarmUploads submits a bounded amount of GPU work directly to
// the current screen. The transparent draws keep the screen unchanged and use
// it only as a destination, so no mutable offscreen becomes a render source.
// There is deliberately no ReadPixels fence: Ebitengine may batch and upload
// normally without a forced GPU-to-CPU round trip.
func (r *Renderer) drawMapRenderPrewarmUploads(screen *ebiten.Image) {
	if screen == nil {
		return
	}
	r.submitMapRenderPrewarmUploads(screen)
}

func (r *Renderer) submitMapRenderPrewarmUploads(dst mapRenderUploadDestination) {
	if r == nil || dst == nil || len(r.mapRenderUploadQueue) == 0 {
		return
	}
	consumed := 0
	var consumedBytes int64
	limit := r.uploadLimit()
	for consumed < len(r.mapRenderUploadQueue) && consumed < limit.images {
		upload := r.mapRenderUploadQueue[consumed]
		if upload.image == nil || !r.mapRenderTaskCurrent(upload.task) {
			delete(r.mapRenderUploadQueued, upload.image)
			consumed++
			continue
		}
		bounds := upload.image.Bounds()
		imageBytes := int64(bounds.Dx()) * int64(bounds.Dy()) * 4
		if limit.full(consumed, consumedBytes, imageBytes) {
			break
		}
		submitRenderUpload(dst, upload.image, consumed)
		delete(r.mapRenderUploadQueued, upload.image)
		consumedBytes += imageBytes
		consumed++
	}
	if consumed > 0 {
		queue := r.mapRenderUploadQueue
		remaining := copy(queue, queue[consumed:])
		clear(queue[remaining:])
		r.mapRenderUploadQueue = queue[:remaining]
	}
}

func (r *Renderer) drawMapRenderShaderWarm(screen *ebiten.Image) {
	if r == nil || screen == nil {
		return
	}
	for len(r.mapRenderShaderWarmTasks) > 0 {
		task := r.mapRenderShaderWarmTasks[0]
		r.mapRenderShaderWarmTasks[0] = nil
		r.mapRenderShaderWarmTasks = r.mapRenderShaderWarmTasks[1:]
		if !r.mapRenderTaskCurrent(task) {
			continue
		}
		r.drawAuraCurtainShaderWarm(screen)
		r.drawWeaponMaterialWarm(screen)
		r.drawStatusGlyphWarm(screen)
		r.game.warmPartyWeaponModels()
		r.drawWorldMaterialWarm(screen)
		r.drawMapRenderStandeeShaderWarm(screen, task)
		return
	}
}

// warmPartyWeaponModels compiles every weapon body the active party holds or
// has quick-slotted, so its first attack builds no geometry. It runs when a
// party is installed (a load or a new game) and at map prewarm.
func (g *MMGame) warmPartyWeaponModels() {
	if g == nil || g.party == nil {
		return
	}
	for _, hero := range g.party.Members {
		g.warmHeroWeaponModels(hero)
	}
}

// warmHeroWeaponModels compiles the melee body and held ranged model of every
// weapon in a hero's hands or quick slots. It runs with the party prewarm,
// after an equipment change and when a quick slot is filled; a run without a
// renderer skips it.
func (g *MMGame) warmHeroWeaponModels(hero *character.MMCharacter) {
	if hero == nil || g.gameLoop == nil || g.gameLoop.renderer == nil {
		return
	}
	warm := func(weapon items.Item) {
		def, key, found := config.WeaponDefOf(weapon) // a shield is no weapon
		if !found {
			return
		}
		if body, ok := weaponBodyModels[key]; ok {
			meleeWeaponMeshes.get(body, buildMeleeWeaponMesh)
		}
		if def.Graphics != nil {
			if a, ok := rangedHeldAssets[def.Graphics.HeldModel]; ok {
				rangedHeldRest(def.Graphics.HeldModel, a)
			}
		}
	}
	for _, slot := range []items.EquipSlot{items.SlotMainHand, items.SlotOffHand} {
		if weapon, ok := hero.Equipment[slot]; ok {
			warm(weapon)
		}
	}
	for _, it := range hero.QuickSlots {
		if it != nil && it.Type == items.ItemWeapon {
			warm(*it)
		}
	}
}

func (r *Renderer) drawMapRenderStandeeShaderWarm(target *ebiten.Image, task *mapRenderPrewarmTask) {
	if r == nil || target == nil || task == nil || task.prewarmer == nil {
		return
	}
	stickerMips := task.prewarmer.shaderStickerMips
	coreMips := task.prewarmer.shaderCoreMips
	if stickerMips == nil || coreMips == nil || len(stickerMips.levels) == 0 || len(coreMips.levels) == 0 {
		return
	}
	stickerLevel1 := min(1, len(stickerMips.levels)-1)
	stickerLevel2 := min(2, len(stickerMips.levels)-1)
	coreLevel := min(1, len(coreMips.levels)-1)
	origin := stickerMips.levels[0].Bounds().Min
	srcX, srcY := float32(origin.X)+0.5, float32(origin.Y)+0.5
	indices := []uint32{0, 1, 2, 1, 3, 2}
	shaderOpts := func() *ebiten.DrawTrianglesShaderOptions {
		opts := &ebiten.DrawTrianglesShaderOptions{}
		opts.Images[0] = stickerMips.levels[0]
		opts.Images[1] = stickerMips.levels[stickerLevel1]
		opts.Images[2] = stickerMips.levels[stickerLevel2]
		opts.Images[3] = coreMips.levels[coreLevel]
		return opts
	}
	vertices := []ebiten.Vertex{
		{DstX: 0, DstY: 0, SrcX: srcX, SrcY: srcY, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom2: 1},
		{DstX: 1, DstY: 0, SrcX: srcX, SrcY: srcY, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom2: 1},
		{DstX: 0, DstY: 1, SrcX: srcX, SrcY: srcY, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom2: 1},
		{DstX: 1, DstY: 1, SrcX: srcX, SrcY: srcY, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom2: 1},
	}
	if r.standeeTrilinearShader != nil {
		target.DrawTrianglesShader32(vertices, indices, r.standeeTrilinearShader, shaderOpts())
	}
	if r.standeeVolumeShader != nil {
		for i := range vertices {
			vertices[i].SrcX = srcX + 1
			vertices[i].ColorG = 1.0 / 100
			vertices[i].ColorA = standeeVolumeMinShells + 0.0625
			vertices[i].Custom0 = 0.5
			vertices[i].Custom1 = 1
			vertices[i].Custom2 = 0.25
			vertices[i].Custom3 = 0.5
		}
		opts := shaderOpts()
		opts.Uniforms = map[string]any{"Horizon": float32(target.Bounds().Dy()) / 2}
		target.DrawTrianglesShader32(vertices, indices, r.standeeVolumeShader, opts)
	}
	if r.standeeSheetShader != nil {
		// The pipeline is what warms; any source stands in for a sheet.
		opts := &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{"Horizon": float32(target.Bounds().Dy()) / 2}}
		opts.Images[0] = stickerMips.levels[0]
		target.DrawTrianglesShader32(vertices, indices, r.standeeSheetShader, opts)
	}
}

// Submit without readback fences. A transparent draw makes the image available
// to the graphics backend without changing the displayed loading frame.
func submitRenderUpload(dst mapRenderUploadDestination, img *ebiten.Image, index int) {
	b := img.Bounds()
	opts := &ebiten.DrawImageOptions{}
	opts.GeoM.Translate(float64(-b.Min.X), float64(-b.Min.Y))
	opts.GeoM.Scale(1/float64(b.Dx()), 1/float64(b.Dy()))
	opts.GeoM.Translate(float64(index), 0)
	opts.ColorScale.ScaleAlpha(0)
	dst.DrawImage(img, opts)
}
