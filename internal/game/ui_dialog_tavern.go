package game

import (
	"image/color"
	"slices"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	tavernRosterAction   = "tavern_roster"
	tavernStashAction    = "tavern_stash"
	tavernServicesAction = "tavern_services"
	tavernRumorsAction   = "tavern_rumors"
)

type tavernTab struct {
	label  string
	action string
}

// tavernSections is the tabs of a tavern in their order, each with the dialogue
// rows it draws. The tabs and the load both read it, so a row the load takes is
// one the screen shows. Rumors needs no row.
var tavernSections = [...]struct {
	tavernTab
	rows []string
}{
	{tavernTab{"Roster", tavernRosterAction}, []string{"open_roster"}},
	{tavernTab{"Stash", tavernStashAction}, []string{"manage_stash"}},
	{tavernTab{"Services", tavernServicesAction}, []string{"tavern_rest", "buy_food"}},
	{tavernTab{"Rumors", tavernRumorsAction}, nil},
}

// tavernDrawsAction reports whether a tavern draws a dialogue row of this action.
func tavernDrawsAction(action string) bool {
	for _, section := range tavernSections {
		if slices.Contains(section.rows, action) {
			return true
		}
	}
	return false
}

// npcIsTavern: its dialogue has a root tavern_rest row, open or not. The screen
// shows what tavernTabs finds open.
func npcIsTavern(npc *character.NPC) bool {
	return npc != nil && npc.DialogueData.TopLevelChoice("tavern_rest") != nil
}

// tavernTabs is the tavern's sections, each while its dialogue offers one of its
// rows, and the cards of the Services one. Both come from one filtered view of
// the dialogue, so a caller that needs both asks once.
func (g *MMGame) tavernTabs(npc *character.NPC) (tabs []tavernTab, services []*character.NPCDialogueChoice) {
	if npc == nil || npc.DialogueData == nil {
		return nil, nil
	}
	open := npc.DialogueData.WithChoices(g.filterNPCChoices(npc, npc.DialogueData.Choices))
	tabs = make([]tavernTab, 0, len(tavernSections))
	for _, section := range tavernSections {
		offered := len(section.rows) == 0
		for _, action := range section.rows {
			row := open.TopLevelChoice(action)
			offered = offered || row != nil
			if row != nil && section.action == tavernServicesAction {
				services = append(services, row)
			}
		}
		if offered {
			tabs = append(tabs, section.tavernTab)
		}
	}
	return tabs, services
}

func (g *MMGame) activeTavernTab(npc *character.NPC) (tavernTab, bool) {
	tabs, _ := g.tavernTabs(npc)
	if len(tabs) == 0 {
		return tavernTab{}, false
	}
	if g.dialogTab < 0 || g.dialogTab >= len(tabs) {
		g.dialogTab = 0
	}
	return tabs[g.dialogTab], true
}

func tavernContentRect(dialogX, dialogY, dialogWidth, dialogHeight int) layoutRect {
	return computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true).body.inset(6)
}

// tavernRosterRect is the Roster tab's manager area inside the tavern content.
func tavernRosterRect(area layoutRect) layoutRect {
	return layoutRect{area.x + 16, area.y + 18, area.w - 32, area.h - 30}
}

func tavernServiceCardRect(area layoutRect, index int) layoutRect {
	const (
		sidePadding = 18
		gap         = 16
	)
	width := (area.w - 2*sidePadding - gap) / 2
	return layoutRect{area.x + sidePadding + index*(width+gap), area.y + 48, width, 180}
}

func tavernServiceConfirmRect(area layoutRect) layoutRect {
	const width = 360
	return layoutRect{area.x + (area.w-width)/2, area.y + 254, width, 46}
}

func (ui *UISystem) drawTavernDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	g := ui.game
	npc := g.dialogNPC
	tabs, services := g.tavernTabs(npc)
	if len(tabs) == 0 {
		ui.drawEncounterDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
		return
	}
	if g.dialogTab < 0 || g.dialogTab >= len(tabs) {
		g.dialogTab = 0
	}
	labels := make([]string, len(tabs))
	for i := range tabs {
		labels[i] = tabs[i].label
	}
	tabsEnabled := !g.stashDrag.active && !g.stashDragPickedUp && !ui.stackSplitPicker.open
	ui.drawDialogFolderTabsEnabled(screen, dialogX, dialogY, labels, tabsEnabled)

	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true)
	drawUIText(screen, clipUIText(uitext.Text("dialog.tavern")+npc.Name, layout.title.w), layout.title.x, layout.title.y)
	drawUIText(screen, clipUIText(uitext.Text("dialog.party_gold", g.party.Gold), layout.balance.w),
		layout.balance.x, layout.balance.y)

	greeting := ""
	if npc.DialogueData != nil {
		greeting = npc.DialogueData.Greeting
	}
	ui.drawDialogGreeting(screen, greeting, layout.greeting)

	area := tavernContentRect(dialogX, dialogY, dialogWidth, dialogHeight)
	ui.drawPortraitFrame(screen, area.x, area.y, area.w, area.h)

	tab := tabs[g.dialogTab]
	switch tab.action {
	case tavernRosterAction:
		ui.drawRosterManager(screen, tavernRosterRect(area), ui.topModalLayer() == modalLayerDialog)
	case tavernStashAction:
		ui.drawTavernStash(screen, area)
	case tavernServicesAction:
		ui.drawTavernServices(screen, services, area)
	case tavernRumorsAction:
		ui.drawTavernRumor(screen, npc, area)
	}

	footer := uitext.Text("dialog.tab_or_switches_sections_esc_leaves")
	switch tab.action {
	case tavernRosterAction:
		footer = uitext.Text("dialog.select_an_active_hero_then_click_a")
	case tavernStashAction:
		footer = uitext.Text("stash.hint")
	case tavernServicesAction:
		footer = uitext.Text("dialog.select_a_service_then_confirm_it_up")
	case tavernRumorsAction:
		footer = uitext.Text("dialog.rumors_follow_the_story_tab_or_switches")
	}
	drawUIText(screen, clipUIText(footer, layout.footer[0].w), layout.footer[0].x, layout.footer[0].y)
}

func (ui *UISystem) drawTavernStash(screen *ebiten.Image, area layoutRect) {
	g := ui.game
	if g.stash == nil {
		drawCenteredUIText(screen, uitext.Text("stash.load_failed"), area.x, area.y, area.w, area.h)
		return
	}
	ui.drawStashManager(screen, computeStashLayoutForArea(area), ui.topModalLayer() == modalLayerDialog)
}

func (ui *UISystem) drawTavernServices(screen *ebiten.Image, choices []*character.NPCDialogueChoice, area layoutRect) {
	g := ui.game
	if g.selectedChoice < 0 || g.selectedChoice >= len(choices) {
		g.selectedChoice = 0
	}
	drawUITextColored(screen, "Services", area.x+16, area.y+16, color.RGBA{220, 180, 90, 255})
	mouseX, mouseY := uiCursorPosition()
	for i, choice := range choices {
		card := tavernServiceCardRect(area, i)
		hovered := isMouseHoveringBox(mouseX, mouseY, card.x, card.y, card.right(), card.bottom())
		affordable := g.canAfford(choice.Cost)
		ui.drawButtonFrame(screen, card.x, card.y, card.w, card.h, hovered || g.selectedChoice == i)
		if !affordable {
			drawFilledRect(screen, card.x+4, card.y+4, card.w-8, card.h-8, color.RGBA{25, 3, 3, 55})
		}

		title := uitext.Text("dialog.rest_the_night")
		detail := uitext.Text("dialog.restore_hp_and_spell_points_for_every")
		effect := uitext.Text("dialog.dead_party_members_remain_dead")
		if choice.Action == "buy_food" {
			title = uitext.Text("dialog.buy_rations")
			detail = uitext.Text("dialog.add_food_to_the_party_supplies", choice.Amount)
			effect = uitext.Text("dialog.current_food", g.party.Food)
		}
		buttonText.draw(screen, title, card.x+14, card.y+16, color.RGBA{230, 205, 135, 255})
		buttonText.wrapped(ui, screen, detail, layoutRect{card.x + 14, card.y + 50, card.w - 28, 40}, 2, dialogueLineHeight)
		buttonText.draw(screen, effect, card.x+14, card.y+104, color.White)
		buttonText.draw(screen, uitext.Text("dialog.cost_gold", choice.Cost), card.x+14, card.y+132, color.White)
		if !affordable {
			buttonText.draw(screen, uitext.Text("dialog.not_enough_gold"), card.x+14, card.y+152, color.RGBA{225, 105, 105, 255})
		} else if g.selectedChoice == i {
			buttonText.draw(screen, "Selected", card.x+14, card.y+152, color.RGBA{235, 195, 95, 255})
		} else {
			buttonText.draw(screen, uitext.Text("dialog.click_to_select"), card.x+14, card.y+152, color.RGBA{125, 205, 135, 255})
		}
		ui.onClick(card, true, func() {
			g.selectedChoice = i
		})
	}

	selected := choices[g.selectedChoice]
	confirm := tavernServiceConfirmRect(area)
	affordable := g.canAfford(selected.Cost)
	hovered := isMouseHoveringBox(mouseX, mouseY, confirm.x, confirm.y, confirm.right(), confirm.bottom())
	ui.drawButtonFrame(screen, confirm.x, confirm.y, confirm.w, confirm.h, affordable && hovered)
	if !affordable {
		drawFilledRect(screen, confirm.x+4, confirm.y+4, confirm.w-8, confirm.h-8, color.RGBA{25, 3, 3, 55})
	}
	label := uitext.Text("dialog.confirm_rest_gold", selected.Cost)
	if selected.Action == "buy_food" {
		label = uitext.Text("dialog.confirm_rations_gold", selected.Cost)
	}
	buttonText.centered(screen, label, confirm.x+10, confirm.y, confirm.w-20, confirm.h, color.White)
	ui.onClick(confirm, affordable, func() {
		g.pendingTavernAction = selected
	})
}

func (ui *UISystem) drawTavernRumor(screen *ebiten.Image, npc *character.NPC, area layoutRect) {
	drawUITextColored(screen, uitext.Text("dialog.latest_rumor"), area.x+18, area.y+18, color.RGBA{220, 180, 90, 255})
	rumor := ui.game.currentRumorText(tavernRumorSeed(npc, ui.game.npcMapKey(ui.game.world, npc)))
	lines := wrapUIText(rumor, area.w-36)
	for i, line := range lines {
		y := area.y + 56 + i*dialogueLineHeight
		if y >= area.bottom()-20 {
			break
		}
		drawUIText(screen, line, area.x+18, y)
	}
}

func (ih *InputHandler) handleTavernInput() {
	g := ih.game
	tabs, choices := g.tavernTabs(g.dialogNPC)
	if len(tabs) == 0 {
		return
	}
	if g.dialogTab < 0 || g.dialogTab >= len(tabs) {
		g.switchDialogTab(0)
	}

	if choice := g.pendingTavernAction; choice != nil {
		g.pendingTavernAction = nil
		ih.runDialogRow(g.dialogNPC, choice)
		return
	}
	if g.stashDrag.active || g.stashDragPickedUp || ih.game.stackSplitInteractionActive() {
		return
	}
	if ih.keys.Consume(ebiten.KeyTab) {
		g.switchDialogTab(wrapIndex(g.dialogTab, 1, len(tabs)))
		return
	}
	for i := 0; i < len(tabs) && i < 9; i++ {
		if ih.keys.Consume(ebiten.Key1 + ebiten.Key(i)) {
			g.switchDialogTab(i)
			return
		}
	}

	if tabs[g.dialogTab].action != tavernServicesAction {
		return
	}
	if g.selectedChoice < 0 || g.selectedChoice >= len(choices) {
		g.selectedChoice = 0
	}
	if ih.keys.Consume(ebiten.KeyUp) {
		g.selectedChoice = wrapIndex(g.selectedChoice, -1, len(choices))
		return
	}
	if ih.keys.Consume(ebiten.KeyDown) {
		g.selectedChoice = wrapIndex(g.selectedChoice, 1, len(choices))
		return
	}
	if ih.keys.Consume(ebiten.KeyEnter) {
		ih.runDialogRow(g.dialogNPC, choices[g.selectedChoice])
	}
}

func (g *MMGame) closeRosterScreen() {
	g.pendingRosterSwap = nil
	g.rosterScreenOpen = false
	g.rosterSelectedActive = -1
}

func (g *MMGame) closeStashScreen() {
	g.stashScreenOpen = false
	g.clearStashDrag()
}
