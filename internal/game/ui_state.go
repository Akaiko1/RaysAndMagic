package game

import (
	"ugataima/internal/character"
	"ugataima/internal/config"
)

// menuState owns the pause menu, its settings and the shared save/load picker.
// It is transient and is not part of GameSave. MMGame embeds it so rendering
// and input read the same state without compatibility copies.
type menuState struct {
	mainMenuOpen           bool
	mainMenuSelection      int
	mainMenuMode           MainMenuMode
	audioSettingsSelection int
	audioSliderDrag        int
	fontListOpen           bool // Settings > Display font list shown open
	audioSettingsDirty     bool
	displaySettingsDirty   bool
	settingsTab            settingsTabKind
	settingsPageIndex      [len(settingsTabs)]int
	potionSettingsScroll   [2]int
	slotSelection          int
	savePage               int
	saveRenameOpen         bool
	saveRenameSlot         int
	saveRenameInput        string
	controlTipsScroll      int
	highScoreDifficulty    config.Difficulty // the High Scores tab
}

func newMenuState() menuState {
	return menuState{saveRenameSlot: -1, audioSliderDrag: -1}
}

func (g *MMGame) openMainMenu() {
	g.closeMainMenu()
	g.mainMenuOpen = true
}

func (g *MMGame) closeMainMenu() {
	if g.mainMenuMode == MenuSettings {
		g.closeAudioSettings()
	}
	page, scores := g.savePage, g.highScoreDifficulty
	g.menuState = newMenuState()
	g.savePage, g.highScoreDifficulty = page, scores // both lists reopen where they were left
}

// dialogState owns one conversation and every page, pending service and
// double-click identity beneath it. Modal priority and redraw gating remain in
// topModalLayerFor/topModalSnapshot; this owner only controls its own lifetime.
type dialogState struct {
	portalInput          string
	portalError          string
	portraitTime         float64
	speech               dialogueSpeech
	guildLedger          [3][]guildLedgerEntry
	guildScroll          int
	dialogClicks         doubleClickTracker[dialogClickKey]
	dialogActive         bool
	dialogNPC            *character.NPC
	dialogSelectedSpell  int
	selectedCharIdx      int
	skillTrainerPopup    bool
	skillTrainerPage     int
	selectedSpellKey     string
	selectedChoice       int
	dialogNodePath       []*character.NPCDialogueChoice
	pendingQuestOffer    *questOffer
	dialogTab            int
	pendingBuffService   *character.NPCDialogueChoice
	pendingTavernAction  *character.NPCDialogueChoice
	pendingLesson        *character.NPCDialogueChoice // the teach_spell row whose hero picker is open
	merchantBuyPage      int
	merchantSellPage     int
	merchantBuyCategory  int
	merchantSellCategory int
	merchantStockView    merchantStockView
	trinketSaleOpen      bool // the window listing what "Sell trinkets" would sell
	trinketSalePage      int
	spellTraderPage      int
	cardCollectorInvPage int
	device               deviceState
}

func newDialogState() dialogState {
	return dialogState{}
}

func (g *MMGame) beginConversation(npc *character.NPC) {
	g.closeConversation()
	g.dialogNPC = npc
	g.dialogActive = npc != nil
	if npc != nil && npc.Type == character.NPCTypeSerpentPortal {
		g.playSound(soundSerpentPortal)
	}
	g.panelInputCooldown = g.inputStaggerFrames()
	g.switchDialogTab(0)
	if npc != nil && npc.Guild != nil {
		g.refreshGuildLedger()
	}
}

// closeConversation retires the entire conversation, whether closed by input,
// a completed service, travel, loading or a party wipe. A trainer popup's Escape
// still closes only that child in the modal dispatcher.
func (g *MMGame) closeConversation() {
	g.pendingRosterSwap = nil
	g.cancelStackSplitInteraction()
	g.clearStashDrag()
	g.rosterSelectedActive = -1
	g.dialogState = newDialogState()
}

// closeWindows closes every window a player can open, with the gestures begun
// in them: nothing of theirs may lie over a loaded game, the title or Game
// Over. A promotion waits for its hero instead: it is already paid for.
func (g *MMGame) closeWindows() {
	// Each cancel returns its own potion to the quick slot.
	if g.healPickerOpen {
		g.cancelHealPicker()
	}
	if g.revivalPickerOpen {
		g.cancelRevivalPicker()
	}
	g.cancelTownPortalPicker()
	g.closeLevelUpChoice()
	g.closeRosterScreen()
	g.closeStashScreen()
	g.closeCollectionScreen()
	g.closeConversation()
	g.closeMainMenu()
	g.menuOpen, g.mapOverlayOpen, g.combatLogOpen = false, false, false
	g.statPopupOpen, g.showHighScores, g.campConfirmOpen = false, false, false
	g.clearDrag()
	g.quickClicks.reset()
	g.buffIconClicks.reset()
	g.combatLogClicks.reset()
	if g.gameLoop != nil && g.gameLoop.ui != nil {
		g.gameLoop.ui.resetHubGestures()
	}
}

// closeRunScreens closes what goes with the run when it is left or replaced:
// the player's windows and the screens the game itself put up.
func (g *MMGame) closeRunScreens() {
	g.closeWindows()
	g.pendingWard, g.activeNotice = nil, nil
	g.cancelCampPresentation()
	g.closeStoryScreen()
	g.promotionPickerOpen, g.promotionPickerItemOwner = false, nil
	// A key still held becomes a new hold: it strikes no blow at once.
	if g.gameLoop != nil && g.gameLoop.inputHandler != nil {
		ih := g.gameLoop.inputHandler
		ih.attackHoldFrames, ih.spaceHoldFrames = 0, 0
	}
}

// closeSaveRename dismisses the save-rename modal and clears its scratch state.
func (m *menuState) closeSaveRename() {
	m.saveRenameOpen = false
	m.saveRenameSlot = -1
	m.saveRenameInput = ""
}

// openSaveLoad switches the main menu into a save/load slot list: the page it
// was last left on, the cursor on its first row.
func (m *menuState) openSaveLoad(mode MainMenuMode) {
	m.mainMenuMode = mode
	m.slotSelection = 0
}
