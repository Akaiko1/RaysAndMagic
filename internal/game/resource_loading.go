package game

import (
	"image/color"
	"math"
	"slices"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

const loadingBannerDelay = 200 * time.Millisecond

// Keep the completed banner steady briefly so adjacent demand batches do not
// make it leave and re-enter. This is presentation only; gameplay resumes as
// soon as its resources and a complete frame are ready.
const loadingBannerSettle = 300 * time.Millisecond
const loadingBannerFade = 120 * time.Millisecond

// Icons and small portraits should not turn a shop page into a loading screen.
// Cap both each source and the full Draw; panels and world assets still stream.
const smallUIResourceBytes = 256 << 10
const smallUIFrameBytes = 2 << 20

// A render miss unwinds only a speculative Draw. It must never interrupt an
// Update transaction: update lookups return unavailable and queue the source.
type loadingRenderMiss struct{}

type gameLoadingState struct {
	worldPass     bool
	worldRequests map[graphics.SpriteResourceRequest]bool
	cpuRequests   map[graphics.SpriteResourceRequest]bool

	stream        *graphics.ResourceStream
	generation    uint64
	started       time.Time
	finished      time.Time
	awaitingFrame bool
	area          bool
	rendering     bool
	front, back   *ebiten.Image
	uploads       []*ebiten.Image
	pattern       <-chan struct{}
	inlineUIBytes int
	// uiPass marks Update-time requests for interface art (asUIResources).
	uiPass bool
}

// asUIResources runs fn with the cold sources it asks for requested as
// interface art: streamed behind the barrier like any Update-time request,
// but held by no region, as panels and icons are, so leaving a region never
// drops them.
func (gl *GameLoop) asUIResources(fn func()) {
	l := gl.loading
	l.uiPass = true
	defer func() { l.uiPass = false }()
	fn()
}

func (gl *GameLoop) ensureResourceLoading() bool {
	if gl == nil || gl.renderer == nil || gl.game.sprites == nil || gl.game.appScreen != AppScreenInGame {
		return false
	}
	if gl.loading == nil {
		gl.loading = &gameLoadingState{}
		gl.renderer.loadCurrentMapFloorTextures()
	}
	l := gl.loading
	if l.stream == nil || l.generation != gl.renderer.mapRenderGeneration {
		l.stream.Close()
		l.stream = graphics.NewResourceStream(gl.game.sprites)
		l.worldRequests = make(map[graphics.SpriteResourceRequest]bool)
		l.cpuRequests = make(map[graphics.SpriteResourceRequest]bool)
		l.generation = gl.renderer.mapRenderGeneration
		l.uploads = nil
	}
	return true
}

// cancelBackgroundPreparation stops the floor and region work that is still
// running for this renderer.
func (r *Renderer) cancelBackgroundPreparation() {
	if r == nil {
		return
	}
	r.cancelFloorPreparation()
	r.cancelMapRenderPrewarmOutside(nil)
}

func (gl *GameLoop) closeResourceLoading() {
	if gl == nil || gl.loading == nil {
		return
	}
	l := gl.loading
	l.stream.Close()
	if gl.renderer != nil {
		gl.renderer.applyLoadingPace(false)
		gl.renderer.cancelBackgroundPreparation()
		clear(gl.renderer.lazySpriteCPUPixels)
	}
	uiReleaseLayer(l.front)
	uiReleaseLayer(l.back)
	gl.loading = nil
}

func (gl *GameLoop) deferGameplayResource(request graphics.SpriteResourceRequest) bool {
	l := gl.loading
	if l.rendering && !l.worldPass {
		limit := min(smallUIResourceBytes, smallUIFrameBytes-l.inlineUIBytes)
		if bytes := gl.game.sprites.ResourcePixelBytesWithin(request, limit); bytes > 0 {
			l.inlineUIBytes += bytes
			return false
		}
	}
	l.stream.Request(request)
	if l.worldPass || !l.rendering && !l.uiPass {
		l.worldRequests[request] = true
		l.beginArea(time.Now())
	} else {
		l.begin(time.Now())
	}
	if l.rendering {
		panic(loadingRenderMiss{})
	}
	return true
}

// A resident source can acquire a new derived consumer during speculative
// Draw. Request its CPU pixels through the same worker before falling back to
// a GPU readback. A failed re-decode gets one attempt per presented frame.
func (r *Renderer) deferRenderReadback(src *ebiten.Image) {
	if r.game == nil || r.game.gameLoop == nil {
		return
	}
	gl := r.game.gameLoop
	l := gl.loading
	if l == nil || !l.rendering || !l.worldPass {
		return
	}
	origin, ok := r.resourceOrigin(src)
	if !ok || origin.kind != renderResourceSource {
		return
	}
	request := graphics.SpriteResourceRequest{Name: origin.source.name, AnimationType: origin.source.animationType}
	if l.cpuRequests[request] {
		return
	}
	l.cpuRequests[request] = true
	gl.deferGameplayResource(request)
}

func (l *gameLoadingState) begin(now time.Time) {
	if !l.finished.IsZero() && now.Sub(l.finished) >= loadingBannerSettle+loadingBannerFade {
		l.started = time.Time{}
	}
	if l.started.IsZero() {
		l.started = now
		l.area = false
	}
	l.finished = time.Time{}
	l.awaitingFrame = true
}

func (l *gameLoadingState) beginArea(now time.Time) {
	l.begin(now)
	l.area = true
}

func (r *Renderer) requiredLoadingRegions() []string {
	keys := []string{currentMapKey()}
	if r.game.openWorldActive() {
		tileSize := float64(r.game.config.GetTileSize())
		gl := r.game.gameLoop
		// The view polygon circumscribes its arc, so it reaches a little past
		// the nearby radius: a paused frame still needs every visible region,
		// or the pause would lift and return on each tick at that distance.
		keys = append(keys, visibleOpenWorldMapKeys(world.GlobalWorldManager, r.game.camera,
			tileSize, mapRenderLoadFOVMargin, mapRenderLoadMarginInTiles*tileSize, r.game.viewFOV())...)
		if gl != nil && gl.loading != nil && gl.loading.awaitingFrame {
			// Once paused, finish the whole surrounding batch as well.
			// Releasing on the current frustum alone lets small party steps
			// expose each unfinished neighbour in turn.
			for _, key := range nearbyOpenWorldMapKeys(world.GlobalWorldManager, r.game.camera,
				tileSize, mapRenderLoadMarginInTiles*tileSize) {
				if !slices.Contains(keys, key) {
					keys = append(keys, key)
				}
			}
		}
	}
	return keys
}

func (r *Renderer) loadingRegionsReady() bool {
	if r.game.openWorldActive() {
		r.syncVisibleMapRenderResidency()
	}
	required := r.requiredLoadingRegions()
	r.prioritizeLoadingRegions(required)
	ready := true
	for _, key := range required {
		if _, resident := r.mapRenderResourcesByMap[key]; !resident {
			// A renderer without an authored tile manager has no region work.
			if world.GlobalTileManager == nil && !r.mapRenderResourcePrewarmPending {
				continue
			}
			r.scheduleMapRenderResourcePrewarm(key)
			ready = false
		}
		for _, upload := range r.mapRenderUploadQueue {
			if upload.task != nil && upload.task.mapKey == key {
				ready = false
			}
		}
		for _, task := range r.mapRenderShaderWarmTasks {
			if task != nil && task.mapKey == key {
				ready = false
			}
		}
	}
	return ready
}

func (gl *GameLoop) loadingWorkReady() bool {
	l := gl.loading
	if l == nil {
		return true
	}
	// Queue known combat dependencies on both Update and Draw, even while
	// another worker is busy. A renderable idle pose alone is not readiness.
	gl.prepareLiveCombatResources()
	regionsReady := gl.renderer.loadingRegionsReady()
	if !regionsReady || gl.renderer.floorPreparation != nil {
		l.beginArea(time.Now())
	}
	if l.pattern != nil {
		select {
		case <-l.pattern:
			l.pattern = nil
		default:
			return false
		}
	}
	return !l.stream.Pending() && len(l.uploads) == 0 && gl.renderer.floorPreparation == nil && regionsReady
}

func (gl *GameLoop) loadingBarrier() bool {
	if gl.loading == nil || gl.game.appScreen != AppScreenInGame {
		return false
	}
	gl.ensureResourceLoading()
	if !gl.loadingWorkReady() {
		gl.loading.begin(time.Now())
	}
	return gl.loading.awaitingFrame
}

func (gl *GameLoop) discardLoadingInput() {
	if gl.ui != nil {
		gl.ui.dropQueuedClicks()
		// Captured item/spell drags and held attacks pause on their owners.
		// Loading invalidates commands, but is not itself a scene change.
		gl.ui.cancelWidgetPointerGestures()
		gl.ui.suspendDisplayedDrags()
		gl.ui.displayedInput.ready = false
	}
	if gl.inputHandler != nil {
		gl.inputHandler.keys.BeginFrame()
	}
}

// skipInput stands in for HandleInput on an Update that takes no input.
func (gl *GameLoop) skipInput() {
	gl.endMouseGestureOnSkippedInput()
	gl.discardLoadingInput()
}

// tickLoadingPause is every Update that loading stops before HandleInput.
func (gl *GameLoop) tickLoadingPause() {
	gl.skipInput()
	gl.game.updateInterfacePresentation()
}

// Without HandleInput the pointer edges it would read are read here. A release
// or a fresh press ends held attacks and ordinary drags; an unchanged held
// button only pauses them. A fresh press also lifts the attack block, unless it
// acted on a layer not redrawn yet: the click that closed a menu stays claimed
// until release.
func (gl *GameLoop) endMouseGestureOnSkippedInput() {
	if pointerLeftPressed() && !pointerLeftJustPressed() {
		return
	}
	// A release while commands are unavailable cancels, never defers a drop.
	// Split fragments were explicitly picked up and do not depend on a hold.
	if !gl.game.dragPickedUp {
		gl.game.clearDrag()
	}
	if !gl.game.stashDragPickedUp {
		gl.game.clearStashDrag()
	}
	ih := gl.inputHandler
	if ih == nil {
		return
	}
	ih.cancelMouseAttack()
	if !pointerLeftPressed() || !gl.ui.modalRedrawBarrierActive() {
		ih.mouseAttackBlocked = false
	}
}

func (gl *GameLoop) advanceResourceLoading() {
	if gl.renderer == nil {
		return
	}
	gl.renderer.drainRenderReleases(gl.renderer.releasesPerUpdate())
	if gl.loading == nil {
		gl.renderer.prewarmPendingMapRenderResources()
		return
	}
	gl.ensureResourceLoading()
	l := gl.loading
	// Play gets a few bounded passes: WritePixels may defer its GPU cost until
	// Draw, so cheap CPU calls must not buy unlimited upload chunks. A held
	// frame works to its deadline and waits there for its workers.
	pace := gl.renderer.applyLoadingPace(l.awaitingFrame)
	deadline := time.Now().Add(pace.duration)
	regionDone := false
	for step := 0; pace.steps == 0 || step < pace.steps; step++ {
		progress := gl.renderer.advanceFloorPreparation(mapRenderSpriteCommitChunkBytes)
		request, images, advanced := l.stream.Advance(mapRenderSpriteCommitChunkBytes)
		progress = progress || advanced
		if len(images) != 0 {
			if l.worldRequests[request] {
				gl.renderer.observeLazySpriteLoad(request, images)
			}
			for img := range images {
				l.uploads = append(l.uploads, img)
			}
		}
		delete(l.worldRequests, request)
		if !regionDone && gl.renderer.floorPreparation == nil && time.Now().Before(deadline) {
			progress = gl.renderer.advanceMapRenderPrewarm(deadline) || progress
			// Publishing one region must not start planning its successor in
			// this Update. Floor and demand queues can still finish their work.
			regionDone = gl.renderer.mapRenderResourcePrewarmActive == nil
		}
		if time.Now().After(deadline) {
			break
		}
		if !progress && !(pace.waitForWorkers && gl.renderer.awaitMapRenderWorker(deadline)) {
			break
		}
	}
	if panorama, exists := gl.game.skyPanoramaCache[gl.game.currentSkyTexture]; exists {
		gl.game.skyPanorama = panorama
	}
}

func (gl *GameLoop) tryLoadingFrame(dst *ebiten.Image) (complete bool) {
	l := gl.loading
	l.inlineUIBytes = 0
	l.rendering = true
	gl.game.sprites.SetDeferredResourceHandler(gl.deferGameplayResource)
	defer func() {
		l.rendering = false
		gl.game.sprites.SetDeferredResourceHandler(nil)
		if caught := recover(); caught != nil {
			if _, missing := caught.(loadingRenderMiss); !missing {
				panic(caught)
			}
			gl.ui.displayedInput.building = false
			gl.discardLoadingInput()
		}
	}()
	dst.Clear()
	gl.drawExplorationFrame(dst)
	clear(l.cpuRequests)
	return true
}

func (gl *GameLoop) drawResourceLoadingFrame(screen *ebiten.Image) {
	l := gl.loading
	frame := uiBounds(screen)
	l.back = uiLayer(l.back, frame.Dx(), frame.Dy())
	if gl.loadingWorkReady() {
		if gl.tryLoadingFrame(l.back) {
			l.front, l.back = l.back, l.front
			if l.awaitingFrame {
				l.finished = time.Now()
			}
			l.awaitingFrame = false
		}
	} else {
		l.begin(time.Now())
	}
	screen.Fill(color.RGBA{12, 15, 18, 255})
	if l.front != nil {
		drawImageScaled(screen, l.front, 0, 0, frame.Dx(), frame.Dy())
	} else if images := gl.game.sprites.ResourceImages(graphics.SpriteResourceRequest{Name: entryWorldBackdrop}); len(images) > 0 {
		// Before the first world frame, reuse the menu art without starting a load.
		drawBackdropImage(screen, images[0], frame.Dx(), frame.Dy())
	}
	// Small demand images share the prewarmer's byte/count policy instead
	// of making every icon wait for its own presentation frame.
	l.submitDemandUploads(screen, gl.renderer.uploadLimit())

	now := time.Now()
	alpha := l.bannerAlpha(now)
	if alpha > 0 {
		gl.ui.drawLoadingBanner(screen, now.Sub(l.started), alpha)
	} else {
		gl.ui.drawScreenBanner(screen)
	}
}

func (ui *UISystem) loadingBannerLabel() string {
	if gl := ui.game.gameLoop; gl != nil && gl.loading != nil && gl.loading.area {
		return "Loading area..."
	}
	// Use the same layer priority as input so a hidden hub tab cannot name a
	// loading message for a dialog or another overlay above it.
	if ui.topModalLayer() != modalLayerNone {
		return "Loading..."
	}
	if ui.game.menuOpen {
		switch ui.game.currentTab {
		case TabInventory:
			return "Loading inventory..."
		case TabSpellbook:
			return "Loading spellbook..."
		default:
			return "Loading..."
		}
	}
	return "Loading area..."
}

func (ui *UISystem) drawLoadingBanner(screen *ebiten.Image, elapsed time.Duration, alpha float64) {
	label := ui.loadingBannerLabel()
	offset := -12 * (1 - alpha)
	ui.drawScreenBannerContent(screen, label, bannerQuestProgress, alpha, offset)
	geo := screenBannerLayout(ui.game.config.GetScreenWidth(), label, offset)
	x, y, width := geo.plateX+12, geo.plateY+geo.plateH-7, geo.plateW-24
	drawFilledRect(screen, x, y, width, 3, fadeVectorColor(color.RGBA{48, 42, 20, 255}, alpha))
	// An indeterminate sweep, not a completion percentage. Wall time keeps it
	// moving even when simulation is paused or Draw runs without an Update.
	phase := math.Mod(max(0, elapsed.Seconds()), 1.2) / 1.2
	position := (1 - math.Cos(2*math.Pi*phase)) / 2
	segment := max(12, width/5)
	x += int(math.Round(position * float64(width-segment)))
	drawFilledRect(screen, x, y, segment, 3, fadeVectorColor(color.RGBA{232, 195, 94, 255}, alpha))
}

func (l *gameLoadingState) bannerAlpha(now time.Time) float64 {
	if l.started.IsZero() {
		return 0
	}
	if !l.finished.IsZero() {
		if !l.area && l.finished.Sub(l.started) < loadingBannerDelay {
			l.started = time.Time{}
			return 0
		}
		alpha := 1 - float64(max(0, now.Sub(l.finished)-loadingBannerSettle))/float64(loadingBannerFade)
		if alpha <= 0 {
			l.started = time.Time{}
			return 0
		}
		return alpha
	}
	// A territory pause must be explained from its first presented frame.
	// Only interface-only work uses the delay that suppresses tiny loads.
	if l.area {
		return 1
	}
	return min(1, max(0, float64(now.Sub(l.started)-loadingBannerDelay)/float64(loadingBannerFade)))
}

// Metadata analysis is CPU-only and shares the ordinary pattern cache. Abort
// the speculative frame before a synchronous PNG analysis can begin.
func (ui *UISystem) loadingPatternFrame(name string, slice int) *patternFrame {
	gl := ui.game.gameLoop
	if gl == nil || gl.loading == nil || !gl.loading.rendering {
		return patternFrameFor(name, slice)
	}
	key := patternFrameCacheKey{name: name, slice: slice}
	patternFrameMu.Lock()
	pf, ready := patternFrameCache[key]
	patternFrameMu.Unlock()
	if ready {
		return pf
	}
	done := make(chan struct{})
	gl.loading.pattern = done
	gl.loading.begin(time.Now())
	go func() { defer close(done); patternFrameFor(name, slice) }()
	panic(loadingRenderMiss{})
}

// Dynamic spawns must have authored attack timing before their next AI tick.
// This uses the same animation names and source of truth as combat itself.
func (gl *GameLoop) prepareLiveCombatResources() {
	if gl.game.world == nil {
		return
	}
	scopes := make([]mapRenderPrewarmScope, 0)
	for _, key := range gl.renderer.requiredLoadingRegions() {
		scopes = append(scopes, gl.renderer.mapRenderPrewarmScope(key))
	}
	for _, mon := range gl.game.world.Monsters {
		if mon == nil || !mon.IsAlive() {
			continue
		}
		behavior := mon.CurrentAIBehavior()
		needed := mon.IsEngagingPlayer || mon.ReturningHome || behavior == monster.AIBehaviorBoundAlly || behavior == monster.AIBehaviorFightFoe
		for _, scope := range scopes {
			needed = needed || scope.containsWorld(mon.X, mon.Y)
		}
		if needed {
			gl.game.authoredMonsterAttackFrameCount(mon)
		}
	}
}

// Keep required work ahead of speculative neighbours without discarding an
// active neighbour's already committed resources on every camera turn.
func (r *Renderer) prioritizeLoadingRegions(required []string) {
	keys := r.mapRenderResourcePrewarmMapKeys
	next := make([]string, 0, len(keys))
	wanted := make(map[string]bool, len(required))
	for _, key := range required {
		wanted[key] = true
	}
	for _, key := range keys {
		if wanted[key] {
			next = append(next, key)
		}
	}
	for _, key := range keys {
		if !wanted[key] {
			next = append(next, key)
		}
	}
	r.mapRenderResourcePrewarmMapKeys = next
}

func (l *gameLoadingState) submitDemandUploads(dst mapRenderUploadDestination, limit mapRenderUploadLimit) {
	var submitted int
	var bytes int64
	for submitted < len(l.uploads) {
		img := l.uploads[submitted]
		b := img.Bounds()
		n := int64(b.Dx()) * int64(b.Dy()) * 4
		if limit.full(submitted, bytes, n) {
			break
		}
		submitRenderUpload(dst, img, submitted)
		bytes += n
		l.uploads[submitted] = nil
		submitted++
	}
	l.uploads = l.uploads[submitted:]
}
