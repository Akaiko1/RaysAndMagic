package game

import (
	"hash/maphash"
	"image/color"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
)

// Cards keep results first within each mechanic. Their text reclaims
// the icon column below the image; the same rows drive measurement and drawing.
type tooltipLayoutRow struct {
	text    string
	x, y, w int
	source  int
}

const (
	tooltipPad = 6 // card edge to text
	// tooltipMinColumn is the narrowest readable column of a card: a
	// comparison beside a long card, or one of a card's own two.
	tooltipMinColumn  = 224
	tooltipColumnGap  = 16
	tooltipIconBottom = tooltipPad + tooltipIconSize + tooltipIconGap // rows above it run beside the picture
)

type tooltipGeometry struct {
	rows       []tooltipLayoutRow
	w, h       int
	lineHeight int
	twoColumns bool                       // the sections are folded into two columns
	tinted     [][]styledRun[color.Color] // each laid row's runs in their school tints; nil = untinted
	tintsDone  bool                       // tinted is worked out: the card was drawn (drawnCardTooltip)
}

// tooltipAccent is the section tint of a card under a title plate: the
// plate's hue, kept light enough to read.
func tooltipAccent(plate color.Color) color.Color {
	if plate == nil {
		plate = color.RGBA{224, 206, 158, 255}
	}
	r, g, b, _ := plate.RGBA()
	return color.RGBA{max(180, uint8(r>>8)), max(160, uint8(g>>8)), max(130, uint8(b>>8)), 255}
}

// tooltipRowColor is a row's text color by its role.
func tooltipRowColor(kind character.CardRowKind, accent color.Color) color.Color {
	switch kind {
	case character.CardRowTitle, character.CardRowResult:
		return color.RGBA{250, 240, 214, 255}
	case character.CardRowSection:
		return accent
	case character.CardRowFlavor:
		return color.RGBA{205, 180, 115, 255}
	}
	return color.RGBA{185, 192, 204, 255}
}

func layoutTooltip(lines []string, hasIcon bool, maxWidth, screenH int) tooltipGeometry {
	return layoutCardTooltip(character.PlainCardRows(lines), hasIcon, maxWidth, screenH)
}

// tooltipLayoutKey names a laid-out card: its content, the room it had and
// the glyph widths it was measured in.
type tooltipLayoutKey struct {
	rows              uint64
	hasIcon           bool
	maxWidth, screenH int
	font              int
}

// tooltipLayouts keeps the cards laid out lately, so a card on screen is
// wrapped and tinted once, not every frame; a width only measured is never
// tinted. Keyed by content: hover code rebuilds the rows each frame, and an
// unchanged rebuild still hits.
var (
	tooltipLayouts    = map[tooltipLayoutKey]tooltipGeometry{}
	tooltipLayoutSeed = maphash.MakeSeed()
	tooltipSegments   []coloredTextSegment // drawTooltipLayout's scratch
)

// tooltipLayoutMemo bounds tooltipLayouts above one frame's needs: a
// comparison pair's width search lays both cards out every 28 px from half
// the screen to the comparison's minimum - about 124 layouts on a 3840 px
// wide interface. A smaller memo would clear itself every frame there.
const tooltipLayoutMemo = 256

// layoutCardTooltip is a card's geometry, what measuring needs; a drawn card
// takes drawnCardTooltip, which adds its tints.
func layoutCardTooltip(rows character.CardRows, hasIcon bool, maxWidth, screenH int) tooltipGeometry {
	layout, _ := memoCardTooltip(rows, hasIcon, maxWidth, screenH)
	return layout
}

// drawnCardTooltip is the card as drawn: its geometry with the rows' school
// tints, worked out once for each laid-out card that is drawn.
func drawnCardTooltip(rows character.CardRows, hasIcon bool, maxWidth, screenH int) tooltipGeometry {
	layout, key := memoCardTooltip(rows, hasIcon, maxWidth, screenH)
	if !layout.tintsDone {
		layout.tinted, layout.tintsDone = tooltipTintedFragments(rows, layout.rows), true
		tooltipLayouts[key] = layout
	}
	return layout
}

func memoCardTooltip(rows character.CardRows, hasIcon bool, maxWidth, screenH int) (tooltipGeometry, tooltipLayoutKey) {
	return memoHashedCardTooltip(cardRowsHash(rows), rows, hasIcon, maxWidth, screenH)
}

// memoHashedCardTooltip is memoCardTooltip for a card already hashed: a
// search over widths hashes its cards once.
func memoHashedCardTooltip(hash uint64, rows character.CardRows, hasIcon bool, maxWidth, screenH int) (tooltipGeometry, tooltipLayoutKey) {
	key := tooltipLayoutKey{hash, hasIcon, maxWidth, screenH, uiFontGeneration}
	if layout, ok := tooltipLayouts[key]; ok {
		return layout, key
	}
	layout := fitCardTooltip(rows, hasIcon, maxWidth, screenH)
	if len(tooltipLayouts) >= tooltipLayoutMemo {
		clear(tooltipLayouts)
	}
	tooltipLayouts[key] = layout
	return layout, key
}

// cardRowsHash is the content of rows the layout and its tints read.
func cardRowsHash(rows character.CardRows) uint64 {
	var h maphash.Hash
	h.SetSeed(tooltipLayoutSeed)
	for _, row := range rows {
		h.WriteString(row.Text)
		h.WriteByte(0)
		h.WriteString(row.Section)
		h.WriteByte(0)
		h.WriteByte(byte(row.Kind))
		for _, run := range row.Runs {
			h.WriteString(run.Text)
			h.WriteByte(0)
			h.WriteString(run.School)
			h.WriteByte(0)
			if run.Whole {
				h.WriteByte(1)
			}
		}
		h.WriteByte(0xff)
	}
	return h.Sum64()
}

func fitCardTooltip(rows character.CardRows, hasIcon bool, maxWidth, screenH int) tooltipGeometry {
	// Prefer a readable column, widening before tightening the line spacing;
	// a card still too tall puts its sections in two columns, equal ones first.
	if len(rows) == 0 {
		return tooltipGeometry{}
	}
	naturalWidth, structured := 0, false
	for _, row := range rows {
		line := row.Text
		naturalWidth = max(naturalWidth, uiTextWidth(line)+2*tooltipPad+tooltipTextOffset(hasIcon))
		structured = structured || row.Kind == character.CardRowSection
	}
	width := min(560, naturalWidth, maxWidth)
	if structured {
		width = min(560, maxWidth)
	}
	shortest := tooltipGeometry{}
	for _, columns := range []func(character.CardRows, bool, int, int) tooltipGeometry{tooltipLayoutRows, tooltipLayoutTwoColumns, tooltipLayoutWideLeft} {
		for _, spacing := range []int{16, 14} {
			for w := width; ; w = min(w+56, maxWidth) {
				layout := columns(rows, hasIcon, w, spacing)
				if layout.h > 0 && layout.h <= screenH-2*tooltipScreenMargin {
					return layout
				}
				if layout.h > 0 && (shortest.h == 0 || layout.h < shortest.h) {
					shortest = layout
				}
				if w == maxWidth {
					break
				}
			}
		}
	}
	return shortest
}

func tooltipLayoutRows(rows character.CardRows, hasIcon bool, width, spacing int) tooltipGeometry {
	layout := tooltipGeometry{w: width, lineHeight: spacing}
	return layout.closed(layout.flow(rows, 0, len(rows), tooltipPad, tooltipPad, width-2*tooltipPad, hasIcon), hasIcon)
}

// tooltipLayoutTwoColumns folds the card into two equal columns.
func tooltipLayoutTwoColumns(rows character.CardRows, hasIcon bool, width, spacing int) tooltipGeometry {
	column := (width - 2*tooltipPad - tooltipColumnGap) / 2
	return tooltipLayoutColumns(rows, hasIcon, width, spacing, column, column)
}

// tooltipLayoutWideLeft gives the left column, where the long damage section
// stands, room from the right one in 28 px steps and keeps the shortest card.
func tooltipLayoutWideLeft(rows character.CardRows, hasIcon bool, width, spacing int) tooltipGeometry {
	var best tooltipGeometry
	both := width - 2*tooltipPad - tooltipColumnGap
	for right := both/2 - 28; right >= tooltipMinColumn; right -= 28 {
		layout := tooltipLayoutColumns(rows, hasIcon, width, spacing, both-right, right)
		if best.h == 0 || layout.h > 0 && layout.h < best.h {
			best = layout
		}
	}
	return best
}

// tooltipLayoutColumns lays the card's sections in two columns under its name,
// read down the left one and then the right one. Every section stays whole; the
// cut between them is the one that leaves the card shortest. A card with
// nothing after its first section, or one too narrow for two readable columns,
// has no such layout (zero height).
func tooltipLayoutColumns(rows character.CardRows, hasIcon bool, width, spacing, leftW, rightW int) tooltipGeometry {
	head := slices.IndexFunc(rows, func(r character.CardRow) bool { return r.Kind == character.CardRowSection })
	if rightW < tooltipMinColumn || head < 0 {
		return tooltipGeometry{}
	}
	var best tooltipGeometry
	for cut := head + 1; cut < len(rows); cut++ {
		if rows[cut].Kind != character.CardRowSpacer || rows[cut].Section != "" {
			continue // not a gap between sections
		}
		layout := tooltipGeometry{w: width, lineHeight: spacing, twoColumns: true}
		top := layout.flow(rows, 0, head, tooltipPad, tooltipPad, width-2*tooltipPad, hasIcon)
		left := layout.flow(rows, head, cut, tooltipPad, top, leftW, false)
		// The picture hangs over the right column: its rows run beside it
		// while that leaves a readable width, else they start below it.
		if hasIcon && rightW-tooltipTextOffset(hasIcon) < tooltipMinColumn {
			top = max(top, tooltipIconBottom)
		}
		right := layout.flow(rows, cut+1, len(rows), width-tooltipPad-rightW, top, rightW, hasIcon)
		layout = layout.closed(max(left, right), hasIcon)
		if best.h == 0 || layout.h < best.h {
			best = layout
		}
	}
	return best
}

// flow lays rows[from:to] down one column at x and returns the y below them.
// Lines beside the picture leave it room.
func (l *tooltipGeometry) flow(rows character.CardRows, from, to, x, y, width int, hasIcon bool) int {
	for i := from; i < to; i++ {
		if rows[i].Kind == character.CardRowSpacer {
			y += 6
			continue
		}
		for words := rows[i].Words(); len(words) > 0; {
			available := width
			if hasIcon && y < tooltipIconBottom {
				available -= tooltipTextOffset(hasIcon)
			}
			var fragment string
			fragment, words = firstUIWordsLine(words, max(uiTextCharWidth, available))
			l.rows = append(l.rows, tooltipLayoutRow{fragment, x, y, available, i})
			y += l.lineHeight
		}
	}
	return y
}

// closed is the card with its height settled: the text and the picture inside.
func (l tooltipGeometry) closed(bottom int, hasIcon bool) tooltipGeometry {
	l.h = bottom + tooltipPad
	if hasIcon {
		l.h = max(l.h, tooltipIconSize+2*tooltipPad)
	}
	return l
}

func (ui *UISystem) drawTooltipLayout(screen *ebiten.Image, rows character.CardRows, colors []color.Color, plate, title color.Color, icon string, x, y int, layout tooltipGeometry) {
	accent := tooltipAccent(plate)
	drawFilledRect(screen, x, y, layout.w, layout.h, interfacePanelFill)
	if layout.w > 2 && layout.h > 2 {
		drawThinRail(screen, layoutRect{x, y, layout.w, layout.h}, frameSilver)
	}
	if icon != "" && ui.game.sprites != nil {
		pic := ui.devices.ItemIcon(ui.game.sprites.PreviewIcon(icon), icon, ui.game.uiSeconds())
		drawContentIcon(screen, pic, layoutRect{x + layout.w - tooltipIconSize - tooltipPad, y + tooltipPad, tooltipIconSize, tooltipIconSize}, nil)
	}
	for i, row := range layout.rows {
		kind := rows[row.source].Kind
		textColor := tooltipRowColor(kind, accent)
		if len(colors) == len(rows) && colors[row.source] != nil && kind != character.CardRowSection {
			textColor = colors[row.source]
		}
		if kind == character.CardRowTitle {
			if plate != nil {
				drawMetalPlate(screen, x+row.x-4, y+row.y-2, row.w+4, layout.lineHeight+2, metalPlateBase(plate))
			}
			if title != nil {
				textColor = title
			}
		} else if kind == character.CardRowSection {
			drawFilledRect(screen, x+row.x-2, y+row.y-1, row.w+2, layout.lineHeight, color.RGBA{27, 38, 57, 255})
		}
		if layout.tinted == nil || layout.tinted[i] == nil {
			drawUITextColored(screen, row.text, x+row.x, y+row.y, textColor)
			continue
		}
		segs := tooltipSegments[:0]
		for _, r := range layout.tinted[i] {
			tint := r.style
			if tint == nil {
				tint = textColor
			}
			segs = append(segs, coloredTextSegment{r.text, tint})
		}
		tooltipSegments = segs
		drawColoredTextSegments(screen, x+row.x, y+row.y, segs)
	}
}

// tooltipTintedFragments gives each wrapped fragment of a tinted card row its
// runs in their school tints (nil = the row's own color); untinted fragments
// stay nil.
func tooltipTintedFragments(rows character.CardRows, laid []tooltipLayoutRow) [][]styledRun[color.Color] {
	var out [][]styledRun[color.Color]
	for start := 0; start < len(laid); {
		end := start + 1
		for end < len(laid) && laid[end].source == laid[start].source {
			end++
		}
		if runs := rows[laid[start].source].Runs; len(runs) > 0 {
			if out == nil {
				out = make([][]styledRun[color.Color], len(laid))
			}
			texts := make([]string, end-start)
			for k := range texts {
				texts[k] = laid[start+k].text
			}
			copy(out[start:end], cardRunLines(runs, texts))
		}
		start = end
	}
	return out
}

// cardRunLines splits the wrapped lines of one card row back into its runs,
// each in its school tint (nil = the row's own color).
func cardRunLines(runs []character.CardRun, lines []string) [][]styledRun[color.Color] {
	styled := make([]styledRun[color.Color], len(runs))
	for k, r := range runs {
		styled[k] = styledRun[color.Color]{r.Text, nil}
		if r.School != "" {
			styled[k].style = SchoolTextColor(r.School)
		}
	}
	return styledLines(styled, func(string) []string { return lines })
}

// TintedRun is a piece of a card line in its school tint; nil Tint is the
// row's own color.
type TintedRun struct {
	Text string
	Tint color.Color
}

// CardRowLineRuns is what the game draws on each wrapped line of a card row
// with runs: the pieces in their school tints. The editor's catalog cards draw
// with it; a row without runs gives nil.
func CardRowLineRuns(row character.CardRow, lines []string) [][]TintedRun {
	if len(row.Runs) == 0 {
		return nil
	}
	styled := cardRunLines(row.Runs, lines)
	out := make([][]TintedRun, len(styled))
	for i, line := range styled {
		for _, r := range line {
			out[i] = append(out[i], TintedRun{r.text, r.style})
		}
	}
	return out
}

func (ui *UISystem) mainTooltipSize(maxWidth, screenH int) (int, int) {
	layout := layoutCardTooltip(ui.mainTooltipRows(), ui.tooltipIcon != "", maxWidth, screenH)
	return layout.w, layout.h
}

type tooltipPairGeometry struct {
	mainCap, compareCap int
	mainW, mainH        int
	compareW, compareH  int
}

func (ui *UISystem) queuedTooltipPairLayout(screenW, screenH int) tooltipPairGeometry {
	available := screenW - 2*tooltipScreenMargin - tooltipCompareGap
	mainCap := tooltipColumnWidth(screenW, 2)
	main, compare := ui.mainTooltipRows(), ui.compareTooltipRows()
	mainHash, compareHash := cardRowsHash(main), cardRowsHash(compare)
	var best, folded tooltipPairGeometry
	for {
		pair := tooltipPairGeometry{mainCap: mainCap, compareCap: available - mainCap}
		mainLayout, _ := memoHashedCardTooltip(mainHash, main, ui.tooltipIcon != "", pair.mainCap, screenH)
		compareLayout, _ := memoHashedCardTooltip(compareHash, compare, false, pair.compareCap, screenH)
		pair.mainW, pair.mainH = mainLayout.w, mainLayout.h
		pair.compareW, pair.compareH = compareLayout.w, compareLayout.h
		if best.mainW == 0 || max(pair.mainH, pair.compareH) < max(best.mainH, best.compareH) {
			best = pair
		}
		if max(pair.mainH, pair.compareH) <= screenH-2*tooltipScreenMargin {
			if !mainLayout.twoColumns && !compareLayout.twoColumns {
				return pair
			}
			if folded.mainW == 0 {
				folded = pair
			}
		}
		// Long cards can borrow width from a shorter comparison, while
		// retaining a readable comparison column and the normal screen margins.
		// Two columns are for a pair no width can hold in one.
		if mainCap >= available-tooltipMinColumn {
			if folded.mainW > 0 {
				return folded
			}
			return best
		}
		mainCap = min(mainCap+28, available-tooltipMinColumn)
	}
}

func (ui *UISystem) drawMainTooltip(screen *ebiten.Image, x, y, maxWidth int) {
	ui.drawCardTooltip(screen, ui.mainTooltipRows(), ui.tooltipColors, ui.tooltipTitleColor, ui.tooltipTitleText, ui.tooltipIcon, x, y, x+maxWidth)
}

// Legacy unstructured queues keep a plain-text projection for text consumers.
func (ui *UISystem) mainTooltipRows() character.CardRows {
	if ui.tooltipRows != nil {
		return ui.tooltipRows
	}
	return character.PlainCardRows(ui.tooltipLines)
}

func (ui *UISystem) compareTooltipRows() character.CardRows {
	if ui.tooltipCompareRows != nil {
		return ui.tooltipCompareRows
	}
	return character.PlainCardRows(ui.tooltipCompareLines)
}
