package game

import (
	"image"
	"image/color"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/playerprofile"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// doubleClickWindowMs deliberately stays short: a second click after a pause
// is another selection, not an action. Every mutating double-click handler
// resets its tracker after acting so a third click cannot spill onto a row that
// moved underneath the cursor.
const doubleClickWindowMs = 500

func withinDoubleClickWindow(current, previous int64) bool {
	return previous > 0 && current >= previous && current-previous <= doubleClickWindowMs
}

// doubleClickTracker pairs two clicks on one target inside the double-click
// window: the ONE tracker behind every double-click gesture. A completed pair
// resets it, so a third quick click starts a new pair.
type doubleClickTracker[K comparable] struct {
	at     int64 // the pending click's time in ms; 0 = none
	target K
}

// click records a click on target at now and reports whether it completes a
// double-click.
func (t *doubleClickTracker[K]) click(target K, now int64) bool {
	if t.at > 0 && t.target == target && withinDoubleClickWindow(now, t.at) {
		t.reset()
		return true
	}
	*t = doubleClickTracker[K]{at: now, target: target}
	return false
}

func (t *doubleClickTracker[K]) reset() { *t = doubleClickTracker[K]{} }

// pending reports a first click waiting for its pair.
func (t *doubleClickTracker[K]) pending() bool { return t.at > 0 }

type (
	bagClickKey struct {
		index int
		owner *character.MMCharacter
	}
	bookClickKey   struct{ group, index int }
	quickClickKey  struct{ char, slot int }
	dialogClickKey struct {
		zone  string
		index int
	}
)

// UISystem handles all user interface rendering and logic
type UISystem struct {
	entryScene      entryScenery
	statusGlyphs    statusGlyphBatch   // Reused by condition effects on party cards.
	deviceMesh      actorSpellRenderer // Reused by the shader quads of quest devices.
	sealBadges      []stackBadge       // Reused by each party card's seal column.
	modeDomainIcons map[string]modeDomainIconCache
	// The Storage Clerk's collections screen: the surface's reused draw
	// state, catalog items per key, and the bag's filed indices.
	collectionDraw      collectionDraw
	collectionTemplates map[string]items.Item
	collectionBag       []collectionBagEntry
	atlas               worldAtlas
	fpsLabels           fpsLabelSheet
	hudIconSilhouettes  uiColorBake // white hover rims of action-rail icons

	journalRewardItems      map[string]items.Item
	journalItemsCatalog     *config.ItemSystemConfig
	journalWeaponsCatalog   *config.WeaponSystemConfig
	metal                   interfaceFrame
	patternPlans            patternPlanCache
	profileViewport         *ebiten.Image
	profileArt              *profileArt
	profileExplorationReady bool
	profileExploration      profileExplorationSummary
	profileArena            *playerprofile.Data
	profileArenaError       string
	alchemyScroll           map[string]int
	scrollDrag              scrollbarDrag
	scrollDragShown         bool // the held thumb's list was drawn in the frame being built
	hoverDwell              hoverDwell
	quickCard               quickSlotCard
	alchemyRevision         uint64
	alchemyPreview          alchemyPreviewCache
	game                    *MMGame
	displayedInput          uiDisplayedInput
	justOpenedStatPopup     bool
	// renderedModalSnapshot is the complete top-modal state in the last completed
	// Draw. Comparing it with topModalSnapshot catches layer changes and visible
	// content replacement while Ebiten runs Updates before the new frame lands.
	renderedModalSnapshot modalLayerSnapshot
	// cardPortraitCache holds cover-fitted portraits, including the exact party
	// card aperture mask where requested; keyed by name, size, and mask mode.
	cardPortraitCache      map[string]*ebiten.Image
	cardPortraitScale      float64 // the screen scale the cached portraits were baked at
	partyPortraitBackdrops []partyPortraitBackdrop
	characterSheetScroll   int // how far a short window has scrolled the character sheet
	techniqueScroll        int // the same for the texts of technique techniqueScrollKey
	techniqueScrollKey     string
	portraitBackdropsWarm  int // the portrait width every hero's backdrop is baked at (warmPartyPortraitBackdrops)
	partyCardEffectLayer   [4]*ebiten.Image
	// statHoldStat is the name of the stat whose +button the user is
	// currently holding the mouse on. Empty means no hold in progress.
	// Single clicks go through consumeLeftClickIn; hold-to-repeat kicks in
	// after statHoldDelaySeconds and fires every statHoldRepeatSeconds
	// thereafter so points pour out at a controllable rate.
	statHoldStat          string
	statHoldFrames        int
	statPlan              statPlanMemo // AUTO's preview in the stat popup
	bagClicks             doubleClickTracker[bagClickKey]
	inventoryContextOpen  bool
	inventoryContextX     int
	inventoryContextY     int
	inventoryContextIndex int
	inventoryContextOwner *character.MMCharacter
	stackSplitPicker      stackSplitPickerState
	personalInventoryTab  int
	personalInventoryPage int
	inventoryPage         int  // current inventory grid page (0-based)
	inventoryTab          int  // active inventory category filter (index into inventoryTabs)
	questPage             int  // current quest log page (0-based)
	questChronicle        bool // the Quests tab shows the story Chronicle
	spellPage             int  // current spell/trap book spread (0-based)
	equipClicks           doubleClickTracker[items.EquipSlot]
	hubInteractionOpen    bool
	hubInteractionChar    int
	hubInteractionTab     MenuTab
	tooltipRows           character.CardRows
	tooltipLines          []string
	tooltipColors         []color.Color
	tooltipIcon           string
	tooltipX              int
	tooltipY              int
	tooltipFloor          int // the queued tooltip stays above this row; 0 is the screen's bottom
	tooltipCompareRows    character.CardRows
	tooltipCompareLines   []string
	tooltipCompareColors  []color.Color
	tooltipTitleColor     color.Color // nameplate base behind the main tooltip's first line (nil = none)
	tooltipTitleText      color.Color // name-text color over the plate (nil = plain white)
	tooltipCompareTitle   color.Color // nameplate base for the comparison card
	tooltipCompareText    color.Color // comparison name-text color (nil = plain white)
	cardEffectsPage       int
	fullArtCardKey        string // card under the cursor this frame; SHIFT shows its full art
	// Cached radar dot images for wizard eye (avoid vector.FillCircle every frame)
	radarDotClose   *ebiten.Image // Red dot for close enemies
	radarDotMedium  *ebiten.Image // Orange dot for medium distance
	radarDotFar     *ebiten.Image // Yellow dot for far enemies
	radarDotAlly    *ebiten.Image // Green dot for party-controlled allies
	radarDotNeutral *ebiten.Image // Blue dot for non-hostile ambient actors
	// Radius-dependent static frame layers, independent of the minimap world.
	compassFrameBackground *ebiten.Image
	compassFrameOutline    *ebiten.Image
	compassFrameRadius     int
	compassMapMask         *ebiten.Image

	// Compass minimap tile-layer cache: the ~80 static tile visuals only change
	// when the player crosses a tile boundary (or the world swaps), so they're
	// baked into one image and blitted per frame instead of redrawing their
	// floor backgrounds and environment thumbnails every frame.
	compassTileLayer   *ebiten.Image
	compassCacheTileX  int
	compassCacheTileY  int
	compassCacheWorld  *world.World3D
	partyCooldownState map[*character.MMCharacter]partyCooldownVisualState
}

// NewUISystem creates a new UI system
func NewUISystem(game *MMGame) *UISystem {
	ui := &UISystem{
		game:               game,
		hubInteractionChar: -1,
		atlas:              worldAtlas{greyIcons: uiColorBake{cm: &atlasGreyInk}},
		hudIconSilhouettes: uiColorBake{cm: &hudIconWhite},
	}
	ui.initRadarDots()
	return ui
}

// initRadarDots creates cached circle images for wizard eye radar dots
func (ui *UISystem) initRadarDots() {
	dotSize := 6
	// Create close enemy dot (red)
	ui.radarDotClose = ebiten.NewImage(dotSize, dotSize)
	drawCircleToImage(ui.radarDotClose, dotSize, color.RGBA{255, 50, 50, 255})
	// Create medium distance dot (orange)
	ui.radarDotMedium = ebiten.NewImage(dotSize, dotSize)
	drawCircleToImage(ui.radarDotMedium, dotSize, color.RGBA{255, 150, 50, 255})
	// Create far enemy dot (yellow)
	ui.radarDotFar = ebiten.NewImage(dotSize, dotSize)
	drawCircleToImage(ui.radarDotFar, dotSize, color.RGBA{255, 255, 50, 255})
	ui.radarDotAlly = ebiten.NewImage(dotSize, dotSize)
	drawCircleToImage(ui.radarDotAlly, dotSize, color.RGBA{80, 220, 110, 255})
	ui.radarDotNeutral = ebiten.NewImage(dotSize, dotSize)
	drawCircleToImage(ui.radarDotNeutral, dotSize, color.RGBA{80, 160, 255, 255})
}

// drawCircleToImage draws a filled radar dot with a dark one-pixel rim.
func drawCircleToImage(img *ebiten.Image, size int, c color.RGBA) {
	cx := float64(size-1) / 2
	cy := float64(size-1) / 2
	outerR2 := (float64(size) / 2) * (float64(size) / 2)
	innerR := max(0.0, float64(size)/2-1)
	innerR2 := innerR * innerR
	for y := 0; y < size; y++ {
		dy := float64(y) - cy
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			d2 := dx*dx + dy*dy
			switch {
			case d2 <= innerR2:
				img.Set(x, y, c)
			case d2 <= outerR2:
				img.Set(x, y, color.RGBA{6, 8, 12, 245})
			}
		}
	}
}

// Draw renders all UI elements
func (ui *UISystem) Draw(screen *ebiten.Image) {
	uiClippedLabels = uiClippedLabels[:0]
	if !ui.game.mapOverlayOpen {
		ui.atlas.dragging, ui.atlas.pointerReady = false, false
		ui.atlas.terrainChecked = false
	}
	if ui.game.entryMenuMode != EntryMenuStatistics || ui.game.appScreen == AppScreenInGame {
		ui.profileArena = nil
		ui.profileArenaError = ""
		ui.profileExplorationReady = false
		ui.profileExploration = profileExplorationSummary{}
	}
	defer ui.drawScreenBanner(screen)
	ui.beginDisplayedInput()
	defer ui.endDisplayedInput()
	defer ui.drawQuickSlotCard(screen)
	ui.clearQueuedTooltips()

	defer func() { ui.renderedModalSnapshot = ui.topModalSnapshot() }()
	// Draw base game UI elements
	ui.drawGameplayUI(screen)
	ui.drawDebugInfo(screen)
	// A short window has no room beside the debug panel: the story card stays whole.
	ui.drawWatcherCard(screen)

	// Draw Game Over overlay if active
	if ui.game.gameOver {
		ui.drawOverlay(screen, ui.drawGameOverOverlay)
	}

	// Draw overlay interfaces (menus and dialogs)
	// A higher modal may leave the hub/dialog visible as decoration. Suppress
	// its bindings while drawing the lower overlay group.
	if layer := ui.topModalLayer(); layer != modalLayerNone && !isOverlayModalLayer(layer) {
		ui.displayedInput.suspended = true
		ui.drawOverlayInterfaces(screen)
		ui.displayedInput.suspended = false
	} else {
		ui.drawOverlayInterfaces(screen)
	}

	if ui.game.combatLogOpen {
		ui.drawOverlay(screen, ui.drawCombatLogOverlay)
	}

	// Draw Victory overlay if active. The ending plate opens over it and owns
	// the screen until it closes: none of the panel shows around the plate.
	if ui.game.gameVictory && !ui.game.showHighScores && ui.game.storyScreen == nil {
		ui.drawOverlay(screen, ui.drawVictoryOverlay)
	}

	// Draw High Scores overlay if active
	if ui.game.showHighScores {
		ui.drawOverlay(screen, ui.drawHighScoresOverlay)
	}

	// Draw stat distribution popup if open
	if ui.game.statPopupOpen {
		ui.drawOverlay(screen, ui.drawStatDistributionPopup)
	}

	// Draw revival picker (dead/unconscious party member chooser) if open
	if ui.game.revivalPickerOpen {
		ui.drawOverlay(screen, ui.drawRevivalPickerPopup)
	}
	if ui.game.healPickerOpen {
		ui.drawOverlay(screen, ui.drawHealPickerPopup)
	}
	if ui.game.townPortalPickerOpen {
		if ui.game.identifySelecting || ui.game.allySpellSelecting {
			ui.drawTownPortalPickerPopup(screen) // a banner over the layers it picks from
		} else {
			ui.drawOverlay(screen, ui.drawTownPortalPickerPopup)
		}
	}

	// Draw promotion picker (which member becomes Archmage/Lich) if open
	if ui.game.promotionPickerOpen {
		ui.drawOverlay(screen, ui.drawPromotionPickerPopup)
	}

	// Draw tavern roster swap screen if open
	if ui.game.rosterScreenOpen {
		ui.drawOverlay(screen, ui.drawRosterScreen)
	}

	// Draw tavern stash screen if open
	if ui.game.stashScreenOpen {
		ui.drawOverlay(screen, ui.drawStashScreen)
	}
	if ui.game.collectionScreenOpen {
		ui.drawOverlay(screen, ui.drawCollectionScreen)
	}
	if ui.stackSplitPicker.open {
		ui.drawOverlay(screen, ui.drawStackSplitPicker)
	}
	if ui.game.campConfirmOpen {
		ui.drawOverlay(screen, ui.drawCampConfirmation)
	}
	if ui.game.pendingWard != nil {
		ui.drawOverlay(screen, ui.drawWardConfirmation)
	}
	if n := ui.game.activeNotice; n != nil {
		ui.drawOverlay(screen, func(dst *ebiten.Image) {
			ui.drawIllustratedChoice(dst, noticeChoice(n), ui.topModalLayer() == modalLayerNotice, ui.game.dismissNotice)
		})
	}
	if ui.game.campRest != nil {
		ui.drawOverlay(screen, ui.drawCampRest)
	}

	// Draw level-up choice popup if pending
	if ui.game.currentLevelUpChoice() != nil {
		ui.drawOverlay(screen, ui.drawLevelUpChoicePopup)
	}
	// A story event covers every layer below it.
	if ui.game.storyScreen != nil {
		ui.drawOverlay(screen, ui.drawStoryScreen)
	}

	// Full card art: while SHIFT is held over a card (Cards tab, collector,
	// stash) its full art replaces the tooltip, fitted to the screen. Cards
	// without a full_art_<key> sprite simply don't respond.
	if ui.fullArtCardKey != "" && (ebiten.IsKeyPressed(ebiten.KeyShiftLeft) || ebiten.IsKeyPressed(ebiten.KeyShiftRight)) {
		if sprite, ok := ui.game.cardFullArtSprite(ui.fullArtCardKey); ok {
			ui.drawCardFullArtOverlay(screen, sprite)
			return
		}
	}

	ui.drawQueuedTooltips(screen)
	ui.drawIdentifyCursor(screen)
}

// drawOverlay draws a modal layer over everything drawn before it: the pointer
// reads only this layer. The hub is no modal, its party cards stay live.
func (ui *UISystem) drawOverlay(screen *ebiten.Image, draw func(*ebiten.Image)) {
	ui.discardLowerHoverText()
	draw(screen)
}

// discardLowerHoverText ends the lower layers' answer to the pointer: their
// queued tooltips and cut labels.
func (ui *UISystem) discardLowerHoverText() {
	ui.clearQueuedTooltips()
	uiClippedLabels = uiClippedLabels[:0]
}

// clearQueuedTooltips starts a frame with no tooltip queued.
func (ui *UISystem) clearQueuedTooltips() {
	ui.tooltipLines = nil
	ui.tooltipRows = nil
	ui.tooltipColors = nil
	ui.tooltipIcon = ""
	ui.tooltipFloor = 0
	ui.tooltipCompareLines = nil
	ui.tooltipCompareRows = nil
	ui.tooltipCompareColors = nil
	ui.tooltipTitleColor = nil
	ui.tooltipTitleText = nil
	ui.tooltipCompareTitle = nil
	ui.tooltipCompareText = nil
	ui.fullArtCardKey = ""
}

func (ui *UISystem) drawQueuedTooltips(screen *ebiten.Image) {
	ui.offerClippedLabelTooltip()
	// Drawn last, above every layer. What is queued here belongs to the top
	// layer: drawOverlay dropped the rest.
	if ui.tooltipLines != nil {
		if b := uiBounds(screen); ui.tooltipFloor > 0 && ui.tooltipFloor < b.Max.Y {
			// Measured, wrapped and drawn in the room above the floor.
			screen = uiClip(screen, image.Rect(b.Min.X, b.Min.Y, b.Max.X, ui.tooltipFloor))
		}
		screenW := uiBounds(screen).Dx()
		screenH := uiBounds(screen).Dy()
		if ui.tooltipCompareLines == nil {
			w, h := ui.mainTooltipSize(tooltipColumnWidth(screenW, 1), screenH)
			r := positionTooltipBox(ui.tooltipX, ui.tooltipY, w, h, screenW, screenH)
			ui.drawMainTooltip(screen, r.x, r.y, w)
		} else {
			// Measure the pair together. A long card may borrow width from
			// its comparison; drawing uses those exact same column limits.
			gap := tooltipCompareGap
			pair := ui.queuedTooltipPairLayout(screenW, screenH)
			h := max(pair.mainH, pair.compareH)
			y := flipTooltipY(ui.tooltipY, h, screenH)

			mainX, compareX := tooltipPairX(ui.tooltipX, pair.mainW, pair.compareW, gap, screenW)
			ui.drawMainTooltip(screen, mainX, y, pair.mainCap)
			drawCardTooltip(screen, ui.compareTooltipRows(), ui.tooltipCompareColors, ui.tooltipCompareTitle, ui.tooltipCompareText, "", compareX, y, compareX+pair.compareCap, ui.game.sprites)
		}
	}
}
