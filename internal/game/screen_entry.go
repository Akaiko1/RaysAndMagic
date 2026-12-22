package game

import (
	"image/color"
	"math"
	"strings"
	uitext "ugataima/assets/text"

	"github.com/hajimehoshi/ebiten/v2"
)

// Entry menu composition shares its frame masters with in-game menus. Labels
// and hitboxes stay independent of art, and backdrops preserve their aspect.

// entryButtonDefs is built once at startup - the action closures take *MMGame as
// a parameter (capture-free), so the slice is safe to share across frames.
var entryButtonDefs = []menuChoice{
	{"start", func() string { return uitext.Text("ui.menu_start_game") }, func(g *MMGame) { g.enterPartyCreate() }},
	{"load", func() string { return uitext.Text("ui.save_heading_load") }, func(g *MMGame) { g.openEntryLoad() }},
	{"scores", func() string { return uitext.Text("ui.menu_top_scores") }, func(g *MMGame) { g.entryMenuMode = EntryMenuScores }},
	{"achievements", func() string { return uitext.Text("ui.menu_achievements") }, func(g *MMGame) { g.entryMenuMode = EntryMenuAchievements }},
	{"statistics", func() string { return uitext.Text("ui.menu_statistics") }, func(g *MMGame) {
		g.entryMenuMode = EntryMenuStatistics
	}},
	{"settings", func() string { return uitext.Text("ui.settings") }, func(g *MMGame) {
		g.entryMenuMode = EntryMenuSettings
		g.beginAudioSettings()
	}},
	{"quit", func() string { return uitext.Text("ui.menu_quit") }, func(g *MMGame) { g.exitRequested = true }},
}

// openEntryLoad opens the title screen's save list on its first row.
func (g *MMGame) openEntryLoad() {
	g.entryMenuMode, g.slotSelection, g.savePage = EntryMenuLoad, 0, 0
}

func entryButtons() []menuChoice { return entryButtonDefs }

const (
	minimumWindowHeight = 360
	entryWindowSideGap  = 20
	entryBottomGap      = 30
	entryCompactLogoH   = 56
	entryCompactTopGap  = 12
	entryCompactBtnGap  = 8

	entryWorldBackdrop = "theme_background_world"
	entryLogoW         = 460
	entryLogoH         = 140
	entryButtonW       = 280
	entryButtonH       = 52
	entryButtonGap     = 16
	entryButtonTopGap  = 40
	entryButtonMinH    = 32
	// The gold frame and its corner decor reach this far past the button stack.
	entryButtonFramePad = 20
	entryButtonDecorPad = 28 // reserved space around the stack, including trim
)

// MinimumWindowSize keeps the full root menu usable and grows automatically
// if another root button is added.
func MinimumWindowSize() (int, int) {
	buttons := entryButtons()
	buttonCount := len(buttons)
	fixedContentW := max(tavernDialogWidth, tabbedMenuPanelW, settingsMenuPanelW, entryLoadPanelW, mainMenuPanelW)
	fixedContentH := max(tavernDialogHeight, tabbedMenuPanelH, settingsMenuPanelH, entryLoadPanelH, mainMenuPanelH)
	buttonStackH := buttonCount*entryButtonMinH + max(0, buttonCount-1)*entryCompactBtnGap
	requiredH := entryWindowSideGap + entryCompactLogoH + entryCompactTopGap + buttonStackH + entryBottomGap
	return fixedContentW + 2*entryWindowSideGap, max(minimumWindowHeight, fixedContentH+2*entryWindowSideGap, requiredH)
}

type entryMenuRootLayout struct {
	logoX        int
	logoY        int
	logoW        int
	logoH        int
	buttonX      int
	buttonStartY int
	buttonW      int
	buttonH      int
	buttonGap    int
}

func makeEntryMenuRootLayout(w, h int) entryMenuRootLayout {
	buttons := entryButtons()
	logoW, logoH := entryLogoW, entryLogoH
	buttonW, buttonH, buttonGap := entryButtonW, entryButtonH, entryButtonGap
	if maxLogoW := max(1, w-2*entryWindowSideGap); logoW > maxLogoW {
		logoW = maxLogoW
		logoH = entryLogoH * logoW / entryLogoW
	}
	logoY := entryWindowSideGap
	buttonTopGap := entryButtonTopGap
	totalButtonsH := len(buttons)*buttonH + (len(buttons)-1)*buttonGap
	buttonStartY := logoY + logoH + buttonTopGap

	// Compact both the logo and controls on short resizable windows instead of
	// clamping the full-height button stack upward over the logo.
	if buttonStartY+totalButtonsH > h-entryBottomGap {
		logoY = entryWindowSideGap
		minButtonStackH := len(buttons)*entryButtonMinH + (len(buttons)-1)*entryCompactBtnGap
		maxLogoHForFit := h - logoY - entryCompactTopGap - minButtonStackH - entryBottomGap
		logoH = min(logoH, max(1, min(max(entryCompactLogoH, h/6), maxLogoHForFit)))
		logoW = entryLogoW * logoH / entryLogoH
		buttonTopGap = entryCompactTopGap
		buttonGap = entryCompactBtnGap
		available := h - logoY - logoH - buttonTopGap - entryBottomGap - (len(buttons)-1)*buttonGap
		buttonH = max(entryButtonMinH, min(entryButtonH, available/len(buttons)))
	}
	buttonW = min(buttonW, max(1, w-2*entryWindowSideGap))
	stackH := len(buttons)*buttonH + (len(buttons)-1)*buttonGap
	// The logo and the framed button stack are one block, centred vertically
	// by what is actually drawn: from the logo's top (or the frame decor's, if
	// a compact gap lets it reach higher) to the bottom of the frame decor.
	stackTop := logoH + buttonTopGap // relative to the logo's top
	blockTop := min(0, stackTop-entryButtonDecorPad)
	blockH := stackTop + stackH + entryButtonDecorPad - blockTop
	logoY = max(0, (h-blockH)/2) - blockTop
	buttonStartY = logoY + stackTop
	return entryMenuRootLayout{
		logoX:        (w - logoW) / 2,
		logoY:        logoY,
		logoW:        logoW,
		logoH:        logoH,
		buttonX:      (w - buttonW) / 2,
		buttonStartY: buttonStartY,
		buttonW:      buttonW,
		buttonH:      buttonH,
		buttonGap:    buttonGap,
	}
}

// button is the i-th root button's box.
func (l entryMenuRootLayout) button(i int) layoutRect {
	return layoutRect{l.buttonX, l.buttonStartY + i*(l.buttonH+l.buttonGap), l.buttonW, l.buttonH}
}

// consumeEntryMenuRootReleaseAt handles root buttons after the button is
// released. A press sampled while macOS is still settling a fullscreen/focus
// transition can carry a stale cursor position even though the release has the
// correct one. Root-menu buttons therefore confirm from the release point.
// Clear the stale press so it cannot leak into the newly opened screen.
func (g *MMGame) consumeEntryMenuRootReleaseAt(x, y int) bool {
	armed := g.entryMenuRootPressArmed
	g.entryMenuRootPressArmed = false
	if g.entryMenuMode != EntryMenuRoot || !armed {
		return false
	}
	layout := makeEntryMenuRootLayout(g.config.GetScreenWidth(), g.config.GetScreenHeight())
	for i, button := range entryButtons() {
		r := layout.button(i)
		if !isMouseHoveringBox(x, y, r.x, r.y, r.right(), r.bottom()) {
			continue
		}
		g.mouseLeftClicks = g.mouseLeftClicks[:0]
		button.action(g)
		return true
	}
	return false
}

// updateEntryMenu handles input for the entry menu.
func (g *MMGame) updateEntryMenu(pressed func(ebiten.Key) bool) {
	if pressed(ebiten.KeyEscape) {
		g.entryMenuRootPressArmed = false
		if g.entryMenuMode != EntryMenuRoot {
			if g.entryMenuMode == EntryMenuSettings {
				g.closeAudioSettings()
			} else {
				g.entryMenuMode = EntryMenuRoot
			}
		}
		return
	}
	if g.entryMenuMode == EntryMenuSettings {
		g.updateAudioSettingsKeys(pressed)
		return
	}
	if g.entryMenuMode == EntryMenuStatistics {
		g.updatePlayerStatisticsKeys(pressed)
		return
	}
	if g.entryMenuMode == EntryMenuLoad {
		if pressed(ebiten.KeyLeft) {
			g.flipSavePage(-1)
		}
		if pressed(ebiten.KeyRight) {
			g.flipSavePage(1)
		}
	}
	if g.entryMenuMode == EntryMenuAchievements {
		g.updateAchievementsKeys(pressed)
	}
	if g.entryMenuMode == EntryMenuScores {
		g.stepHighScoreSelection(pressed)
	}
}

// updateEntryMenuPointer retains release activation for the displayed root.
func (g *MMGame) updateEntryMenuPointer() {
	if pointerLeftJustPressed() {
		g.entryMenuRootPressArmed = g.entryMenuMode == EntryMenuRoot
	}
	if pointerLeftJustRelease() {
		x, y := pointerPosition()
		if g.consumeEntryMenuRootReleaseAt(x, y) {
			return
		}
	}
}

// returnToMainMenu leaves the current game and shows the title screen - the
// in-game ESC menu's "Main Menu" option. It does NOT quit the app (the title
// screen's own "Quit" does). The world/party stay in memory but aren't drawn
// while on the title; Start/Load from the title replaces them.
func (g *MMGame) returnToMainMenu() {
	g.abandonClassic()
	g.pendingWard = nil
	g.activeNotice = nil
	g.cancelCampPresentation()
	if g.mainMenuMode == MenuSettings || g.entryMenuMode == EntryMenuSettings {
		g.closeAudioSettings()
	}
	g.clearFocusMode()
	g.closeMainMenu()
	g.closeConversation()
	g.entryMenuMode = EntryMenuRoot
	g.appScreen = AppScreenMainMenu
}

// enterPartyCreate switches to the party-creation screen, building the hero pool.
func (g *MMGame) enterPartyCreate() {
	g.partyCreate = newPartyCreateState(g.config)
	g.appScreen = AppScreenPartyCreate
}

func (ui *UISystem) drawEntryMenuScreen(screen *ebiten.Image) {
	g := ui.game
	w := g.config.GetScreenWidth()
	h := g.config.GetScreenHeight()

	plate := ui.drawScreenBackdrop(screen, w, h, entryWorldBackdrop)
	if plate.w > 0 {
		ui.drawEntryScenery(screen, plate)
	}

	switch g.entryMenuMode {
	case EntryMenuRoot:
		ui.drawEntryMenuRoot(screen, w, h)
	case EntryMenuLoad:
		ui.drawEntryLoadList(screen, w, h)
	case EntryMenuScores:
		ui.drawOverlay(screen, ui.drawHighScoresOverlay)
		ui.drawQueuedTooltips(screen)
	case EntryMenuStatistics:
		ui.drawPlayerStatistics(screen, w, h)
	case EntryMenuAchievements:
		ui.drawAchievementsScreen(screen, w, h)
	case EntryMenuSettings:
		ui.drawEntryAudioSettings(screen, w, h)
	}
}

func (ui *UISystem) drawEntryMenuRoot(screen *ebiten.Image, w, h int) {
	g := ui.game
	ui.onDisplayedInput(uiCommandPointer, layoutRect{}, g.updateEntryMenuPointer)
	layout := makeEntryMenuRootLayout(w, h)

	// Logo / title.
	if g.sprites.HasSprite("title_logo") {
		// Fit the painting inside the existing logo slot. The art's aspect
		// ratio must never move the buttons or change the compact breakpoint.
		logo := g.sprites.GetSprite("title_logo")
		if logo != nil {
			b := logo.Bounds()
			scale := math.Min(float64(layout.logoW)/float64(b.Dx()), float64(layout.logoH)/float64(b.Dy()))
			lw, lh := int(math.Round(float64(b.Dx())*scale)), int(math.Round(float64(b.Dy())*scale))
			drawImageScaled(screen, logo, (w-lw)/2, layout.logoY+(layout.logoH-lh)/2, lw, lh)
		}
	} else {
		ui.drawBigCenteredText(screen, strings.ToUpper(g.config.Display.WindowTitle), w/2, layout.logoY+layout.logoH/2-14, color.RGBA{230, 220, 180, 255})
	}

	stackH := len(entryButtons())*layout.buttonH + (len(entryButtons())-1)*layout.buttonGap
	fp := entryButtonFramePad
	frame := layoutRect{layout.buttonX - fp, layout.buttonStartY - fp, layout.buttonW + 2*fp, stackH + 2*fp}
	ui.drawFrameArt(screen, ui.metal, panelFrame, frame, ebiten.ColorScale{})
	ui.drawCornerDecor(screen, frame, decorAllCorners)
	ui.drawBottomInlay(screen, frame)

	// Vertical stack of buttons, centered.
	mouseX, mouseY := uiCursorPosition()
	for i, b := range entryButtons() {
		r := layout.button(i)
		hover := isMouseHoveringBox(mouseX, mouseY, r.x, r.y, r.right(), r.bottom())
		ui.drawMenuButton(screen, b.label(), r.x, r.y, r.w, r.h, hover)
	}
}

// entryLoadPanelRect is the title Load page's panel.
func entryLoadPanelRect(screenW, screenH int) layoutRect {
	return centeredRect(screenW, screenH, entryLoadPanelW, entryLoadPanelH)
}

// drawEntryLoadList is the title screen's Load page: the shared save list in
// the title's own frame, a click loads a row, and Back returns to the root.
func (ui *UISystem) drawEntryLoadList(screen *ebiten.Image, w, h int) {
	defer ui.useMetal(frameSilver)()
	g := ui.game
	l := entrySaveListLayout(w, h)
	ui.drawThemeFrame(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h)
	ui.drawCornerDecor(screen, l.panel, decorTopCorners)
	ui.drawTopInlay(screen, l.panel, lozengeInlay)
	mouseX, mouseY := uiCursorPosition()
	// Only a row a click would load takes the hover frame.
	hovered := l.rowAt(mouseX, mouseY)
	if hovered >= 0 && !GetSaveRowSummary(g.pageSaveRow(hovered)).Exists {
		hovered = -1
	}
	ui.drawSaveList(screen, l, uitext.Text("ui.save_heading_load"), hovered, false)
	// An empty row on the title stays inert: no log is shown to explain it.
	ui.saveListInput(l, func(i int) {
		if row := g.pageSaveRow(i); GetSaveRowSummary(row).Exists && g.loadSaveRow(row) {
			g.entryMenuMode = EntryMenuRoot
			g.appScreen = AppScreenInGame
		}
	}, nil)
	drawRightUIText(screen, clipUIText(entryLoadHint(), l.title.right()-l.back.right()-16), l.title.right(), l.hintY, gameplayInk.muted)
	ui.drawBackButton(screen, l.back.x, l.back.y, func() { g.entryMenuMode = EntryMenuRoot })
	ui.drawSaveRowHoverTooltip(screen, l)
}

// ---------------------------------------------------------------------------
// Shared menu-screen drawing helpers (also used by the party-creation screen).
// ---------------------------------------------------------------------------

func drawBackdropImage(screen, src *ebiten.Image, w, h int) layoutRect {
	b := src.Bounds()
	scale := math.Max(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	dw, dh := int(math.Ceil(float64(b.Dx())*scale)), int(math.Ceil(float64(b.Dy())*scale))
	plate := layoutRect{(w - dw) / 2, (h - dh) / 2, dw, dh}
	drawImageScaled(screen, src, plate.x, plate.y, plate.w, plate.h)
	return plate
}

func (ui *UISystem) drawScreenBackdrop(screen *ebiten.Image, w, h int, spriteKey string) layoutRect {
	if ui.game.sprites.HasSprite(spriteKey) {
		if src := ui.game.sprites.GetSprite(spriteKey); src != nil {
			return drawBackdropImage(screen, src, w, h)
		}
	}
	// Placeholder gradient: a few horizontal bands from deep blue to near-black.
	bands := 8
	for i := 0; i < bands; i++ {
		t := float64(i) / float64(bands)
		c := color.RGBA{
			R: uint8(18 + 10*(1-t)),
			G: uint8(18 + 14*(1-t)),
			B: uint8(40 + 26*(1-t)),
			A: 255,
		}
		drawFilledRect(screen, 0, i*h/bands, w, h/bands+1, c)
	}
	return layoutRect{}
}

// Content keeps the original clearance from the menu edges.
const (
	menuFrameInset  = 44
	menuBackButtonW = 110
	menuBackButtonH = 30
)

// drawMenuButton uses one resizable face; labels and hitboxes stay in code.
func (ui *UISystem) drawMenuButton(screen *ebiten.Image, label string, x, y, w, h int, hover bool) {
	ui.drawButtonFrame(screen, x, y, w, h, hover)
	buttonText.centered(screen, label, x, y, w, h, color.White)
}

// labelButtonLook is where a label button's label sits inside its frame and
// how a disabled one is veiled; each screen keeps its own.
type labelButtonLook struct {
	labelSide, labelTop int // label inset from each side and from the top
	veilInset           int
	veilAlpha           uint8
	veilUnderLabel      bool // the veil dims the frame and leaves the label bright
}

var (
	plainButtonLook    = labelButtonLook{veilInset: 1, veilAlpha: 100}
	pagerButtonLook    = labelButtonLook{labelTop: 2, veilInset: 2, veilAlpha: 100, veilUnderLabel: true}
	rareBookButtonLook = labelButtonLook{labelSide: 3, veilInset: 2, veilAlpha: 105}
)

// drawLabelButton is the labelled button with a disabled state: it lights on
// hover and clicks only while live (its layer owns the input) and enabled;
// a disabled one wears the look's veil.
func (ui *UISystem) drawLabelButton(screen *ebiten.Image, r layoutRect, look labelButtonLook, label string, enabled, live bool, action func()) {
	mx, my := pointerPosition()
	active := live && enabled
	ui.drawButtonFrame(screen, r.x, r.y, r.w, r.h, active && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()))
	veil := func() {
		if !enabled {
			in := look.veilInset
			drawFilledRect(screen, r.x+in, r.y+in, r.w-2*in, r.h-2*in, color.RGBA{0, 0, 0, look.veilAlpha})
		}
	}
	if look.veilUnderLabel {
		veil()
	}
	buttonText.centered(screen, label, r.x+look.labelSide, r.y+look.labelTop, r.w-2*look.labelSide, r.h-look.labelTop, color.White)
	if !look.veilUnderLabel {
		veil()
	}
	ui.onClick(r, active, action)
}

// drawBigCenteredText draws a label horizontally centered at cx.
func (ui *UISystem) drawBigCenteredText(screen *ebiten.Image, text string, cx, y int, col color.Color) {
	// Emphasis comes from centering at the UI font's one size. (Art replaces
	// this via title_logo.)
	x := cx - uiTextWidth(text)/2
	drawUITextColored(screen, text, x, y, col)
}

// drawBackButton draws a small "Back" button at (x,y) and runs onClick when hit.
func (ui *UISystem) drawBackButton(screen *ebiten.Image, x, y int, onClick func()) {
	mouseX, mouseY := uiCursorPosition()
	hover := isMouseHoveringBox(mouseX, mouseY, x, y, x+menuBackButtonW, y+menuBackButtonH)
	ui.drawMenuButton(screen, uitext.Text("ui.back_esc"), x, y, menuBackButtonW, menuBackButtonH, hover)
	ui.onClick(layoutRect{x, y, menuBackButtonW, menuBackButtonH}, true, onClick)
}
