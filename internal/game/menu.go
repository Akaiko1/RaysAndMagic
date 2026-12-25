package game

import (
	"errors"
	uitext "ugataima/assets/text"
)

// ErrExit is returned from the game loop to request a clean exit
var ErrExit = errors.New("exit game")

// Save-slot menu layout. The menus show saveRowsPerPage rows across
// savePageCount pages. Global row 0 is the shared Autosave (written on travel
// to another map and on each stash transfer) and row 1 the Quicksave (F5);
// the game writes both and the menus only load them. Rows 2.. are the manual
// slots: row r is "Slot r-1" in save{r-1}.json, so existing saves keep their
// slot numbers.
const (
	saveRowsPerPage = 7
	saveNameMaxLen  = 24 // letters of a save's own name
	savePageCount   = 4
	saveRowCount    = saveRowsPerPage * savePageCount
	autosaveRow     = 0
	quicksaveRow    = 1
	firstManualRow  = 2
	autosaveFile    = "autosave.json"
	quicksaveFile   = "quicksave.json"

	// The save/load slot list (saveListLayout): a heading, two-line rows, the
	// pager and a hint. The ESC panel and the title Load panel wrap the same
	// body in their own frames.
	saveListTitleH   = 34
	saveListRowH     = 38
	saveListPitch    = 42
	saveListPagerW   = 96
	saveListPagerH   = 26
	saveListGap      = 10
	saveListContentW = 500
	saveListBodyH    = saveListTitleH + saveListGap + saveRowsPerPage*saveListPitch - (saveListPitch - saveListRowH) + saveListGap + saveListPagerH
	saveMenuInset    = 20
	saveMenuPanelW   = saveListContentW + 2*saveMenuInset
	saveMenuPanelH   = saveListBodyH + saveListGap + uiTextCharHeight + 2*saveMenuInset
	entryLoadPanelW  = saveListContentW + 2*menuFrameInset
	entryLoadPanelH  = saveListBodyH + saveListGap + menuBackButtonH + 2*menuFrameInset

	// Main-menu panel + option-list layout (its own size, distinct from the
	// save/load panel). Shared by the draw code and the input hit-testing.
	mainMenuPanelW     = 280
	mainMenuPanelH     = 310
	mainMenuListTopY   = 56
	mainMenuRowPitch   = 32
	settingsMenuPanelW = 720
	settingsMenuPanelH = 510

	// menuRowHeight is the highlight/hitbox height of one Main-menu option
	// (see menuRowRect).
	menuRowHeight = 28
)

// menuPanelSize returns the panel dimensions for a main-menu mode. Shared by the
// draw code (drawMainMenu) and the input hit-testing (handleMainMenuInput) so
// the drawn panel and its click regions can't drift.
func menuPanelSize(mode MainMenuMode, screenW, screenH int) (w, h int) {
	if mode == MenuMain {
		return mainMenuPanelW, mainMenuPanelH
	}
	if mode == MenuControlTips {
		return controlTipsPanelSize(screenW, screenH)
	}
	if mode == MenuSettings {
		return settingsMenuPanelW, settingsMenuPanelH
	}
	return saveMenuPanelW, saveMenuPanelH
}

// menuRowRect is the box of row i of the Main-menu option list, for drawing,
// hover and clicks. The first row's top is startY-4 below py; pitch is the
// row spacing.
func menuRowRect(px, py, panelW, startY, pitch, i int) pagerRect {
	y := py + startY + i*pitch
	return pagerRect{px + 16, y - 4, px + panelW - 16, y - 4 + menuRowHeight}
}

// saveRowIsLoadOnly reports whether a row is one the game writes itself (the
// Autosave or the Quicksave): the menus load it but never save, rename,
// archive or restore into it.
func saveRowIsLoadOnly(row int) bool { return row == autosaveRow || row == quicksaveRow }

// saveRowIsSlot reports whether row is a row of the save menus.
func saveRowIsSlot(row int) bool { return row >= 0 && row < saveRowCount }

// pageSaveRow is the global save-row index of row i of the current page.
func (g *MMGame) pageSaveRow(i int) int { return g.savePage*saveRowsPerPage + i }

// selectedSaveRow is the global save-row index the save/load menu cursor
// (slotSelection, a row of the page) points at.
func (g *MMGame) selectedSaveRow() int { return g.pageSaveRow(g.slotSelection) }

// flipSavePage turns the save list one page either way, wrapping at both ends.
func (g *MMGame) flipSavePage(step int) {
	g.savePage = (g.savePage + step + savePageCount) % savePageCount
}

// saveListOpen reports whether a save list is shown, in the game or on the
// title.
func (g *MMGame) saveListOpen() bool {
	return g.mainMenuOpen && (g.mainMenuMode == MenuSaveSelect || g.mainMenuMode == MenuLoadSelect) || g.entryMenuMode == EntryMenuLoad
}

// followSaveList writes the page when a save list closes, once an Update. A
// write that fails is tried again when the next one closes, and at Shutdown.
func (g *MMGame) followSaveList() {
	open := g.saveListOpen()
	if g.saveListWasOpen && !open {
		g.keepSavePage()
	}
	g.saveListWasOpen = open
}

// keepSavePage writes the page the save lists were left on, for the next start.
func (g *MMGame) keepSavePage() {
	if g.savePage != g.savePageKept {
		g.displaySettingsDirty = true
		g.saveDisplayPreferences()
	}
}

// saveRowLabel is the slot's display name ("Autosave", "Quicksave" or "Slot N").
func saveRowLabel(row int) string {
	switch row {
	case autosaveRow:
		return uitext.Text("ui.save_autosave")
	case quicksaveRow:
		return uitext.Text("ui.save_quicksave")
	}
	return uitext.Text("ui.save_slot", manualSlotNumber(row))
}

// manualSlotNumber is the number a manual save row shows and its file carries.
func manualSlotNumber(row int) int { return row - firstManualRow + 1 }

// menuChoice is one button of the ESC menu or the title menu: text reads its
// label from the catalog when drawn; action runs when the button is picked
// (the ESC menu by click or Enter, the title menu on release).
type menuChoice struct {
	key    string
	text   func() string
	action func(*MMGame)
}

func (o menuChoice) label() string { return o.text() }

// mainMenuOptions owns each ESC-menu label and its action. "Main Menu" returns
// to the title screen rather than quitting the application.
var mainMenuOptions = []menuChoice{
	{key: "continue", text: func() string { return uitext.Text("ui.menu_continue") }, action: func(g *MMGame) { g.closeMainMenu() }},
	{key: "save", text: func() string { return uitext.Text("ui.menu_save") }, action: func(g *MMGame) { g.openSaveLoad(MenuSaveSelect) }},
	{key: "load", text: func() string { return uitext.Text("ui.menu_load") }, action: func(g *MMGame) { g.openSaveLoad(MenuLoadSelect) }},
	{key: "scores", text: func() string { return uitext.Text("ui.menu_high_scores") }, action: func(g *MMGame) { g.showHighScores = true }},
	{key: "settings", text: func() string { return uitext.Text("ui.settings") }, action: func(g *MMGame) {
		g.mainMenuMode = MenuSettings
		g.beginAudioSettings()
	}},
	{key: "control_tips", text: func() string { return uitext.Text("ui.control_tips") }, action: func(g *MMGame) {
		g.mainMenuMode = MenuControlTips
		g.controlTipsScroll = 0
	}},
	{key: "main_menu", text: func() string { return uitext.Text("ui.menu_main_menu") }, action: func(g *MMGame) { g.leaveTimeline(g.returnToMainMenu) }},
}
