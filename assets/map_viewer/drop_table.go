package main

import (
	"image/color"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/config"
	"ugataima/internal/game"
)

// Both drop browsers borrow the original item cards, including their tooltip
// rows and animated icons. Neither page needs the other one to open first.
type dropCatalog struct {
	cards map[string]*contentCard
	tags  map[string]string
}

func (v *viewer) dropCatalog() dropCatalog {
	b := dropCatalog{map[string]*contentCard{}, map[string]string{}}
	boss := game.EditorBossCards()
	cards := v.pageCards[pageItems]
	for i := range cards {
		key := cards[i].key
		b.cards[key] = &cards[i]
		b.tags[key] = config.CatalogGroup(key)
		if slices.Contains(boss, key) {
			b.tags[key] = "boss card"
		}
	}
	return b
}

type dropTable struct {
	lines           []dropLine
	headers, blocks []catalogEntryRow
	height, matches int
	summary         string
}
type dropLine struct {
	y, h             int
	fold, label, key string
	card             *contentCard
	names, notes     []string
	chance           float64
	indent           int
	block, grant     bool
	inGroup, perRoll float64
}

func (t *dropTable) registerFold(line dropLine) {
	if line.fold == "" {
		return
	}
	row := catalogEntryRow{index: -1, group: line.fold}
	if line.block {
		t.blocks = append(t.blocks, row)
	} else {
		t.headers = append(t.headers, row)
	}
}

func (t *dropTable) add(line dropLine) {
	line.y = t.height
	t.height += line.h
	t.registerFold(line)
	t.lines = append(t.lines, line)
}

func (t *dropTable) item(b dropCatalog, key, count, note string, width int, chance float64) *dropLine {
	card := b.cards[key]
	name := key
	if card != nil {
		name = card.name
		if card.rarity != "" && note != card.rarity { // a relic is its own kind
			if note != "" {
				note += " / "
			}
			note += card.rarity
		}
	}
	if count != "" {
		name += " x" + count
	}
	cols := max(1, game.ShadedTextColumns(width))
	names := wrapTooltipLines(name, cols)
	notes := wrapTooltipLines(note, cols)
	t.add(dropLine{key: key, card: card, names: names, notes: notes, h: 8 + 18*(len(names)+len(notes)), chance: chance})
	return &t.lines[len(t.lines)-1]
}

func (t dropTable) rowsIn(view rect) paneRows {
	return paneRows{view, len(t.lines), func(i int) (int, int) { return t.lines[i].y, t.lines[i].h }}
}

func (v *viewer) updateDropTable(id string, r rect, t dropTable, offset int, in catalogListInput) (_, clicked int) {
	column := t.rowsIn(r)
	offset, _ = v.scrollRows(id, column, offset, 64, in)
	clicked = column.clicked(offset, in)
	if clicked >= 0 && t.lines[clicked].fold != "" {
		v.toggleCatalogSection(t.lines[clicked].fold)
	}
	return offset, clicked
}

func (v *viewer) drawDropTable(screen *ebiten.Image, r rect, t dropTable, offset int, columns func(*ebiten.Image, dropLine, int, color.Color)) {
	clip := catalogClip(screen, r)
	column := t.rowsIn(r)
	under := v.hoveredRow(column, offset)
	var hovered *contentCard
	column.each(offset, func(i int, at rect) {
		line, y := t.lines[i], at.y
		x := r.x + 14 + line.indent
		box := rect{r.x + 1, y, r.w - 12, line.h}
		hover := i == under
		mid := y + (line.h-16)/2
		ink := viewerHeaderTextColor
		if line.key == "" {
			fill := overlayInput
			if line.block {
				fill, ink = selectionFill, overlayAccent
			}
			if hover && line.fold != "" {
				if line.block {
					fill, ink = hoverFill, overlayText
				} else {
					ink = overlayAccent
				}
			}
			drawFilledRect(clip, box.x+line.indent, y, box.w-line.indent, line.h, fill)
			if line.block {
				drawFilledRect(clip, box.x+line.indent, y, box.w-line.indent, 1, overlayInput)
				drawFilledRect(clip, box.x+line.indent, y+1, 3, line.h-1, overlayAccent)
			}
			top := mid - 9*len(line.notes)
			game.DrawEditorText(clip, line.label, x, top, ink)
			for i, note := range line.notes {
				game.DrawEditorText(clip, note, x, top+18*(i+1), ink)
			}
		} else {
			rowState(clip, box, false, hover)
			drawFilledRect(clip, box.x+10, y+line.h-1, box.w-20, 1, overlayInput)
			if card := line.card; card != nil {
				if pic := v.iconForCard(card); pic.Art != nil {
					size := min(line.h-8, 42)
					pic.Draw(clip, float64(x), float64(y+(line.h-size)/2), float64(size), float64(size), nil)
				}
				if hover {
					hovered = card
				}
			}
			yy := y + 5
			for _, name := range line.names {
				game.DrawEditorText(clip, name, x+48, yy, cardAccentColor(line.card))
				yy += 18
			}
			for _, note := range line.notes {
				game.DrawEditorText(clip, note, x+48, yy, overlayMuted)
				yy += 18
			}
		}
		columns(clip, line, mid, ink)
	})
	column.drawBar(screen, offset)
	if hovered != nil {
		mx, my := ebiten.CursorPosition()
		drawCardTooltip(screen, hovered, mx, my, contentPad, screen.Bounds().Dx()-2*contentPad)
	}
}
