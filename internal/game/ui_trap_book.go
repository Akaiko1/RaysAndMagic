package game

import (
	"image/color"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// The thief's trap book - rendered in the spellbook tab slot for characters
// with the Trapper skill (they have no magic schools). Spell-like controls:
// click / Up-Down browse, double-click equips, and Enter/F uses the selection.

// drawTrapBookContent mirrors the spellbook layout on the trap_recipe book art.
func (ui *UISystem) drawTrapBookContent(screen *ebiten.Image, content layoutRect) {
	currentChar := ui.game.party.Members[ui.game.selectedChar]

	bl := computeTrapBookLayout(content, currentChar.QuickRows())

	drawCenteredUIText(screen, uitext.Text("trap.book_title", currentChar.Name), bl.header.x, bl.header.y, bl.header.w, bl.header.h)
	ui.drawOpenBook(screen, bl)

	keys := availableTraps(currentChar)
	mouseX, mouseY := uiCursorPosition()

	var tooltip character.CardRows
	var tooltipIcon string
	var tooltipX, tooltipY int

	if ui.game.selectedTrap >= len(keys) || ui.game.selectedTrap < 0 {
		ui.game.selectedTrap = 0
	}
	perSpread := bl.cardsPerSpread()
	totalPages := pageCount(len(keys), perSpread)
	ui.spellPage = ui.game.selectedTrap / perSpread
	clampPage(&ui.spellPage, totalPages)

	pageStart := ui.spellPage * perSpread
	pageEnd := min(len(keys), pageStart+perSpread)
	for i := pageStart; i < pageEnd; i++ {
		key := keys[i]
		def, ok := config.GetTrapDefinition(key)
		if !ok {
			continue
		}
		card := bl.card(i-pageStart, def.Name)
		ui.handleBookEntryClick(card.bounds, -1, i, func() {
			ui.game.selectedTrap = i
		}, func() { equipTrap(currentChar, key) })
		ui.quickTrapCardDragSource(key, card.bounds)
		hovered := card.hovered(mouseX, mouseY)
		ui.drawTrapCard(screen, bl, card, key, def, currentChar, i == ui.game.selectedTrap, hovered)

		if hovered {
			tooltip = trapTooltipRows(key, def, currentChar, ui.game.combat)
			tooltipIcon = def.Icon
			tooltipX, tooltipY = mouseX+16, mouseY+8
		}
	}

	if len(tooltip) > 0 {
		ui.queueCardTooltip(tooltip, nil, woodPlateColor, nil, tooltipIcon, tooltipX, tooltipY)
	}
	ui.drawPager(screen, bl.pager.x, bl.pager.y, bl.pager.w, &ui.spellPage, totalPages, !ui.modalLayerOwnsInput(), func() {
		ui.game.selectedTrap = ui.spellPage * perSpread
	})
	ui.drawTabQuickSlots(screen, true, bl.quick, bl.quick2)
	drawCenteredUIText(screen, bookControlsHint, bl.controls.x, bl.controls.y, bl.controls.w, bl.controls.h)
}

// drawTrapCard renders one trap entry: icon, name, SP/level row. The browse
// selection and quick-slot marker use the same icon treatment as spells.
func (ui *UISystem) drawTrapCard(screen *ebiten.Image, bl bookLayout, card bookCard, key string, def *config.TrapDefinitionConfig, char *character.MMCharacter, selected, hovered bool) {
	cost := char.MeditatedSPCost(def.SPCost)
	armed, equipped := equippedTrapKey(char)
	ui.drawBookIcon(screen, def.Icon, def.Name, card.bounds, bl.iconSize, color.RGBA{}, bookIconState{
		selected: selected, hovered: hovered, tint: SchoolColor(def.Element),
		equipped: equipped && armed == key, locked: char.Level < def.Level,
		affordable: char.SpellPoints >= cost,
	})
	drawCenteredRows(screen, bl.text.font, card.lines, card.name, color.White)
	normalText.centeredIn(screen, bl.text.font, uitext.Text("trap.book_cost_level", cost, def.Level), card.stats, color.White)
}

// trapTooltipRows renders the unified template card for a trap (the same
// builder the quick-slot hover uses).
func trapTooltipRows(key string, def *config.TrapDefinitionConfig, char *character.MMCharacter, cs *CombatSystem) character.CardRows {
	out := buildTrapTooltipUnifiedRows(key, def, char, cs, tooltipDetailHeld())
	if def.Description != "" {
		out.Add(character.CardRowSpacer, "")
		out.Add(character.CardRowFlavor, "\""+def.Description+"\"")
	}
	return out
}
