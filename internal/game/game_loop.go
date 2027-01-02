package game

import (
	"fmt"
	"image"
	"math"
	"time"
	uitext "ugataima/assets/text"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/threading/entities"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// GameLoop manages the main game update and render cycle
type GameLoop struct {
	loading *gameLoadingState

	game               *MMGame
	inputHandler       *InputHandler
	ui                 *UISystem
	renderer           *Renderer
	lastUpdateDuration time.Duration
	lastDrawDuration   time.Duration
	worldProjection    paniniProjection
	paniniRaster       paniniRasterizer

	// timedBuffRegistry caches the timedBuffs() registry: its pointers are
	// stable for the MMGame lifetime, so it is built once on first use.
	timedBuffRegistry []timedBuff

	// Per-tick scratch buffers, reset with [:0]/clear instead of reallocating.
	monsterFrameBuf     []monsterFramePosition
	monsterWalkPlayback map[*monster.Monster3D]monsterWalkPlayback
	bandersBuf          []*monster.Monster3D
	bandSinglesBuf      []*monster.Monster3D
	bandIDsBuf          []int
	bandParentBuf       []int
	bandHandled         map[*monster.Monster3D]bool
	bandUsedSingles     map[*monster.Monster3D]bool
	bandStackBuf        []*monster.Monster3D
	attackPostBuf       []*monster.Monster3D
	tileFanBuf          []*monster.Monster3D
	lootGuards          lootGuardScratch
	// tbCarried: band riders a leader's walk moved during the current TB
	// monster pass (bandWalkersTB); cleared when a pass starts.
	tbCarried map[*monster.Monster3D]bool
}

type monsterFramePosition struct {
	monster *monster.Monster3D
	x, y    float64
}

// NewGameLoop creates a new game loop manager. Combat is shared via
// game.combat (a stateless back-pointer holder) - no second instance.
func NewGameLoop(game *MMGame) *GameLoop {
	return &GameLoop{
		game:         game,
		inputHandler: NewInputHandler(game),
		ui:           NewUISystem(game),
		renderer:     NewRenderer(game),
	}
}

// Update handles all game logic updates for one frame
func (gl *GameLoop) Update() error {
	defer gl.game.syncIdentifyCursor()
	// Click queues route this Update's edges through UI, then world input.
	// Misses must expire here, including early returns: a later camera pose or
	// widget must never acquire an old press. Holds have their own gesture state.
	defer gl.ui.dropQueuedClicks()
	updateStart := time.Now()
	defer func() { gl.game.worldTicked = false }()
	beforeCamera, cameraEpoch := gl.game.cameraPose(), gl.game.cameraPresentation.epoch
	defer func() { gl.game.finishCameraTick(beforeCamera, cameraEpoch, updateStart) }()
	defer func() { gl.game.updatePlayerProfile(time.Now()) }()
	defer func() {
		gl.lastUpdateDuration = time.Since(updateStart)
	}()
	defer func() {
		if gl.renderer != nil {
			gl.advanceResourceLoading()
		}
	}()
	frameTimer := gl.game.threading.PerformanceMonitor.StartFrame()
	defer frameTimer.EndFrame()

	gl.game.finishLeave()
	gl.game.followSaveList()
	if ebiten.IsWindowBeingClosed() {
		gl.game.leaveTimeline(func() { gl.game.exitRequested = true })
	}
	if gl.game.exitRequested {
		return ErrExit
	}

	if gl.game.appScreen == AppScreenInGame {
		gl.ensureResourceLoading()
		if gl.loading != nil {
			gl.game.sprites.SetDeferredResourceHandler(gl.deferGameplayResource)
			defer gl.game.sprites.SetDeferredResourceHandler(nil)
			gl.asUIResources(gl.ui.warmPartyPortraitBackdrops)
		}
		if gl.loadingBarrier() {
			gl.tickLoadingPause()
			return nil
		}
	} else {
		gl.closeResourceLoading()
	}

	// Update per-frame mouse state before input handling and Draw
	if gl.game.leaving() {
		gl.skipInput()
		// A button held through the wait attacks no one if the leave falls through.
		gl.inputHandler.blockMouseAttackUntilRelease()
	} else {
		gl.ui.updateMouseState()
		gl.ui.dispatchDisplayedInput()
	}
	if gl.loadingBarrier() {
		gl.tickLoadingPause()
		return nil
	}
	// The model can close a modal in Update, but the old modal remains the image
	// on screen until Draw replaces it. Under a stall Ebiten may run more Updates
	// first; suppress them so input cannot act on a layer the player cannot see.
	// At application startup there is no displayed top-level screen yet.
	// Wait for its first Draw before a raw press can arm a release action.
	initialScreen := gl.game.appScreen != AppScreenInGame && !gl.ui.displayedInput.ready
	if initialScreen || gl.ui.modalRedrawBarrierActive() {
		gl.ui.dropQueuedClicks()
		gl.ui.cancelScreenPointerGestures()
		// The stale modal frame blocks input/world state, not the exposed party-card
		// presentation. Keep hit flashes and status effects animating under it.
		gl.game.updateInterfacePresentation()
		gl.inputHandler.keys.BeginFrame()
		return nil
	}

	// Top-level screens replace the gameplay loop. Displayed mouse commands
	// have already run; process keyboard/back navigation next.
	switch gl.game.appScreen {
	case AppScreenMainMenu:
		gl.inputHandler.keys.BeginFrame()
		gl.game.updateEntryMenu(gl.inputHandler.keys.Consume)
		return nil
	case AppScreenPartyCreate:
		gl.inputHandler.keys.BeginFrame()
		gl.game.updatePartyCreate(gl.inputHandler.keys.Consume)
		return nil
	}

	gl.updateExploration()

	return nil
}

// updateExploration handles the main exploration gameplay loop
func (gl *GameLoop) updateExploration() {
	gl.game.prepareCampaignMonsters() // arrivals of the last frame, before input can strike them
	gl.game.watchCampaign()
	gl.game.refreshPassage() // before the first move after any change
	// In turn-based, snap selectedChar to a living member if the current one
	// died from delayed sources (in-flight projectiles, poison ticks). Has
	// to run before HandleInput so Space/F on a corpse advances selection
	// rather than silently no-opping for one frame.
	gl.game.ensureSelectedCharCanAct()

	// Resolve the Space-to-interact focus target before input reads it. Uses
	// the camera as rendered last frame - exactly what the player is seeing.
	gl.game.updateFocusedNPC()
	if gl.loadingBarrier() {
		gl.tickLoadingPause()
		return
	}

	gl.inputHandler.pendingRepeat = rtActNone
	// Handle all input first (menus/panels may pause gameplay)
	if !gl.game.leaving() {
		gl.inputHandler.HandleInput()
		// Speech may commit a reply. Only advance it on interactive updates
		// after the current page has actually reached the screen.
		if gl.ui == nil || !gl.ui.modalRedrawBarrierActive() {
			gl.game.tickDialogueSpeech()
		}
	}

	// Ease the rendered view angle toward the (snapped) camera angle - smooth TB
	// turns. No-op in real time. Cheap; fine to run before the pause check.
	gl.game.advanceViewTurn()

	// Update presentation after input (newly triggered feedback included), before
	// any pause return or combat simulation. Loading and redraw paths use this
	// same step, so clocks and overlay lifetimes cannot drift apart.
	gl.game.updateInterfacePresentation()
	// Hub and conversation navigation stays responsive while the world waits.
	// Keep this separate from actionInputStagger: that field also spaces combat
	// actions and therefore belongs to the paused simulation below.
	if gl.game.gameplayPausedByOverlay() && gl.game.panelInputCooldown > 0 {
		gl.game.panelInputCooldown--
	}

	// HandleInput can close a modal that was rendered last frame. The early
	// GameLoop.Update barrier cannot see that transition because the modal is
	// still open when it runs. Keep UI-only timers above moving, but do not advance
	// the world under the stale modal image that remains visible until Draw.
	if gl.ui != nil && gl.ui.modalRedrawBarrierActive() {
		gl.ui.cancelScreenPointerGestures()
		return
	}

	// Pause gameplay updates while menus/panels are open. The action a leaving
	// player waits for ends under any of them.
	leaving := gl.game.leaving()
	if !leaving && gl.game.sceneCoveredByOverlay() {
		// A full-screen overlay ends the current approach. The nudge is the only
		// thing that says Space does anything here, and it fires once per approach:
		// without this, opening the inventory in front of a merchant and closing it
		// again left the player with no affordance until they walked away for two
		// seconds. A DIALOG is deliberately not in this set - the party acted on the
		// object, which settles its nudge (noteInteractPromptEngaged).
		gl.game.forgetInteractPromptTarget()
		return
	}

	// Input may have travelled or turned into a cold region. Freeze before AI,
	// projectiles and clocks consume that new view.
	if gl.loadingBarrier() {
		gl.discardLoadingInput()
		return
	}

	// A conversation holds the world still, but its news still lands over the
	// talk (a quest turn-in).
	if !leaving && gl.game.gameplayPausedByOverlay() {
		gl.game.tickScreenBanners()
		return
	}

	if !leaving && gl.game.approachSites() {
		return
	}
	// Past both barriers: this frame really advances the world, so the world clock
	// ticks here and nowhere else. Everything drawn FROM the world reads it, which
	// is what makes a paused overlay a still picture.
	gl.game.frameCount++
	gl.game.worldTicked = true
	// A load or a map change drops the shots a Chrono Cape waited for: it pays
	// before a potion is drunk for the missing health.
	gl.game.settleLateGuards()
	gl.game.updateMonsterDeaths()
	gl.game.updateTacticalClocks()
	gl.game.updateFightOpeners()
	gl.game.updateWakeUpCalls()
	gl.game.updateFightTurnMode()
	// Drinking is passive. Between actions and between enemy passes it
	// can run even while the party cannot spend actions.
	if !gl.game.classicUnresolved() {
		gl.game.updateAutomaticConsumables()
	}
	if !gl.game.turnBasedMode {
		gl.game.tickPartyClocks(false)
	}
	if !gl.game.classicBusy() {
		gl.updateAutomaticTechniques()
	}
	gl.inputHandler.performPendingRepeat()

	// Track the party's region on the unified open world BEFORE anything below
	// reads the current map key (sky, packs, quest scoping).
	gl.game.syncOpenWorldRegion()
	gl.game.leavePortalBuff()
	if gl.renderer != nil {
		gl.renderer.syncVisibleMapRenderResidency()
	}

	// Handle party updates (pass turn-based mode to disable timer-based regeneration).
	// An RT payout clears partial TB progress so toggling modes cannot pay both
	// independent cadences back-to-back.
	gl.game.updatePartyClocks()
	gl.game.combat.knockOutLethalDoTVictims()
	gl.game.updateCollectQuests()
	gl.game.flushPendingQuestSpawns() // deferred boss arrivals land between frames
	gl.game.checkBossFireTraps()      // Brood Mother field: detonate under the party, both modes

	// Day/night clock: runs in both RT and TB, pauses with menus (above).
	gl.game.updateDayNight()
	gl.game.updateEcology()
	gl.game.updateAlchemyHarvest()

	// Update all special effects and timers
	gl.updateSpecialEffects()

	gl.runWorldFrame()

	// Update performance metrics
	gl.updatePerformanceMetrics()
}

// runWorldFrame is the world's step of a frame: monsters, then shots and
// impacts, then the bosses' answers to every hero blow of the frame and the
// next waves (adds join after this frame's combat, as attack summons do),
// then the bodies.
func (gl *GameLoop) runWorldFrame() {
	// Require a fresh target pass after the last action. An enemy whose
	// cached foe just died can still be fighting the party next frame.
	checkFight := gl.game.canEndAutoTurnBased()
	gl.runMonsterFrame()

	gl.updateProjectilesAndImpacts()
	gl.game.settleLateGuards()
	gl.game.advanceRemoteEcologyProjectiles()

	gl.game.combat.answerBossHurt()
	gl.game.combat.advanceBossWaves()

	// Remove dead monsters - only if there are any to remove
	if len(gl.game.deadMonsterIDs) > 0 {
		gl.removeDeadMonstersByID()
	}
	gl.game.advanceMonsterGlides()
	if checkFight && gl.game.canEndAutoTurnBased() && !gl.game.partyInCombat() {
		gl.game.leaveTurnBasedMode(false)
	}
	gl.game.flushClassicSaves()
}

// gameplayPausedByOverlay is the single pause contract for in-game overlays:
// input still runs so a layer can close or dispatch a world action, but no world
// clock advances. Every layer of the modal ladder pauses (modalLayerID.pausesWorld);
// the character hub is named here because it draws under its own screen and is
// not part of the ladder.
func (g *MMGame) gameplayPausedByOverlay() bool {
	return g != nil && (g.menuOpen || g.topModalLayer().pausesWorld())
}

// sceneCoveredByOverlay is gameplayPausedByOverlay minus a conversation, which
// keeps the scene's news, play time and camera live (modalLayerID.coversScene).
func (g *MMGame) sceneCoveredByOverlay() bool {
	return g != nil && (g.menuOpen || g.topModalLayer().coversScene())
}

// topModalLayer is the top modal layer of the game's own UI.
func (g *MMGame) topModalLayer() modalLayerID {
	stackSplitOpen := false
	if g.gameLoop != nil && g.gameLoop.ui != nil {
		stackSplitOpen = g.gameLoop.ui.stackSplitPicker.open
	}
	return topModalLayerFor(g, stackSplitOpen)
}

// faceMonstersAlongFrameMotion is the single source of truth for movement-facing:
// each monster faces its accumulated walk displacement. The capture->face window
// spans only the movement pass, so band snaps and combat blinks can never flip
// a walker. Accumulation (FaceAcc) lets sub-threshold
// walkers still turn while back-and-forth jitter cancels out; standing still
// drops the momentum. Movement helpers don't set m.Direction themselves - only
// no-move state transitions (idle/alert/flee) set an intent facing.
func (gl *GameLoop) captureMonsterFramePositions() []monsterFramePosition {
	if gl.game != nil {
		for m, playback := range gl.monsterWalkPlayback {
			if !m.IsAlive() || (playback.sampleTick != gl.game.frameCount && playback.sampleTick != gl.game.frameCount-1) {
				delete(gl.monsterWalkPlayback, m)
			}
		}
	}
	if gl.game == nil || gl.game.world == nil || len(gl.game.world.Monsters) == 0 {
		return nil
	}
	positions := gl.monsterFrameBuf[:0]
	for _, m := range gl.game.world.Monsters {
		if m == nil || !m.IsAlive() {
			continue
		}
		positions = append(positions, monsterFramePosition{monster: m, x: m.X, y: m.Y})
	}
	gl.monsterFrameBuf = positions
	return positions
}

func (gl *GameLoop) faceMonstersAlongFrameMotion(start []monsterFramePosition) {
	const minMoveForFacing = 1.5
	const minMoveSq = minMoveForFacing * minMoveForFacing
	for _, pos := range start {
		m := pos.monster
		if m == nil || !m.IsAlive() {
			continue
		}
		dx := m.X - pos.x
		dy := m.Y - pos.y
		gl.recordMonsterWalkMotion(m, pos.x, pos.y)
		if dx == 0 && dy == 0 {
			m.FaceAccX, m.FaceAccY = 0, 0
			continue
		}
		m.FaceAccX += dx
		m.FaceAccY += dy
		if m.FaceAccX*m.FaceAccX+m.FaceAccY*m.FaceAccY < minMoveSq {
			continue
		}
		m.Direction = math.Atan2(m.FaceAccY, m.FaceAccX)
		m.FaceAccX, m.FaceAccY = 0, 0
	}
}

// Draw handles all rendering for one frame
func (gl *GameLoop) Draw(screen *ebiten.Image) {
	drawStart := time.Now()
	defer func() {
		gl.lastDrawDuration = time.Since(drawStart)
	}()
	defer func() {
		if gl.renderer != nil {
			// Observe pending GPU preparation in the loading gate before
			// submitting it, just as we do for texture uploads below.
			gl.renderer.drawMapRenderShaderWarm(screen)
			gl.renderer.drawMapRenderPrewarmUploads(screen)
		}
	}()
	gl.game.threading.PerformanceMonitor.RecordPresentedFrame()
	beginUIFrame(screen, gl.game.uiPixelScale())
	// Clear with forest background color
	// forestBg := gl.game.config.Graphics.Colors.ForestBg
	// screen.Fill(color.RGBA{uint8(forestBg[0]), uint8(forestBg[1]), uint8(forestBg[2]), 255})

	// Top-level menu screens render instead of the 3D scene + gameplay UI.
	switch gl.game.appScreen {
	case AppScreenMainMenu:
		gl.ui.renderedModalSnapshot = modalLayerSnapshot{}
		gl.ui.beginDisplayedInput()
		gl.ui.drawEntryMenuScreen(screen)
		gl.ui.endDisplayedInput()
		return
	case AppScreenPartyCreate:
		gl.ui.renderedModalSnapshot = modalLayerSnapshot{}
		gl.ui.beginDisplayedInput()
		gl.ui.drawPartyCreateScreen(screen)
		gl.ui.endDisplayedInput()
		return
	}

	if gl.ensureResourceLoading() {
		// Draw can be the first owner after new actors become visible. Its
		// readiness preflight uses the same deferred resource policy as Update.
		gl.game.sprites.SetDeferredResourceHandler(gl.deferGameplayResource)
		defer gl.game.sprites.SetDeferredResourceHandler(nil)
		gl.drawResourceLoadingFrame(screen)
		return
	}
	gl.drawExplorationFrame(screen)
}

func (gl *GameLoop) drawExplorationFrame(screen *ebiten.Image) {
	// The party bar drawn below covers the nearest floor.
	gl.renderer.floorBottom = gl.game.sceneRowsAbovePartyBar(screen)
	defer func() { gl.renderer.floorBottom = 0 }()
	gl.drawExplorationScene(screen)
	// All cosmetic camera swaps have ended before HUD predicates run.
	gl.ui.Draw(screen)
}

func (gl *GameLoop) drawExplorationScene(screen *ebiten.Image) {
	// Panini projects world geometry before rasterization. Perspective modes
	// retain TB motion blur. The HUD is drawn afterward in screen coordinates.
	g := gl.game
	gl.worldProjection = paniniProjection{}
	projection := g.widePaniniProjection()
	// Interpolate only the world pass. The loading preflight and UI retain
	// logical coordinates; TB uses the existing eased angle.
	if g.camera != nil {
		defer g.beginRenderCameraSwap(time.Now())()
	}

	defer g.beginScreenShakeSwap()()
	if len(g.damageNumbers) > 0 {
		// After any scene blit, while the displayed camera is still in effect.
		defer gl.renderer.drawDamageNumbers(screen, projection)
	}
	world := image.Pt(g.worldWidth(), g.worldHeight())
	blurPx := g.turnBlurPixels(world.X) // blur length in the scene's own pixels
	blur := blurPx >= 0.75
	if projection.distance == 0 && !blur && turnBlurSeconds > 0 && !g.turnBlurWarm {
		// Prewarm the exact blur pipeline on an idle frame. BlurPx=0 is a
		// visually identical blit, but it creates the scene buffer and lets
		// Ebiten/Metal compile the shader pipeline before the first TB turn.
		blur, blurPx = true, 0
	}
	// Panini projects its own frame; the blur pass is perspective only.
	useBlur := blur && projection.distance == 0
	if !useBlur && screen.Bounds().Size() == world {
		gl.worldProjection = projection
		gl.renderProjectedWorld(screen)
		return
	}
	scene := g.ensureSceneBuffer(world)
	if scene == nil {
		gl.worldProjection = projection
		gl.renderProjectedWorld(screen)
		return
	}
	scene.Clear()
	gl.worldProjection = projection
	gl.renderProjectedWorld(scene)
	if useBlur {
		g.drawTurnBlur(screen, scene, float32(blurPx))
		g.turnBlurWarm = true
		return
	}
	var op ebiten.DrawImageOptions
	op.GeoM, op.Filter = sceneToScreen(scene.Bounds(), screen.Bounds())
	screen.DrawImage(scene, &op)
}

// sceneRowsAbovePartyBar is how many rows of the 3D scene show on screen above
// the party bar, one more included: a resampled row blends with the next.
func (g *MMGame) sceneRowsAbovePartyBar(screen *ebiten.Image) int {
	scene := image.Rect(0, 0, g.worldWidth(), g.worldHeight())
	if !g.showPartyStats {
		return scene.Dy()
	}
	_, _, _, top := partyPortraitLayout(g)
	toScreen, _ := sceneToScreen(scene, screen.Bounds())
	return min(scene.Dy(), int(math.Ceil(float64(top)*uiScaleOf(screen)/toScreen.Element(1, 1)))+1)
}

// sceneToScreen stretches the 3D scene over the whole screen with the filter
// Ebitengine's own screen scaling picks: whole steps stay exact
// (nearest-neighbour), anything else is pixelated up or linear down.
func sceneToScreen(scene, screen image.Rectangle) (ebiten.GeoM, ebiten.Filter) {
	sx := float64(screen.Dx()) / float64(scene.Dx())
	sy := float64(screen.Dy()) / float64(scene.Dy())
	filter := ebiten.FilterNearest
	if isWholeScale(sx) && isWholeScale(sy) {
		sx, sy = math.Round(sx), math.Round(sy)
	} else {
		filter = uiResampleFilter(filter, min(sx, sy))
	}
	var m ebiten.GeoM
	m.Scale(sx, sy)
	m.Translate(float64(screen.Min.X), float64(screen.Min.Y))
	return m, filter
}

const maxLogicalScreenHeight = 1080

// logicalScreenSize maps a window to the frame the game lays out in.
// interfaceScale (>= 1) shrinks that frame so the interface draws larger; the
// UI minimum still wins, so a large preset on a small window never cuts a
// panel.
func logicalScreenSize(outsideWidth, outsideHeight int, interfaceScale float64) (int, int) {
	if outsideWidth <= 0 || outsideHeight <= 0 {
		return outsideWidth, outsideHeight
	}
	minW, minH := MinimumWindowSize()
	// One uniform scale preserves the physical aspect ratio. The UI minimum can
	// exceed the 1080 logical-height cap on a narrow portrait display; keeping
	// the full panel visible takes priority over that performance cap.
	scale := min(1.0, float64(maxLogicalScreenHeight)/float64(outsideHeight)) / max(1, interfaceScale)
	scale = max(scale, float64(minW)/float64(outsideWidth), float64(minH)/float64(outsideHeight))
	return max(minW, int(math.Round(float64(outsideWidth)*scale))),
		max(minH, int(math.Round(float64(outsideHeight)*scale)))
}

// Layout draws at the screen's native resolution. The interface lays out in
// UI units - the selected preset's frame: common resolutions keep one unit
// per window pixel, larger windows cap at a 1080-unit height, and larger
// presets take fewer, bigger units - and its primitives scale every draw to
// the screen's pixels, so art is resampled once, from its source. The 3D view
// renders at Normal's frame whatever the preset and is scaled onto the screen
// as a whole.
func (gl *GameLoop) Layout(outsideWidth, outsideHeight int) (screenWidth, screenHeight int) {
	g := gl.game
	g.interfaceFrames = resolveInterfaceFrames(g.config.Display.InterfaceSizes, outsideWidth, outsideHeight, displayDeviceScale())
	i := g.interfaceSizeIndex()
	if i >= len(g.interfaceFrames) || g.interfaceFrames[i].w <= 0 {
		// No resolved preset: one unit per pixel of the logical frame, which
		// Ebitengine scales to the window.
		w, h := logicalScreenSize(outsideWidth, outsideHeight, 1)
		if w > 0 && h > 0 {
			g.uiScale = 1
			g.handleResize(image.Pt(w, h), image.Pt(w, h))
		}
		return w, h
	}
	ui, world := g.interfaceFrames[i], g.interfaceFrames[0]
	scale := ui.pixelScale()
	g.uiScale = scale
	g.handleResize(image.Pt(ui.w, ui.h), image.Pt(world.w, world.h))
	return uiPixels(ui.w, scale), uiPixels(ui.h, scale)
}

// updateMonstersParallel updates all monsters, on the worker pool when the
// map holds enough of them.
func (gl *GameLoop) updateMonstersParallel() {
	monsters := gl.game.ConvertMonstersToWrappers()
	gl.game.threading.EntityUpdater.UpdateMonstersParallel(monsters)
}

// updateProjectiles resolves hits, then moves every shot one tick.
func (gl *GameLoop) updateProjectiles() {
	gl.game.projectileMutex.Lock()
	defer gl.game.projectileMutex.Unlock()
	for i := range gl.game.arrows {
		gl.game.combat.aimReturningBlade(&gl.game.arrows[i])
	}

	// A shot is looked at where it stands, then moved, and once more at the end of
	// its range. No step is longer than the smallest body is wide
	// (config.MaxShotSpeedTiles).
	gl.game.combat.CheckProjectilePlayerCollisions()
	gl.game.combat.CheckProjectileMonsterCollisions()
	gl.game.combat.landShots()
	gl.game.combat.shadeInterceptsShots()

	allProjectiles := gl.game.ConvertProjectilesToWrappers()
	if len(allProjectiles) > 0 {
		// Doors and terrain as they stand before any shot of this tick moves.
		airspace := gl.game.collisionSystem.SightSnapshot()
		entities.UpdateProjectiles(allProjectiles, airspace.AttackLineClear)
		gl.game.combat.strikeDisguises(allProjectiles)
	}

	// The next release follows this tick's impacts and movement, so a
	// queued round gets its full flight and cannot hit on an earlier tick.
	for i := range gl.game.arrows {
		gl.game.combat.advanceBurstRound(&gl.game.arrows[i])
	}
	gl.game.combat.turnSpentBlades()
	// Remove inactive projectiles
	gl.game.RemoveInactiveEntities()
}

// finalizeIndirectKills sweeps for monsters that died from an autonomous tick
// with no CombatSystem in scope to finish the kill itself (RT poison/ignite via
// Monster3D.Update's TickPoison, TB's TickPoisonTurn) - anything left in
// world.Monsters with IsAlive() false and not already queued in deadMonsterIDs
// died this way this frame. Reuses the same scratch set removeDeadMonstersByID
// rebuilds right after, so this costs one extra O(n) pass, no new allocation.
func (gl *GameLoop) finalizeIndirectKills() {
	queued := gl.game.reusableDeadSet
	for k := range queued {
		delete(queued, k)
	}
	for _, id := range gl.game.deadMonsterIDs {
		queued[id] = true
	}
	for _, m := range gl.game.world.Monsters {
		if m == nil {
			continue
		}
		// Workers have joined. Include ticks that killed their owner.
		gl.game.collectDamageNumbers(m, false)
		if m.IsAlive() || queued[m.ID] {
			continue
		}
		gl.game.combat.finishIndirectKill(m)
	}
}

// removeDeadMonstersByID removes specific dead monsters by their IDs
// This is O(n) where n = number of dead monsters, not O(m) where m = all monsters
func (gl *GameLoop) removeDeadMonstersByID() {
	// Build a set of dead monster IDs for O(1) lookup (map reused across frames)
	deadSet := gl.game.reusableDeadSet
	for k := range deadSet {
		delete(deadSet, k)
	}
	for _, id := range gl.game.deadMonsterIDs {
		deadSet[id] = true
	}

	// Clear encounter rewards map for reuse
	for k := range gl.game.reusableEncounterRewardsMap {
		delete(gl.game.reusableEncounterRewardsMap, k)
	}

	// In-place filtering - only check against known dead IDs
	writeIdx := 0
	for readIdx := range gl.game.world.Monsters {
		m := gl.game.world.Monsters[readIdx]
		if !deadSet[m.ID] {
			if writeIdx != readIdx {
				gl.game.world.Monsters[writeIdx] = m
			}
			writeIdx++
		} else {
			// Check if this was an encounter monster for rewards
			if gl.isEncounterMonster(m) {
				gl.game.reusableEncounterRewardsMap[m.EncounterRewards]++
			}
			// Unregister dead monster from collision system
			gl.game.collisionSystem.UnregisterEntity(m.ID)
		}
	}
	gl.game.world.Monsters = gl.game.world.Monsters[:writeIdx]

	// Award encounter rewards once per encounter type
	for rewards := range gl.game.reusableEncounterRewardsMap {
		if gl.countRemainingEncounterMonsters(gl.game.world.Monsters, rewards) == 0 {
			gl.awardEncounterRewards(rewards)
		}
	}

	gl.game.settleReturningEncounters(gl.game.world)
	gl.game.settleSites(gl.game.world)

	// Clear the dead monster IDs list for next frame
	gl.game.deadMonsterIDs = gl.game.deadMonsterIDs[:0]
}

// awardEncounterRewards gives the party gold and experience for completing an encounter
func (gl *GameLoop) awardEncounterRewards(rewards *monster.EncounterRewards) {
	if rewards == nil {
		return
	}
	gl.game.noteReturningEncounterCleared(rewards)

	// Auto-complete linked encounter quest (rewards are handled by quest system)
	if rewards.QuestID != "" && quests.GlobalQuestManager != nil {
		questRewards := quests.GlobalQuestManager.CompleteEncounterQuest(rewards.QuestID)
		if questRewards != nil {
			// Every reward key is proven to create at boot
			// (validateQuestWorldReferences): the purse is rolled once the
			// quest is complete, with nothing to retry.
			loot, err := questItemRewards(*questRewards)
			if err != nil {
				gl.game.AddCombatMessage(uitext.Text("combat.cannot_claim_reward", err))
			}
			if rewards.CompletionMessage != "" {
				gl.game.AddCombatMessage(rewards.CompletionMessage)
			}
			gl.game.announceQuestCompletionWithMessage(
				quests.GlobalQuestManager.GetQuest(rewards.QuestID),
				"Quest Completed: Received "+questRewardSummary(questRewards.Gold, questRewards.ArenaPoints, questRewards.Experience)+"!",
			)

			gl.game.payQuestRewards(rewards.QuestID, questRewards, loot)
			gl.game.addTreasureChestsFromRewards(rewards)
			gl.freeCaptivesFromRewards(rewards)
			return // Quest handled rewards, don't double-award
		}
	}

	// Fallback for encounters without quest integration
	// Show configurable completion message, or default if not set
	if rewards.CompletionMessage != "" {
		gl.game.AddCombatMessage(rewards.CompletionMessage)
	}
	gl.game.addTreasureChestsFromRewards(rewards)

	// Award gold to party
	if rewards.Gold > 0 {
		gl.game.awardGold(rewards.Gold)
		gl.game.AddCombatMessage(uitext.Text("combat.party_found_gold", rewards.Gold))
	}

	// Award experience to all party members
	if rewards.Experience > 0 {
		gl.game.grantSharedXP(rewards.Experience)
		gl.game.AddCombatMessage(uitext.Text("combat.party_gains_experience", rewards.Experience))
	}
	gl.freeCaptivesFromRewards(rewards)
}

// freeCaptivesFromRewards moves the party's imprisoned heroes into the reserve
// when an encounter that frees them is cleared. The captives have been leveling
// alongside the party all along, so they arrive at the right level with their
// stat points and owed level-up choices banked for the player to distribute.
func (gl *GameLoop) freeCaptivesFromRewards(rewards *monster.EncounterRewards) {
	if rewards == nil || !rewards.FreesCaptives {
		return
	}
	freed := gl.game.party.FreeCaptives()
	gl.game.profileAdd("captives_freed", int64(len(freed)))
	gl.game.noteCampTalkCaptives(freed)
	for _, c := range freed {
		gl.game.AddCombatMessage(uitext.Text("combat.the_is_freed_they_ll_wait", c.Name, c.Class.String()))
	}
}

// updateSlashEffects updates all active slash effects using in-place filtering
// This avoids allocating new slices each frame to reduce GC pressure
func (gl *GameLoop) updateSlashEffects() {
	writeIdx := 0
	for readIdx := range gl.game.slashEffects {
		slash := &gl.game.slashEffects[readIdx]
		if !slash.Active {
			continue
		}

		// Advance animation frame
		slash.AnimationFrame++

		// Check if animation is complete
		if slash.AnimationFrame >= slash.MaxFrames {
			slash.Active = false
			continue
		}

		// Keep this effect (in-place move if needed)
		if writeIdx != readIdx {
			gl.game.slashEffects[writeIdx] = *slash
		}
		writeIdx++
	}
	gl.game.slashEffects = gl.game.slashEffects[:writeIdx]
}

// updatePerformanceMetrics updates game-specific performance metrics
func (gl *GameLoop) updatePerformanceMetrics() {
	monstersUpdated := uint64(len(gl.game.world.Monsters))
	projectilesActive := int32(gl.game.projectileCount())
	collisionsDetected := uint64(0) // Could be updated by collision detection system

	gl.game.threading.PerformanceMonitor.UpdateGameMetrics(monstersUpdated, projectilesActive, collisionsDetected)
	gl.maybeLogPerfDrop()
}

// updateSpecialEffects updates all special effects and input cooldowns
func (gl *GameLoop) updateSpecialEffects() {
	gl.updateWorldPresentation()

	// Gameplay input stagger advances with the simulation. The character hub
	// has a separate debounce above so overlays cannot drain combat timing.
	if gl.game.actionInputStagger > 0 {
		gl.game.actionInputStagger--
	}

	if !gl.game.turnBasedMode {
		gl.game.tickPartyRoot(false)
	}

	// Tick down each party member's real-time action cooldown. Off in
	// turn-based mode (which gates on action slots, not frame cooldowns).
	if !gl.game.turnBasedMode {
		for _, m := range gl.game.party.Members {
			if m == nil {
				continue
			}
			if m.RTCooldown > 0 {
				m.RTCooldown--
			}
			if m.OffHandRTCooldown > 0 {
				m.OffHandRTCooldown--
			}
		}
	}

	gl.game.tickPartyBuffsFrame()
	// Persistent damage zones (Hot Steam): lifetime + real-time damage cadence.
	gl.updatePersistentDamageZonesRT()
	// Stone Blossom mortars in flight (detonate on landing; flies in RT and TB).
	gl.game.tickPendingMortars()
	gl.game.tickStarRains()
	// Armed traps: ambient swirl VFX (both modes) + RT trigger sweep.
	gl.updateTraps()

	// Bind_undead charm timers are per-monster, not a party buff.
	gl.updateControlledMonsters()
}

// timedBuff is one duration-based party buff: its active/duration pointers are
// ticked each frame and surfaced as a HUD status; onExpire (optional) undoes the
// buff's effect when it runs out.
type timedBuff struct {
	id         spells.SpellID
	active     *bool
	clock      *status.DualClock
	onActivate func()
	onExpire   func()
}

type timedBuffActivation uint8

const (
	timedBuffNotHandled timedBuffActivation = iota
	timedBuffApplied
)

// timedBuffs returns the SINGLE registry of duration-based buffs. Its pointers
// are stable for the MMGame lifetime, so the registry is built once and cached
// on the game loop.
func (g *MMGame) timedBuffs() []timedBuff {
	gl := g.gameLoop
	if gl == nil {
		return g.buildTimedBuffs()
	}
	if gl.timedBuffRegistry == nil {
		gl.timedBuffRegistry = g.buildTimedBuffs()
	}
	return gl.timedBuffRegistry
}

// buildTimedBuffs assembles the registry. To add a new timed buff, add one
// entry here - it then ticks, shows its HUD icon, and is restored on load
// automatically, with no other code changes.
func (g *MMGame) buildTimedBuffs() []timedBuff {
	activateVisionRadius := func(id spells.SpellID, radius *float64, field func(spells.SpellDefinition) float64) func() {
		return func() {
			if def, err := spells.GetSpellDefinitionByID(id); err == nil {
				*radius = field(def)
			}
		}
	}
	return []timedBuff{
		{
			id:         "torch_light",
			active:     &g.torchLightActive,
			clock:      &g.torchLightClock,
			onActivate: activateVisionRadius("torch_light", &g.torchLightRadius, func(d spells.SpellDefinition) float64 { return d.LightRadiusTiles }),
		},
		{
			id:         "wizard_eye",
			active:     &g.wizardEyeActive,
			clock:      &g.wizardEyeClock,
			onActivate: activateVisionRadius("wizard_eye", &g.wizardEyeRadiusTiles, func(d spells.SpellDefinition) float64 { return d.RadarRadiusTiles }),
		},
		{
			id:     "walk_on_water",
			active: &g.walkOnWaterActive,
			clock:  &g.walkOnWaterClock,
		},
		{
			id:     "fly",
			active: &g.flyActive,
			clock:  &g.flyClock,
		},
		{
			// The dive itself records where to surface (mapArrivalUnderwater), so a
			// recast in the depths keeps that point.
			id:     underwaterBuffID,
			active: &g.waterBreathingActive,
			clock:  &g.waterBreathingClock,
			onExpire: func() {
				// If still underwater when it lapses, surface the party.
				if g.gameLoop != nil && world.GlobalWorldManager != nil && world.GlobalWorldManager.CurrentMapKey == underwaterMapKey {
					g.gameLoop.returnFromUnderwater()
				}
			},
		},
	}
}

func (g *MMGame) timedBuffByID(id spells.SpellID) (timedBuff, bool) {
	for _, buff := range g.timedBuffs() {
		if buff.id == id {
			return buff, true
		}
	}
	return timedBuff{}, false
}

// isTimedBuffActive reports whether a registry buff currently runs, whatever
// its remaining span. Paid services refuse while it does.
func (g *MMGame) isTimedBuffActive(id spells.SpellID) bool {
	buff, ok := g.timedBuffByID(id)
	return ok && *buff.active
}

// serviceBuffAlreadyCovered is the paid-service refusal predicate: the chant
// already runs, or a permanent passive grants the same effect (the walk-on-
// water card) - either way the coin would buy nothing.
func (g *MMGame) serviceBuffAlreadyCovered(id spells.SpellID) bool {
	if g.isTimedBuffActive(id) {
		return true
	}
	return id == "walk_on_water" && g.hasCardWalkOnWater()
}

// activateTimedBuffFrames is the single activation path for flag-based timed
// buffs. Spells refresh the HUD status exactly; paid services (preserveLonger)
// keep the longest span it has shown. Services refuse while the buff runs, so a
// purchase never cuts a longer span.
func (g *MMGame) activateTimedBuffFrames(id spells.SpellID, frames int, preserveLonger bool) timedBuffActivation {
	if frames <= 0 {
		return timedBuffNotHandled
	}
	buff, ok := g.timedBuffByID(id)
	if !ok {
		return timedBuffNotHandled
	}
	*buff.active = true
	*buff.clock = status.DualClock{}
	buff.clock.ArmFrames(frames, g.config.GetTPS())
	if buff.onActivate != nil {
		buff.onActivate()
	}
	if preserveLonger {
		g.showTimedBuff(buff)
	} else {
		g.setBuffStatus(string(buff.id), g.timedBuffSpan(buff))
	}
	return timedBuffApplied
}

// grantTimedBuffSeconds activates a registry buff for a FIXED span - the path
// for effects granted by something other than a cast (a paid NPC service), so
// the duration is the authored one rather than the caster's mastery curve.
// The result separates an unknown id from an applied buff so callers never
// charge for no benefit.
func (g *MMGame) grantTimedBuffSeconds(id string, seconds int) timedBuffActivation {
	if seconds <= 0 {
		return timedBuffNotHandled
	}
	frames := seconds * g.config.GetTPS()
	return g.activateTimedBuffFrames(spells.SpellID(id), frames, true)
}

// isTimedBuffID reports whether id names a registry buff (content validation).
func (g *MMGame) isTimedBuffID(id string) bool {
	_, ok := g.timedBuffByID(spells.SpellID(id))
	return ok
}

// tickBuff spends one tick of an active timed buff's clock and runs onExpire
// when it runs out. Shared by all utility spells with active/clock pairs.
// Returns true if the buff was active this tick (regardless of expiration).
func tickBuff(active *bool, clock *status.DualClock, turn bool, onExpire func()) bool {
	if !*active {
		return false
	}
	clock.Tick(turn)
	if !clock.Active() {
		*active = false
		*clock = status.DualClock{}
		if onExpire != nil {
			onExpire()
		}
	}
	return true
}

// updateControlledMonsters spends a real-time frame of the control clocks;
// idle TB frames spend nothing.
func (gl *GameLoop) updateControlledMonsters() {
	if !gl.game.turnBasedMode {
		gl.game.advanceControlledMonsters(false)
	}
}

// advanceControlledMonsters spends one tick of every control clock and the
// ice: a frame in real time, a turn at a turn-based party turn. An idle bind
// or charm clock is permanent, including card summons.
func (g *MMGame) advanceControlledMonsters(turn bool) {
	g.advanceFrozenWater(turn)
	if g.world == nil {
		return
	}
	for _, m := range g.world.Monsters {
		m.AdvanceSpellControls(turn)
		if m.Bound && m.BoundClock.Active() {
			if m.BoundClock.Tick(turn) {
				m.BreakFree()
				g.AddCombatMessage(uitext.Text("combat.breaks_free_of_your_binding", m.Name))
			}
		}
		if m.Pacified && m.PacifiedClock.Active() {
			if m.PacifiedClock.Tick(turn) {
				m.BreakFree()
				g.AddCombatMessage(uitext.Text("combat.the_charm_on_wears_off", m.Name))
			}
		}
	}
}

// returnFromUnderwater teleports the player back to the surface when Water Breathing expires
func (gl *GameLoop) returnFromUnderwater() {
	// First switch back to the original map
	returnMapKey := gl.game.underwaterReturnMap

	if err := gl.game.transitionToMap(mapTransition{mapKey: returnMapKey, pose: MapPose{
		X: gl.game.underwaterReturnX, Y: gl.game.underwaterReturnY, Angle: gl.game.camera.Angle,
	}}); err != nil {
		gl.game.AddCombatMessage(uitext.Text("combat.cannot_return_to_the_surface", err.Error()))
		return
	}

	fmt.Println("Water Breathing expired! Returned to surface.")
}

// Turn-based combat helpers moved to tb_combat.go

// hasActiveProjectiles checks if there are any active projectiles to update
func (gl *GameLoop) hasActiveProjectiles() bool {
	return gl.game.projectileCount() > 0
}

// isEncounterMonster checks if a monster is part of an encounter with rewards
func (gl *GameLoop) isEncounterMonster(m *monster.Monster3D) bool {
	return m.IsEncounterMonster && m.EncounterRewards != nil
}

// countRemainingEncounterMonsters counts how many monsters of a specific encounter type are still alive
func (gl *GameLoop) countRemainingEncounterMonsters(monsters []*monster.Monster3D, rewards *monster.EncounterRewards) int {
	count := 0
	for _, monster := range monsters {
		if monster.IsEncounterMonster && monster.EncounterRewards == rewards {
			count++
		}
	}
	return count
}

// updateProjectilesAndImpacts preserves the shared ordering: projectiles resolve
// their gameplay hits first, then the resulting slash/impact visuals advance.
func (gl *GameLoop) updateProjectilesAndImpacts() {
	// Update projectiles - skip if no active projectiles to save CPU
	if gl.hasActiveProjectiles() {
		gl.updateProjectiles()
	}
	if gl.game.breath != nil || gl.game.breathInFlight() {
		gl.game.combat.updateDragonBreath()
	}

	// Update slash effects - skip if none active
	if len(gl.game.slashEffects) > 0 {
		gl.updateSlashEffects()
	}

	// Update hit effects (arrow bursts, stuck arrows, spell particles). Stuck
	// arrows outlive the burst, so they must keep the updater alive too.
	if len(gl.game.spellHitEffects) > 0 {
		gl.game.UpdateHitEffects()
	}
}
