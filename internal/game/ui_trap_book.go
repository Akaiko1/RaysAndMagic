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

	bl := computeBookLayout(content, currentChar.QuickRows())

	drawCenteredUIText(screen, uitext.Text("trap.book_title", currentChar.Name), bl.header.x, bl.header.y, bl.header.w, bl.header.h)
	ui.drawOpenBook(screen, bl, "trap_recipe_book_open")

	keys := availableTraps(currentChar)
	if len(keys) == 0 {
		drawCenteredUIText(screen, uitext.Text("trap.none_known"), bl.bookX+24, bl.bookY+bl.bookH/2-8, bl.bookW-48, 20)
		return
	}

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
		cardX, cardY := bl.cardPos(i - pageStart)
		if cardY+bl.cardH > bl.gridMaxY {
			continue
		}

		ui.handleBookEntryClick(layoutRect{cardX, cardY, bl.cardW, bl.cardH}, -1, i, func() {
			ui.game.selectedTrap = i
		}, func() { equipTrap(currentChar, key) })
		ui.quickTrapCardDragSource(key, cardX, cardY, bl.cardW, bl.cardH)
		hovered := mouseX >= cardX && mouseX < cardX+bl.cardW && mouseY >= cardY && mouseY < cardY+bl.cardH
		ui.drawTrapCard(screen, cardX, cardY, bl.cardW, bl.iconSize, key, def, currentChar, i == ui.game.selectedTrap, hovered)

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
func (ui *UISystem) drawTrapCard(screen *ebiten.Image, x, y, w, iconSize int, key string, def *config.TrapDefinitionConfig, char *character.MMCharacter, selected, hovered bool) {
	cost := char.MeditatedSPCost(def.SPCost)
	armed, equipped := equippedTrapKey(char)
	ui.drawBookIcon(screen, def.Icon, def.Name, x, y, w, iconSize, color.RGBA{}, bookIconState{
		selected: selected, hovered: hovered, tint: SchoolColor(def.Element),
		equipped: equipped && armed == key, locked: char.Level < def.Level,
		affordable: char.SpellPoints >= cost,
	})
	nameY := y + iconSize + 8
	drawCenteredUIText(screen, def.Name, x+4, nameY, w-8, uiTextCharHeight)
	drawCenteredUIText(screen, uitext.Text("trap.book_cost_level", cost, def.Level), x+4, nameY+uiTextCharHeight+2, w-8, uiTextCharHeight)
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
