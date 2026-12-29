package game

import (
	"image/color"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"

	"github.com/hajimehoshi/ebiten/v2"
)

// drawOverlayInterfaces draws overlay interfaces like menus and dialogs.
//
// CLICKS RESOLVE TOP-DOWN, DRAWING RUNS BOTTOM-UP. The map overlay opens from a
// quest item inside the character hub, so it floats ABOVE a hub that stays open:
// its close button lands on top of the hub's bag filter tabs. Handling its input
// first is what keeps that button clickable - the hub's own handlers would
// otherwise consume the click while drawing underneath.
func (ui *UISystem) drawOverlayInterfaces(screen *ebiten.Image) {
	if ui.game.menuOpen {
		ui.drawTabbedMenu(screen)
	}

	// Draw main menu (ESC)
	if ui.game.mainMenuOpen {
		ui.drawOverlay(screen, ui.drawMainMenu)
	}

	// Draw dialog if active
	if ui.game.dialogActive {
		if offer := ui.game.pendingQuestOffer; offer != nil {
			ui.drawOverlay(screen, func(dst *ebiten.Image) {
				ui.drawIllustratedChoice(dst, offer.choice, ui.topModalLayer() == modalLayerQuestOffer, ui.game.resolveQuestOffer)
			})
		} else {
			ui.drawOverlay(screen, ui.drawNPCDialog)
		}
		if ui.game.pendingLesson != nil {
			ui.drawOverlay(screen, ui.drawLessonPicker)
		}
		if ui.game.trinketSaleOpen {
			ui.drawOverlay(screen, ui.drawTrinketSale)
		}
	}

	if ui.game.mapOverlayOpen {
		ui.drawOverlay(screen, ui.drawMapOverlay)
	}
}

// drawMainMenu renders the ESC main menu overlay
func (ui *UISystem) drawMainMenu(screen *ebiten.Image) {
	ui.registerDisplayedModalMouse((*InputHandler).handleMainMenuMouseInput, modalLayerMainMenu)
	w := ui.game.config.GetScreenWidth()
	h := ui.game.config.GetScreenHeight()

	// Dim background
	drawFilledRect(screen, 0, 0, w, h, color.RGBA{0, 0, 0, 128})

	// Panel per mode, shared with the input hit-testing via mainMenuPanelRect.
	panel := mainMenuPanelRect(w, h, ui.game.mainMenuMode)
	px, py, panelW, panelH := panel.x, panel.y, panel.w, panel.h
	defer ui.useMetal(mainMenuMetal(ui.game.mainMenuMode))()
	ui.drawThemeFrame(screen, px, py, panelW, panelH)
	ui.drawCornerDecor(screen, panel, decorTopCorners)
	if ui.game.mainMenuMode == MenuControlTips {
		ui.drawTopInlay(screen, panel, lozengeInlay)
	}

	switch ui.game.mainMenuMode {
	case MenuMain:
		// Title
		title := mainMenuTitleRect(panel)
		drawCenteredUIText(screen, mainMenuTitle(), title.x, title.y, title.w, title.h)
		// Options
		for i, option := range mainMenuOptions {
			box := menuRowRect(px, py, panelW, mainMenuListTopY, mainMenuRowPitch, i)
			ui.drawMenuButton(screen, option.label(), box.x1, box.y1, box.x2-box.x1, box.y2-box.y1, i == ui.game.mainMenuSelection)
		}
	case MenuControlTips:
		drawScaledMetalCenteredText(screen, uitext.Text("ui.control_tips"), w/2, py+28, 2, rarityGold)
		ui.drawControlTips(screen, panel)
		back := controlTipsBackRect(panel)
		ui.drawBackButton(screen, back.x, back.y, func() { ui.game.mainMenuMode = MenuMain })

	case MenuSaveSelect, MenuLoadSelect:
		saving := ui.game.mainMenuMode == MenuSaveSelect
		l := escSaveListLayout(w, h)
		heading, hint := uitext.Text("ui.save_heading_load"), loadMenuHint()
		if saving {
			heading, hint = uitext.Text("ui.save_heading_save"), saveMenuHint()
		}
		ui.drawSaveList(screen, l, heading, ui.game.slotSelection, saving)
		g := ui.game
		if saving {
			ui.saveListInput(l, func(i int) { g.slotSelection = i; g.saveToSelectedRow() },
				func(i int) { g.slotSelection = i; g.openSaveRename(g.pageSaveRow(i)) })
		} else {
			ui.saveListInput(l, func(i int) { g.slotSelection = i; g.loadSelectedRow() }, nil)
		}
		drawUITextColored(screen, clipUIText(hint, l.title.w), l.title.x, l.hintY, gameplayInk.muted)
		if ui.game.saveRenameOpen {
			ui.drawSaveRenameDialog(screen)
		} else {
			ui.drawSaveRowHoverTooltip(screen, l, saving)
		}
	case MenuSettings:
		settingsLayout := audioSettingsPanelLayoutAt(px, py, panelW, panelH, false)
		ui.drawSettingsContent(screen, settingsLayout.px, settingsLayout.py, settingsLayout.panelW, settingsLayout.panelH, settingsLayout.contentInset)
		back := audioBackRect(settingsLayout.px, settingsLayout.py, settingsLayout.panelH, settingsLayout.contentInset)
		ui.drawBackButton(screen, back.x1, back.y1, func() {
			ui.game.closeAudioSettings()
		})
	}
}

func mainMenuTitle() string { return uitext.Text("ui.pause_menu_title") }

// mainMenuTitleRect is the box the pause menu's title is centred in.
func mainMenuTitleRect(panel layoutRect) layoutRect {
	return layoutRect{panel.x + 32, panel.y + 16, panel.w - 64, 20}
}

// pagerRect is a button hitbox shared between draw and input code.
type pagerRect struct{ x1, y1, x2, y2 int }

func (r pagerRect) layout() layoutRect { return layoutRect{r.x1, r.y1, r.x2 - r.x1, r.y2 - r.y1} }

func saveRenameDialogRect(screenW, screenH int) layoutRect {
	return centeredRect(screenW, screenH, 420, 140)
}

func (ui *UISystem) drawSaveRenameDialog(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	w := ui.game.config.GetScreenWidth()
	h := ui.game.config.GetScreenHeight()
	dialog := saveRenameDialogRect(w, h)
	x, y, dialogW, dialogH := dialog.x, dialog.y, dialog.w, dialog.h
	ui.drawThemeFrame(screen, x, y, dialogW, dialogH)

	title := uitext.Text("ui.save_rename", saveRowLabel(ui.game.saveRenameSlot))
	drawCenteredUIText(screen, title, x, y+10, dialogW, 20)

	inputBoxX := x + 24
	inputBoxY := y + 48
	inputBoxW := dialogW - 48
	inputBoxH := 28
	ui.drawThemeFrame(screen, inputBoxX, inputBoxY, inputBoxW, inputBoxH)

	input := ui.game.saveRenameInput
	if input == "" {
		input = uitext.Text("ui.save_rename_empty")
	}
	drawCenteredUIText(screen, input, inputBoxX, inputBoxY, inputBoxW, inputBoxH)

	drawUIText(screen, uitext.Text("ui.save_rename_hint"), x+60, y+90)
}

// drawTabbedMenu draws the tabbed menu interface with mouse click support
func (ui *UISystem) drawTabbedMenu(screen *ebiten.Image) {
	defer ui.useMetal(ui.game.hubMetal())()
	viewportBottom := gameplayViewportBottom(ui.game)
	layout := computeTabbedMenuLayout(ui.game.config.GetScreenWidth(), viewportBottom)

	// The hub owns only the gameplay viewport. The persistent party HUD below
	// stays fully visible and remains the one mouse selector for characters.
	drawFilledRect(screen, 0, 0, uiBounds(screen).Dx(), viewportBottom, color.RGBA{5, 7, 12, 205})
	ui.drawThemeFrame(screen, layout.panel.x, layout.panel.y, layout.panel.w, layout.panel.h)
	ui.drawCornerDecor(screen, layout.panel, decorBottomCorners)
	ui.drawTopInlay(screen, layout.panel, lozengeInlay)

	for i, tabInfo := range tabbedMenuTabs {
		tabRect := layout.tabs[i]

		isActive := ui.game.currentTab == tabInfo.tab
		ui.drawMenuButton(screen, tabInfo.caption(), tabRect.x, tabRect.y, tabRect.w, tabRect.h, isActive)

		// A modal above the hub owns the click queue; tabs must not consume one of
		// its buttons through the overlay (topModalLayer).
		tab := tabInfo.tab
		ui.onClick(tabRect, !ui.modalLayerOwnsInput(), func() {
			if tab == TabSpellbook && ui.game.currentTab != TabSpellbook {
				ui.spellPage = 0
			}
			ui.game.showMenuTab(tab)
		})
	}
	ui.onClick(layout.close, !ui.modalLayerOwnsInput(), func() { ui.game.menuOpen = false })

	ui.drawCloseButtonVisual(screen, layout.close.x, layout.close.y, layout.close.w, layout.close.h)

	// Draw content based on selected tab
	switch ui.game.currentTab {
	case TabInventory:
		ui.drawInventoryContent(screen, layout.content)
	case TabCharacters:
		ui.drawCharactersContent(screen, layout.content)
	case TabSpellbook:
		ui.drawSpellbookContent(screen, layout.content)
	case TabQuests:
		ui.drawQuestsContent(screen, layout.content)
	case TabCards:
		ui.drawCardsContent(screen, layout.content)
	}

	// Carried drag icon (topmost) + cancel of any drop that landed on nothing.
	ui.drawDragCarried(screen)
}

// drawCardsContent shows the party's active monster-card collection as an
// art grid (icon + name + effect per slot) plus a combined-effects summary.
// View-only: cards are slotted/removed at the Card Collector NPC.
func (ui *UISystem) drawCardsContent(screen *ebiten.Image, content layoutRect) {
	layout := computeCardsContentLayout(content)
	drawCenteredUIText(screen, "Active Card Collection", layout.title.x, layout.title.y, layout.title.w, layout.title.h)
	drawCenteredUIText(screen, "Slot or remove cards at the Card Collector in the desert.", layout.subtitle.x, layout.subtitle.y, layout.subtitle.w, layout.subtitle.h)

	mouseX, mouseY := uiCursorPosition()
	var hover character.CardRows

	for slot := 0; slot < MaxCardSlots; slot++ {
		card := layout.cards[slot]
		x, y, icon := card.x, card.y, card.w
		key := ui.game.cardCollectionKey(slot)
		hovered := ui.drawCardCell(screen, key, x, y, icon, "empty")
		if def := cardDef(key); def != nil {
			// Label box = one column pitch minus a small gutter, centered on the
			// card, so neighbouring labels never collide.
			label := layoutRect{x - (layout.labelW-icon)/2, y + icon + cardNameGap, layout.labelW, uiTextCharHeight}
			drawCenteredLines(screen, def.Name, label, color.White)

			if hovered {
				hover = ui.appendCardArtHintRows(cardItemTooltipRows(key), key)
			}
		}
	}

	ui.drawCardEffectsList(screen, layout.summary)

	if hover != nil {
		ui.queueCardTooltip(hover, nil, nil, nil, "", mouseX+16, mouseY+8)
	}
}

// dispatchCharacterHubWorldAction closes the hub before a world-facing action
// observes game state. Refused actions restore the hub unless a follow-up modal
// took ownership (target selection is not yet a committed action). The return
// value still reports commitment, so opening a picker never spends an action.
// Mouse and keyboard dispatch share this one transition.
func (g *MMGame) dispatchCharacterHubWorldAction(action func() bool) bool {
	if g.classicBusy() {
		return false
	}
	wasOpen := g.menuOpen
	g.menuOpen = false
	used := false
	g.sequenceAction(func() { used = action() })
	if used || g.classic != nil {
		return true
	}
	if g.topModalLayer() == modalLayerNone {
		g.menuOpen = wasOpen
	}
	return false
}

// handleSpellbookSchoolClick checks if mouse clicked on a magic school and selects it
func (ui *UISystem) handleSpellbookSchoolClick(bounds layoutRect, schoolIndex int, school character.MagicSchoolID) {
	ui.onGatedClick(bounds, func() bool { return !ui.modalLayerOwnsInput() }, func() {
		doubleClick := ui.game.schoolClicks.click(schoolIndex, ui.game.mouseLeftClickAt)

		ui.game.selectedSchool = schoolIndex
		// Don't auto-select a spell - wait for the user to click one.
		ui.game.selectedSpell = -1
		ui.spellPage = 0

		if doubleClick {
			ui.game.collapsedSpellSchools[school] = !ui.game.collapsedSpellSchools[school]
		}
	})
}

// syncCharacterHubClickContext prevents one screen's first click from pairing
// with a click made for another character or tab. It runs before any Draw-phase
// hub widget consumes the queued click.
func (ui *UISystem) syncCharacterHubClickContext() {
	if ui.game == nil || !ui.game.menuOpen {
		ui.hubInteractionOpen = false
		return
	}
	if ui.hubInteractionOpen && ui.hubInteractionChar == ui.game.selectedChar && ui.hubInteractionTab == ui.game.currentTab {
		return
	}
	ui.resetHubGestures()
	ui.personalInventoryPage = 0
	ui.hubInteractionOpen = true
	ui.hubInteractionChar = ui.game.selectedChar
	ui.hubInteractionTab = ui.game.currentTab
}

// resetHubGestures drops the hub's context menu and its first clicks.
func (ui *UISystem) resetHubGestures() {
	ui.inventoryContextOpen, ui.inventoryContextOwner = false, nil
	ui.bagClicks.reset()
	ui.equipClicks.reset()
	ui.game.bookClicks.reset()
	ui.game.schoolClicks.reset()
}

// Both books bind a double-click to the quick action. The callback only
// supplies the book's selection and equipment rules; gesture ownership is shared.
func (ui *UISystem) handleBookEntryClick(bounds layoutRect, group, index int, selectEntry, equipEntry func()) {
	ui.onGatedClick(bounds, func() bool { return !ui.modalLayerOwnsInput() }, func() {
		doubleClick := ui.game.bookClicks.click(bookClickKey{group, index}, ui.game.mouseLeftClickAt)
		selectEntry()
		if doubleClick {
			equipEntry()
		}
	})
}

func (ui *UISystem) handleSpellbookSpellClick(bounds layoutRect, schoolIndex, spellIndex int) {
	ui.handleBookEntryClick(bounds, schoolIndex, spellIndex, func() {
		ui.game.selectedSchool, ui.game.selectedSpell = schoolIndex, spellIndex
	}, func() { ui.game.combat.EquipSelectedSpell() })
}

const bookControlsHint = "Up/Down: Navigate  Enter/F: Use  Click: Select  Double-click: Equip quick slot"

// updateMouseState should be called once per frame before input handling.
