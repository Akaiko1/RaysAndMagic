package game

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// drawInventoryContent draws the inventory tab content
func (ui *UISystem) drawInventoryContent(screen *ebiten.Image, content layoutRect) {
	currentChar := ui.game.party.Members[ui.game.selectedChar]
	mouseX, mouseY := pointerPosition()

	layout := computeInventoryContentLayout(content, currentChar.QuickRows())
	paperX, paperY, paperW, paperH := layout.paper.x, layout.paper.y, layout.paper.w, layout.paper.h

	drawLabel := func(label string, r layoutRect, tint color.RGBA) {
		text := clipUIText(label, layout.headingRoom(r)/layout.textScale)
		drawRowHeading(screen, text, r, layout.textScale, tint)
		ui.offerClippedTextTooltip([]string{label}, text != label, r.x, r.y, r.w, r.h)
	}
	build := ui.game.autoBuildFor(currentChar.Class)
	buildLabel := autoBuildLabel(build)
	heading := layout.heroHeading(uiTextWidth(currentChar.Name), coloredTextWidth(buildLabel))
	if heading.apart {
		drawLabel(currentChar.Name, heading.name, rarityGold)
	} else {
		drawScaledTextSegments(screen, []coloredTextSegment{{currentChar.Name, rarityGold}}, heading.name.x, heading.name.y, layout.textScale)
	}
	drawScaledTextSegments(screen, buildLabel, heading.build.x, heading.build.y, heading.buildScale)
	for i, title := range []string{"Personal bag", "Shared bag"} {
		drawLabel(title, layout.headings[i+1], rarityGold)
	}
	for i, label := range []string{fmt.Sprintf("Gold %d", ui.game.party.Gold), fmt.Sprintf("Food %d", ui.game.party.Food)} {
		drawLabel(label, layout.resources[i], color.RGBA{255, 255, 255, 255})
	}

	ui.drawSurface(screen, "inventory_paperdoll_panel", panelFrame, layout.paper, ebiten.ColorScale{})

	var tooltip character.CardRows
	var tooltipItem items.Item
	var tooltipHasItem bool
	var tooltipX, tooltipY int

	for _, slotInfo := range inventoryPaperdollSlots {
		x, y, size := scaleInventorySourceSquare(paperX, paperY, paperW, paperH, inventoryPaperdollSourceW, inventoryPaperdollSourceH, slotInfo.rect)
		w, h := size, size
		ui.drawIconSlotTrim(screen, x, y, w, h)
		item, equipped := currentChar.Equipment[slotInfo.slot]
		isHovering := isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h)
		// While dragging an equippable item, glow every slot it can go into - from
		// the bag, or from another paperdoll slot (a ring to its other finger). The
		// source slot itself never glows.
		if ui.game.drag.active && equipItemMatchesSlot(currentChar, ui.game.dragItem, slotInfo.slot) &&
			(ui.game.dragSrc == dragFromInventory ||
				(ui.game.dragSrc == dragFromEquip && ui.game.dragEquipChar == ui.game.selectedChar && ui.game.dragEquipSlot != slotInfo.slot)) {
			drawRectBorder(screen, x-3, y-3, w+6, h+6, 3, color.RGBA{90, 220, 100, 240})
		}
		if isHovering {
			drawItemSlotHighlight(screen, layoutRect{x, y, w, h}, itemHoverGold, 2)
		}
		ui.equipSlotDropZone(slotInfo.slot, x, y, w, h) // drop inventory item here to equip
		if equipped {
			// Hide the icon while its own slot (on this same character) is dragged off.
			dragging := ui.game.drag.active && ui.game.dragSrc == dragFromEquip &&
				ui.game.dragEquipChar == ui.game.selectedChar && ui.game.dragEquipSlot == slotInfo.slot
			if !dragging {
				// The complete authored icon square belongs on top of the paperdoll.
				// Do not crop, mask, or realign the artwork inside that square.
				ui.drawInventoryItemIcon(screen, item, layoutRect{x, y, w, h}, true)
			}
			ui.handleEquippedItemClick(slotInfo.slot, x-3, y-3, x+w+3, y+h+3)
			ui.equipSlotDragSource(ui.game.selectedChar, slotInfo.slot, item, x, y, w, h) // pick up equipped item
			if isHovering {
				tooltip = GetItemTooltipRows(item, currentChar, ui.game.combat, tooltipDetailHeld())
				tooltipItem = item
				tooltipHasItem = true
				tooltipX = mouseX + 16
				tooltipY = mouseY + 8
				if key := itemCardKey(item); key != "" {
					ui.fullArtCardKey = key
				}
			}
		}
	}

	ui.drawInventoryTabs(screen, layout.categories.x, layout.categories.y, layout.categories.w)
	ui.drawInventoryTabs(screen, layout.personalCategories.x, layout.personalCategories.y, layout.personalCategories.w, currentChar)
	ui.drawInventoryBagGrid(screen, currentChar, layout.personalGrid, layout.personalPager, &ui.personalInventoryPage)
	ui.drawInventoryBagGrid(screen, nil, layout.grid, layout.pager, &ui.inventoryPage)
	ui.drawTabQuickSlots(screen, false, layout.quickSlots, layout.quickSlots2)

	if len(tooltip) > 0 && tooltipHasItem {
		lines := ui.appendCardArtHintRows(tooltip, itemCardKey(tooltipItem))
		ui.queueItemTooltip(lines, tooltipItem, currentChar, tooltipX, tooltipY)
	} else if isMouseHoveringBox(mouseX, mouseY, heading.build.x, heading.build.y, heading.build.right(), heading.build.bottom()) {
		ui.queueCardTooltip(autoBuildTooltipRows(build), nil, nil, nil, "", mouseX+16, mouseY+8)
	}

	ui.drawInventoryContextMenu(screen)

}

// drawPager renders a "< Page x/y >" strip with prev/next buttons spanning width
// w at (x,y), flipping *page on click. Shared by the inventory and merchant
// grids. No-op for a single page. It registers navigation commands against the
// displayed page; onChange runs in Update after a successful flip.
func (ui *UISystem) drawPager(screen *ebiten.Image, x, y, w int, page *int, totalPages int, clickable bool, onChange ...func()) {
	if totalPages <= 1 {
		return
	}
	drawBtn := func(r layoutRect, label string, enabled bool, step int) {
		ui.drawLabelButton(screen, r, pagerButtonLook, label, enabled, clickable, func() {
			*page = max(0, min(totalPages-1, *page+step))
			for _, change := range onChange {
				change()
			}
		})
	}

	prev, next := pagerButtonRects(x, y, w)
	drawBtn(prev, "<", *page > 0, -1)
	drawBtn(next, ">", *page < totalPages-1, 1)

	drawCenteredUIText(screen, uitext.Text("ui.page", *page+1, totalPages), x, y, w, pagerBtnH)
}

// pagerButtonRects are drawPager's Prev and Next buttons for a strip at (x,y)
// spanning w.
func pagerButtonRects(x, y, w int) (prev, next layoutRect) {
	return layoutRect{x, y, pagerBtnW, pagerBtnH}, layoutRect{x + w - pagerBtnW, y, pagerBtnW, pagerBtnH}
}

const (
	inventoryPaperdollSourceW = 683
	inventoryPaperdollSourceH = 1024
	inventoryPaperdollLayoutW = 300
	inventoryPaperdollLayoutH = 450
	// The bag grid panel is laid out on this logical canvas.
	inventoryGridLayoutSize = 300
	// inventoryGridSlots is measured on a canvas of this size, the pixels of
	// the current raster; a re-export at another density keeps the table.
	inventoryGridSlotCanvas = 1024
)

type inventorySourceRect struct {
	x int
	y int
	w int
	h int
}

type inventoryPaperdollSlot struct {
	slot items.EquipSlot
	rect inventorySourceRect
}

// Paperdoll item rectangles cover the complete repeated slot artwork. Their
// coordinates are measured independently from the production image; the source
// art deliberately uses one identical 118x118 master slot in every position.
var inventoryPaperdollSlots = []inventoryPaperdollSlot{
	{items.SlotAmulet, inventorySourceRect{112, 138, 118, 118}},
	{items.SlotQuickAction, inventorySourceRect{452, 138, 118, 118}},
	{items.SlotHelmet, inventorySourceRect{282, 136, 118, 118}},
	{items.SlotMainHand, inventorySourceRect{92, 402, 118, 118}},
	{items.SlotArmor, inventorySourceRect{282, 360, 118, 118}},
	{items.SlotOffHand, inventorySourceRect{470, 402, 118, 118}},
	{items.SlotGauntlets, inventorySourceRect{92, 572, 118, 118}},
	{items.SlotBelt, inventorySourceRect{282, 514, 118, 118}},
	{items.SlotCloak, inventorySourceRect{470, 572, 118, 118}},
	{items.SlotRing1, inventorySourceRect{110, 742, 118, 118}},
	{items.SlotRing2, inventorySourceRect{452, 742, 118, 118}},
	{items.SlotBoots, inventorySourceRect{282, 830, 118, 118}},
}

// The original bag input squares on inventoryGridSlotCanvas.
var inventoryGridSlots = []inventorySourceRect{
	{145, 144, 152, 152}, {338, 144, 152, 152}, {531, 144, 152, 152}, {725, 144, 152, 152},
	{145, 339, 152, 152}, {338, 339, 152, 152}, {531, 339, 152, 152}, {725, 339, 152, 152},
	{145, 533, 152, 152}, {338, 533, 152, 152}, {531, 533, 152, 152}, {725, 533, 152, 152},
	{145, 727, 152, 152}, {338, 727, 152, 152}, {531, 727, 152, 152}, {725, 727, 152, 152},
}

// Keep input on the original cell. The visible icon fills the entire recess.
func inventoryGridCell(grid layoutRect, slot int) layoutRect {
	return inventoryGridSquare(grid, inventoryGridSlots[slot])
}

func inventoryGridRecess(grid layoutRect, slot int) layoutRect {
	const pad = 8
	r := inventoryGridSlots[slot]
	return inventoryGridSquare(grid, inventorySourceRect{r.x - pad, r.y - pad, r.w + 2*pad, r.h + 2*pad})
}

// Hover rings on item cells: gold by default, red over an item the selected
// hero cannot equip, green over the party's bag beside the stash or binder.
var (
	itemHoverGold  = color.RGBA{210, 170, 80, 230}
	itemHoverRed   = color.RGBA{190, 70, 60, 230}
	itemHoverGreen = color.RGBA{120, 200, 120, 220}
)

// drawItemSlotHighlight rings a hovered item cell in tone; gap clears the
// cell's own trim.
func drawItemSlotHighlight(screen *ebiten.Image, cell layoutRect, tone color.RGBA, gap int) {
	drawRectBorder(screen, cell.x-gap, cell.y-gap, cell.w+2*gap, cell.h+2*gap, 2, tone)
}

func inventoryGridSquare(grid layoutRect, src inventorySourceRect) layoutRect {
	x, y, size := scaleInventorySourceSquare(grid.x, grid.y, grid.w, grid.h, inventoryGridSlotCanvas, inventoryGridSlotCanvas, src)
	return layoutRect{x, y, size, size}
}

// scaleInventorySourceSquare keeps an authored square centered after scaling.
// Rounding its center and size once avoids the drift caused by independently
// truncating the left edge, top edge, width, and height.
func scaleInventorySourceSquare(dstX, dstY, dstW, dstH, srcW, srcH int, r inventorySourceRect) (int, int, int) {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 || r.w <= 0 || r.h <= 0 {
		return dstX, dstY, 0
	}
	scaleX := float64(dstW) / float64(srcW)
	scaleY := float64(dstH) / float64(srcH)
	size := max(1, int(math.Round(float64(min(r.w, r.h))*min(scaleX, scaleY))))
	centerX := float64(dstX) + (float64(r.x)+float64(r.w)/2)*scaleX
	centerY := float64(dstY) + (float64(r.y)+float64(r.h)/2)*scaleY
	x := int(math.Round(centerX - float64(size)/2))
	y := int(math.Round(centerY - float64(size)/2))
	return x, y, size
}

// inventoryHardBlocked reports modal state that forbids even a picked-up split
// fragment. inventoryInputBlocked additionally blocks ordinary inventory clicks
// while that fragment is waiting for its destination.
func (ui *UISystem) inventoryHardBlocked() bool {
	return ui.modalLayerOwnsInput()
}

// inventoryInputBlocked reports whether a modal popup or picked-up fragment
// should swallow ordinary inventory clicks. The revival picker holds an
// inventory index across frames, so any click that mutates inventory (equip,
// use, discard) would invalidate it.
func (ui *UISystem) inventoryInputBlocked() bool {
	return ui.inventoryHardBlocked() || ui.game.dragPickedUp
}

func (ui *UISystem) canSelectedCharacterEquipInventoryItem(item items.Item) bool {
	currentChar := ui.game.party.Members[ui.game.selectedChar]
	if item.Type != items.ItemWeapon && item.Type != items.ItemArmor && item.Type != items.ItemAccessory {
		return true
	}
	slot, ok := currentChar.EquipDestination(item)
	return ok && currentChar.ItemFitsSlot(item, slot)
}

func (ui *UISystem) drawInventoryItemIcon(screen *ebiten.Image, item items.Item, slot layoutRect, enabled bool) {
	var actor *character.MMCharacter
	if g := ui.game; g.party != nil && g.selectedChar >= 0 && g.selectedChar < len(g.party.Members) {
		actor = g.party.Members[g.selectedChar]
	}
	ui.drawItemIcon(screen, item, slot, enabled, false, actor)
}

type relicIcon struct {
	image *ebiten.Image
	time  float64
}

// ItemIcon keeps the loaded frame and replaces only travel relic art. Use
// UI seconds so the orb keeps spinning even when the world is paused.
func (r *DeviceRenderer) ItemIcon(icon graphics.IconLayers, key string, now float64) graphics.IconLayers {
	itemKey, ok := strings.CutPrefix(key, config.ItemIconPrefix)
	if !ok || icon.Art == nil {
		return icon
	}
	d, found := config.GetItemDefinition(itemKey)
	if !found || d.TravelRelic == nil {
		return icon
	}
	element, _ := character.ElementIndex(d.TravelRelic.School)
	entry := &r.icons[element]
	if entry.image == nil {
		entry.image = ebiten.NewImage(128, 128)
		entry.time = -1
	}
	if now != entry.time {
		entry.image.Fill(color.Black)
		r.deviceShape(entry.image, element, 64, 64, 44, now)
		entry.time = now
	}
	icon.Art = entry.image
	return icon
}

// Close releases the renderer's own offscreens, never the borrowed icon art.
func (r *DeviceRenderer) Close() {
	for i := range r.icons {
		if img := r.icons[i].image; img != nil {
			img.Deallocate()
			r.icons[i] = relicIcon{}
		}
	}
}

func (ui *UISystem) contentIcon(key string) graphics.IconLayers {
	return ui.devices.ItemIcon(ui.game.sprites.ContentIcon(key), key, ui.game.uiSeconds())
}

// Slot art and the surrounding trim share the same snapped pixel edges.
func (ui *UISystem) drawSlotIcon(dst *ebiten.Image, key string, slot layoutRect) {
	cell, _ := framePixels(slot, uiScaleOf(dst), slotFrame, false)
	icon := ui.contentIcon(key)
	icon.DrawInSlot(dst, cell)
}

// The entire framed icon fills the slot. Any metal trim belongs outside it.
func (ui *UISystem) drawItemIcon(screen *ebiten.Image, item items.Item, slot layoutRect, enabled, showSingleCount bool, actor *character.MMCharacter) {
	iconSize := min(slot.w, slot.h)
	if iconSize <= 0 {
		return
	}
	iconX := slot.x + (slot.w-iconSize)/2
	iconY := slot.y + (slot.h-iconSize)/2
	if key := itemTooltipIconName(item); ui.game.sprites.HasSprite(key) {
		ui.drawSlotIcon(screen, key, layoutRect{iconX, iconY, iconSize, iconSize})
	} else {
		ui.drawIconOrInitials(screen, "", item.Name, iconX, iconY, iconSize, color.RGBA{22, 18, 24, 210}, color.RGBA{150, 110, 52, 220})
	}
	switch item.Type {
	case items.ItemBattleSpell, items.ItemUtilitySpell:
		ui.drawPersonalReuse(screen, actor, string(item.SpellEffect), iconX, iconY, iconSize)
	case items.ItemTechnique:
		ui.drawPersonalReuse(screen, actor, config.TechniqueID(item.Technique), iconX, iconY, iconSize)
	case items.ItemDevice:
		drawDeviceCooldown(screen, item, iconX, iconY, iconSize)
	}
	if !enabled {
		drawFilledRect(screen, iconX, iconY, iconSize, iconSize, color.RGBA{60, 0, 0, 90})
	}
	// Stack count, bottom-right. Every icon surface (bag, quick slots,
	// merchant grids, stash) shares this renderer, so stacks read the same
	// everywhere.
	n := item.Count()
	if item.Type == items.ItemThrowable {
		n = ui.game.flaskStock(actor, item.Flask)
	}
	if n > 1 || item.Type == items.ItemThrowable || showSingleCount && item.Stackable() {
		drawItemCountBadge(screen, n, iconX, iconY, iconSize)
	}
}

// drawItemCountBadge is the count every item surface shows: the metal digits
// at native size, independent of the icon's scale, in the bottom-right corner
// of the icon's square at (x, y). Their shadow follows the digits; there is
// no backing rectangle. Digits that would leave the icon on its left give way to
// the small ones of a stack tag; an icon those would leave or hide shows no count.
func drawItemCountBadge(dst *ebiten.Image, n, x, y, size int) {
	glyph := outlinedLabelImage(fmt.Sprint(n), itemCountMetal)
	gw, gh := glyph.Bounds().Dx(), glyph.Bounds().Dy()
	if max(gw-uiLabelRadius, uiTextCharHeight) > size {
		if max(stackTag(n).Bounds().Dx()-uiLabelRadius, 2*stackTagGlyphH) <= size {
			drawStackTag(dst, layoutRect{x, y, size, size}, n)
		}
		return
	}
	drawImageScaled(dst, glyph, x+size-gw, y+size-gh+uiLabelMaskH-uiTextCharHeight, gw, gh)
}

// itemDiscardable: quest items are undiscardable unless the item itself opts
// out via `discardable: true` (e.g. the Lich Phylactery - a choice the player
// may refuse and toss).
func itemDiscardable(item items.Item) bool {
	return item.Type != items.ItemQuest || item.Attributes["discardable"] > 0
}

func (ui *UISystem) drawInventoryContextMenu(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	if !ui.inventoryContextOpen {
		return
	}

	bag := ui.inventoryContextBag()
	idx := ui.inventoryContextIndex
	if idx < 0 || idx >= len(bag.Items()) {
		ui.inventoryContextOpen = false
		return
	}
	item := bag.Items()[idx]
	canSplit := item.Stackable() && item.Count() > 1
	target, moveLabel := ui.inventoryMoveTarget(ui.inventoryContextOwner)
	labels := []string{"Discard"}
	if canSplit {
		labels = append(labels, "Split...")
	}
	labels = append(labels, moveLabel)
	menuW, menuH := 166, 24*len(labels)
	x := min(ui.inventoryContextX, uiBounds(screen).Dx()-menuW-4)
	y := min(ui.inventoryContextY, uiBounds(screen).Dy()-menuH-4)
	ui.drawThemeFrame(screen, x, y, menuW, menuH)
	for i, label := range labels {
		drawCenteredUIText(screen, label, x, y+i*24, menuW, 24)
	}
	if ui.inventoryInputBlocked() {
		return
	}
	ui.onDisplayedInput(uiCommandClick, layoutRect{}, func() {
		switch {
		case ui.game.consumeLeftClickIn(x, y, x+menuW, y+24):
			if !itemDiscardable(item) {
				ui.game.AddCombatMessage(uitext.Text("combat.cannot_discard", item.Name))
			} else {
				bag.Consume(idx, 1)
				ui.game.AddCombatMessage(uitext.Text("combat.discarded", item.Name))
			}
			ui.inventoryContextOpen = false
		case ui.game.consumeLeftClickIn(x, y+(len(labels)-1)*24, x+menuW, y+len(labels)*24):
			bag.MoveTo(ui.game.party.Bag(target), idx, item.Count())
			ui.inventoryContextOpen = false
		case canSplit && ui.game.consumeLeftClickIn(x, y+24, x+menuW, y+48):
			ui.openStackSplitPicker(stackSplitPickerInventory, idx, item, ui.inventoryContextOwner)
		case ui.game.consumeLeftClick():
			ui.inventoryContextOpen = false
		}
	})
}

const pagerBtnW, pagerBtnH = 30, 18

// drawSpellbookContent draws the spellbook tab content. The parchment spread
// contains spell cards only; identity, navigation, controls and quick slots
// live in the surrounding fullscreen hub.
func (ui *UISystem) drawSpellbookContent(screen *ebiten.Image, content layoutRect) {
	currentChar := ui.game.party.Members[ui.game.selectedChar]
	switch surface := characterBookSurface(currentChar); surface {
	case alchemySurface, techniqueSurface:
		ui.drawRareClassBook(screen, content, currentChar, surface == alchemySurface)
		return
	case trapSurface:
		ui.drawTrapBookContent(screen, content)
		return
	}
	schools := spellbookSchoolsWithSpells(currentChar)

	// Validate and fix selected school index if it's out of bounds
	if ui.game.selectedSchool < 0 || ui.game.selectedSchool >= len(schools) {
		ui.game.selectedSchool = 0
		ui.game.selectedSpell = -1
	}

	bl := computeBookLayout(content, currentChar.QuickRows())
	header := fmt.Sprintf("%s - Spellbook", currentChar.Name)
	if ui.game.selectedSchool >= 0 && ui.game.selectedSchool < len(schools) {
		header += " - " + schools[ui.game.selectedSchool].DisplayName() + " Magic"
	}
	drawCenteredUIText(screen, header, bl.header.x, bl.header.y, bl.header.w, bl.header.h)

	// Draw bookmarks first so the book sprite hides the inserted portion.
	if len(schools) > 0 {
		ui.drawSpellbookSchoolTabs(screen, schools, ui.game.selectedSchool, bl)
	}

	ui.drawOpenBook(screen, bl)

	if len(schools) == 0 {
		drawCenteredUIText(screen, "No magic schools available", bl.bookX+24, bl.bookY, bl.bookW-48, bl.bookH)
		return
	}

	var spellTooltip character.CardRows
	var spellCompareTooltip character.CardRows
	var spellTooltipID spells.SpellID
	var tooltipX, tooltipY int

	if ui.game.selectedSchool < 0 || ui.game.selectedSchool >= len(schools) {
		return
	}

	selectedSchool := schools[ui.game.selectedSchool]
	schoolSpells := currentChar.GetSpellsForSchool(selectedSchool)
	if ui.game.selectedSpell >= len(schoolSpells) {
		ui.game.selectedSpell = 0
	}
	perSpread := bl.cardsPerSpread()
	totalPages := pageCount(len(schoolSpells), perSpread)
	if ui.game.selectedSpell >= 0 {
		ui.spellPage = ui.game.selectedSpell / perSpread
	}
	clampPage(&ui.spellPage, totalPages)

	mouseX, mouseY := uiCursorPosition()
	pageStart := ui.spellPage * perSpread
	pageEnd := min(len(schoolSpells), pageStart+perSpread)
	for spellIndex := pageStart; spellIndex < pageEnd; spellIndex++ {
		spellID := schoolSpells[spellIndex]
		def, err := spells.GetSpellDefinitionByID(spellID)
		if err != nil {
			continue
		}

		card := bl.card(spellIndex-pageStart, def.Name)
		stats := makeSpellStatsRow(bl.text.font, card.stats, def.HasAutocast())
		ui.spellAutocastControl(screen, bl.text.font, currentChar, def, stats)
		ui.handleSpellbookSpellClick(card.bounds, ui.game.selectedSchool, spellIndex)
		ui.onDisplayedInput(uiCommandDrag, card.bounds, func() {
			// Checkbox ownership also excludes the press from the drag phase,
			// which runs before queued click handlers consume the same gesture.
			if !stats.onAuto(ui.game.drag.startX, ui.game.drag.startY) {
				ui.quickSpellCardDragSource(spellID, card.bounds)
			}
		})
		isSelected := spellIndex == ui.game.selectedSpell
		isHovering := card.hovered(mouseX, mouseY) && !stats.onAuto(mouseX, mouseY)
		ui.drawSpellbookSpellCard(screen, bl, card, stats.cost, spellID, def, currentChar, selectedSchool, isSelected, isHovering)

		if isHovering {
			spellTooltip = GetSpellTooltipRows(spellID, currentChar, ui.game.combat, tooltipDetailHeld())
			spellCompareTooltip = GetSpellComparisonTooltipRows(spellID, currentChar, ui.game.combat)
			spellTooltipID = spellID
			tooltipX = mouseX + 16
			tooltipY = mouseY + 8
		}
	}

	// Draw spell tooltip if hovering over a spell
	if len(spellTooltip) > 0 {
		lines := spellTooltip
		plate := color.Color(nil)
		if def, err := spells.GetSpellDefinitionByID(spellTooltipID); err == nil {
			plate = schoolPlateColor(def.School)
		}
		ui.queueCardTooltip(lines, nil, plate, nil, spellTooltipIconName(spellTooltipID), tooltipX, tooltipY)
		if len(spellCompareTooltip) > 0 {
			compareLines := spellCompareTooltip
			ui.queueCardComparison(compareLines, nil, plate, nil)
		}
	}

	ui.drawPager(screen, bl.pager.x, bl.pager.y, bl.pager.w, &ui.spellPage, totalPages, !ui.modalLayerOwnsInput(), func() {
		ui.game.selectedSpell = -1
	})
	ui.drawTabQuickSlots(screen, true, bl.quick, bl.quick2)
	drawCenteredUIText(screen, bookControlsHint, bl.controls.x, bl.controls.y, bl.controls.w, bl.controls.h)
}

func spellbookSchoolsWithSpells(currentChar *character.MMCharacter) []character.MagicSchoolID {
	available := currentChar.GetAvailableSchools()
	schools := make([]character.MagicSchoolID, 0, len(available))
	for _, school := range available {
		if len(currentChar.GetSpellsForSchool(school)) > 0 {
			schools = append(schools, school)
		}
	}
	return schools
}

func (ui *UISystem) drawSpellbookSchoolTabs(screen *ebiten.Image, schools []character.MagicSchoolID, selectedSchool int, bl bookLayout) {
	if len(schools) == 0 {
		return
	}
	for i, tab := range bl.schoolTabRects(len(schools), selectedSchool) {
		school := schools[i]
		ui.handleSpellbookSchoolClick(tab, i, school)
		drawImageScaled(screen, ui.game.sprites.GetSprite("spellbook_tab_"+school.String()), tab.x, tab.y, tab.w, tab.h)
	}
}

func (ui *UISystem) drawSpellbookSpellCard(screen *ebiten.Image, bl bookLayout, card bookCard, costLine layoutRect, spellID spells.SpellID, def spells.SpellDefinition, currentChar *character.MMCharacter, school character.MagicSchoolID, selected, hovered bool) {
	// Use the same discounted cost as casting for the red availability rim.
	cost := currentChar.MeditatedSPCost(def.SpellPointsCost)
	quick, equipped := currentChar.Equipment[items.SlotQuickAction]
	icon := ui.drawBookIcon(screen, spellTooltipIconName(spellID), def.Name, card.bounds, bl.iconSize, color.RGBA{218, 170, 72, 255}, bookIconState{
		selected: selected, hovered: hovered, tint: SchoolColor(school.String()),
		equipped:   equipped && string(quick.SpellEffect) == string(spellID),
		affordable: currentChar.SpellPoints >= cost,
	})
	ui.drawPersonalReuse(screen, currentChar, string(spellID), icon.x, icon.y, bl.iconSize)
	drawCenteredRows(screen, bl.text.font, card.lines, card.name, color.White)
	normalText.centeredIn(screen, bl.text.font, spellCostText(cost), costLine, color.White)
}

// drawIconOrInitials draws atlas sprite icon in the square at (x, y), or when
// the atlas lacks it a fill tile with the initials of name; a zero border
// leaves the tile unframed.
func (ui *UISystem) drawIconOrInitials(dst *ebiten.Image, icon, name string, x, y, size int, fill, border color.RGBA) {
	if icon != "" && ui.game.sprites.HasSprite(icon) {
		ui.drawInterfaceIcon(dst, icon, x, y, size, size)
		return
	}
	drawFilledRect(dst, x, y, size, size, fill)
	if border != (color.RGBA{}) {
		drawRectBorder(dst, x, y, size, size, 1, border)
	}
	drawCenteredUIText(dst, spellInitials(name), x, y, size, size)
}

func spellInitials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "?"
	}
	initials := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		initials += strings.ToUpper(part[:1])
		if len(initials) >= 2 {
			break
		}
	}
	return initials
}

// handleInventoryItemClick handles double-click to equip items from inventory
func (ui *UISystem) handleInventoryItemClick(itemIndex int, x1, y1, x2, y2 int, owner ...*character.MMCharacter) {
	ui.onGatedClick(layoutRect{x1, y1, x2 - x1, y2 - y1}, func() bool { return !ui.inventoryInputBlocked() }, func() {
		// Only a fast second click acts; a pause leaves this as selection. The
		// pair resets, or a burst of clicks would equip the whole cascade of
		// items that shifts into this index.
		bagOwner := ui.game.party.Bag(owner...).Owner
		if ui.bagClicks.click(bagClickKey{itemIndex, bagOwner}, ui.game.mouseLeftClickAt) {
			ui.game.useBagItem(itemIndex, bagOwner)
		}
	})
}

// handleEquippedItemClick handles double-click to unequip items from equipment slots
func (ui *UISystem) handleEquippedItemClick(slot items.EquipSlot, x1, y1, x2, y2 int) {
	ui.onGatedClick(layoutRect{x1, y1, x2 - x1, y2 - y1}, func() bool { return !ui.inventoryInputBlocked() }, func() {
		// Only a fast second click acts; a pause leaves this as selection.
		if !ui.equipClicks.click(slot, ui.game.mouseLeftClickAt) {
			return
		}
		currentChar := ui.game.party.Members[ui.game.selectedChar]
		if item, exists := currentChar.Equipment[slot]; exists {
			itemName := item.Name
			if ui.game.unequipPartyItemToInventory(slot, ui.game.selectedChar, currentChar) {
				ui.game.AddCombatMessage(uitext.Text("combat.unequipped", currentChar.Name, itemName))
			} else {
				ui.game.AddCombatMessage(uitext.Text("combat.cannot_unequip_this_item"))
			}
		}
	})
}
