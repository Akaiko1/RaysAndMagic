package game

import (
	"cmp"
	"fmt"
	"image/color"
	"sort"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// ---------------------------------------------------------------------------
// Party creation screen (AppScreenPartyCreate)
//
// A new campaign opens it on the difficulty page (screen_difficulty.go), which
// leads to the roster.
//
// The player drags 4 of the available heroes into the party slots; the rest are
// auto-assigned on confirm - the config-flagged captives go to the mountain
// prison (jail) and everyone else waits at the tavern. Dragging a hero onto an
// occupied slot swaps the two.
//
// Input (drag/drop, button clicks) is registered by Draw and dispatched during Update
// so inpututil press/release fire reliably; drawPartyCreateScreen only renders.
// Both share the same layout via partyCreateLayout.
//
// Portraits use the in-game HUD sprite keys (preferring the large "_full" art).
// Panels and cards are drawn over the hall backdrop.
// ---------------------------------------------------------------------------

// pcHero pairs a built hero with its roster entry so the screen can show
// name/class/race and remember whether it was a config-flagged captive.
type pcHero struct {
	char        *character.MMCharacter
	entry       config.RosterEntry
	captiveFlag bool
}

type rect struct{ x, y, w, h int }

func (r rect) contains(px, py int) bool {
	return px >= r.x && px < r.x+r.w && py >= r.y && py < r.y+r.h
}

// partyCreateState holds the transient state of the party-creation screen.
type partyCreateState struct {
	difficulty config.Difficulty // the new campaign's
	choosing   bool              // on the difficulty page, before the roster

	cfg              *config.Config // shared card rarity definitions; presentation only
	pool             []*pcHero      // available heroes (drag source/target)
	slots            [4]*pcHero     // chosen active party (nil = empty)
	poolScroll       int
	detailScroll     int
	detailMaxScroll  int
	detailScrollHero *pcHero
	detail           *pcHero // hero shown in the detail panel
	jailTarget       int     // how many leftovers go to jail (= configured captive count)

	// Drag state. drag is the hero following the cursor; its origin is recorded
	// so a drop can swap/return it. The hero is NOT removed from pool/slots
	// during the drag - it's skipped while drawing and a ghost follows the
	// cursor; the move is applied on release.
	drag         *pcHero
	dragFromSlot int // origin slot index, or -1
	dragFromPool int // origin pool index, or -1

	// Pending press: a left-press records the candidate hero + origin and selects
	// it immediately (detail panel). The drag only begins once the cursor moves
	// past dragDeadZone while held - a press/release within the dead zone is a
	// plain click (selection only, no move).
	pending     *pcHero
	pendingSlot int
	pendingPool int
	press       dragGesture
}

// pcLayout is the computed geometry of the screen, shared by update and draw.
type pcLayout struct {
	slots            [4]rect
	pool             []rect
	poolArea         rect
	poolUp, poolDown rect
	poolMaxScroll    int
	poolPitch        int        // one roster row and its gap
	poolRows         int        // roster rows on screen
	poolCols         int        // roster columns
	poolTrack        layoutRect // the roster scrollbar; zero while every row shows
	detail           rect
	portrait         rect // the hero's picture at the head of the detail sheet
	begin            rect
	back             rect
	campaign         rect // the chosen difficulty, right of Begin as Back is left of it
	compact          bool
}

// newPartyCreateState builds the full hero pool from config and pre-fills the
// party slots with the default starting roster (the player can rearrange).
func newPartyCreateState(cfg *config.Config) *partyCreateState {
	active, captives, recruits := character.StartingRoster(cfg)
	pc := &partyCreateState{cfg: cfg, jailTarget: len(captives), dragFromSlot: -1, dragFromPool: -1}

	build := func(e config.RosterEntry, captive bool) *pcHero {
		c := character.CreateRosterCharacter(e, cfg)
		if c == nil {
			return nil
		}
		return &pcHero{char: c, entry: e, captiveFlag: captive}
	}

	for i, e := range active {
		if i >= 4 {
			break
		}
		if hero := build(e, false); hero != nil {
			pc.slots[i] = hero
		}
	}
	for _, e := range captives {
		if hero := build(e, true); hero != nil {
			pc.pool = append(pc.pool, hero)
		}
	}
	for _, e := range recruits {
		if hero := build(e, false); hero != nil {
			pc.pool = append(pc.pool, hero)
		}
	}
	pc.detail = pc.slots[0]
	return pc
}

func (pc *partyCreateState) clearDrag() {
	pc.drag = nil
	pc.dragFromSlot = -1
	pc.dragFromPool = -1
}

// beginPending records a candidate for a possible drag and selects it now.
func (pc *partyCreateState) beginPending(hero *pcHero, fromSlot, fromPool, x, y int) {
	pc.pending = hero
	pc.pendingSlot = fromSlot
	pc.pendingPool = fromPool
	pc.press.press(x, y)
	pc.detail = hero // click selects immediately
}

func (pc *partyCreateState) clearPending() {
	pc.pending = nil
	pc.pendingSlot = -1
	pc.pendingPool = -1
}

func (pc *partyCreateState) filledSlots() int {
	n := 0
	for _, s := range pc.slots {
		if s != nil {
			n++
		}
	}
	return n
}

// partyPoolCardGap separates the recruit cards in the pool, in both axes.
const partyPoolCardGap = 12

// Roster cards are 2:3. The authored scheme keeps them partyPoolCardW wide;
// the compact one may narrow them to partyPoolCompactCardW to show more heroes.
const (
	partyPoolCardW        = 144
	partyPoolCompactCardW = 112
)

// partyPoolTrackW is the width of the scrollbar a scrolling roster draws in
// the screen margin beside it; the roster keeps its whole width.
const partyPoolTrackW = 3

// heroDetailTextInset is the detail panel's text margin on each side.
const heroDetailTextInset = 16

// heroDetailTextWidth is the width the detail panel wraps its text to.
func heroDetailTextWidth(panel rect) int { return panel.w - 2*heroDetailTextInset }

// partyCreateLayout computes all hit/draw rectangles for the given screen size.
// The authored scheme holds while its portrait keeps the authored proportion,
// no more than an eighth shorter than wide, a scrolling roster still shows two
// rows, and the roster shows as many heroes as the compact scheme's would; any
// other frame takes the compact scheme. Switching schemes never hides a hero.
func partyCreateLayout(pc *partyCreateState, w, h int) pcLayout {
	compact := layoutPartyCreate(pc, w, h, true)
	if lay := layoutPartyCreate(pc, w, h, false); lay.portrait.h*8 >= lay.portrait.w*7 && (lay.poolMaxScroll == 0 || lay.poolRows >= 2) && lay.poolShown() >= compact.poolShown() {
		return lay
	}
	return compact
}

// poolShown is how many heroes the roster shows at once.
func (l pcLayout) poolShown() int { return min(l.poolCols*l.poolRows, len(l.pool)) }

// layoutPartyCreate lays out one scheme. Authored: the detail sheet stands
// above the party row, which centres on the screen. Compact: the sheet runs
// down the whole left column under a square, uncut portrait; the party row
// and the buttons centre under the roster, the party cards narrowing to fit
// its column, and the roster cards narrow to show more heroes.
func layoutPartyCreate(pc *partyCreateState, w, h int, compact bool) pcLayout {
	const margin = 20
	detailW := min(320, max(180, w/4))
	detailX := margin
	detailY := 44

	poolX := detailX + detailW + 20
	poolY := detailY
	poolW := w - margin - poolX

	rowX, rowW := 0, w         // the span the party row and the buttons centre on
	rowH := min(210, h*28/100) // the band the party row stands in
	rowBottom := h - 78
	slotH := rowH
	slotW, slotGap := slotH*2/3, 16
	if compact {
		rowX, rowW = poolX, poolW
		if fit := (rowW - 3*slotGap) / 4; slotW > fit {
			slotW, slotH = fit, fit*3/2
		}
	}
	slotsTotalW := 4*slotW + 3*slotGap
	slotsY := rowBottom - slotH

	lay := pcLayout{compact: compact}
	lay.detail = rect{detailX, detailY, detailW, slotsY - detailY - 10}
	minCardW := partyPoolCardW
	if compact {
		lay.detail.h = h - detailY - margin
		minCardW = partyPoolCompactCardW
	}
	slotsX := rowX + (rowW-slotsTotalW)/2
	for i := 0; i < 4; i++ {
		lay.slots[i] = rect{slotsX + i*(slotW+slotGap), slotsY, slotW, slotH}
	}
	portW := detailW - 2*partyHeroDetailPortraitInset
	portH := min(portW*5/4, max(80, lay.detail.h/3))
	if compact {
		portH = portW // the portrait art is square
	}
	lay.portrait = rect{detailX + partyHeroDetailPortraitInset, detailY + partyHeroDetailPortraitInset, portW, portH}

	const cardGap = partyPoolCardGap
	// The roster stops above the whole party-row band even where compact party
	// cards narrow, so its height follows the window height alone and a wider
	// window never costs it a row.
	poolH := rowBottom - rowH - poolY - 16
	cardW, cols, visibleRows := partyPoolGrid(len(pc.pool), poolW, poolH, minCardW)
	cardH := cardW * 3 / 2
	lay.poolPitch = cardH + cardGap
	lay.poolRows, lay.poolCols = visibleRows, cols
	rows := (len(pc.pool) + cols - 1) / cols
	lay.poolMaxScroll = max(0, rows-visibleRows)
	if lay.poolMaxScroll > 0 {
		// The scrollbar and its grab strip sit in the screen margin, clear of
		// the cards, as the Control Tips list does.
		lay.poolTrack = layoutRect{poolX + poolW + scrollbarGrabLeft + 1, poolY, partyPoolTrackW, visibleRows*lay.poolPitch - cardGap}
	}
	start := min(max(0, pc.poolScroll), lay.poolMaxScroll)
	lay.poolArea = rect{poolX, poolY, poolW, poolH}
	lay.poolUp = rect{poolX + poolW - 64, poolY - 28, 28, 24}
	lay.poolDown = rect{poolX + poolW - 30, poolY - 28, 28, 24}
	lay.pool = make([]rect, len(pc.pool))
	// Sort visual positions only. Pool indices still identify the same heroes for
	// pointer gestures, drag origins and prison/tavern assignment.
	order := make([]int, len(pc.pool))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return config.RarityTier(pc.pool[order[i]].cardRarity(pc.cfg)) < config.RarityTier(pc.pool[order[j]].cardRarity(pc.cfg))
	})
	for position, i := range order {
		row := position/cols - start
		if row >= 0 && row < visibleRows {
			lay.pool[i] = rect{poolX + (position%cols)*(cardW+cardGap), poolY + row*(cardH+cardGap), cardW, cardH}
		}
	}

	beginW, beginH := 220, 44
	lay.begin = rect{rowX + (rowW-beginW)/2, h - beginH - 18, beginW, beginH}
	lay.back = rect{lay.begin.x - 150, lay.begin.y + 7, 110, 30}
	lay.campaign = rect{lay.begin.x + beginW + 40, lay.begin.y, 110, beginH}
	return lay
}

// partyPoolGrid fits the roster in whole rows, picking a card width from
// partyPoolCardW down to minW. Cards narrow only to spare the scroll: the
// widest that shows every hero; when none does, the widest that still shows
// two rows.
func partyPoolGrid(heroes, poolW, poolH, minW int) (cardW, cols, rows int) {
	const gap = partyPoolCardGap
	best := -1
	for width := partyPoolCardW; width >= minW; width-- {
		c := max(1, (poolW+gap)/(width+gap))
		w := min(width, (poolW-(c-1)*gap)/c)
		r := max(1, (poolH+gap)/(w*3/2+gap))
		score := min(r, 2)
		if c*r >= heroes {
			score = 3
		}
		if score > best {
			best, cardW, cols, rows = score, w, c, r
		}
	}
	return cardW, cols, rows
}

func (g *MMGame) leavePartyCreate() {
	g.partyCreate = nil
	g.appScreen = AppScreenMainMenu
	g.entryMenuMode = EntryMenuRoot
}

// updatePartyCreate handles the keys; pointer gestures are registered by the
// displayed party-creation screen.
func (g *MMGame) updatePartyCreate(pressed func(ebiten.Key) bool) {
	pc := g.partyCreate
	if pc == nil {
		pc = newPartyCreateState(g.config)
		g.partyCreate = pc
	}
	if pc.choosing {
		g.updateDifficultyPage(pc, pressed)
		return
	}

	mx, my := pointerPosition()
	lay := partyCreateLayout(pc, g.config.GetScreenWidth(), g.config.GetScreenHeight())
	if pc.drag == nil && pc.pending == nil {
		_, wheel := pointerWheel()
		if lay.detail.contains(mx, my) {
			pc.detailScroll = min(pc.detailMaxScroll, max(0, pc.detailScroll+wheelScrollPixels(wheel, 32)))
		} else if lay.poolArea.contains(mx, my) {
			pc.poolScroll = rosterScrollAfterWheel(pc.poolScroll, lay.poolMaxScroll, wheel)
		}
	}
	if pointerCancelJustPress() {
		if pc.drag != nil {
			pc.clearDrag()
			return
		}
		if pc.pending != nil {
			pc.clearPending()
			return
		}
		pc.choosing = true // one page back
	}
}

func (g *MMGame) updatePartyCreatePointer() {
	pc := g.partyCreate
	if pc == nil {
		return
	}

	lay := partyCreateLayout(pc, g.config.GetScreenWidth(), g.config.GetScreenHeight())
	mouseX, mouseY := pointerPosition()

	// A press is pending: promote to a drag once the cursor moves past the
	// threshold; a release before then was just a click (already selected).
	if pc.pending != nil {
		if pc.press.follow(mouseX, mouseY) {
			pc.drag = pc.pending
			pc.dragFromSlot = pc.pendingSlot
			pc.dragFromPool = pc.pendingPool
			pc.clearPending()
		} else {
			if !pointerLeftPressed() {
				pc.clearPending()
			}
			return
		}
	}

	// Resolve an in-progress drag on release.
	if pc.drag != nil {
		if pointerLeftJustRelease() {
			dropSlot := -1
			for i := 0; i < 4; i++ {
				if lay.slots[i].contains(mouseX, mouseY) {
					dropSlot = i
					break
				}
			}
			pc.applyDrop(dropSlot)
			pc.clearDrag()
		}
		return
	}

	if !pointerLeftJustPressed() {
		return
	}

	// Buttons take priority over selecting/dragging a hero.
	if pc.filledSlots() == 4 && lay.begin.contains(mouseX, mouseY) {
		g.beginAdventure(pc)
		return
	}
	if lay.back.contains(mouseX, mouseY) {
		pc.choosing = true
		return
	}

	if lay.poolMaxScroll > 0 {
		if lay.poolUp.contains(mouseX, mouseY) {
			pc.poolScroll = max(0, min(pc.poolScroll, lay.poolMaxScroll)-1)
			return
		}
		if lay.poolDown.contains(mouseX, mouseY) {
			pc.poolScroll = min(lay.poolMaxScroll, max(0, pc.poolScroll)+1)
			return
		}
	}

	// Press on a slot/pool hero: select it and arm a possible drag.
	for i := 0; i < 4; i++ {
		if pc.slots[i] != nil && lay.slots[i].contains(mouseX, mouseY) {
			pc.beginPending(pc.slots[i], i, -1, mouseX, mouseY)
			return
		}
	}
	for i, hero := range pc.pool {
		if lay.pool[i].contains(mouseX, mouseY) {
			pc.beginPending(hero, -1, i, mouseX, mouseY)
			return
		}
	}
}

// applyDrop moves the dragged hero to dropSlot (or back to the pool if -1),
// swapping with any occupant.
func (pc *partyCreateState) applyDrop(dropSlot int) {
	drag := pc.drag
	if drag == nil {
		return
	}
	if dropSlot >= 0 {
		if pc.dragFromSlot >= 0 {
			// Slot->slot: clean swap (occupant may be nil).
			pc.slots[pc.dragFromSlot], pc.slots[dropSlot] = pc.slots[dropSlot], pc.slots[pc.dragFromSlot]
			return
		}
		// Pool->slot: occupant (if any) goes back to the pool.
		occ := pc.slots[dropSlot]
		pc.slots[dropSlot] = drag
		pc.removeFromPool(pc.dragFromPool)
		if occ != nil {
			pc.pool = append(pc.pool, occ)
		}
		return
	}
	// Dropped outside any slot -> return to the pool.
	if pc.dragFromSlot >= 0 {
		pc.slots[pc.dragFromSlot] = nil
		pc.pool = append(pc.pool, drag)
	}
	// Pool->pool drop is a no-op (hero stays where it was).
}

func (pc *partyCreateState) removeFromPool(idx int) {
	if idx < 0 || idx >= len(pc.pool) {
		return
	}
	pc.pool = append(pc.pool[:idx], pc.pool[idx+1:]...)
}

// beginAdventure assigns leftovers to jail/tavern per the config-captive rule
// and starts a new game with the chosen party.
func (g *MMGame) beginAdventure(pc *partyCreateState) {
	var active []*character.MMCharacter
	for _, s := range pc.slots {
		if s != nil {
			active = append(active, s.char)
		}
	}

	// The jail/reserve split (captives-first, fill to jailTarget) is a domain
	// rule - delegate it to the character package; the UI only maps its heroes.
	leftovers := make([]character.LeftoverHero, 0, len(pc.pool))
	for _, h := range pc.pool {
		leftovers = append(leftovers, character.LeftoverHero{Char: h.char, Captive: h.captiveFlag})
	}
	jail, reserve := character.PartitionLeftovers(leftovers, pc.jailTarget)

	party := character.NewPartyFromGroups(g.config, active, jail, reserve)
	g.partyCreate = nil
	g.Difficulty = pc.difficulty.Normalized() // before the new world spawns its monsters
	g.startNewGameWithParty(party)
}

func (ui *UISystem) drawPartyCreateScreen(screen *ebiten.Image) {
	g := ui.game
	ui.clearQueuedTooltips()
	pc := g.partyCreate
	if pc == nil {
		pc = newPartyCreateState(g.config)
		g.partyCreate = pc
	}
	w := g.config.GetScreenWidth()
	h := g.config.GetScreenHeight()
	ui.drawScreenBackdrop(screen, w, h, "theme_background_hall")
	if pc.choosing {
		ui.drawDifficultyPage(screen, pc, w, h)
		return
	}
	ui.onDisplayedInput(uiCommandPointer, layoutRect{}, g.updatePartyCreatePointer)
	lay := partyCreateLayout(pc, w, h)
	mouseX, mouseY := uiCursorPosition()

	drawUIText(screen, "To pick a hero, drag it into a party slot below", 24, 8)

	ui.drawHeroDetailPanel(screen, pc.detail, lay.detail, lay.portrait)

	// Party slots.
	for i := 0; i < 4; i++ {
		r := lay.slots[i]
		hero := pc.slots[i]
		if hero != nil && hero != pc.drag {
			ui.drawHeroCard(screen, hero, r, hero == pc.detail) // card draws its own frame
		} else {
			ui.drawPortraitFrame(screen, r.x, r.y, r.w, r.h)
			drawCenteredUIText(screen, fmt.Sprintf("Slot %d", i+1), r.x, r.y, r.w, r.h)
		}
		if pc.drag != nil && r.contains(mouseX, mouseY) {
			drawRectBorder(screen, r.x, r.y, r.w, r.h, 3, color.RGBA{180, 210, 250, 220}) // valid drop target
		}
	}

	// Pool cards.
	for i, hero := range pc.pool {
		if hero == pc.drag || lay.pool[i].w == 0 {
			continue // following the cursor or outside the visible rows
		}
		ui.drawHeroCard(screen, hero, lay.pool[i], hero == pc.detail)
	}
	drawUIText(screen, "Available heroes", lay.poolArea.x, lay.poolArea.y-18)

	if lay.poolMaxScroll > 0 {
		ui.drawScrollArrowButton(screen, lay.poolUp.x, lay.poolUp.y, lay.poolUp.w, lay.poolUp.h, true, lay.poolUp.contains(mouseX, mouseY), pc.poolScroll > 0)
		ui.drawScrollArrowButton(screen, lay.poolDown.x, lay.poolDown.y, lay.poolDown.w, lay.poolDown.h, false, lay.poolDown.contains(mouseX, mouseY), pc.poolScroll < lay.poolMaxScroll)
		// The thumb moves in whole rows, like the arrows and the wheel.
		pitch, last := lay.poolPitch, lay.poolMaxScroll
		ui.drawScrollbar(screen, "party_create:pool", lay.poolTrack, min(pc.poolScroll, last)*pitch, lay.poolTrack.h+last*pitch,
			pc.drag == nil && pc.pending == nil, func(v int) { pc.poolScroll = min(last, (v+pitch/2)/pitch) })
	}

	// Begin / Back buttons.
	if pc.filledSlots() == 4 {
		hover := lay.begin.contains(mouseX, mouseY)
		ui.drawMenuButton(screen, "Begin Adventure", lay.begin.x, lay.begin.y, lay.begin.w, lay.begin.h, hover)
	} else {
		ui.drawButtonFrame(screen, lay.begin.x, lay.begin.y, lay.begin.w, lay.begin.h, false)
		drawFilledRect(screen, lay.begin.x+3, lay.begin.y+3, lay.begin.w-6, lay.begin.h-6, color.RGBA{0, 0, 0, 100})
		buttonText.centered(screen, "Pick 4 heroes", lay.begin.x, lay.begin.y, lay.begin.w, lay.begin.h, color.White)
	}
	ui.drawMenuButton(screen, uitext.Text("ui.back_esc"), lay.back.x, lay.back.y, lay.back.w, lay.back.h, lay.back.contains(mouseX, mouseY))
	drawCenteredBlock(screen, []string{uitext.Text("ui.difficulty"), pc.difficulty.Name()}, layoutRect(lay.campaign), gameplayInk.muted, difficultyTint(pc.difficulty))

	// Dragged card on top, following the cursor.
	if pc.drag != nil {
		ui.drawHeroCard(screen, pc.drag, rect{mouseX - 60, mouseY - 90, 120, 180}, true)
	}
	ui.drawQueuedTooltips(screen)
}

// bigPortraitName resolves the largest available portrait: the "_full" art when
// it exists, else the base/class sprite (which is already full-size cinematic
// art for class-fallback heroes). Avoids a missing-"_full" placeholder.
func (g *MMGame) bigPortraitName(c *character.MMCharacter) string {
	if full := g.fullPortraitSpriteName(c); g.sprites.HasSprite(full) {
		return full
	}
	return g.portraitSpriteName(c)
}

// drawPortraitCover draws a name's portrait cover-fit (filled, centered, no
// distortion) into the given box.
func (ui *UISystem) drawPortraitCover(screen *ebiten.Image, name string, x, y, w, h int) {
	img := ui.cardPortrait(name, w, h, false)
	if img == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(x), float64(y))
	uiDrawImage(screen, img, op)
}

const (
	partyHeroDetailPortraitInset = 22
)

// drawHeroCard draws a compact portrait card (used for pool + slots + drag ghost).
func (ui *UISystem) drawHeroCard(screen *ebiten.Image, hero *pcHero, r rect, selected bool) {
	if hero == nil {
		return
	}
	if selected {
		drawHeroCardSelectionGlow(screen, r)
	}
	rarity := hero.cardRarity(ui.game.config)
	tint := rarityRGBA(rarity)
	// Common hero cards use bronze. Higher tiers share the item palette.
	if rarity == "common" {
		tint = color.RGBA{190, 130, 72, 255}
	}
	// The stock, embossed divider and trim share the same rarity tint.
	scale := colorScaleRGBA(tint.RGBA())
	if ui.game.sprites.HasSprite("theme_hero_card") {
		op := &ebiten.DrawImageOptions{ColorScale: scale}
		uiDrawImageScaled(screen, ui.game.sprites.GetSprite("theme_hero_card"), float64(r.x), float64(r.y), float64(r.w), float64(r.h), op)
	} else {
		drawFilledRect(screen, r.x, r.y, r.w, r.h, interfacePanelFill)
		drawFilledRect(screen, r.x+3, r.y+r.h*371/496-1, r.w-6, 2, tint)
	}
	// Keep the exact rarity colour on the rail and tint the silver corner art.
	box := layoutRect(r)
	rail, weight := framePixels(box, uiScaleOf(screen), cardFrame, false)
	drawRailPixels(screen, rail, weight, tint)
	restore := ui.useMetal(frameSilver)
	ui.drawOrnaments(screen, cardFrame, box, controlCornerSize(box), decorAllCorners, scale)
	restore()
	picture := heroCardPortraitRect(r)
	ui.drawPortraitCover(screen, ui.game.bigPortraitName(hero.char), picture.x, picture.y, picture.w, picture.h)
	// The card stock's name plate: below its divider (source row 371) and above
	// the bottom inset (491). A line cut to the card shows in full on hover.
	plateTop, plateBottom := r.y+r.h*371/496, r.y+r.h*491/496
	drawCenteredBlock(screen, []string{hero.char.Name, hero.char.Class.String()}, layoutRect{r.x + 4, plateTop, r.w - 8, plateBottom - plateTop},
		color.RGBA{242, 232, 210, 255}, color.RGBA{201, 199, 194, 255})
	symbol := "theme_rarity_" + rarity
	if rarity == "legendary" {
		symbol = "theme_rarity_gem"
	}
	if ui.game.sprites.HasSprite(symbol) {
		drawImageScaled(screen, ui.game.sprites.GetSprite(symbol), r.x+r.w-28, r.y+6, 24, 36)
	}

}

const (
	heroCardSelectionGlowSpread = 10
	heroCardSelectionGlowPeak   = 92
)

// heroCardSelectionGlowTint is the cool highlight of a picked hero card.
var heroCardSelectionGlowTint = color.RGBA{145, 190, 255, 255}

// drawHeroCardSelectionGlow rings a picked card with the shared soft halo
// (ui_helpers.go) - the same generator the party HUD's progression badges use.
func drawHeroCardSelectionGlow(screen *ebiten.Image, r rect) {
	drawSoftGlowAround(screen, r.x, r.y, r.w, r.h,
		heroCardSelectionGlowSpread, heroCardSelectionGlowTint, heroCardSelectionGlowPeak, 1)
}

// drawHeroDetailPanel renders the full stat/skill/equipment sheet for one
// hero under its portrait.
func (ui *UISystem) drawHeroDetailPanel(screen *ebiten.Image, hero *pcHero, panel, portrait rect) {
	ui.drawThemeFrame(screen, panel.x, panel.y, panel.w, panel.h)
	ui.drawCornerDecor(screen, layoutRect(panel), decorAllCorners)
	ui.drawTopInlay(screen, layoutRect(panel), lozengeInlay)
	if hero == nil {
		drawCenteredUIText(screen, "Select a hero", panel.x, panel.y, panel.w, panel.h)
		return
	}
	c := hero.char

	ui.drawPortraitCover(screen, ui.game.bigPortraitName(c), portrait.x, portrait.y, portrait.w, portrait.h)

	pc := ui.game.partyCreate
	if pc.detailScrollHero != hero {
		pc.detailScrollHero = hero
		pc.detailScroll = 0
	}
	tx := panel.x + heroDetailTextInset
	textTop := portrait.y + portrait.h + 8
	contentBottom := panel.y + panel.h - 24
	ty := textTop - pc.detailScroll
	line := func(s string, col color.Color) {
		for _, text := range wrapUIText(s, heroDetailTextWidth(panel)) {
			if ty >= textTop && ty+uiTextCharHeight <= contentBottom {
				drawUITextColored(screen, text, tx, ty, col)
			}
			ty += 16
		}
	}
	// Text right edge mirrors the left inset. wrapTokens packs
	// tokens so the DRAWN string (prefix + content) fits, measuring the prefix the
	// caller adds - otherwise lists run past the frame's right border. A token
	// with a tooltip opens it once the pointer rests on it.
	maxLineW := heroDetailTextWidth(panel)
	mouseX, mouseY := uiCursorPosition()
	hoverable := pc.drag == nil && pc.pending == nil
	wrapTokens := func(prefix, cont string, tokens []heroDetailToken, col color.Color) {
		budget := maxLineW - uiTextWidth(cont)
		if pb := maxLineW - uiTextWidth(prefix); pb < budget {
			budget = pb
		}
		texts := make([]string, len(tokens))
		for i, t := range tokens {
			texts[i] = t.text
		}
		for row, group := range packTokens(texts, budget) {
			lead := cont
			if row == 0 {
				lead = prefix
			}
			drawn := lead
			for n, piece := range group {
				if n > 0 {
					drawn += ", "
				}
				token := tokens[piece.token]
				x := tx + uiTextWidth(drawn)
				drawn += piece.text
				visible := ty >= textTop && ty+uiTextCharHeight <= contentBottom
				if hoverable && visible && token.tooltip != nil &&
					isMouseHoveringBox(mouseX, mouseY, x, ty, x+uiTextWidth(piece.text), ty+16) &&
					ui.dwelled(token.key) {
					token.tooltip(mouseX+16, mouseY+8)
				}
			}
			line(drawn, col)
		}
	}
	// keywordText draws authored prose with its highlighted keywords.
	keywordText := func(prose string, plain color.Color) {
		spans, err := config.ParseKeywordMarkup(prose)
		if err != nil {
			spans = []config.KeywordSpan{{Text: prose}}
		}
		for _, row := range wrapKeywordText(spans, maxLineW) {
			if ty >= textTop && ty+uiTextCharHeight <= contentBottom {
				drawKeywordLine(screen, row, tx, ty, plain)
			}
			ty += 16
		}
	}
	white := keywordPlainText
	gold := color.RGBA{220, 200, 140, 255}
	grey := color.RGBA{160, 160, 175, 255}

	race := ui.game.config.Characters.Races["human"].Name
	if r, ok := ui.game.config.Characters.Races[c.Race]; ok {
		race = r.Name
	}
	line(fmt.Sprintf("%s - %s %s", c.Name, race, c.Class.String()), gold)
	for _, paragraph := range character.HeroPitch(c, ui.game.config) {
		keywordText(paragraph, white)
		ty += 4
	}
	line(fmt.Sprintf("Level %d   HP %d/%d   SP %d/%d", c.Level, c.HitPoints, c.MaxHitPoints, c.SpellPoints, c.MaxSpellPoints), white)
	ty += 4

	might, intellect, personality, endurance, accuracy, speed, luck := c.GetEffectiveStats()
	line(fmt.Sprintf("Might %2d   Intellect %2d", might, intellect), white)
	line(fmt.Sprintf("Person. %2d  Endurance %2d", personality, endurance), white)
	line(fmt.Sprintf("Accuracy %2d  Speed %2d  Luck %2d", accuracy, speed, luck), white)
	ty += 4

	line("Equipment:", gold)
	for _, slot := range items.DisplayEquipSlots {
		if it, ok := c.Equipment[slot]; ok {
			line("  "+it.Name, grey)
		}
	}
	ty += 4

	if len(c.Skills) > 0 {
		var skills []heroDetailToken
		for st, sk := range c.Skills {
			text := masteryTooltipRowsForSkill(st)
			skills = append(skills, heroDetailToken{
				text: st.MasteryLabel(sk.Mastery),
				key:  "party_create_skill:" + st.String(),
				tooltip: func(x, y int) {
					ui.queueCardTooltip(text, nil, nil, nil, "", x, y)
				},
			})
		}
		sort.Slice(skills, func(i, j int) bool { return skills[i].text < skills[j].text })
		line("Skills:", gold)
		wrapTokens("  ", "  ", skills, grey)
	}

	hasMagic := false
	for _, id := range character.AllMagicSchools {
		if _, ok := c.MagicSchools[id]; ok {
			hasMagic = true
			break
		}
	}
	if hasMagic {
		line("Magic:", gold)
		for _, id := range character.AllMagicSchools {
			ms, ok := c.MagicSchools[id]
			if !ok {
				continue
			}
			label := humanizeKey(string(id))
			if len(ms.KnownSpells) == 0 {
				line("  "+label, grey)
				continue
			}
			var known []heroDetailToken
			for _, sid := range ms.KnownSpells {
				token := heroDetailToken{text: humanizeKey(string(sid)), key: "party_create_spell:" + string(sid)}
				if def, err := spells.GetSpellDefinitionByID(sid); err == nil && def.Name != "" {
					token.text = def.Name
				}
				if item, err := spells.CreateSpellItem(sid); err == nil {
					token.tooltip = func(x, y int) {
						lines := GetItemTooltipRows(item, c, ui.game.combat, tooltipDetailHeld())
						ui.queueItemTooltip(lines, item, c, x, y)
					}
				}
				known = append(known, token)
			}
			wrapTokens("  "+label+": ", "      ", known, grey)
		}
	}
	pc.detailMaxScroll = max(0, ty+pc.detailScroll-contentBottom)
	pc.detailScroll = min(pc.detailScroll, pc.detailMaxScroll)
	if pc.detailMaxScroll > 0 {
		drawCenteredUIText(screen, uitext.Text("ui.scroll_details"), panel.x+8, panel.y+panel.h-22, panel.w-16, 18)
	}

}

// heroDetailToken is one entry of a comma-joined detail list; key names it
// for the hover dwell and tooltip, when set, queues its card.
type heroDetailToken struct {
	text    string
	key     string
	tooltip func(x, y int)
}

// tokenPiece is the part of a token one line draws; a token wider than the
// line spans several.
type tokenPiece struct {
	token int
	text  string
}

// packTokens packs comma-joined tokens into lines that fit maxPx.
func packTokens(tokens []string, maxPx int) [][]tokenPiece {
	var lines [][]tokenPiece
	curText := ""
	for i, t := range tokens {
		pieces := []string{t}
		if uiTextWidth(t) > maxPx {
			pieces = wrapUIText(t, maxPx)
		}
		for n, text := range pieces {
			piece := tokenPiece{i, text}
			if joined := curText + ", " + text; n == 0 && curText != "" && uiTextWidth(joined) <= maxPx {
				lines[len(lines)-1] = append(lines[len(lines)-1], piece)
				curText = joined
			} else {
				lines, curText = append(lines, []tokenPiece{piece}), text
			}
		}
	}
	return lines
}

// Class overrides live beside the class definition. Standard classes derive
// their display rarity from race; gameplay progression never reads this value.
func (hero *pcHero) cardRarity(cfg *config.Config) string {
	if rarity := cfg.Characters.Classes[hero.entry.Class].CardRarity; rarity != "" {
		return rarity
	}
	return cmp.Or(cfg.Characters.Races[hero.entry.Race].CardRarity, "common")
}

func heroCardPortraitRect(r rect) rect {
	pad := max(6, r.w*20/320)
	return rect{r.x + pad, r.y + pad, r.w - 2*pad, r.h*73/100 - pad}
}
