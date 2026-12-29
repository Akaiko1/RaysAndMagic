package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/stash"
	"ugataima/internal/storage"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestTopModalLayerIdentifiesEveryLayer(t *testing.T) {
	cfg := loadTestConfig(t)
	tests := []struct {
		name string
		want modalLayerID
		set  func(*MMGame, *UISystem)
		// covers is whether the layer hides the scene; every layer stops the
		// world clock. Same table as the identity on purpose: the completeness
		// check below then forces every new layer to declare BOTH, which is what
		// the victory screen was missing - it was drawn, routed input, and left
		// monsters walking behind it.
		covers bool
	}{
		{name: "none", want: modalLayerNone, set: func(*MMGame, *UISystem) {}, covers: false},
		{name: "game over", want: modalLayerGameOver, set: func(g *MMGame, _ *UISystem) { g.gameOver = true }, covers: true},
		{name: "main menu", want: modalLayerMainMenu, set: func(g *MMGame, _ *UISystem) { g.mainMenuOpen = true }, covers: true},
		{name: "save rename", want: modalLayerSaveRename, set: func(g *MMGame, _ *UISystem) {
			g.mainMenuOpen = true
			g.saveRenameOpen = true
		}, covers: true},
		{name: "dialog", want: modalLayerDialog, set: func(g *MMGame, _ *UISystem) { g.dialogActive = true }, covers: false},
		{name: "quest offer", want: modalLayerQuestOffer, set: func(g *MMGame, _ *UISystem) {
			g.dialogActive, g.pendingQuestOffer = true, &questOffer{}
		}, covers: false},
		{name: "skill trainer", want: modalLayerSkillTrainer, set: func(g *MMGame, _ *UISystem) {
			g.dialogActive = true
			g.skillTrainerPopup = true
		}, covers: false},
		{name: "lesson", want: modalLayerLesson, set: func(g *MMGame, _ *UISystem) {
			g.dialogActive, g.pendingLesson = true, &character.NPCDialogueChoice{}
		}, covers: false},
		{name: "trinket sale", want: modalLayerTrinketSale, set: func(g *MMGame, _ *UISystem) {
			g.dialogActive, g.trinketSaleOpen = true, true
		}, covers: false},
		{name: "map", want: modalLayerMap, set: func(g *MMGame, _ *UISystem) { g.mapOverlayOpen = true }, covers: true},
		{name: "combat log", want: modalLayerCombatLog, set: func(g *MMGame, _ *UISystem) { g.combatLogOpen = true }, covers: true},
		{name: "victory", want: modalLayerVictory, set: func(g *MMGame, _ *UISystem) { g.gameVictory = true }, covers: true},
		{name: "high scores", want: modalLayerHighScores, set: func(g *MMGame, _ *UISystem) { g.showHighScores = true }, covers: true},
		{name: "stat", want: modalLayerStat, set: func(g *MMGame, _ *UISystem) { g.statPopupOpen = true }, covers: true},
		{name: "revival", want: modalLayerRevival, set: func(g *MMGame, _ *UISystem) { g.revivalPickerOpen = true }, covers: true},
		{name: "heal", want: modalLayerHeal, set: func(g *MMGame, _ *UISystem) { g.healPickerOpen = true }, covers: true},
		{name: "town portal", want: modalLayerTownPortal, set: func(g *MMGame, _ *UISystem) { g.townPortalPickerOpen = true }, covers: true},
		{name: "promotion", want: modalLayerPromotion, set: func(g *MMGame, _ *UISystem) { g.promotionPickerOpen = true }, covers: true},
		{name: "roster", want: modalLayerRoster, set: func(g *MMGame, _ *UISystem) { g.rosterScreenOpen = true }, covers: true},
		{name: "stash", want: modalLayerStash, set: func(g *MMGame, _ *UISystem) { g.stashScreenOpen = true }, covers: true},
		{name: "collection", want: modalLayerCollection, set: func(g *MMGame, _ *UISystem) { g.collectionScreenOpen = true }, covers: true},
		{name: "stack split", want: modalLayerStackSplit, set: func(g *MMGame, ui *UISystem) {
			g.stashScreenOpen = true
			ui.stackSplitPicker.open = true
		}, covers: true},
		{name: "level choice", want: modalLayerLevelChoice, set: func(g *MMGame, _ *UISystem) {
			g.levelUpChoiceQueue = []levelUpChoiceRequest{{}}
			g.levelUpChoiceOpen = true
		}, covers: true},
		{name: "map notice", want: modalLayerNotice, set: func(g *MMGame, _ *UISystem) { g.activeNotice = &config.MapNotice{} }, covers: true},
		{name: "guardian ward", want: modalLayerWard, set: func(g *MMGame, _ *UISystem) { g.pendingWard = &character.NPC{} }, covers: true},
		{name: "camp", want: modalLayerCamp, set: func(g *MMGame, _ *UISystem) { g.campConfirmOpen = true }, covers: true},
		{name: "camp rest", want: modalLayerCampRest, set: func(g *MMGame, _ *UISystem) { g.beginCampRest(false) }, covers: true},
		{name: "story", want: modalLayerStory, set: func(g *MMGame, _ *UISystem) {
			g.storyScreen = &storyPresentation{event: &StoryEventDef{ID: "x", Pages: []string{"p"}}}
		}, covers: true},
	}

	seen := make(map[modalLayerID]bool, len(tests))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
			ui := NewUISystem(g)
			tt.set(g, ui)
			if got := ui.topModalLayer(); got != tt.want {
				t.Fatalf("top modal = %d, want %d", got, tt.want)
			}
			pauses := tt.want != modalLayerNone
			if got := tt.want.pausesWorld(); got != pauses {
				t.Fatalf("layer %d pausesWorld = %v, want %v", tt.want, got, pauses)
			}
			if got := tt.want.coversScene(); got != tt.covers {
				t.Fatalf("layer %d coversScene = %v, want %v", tt.want, got, tt.covers)
			}
			// And the pause CONTRACT the loop reads must agree - the layer table is
			// only the rule if the one predicate derives from it.
			g.gameLoop = &GameLoop{game: g, ui: ui}
			if got := g.gameplayPausedByOverlay(); got != pauses {
				t.Fatalf("%s: gameplayPausedByOverlay = %v, want %v", tt.name, got, pauses)
			}
			if got := g.sceneCoveredByOverlay(); got != tt.covers {
				t.Fatalf("%s: sceneCoveredByOverlay = %v, want %v", tt.name, got, tt.covers)
			}
			if got := g.worldClickAllowed(); got != (tt.want == modalLayerNone) {
				t.Fatalf("world click ownership disagrees with layer %s", tt.name)
			}
			// The player's windows close by themselves on the way out; what the
			// game put up stays until the run ends, its outcome even then.
			left := func(keeps ...modalLayerID) {
				t.Helper()
				want := modalLayerNone
				if slices.Contains(keeps, tt.want) {
					want = tt.want
				}
				if got := ui.topModalLayer(); got != want || g.menuOpen {
					t.Fatalf("%s: layer %d with hub=%v is left over, want layer %d alone", tt.name, got, g.menuOpen, want)
				}
			}
			g.menuOpen = true
			g.closeWindows()
			left(modalLayerGameOver, modalLayerVictory, modalLayerPromotion, modalLayerNotice, modalLayerWard, modalLayerCampRest, modalLayerStory)
			g.closeRunScreens()
			left(modalLayerGameOver, modalLayerVictory)
		})
		if seen[tt.want] {
			t.Fatalf("modal layer %d is covered more than once", tt.want)
		}
		seen[tt.want] = true
	}
	if got, want := len(seen), int(modalLayerCount); got != want {
		t.Fatalf("contract covers %d modal identities, want all %d", got, want)
	}
}

func TestTopModalLayerUsesDrawPriority(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
	ui := NewUISystem(g)

	g.gameOver = true
	g.mainMenuOpen = true
	g.dialogActive = true
	g.mapOverlayOpen = true
	g.combatLogOpen = true
	g.gameVictory = true
	g.showHighScores = true
	g.statPopupOpen = true
	g.revivalPickerOpen = true
	g.healPickerOpen = true
	g.townPortalPickerOpen = true
	g.promotionPickerOpen = true
	g.rosterScreenOpen = true
	g.stashScreenOpen = true
	ui.stackSplitPicker.open = true
	g.campConfirmOpen = true
	g.levelUpChoiceQueue = []levelUpChoiceRequest{{}}
	g.levelUpChoiceOpen = true
	g.storyScreen = &storyPresentation{event: &StoryEventDef{ID: "x", Pages: []string{"p"}}}

	if got := ui.topModalLayer(); got != modalLayerStory {
		t.Fatalf("top modal = %d, want last-drawn story %d", got, modalLayerStory)
	}
	g.storyScreen = nil
	if got := ui.topModalLayer(); got != modalLayerLevelChoice {
		t.Fatalf("top modal = %d, want last-drawn level choice %d", got, modalLayerLevelChoice)
	}
	g.levelUpChoiceOpen = false
	if got := ui.topModalLayer(); got != modalLayerCamp {
		t.Fatalf("top modal after level choice = %d, want camp %d", got, modalLayerCamp)
	}
	g.campConfirmOpen = false
	if got := ui.topModalLayer(); got != modalLayerStackSplit {
		t.Fatalf("top modal after camp = %d, want stack split %d", got, modalLayerStackSplit)
	}
}

func TestModalIdentityChangeDropsQueuedClicks(t *testing.T) {
	cfg := loadTestConfig(t)
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprintf("replaced=%v", replaced), func(t *testing.T) {
			g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
			ui := NewUISystem(g)
			g.dialogActive = true
			// The dialog's displayed command covers both presses: it fires only
			// while the dialog is still the displayed owner.
			fired := 0
			ui.beginDisplayedInput()
			ui.onDisplayedInput(uiCommandClick, layoutRect{0, 0, 10, 10}, func() {
				if g.consumeLeftClickIn(0, 0, 10, 10) || g.consumeRightClickIn(0, 0, 10, 10) {
					fired++
				}
			})
			ui.endDisplayedInput()
			g.mouseLeftClicks = []queuedClick{{x: 1, y: 2}}
			g.mouseRightClicks = []queuedClick{{x: 3, y: 4}}

			want := modalLayerDialog
			if replaced {
				g.dialogActive = false
				g.rosterScreenOpen = true
				want = modalLayerRoster
			}
			if ui.displayedInputCurrent() == replaced {
				t.Fatalf("displayed input current = %v after replaced=%v", !replaced, replaced)
			}
			ui.dispatchDisplayedInput()
			if layer := ui.topModalLayer(); layer != want {
				t.Fatalf("input owner = %d, want %d", layer, want)
			}
			if replaced && fired != 0 {
				t.Fatal("the replaced dialog's command consumed a press")
			}
			if !replaced && fired == 0 {
				t.Fatal("control failed: the current dialog's command never fired")
			}
			if len(g.mouseLeftClicks) != 0 || len(g.mouseRightClicks) != 0 {
				t.Fatal("clicks from the prior modal survived into its replacement")
			}
		})
	}
}

// Switching the Quests tab between the journal and the Chronicle retires the
// page's registered commands, so a queued second click cannot land on the
// view the player no longer sees.
func TestChronicleToggleRetiresDisplayedCommands(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
	ui := NewUISystem(g)
	g.menuOpen, g.currentTab = true, TabQuests
	ui.beginDisplayedInput()
	ui.endDisplayedInput()
	if !ui.displayedInputCurrent() {
		t.Fatal("control: the page just drawn is not current")
	}
	ui.questChronicle = true
	if ui.displayedInputCurrent() {
		t.Fatal("the Chronicle view still accepts the journal's commands")
	}
}

func TestInputDispatchUsesDrawPriority(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
	g.sprites = graphics.NewSpriteManager()
	ui := NewUISystem(g)
	g.gameLoop = &GameLoop{game: g, ui: ui}
	g.gameVictory = true
	g.levelUpChoiceQueue = []levelUpChoiceRequest{{
		charIndex: 0,
		options:   []levelUpChoiceOption{{}},
	}}
	g.levelUpChoiceOpen = true
	req := g.currentLevelUpChoice()
	row := makeLevelUpChoicePanel(req, cfg.GetScreenWidth(), cfg.GetScreenHeight()).target(0)
	screen := ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	defer screen.Deallocate()
	ui.Draw(screen)
	g.mouseLeftClicks = []queuedClick{{x: row.x + row.w/2, y: row.y + row.h/2}}

	ui.dispatchDisplayedInput()
	if len(g.levelUpChoiceQueue) != 0 {
		t.Fatal("visible level choice did not receive input above victory")
	}
	if !g.gameVictory {
		t.Fatal("input leaked to the obscured victory layer")
	}
}

// Any change to what a displayed modal shows must change its snapshot, or a
// second buffered click acts on contents whose replacement has not been drawn
// yet. Gold and the bag/party/reserve lengths cover buy/sell/teach/train/hire
// without per-callsite bookkeeping; the tavern's embedded stash and roster
// sub-state ride on the dialog snapshot. Production selection lives in
// selectedCharIdx (portrait clicks, arrow keys, the trainer popup), so a
// switch under a trader/trainer must arm the barrier too. A top-level screen
// is never held by a gameplay modal left open behind it.
func TestModalContentMutationActivatesRedrawBarrier(t *testing.T) {
	cfg := loadTestConfig(t)
	openDialog := func(g *MMGame, _ *UISystem) { g.dialogActive = true }
	openMainMenu := func(mode MainMenuMode) func(*MMGame, *UISystem) {
		return func(g *MMGame, _ *UISystem) { g.mainMenuOpen, g.mainMenuMode = true, mode }
	}
	openStash := func(g *MMGame, _ *UISystem) {
		storage.SetDataRootForTesting(t.TempDir())
		g.stash = &stash.Stash{}
		g.stashScreenOpen = true
	}
	// A press first reveals what is fading in, the next acts on it.
	openStory := func(g *MMGame, _ *UISystem) {
		g.storyScreen = &storyPresentation{event: &StoryEventDef{ID: "x", Pages: []string{"p", "q"}}}
	}
	openCamp := func(wordsUp bool) func(*MMGame, *UISystem) {
		return func(g *MMGame, _ *UISystem) {
			line := &WatcherLine{ID: "x", Text: "t"}
			c := &campRestPresentation{voices: []campVoice{{captain: line, figure: -1, text: line.Text}}, fadeIn: 10, hold: 10000, fadeOut: 10, elapsed: 10}
			if wordsUp { // up and shown: the tick spends words as they appear
				c.voiceClock = c.wordsAt(&c.voices[0], g.storyTiming()) + g.storyTiming().textFade
				c.voices[0].shown = true
			}
			g.campRest = c
		}
	}
	tests := []struct {
		name    string
		open    func(*MMGame, *UISystem)
		mutate  func(*testing.T, *MMGame, *UISystem)
		blocked bool
	}{
		{"gold spent", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.party.Gold -= 100 }, true},
		{"arena points spent", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.party.ArenaPoints -= 5 }, true},
		{"item bought", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) {
			g.party.Inventory = append(g.party.Inventory, items.Item{Name: "Sword"})
		}, true},
		// Length-neutral mutations: only Party.contentRev can see these.
		{"purchase merged into stack", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) {
			g.party.AddItem(items.Item{Name: "Health Potion", Type: items.ItemConsumable, Quantity: 1})
		}, true},
		{"partial currency drain", openDialog, func(t *testing.T, g *MMGame, _ *UISystem) {
			if !g.party.RemoveItemsByName("Health Potion", 2) {
				t.Fatal("staging: currency stack missing")
			}
		}, true},
		{"bench swap", openDialog, func(t *testing.T, g *MMGame, _ *UISystem) {
			if !g.party.SwapActiveReserve(0, 0) {
				t.Fatal("staging: swap rejected")
			}
		}, true},
		{"member hired", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.party.Reserve = g.party.Reserve[:len(g.party.Reserve)-1] }, true},
		{"embedded stash page", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.stashInvPage++ }, true},
		{"embedded roster selection", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.rosterSelectedActive = 2 }, true},
		{"trader character selection", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.selectedCharIdx = 1 }, true},
		{"content revision", openDialog, func(_ *testing.T, g *MMGame, _ *UISystem) { g.bumpModalContentRev() }, true},
		{"main menu to load list", openMainMenu(MenuMain), func(_ *testing.T, g *MMGame, _ *UISystem) { g.mainMenuMode = MenuLoadSelect }, true},
		{"save page turned", openMainMenu(MenuLoadSelect), func(_ *testing.T, g *MMGame, _ *UISystem) { g.savePage++ }, true},
		{"stack split closed onto its stash", func(g *MMGame, ui *UISystem) {
			g.stashScreenOpen = true
			ui.stackSplitPicker.open = true
		}, func(_ *testing.T, _ *MMGame, ui *UISystem) { ui.stackSplitPicker.open = false }, true},
		// A chest cell-to-cell move changes neither the bag length nor the gold;
		// the journalled transfer chokepoint bumps the explicit revision.
		{"stash transfer committed", openStash, func(t *testing.T, g *MMGame, _ *UISystem) {
			if !g.commitStashTransfer(g.stashSnapshot()) {
				t.Fatal("stash transfer commit failed in the isolated save dir")
			}
		}, true},
		{"story page revealed", openStory, func(_ *testing.T, g *MMGame, _ *UISystem) { g.advanceStory() }, true},
		{"captain's words revealed", openCamp(false), func(_ *testing.T, g *MMGame, _ *UISystem) { g.advanceCampVoice() }, true},
		{"captain's words read", openCamp(true), func(_ *testing.T, g *MMGame, _ *UISystem) { g.advanceCampVoice() }, true},
		{"entry screen over a background dialog", openDialog, func(_ *testing.T, g *MMGame, ui *UISystem) {
			g.appScreen = AppScreenMainMenu
			ui.renderedModalSnapshot = modalLayerSnapshot{}
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(func() { storage.SetDataRootForTesting("") })
			g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
			g.appScreen = AppScreenInGame
			fillTestParty(t, g)
			g.party.Gold = 1000
			g.party.ArenaPoints = 50
			g.party.Reserve = []*character.MMCharacter{{}}
			g.party.Inventory = []items.Item{{Name: "Health Potion", Type: items.ItemConsumable, Quantity: 5}}
			ui := NewUISystem(g)
			tt.open(g, ui)
			ui.renderedModalSnapshot = ui.topModalSnapshot()
			if ui.modalRedrawBarrierActive() {
				t.Fatal("fixture: the barrier is up before the change")
			}

			tt.mutate(t, g, ui)
			if got := ui.modalRedrawBarrierActive(); got != tt.blocked {
				t.Fatalf("redraw barrier = %v after the change, want %v", got, tt.blocked)
			}
		})
	}
}

// A drag frozen under a higher modal misses its one-tick release edge and would
// resurrect when the layer returns: stale coordinates resolve a drop the player
// never confirmed. Losing layer ownership must cancel armed/active/drop state;
// only a deliberately picked-up split fragment survives the freeze.
func TestLayerOwnershipLossCancelsTransientDrags(t *testing.T) {
	cfg := loadTestConfig(t)
	stage := func(t *testing.T) (*MMGame, *UISystem) {
		g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
		g.appScreen = AppScreenInGame
		g.statPopupOpen = true // a modal above both the hub and any stash owner
		ui := NewUISystem(g)
		ui.renderedModalSnapshot = ui.topModalSnapshot()
		return g, ui
	}

	t.Run("stash drag cancelled", func(t *testing.T) {
		g, ui := stage(t)
		g.stashDrag.active, g.stashDragDrop, g.stashDragFrom = true, true, 3
		ui.updateMouseState()
		if g.stashDrag.active || g.stashDragDrop || g.stashDragFrom != -1 {
			t.Fatalf("frozen stash drag survived ownership loss: active=%v drop=%v from=%d",
				g.stashDrag.active, g.stashDragDrop, g.stashDragFrom)
		}
	})
	t.Run("stash fragment survives", func(t *testing.T) {
		g, ui := stage(t)
		g.stashDrag.active, g.stashDragPickedUp = true, true
		ui.updateMouseState()
		if !g.stashDragPickedUp {
			t.Fatal("picked-up stash fragment was discarded by ownership loss")
		}
	})
	t.Run("quick drag cancelled", func(t *testing.T) {
		g, ui := stage(t)
		g.menuOpen = true
		g.drag.armed, g.drag.active, g.dragSrc = true, true, dragFromInventory
		ui.updateMouseState()
		if g.drag.armed || g.drag.active || g.dragSrc != dragNone {
			t.Fatalf("frozen inventory drag survived ownership loss: armed=%v active=%v src=%d",
				g.drag.armed, g.drag.active, g.dragSrc)
		}
	})
	t.Run("inventory fragment survives", func(t *testing.T) {
		g, ui := stage(t)
		g.menuOpen = true
		g.drag.active, g.dragPickedUp = true, true
		ui.updateMouseState()
		if !g.dragPickedUp {
			t.Fatal("picked-up inventory fragment was discarded by ownership loss")
		}
	})
}

// Draw-phase widgets of the overlay group (dialog pagers, tavern cards, buff
// services) are not individually gated; with a non-overlay modal on top the
// click queues are hidden from the whole overlay pass. Proven on the spell
// trader's pager under a level-up choice.
func TestOverlayWidgetsCannotEatTopModalClicks(t *testing.T) {
	cfg := loadTestConfig(t)
	t.Chdir("../..")
	g := newTestGame(cfg, newTestWorldSized(cfg, 12, 12))
	g.appScreen = AppScreenInGame
	fillTestParty(t, g)
	g.sprites = graphics.NewSpriteManager()
	ui := NewUISystem(g)

	npc := aldricLikeNPC()
	npc.SpellData = map[string]*character.NPCSpell{}
	for i := 0; i < spellTraderPerPage+1; i++ { // 2 pages -> the pager renders
		key := fmt.Sprintf("spell_%02d", i)
		npc.SpellData[key] = &character.NPCSpell{Name: key, Cost: 100}
	}
	g.dialogActive = true
	g.dialogNPC = npc

	dlg := npcDialogLayout(g)
	pager := spellTraderPagerRect(dlg.x, dlg.y)
	_, next := pagerButtonRects(pager.x, pager.y, pager.w)
	nextClick := queuedClick{x: next.x + next.w/2, y: next.y + next.h/2, at: 1000}

	screen := ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	ui.dispatchDisplayedInput()
	ui.Draw(screen) // present the dialog as the top layer

	// CONTROL: with the dialog on top its own pager click must work.
	g.mouseLeftClicks = []queuedClick{nextClick}
	ui.dispatchDisplayedInput()
	ui.Draw(screen)
	if g.spellTraderPage != 1 {
		t.Fatal("control failed: the pager click never flipped the trader page")
	}
	g.spellTraderPage = 0
	ui.dispatchDisplayedInput()
	ui.Draw(screen) // resync the rendered snapshot after the reset

	// A level-up choice opens on top (quest turn-in during the dialog).
	g.levelUpChoiceQueue = []levelUpChoiceRequest{{charIndex: 0, level: 2}}
	g.levelUpChoiceOpen = true
	ui.dispatchDisplayedInput()
	ui.Draw(screen) // present the new top layer

	g.mouseLeftClicks = []queuedClick{nextClick}
	ui.dispatchDisplayedInput()
	ui.Draw(screen)
	if g.spellTraderPage != 0 {
		t.Fatal("the dialog's pager consumed a click owned by the level-up choice above it")
	}
	if g.currentLevelUpChoice() == nil {
		t.Fatal("staging broke: the level-up choice disappeared")
	}
}

// The ESC edge for cancellable pickers is consumed in Update: a press-and-
// release falling entirely between two Draws must still cancel. The promotion
// picker stays non-cancellable.
func TestPickerEscapeIsConsumedInUpdate(t *testing.T) {
	cfg := loadTestConfig(t)
	tests := []struct {
		name      string
		open      func(*MMGame)
		cancelled func(*MMGame) bool
	}{
		{"revival", func(g *MMGame) { g.revivalPickerOpen = true }, func(g *MMGame) bool { return !g.revivalPickerOpen }},
		{"heal", func(g *MMGame) { g.healPickerOpen = true }, func(g *MMGame) bool { return !g.healPickerOpen }},
		{"town portal", func(g *MMGame) { g.townPortalPickerOpen = true }, func(g *MMGame) bool { return !g.townPortalPickerOpen }},
		{"lesson", func(g *MMGame) { g.dialogActive, g.pendingLesson = true, &character.NPCDialogueChoice{} }, func(g *MMGame) bool { return g.pendingLesson == nil && g.dialogActive }},
		{"map notice", func(g *MMGame) { g.activeNotice = &config.MapNotice{} }, func(g *MMGame) bool { return g.activeNotice == nil }},
		{"ward", func(g *MMGame) { g.pendingWard = &character.NPC{} }, func(g *MMGame) bool { return g.pendingWard == nil }},
		{"camp", func(g *MMGame) { g.campConfirmOpen = true }, func(g *MMGame) bool { return !g.campConfirmOpen }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
			g.pickerQuickChar, g.pickerQuickSlot = -1, -1
			tt.open(g)
			ih := NewInputHandler(g)
			ih.keys = keytracker.NewWithSource(escKeyboard())
			ih.HandleInput()
			if !tt.cancelled(g) {
				t.Fatal("ESC in Update did not cancel the picker")
			}
		})
	}

	t.Run("promotion stays non-cancellable", func(t *testing.T) {
		g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
		g.promotionPickerOpen = true
		ih := NewInputHandler(g)
		ih.keys = keytracker.NewWithSource(escKeyboard())
		ih.HandleInput()
		if !g.promotionPickerOpen {
			t.Fatal("ESC cancelled the promotion picker - it must stay committed")
		}
	})
}

// A right click anywhere closes every target picker, as Escape does: the
// revival and heal pickers and a technique's foe or hero picker. A frame
// without the click leaves each open, and the click picks no target.
func TestPickerRightClickCancels(t *testing.T) {
	cases := []struct {
		name string
		open func(g *MMGame, sage *character.MMCharacter)
	}{
		{"revival", func(g *MMGame, _ *character.MMCharacter) {
			for _, m := range g.party.Members[1:3] {
				m.HitPoints = 0
				m.AddCondition(character.ConditionDead)
			}
			g.revivalPickerOpen, g.revivalPickerItemIdx = true, -1
		}},
		{"heal", func(g *MMGame, _ *character.MMCharacter) {
			for _, m := range g.party.Members[1:3] {
				m.HitPoints = 1
			}
			g.healPickerOpen, g.healPickerItemIdx = true, -1
		}},
		{"a technique's foe", func(g *MMGame, sage *character.MMCharacter) {
			g.openTechniquePicker(sage, config.Technique("field_study"))
		}},
		{"a technique's hero", func(g *MMGame, sage *character.MMCharacter) {
			g.openTechniquePicker(sage, config.Technique("marginalia"))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1280, 720)
			g := h.g
			g.pickerQuickChar, g.pickerQuickSlot = -1, -1
			sage := character.CreateCharacter("Yael", character.ClassSage, g.config)
			sage.Level, sage.SpellPoints = 10, 100
			g.party.Members[0] = sage
			tc.open(g, sage)
			layer := h.ui.topModalLayer()
			if g.pickerCancel(layer) == nil {
				t.Fatalf("layer %v is no picker", layer)
			}
			h.clicks(false, 0, 0, 0) // a frame without the click
			if h.ui.topModalLayer() != layer {
				t.Fatal("the picker closed without the click")
			}
			h.clicks(true, 640, 300, 1)
			if got := h.ui.topModalLayer(); got == layer {
				t.Fatal("a right click left the picker open")
			}
			if sage.SpellPoints != 100 || g.pickedTechnique() != nil || g.identifySelecting || g.allySpellSelecting {
				t.Fatalf("the cancel left a pick behind: SP %d", sage.SpellPoints)
			}
		})
	}
}

// The identity contract's other half: for EVERY layer a few real Draw frames
// must converge renderedModalSnapshot to the top snapshot. A layer that draws
// without marking (or marks a state it did not draw) keeps the barrier up and
// freezes Update forever. Empty pickers legitimately close themselves during
// their own pass, hence convergence within a few frames, not exactly one.
// The same frames prove a layer owns the pointer: a heading cut in the trap
// book below it, readable on hover while the book is on top, stays silent.
func TestEveryModalLayerReleasesRedrawBarrier(t *testing.T) {
	cfg := loadTestConfig(t)
	t.Chdir("../..")
	stages := []struct {
		name string
		set  func(*MMGame, *UISystem)
	}{
		// The hub stops the world, so no party falls while it is open.
		{"game over", func(g *MMGame, _ *UISystem) { g.gameOver, g.menuOpen = true, false }},
		{"main menu", func(g *MMGame, _ *UISystem) { g.mainMenuOpen = true }},
		{"save rename", func(g *MMGame, _ *UISystem) {
			g.mainMenuOpen, g.saveRenameOpen = true, true
			g.mainMenuMode = MenuSaveSelect
		}},
		{"dialog", func(g *MMGame, _ *UISystem) { g.dialogActive = true }},
		{"quest offer", func(g *MMGame, _ *UISystem) {
			g.dialogActive = true
			g.pendingQuestOffer = &questOffer{choice: illustratedChoice{illustration: "quest_offer_goblin_hunt", title: "Hunt", body: "Test", yes: "Yes", no: "No"}}
		}},
		{"skill trainer", func(g *MMGame, _ *UISystem) { g.dialogActive, g.skillTrainerPopup = true, true }},
		{"map notice", func(g *MMGame, _ *UISystem) {
			g.activeNotice = &config.MapNotice{Title: "Test", Body: "Test", Illustration: "story_forest_chest"}
		}},
		{"ward", func(g *MMGame, _ *UISystem) {
			g.pendingWard = &character.NPC{Ward: &config.ObjectWard{Illustration: "story_pixie_ward", Warning: "Test warning", Title: "Test ward", Confirm: "Proceed"}}
		}},
		{"lesson", func(g *MMGame, _ *UISystem) {
			g.dialogActive, g.pendingLesson = true, &character.NPCDialogueChoice{Spell: "jump", NoLearner: "Test"}
		}},
		{"map", func(g *MMGame, _ *UISystem) { g.mapOverlayOpen = true }},
		{"combat log", func(g *MMGame, _ *UISystem) { g.combatLogOpen = true }},
		{"victory", func(g *MMGame, _ *UISystem) { g.gameVictory = true }},
		{"high scores", func(g *MMGame, _ *UISystem) { g.showHighScores = true }},
		{"stat", func(g *MMGame, _ *UISystem) { g.statPopupOpen = true }},
		{"revival (self-closing empty)", func(g *MMGame, _ *UISystem) { g.revivalPickerOpen = true }},
		{"heal (self-closing empty)", func(g *MMGame, _ *UISystem) { g.healPickerOpen = true }},
		{"town portal", func(g *MMGame, _ *UISystem) { g.townPortalPickerOpen = true }},
		{"promotion (self-closing empty)", func(g *MMGame, _ *UISystem) { g.promotionPickerOpen = true }},
		{"roster", func(g *MMGame, _ *UISystem) { g.rosterScreenOpen = true }},
		{"stash", func(g *MMGame, _ *UISystem) { g.stashScreenOpen = true }},
		{"collection", func(g *MMGame, _ *UISystem) { g.collectionScreenOpen = true }},
		{"stack split", func(g *MMGame, ui *UISystem) {
			g.party.Inventory = []items.Item{{Name: "Health Potion", Type: items.ItemConsumable, Quantity: 6, InstanceID: 9}}
			ui.openStackSplitPicker(stackSplitPickerInventory, 0, g.party.Inventory[0])
		}},
		{"level choice", func(g *MMGame, _ *UISystem) {
			g.levelUpChoiceQueue = []levelUpChoiceRequest{{charIndex: 0, level: 2}}
			g.levelUpChoiceOpen = true
		}},
	}

	for _, tt := range stages {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGame(cfg, newTestWorldSized(cfg, 12, 12))
			g.appScreen = AppScreenInGame
			fillTestParty(t, g)
			g.sprites = graphics.NewSpriteManager()
			ui := NewUISystem(g)
			screen := ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight())
			defer screen.Deallocate()

			hero := strings.Repeat("Long Name ", 16)
			g.party.Members[g.selectedChar] = character.CreateCharacter(hero, character.ClassThief, cfg)
			g.menuOpen, g.currentTab = true, TabSpellbook
			prev := rawCursorPosition
			t.Cleanup(func() { rawCursorPosition = prev })
			rawCursorPosition = func() (int, int) { return -1, -1 }
			ui.Draw(screen)
			at := slices.IndexFunc(uiClippedLabels, func(l uiClippedLabel) bool { return strings.Contains(l.full, hero) })
			if at < 0 {
				t.Fatal("setup: the book did not cut its heading")
			}
			box, heading := uiClippedLabels[at].box, uiClippedLabels[at].full
			rawCursorPosition = func() (int, int) { return box.x + 1, box.y + box.h/2 }
			ui.Draw(screen)
			if !slices.Contains(ui.tooltipLines, heading) {
				t.Fatalf("resting on the cut heading shows %q", ui.tooltipLines)
			}
			tt.set(g, ui)

			for i := 0; i < 3; i++ {
				covered := ui.topModalLayer() != modalLayerNone // an empty picker closes itself in Draw
				ui.Draw(screen)
				if covered && slices.Contains(ui.tooltipLines, heading) {
					t.Error("the covered book still answers the pointer")
				}
				if !ui.modalRedrawBarrierActive() {
					return
				}
			}
			t.Fatalf("barrier never released: rendered layer %d vs top layer %d - Update is frozen forever",
				ui.renderedModalSnapshot.layer, ui.topModalLayer())
		})
	}
}

// The wiring, on the real frame: the victory summary is read for as long as the
// player likes, and the world behind it must not walk, tick day/night, or age
// cooldowns while they read it. Driven through updateExploration (the same entry
// the playthrough sim runs) rather than the predicate alone, because a predicate
// that nothing consults is not a pause.
//
// The frame is presented between ticks (presentModalFrame) exactly as Draw would.
// Without it the modal REDRAW BARRIER returns from updateExploration first, the
// world stops for a reason that has nothing to do with pausing, and the test
// passes with the pause contract removed - which is how the first version of this
// test survived its own mutation.
func TestVictoryScreenStopsTheWorldClock(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	gl := g.gameLoop
	x, y, ok := wm.OpenWorldRegionStart("forest")
	if !ok {
		t.Fatal("fixture: the forest region has no start")
	}
	g.camera.X, g.camera.Y = x, y
	g.syncOpenWorldRegion()

	presentModalFrame := func() { gl.ui.renderedModalSnapshot = gl.ui.topModalSnapshot() }
	runFrames := func(n int) {
		for i := 0; i < n; i++ {
			presentModalFrame()
			gl.updateExploration()
		}
	}

	const frames = 30
	g.gameVictory = true
	g.actionInputStagger = frames + 5 // a second clock, decremented once per live frame
	beforeClock, beforeCooldown := g.dayNightFrames, g.actionInputStagger
	runFrames(frames)
	if g.dayNightFrames != beforeClock {
		t.Errorf("the day/night clock advanced %d frames behind the victory screen",
			g.dayNightFrames-beforeClock)
	}
	if g.actionInputStagger != beforeCooldown {
		t.Errorf("the action cooldown aged %d frames behind the victory screen",
			beforeCooldown-g.actionInputStagger)
	}

	// Positive control: the same frames with the screen closed DO advance both, or
	// the assertions above would pass on clocks that never move.
	g.gameVictory = false
	runFrames(frames)
	if g.dayNightFrames == beforeClock {
		t.Fatal("the day/night clock did not move with no overlay either - the test proves nothing")
	}
	if g.actionInputStagger == beforeCooldown {
		t.Fatal("the cooldown did not move with no overlay either - the test proves nothing")
	}
}

// A paused overlay presents a STILL frame. The world clock is what every part of
// the world's picture is drawn from - sprite cadence, standee yaw, torch and
// firefly flicker, and the screen-shake phase, which alternates the camera
// sideways on every other frame. While that clock kept running under the victory
// screen the scene shivered in place instead of freezing.
func TestPausedOverlayFreezesTheWorldPicture(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	gl := g.gameLoop
	x, y, ok := wm.OpenWorldRegionStart("forest")
	if !ok {
		t.Fatal("fixture: the forest region has no start")
	}
	g.camera.X, g.camera.Y = x, y
	g.syncOpenWorldRegion()

	runFrames := func(n int) {
		for i := 0; i < n; i++ {
			gl.ui.renderedModalSnapshot = gl.ui.topModalSnapshot() // what Draw presents
			gl.updateExploration()
		}
	}

	target := mkTestMonster("Victim", 100)
	g.combat.applyTrapDamage(target, nil, 7, "fire", "Test Trap")
	checkDamageNumber(t, g, 0, target, 7, SchoolTextColor("fire"), false)
	number := g.damageNumbers[0]

	// A boss dies, the victory summary comes up with the shake still running.
	g.screenShake = 3
	g.gameVictory = true
	worldBefore, uiBefore := g.frameCount, g.uiFrameCount
	shakeBefore := g.screenShake
	runFrames(20)

	if g.frameCount != worldBefore {
		t.Errorf("the world clock advanced %d frames behind the victory screen", g.frameCount-worldBefore)
	}
	if len(g.damageNumbers) == 0 || g.damageNumberAge(number) != 0 {
		t.Fatal("damage number aged behind the victory screen")
	}
	if g.screenShake != shakeBefore {
		t.Errorf("the shake decayed from %.2f to %.2f while the world was stopped", shakeBefore, g.screenShake)
	}
	// The shake phase is what shivered: the sign flips with the world clock, so a
	// frozen clock means a frozen displacement.
	if g.frameCount%2 != worldBefore%2 {
		t.Error("the shake phase moved behind the paused overlay")
	}
	// The interface clock is deliberately the exception - a hit flash or a badge
	// aura on a visible party card must not freeze under an open panel.
	if g.uiFrameCount == uiBefore {
		t.Error("the interface clock stopped too; party-card feedback would freeze")
	}

	// Positive control: with the screen closed both clocks move and the shake decays.
	g.gameVictory = false
	runFrames(20)
	if g.frameCount == worldBefore {
		t.Fatal("the world clock did not move with no overlay either - the test proves nothing")
	}
	if g.damageNumberAge(number) <= 0 {
		t.Fatal("damage number stayed frozen after the victory screen closed")
	}
	if g.screenShake >= shakeBefore {
		t.Fatalf("the shake did not decay with the world running (%.2f)", g.screenShake)
	}
}

// The other half of the split, as an observable: party-card animation reads the
// INTERFACE clock. Asserting the two counters alone left this free - a card layer
// switched back to the world clock passed every clock test and froze on screen.
func TestPartyCardAnimationReadsTheInterfaceClock(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))

	g.frameCount, g.uiFrameCount = 500, 900
	if got, want := g.uiSeconds(), float64(g.uiFrameCount)/float64(g.tickRate()); got != want {
		t.Fatalf("card animation clock = %v s, want the interface clock %v s (world clock is frame %d)",
			got, want, g.frameCount)
	}
	// And it keeps moving on a frame the world does not: that is the whole point.
	before := g.uiSeconds()
	g.uiFrameCount++
	if g.uiSeconds() == before {
		t.Fatal("the card clock did not follow the interface clock")
	}
	if g.frameCount != 500 {
		t.Fatal("fixture moved the world clock")
	}
}

// A wipe ends the conversation with it. The ladder ranks a dialog ABOVE Game
// Over (a shop is painted later than the death screen), so a party that dies
// mid-trade would leave a non-pausing layer on top: monsters walking, the clock
// ticking and autosaves firing behind a Game Over the player cannot dismiss,
// with the shop still eating keys.
func TestAWipeClosesTheConversationAndPauses(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
	ui := NewUISystem(g)
	g.gameLoop = &GameLoop{game: g, ui: ui}

	g.dialogActive = true
	g.dialogNPC = &character.NPC{Name: "Merchant", RenderCategory: "npc"}
	g.skillTrainerPopup = true
	g.drag.active, g.dragPickedUp = true, true
	g.stashDrag.active, g.stashDragPickedUp = true, true
	for _, m := range g.party.Members {
		m.HitPoints = 0
	}
	g.checkGameOver()

	if !g.gameOver {
		t.Fatal("a party with no one standing is not game over")
	}
	if g.dialogActive || g.dialogNPC != nil || g.skillTrainerPopup {
		t.Fatalf("the conversation survived the wipe (dialog=%v npc=%v trainer=%v)",
			g.dialogActive, g.dialogNPC != nil, g.skillTrainerPopup)
	}
	if g.dragPickedUp || g.stashDragPickedUp || g.stackSplitInteractionActive() {
		t.Fatalf("a carried split fragment survived the forced close: inventory=%v stash=%v",
			g.dragPickedUp, g.stashDragPickedUp)
	}
	if got := ui.topModalLayer(); got != modalLayerGameOver {
		t.Fatalf("top layer = %d, want Game Over (%d)", got, modalLayerGameOver)
	}
	if !g.gameplayPausedByOverlay() {
		t.Fatal("the world still runs behind Game Over")
	}
}

// A conversation holds the world still on the real frame: a goblin beside the
// party neither moves nor strikes and no world clock runs, while quest news over
// the talk still plays. Without the talk the same goblin strikes.
func TestConversationHoldsTheWorld(t *testing.T) {
	monsterPkg.MustLoadMonsterConfig("../../assets/monsters.yaml")
	for _, talking := range []bool{false, true} {
		t.Run(fmt.Sprintf("talking=%v", talking), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			ts := float64(g.config.GetTileSize())
			goblin := spawnMonsterAtTile(g, "goblin", TileIndex(g.camera.X, ts)+1, TileIndex(g.camera.Y, ts), ts)
			g.queueBanner(bannerQuestDone, "Quest complete - Test")
			g.dialogActive = talking
			x, y, frame, hp, clock := goblin.X, goblin.Y, g.frameCount, partyHPSum(g), g.dayNightFrames
			struck := false
			n := g.framesForSeconds(2)
			for range n {
				h.pointerStep()
				struck = struck || goblin.AttackCDFrames > 0
			}
			if g.dialogActive != talking {
				t.Fatal("fixture: the conversation changed by itself")
			}
			if !talking {
				if !struck || g.frameCount == frame {
					t.Fatalf("fixture: struck %v, world frames %d; want the goblin to strike a running world", struck, g.frameCount-frame)
				}
				return
			}
			if struck || goblin.X != x || goblin.Y != y || g.frameCount != frame || partyHPSum(g) != hp || g.dayNightFrames != clock {
				t.Fatalf("the world ran under the talk: struck %v, goblin moved %v, world frames %d, party HP %d -> %d, day clock %d -> %d",
					struck, goblin.X != x || goblin.Y != y, g.frameCount-frame, hp, partyHPSum(g), clock, g.dayNightFrames)
			}
			if b := g.visibleScreenBanner(); b == nil || b.kind != bannerQuestDone || b.frame != n {
				t.Fatalf("the news over the talk is %+v; want it shown and %d frames on", b, n)
			}
			// A held arrow walks the party under the talk: the talk's own
			// debounce runs while the combat stagger a Space press left waits.
			stagger := g.inputStaggerFrames()
			g.selectedCharIdx, g.actionInputStagger = 0, stagger
			h.loop.inputHandler.heldKeys = heldOnly(ebiten.KeyRight)
			for range n {
				h.pointerStep()
			}
			if last := len(g.party.Members) - 1; last < 2 || g.selectedCharIdx != last || g.actionInputStagger != stagger {
				t.Fatalf("held Right under the talk: hero %d of %d, combat stagger %d; want the last hero and a waiting %d",
					g.selectedCharIdx, last, g.actionInputStagger, stagger)
			}
		})
	}
}
