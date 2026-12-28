package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
)

const (
	itemGridGroup   = "items/"
	itemSourceGroup = "sources/"
	missingSource   = "No sources"
	certainSource   = "Guaranteed"
	randomSource    = "Random"
)

type sourceFilters struct{ query, section, rarity, kind, chance string }
type sourceListKey struct {
	sourceFilters
	revision int
}
type sourceTableKey struct {
	sourceFilters
	index, width int
}
type sourceLine struct {
	source itemSource
	lines  []string
	y, h   int
}
type sourceTable struct {
	rows   []sourceLine
	height int
}

type itemBrowser struct {
	sources                 bool
	index                   itemSources
	unsaved                 string // edits the index leaves out, named as when quitting
	filter                  sourceFilters
	groups, rarities, kinds []string
	selection               catalogEntryRow
	scroll, offset          int
	rows                    catalogCache[sourceListKey, []catalogEntryRow]
	table                   catalogCache[sourceTableKey, sourceTable]
}

func (v *viewer) reloadItemSources() {
	b := &v.itemPage
	b.index = v.buildItemSources()
	b.unsaved = strings.Join(v.unsavedWork(), " and ")
	groups, rare, kinds := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range v.pageCards[pageItems] {
		groups[c.section] = true
		if c.rarity != "" {
			rare[c.rarity] = true
		}
		for _, s := range b.index[c.key] {
			kinds[s.kind] = true
		}
	}
	b.groups = slices.Sorted(maps.Keys(groups))
	b.rarities = slices.Sorted(maps.Keys(rare))
	b.kinds = append(slices.Sorted(maps.Keys(kinds)), missingSource)
	b.rows.valid, b.table.valid = false, false
	v.ensureSourceSelection()
}

func (v *viewer) itemGridSections() []catalogEntryRow {
	var out []catalogEntryRow
	last := ""
	for _, c := range v.pageCards[pageItems] {
		if c.section != last {
			last = c.section
			out = append(out, catalogEntryRow{index: -1, group: itemGridGroup + last})
		}
	}
	return out
}

func (v *viewer) toggleItemHeader(x, y int) bool {
	left, top, w, h := v.contentArea()
	if !pointInRect(x, y, left, top, w, h) {
		return false
	}
	y += v.pageScroll[pageItems] - top
	group := ""
	v.layoutCards(func(cell catalogCell) {
		if cell.header && cell.box.contains(x, y) {
			group = itemGridGroup + v.pageCards[pageItems][cell.index].section
		}
	})
	if group == "" {
		return false
	}
	v.toggleCatalogSection(group)
	v.pageScroll[pageItems] = min(v.pageScroll[pageItems], v.contentLimit())
	return true
}

func (v *viewer) itemControls() []catalogControl {
	b := &v.itemPage
	x, y, w, _ := v.contentArea()
	y -= 44
	var out []catalogControl
	for i, name := range []string{"Catalog", "Sources"} {
		show := i == 1
		out = append(out, catalogControl{r: rect{x, y, 120, 36}, label: name, style: subtab, active: b.sources == show, action: func() {
			if show == b.sources {
				return
			}
			b.sources = show
			if show {
				v.reloadItemSources()
			}
		}})
		x += 124
	}
	x += 12
	fold := rect{contentPad + w - 124, y, 124, 36}
	if !b.sources {
		for _, c := range v.referenceControls() {
			c.r.x += x - contentPad
			out = append(out, c)
		}
		c := v.catalogFoldControl(fold, "", v.itemGridSections)
		if toggle := c.action; toggle != nil {
			c.action = func() { toggle(); v.pageScroll[pageItems] = 0 }
		}
		return append(out, c)
	}
	out = append(out, catalogControl{r: rect{x, y, fold.x - x - 128, 36}, field: "item", label: "Find item, key, place or source"})
	out = append(out, catalogControl{r: rect{fold.x - 120, y, 112, 36}, label: "Reset", action: func() { b.filter = sourceFilters{}; v.resetSourceList() }})
	out = append(out, v.catalogFoldControl(fold, "", v.sourceRows))
	x = contentPad
	y += 44
	add := func(width int, all string, p *string, choices []string) {
		label := *p
		if label == "" {
			label = all
		}
		out = append(out, catalogControl{r: rect{x, y, width, 34}, style: picker, label: label, active: *p != "", action: func() {
			v.catalogChoose(all, append([]string{all}, choices...), func(s string) {
				if s == all {
					s = ""
				}
				*p = s
				if p == &b.filter.kind && s == missingSource {
					b.filter.chance = ""
				}
				if p == &b.filter.chance && s != "" && b.filter.kind == missingSource {
					b.filter.kind = ""
				}
				v.resetSourceList()
			})
		}})
		x += width + 8
	}
	add(v.catalogSidebarWidth(), "All groups", &b.filter.section, b.groups)
	add((w-v.catalogSidebarWidth())/4, "All rarities", &b.filter.rarity, b.rarities)
	add((w-v.catalogSidebarWidth())*4/10, "All sources", &b.filter.kind, b.kinds)
	add(contentPad+w-x, "Any chance", &b.filter.chance, []string{certainSource, randomSource})
	return out
}

func (v *viewer) resetSourceList() {
	b := &v.itemPage
	b.offset, b.scroll = 0, 0
	for key := range v.browser.closed {
		if strings.HasPrefix(key, itemSourceGroup) {
			delete(v.browser.closed, key)
		}
	}
	v.browser.revision++
	b.selection.index = -1
	v.ensureSourceSelection()
}

func (f sourceFilters) queryFor(c contentCard) string {
	q := strings.ToLower(strings.TrimSpace(f.query))
	if strings.Contains(strings.ToLower(c.name+" "+c.key), q) {
		return ""
	}
	return q
}
func (f sourceFilters) matches(s itemSource, q string) bool {
	return (f.kind == "" || s.kind == f.kind) && (f.chance == "" || (f.chance == certainSource) == (s.chance >= 1)) &&
		(q == "" || strings.Contains(strings.ToLower(s.kind+" "+s.title+" "+s.detail), q))
}

func (f sourceFilters) includes(c contentCard, rows []itemSource) bool {
	if f.section != "" && c.section != f.section || f.rarity != "" && c.rarity != f.rarity {
		return false
	}
	q := f.queryFor(c)
	if len(rows) == 0 {
		return (f.kind == "" || f.kind == missingSource) && f.chance == "" && q == ""
	}
	return slices.ContainsFunc(rows, func(s itemSource) bool { return f.matches(s, q) })
}

func (v *viewer) sourceRows() []catalogEntryRow {
	b := &v.itemPage
	return b.rows.get(sourceListKey{b.filter, v.browser.revision}, func() []catalogEntryRow {
		groups := map[string][]catalogEntryRow{}
		for i, c := range v.pageCards[pageItems] {
			if b.filter.includes(c, b.index[c.key]) {
				groups[c.section] = append(groups[c.section], catalogEntryRow{label: c.name, index: i})
			}
		}
		return v.catalogGroupRows(itemSourceGroup, "", groups, func(a, b catalogEntryRow) bool { return a.label < b.label })
	})
}

func (v *viewer) ensureSourceSelection() {
	b := &v.itemPage
	rows := v.sourceRows()
	if catalogSelectedRow(rows, b.selection, b.selection.index) >= 0 {
		return
	}
	b.selection = catalogEntryRow{index: -1}
	b.offset = 0
	for _, row := range rows {
		if row.index >= 0 {
			b.selection = row
			break
		}
	}
}

func (v *viewer) itemPanes() (rect, rect, rect) {
	x, y, w, h := v.contentArea()
	y += 42
	h -= 42
	list := rect{x, y, v.catalogSidebarWidth(), h}
	right := rect{x + list.w + 8, y, w - list.w - 8, h}
	table := rect{right.x, right.y + 116, right.w, right.h - 116}
	return list, right, table
}

func (v *viewer) sourceTable(width int) sourceTable {
	b := &v.itemPage
	i := b.selection.index
	if i < 0 {
		return sourceTable{}
	}
	return b.table.get(sourceTableKey{b.filter, i, width}, func() sourceTable {
		var result sourceTable
		c := v.pageCards[pageItems][i]
		q := b.filter.queryFor(c)
		for _, s := range b.index[c.key] {
			if !b.filter.matches(s, q) {
				continue
			}
			lines := wrapTooltipLines(s.detail, game.ShadedTextColumns(width-42))
			h := 40 + len(lines)*19
			result.rows = append(result.rows, sourceLine{s, lines, result.height, h})
			result.height += h
		}
		return result
	})
}

func (v *viewer) updateItemSources() {
	list, _, r := v.itemPanes()
	b := &v.itemPage
	in := readCatalogListInput()
	v.updateCatalogList("itemList", list, v.sourceRows(), &b.scroll, &b.selection, b.selection.index, in, func(int) { b.offset = 0 })
	v.ensureSourceSelection()
	total := v.sourceTable(r.w).height
	if r.contains(in.x, in.y) {
		b.offset -= int(in.wheel * 60)
	}
	b.offset, _ = v.dragCatalogScroll("itemSources", r, clampInt(b.offset, 0, max(0, total-r.h)), total, in)
}

func (v *viewer) drawItemSources(screen *ebiten.Image) {
	list, right, r := v.itemPanes()
	b := &v.itemPage
	rows := v.sourceRows()
	v.ensureSourceSelection()
	panel(screen, list, overlayBG)
	panel(screen, right, overlayBG)
	v.drawCatalogList(screen, list, rows, min(b.scroll, max(0, len(rows)*catalogRowHeight-list.h)), catalogSelectedRow(rows, b.selection, b.selection.index))
	icon := rect{right.x + 12, right.y + 12, 64, 64}
	if b.unsaved != "" {
		note := "Saved data only, without the unsaved " + b.unsaved + "."
		game.DrawEditorText(screen, clipText(note, right.w-108), icon.x+78, icon.y+52, overlayAccent)
	}
	i := b.selection.index
	if i < 0 {
		msg := "No matches. Try another filter."
		if len(rows) > 0 {
			msg = "Expand a group to select an item."
		}
		centeredLabel(screen, right, msg, overlayMuted)
		return
	}
	c := &v.pageCards[pageItems][i]
	if pic := v.iconForCard(c); pic.Art != nil {
		pic.Draw(screen, float64(icon.x), float64(icon.y), 64, 64, nil)
	}
	x, y := icon.x+78, icon.y
	v.heading.Draw(screen, c.name, x, y, right.w-108, 24, cardAccentColor(c))
	game.DrawEditorText(screen, c.section+"  /  "+c.rarity+"  /  "+c.key, x, y+32, overlayMuted)
	t := v.sourceTable(r.w)
	drawHeaderBandRect(screen, r.x, r.y-28, r.w, 28)
	game.DrawEditorText(screen, fmt.Sprintf("Sources (%d of %d)", len(t.rows), len(b.index[c.key])), r.x+14, r.y-22, viewerHeaderTextColor)
	game.DrawEditorText(screen, "Chance per event", r.x+r.w-20-game.ShadedTextWidth("Chance per event"), r.y-22, viewerHeaderTextColor)
	if len(t.rows) == 0 {
		msg := "No source found in loaded content."
		if def, ok := config.GetWeaponDefinition(c.key); ok && def.MonsterOnly {
			msg = "Monster weapon only. Players cannot obtain it."
		}
		centeredLabel(screen, r, msg, overlayMuted)
	}
	clip := catalogClip(screen, r)
	offset := min(b.offset, max(0, t.height-r.h))
	for i, line := range t.rows {
		y := r.y + line.y - offset
		if y >= r.y+r.h {
			break
		}
		if y+line.h <= r.y {
			continue
		}
		if i%2 == 1 {
			drawFilledRect(clip, r.x+1, y, r.w-2, line.h, overlayInput)
		}
		s := line.source
		game.DrawEditorText(clip, s.kind, r.x+14, y+9, viewerHeaderTextColor)
		game.DrawEditorText(clip, clipText(s.title, r.w-272), r.x+154, y+9, overlayText)
		p := uitext.Chance(s.chance)
		game.DrawEditorText(clip, p, r.x+r.w-20-game.ShadedTextWidth(p), y+9, overlayAccent)
		for j, detail := range line.lines {
			game.DrawEditorText(clip, detail, r.x+14, y+31+j*19, overlayMuted)
		}
	}
	drawCatalogScroll(screen, r, offset, t.height)
	if icon.hovered() && v.liveControls() {
		mx, my := ebiten.CursorPosition()
		drawCardTooltip(screen, c, mx, my, contentPad, list.w+8+right.w)
	}
}
