package game

import (
	"image"
	"image/color"
	"log"
	"math"
	"slices"
	"strings"
	"sync"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/colorm"
)

// coloredTextSegment is a piece of a line drawn in its own color.
type coloredTextSegment struct {
	text  string
	color color.Color
}

var missingTooltipIcons = make(map[string]bool)

// The glyphs, metallic body and one-unit outline are shared by all labels.
// Only the outline colour changes on a blue button face. Ink on pale paper has
// neither outline, shadow nor metal: dark letters would run into them.
type uiLabelStyle struct {
	outline color.RGBA
	ink     bool
}

var (
	normalText = uiLabelStyle{outline: color.RGBA{0, 0, 0, 235}}
	buttonText = uiLabelStyle{outline: color.RGBA{3, 22, 68, 255}}
	paperText  = uiLabelStyle{ink: true}
)

// List rows use the button face only while highlighted.
func rowTextStyle(framed bool) uiLabelStyle {
	if framed {
		return buttonText
	}
	return normalText
}

// drawColoredTextSegments draws a line piece by piece, each in its color.
func drawColoredTextSegments(screen *ebiten.Image, x, y int, segments []coloredTextSegment) {
	normalText.segments(screen, x, y, segments)
}

func (style uiLabelStyle) segments(screen *ebiten.Image, x, y int, segments []coloredTextSegment) {
	curX := x
	for _, seg := range segments {
		if strings.TrimSpace(seg.text) != "" {
			style.draw(screen, seg.text, curX, y, seg.color)
		}
		curX += uiTextWidth(seg.text)
	}
}

// coloredTextWidth is the width drawColoredTextSegments draws segments in.
func coloredTextWidth(segments []coloredTextSegment) int {
	w := 0
	for _, seg := range segments {
		w += uiTextWidth(seg.text)
	}
	return w
}

// drawScaledTextSegments is drawColoredTextSegments in heading text at
// scale, the pen starting at (x, y), the top of the line, on whole pixels.
func drawScaledTextSegments(screen *ebiten.Image, segments []coloredTextSegment, x, y, scale int) {
	normalText.scaledSegments(screen, segments, x, y, scale)
}

func (style uiLabelStyle) scaledSegments(screen *ebiten.Image, segments []coloredTextSegment, x, y, scale int) {
	ox, oy := uiLabelOrigin(activeUIFont())
	for _, seg := range segments {
		if strings.TrimSpace(seg.text) != "" {
			img := style.imageIn(activeUIFont(), seg.text, seg.color)
			b := img.Bounds()
			uiDrawImageScaled(screen, img, float64(x-ox*scale), float64(y-oy*scale), float64(b.Dx()*scale), float64(b.Dy()*scale), &ebiten.DrawImageOptions{})
		}
		x += uiTextWidth(seg.text) * scale
	}
}

// drawRowHeading draws text at scale midway in row, as uiRowTextY places an
// ordinary label.
func drawRowHeading(screen *ebiten.Image, text string, row layoutRect, scale int, ink color.Color) {
	drawScaledTextSegments(screen, []coloredTextSegment{{text, ink}}, row.x+(row.w-uiTextWidth(text)*scale)/2, activeUIFont().scaledRowTextY(row, scale), scale)
}

func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// partyPortraitLayout returns the responsive four-card HUD strip. Card slots
// span the viewport, while the card and portrait keep their logical height.
func partyPortraitLayout(g *MMGame) (portraitWidth, portraitHeight, baseLeft, startY int) {
	screenWidth := g.config.GetScreenWidth()
	screenHeight := g.config.GetScreenHeight()
	portraitWidth = max(1, screenWidth/4)
	portraitHeight = partyHUDHeight()
	baseLeft = (g.config.GetScreenWidth() - portraitWidth*4) / 2
	startY = screenHeight - portraitHeight
	return
}

const (
	partyCardPanelNativeWidth  = 256
	partyCardPanelNativeHeight = 100
	// partyCardFrameReserve is the gutter around each panel: the state band, a
	// 1px gap, and the selection band reaching the slot edge.
	partyCardFrameReserve  = partySelectionBandGap + partyFrameBand - 1
	partyHUDWorldClearance = 2
)

func partyHUDHeight() int {
	return partyCardPanelNativeHeight + partyCardFrameReserve*2
}

// gameplayViewportBottomWithPartyHUD is the pure screen-size form of the HUD
// boundary. Layout probes use it without constructing a game, while runtime
// code additionally accounts for the HUD visibility toggle below.
func gameplayViewportBottomWithPartyHUD(screenHeight int) int {
	return max(0, screenHeight-partyHUDHeight()-partyHUDWorldClearance)
}

// gameplayViewportBottom is the shared boundary between the 3D view and the
// party HUD. World renderers and HUD renderers must use this boundary so
// window-size changes cannot make mobs sink behind the cards.
func gameplayViewportBottom(g *MMGame) int {
	if g == nil {
		return 0
	}
	if !g.showPartyStats {
		return g.config.GetScreenHeight()
	}
	return gameplayViewportBottomWithPartyHUD(g.config.GetScreenHeight())
}

// partyCardPanelRect reserves an outer gutter for selection and cooldown
// frames. Nothing belonging to the painted card is drawn in that gutter.
func partyCardPanelRect(slotX, slotY, slotW, slotH int) (x, y, w, h int) {
	x = slotX + partyCardFrameReserve
	y = slotY + partyCardFrameReserve
	w = max(1, slotW-partyCardFrameReserve*2)
	h = min(partyCardPanelNativeHeight, max(1, slotH-partyCardFrameReserve*2))
	return
}

// A shop's price line is a whole text line under its icon, in every priced
// grid. Merchant counters keep two lines and a pitch of their own
// (merchantRowPitch).
const (
	iconPriceGap    = 5 // clears the slot trim, its corner stars and a selection frame
	iconPriceH      = uiTextCharHeight
	iconPriceRowGap = 10 // a one-line price to the next row's frame
	iconPriceAir    = 2  // kept free between neighbouring price lines
	// iconPriceRowH is what a one-line price adds to a row of icons.
	iconPriceRowH = iconPriceGap + iconPriceH + iconPriceRowGap
)

// iconPriceRect is the price line of one icon: centred under it and boxW
// wide, which is the grid's column pitch less iconPriceAir.
func iconPriceRect(x, y, icon, boxW int) layoutRect {
	return layoutRect{x - (boxW-icon)/2, y + icon + iconPriceGap, boxW, iconPriceH}
}

// Merchant buy/sell grid geometry. Two side-by-side icon grids (buy left, sell
// right), each merchantGridColsxmerchantGridRows, mirroring the inventory grid.
const (
	merchantGridCols   = 4
	merchantGridRows   = 3
	merchantPageSize   = merchantGridCols * merchantGridRows
	merchantIconSize   = 46
	merchantIconGapX   = 20 // room for "no value" in the widest font
	merchantPriceLines = 2  // a price in two currencies takes the second one
	merchantRowPitch   = merchantIconSize + iconPriceGap + merchantPriceLines*iconPriceH + iconPriceGap
	merchantPriceBoxW  = merchantIconSize + merchantIconGapX - iconPriceAir
	merchantGridW      = merchantGridCols*merchantIconSize + (merchantGridCols-1)*merchantIconGapX
	merchantGridInset  = 40 // dialog edge to either grid
)

// merchantGridLayout returns the two grid origins, the grid top, and the pager
// row Y. Single source for both the renderer and the click handler so cell rects
// never drift from drawn pixels.
func merchantGridLayout(dialogX, dialogY int) (leftX, rightX, gridTop, pagerY int) {
	leftX = dialogX + merchantGridInset
	rightX = dialogX + npcDialogWidth - merchantGridInset - merchantGridW
	// Reserve separate bands for the greeting, headings and category filters.
	gridTop = dialogY + 218
	pagerY = gridTop + merchantGridRows*merchantRowPitch + 2
	return
}

// merchantCellRect returns the icon rect for slot (0..merchantPageSize-1) in a
// grid based at baseX/gridTop.
func merchantCellRect(baseX, gridTop, slot int) (x, y, w, h int) {
	col, row := slot%merchantGridCols, slot/merchantGridCols
	x = baseX + col*(merchantIconSize+merchantIconGapX)
	y = gridTop + row*merchantRowPitch
	return x, y, merchantIconSize, merchantIconSize
}

// pageCount returns the number of pages needed for n items at pageSize per page
// (minimum 1, so an empty list still has a valid page 0).
func pageCount(n, pageSize int) int {
	p := (n + pageSize - 1) / pageSize
	if p < 1 {
		p = 1
	}
	return p
}

// clampPage keeps *page within [0, total-1] - call every frame so a page stays
// valid when its backing list shrinks (item bought/sold/equipped) underneath it.
func clampPage(page *int, total int) {
	if *page >= total {
		*page = total - 1
	}
	if *page < 0 {
		*page = 0
	}
}

// modalLayerID identifies the top input-owning layer. A bool cannot distinguish
// close, open, sibling replacement, or a parent/child transition.
type modalLayerID uint8

const (
	modalLayerNone modalLayerID = iota
	modalLayerGameOver
	modalLayerMainMenu
	modalLayerSaveRename
	modalLayerDialog
	modalLayerQuestOffer
	modalLayerSkillTrainer
	modalLayerLesson
	modalLayerTrinketSale
	modalLayerMap
	modalLayerCombatLog
	modalLayerVictory
	modalLayerHighScores
	modalLayerStat
	modalLayerRevival
	modalLayerHeal
	modalLayerTownPortal
	modalLayerPromotion
	modalLayerRoster
	modalLayerStash
	modalLayerCollection
	modalLayerStackSplit
	modalLayerWard
	modalLayerNotice
	modalLayerCamp
	modalLayerCampRest
	modalLayerLevelChoice
	modalLayerStory
	modalLayerCount
)

// pausesWorld answers, per layer, whether the world clock stops while this layer
// is on top. Derived from the ONE ladder rather than kept as a second list of
// flags: that second list is how the victory screen ended up running the world
// (monsters, day/night, cooldowns) behind a full-screen summary for as long as
// the player looked at it. Every layer stops it, a conversation too: no
// monster reaches a party that talks.
func (id modalLayerID) pausesWorld() bool { return id != modalLayerNone }

// coversScene answers whether the layer hides the scene, so its news, play time
// and camera stop with the world. The default is COVER; the exceptions are the
// conversation layers, under which a quest turn-in still banners.
func (id modalLayerID) coversScene() bool {
	switch id {
	case modalLayerNone, modalLayerDialog, modalLayerSkillTrainer, modalLayerLesson, modalLayerQuestOffer, modalLayerTrinketSale:
		return false
	}
	return true
}

// topModalLayerFor is the single source of truth for modal identity and visual
// priority. Cases are ordered from the last-drawn (topmost) layer downward.
// stackSplitOpen is passed explicitly because that transient picker belongs to
// UISystem while every other modal flag belongs to MMGame.
func topModalLayerFor(g *MMGame, stackSplitOpen bool) modalLayerID {
	if g == nil {
		return modalLayerNone
	}
	switch {
	case g.storyScreen != nil:
		return modalLayerStory
	case g.currentLevelUpChoice() != nil:
		return modalLayerLevelChoice
	case g.campRest != nil:
		return modalLayerCampRest
	case g.activeNotice != nil:
		return modalLayerNotice
	case g.pendingWard != nil:
		return modalLayerWard
	case g.campConfirmOpen:
		return modalLayerCamp
	case stackSplitOpen:
		return modalLayerStackSplit
	case g.stashScreenOpen:
		return modalLayerStash
	case g.collectionScreenOpen:
		return modalLayerCollection
	case g.rosterScreenOpen:
		return modalLayerRoster
	case g.promotionPickerOpen:
		return modalLayerPromotion
	case g.townPortalPickerOpen:
		return modalLayerTownPortal
	case g.healPickerOpen:
		return modalLayerHeal
	case g.revivalPickerOpen:
		return modalLayerRevival
	case g.statPopupOpen:
		return modalLayerStat
	case g.showHighScores:
		return modalLayerHighScores
	case g.gameVictory:
		return modalLayerVictory
	case g.combatLogOpen:
		return modalLayerCombatLog
	case g.mapOverlayOpen:
		return modalLayerMap
	case g.dialogActive && g.pendingQuestOffer != nil:
		return modalLayerQuestOffer
	case g.dialogActive && g.pendingLesson != nil:
		return modalLayerLesson
	case g.dialogActive && g.trinketSaleOpen:
		return modalLayerTrinketSale
	case g.dialogActive && g.skillTrainerPopup:
		return modalLayerSkillTrainer
	case g.dialogActive:
		return modalLayerDialog
	case g.mainMenuOpen && g.saveRenameOpen:
		return modalLayerSaveRename
	case g.mainMenuOpen:
		return modalLayerMainMenu
	case g.gameOver:
		return modalLayerGameOver
	default:
		return modalLayerNone
	}
}

func (ui *UISystem) topModalLayer() modalLayerID {
	if ui == nil {
		return modalLayerNone
	}
	return topModalLayerFor(ui.game, ui.stackSplitPicker.open)
}

// modalLayerSnapshot is the complete identity of the modal frame the player
// actually saw. The layer alone is insufficient: changing Main -> Load, a save
// page, or a dialog branch replaces clickable content without changing layer.
// Keep the value comparable so the Update/Draw barrier remains allocation-free.
type modalLayerSnapshot struct {
	layer   modalLayerID
	state   [14]int
	stateID uint64
	// contentRev is the explicit revision for modal-content mutations the
	// derived fields below cannot see (a stash cell-to-cell move keeps every
	// count and the gold unchanged). Bumped via bumpModalContentRev.
	contentRev uint64
	// Derived party-content identity, set for every open layer: any transaction
	// a modal displays (buy, sell, teach, train, hire, deposit) moves at least
	// one of these, so new mutation paths are covered without a manual bump.
	// partyRev backs the counts up for length-neutral mutations (a purchase
	// merged into an existing stack, a partial stack drain, a bench swap).
	gold        int
	arenaPoints int
	bagLen      int
	partyLen    int
	reserveLen  int
	partyRev    uint64
	notice      *config.MapNotice
	dialogNPC   *character.NPC
	dialogNode  *character.NPCDialogueChoice
	levelChoice *levelUpChoiceRequest
}

// bumpModalContentRev marks a modal-content mutation that the snapshot's
// derived fields cannot detect. While a modal is open this arms the redraw
// barrier for one frame, so the next Update cannot act on the stale image.
func (g *MMGame) bumpModalContentRev() {
	if g != nil {
		g.modalContentRev++
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// topModalSnapshot adds the visible sub-state of the top layer to its identity.
// Selection and page fields are included when they alter what the next click
// would mean; cosmetic animation state deliberately stays out of the snapshot.
func (ui *UISystem) topModalSnapshot() modalLayerSnapshot {
	if ui == nil || ui.game == nil {
		return modalLayerSnapshot{}
	}
	g := ui.game
	s := modalLayerSnapshot{layer: ui.topModalLayer()}
	if s.layer != modalLayerNone {
		// Content identity for every open layer. Restricted to open modals so a
		// world-side mutation (loot pickup) never stalls world Updates.
		s.contentRev = g.modalContentRev
		if g.party != nil {
			s.gold = g.party.Gold
			s.arenaPoints = g.party.ArenaPoints
			s.bagLen = len(g.party.Inventory)
			s.partyLen = len(g.party.Members)
			s.reserveLen = len(g.party.Reserve)
			s.partyRev = g.party.ContentRevision()
		}
	}
	switch s.layer {
	case modalLayerNotice:
		s.notice = g.activeNotice
	case modalLayerWard:
		s.dialogNPC = g.pendingWard
	case modalLayerQuestOffer:
		s.dialogNPC = g.dialogNPC
		s.dialogNode = g.pendingQuestOffer.row
	case modalLayerLesson:
		s.dialogNPC = g.dialogNPC
		s.dialogNode = g.pendingLesson
	case modalLayerTrinketSale:
		s.dialogNPC = g.dialogNPC
		s.state[0] = g.trinketSalePage
	case modalLayerMainMenu:
		s.state[0] = int(g.mainMenuMode)
		s.state[1] = g.mainMenuSelection
		s.state[2] = g.slotSelection
		s.state[3] = g.savePage
	case modalLayerSaveRename:
		s.state[0] = int(g.mainMenuMode)
		s.state[1] = g.saveRenameSlot
	case modalLayerDialog, modalLayerSkillTrainer:
		s.dialogNPC = g.dialogNPC
		s.dialogNode = g.currentDialogNode()
		s.state[0] = g.dialogTab
		s.state[1] = g.selectedChoice
		s.state[2] = g.selectedCharIdx
		s.state[3] = g.dialogSelectedSpell
		s.state[4] = g.skillTrainerPage
		s.state[5] = g.merchantBuyPage
		s.state[6] = g.merchantSellPage
		s.state[7] = g.spellTraderPage
		s.state[8] = g.cardCollectorInvPage
		// The tavern embeds the stash and roster managers in its tabs; their
		// visible sub-state must be part of the dialog's identity too.
		s.state[9] = g.stashInvPage
		s.state[10] = g.rosterSelectedActive
		s.state[11] = g.merchantBuyCategory
		s.state[12] = g.merchantSellCategory
		s.state[13] = int(g.speech.phase)
	case modalLayerVictory:
		s.state[0] = boolInt(g.victoryScoreSaved)
		s.state[1] = boolInt(g.victoryPanelUp())
	case modalLayerStat:
		s.state[0] = g.statPopupCharIdx
	case modalLayerTownPortal:
		s.state[0] = g.townPortalScroll // scrolling moves which row is under a click
	case modalLayerRevival:
		s.state[0] = g.revivalPickerItemIdx
	case modalLayerHeal:
		s.state[0] = g.healPickerItemIdx
	case modalLayerPromotion:
		s.state[0] = int(g.promotionPickerKind)
		s.state[1] = g.promotionPickerItemIdx
	case modalLayerRoster:
		s.state[0] = g.rosterSelectedActive
	case modalLayerStash:
		s.state[0] = g.stashInvPage
	case modalLayerCollection:
		s.state[0] = g.collectionTab
		s.state[1] = g.collectionScroll
		s.state[2] = g.collectionSpread
		s.state[3] = g.collectionBagPage
	case modalLayerStackSplit:
		s.state[0] = int(ui.stackSplitPicker.source)
		s.state[1] = ui.stackSplitPicker.from
		s.state[2] = ui.stackSplitPicker.quantity
		s.stateID = ui.stackSplitPicker.id
	case modalLayerStory:
		// A press reveals the page or turns it: a click drawn before the reveal
		// must not turn the page the reveal just showed.
		if st := g.storyScreen; st != nil {
			s.state[0] = st.page
			s.state[1] = slices.IndexFunc(globalStoryEvents, func(e StoryEventDef) bool { return e.ID == st.event.ID })
			s.state[2] = boolInt(st.textShown(g.storyTiming()))
		}
	case modalLayerCampRest:
		// The same for the words over the camp scene: a press reveals a voice
		// or reads it.
		if c := g.campRest; c != nil {
			s.state[0] = boolInt(c.wordsUp(g.storyTiming()))
			s.state[1] = c.voice
		}
	case modalLayerLevelChoice:
		s.levelChoice = g.currentLevelUpChoice()
		if s.levelChoice != nil {
			s.state[0] = g.levelUpChoiceIdx
			s.state[1] = s.levelChoice.selection
			s.state[2] = s.levelChoice.selectedCount()
		}
	}
	return s
}

func isOverlayModalLayer(layer modalLayerID) bool {
	switch layer {
	case modalLayerMainMenu, modalLayerSaveRename, modalLayerDialog, modalLayerSkillTrainer, modalLayerLesson, modalLayerTrinketSale, modalLayerQuestOffer, modalLayerMap:
		return true
	default:
		return false
	}
}

// dropQueuedClicks ends a click batch at the Update boundary or when its layer
// changes mid-dispatch. Double-click history and held gestures are separate.
func (ui *UISystem) dropQueuedClicks() {
	if ui == nil || ui.game == nil {
		return
	}
	ui.game.mouseLeftClicks = ui.game.mouseLeftClicks[:0]
	ui.game.mouseRightClicks = ui.game.mouseRightClicks[:0]
}

// modalRedrawBarrierActive covers every Update between an input-screen/modal
// change and its presentation. Top-level screens and their submenus must obey
// the same barrier as in-game modals, including raw press/release handlers.
func (ui *UISystem) modalRedrawBarrierActive() bool {
	if ui == nil || ui.displayedInput.building || ui.game == nil {
		return false
	}
	if ui.displayedInput.ready && ui.displayedInput.identity.screen != ui.inputScreenIdentity() {
		return true
	}
	return ui.game.appScreen == AppScreenInGame && ui.renderedModalSnapshot != ui.topModalSnapshot()
}

// modalLayerOwnsInput is the lower-layer gate shared by the HUD and character
// hub. It includes both a currently open modal and the one-frame redraw barrier.
func (ui *UISystem) modalLayerOwnsInput() bool {
	return ui != nil && ((!ui.displayedInput.building && ui.renderedModalSnapshot.layer != modalLayerNone) || ui.topModalLayer() != modalLayerNone)
}

func drawFilledRect(dst *ebiten.Image, x, y, w, h int, clr color.Color) {
	if w <= 0 || h <= 0 {
		return
	}
	uiFillRect(dst, float32(x), float32(y), float32(w), float32(h), clr, false)
}

func drawImageScaled(dst, src *ebiten.Image, x, y, w, h int) {
	uiDrawImageScaled(dst, src, float64(x), float64(y), float64(w), float64(h), nil)
}

// fittedRect is the largest rect of size's proportions inside box, centred.
func fittedRect(box layoutRect, size image.Point) layoutRect {
	k := min(float64(box.w)/float64(size.X), float64(box.h)/float64(size.Y))
	w, h := int(math.Round(float64(size.X)*k)), int(math.Round(float64(size.Y)*k))
	return layoutRect{box.x + (box.w-w)/2, box.y + (box.h-h)/2, w, h}
}

// drawImageFitted draws img whole, as large as box allows, in its middle.
func drawImageFitted(dst, img *ebiten.Image, box layoutRect) {
	r := fittedRect(box, img.Bounds().Size())
	drawImageScaled(dst, img, r.x, r.y, r.w, r.h)
}

func (ui *UISystem) drawInterfaceIcon(screen *ebiten.Image, name string, x, y, w, h int) {
	drawContentIcon(screen, ui.contentIcon(name), layoutRect{x, y, w, h}, nil)
}

func drawContentIcon(screen *ebiten.Image, icon graphics.IconLayers, box layoutRect, style *ebiten.DrawImageOptions) {
	s := uiScaleOf(screen)
	icon.Draw(screen, float64(box.x)*s, float64(box.y)*s, float64(box.w)*s, float64(box.h)*s, style)
}

// drawPopupCloseButton renders the shared close-X and registers its Update
// action. canClick=false leaves the visual present without consuming input.
func (ui *UISystem) drawPopupCloseButton(screen *ebiten.Image, x, y, size int, canClick bool, onClick func()) {
	ui.drawCloseButtonVisual(screen, x, y, size, size)
	ui.onClick(layoutRect{x, y, size, size}, canClick, onClick)
}

// Close buttons share ONE look: grey at rest, red under the cursor. Red at rest
// reads as "already pressed" (the map overlay used to paint the hover colour
// permanently), and three hand-rolled variants had drifted apart.
func (ui *UISystem) drawCloseButtonVisual(screen *ebiten.Image, x, y, w, h int) {
	mouseX, mouseY := uiCursorPosition()
	hover := isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h)
	col := color.RGBA{193, 161, 99, 255}
	if hover {
		col = color.RGBA{255, 226, 160, 255}
		drawFilledRect(screen, x+2, y+2, w-4, h-4, color.RGBA{80, 49, 26, 170})
	}
	inset := max(5, min(w, h)/4)
	uiStrokeLine(screen, float32(x+inset), float32(y+inset), float32(x+w-inset), float32(y+h-inset), 2, col, true)
	uiStrokeLine(screen, float32(x+w-inset), float32(y+inset), float32(x+inset), float32(y+h-inset), 2, col, true)
}

// Nine-slice preserves square corners even when a destination is smaller than
// two corners. Shrink all corners uniformly; never stretch the whole frame.
func planNineSlice(srcW, srcH, w, h, slice, corner int) []frameOp {
	if srcW <= 0 || srcH <= 0 || w <= 0 || h <= 0 || slice <= 0 || corner <= 0 {
		return nil
	}
	slice = min(slice, (min(srcW, srcH)-1)/2)
	if slice <= 0 {
		return []frameOp{{0, 0, srcW, srcH, 0, 0, w, h}}
	}
	corner = min(corner, min(w, h)/2)
	sx := [4]int{0, slice, srcW - slice, srcW}
	sy := [4]int{0, slice, srcH - slice, srcH}
	dx := [4]int{0, corner, w - corner, w}
	dy := [4]int{0, corner, h - corner, h}
	ops := make([]frameOp, 0, 9)
	for row := range 3 {
		for col := range 3 {
			if dx[col+1] == dx[col] || dy[row+1] == dy[row] {
				continue
			}
			ops = append(ops, frameOp{sx[col], sy[row], sx[col+1] - sx[col], sy[row+1] - sy[row], dx[col], dy[row], dx[col+1] - dx[col], dy[row+1] - dy[row]})
		}
	}
	return ops
}

func drawNineSliceScaled(dst, src *ebiten.Image, x, y, w, h, slice, corner int) {
	if dst == nil || src == nil {
		return
	}
	b := src.Bounds()
	for _, op := range planNineSlice(b.Dx(), b.Dy(), w, h, slice, corner) {
		part := src.RecyclableSubImage(image.Rect(b.Min.X+op.sx, b.Min.Y+op.sy, b.Min.X+op.sx+op.sw, b.Min.Y+op.sy+op.sh))
		drawImageScaled(dst, part, x+op.dx, y+op.dy, op.dw, op.dh)
		part.Recycle()
	}
}

// SOFT GLOW - the halo that bleeds outward from a box with a quadratic falloff,
// used for "look here" cues (a selected hero card, a portrait badge with an
// unspent point). ONE generator: the falloff, the rounded corners and the cache
// live here, callers pass their box, reach and tint.
//
// It is a cached IMAGE, not a stack of vector fills: per-pixel falloff is what
// makes it read as a glow instead of a frame, and drawing an image also lets a
// caller fade it with ColorScale (premultiplied-safe, unlike a tinted fill).
type softGlowKey struct {
	w, h, spread int
	tint         color.RGBA
	peak         uint8
}

// The cache is guarded: it is a package-level map and the glow it serves is
// requested from draw paths that the debug harnesses drive off more than one
// goroutine (this lock came with the hero-card glow this generator absorbed).
// Capped the same way as outlinedLabelCache, and for the same reason: the key
// carries the WIDGET SIZE, so every window resize mints fresh entries (hero
// cards size from the layout) and an unbounded map would hold a full-size glow
// texture per size for the life of the process.
const softGlowCacheMax = 64

var (
	softGlowMu        sync.Mutex
	softGlowCache     = map[softGlowKey]*ebiten.Image{}
	softGlowCachePrev = map[softGlowKey]*ebiten.Image{}
)

// rotateSoftGlowCache retires the older generation once the live one is full.
// Called after EVERY insert - promoting a previous-generation hit is an insert
// too, so a resize sweeping back through old sizes cannot refill past the cap.
// Caller holds softGlowMu.
func rotateSoftGlowCache() {
	if len(softGlowCache) < softGlowCacheMax {
		return
	}
	softGlowCachePrev = softGlowCache
	softGlowCache = make(map[softGlowKey]*ebiten.Image, softGlowCacheMax)
}

func softGlowImage(w, h, spread int, tint color.RGBA, peak uint8) *ebiten.Image {
	if w <= 0 || h <= 0 || spread <= 0 {
		return nil
	}
	key := softGlowKey{w, h, spread, tint, peak}
	softGlowMu.Lock()
	defer softGlowMu.Unlock()
	if cached := softGlowCache[key]; cached != nil {
		return cached
	}
	if cached := softGlowCachePrev[key]; cached != nil {
		softGlowCache[key] = cached
		rotateSoftGlowCache()
		return cached
	}
	img := image.NewNRGBA(image.Rect(0, 0, w+2*spread, h+2*spread))
	for y := 0; y < img.Bounds().Dy(); y++ {
		dy := 0
		if y < spread {
			dy = spread - y
		} else if y >= spread+h {
			dy = y - (spread + h - 1)
		}
		for x := 0; x < img.Bounds().Dx(); x++ {
			dx := 0
			if x < spread {
				dx = spread - x
			} else if x >= spread+w {
				dx = x - (spread + w - 1)
			}
			distance := math.Hypot(float64(dx), float64(dy))
			if distance > float64(spread) {
				continue
			}
			strength := 1 - distance/float64(spread+1)
			alpha := uint8(float64(peak) * strength * strength)
			img.SetNRGBA(x, y, color.NRGBA{R: tint.R, G: tint.G, B: tint.B, A: alpha})
		}
	}
	glow := ebiten.NewImageFromImage(img)
	softGlowCache[key] = glow
	rotateSoftGlowCache()
	return glow
}

// drawSoftGlowAround paints the halo centred on the box, faded by alpha (1 =
// full strength). Draw it BEFORE the thing it highlights.
func drawSoftGlowAround(screen *ebiten.Image, x, y, w, h, spread int, tint color.RGBA, peak uint8, alpha float64) {
	if alpha <= 0 {
		return
	}
	glow := softGlowImage(w, h, spread, tint, peak)
	if glow == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(x-spread), float64(y-spread))
	if alpha < 1 {
		op.ColorScale.ScaleAlpha(float32(alpha))
	}
	uiDrawImage(screen, glow, op)
}

// drawRectBorder draws a rectangle border of given thickness and color.
func drawRectBorder(dst *ebiten.Image, x, y, w, h, thickness int, clr color.Color) {
	// Top border
	uiFillRect(dst, float32(x-thickness), float32(y-thickness), float32(w+2*thickness), float32(thickness), clr, false)
	// Bottom border
	uiFillRect(dst, float32(x-thickness), float32(y+h), float32(w+2*thickness), float32(thickness), clr, false)
	// Left border
	uiFillRect(dst, float32(x-thickness), float32(y), float32(thickness), float32(h), clr, false)
	// Right border
	uiFillRect(dst, float32(x+w), float32(y), float32(thickness), float32(h), clr, false)
}

const tooltipCompareGap = 8
const tooltipScreenMargin = 8
const tooltipIconSize = 128
const tooltipIconGap = 8

// drawTooltip draws a tooltip with the given text lines at the specified
// position. Lines that don't fit between the tooltip's x position and the
// right screen edge are word-wrapped onto multiple rows; the colors slice
// (if provided) is expanded so each wrapped row keeps its original color.
// flipTooltipY keeps a tooltip box on screen vertically. y arrives as
// cursorY+8 (below the cursor); if a box of bgHeight would run off the bottom,
// flip it ABOVE the cursor, clamping to the top if it's taller than that space
// too. The caller resolves this ONCE for side-by-side cards (main + compare)
// so they share a top edge instead of flipping independently.
func flipTooltipY(y, bgHeight, screenH int) int {
	if y+bgHeight > screenH-tooltipScreenMargin {
		y = y - bgHeight - 16 // y-8 = cursor, then an 8px gap above it
	}
	return tooltipAxisPosition(y, bgHeight, screenH)
}

// maxRight bounds word-wrapping: lines wrap to fit between x and maxRight. Callers
// pass the screen width for a lone tooltip, or a tighter column edge so two
// side-by-side cards (item + its comparison) each wrap within their own column.
func (ui *UISystem) drawTooltip(screen *ebiten.Image, lines []string, colors []color.Color, titlePlate, titleText color.Color, iconName string, x, y, maxRight int) {
	ui.drawCardTooltip(screen, character.PlainCardRows(lines), colors, titlePlate, titleText, iconName, x, y, maxRight)
}

func (ui *UISystem) drawCardTooltip(screen *ebiten.Image, rows character.CardRows, colors []color.Color, titlePlate, titleText color.Color, iconName string, x, y, maxRight int) {
	hasIcon := iconName != "" && ui.game.sprites != nil
	layout := drawnCardTooltip(rows, hasIcon, maxRight-x, uiBounds(screen).Dy())
	ui.drawTooltipLayout(screen, rows, colors, titlePlate, titleText, iconName, x, max(0, y), layout)
}

// metalPlateBase returns the nameplate's base color: a darkened metal of the
// same hue as the rarity text (so the bright text reads on it). Common's white
// becomes mid-grey, so common/uncommon plates look like steel, not flat white.
func metalPlateBase(c color.Color) color.RGBA {
	r, g, b, _ := c.RGBA()
	return color.RGBA{uint8(r >> 9), uint8(g >> 9), uint8(b >> 9), 255} // 8-bit value x 0.5
}

// drawMetalPlate fills a rect with the same vertical brushed-metal gradient the
// rarity text uses (bright top -> dark bottom), giving a metallic nameplate band.
func drawMetalPlate(screen *ebiten.Image, x, y, w, h int, base color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	const band = 2
	for sy := 0; sy < h; sy += band {
		sh := band
		if sy+sh > h {
			sh = h - sy
		}
		drawFilledRect(screen, x, y+sy, w, sh, metalShade(base, (float64(sy)+float64(sh)/2)/float64(h)))
	}
}

func tooltipTextOffset(hasIcon bool) int {
	if hasIcon {
		return tooltipIconSize + tooltipIconGap
	}
	return 0
}

func tooltipBoxSizeForScreen(lines []string, colors []color.Color, hasIcon bool, x, screenW, screenH int) (int, int) {
	layout := layoutTooltip(lines, hasIcon, screenW-x, screenH)
	return layout.w, layout.h
}

// Measure before positioning, as for comparison cards. Wrapping at the cursor
// first can force the minimum text column beyond the right edge.
func singleTooltipLayout(lines []string, colors []color.Color, hasIcon bool, x, y, screenW, screenH int) layoutRect {
	w, h := tooltipBoxSizeForScreen(lines, colors, hasIcon, 0, tooltipColumnWidth(screenW, 1), screenH)
	return positionTooltipBox(x, y, w, h, screenW, screenH)
}

func tooltipColumnWidth(screenW, columns int) int {
	return (screenW - 2*tooltipScreenMargin - (columns-1)*tooltipCompareGap) / columns
}

func positionTooltipBox(x, y, w, h, screenW, screenH int) layoutRect {
	x = tooltipAxisPosition(x, w, screenW)
	y = flipTooltipY(y, h, screenH)
	return layoutRect{x, y, w, h}
}

func tooltipAxisPosition(position, span, screenSpan int) int {
	return max(tooltipScreenMargin, min(position, screenSpan-tooltipScreenMargin-span))
}

// tooltipPairX positions two side-by-side hover cards (main + comparison) near
// cursorX, shifting the pair left so it stays within screenW. The comparison sits
// flush to the right of the main (compareX = mainX + mainW + gap), so the two
// columns can never overlap - unlike the old "place compare by its unwrapped width
// then clamp to the screen edge", which buried the main under a very wide compare.
func tooltipPairX(cursorX, mainW, compareW, gap, screenW int) (mainX, compareX int) {
	mainX = tooltipAxisPosition(cursorX, mainW+gap+compareW, screenW)
	return mainX, mainX + mainW + gap
}

func (ui *UISystem) queueTooltip(lines []string, x, y int) {
	ui.queueCardTooltip(character.PlainCardRows(lines), nil, nil, nil, "", x, y)
}

func (ui *UISystem) queueCardTooltip(rows character.CardRows, colors []color.Color, plate, title color.Color, icon string, x, y int) {
	if len(rows) == 0 {
		return
	}
	ui.tooltipRows = rows
	ui.tooltipLines = rows.Lines()
	ui.tooltipColors = colors
	ui.tooltipTitleColor = plate
	ui.tooltipTitleText = title
	ui.tooltipIcon = ui.validTooltipIcon(icon)
	ui.tooltipX, ui.tooltipY = x, y
	ui.tooltipFloor = 0
}

// drawWrappedTextWithOverflow draws wrapped copy into area (clipped to
// maxLines) and, when anything had to be cut, offers the WHOLE text on hover.
// Every panel showing authored NPC copy should use this instead of the bare
// drawWrappedUIText, so a long greeting is never silently swallowed by a
// fixed-height box.
func (ui *UISystem) drawWrappedTextWithOverflow(screen *ebiten.Image, text string, area layoutRect, maxLines, lineHeight int) {
	normalText.wrapped(ui, screen, text, area, maxLines, lineHeight)
}

// drawDialogGreeting wraps an NPC's greeting into its box.
func (ui *UISystem) drawDialogGreeting(screen *ebiten.Image, greeting string, box layoutRect) {
	ui.drawWrappedTextWithOverflow(screen, greeting, box, box.h/dialogueLineHeight, dialogueLineHeight)
}

func (style uiLabelStyle) wrapped(ui *UISystem, screen *ebiten.Image, text string, area layoutRect, maxLines, lineHeight int) {
	full := wrapUIText(text, area.w)
	shown := truncateWrappedLines(full, maxLines, area.w)
	for i, line := range shown {
		style.draw(screen, line, area.x, area.y+i*lineHeight, color.White)
	}
	rows := len(shown)
	if rows < 1 {
		rows = 1
	}
	ui.offerClippedTextTooltip(full, len(full) > len(shown), area.x, area.y, area.w, rows*lineHeight)
}

// offerClippedTextTooltip is THE mechanism for "the box was too small": any
// panel that had to truncate authored copy passes the full wrapped text and
// the rect it drew the clipped version in, and hovering that rect pops the
// whole thing as a tooltip. No-op when nothing was cut.
func (ui *UISystem) offerClippedTextTooltip(fullLines []string, clipped bool, x, y, w, h int) {
	if !clipped || len(fullLines) == 0 || w <= 0 || h <= 0 {
		return
	}
	mouseX, mouseY := pointerPosition()
	if !isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
		return
	}
	ui.queueTooltip(fullLines, mouseX+12, mouseY+8)
}

func (ui *UISystem) validTooltipIcon(icon string) string {
	if icon == "" || ui == nil || ui.game == nil || ui.game.sprites == nil {
		return ""
	}
	if ui.game.sprites.HasSprite(icon) {
		return icon
	}
	if !missingTooltipIcons[icon] {
		missingTooltipIcons[icon] = true
		log.Printf("[UI] Missing tooltip icon sprite: %s", icon)
	}
	return ""
}

func (ui *UISystem) queueCardComparison(rows character.CardRows, colors []color.Color, plate, title color.Color) {
	if len(rows) == 0 {
		return
	}
	ui.tooltipCompareRows = rows
	ui.tooltipCompareLines = rows.Lines()
	ui.tooltipCompareColors = colors
	ui.tooltipCompareTitle = plate
	ui.tooltipCompareText = title
}

func schoolPlateColor(school string) color.Color {
	switch convertToMonsterDamageType(school) {
	case monsterPkg.DamageFire:
		return color.RGBA{220, 70, 40, 255}
	case monsterPkg.DamageWater:
		return color.RGBA{60, 130, 220, 255}
	case monsterPkg.DamageAir:
		return color.RGBA{150, 205, 225, 255}
	case monsterPkg.DamageEarth:
		return color.RGBA{150, 120, 60, 255}
	case monsterPkg.DamageSpirit:
		return color.RGBA{230, 215, 120, 255}
	case monsterPkg.DamageMind:
		return color.RGBA{200, 120, 215, 255}
	case monsterPkg.DamageBody:
		return color.RGBA{90, 195, 110, 255}
	case monsterPkg.DamageLight:
		return color.RGBA{240, 225, 140, 255}
	case monsterPkg.DamageDark:
		return color.RGBA{135, 95, 170, 255}
	default:
		return color.RGBA{120, 128, 148, 255} // steel
	}
}

// woodPlateColor is the trap nameplate base (brown).
var woodPlateColor = color.RGBA{135, 92, 48, 255}

// itemTitleColors returns the nameplate (plate base, name-text) for an item:
// spells use their school hue with the normal white name, traps use wood with
// the white name, and everything else uses the rarity metal for BOTH.
func (ui *UISystem) itemTitleColors(item items.Item) (plate, text color.Color) {
	switch item.Type {
	case items.ItemBattleSpell, items.ItemUtilitySpell:
		return schoolPlateColor(item.SpellSchool), nil
	case items.ItemTrap:
		return woodPlateColor, nil
	default:
		r := ui.itemRarityColor(item)
		return r, r
	}
}

func itemTooltipIconName(item items.Item) string {
	switch item.Type {
	case items.ItemTechnique:
		if d := config.Technique(item.Technique); d != nil {
			return d.Icon
		}
	case items.ItemThrowable:
		return config.ItemIconPrefix + item.Flask
	case items.ItemWeapon:
		if _, key, ok := config.WeaponDefOf(item); ok {
			return "icon_weapon_" + key
		}
	case items.ItemBattleSpell, items.ItemUtilitySpell:
		if item.SpellEffect != "" {
			return spellTooltipIconName(spells.SpellID(item.SpellEffect))
		}
	case items.ItemTrap:
		if def, ok := config.GetTrapDefinition(item.Trap); ok {
			return def.Icon
		}
	}
	_, key, ok := config.ItemDefOf(item)
	if ok && key != "" {
		return config.ItemIconPrefix + key
	}
	return ""
}

func spellTooltipIconName(spellID spells.SpellID) string {
	if spellID == "" {
		return ""
	}
	return config.SpellIconPrefix + string(spellID)
}

var (
	uiTextScratch  *ebiten.Image
	uiTextScratchW int
	uiTextScratchH int
)

// uiTextWidth is the width of one line of text in the active UI font.
func uiTextWidth(text string) int {
	return activeUIFont().width(text)
}

// uiClipSuffix ends a label cut to its box.
const uiClipSuffix = ".."

// clipUIText shortens text with a trailing uiClipSuffix so it fits maxW pixels
// in the active UI font - for labels that must not overrun their box.
func clipUIText(text string, maxW int) string {
	return clipUITextSuffix(text, maxW, uiClipSuffix)
}

// clipUITextSuffix is clipUIText with its own suffix. When not even the
// suffix fits, the text is cut bare.
func clipUITextSuffix(text string, maxW int, suffix string) string {
	return activeUIFont().clip(text, maxW, suffix)
}

func (font *uiGlyphAtlas) clip(text string, maxW int, suffix string) string {
	if maxW <= 0 {
		return ""
	}
	if font.width(text) <= maxW {
		return text
	}
	budget := maxW - font.width(suffix)
	if budget <= 0 {
		budget, suffix = maxW, ""
	}
	return font.prefix(text, budget) + suffix
}

// humanizeKey turns a snake/kebab content key into a display label:
// "dark_elf" -> "Dark Elf". Shared UI helper for races, schools, etc.
func humanizeKey(s string) string {
	return config.TitleWords(strings.NewReplacer("_", " ", "-", " ").Replace(s))
}

// uiInkCenteredY is the text row that puts the visible letters of sample midway
// in box: line boxes leave different empty rows in every font.
func uiInkCenteredY(box layoutRect, sample string) int {
	return activeUIFont().inkCenteredY(box, sample, 1)
}

func (font *uiGlyphAtlas) inkCenteredY(box layoutRect, sample string, scale int) int {
	top, bottom := font.inkRows(sample)
	return box.y + (box.h-(bottom-top)*scale)/2 - top*scale
}

// uiTailLetters reach below the line in one font or another.
const uiTailLetters = "Qgjpqy,0123456789"

// uiRowTextY is the one text row of all labels that share row - a button, a
// tab, a field, a list line - whatever letters they hold: capitals midway,
// raised only as far as the letters with tails need to end inside.
func uiRowTextY(row layoutRect) int { return activeUIFont().rowTextY(row) }

func (font *uiGlyphAtlas) rowTextY(row layoutRect) int { return font.scaledRowTextY(row, 1) }

func (font *uiGlyphAtlas) scaledRowTextY(row layoutRect, scale int) int {
	_, tails := font.inkRows(uiTailLetters)
	return min(font.inkCenteredY(row, "H", scale), row.bottom()-tails*scale)
}

func drawCenteredUIText(screen *ebiten.Image, text string, x, y, w, h int) {
	drawCenteredTextWithShadow(screen, text, x, y, w, h, color.White)
}

// drawCenteredLines centres text in first, its first line; the words that do
// not fit go on in the lines below.
func drawCenteredLines(screen *ebiten.Image, text string, first layoutRect, ink color.Color) {
	first.h = uiTextCharHeight
	drawCenteredRows(screen, activeUIFont(), wrapUIText(text, first.w), first, ink)
}

// drawCenteredRows centres lines in rows as tall as first, from first down.
func drawCenteredRows(screen *ebiten.Image, font *uiGlyphAtlas, lines []string, first layoutRect, ink color.Color) {
	for _, line := range lines {
		normalText.centeredIn(screen, font, line, first, ink)
		first.y += first.h
	}
}

// drawCenteredBlock centres lines in box as one block: the capitals of the first
// and the last line stand equally far from its edges. A line without an ink of
// its own takes the last one.
func drawCenteredBlock(screen *ebiten.Image, lines []string, box layoutRect, inks ...color.Color) {
	font := activeUIFont()
	y := font.rowTextY(layoutRect{y: box.y, h: box.h - (len(lines)-1)*uiTextCharHeight})
	for i, line := range lines {
		line = font.fitLabel(line, layoutRect{box.x, y, box.w, uiTextCharHeight})
		normalText.drawIn(screen, font, line, box.x+(box.w-font.width(line))/2, y, inks[min(i, len(inks)-1)], 1)
		y += uiTextCharHeight
	}
}

// A label wider than its box is cut with ".." and offered in full on hover.
func drawCenteredTextWithShadow(screen *ebiten.Image, text string, x, y, w, h int, fg color.Color) {
	normalText.centered(screen, text, x, y, w, h, fg)
}

func (style uiLabelStyle) centered(screen *ebiten.Image, text string, x, y, w, h int, fg color.Color) {
	style.centeredIn(screen, activeUIFont(), text, layoutRect{x, y, w, h}, fg)
}

func (style uiLabelStyle) centeredIn(screen *ebiten.Image, font *uiGlyphAtlas, text string, box layoutRect, fg color.Color) {
	if text == "" {
		return
	}
	text = font.fitLabel(text, box)
	style.drawIn(screen, font, text, box.x+(box.w-font.width(text))/2, font.rowTextY(box), fg, 1)
}

// A label cut to its box, kept for the frame so hovering it shows the whole
// text.
type uiClippedLabel struct {
	box  layoutRect
	full string
}

var uiClippedLabels []uiClippedLabel

// fitUILabel returns text, or text cut with ".." to the box's width.
func fitUILabel(text string, x, y, w, h int) string {
	return activeUIFont().fitLabel(text, layoutRect{x, y, w, h})
}

func (font *uiGlyphAtlas) fitLabel(text string, box layoutRect) string {
	if font.width(text) <= box.w {
		return text
	}
	uiClippedLabels = append(uiClippedLabels, uiClippedLabel{box, text})
	return font.clip(text, box.w, uiClipSuffix)
}

// offerClippedLabelTooltip shows the whole text of a cut label under the
// pointer when nothing else has a tooltip up.
func (ui *UISystem) offerClippedLabelTooltip() {
	if ui.tooltipLines != nil {
		return
	}
	mx, my := pointerPosition()
	for i := len(uiClippedLabels) - 1; i >= 0; i-- {
		b := uiClippedLabels[i].box
		if isMouseHoveringBox(mx, my, b.x, b.y, b.right(), b.bottom()) {
			ui.queueTooltip([]string{uiClippedLabels[i].full}, mx+12, my+8)
			return
		}
	}
}

func ensureUITextScratch(width, height int) {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	if uiTextScratch == nil || uiTextScratchW < width || uiTextScratchH < height {
		if uiTextScratchW < width {
			uiTextScratchW = width
		}
		if uiTextScratchH < height {
			uiTextScratchH = height
		}
		uiTextScratch = ebiten.NewImage(uiTextScratchW, uiTextScratchH)
	}
}

// textOutlineOffsets are the 8 neighbour directions for the dark text outline.
var textOutlineOffsets = [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}

// drawScaledMetalCenteredText draws a large heading, its capitals centred on
// (cx, cy): the cached outlined label scaled, so it keeps the metallic body and
// contour of ordinary text.
func drawScaledMetalCenteredText(screen *ebiten.Image, text string, cx, cy int, scale float64, base color.RGBA) {
	drawScaledMetalCenteredTextAlpha(screen, text, cx, cy, scale, base, 1)
}

// drawScaledMetalCenteredTextAlpha is the same heading with a fade multiplier,
// for headings that animate in and out (the quest banner). alpha <= 0 draws
// nothing; the opaque path above is this one at alpha 1.
func drawScaledMetalCenteredTextAlpha(screen *ebiten.Image, text string, cx, cy int, scale float64, base color.Color, alpha float64) {
	if text == "" || scale <= 0 || alpha <= 0 {
		return
	}
	img := outlinedLabelImage(text, base)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	_, oy := uiLabelOrigin(activeUIFont())
	top, bottom := activeUIFont().inkRows("H")
	op := &ebiten.DrawImageOptions{}

	if alpha < 1 {
		op.ColorScale.ScaleAlpha(float32(alpha))
	}
	uiDrawImageScaled(screen, img, float64(cx)-float64(w)*scale/2, float64(cy)-float64(2*oy+top+bottom)*scale/2, float64(w)*scale, float64(h)*scale, op)
}

// drawUIText draws left-aligned OUTLINED white text - the game-wide default,
// so every label stays legible over any background.
func drawUIText(screen *ebiten.Image, text string, x, y int) {
	drawUITextColored(screen, text, x, y, color.White)
}

// Each font, text, colour and style combination is composed once, so
// each on-screen label costs one DrawImage per frame instead of 9-10 blits
// (the party HUD alone emits ~40 labels/frame). Two-generation eviction: when
// the live map fills it becomes the fallback generation and hits promote back,
// so changing strings (such as ticking HP) age out without ever
// re-rasterizing the stable HUD set.
const outlinedLabelCacheMax = 256

type outlinedLabelKey struct {
	font       *uiGlyphAtlas
	text       string
	r, g, b, a uint32
	style      uiLabelStyle
}

var (
	outlinedLabelCache     = make(map[outlinedLabelKey]*ebiten.Image)
	outlinedLabelCachePrev = map[outlinedLabelKey]*ebiten.Image{}
)

// outlinedLabelImage is text in the active font; its pen starts at
// uiLabelOrigin.
func outlinedLabelImage(text string, col color.Color) *ebiten.Image {
	return normalText.imageIn(activeUIFont(), text, col)
}

const uiLabelRadius = 1

// uiLabelOrigin is where a label image's pen starts: past the outline and
// the room glyphs may take left of their pen.
func uiLabelOrigin(font *uiGlyphAtlas) (int, int) {
	return uiLabelRadius + font.pad, uiLabelRadius
}

func (style uiLabelStyle) imageIn(font *uiGlyphAtlas, text string, col color.Color) *ebiten.Image {
	r, g, b, a := col.RGBA()
	key := outlinedLabelKey{font, text, r, g, b, a, style}
	if img, ok := outlinedLabelCache[key]; ok {
		return img
	}
	img, ok := outlinedLabelCachePrev[key]
	if !ok {
		img = style.renderOutlinedLabel(font, text, col)
	}
	// Dropped images are reclaimed by GC (ebiten deallocates on collect); no
	// explicit Deallocate - an evicted image may already be enqueued this frame.
	if len(outlinedLabelCache) >= outlinedLabelCacheMax {
		outlinedLabelCachePrev = outlinedLabelCache
		outlinedLabelCache = make(map[outlinedLabelKey]*ebiten.Image, outlinedLabelCacheMax)
	}
	outlinedLabelCache[key] = img
	return img
}

func (font *uiGlyphAtlas) labelMaskWidth(advance int) int {
	return advance + 2 + font.pad
}

// renderOutlinedLabel rasterizes text once into the scratch and composes the
// 8-direction dark outline + colored body into a (w+2)x(h+2) image; the body
// sits at (1,1) so the outline fits inside the bounds, and the pen starts
// font.pad further right.
func (style uiLabelStyle) renderOutlinedLabel(font *uiGlyphAtlas, text string, col color.Color) *ebiten.Image {
	w := font.labelMaskWidth(font.width(text))
	h := uiLabelMaskH
	ensureUITextScratch(w, h)
	uiTextScratch.Fill(color.RGBA{0, 0, 0, 0})

	font.raster(uiTextScratch, text, font.pad, 0, ebiten.ColorScale{})
	return style.outlineScratchGlyphs(w, h, col)
}

// outlineScratchGlyphs composes the white glyph mask in the scratch's top-left
// w x h into a (w+2)x(h+2) label: the 8-direction dark outline, then the body
// in col's metal at (1,1).
func (style uiLabelStyle) outlineScratchGlyphs(w, h int, col color.Color) *ebiten.Image {
	return style.outlineScratch(w, h, uiLabelRadius, col)
}

func (style uiLabelStyle) outlineScratch(w, h, radius int, col color.Color) *ebiten.Image {
	img := ebiten.NewImage(w+2*radius, h+2*radius)
	style.paintLabel(img, uiTextScratch, image.Rect(0, 0, w, h), radius, col)
	return img
}

// paintLabel draws one glyph mask into a blank label or a row of a shared sheet.
func (style uiLabelStyle) paintLabel(img, mask *ebiten.Image, src image.Rectangle, radius int, col color.Color) {
	glyphs := mask.RecyclableSubImage(src)
	defer glyphs.Recycle()
	x, y := img.Bounds().Min.X+radius, img.Bounds().Min.Y+radius
	if style.ink {
		drawInkBody(img, glyphs, x, y, col)
		return
	}
	blit := func(dx, dy int, c color.Color) {
		opts := &ebiten.DrawImageOptions{}
		r, g, b, a := c.RGBA()
		opts.ColorScale.Scale(float32(r)/65535, float32(g)/65535, float32(b)/65535, float32(a)/65535)
		opts.GeoM.Translate(float64(x+dx), float64(y+dy))
		uiDrawImage(img, glyphs, opts)
	}
	for i := 1; i <= radius; i++ {
		for _, d := range textOutlineOffsets {
			blit(i*d[0], i*d[1], style.outline)
		}
	}
	// Every text tint uses the same metallic ramp. Keep the authored base and
	// alpha; colour values never opt a label into or out of its visual style.
	drawMetalBody(img, glyphs, x, y, col)
}

// drawUITextColored draws left-aligned text wrapped in a dark 8-direction
// outline (the character-sheet look, now game-wide) via the label cache.
func drawUITextColored(screen *ebiten.Image, text string, x, y int, col color.Color) {
	normalText.draw(screen, text, x, y, col)
}

func (style uiLabelStyle) draw(screen *ebiten.Image, text string, x, y int, col color.Color) {
	style.drawIn(screen, activeUIFont(), text, x, y, col, 1)
}

func (style uiLabelStyle) right(screen *ebiten.Image, text string, right, y int, ink color.Color) {
	style.draw(screen, text, right-uiTextWidth(text), y, ink)
}

// drawUITextColoredIn is drawUITextColored in a given font (the font list
// shows each name in its own).
func drawUITextColoredIn(screen *ebiten.Image, font *uiGlyphAtlas, text string, x, y int, col color.Color) {
	drawUITextColoredAlphaIn(screen, font, text, x, y, col, 1)
}

// drawUITextColoredAlphaIn draws a cached outlined label faded by alpha; the
// label cache stays keyed by colour, so a fade costs no new label.
func drawUITextColoredAlphaIn(screen *ebiten.Image, font *uiGlyphAtlas, text string, x, y int, col color.Color, alpha float64) {
	normalText.drawIn(screen, font, text, x, y, col, alpha)
}

func (style uiLabelStyle) drawIn(screen *ebiten.Image, font *uiGlyphAtlas, text string, x, y int, col color.Color, alpha float64) {
	if text == "" {
		return
	}
	drawLabelImage(screen, style.imageIn(font, text, col), font, x, y, alpha)
}

func drawLabelImage(screen, img *ebiten.Image, font *uiGlyphAtlas, x, y int, alpha float64) {
	ox, oy := uiLabelOrigin(font)
	opts := &ebiten.DrawImageOptions{}
	opts.GeoM.Translate(float64(x-ox), float64(y-oy))
	if alpha < 1 {
		opts.ColorScale.ScaleAlpha(float32(alpha))
	}
	uiDrawImage(screen, img, opts)
}

// drawInkBody prints the glyph mask in one even colour. Its white pixels are the
// letters, its black ones their shadow, so coverage is the mask's brightness.
func drawInkBody(img, glyphs *ebiten.Image, x, y int, ink color.Color) {
	c := color.NRGBAModel.Convert(ink).(color.NRGBA)
	var cm colorm.ColorM
	for i, v := range [3]uint8{c.R, c.G, c.B} {
		cm.SetElement(i, i, 0)
		cm.SetElement(i, 4, float64(v)/255)
	}
	cm.SetElement(3, 0, float64(c.A)/255)
	cm.SetElement(3, 3, 0)
	op := &colorm.DrawImageOptions{}
	op.GeoM.Translate(float64(x), float64(y))
	colorm.DrawImage(img, glyphs, cm, op)
}

func lerpByte(a, b uint8, t float64) uint8 {
	return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5)
}

// metalShade is the metallic ramp at vertical fraction t (0 top ... 1 bottom): a
// bright highlight at the top, the base tint in the middle, a dark edge at the
// bottom - the same beveled finish for every text tint.
func metalShade(base color.RGBA, t float64) color.RGBA {
	to := color.RGBA{255, 255, 255, base.A} // highlight
	k := (0.5 - t) / 0.5 * 0.6              // up to +60% toward white at the very top
	if t >= 0.5 {
		to = color.RGBA{0, 0, 0, base.A} // shadow
		k = (t - 0.5) / 0.5 * 0.5        // up to -50% toward black at the bottom
	}
	return color.RGBA{
		lerpByte(base.R, to.R, k),
		lerpByte(base.G, to.G, k),
		lerpByte(base.B, to.B, k),
		base.A,
	}
}

// drawMetalBody fills the already-rasterized glyph mask with the
// metalShade gradient, blitting it in thin horizontal bands top->bottom.
func drawMetalBody(screen, glyphs *ebiten.Image, x, y int, base color.Color) {
	bounds := glyphs.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	line := min(h, uiTextCharHeight) // the ramp ends with the line, not with the shadow row under it
	tint := color.NRGBAModel.Convert(base).(color.NRGBA)
	opaque := color.RGBA{tint.R, tint.G, tint.B, 255}
	const band = 2
	for sy := 0; sy < h; sy += band {
		sh := band
		if sy+sh > h {
			sh = h - sy
		}
		c := metalShade(opaque, (float64(sy)+float64(sh)/2)/float64(line))
		strip := glyphs.RecyclableSubImage(image.Rect(0, sy, w, sy+sh).Add(bounds.Min))
		op := &ebiten.DrawImageOptions{}
		op.ColorScale = colorScaleRGBA(color.NRGBA{c.R, c.G, c.B, tint.A}.RGBA())
		op.GeoM.Translate(float64(x), float64(y+sy))
		uiDrawImage(screen, strip, op)
		strip.Recycle()
	}
}

// Rarity metals - the SINGLE definition of each tier's tint. Silver is light and
// cool (blue > red); gold and legendary are warm. The shared renderer shades
// every base tint, including non-rarity text.
var (
	raritySilver   = config.RaritySilver
	rarityGold     = config.RarityGold
	rarityEmerald  = config.RarityUnique
	focusModeMetal = color.RGBA{70, 155, 235, 255}  // focus-mode blue steel
	itemCountMetal = color.RGBA{240, 240, 240, 255} // neutral white metal
)

func rarityColor(rarity string) color.Color {
	return rarityRGBA(rarity)
}

// rarityRGBA is the rarity palette itself - THE mapping from an authored rarity
// string to its tint. rarityColor is this in color.Color clothing; anything that
// needs the concrete RGBA (a metal heading, a plate) calls this, so retinting a
// rarity here moves every surface that shows it.
func rarityRGBA(rarity string) color.RGBA {
	return config.RarityRGBA(rarity)
}

var (
	// Combat messages retain their own base tints.
	combatMessageWhite  = color.White
	combatMessageGold   = color.RGBA{255, 205, 40, 255}
	combatMessagePurple = color.RGBA{190, 100, 255, 255}
	combatMessageOrange = color.RGBA{255, 140, 40, 255}
	combatMessageYellow = color.RGBA{255, 230, 90, 255}
	combatMessageRed    = color.RGBA{255, 70, 70, 255}
)

// logLoot writes a line about items the party takes, in lootMessageColor.
func (g *MMGame) logLoot(message string, loot []items.Item, base color.Color) {
	g.AddColoredCombatMessage(message, lootMessageColor(loot, base))
}

// lootMessageColor is the rarity colour of the best item from legendary up,
// and the line's usual tint below that.
func lootMessageColor(loot []items.Item, base color.Color) color.Color {
	best := ""
	for _, it := range loot {
		if r := itemRarity(it); rarityTier(r) > rarityTier(best) {
			best = r
		}
	}
	if rarityTier(best) < rarityTier(bannerLegendaryRarity) {
		return base
	}
	return rarityRGBA(best)
}

func itemRarity(item items.Item) string {
	if item.Rarity != "" {
		return item.Rarity
	}
	if item.Type == items.ItemWeapon {
		if def, _, ok := config.WeaponDefOf(item); ok && def != nil && def.Rarity != "" {
			return def.Rarity
		}
	}
	return "common"
}

func (ui *UISystem) itemRarityColor(item items.Item) color.Color {
	return rarityColor(itemRarity(item))
}

// rarityTier ranks rarities for "highest wins" comparisons (higher = rarer).
// rarityTier delegates to config.RarityTier (the single rarity-ordering SSoT).
func rarityTier(rarity string) int { return config.RarityTier(rarity) }

// isMouseHoveringBox checks if the mouse is hovering over a rectangular area
func isMouseHoveringBox(mouseX, mouseY, x1, y1, x2, y2 int) bool {
	return mouseX >= x1 && mouseX < x2 && mouseY >= y1 && mouseY < y2
}

func statTooltipRows(stat string) character.CardRows {
	return referenceTooltipRows(config.TitleWords(stat), uitext.Text("tooltip.section_effects"), character.StatDescription(stat), "")
}
func masteryTooltipRowsForSkill(skill character.SkillType) character.CardRows {
	ref := skill.Reference()
	return referenceTooltipRows(skill.String(), uitext.Text("tooltip.section_effects"), ref.Effects, ref.Grandmaster)
}
func magicMasteryTooltipRows(school character.MagicSchoolID) character.CardRows {
	ref := character.MagicMasteryReference(school)
	return referenceTooltipRows(school.DisplayName()+" Magic", "MASTERY", ref.Effects, ref.Grandmaster)
}

// Section identity comes from reference data, independently of editable prose.
func referenceTooltipRows(title, section, description, grandmaster string) character.CardRows {
	if description == "" {
		return nil
	}
	var rows character.CardRows
	rows.Add(character.CardRowTitle, title)
	rows.Add(character.CardRowSpacer, "")
	rows.Add(character.CardRowSection, section)
	rows.Add(character.CardRowBody, strings.ReplaceAll(description, ". ", ".\n"))
	if grandmaster != "" {
		rows.Add(character.CardRowSpacer, "")
		rows.Add(character.CardRowSection, "GRANDMASTER")
		rows.Add(character.CardRowBody, strings.ReplaceAll(grandmaster, ". ", ".\n"))
	}
	return rows
}
