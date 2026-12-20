package game

import "ugataima/internal/character"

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
	g.menuState = newMenuState()
}

// dialogState owns one conversation and every page, pending service and
// double-click identity beneath it. Modal priority and redraw gating remain in
// topModalLayerFor/topModalSnapshot; this owner only controls its own lifetime.
type dialogState struct {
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
	merchantBuyPage      int
	merchantSellPage     int
	merchantBuyCategory  int
	merchantSellCategory int
	merchantStockView    merchantStockView
	spellTraderPage      int
	cardCollectorInvPage int
}

func newDialogState() dialogState {
	return dialogState{}
}

func (g *MMGame) beginConversation(npc *character.NPC) {
	g.closeConversation()
	g.dialogNPC = npc
	g.dialogActive = npc != nil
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

// closeSaveRename dismisses the save-rename modal and clears its scratch state.
func (m *menuState) closeSaveRename() {
	m.saveRenameOpen = false
	m.saveRenameSlot = -1
	m.saveRenameInput = ""
}

// openSaveLoad switches the main menu into a save/load slot list, resetting the
// cursor to the first row of the first page. Single source for the "open a slot
// list" state so a new reset field is added in one place.
func (m *menuState) openSaveLoad(mode MainMenuMode) {
	m.mainMenuMode = mode
	m.slotSelection = 0
	m.savePage = 0
}
