package main

// Shared top page bar and scrollable catalog-card layout. Hover tooltips show
// the full data for the card under the cursor.

import (
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"ugataima/internal/character"
	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

// Layout constants for the content grid.
const (
	contentPad              = 16
	contentCardW            = 220
	contentCardH            = 96
	contentCardGap          = 12
	contentIconSize         = 64
	contentTextInset        = 8 + contentIconSize + 10
	skillInset              = 12
	contentSectionH         = 28
	contentSectionMarginTop = 10
	contentSectionMarginBot = 6
)

// Tabs spend spare width on padding rather than stretching the artwork.
// All tabs keep their labels and shortcut caps at the smallest canvas.
func pageTabLayout(width int) [len(pageTabDefs)]rect {
	var boxes [len(pageTabDefs)]rect
	x := 8
	for i, def := range pageTabDefs {
		if def.divider {
			x += 12
		}
		w := game.ShadedTextWidth(def.label) + game.ShadedTextWidth(def.hotkey) + 46
		boxes[i] = rect{x, 0, w, pageBarHeight}
		x += w + 2
	}
	extra := min(max(0, width-x-6), len(boxes)*44)
	for i := range boxes {
		dx := i * extra / len(boxes)
		boxes[i].x += dx
		boxes[i].w += (i+1)*extra/len(boxes) - dx
	}
	return boxes
}

func (v *viewer) drawPageBar(screen *ebiten.Image) {
	w := screen.Bounds().Dx()
	drawFilledRect(screen, 0, 0, w, pageBarHeight, overlayBG)
	drawFilledRect(screen, 0, pageBarHeight-1, w, 1, overlayBorder)
	for i, r := range pageTabLayout(w) {
		def := pageTabDefs[i]
		selected := v.page == def.page
		ink := tabSurface(screen, r, selected, v.liveControls() && r.hovered())
		capW := game.ShadedTextWidth(def.hotkey) + 6
		start := r.x + (r.w-24-4-game.ShadedTextWidth(def.label)-6-capW)/2
		if pic := v.tileSpriteThumbnail(def.art); pic != nil {
			drawImageScaled(screen, pic, start, (r.h-24)/2, 24, 24)
		}
		game.DrawEditorText(screen, def.label, start+28, (r.h-16)/2, ink)
		cap := rect{r.x + r.w - (start - r.x) - capW, (r.h - 20) / 2, capW, 20}
		drawKeycap(screen, cap, def.hotkey, selected)
	}
}

func (v *viewer) handlePageBarClick() {
	mx, my := ebiten.CursorPosition()
	w, _ := v.canvasSize()
	for i, box := range pageTabLayout(w) {
		if box.contains(mx, my) {
			v.switchPage(pageTabDefs[i].page)
			return
		}
	}
	v.leavingPage()
}

// A school and an item or skill section can have the same title.
func (v *viewer) gridGroup(section string) string {
	return "grid/" + strconv.Itoa(v.page) + "/" + section
}

func (v *viewer) gridFoldControl(r rect) catalogControl {
	c := v.catalogFoldControl(r, "", v.gridSections)
	if toggle := c.action; toggle != nil {
		c.action = func() { toggle(); v.pageScroll[v.page] = 0 }
	}
	return c
}

func (v *viewer) gridSections() []catalogEntryRow {
	return v.gridSectionRows.get([2]int{v.page, v.browser.revision}, func() []catalogEntryRow {
		var out []catalogEntryRow
		last := ""
		for _, c := range v.pageCards[v.page] {
			if c.section != last {
				last = c.section
				out = append(out, catalogEntryRow{index: -1, group: v.gridGroup(last)})
			}
		}
		return out
	})
}

func (v *viewer) toggleGridHeader(x, y int) bool {
	left, top, w, h := v.contentArea()
	if !pointInRect(x, y, left, top, w, h) {
		return false
	}
	y += v.pageScroll[v.page] - top
	group := ""
	v.layoutCards(func(cell catalogCell) {
		if cell.header && cell.box.contains(x, y) {
			group = v.gridGroup(v.pageCards[v.page][cell.index].section)
		}
	})
	if group == "" {
		return false
	}
	v.toggleCatalogSection(group)
	v.pageScroll[v.page] = min(v.pageScroll[v.page], v.contentLimit())
	return true
}

// The index borrows positions from the live page layout. A resize while
// the picker is open can change the number of columns or wrap a hero's story.
func (v *viewer) referenceControls() []catalogControl {
	find := "Find character"
	switch v.page {
	case pageItems:
		find = "Find item"
	case pageSpells:
		find = "Find spell or technique"
	case pageSkills:
		find = "Find skill or stat"
	}
	r := rect{contentPad, pageBarHeight + 8, 208, 36}
	out := []catalogControl{{r: r, label: find, style: picker, action: func() { v.openReferenceJump(find, false) }}}
	if v.page != pageChars {
		r.x += r.w + 8
		r.w = 168
		const title = "Jump to category"
		out = append(out, catalogControl{r: r, label: title, style: picker, action: func() { v.openReferenceJump(title, true) }})
		if v.page != pageItems {
			out = append(out, v.gridFoldControl(rect{r.x + r.w + 8, r.y, 124, r.h}))
		}
	}
	return out
}

func (v *viewer) openReferenceJump(title string, categories bool) {
	var names []string
	index := map[string]int{}
	if v.page == pageChars {
		for i, d := range v.characterDetails() {
			index[d.rows[0].text] = i
			names = append(names, d.rows[0].text)
		}
	} else {
		// Include collapsed sections. The chosen destination opens before
		// the live layout is measured.
		for i, card := range v.pageCards[v.page] {
			name := card.section
			if !categories {
				name = card.name + "  /  " + card.section + "  /  " + card.key
			} else if _, ok := index[name]; ok {
				continue
			}
			index[name] = i
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	v.catalogChoose(title, names, func(choice string) {
		target, ok := index[choice]
		if !ok {
			return
		}
		y := 0
		if v.page == pageChars {
			for _, d := range v.characterDetails()[:target] {
				y += v.charPanelHeight(&d) + charPanelGap
			}
		} else {
			v.foundCard = nil
			delete(v.browser.closed, v.gridGroup(v.pageCards[v.page][target].section))
			sectionY := 0
			v.layoutCards(func(c catalogCell) {
				if c.header {
					sectionY = c.box.y
				}
				if c.header == categories && c.index == target {
					y = c.box.y
					if !categories {
						v.foundCard = &v.pageCards[v.page][c.index]
						// Keep a heading with its first row. Later rows start
						// flush, without a sliver of the previous card.
						if y-sectionY < contentCardH {
							y = sectionY
						}
					}
				}
			})
		}
		v.pageScroll[v.page] = min(y, v.contentLimit())
	})
}

func (v *viewer) drawReferenceBar(dst *ebiten.Image) {
	var end rect
	for _, c := range v.referenceControls() {
		v.drawCommand(dst, c.r, c.label, c.style, false, c.action != nil)
		end = c.r
	}
	hint := "Search by name or key   |   Hover for details"
	if v.page == pageChars {
		hint = "Choose a hero or scroll   |   Hover over equipment and spells for details"
	}
	game.DrawEditorText(dst, hint, end.x+end.w+16, end.y+10, overlayMuted)
}

// contentArea is the scrollable region of the card and character pages.
func (v *viewer) contentArea() (x, y, w, h int) {
	cw, ch := v.canvasSize()
	x, y = contentPad, pageBarHeight+52
	return x, y, cw - 2*contentPad, ch - y - contentPad
}

// The gutter sits outside the cards and their hover targets.
func (v *viewer) contentTrack() rect {
	x, y, w, h := v.contentArea()
	return rect{x + w, y, contentPad - 4, h}
}

func (v *viewer) contentLimit() int {
	if v.page == pageChars {
		return v.maxCharactersScroll()
	}
	return max(0, v.layoutCards(nil)-v.contentTrack().h)
}

func (v *viewer) drawContentTrack(screen *ebiten.Image) {
	track := v.contentTrack()
	drawCatalogScroll(screen, track, v.pageScroll[v.page], track.h+v.contentLimit())
}

type catalogCell struct {
	index  int
	box    rect
	header bool
}

// One layout supplies the scroll extent, the painted boxes and the hover
// geometry. Positions are relative to the top of the page before scrolling.
func (v *viewer) layoutCards(visit func(catalogCell)) int {
	x, _, w, _ := v.contentArea()
	columns := max(1, (w+contentCardGap)/(contentCardW+contentCardGap))
	y, col := 0, 0
	section := ""
	folded := false
	cards := v.pageCards[v.page]
	for i := range cards {
		card := &cards[i]
		if card.section != section {
			if section != "" {
				if col != 0 {
					y += contentCardH + contentCardGap
					col = 0
				}
				y += contentSectionMarginTop
			}
			if visit != nil {
				visit(catalogCell{i, rect{x, y, w, contentSectionH}, true})
			}
			y += contentSectionH + contentSectionMarginBot
			section = card.section
			folded = v.browser.closed[v.gridGroup(section)]
		}
		if folded {
			continue
		}
		if visit != nil {
			visit(catalogCell{i, rect{x + col*(contentCardW+contentCardGap), y, contentCardW, contentCardH}, false})
		}
		col++
		if col == columns {
			y += contentCardH + contentCardGap
			col = 0
		}
	}
	if col != 0 {
		y += contentCardH
	}
	return y
}

func (v *viewer) drawContentPage(screen *ebiten.Image) {
	cards := v.pageCards[v.page]
	if len(cards) == 0 {
		game.DrawPlainText(screen, "no content loaded", contentPad, pageBarHeight+52)
		return
	}
	x, y, w, h := v.contentArea()
	area := rect{x, y, w, h}
	clip := catalogClip(screen, area)
	var hovered *contentCard
	inside := area.hovered() && v.liveControls()
	total := v.layoutCards(func(cell catalogCell) {
		r := cell.box
		r.y += y - v.pageScroll[v.page]
		if r.y+r.h <= y || r.y >= y+h {
			return
		}
		c := &cards[cell.index]
		if cell.header {
			mark := "- "
			if v.browser.closed[v.gridGroup(c.section)] {
				mark = "+ "
			}
			v.section(clip, r, mark+c.section)
			return
		}
		hover := inside && r.hovered()
		if hover {
			hovered = c
		}
		v.drawCard(clip, c, r, hover)
	})
	drawCatalogScroll(screen, v.contentTrack(), v.pageScroll[v.page], total)
	if hovered != nil {
		mx, my := ebiten.CursorPosition()
		drawCardTooltip(screen, hovered, mx, my, x, w)
	}
}

func cardSummary(c contentCard) []string {
	text, width := c.subtitle, contentCardW-contentTextInset-8
	if c.kind == cardSkill {
		text, _, _ = strings.Cut(c.description, "\n")
		width = contentCardW - 2*skillInset
	}
	if text == "" {
		return nil
	}
	cols := game.ShadedTextColumns(width)
	lines := wrapTooltipLines(text, cols)
	if len(lines) > 4 {
		lines = lines[:4]
		if c.kind == cardSkill {
			last := lines[3]
			if utf8.RuneCountInString(last)+3 > cols {
				if i := strings.LastIndexByte(last, ' '); i > 0 {
					last = last[:i]
				}
			}
			lines[3] = truncate(last+"...", cols)
		}
	}
	return lines
}

func (v *viewer) drawCard(dst *ebiten.Image, c *contentCard, r rect, hover bool) {
	fill := overlayBG
	if c == v.foundCard {
		fill = selectionFill
	}
	if hover {
		fill = hoverFill
	}
	drawFilledRect(dst, r.x, r.y, r.w, r.h, fill)
	accent := cardAccentColor(c)
	drawFilledRect(dst, r.x, r.y, 2, r.h, accent)
	if hover {
		drawRectBorder(dst, r.x, r.y, r.w, r.h, 1, overlayAccent)
	}
	if c == v.foundCard {
		registerCorners(dst, r, viewerHeaderTextColor)
	}
	if c.kind == cardSkill {
		v.heading.Draw(dst, c.name, r.x+skillInset, r.y+5, r.w-2*skillInset, 22, overlayText)
		for i, line := range c.summary {
			game.DrawEditorText(dst, line, r.x+skillInset, r.y+30+i*15, overlayMuted)
		}
		return
	}
	iconX, iconY := r.x+8, r.y+(r.h-contentIconSize)/2
	if icon := v.iconForCard(c); icon.Art != nil {
		icon.Draw(dst, float64(iconX), float64(iconY), contentIconSize, contentIconSize, nil)
	} else {
		box := rect{iconX, iconY, contentIconSize, contentIconSize}
		panel(dst, box, overlayInput)
		centeredLabel(dst, box, "?", overlayMuted)
	}
	x := r.x + contentTextInset
	width := r.x + r.w - x - 8
	name := truncate(c.name, game.ShadedTextColumns(width))
	y := r.y + (r.h-22-len(c.summary)*15)/2
	if c.rarity != "" {
		game.DrawShadedText(dst, name, x, y+3, game.RarityColor(c.rarity))
	} else {
		v.heading.Draw(dst, name, x, y, width, 22, overlayText)
	}
	for i, line := range c.summary {
		game.DrawEditorText(dst, line, x, y+22+i*15, overlayMuted)
	}
}

type tooltipLineKind = character.CardRowKind

const (
	tooltipLineBody        = character.CardRowBody
	tooltipLineTitle       = character.CardRowTitle
	tooltipLineCategory    = character.CardRowCategory
	tooltipLineDescription = character.CardRowDescription
	tooltipLineFlavor      = character.CardRowFlavor
	tooltipLineSection     = character.CardRowSection
	tooltipLineSpacer      = character.CardRowSpacer
	tooltipLineResult      = character.CardRowResult
	tooltipLineDetail      = character.CardRowDetail
)

type tooltipLine struct {
	text string
	kind tooltipLineKind
	runs []game.TintedRun // the line's pieces in their school tints; nil = plain
}

// isInspectorHeading spots the headings of the editor's own map-inspector
// boxes (MONSTER, TERRAIN, ...). Catalog cards already carry typed roles.
func isInspectorHeading(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.Contains(trimmed, ":") {
		return false
	}
	hasLetter := false
	for _, r := range trimmed {
		if r >= 'A' && r <= 'Z' {
			hasLetter = true
			continue
		}
		if r >= 'a' && r <= 'z' {
			return false
		}
	}
	return hasLetter
}

func cardTooltipLines(c *contentCard) []tooltipLine {
	if len(c.tooltipRows) > 0 {
		var lines []tooltipLine
		for _, source := range c.tooltipRows {
			if len(source.Runs) == 0 {
				// A newline starts a line of its own, as on the game's card.
				for _, paragraph := range strings.Split(source.Text, "\n") {
					for _, row := range wrapTooltipLines(paragraph, 80) {
						lines = append(lines, tooltipLine{text: row, kind: source.Kind})
					}
				}
				continue
			}
			// A row with tinted runs breaks only where the game's card may:
			// between its words, never inside a damage share.
			wrapped := wrapTooltipWords(source.Words(), 80)
			runs := game.CardRowLineRuns(source, wrapped)
			for i, row := range wrapped {
				lines = append(lines, tooltipLine{text: row, kind: source.Kind, runs: runs[i]})
			}
		}
		return lines
	}
	lines := []tooltipLine{{text: c.name, kind: tooltipLineTitle}}
	if c.section != "" {
		lines = append(lines, tooltipLine{text: c.section, kind: tooltipLineCategory})
	}
	appendSpacer := func() {
		if len(lines) > 0 && lines[len(lines)-1].kind != tooltipLineSpacer {
			lines = append(lines, tooltipLine{kind: tooltipLineSpacer})
		}
	}
	if c.description != "" {
		appendSpacer()
		for _, line := range wrapTooltipLines(c.description, 64) {
			lines = append(lines, tooltipLine{text: line, kind: tooltipLineDescription})
		}
	}
	return lines
}

func tooltipLineHeight(kind tooltipLineKind) int {
	switch kind {
	case tooltipLineTitle:
		return 18
	case tooltipLineSection:
		return 18
	case tooltipLineSpacer:
		return 7
	default:
		return 14
	}
}

func cardTooltipSize(c *contentCard) (width, height int) {
	lines := cardTooltipLines(c)
	maxLineW := 0
	for _, line := range lines {
		if w := game.ShadedTextWidth(line.text); w > maxLineW {
			maxLineW = w
		}
	}
	height = 16
	for _, line := range lines {
		height += tooltipLineHeight(line.kind)
	}
	return maxLineW + 24, height
}

// drawCardTooltip draws a multi-line tooltip near the cursor with full card
// data. Positioned to stay within the content area bounds.
func drawCardTooltip(screen *ebiten.Image, c *contentCard, mouseX, mouseY, areaX, areaW int) {
	lines := cardTooltipLines(c)
	boxW, boxH := cardTooltipSize(c)

	boxX := mouseX + 16
	boxY := mouseY + 12
	if boxX+boxW > areaX+areaW {
		boxX = mouseX - boxW - 8
	}
	if boxX < 4 {
		boxX = 4
	}
	if bottom := screen.Bounds().Dy() - 4; boxY+boxH > bottom {
		boxY = bottom - boxH
	}
	if boxY < pageBarHeight+4 {
		boxY = pageBarHeight + 4
	}

	tooltipSurface(screen, rect{boxX, boxY, boxW, boxH}, cardAccentColor(c))

	y := boxY + 8
	for _, line := range lines {
		h := tooltipLineHeight(line.kind)
		switch line.kind {
		case tooltipLineTitle:
			drawTooltipText(screen, line, boxX+10, y, game.RarityColor(c.rarity))
		case tooltipLineCategory:
			game.DrawShadedText(screen, strings.ToUpper(line.text), boxX+10, y, color.RGBA{130, 145, 175, 255})
		case tooltipLineDescription:
			drawTooltipText(screen, line, boxX+10, y, color.RGBA{215, 215, 225, 255})
		case tooltipLineFlavor:
			drawTooltipText(screen, line, boxX+10, y, color.RGBA{205, 180, 115, 255})
		case tooltipLineSection:
			drawTooltipSectionLine(screen, line.text, boxX+7, y, boxW-14, h)
		case tooltipLineResult:
			drawTooltipText(screen, line, boxX+10, y, color.RGBA{250, 240, 214, 255})
		case tooltipLineDetail:
			drawTooltipText(screen, line, boxX+10, y, color.RGBA{185, 192, 204, 255})
		case tooltipLineBody, character.CardRowHint:
			drawTooltipText(screen, line, boxX+10, y, color.RGBA{225, 225, 235, 255})
		}
		y += h
	}
}

// drawTooltipText draws a card line in col, its tinted pieces in their
// school tints, as the game's card does.
func drawTooltipText(screen *ebiten.Image, line tooltipLine, x, y int, col color.Color) {
	if len(line.runs) == 0 {
		game.DrawShadedText(screen, line.text, x, y, col)
		return
	}
	for _, r := range line.runs {
		tint := r.Tint
		if tint == nil {
			tint = col
		}
		game.DrawShadedText(screen, r.Text, x, y, tint)
		x += game.ShadedTextWidth(r.Text)
	}
}

func cardAccentColor(c *contentCard) color.RGBA {
	if c != nil && c.rarity != "" {
		r, g, b, a := game.RarityColor(c.rarity).RGBA()
		return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
	}
	if c != nil {
		switch c.kind {
		case cardWeapon:
			return color.RGBA{210, 105, 80, 255}
		case cardSpell, cardAction:
			return color.RGBA{95, 155, 225, 255}
		case cardSkill:
			return viewerHeaderTextColor
		}
	}
	return color.RGBA{165, 175, 195, 255}
}

func drawTooltipBodyLine(screen *ebiten.Image, text string, x, y int) {
	label, value, ok := strings.Cut(text, ":")
	if !ok || strings.TrimSpace(label) == "" || strings.TrimSpace(value) == "" {
		game.DrawEditorText(screen, text, x, y, overlayText)
		return
	}
	label += ":"
	game.DrawEditorText(screen, label, x, y, overlayMuted)
	valueX := tooltipValueX(x, label)
	game.DrawEditorText(screen, strings.TrimSpace(value), valueX, y, overlayText)
}

func tooltipValueX(x int, label string) int {
	return x + game.ShadedTextWidth(label+" ")
}

func drawTooltipSectionLine(screen *ebiten.Image, text string, x, y, w, h int) {
	drawHeaderBandForTextRow(screen, x, y, w, h)
	game.DrawShadedText(screen, text, x+4, y, viewerHeaderTextColor)
}

// wrapTooltipLines does a simple word-wrap to keep tooltips readable.
func wrapTooltipLines(s string, maxRunes int) []string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return []string{s}
	}
	return wrapTooltipWords(strings.Fields(s), maxRunes)
}

// wrapTooltipWords joins words into lines of at most maxRunes by single
// spaces; a longer word keeps a line of its own.
func wrapTooltipWords(words []string, maxRunes int) []string {
	var lines []string
	current := ""
	for _, w := range words {
		if current == "" {
			current = w
			continue
		}
		if utf8.RuneCountInString(current)+1+utf8.RuneCountInString(w) > maxRunes {
			lines = append(lines, current)
			current = w
		} else {
			current += " " + w
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func truncate(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	if maxRunes < 1 {
		return ""
	}
	r := []rune(s)
	// "..." is 3 runes; reserve room for it so the result never exceeds
	// maxRunes. Too narrow for text + ellipsis -> hard-cut to maxRunes.
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-3]) + "..."
}
