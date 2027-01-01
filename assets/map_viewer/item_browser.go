package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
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
	source        itemSource
	titles, lines []string
	y, h          int
}
type sourceTable struct {
	rows   []sourceLine
	height int
}

const (
	itemCatalog = iota
	itemSourcesTab
	itemContainers
	itemSets
)

type itemBrowser struct {
	tab                     int
	containers              containerBrowser
	sets                    setBrowser
	index                   itemSources
	unsaved                 string // edits the index leaves out, named as when quitting
	filter                  sourceFilters
	groups, rarities, kinds []string
	catalogPane
	rows  catalogCache[sourceListKey, []catalogEntryRow]
	table catalogCache[sourceTableKey, sourceTable]
}

func (v *viewer) reloadItemTab() {
	switch v.itemPage.tab {
	case itemSourcesTab, itemContainers:
		v.reloadItemSources()
	case itemSets:
		v.indexSets()
	}
}

func (v *viewer) reloadItemSources() {
	b := &v.itemPage
	b.index = v.buildItemSources()
	b.unsaved = strings.Join(v.unsavedWork(), " and ")
	groups, rare, kinds := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range v.pageCards[pageItems] {
		groups[c.sourceGroup()] = true
		for _, use := range c.uses {
			groups[use] = true
		}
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
	b.ensure(v.sourceRows())
}

func (v *viewer) itemControls() []catalogControl {
	b := &v.itemPage
	x, y, w, _ := v.contentArea()
	y -= 44
	var out []catalogControl
	for i, name := range []string{"Catalog", "Sources", "Containers", "Sets"} {
		out = append(out, catalogControl{r: rect{x, y, 120, 36}, label: name, style: subtab, active: b.tab == i, action: func() {
			if i == b.tab {
				return
			}
			b.tab = i
			v.reloadItemTab()
		}})
		x += 124
	}
	x += 12
	fold := rect{contentPad + w - 124, y, 124, 36}
	if b.tab == itemSets {
		return v.setControls(out, x, y, fold)
	}
	if b.tab == itemContainers {
		return v.containerControls(out, x, y, fold)
	}
	if b.tab == itemCatalog {
		for _, c := range v.referenceControls() {
			c.r.x += x - contentPad
			out = append(out, c)
		}
		return append(out, v.gridFoldControl(fold))
	}
	out = append(out, catalogControl{r: rect{x, y, fold.x - x - 128, 36}, field: "item", label: "Find item, key, place or source"})
	out = append(out, catalogControl{r: rect{fold.x - 120, y, 112, 36}, label: "Reset", action: func() { b.filter = sourceFilters{}; v.resetSourceList() }})
	out = append(out, v.catalogFoldControl(fold, "", v.sourceRows))
	x = contentPad
	y += 44
	add := func(width int, all string, p *string, choices []string) {
		out = append(out, v.filterPicker(rect{x, y, width, 34}, all, p, choices, func() {
			// An item without sources has no chance to filter by: the last pick wins.
			if b.filter.kind == missingSource && b.filter.chance != "" {
				if p == &b.filter.chance {
					b.filter.kind = ""
				} else {
					b.filter.chance = ""
				}
			}
			v.resetSourceList()
		}))
		x += width + 8
	}
	add(v.catalogSidebarWidth(), "All groups", &b.filter.section, b.groups)
	add((w-v.catalogSidebarWidth())/4, "All rarities", &b.filter.rarity, b.rarities)
	add((w-v.catalogSidebarWidth())*4/10, "All sources", &b.filter.kind, b.kinds)
	add(contentPad+w-x, "Any chance", &b.filter.chance, []string{certainSource, randomSource})
	return out
}

// lootPool names the pool chests and racks draw a thing from, or why none has it.
func lootPool(key string) string {
	group := config.CatalogGroup(key)
	if slices.Contains(config.CatalogGroups(), group) {
		return "loot pool: " + group
	}
	return group
}

func (v *viewer) resetSourceList() {
	v.resetPane(&v.itemPage.catalogPane, v.sourceRows, itemSourceGroup)
}

func (f sourceFilters) queryFor(c contentCard) string {
	q := strings.ToLower(strings.TrimSpace(f.query))
	if strings.Contains(strings.ToLower(c.name+" "+c.key+" "+config.CatalogGroup(c.key)+" "+strings.Join(c.uses, " ")), q) {
		return ""
	}
	return q
}
func (f sourceFilters) matches(s itemSource, q string) bool {
	return (f.kind == "" || s.kind == f.kind) && (f.chance == "" || (f.chance == certainSource) == (s.chance >= 1)) &&
		(q == "" || strings.Contains(strings.ToLower(s.kind+" "+s.title+" "+s.detail), q))
}

func (f sourceFilters) includes(c contentCard, rows []itemSource) bool {
	if f.section != "" && c.sourceGroup() != f.section && !slices.Contains(c.uses, f.section) || f.rarity != "" && c.rarity != f.rarity {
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
				groups[c.section] = append(groups[c.section], catalogEntryRow{label: c.name, index: i, ink: cardAccentColor(&c)})
			}
		}
		return v.catalogGroupRows(itemSourceGroup, "", groups, func(a, b catalogEntryRow) bool { return a.label < b.label })
	})
}

func (v *viewer) itemPanes() (rect, rect, rect) {
	x, y, w, h := v.contentArea()
	y += 42
	h -= 42
	list := rect{x, y, v.catalogSidebarWidth(), h}
	right := rect{x + list.w + 8, y, w - list.w - 8, h}
	table := rect{right.x, right.y + 116, right.w, right.h - 116 - panelFrame}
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
			titles := wrapTooltipLines(s.title, game.ShadedTextColumns(width-272))
			lines := wrapTooltipLines(s.detail, game.ShadedTextColumns(width-42))
			h := 21 + (len(titles)+len(lines))*19
			result.rows = append(result.rows, sourceLine{s, titles, lines, result.height, h})
			result.height += h
		}
		return result
	})
}

func (t sourceTable) rowsIn(view rect) paneRows {
	return paneRows{view, len(t.rows), func(i int) (int, int) { return t.rows[i].y, t.rows[i].h }}
}

func (v *viewer) updateItemSources() {
	_, _, r := v.itemPanes()
	b := &v.itemPage
	in := readCatalogListInput()
	v.updatePane("itemList", &b.catalogPane, v.sourceRows, in)
	column := v.sourceTable(r.w).rowsIn(r)
	b.offset, _ = v.scrollRows("itemSources", column, b.offset, 60, in)
}

func (v *viewer) drawItemSources(screen *ebiten.Image) {
	list, right, r := v.itemPanes()
	b := &v.itemPage
	rows := v.sourceRows()
	v.drawPane(screen, &b.catalogPane, rows)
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
	// A relic's rarity is also why no pool has it: said once.
	about := slices.Compact([]string{c.section, c.rarity, lootPool(c.key), c.key})
	game.DrawEditorText(screen, clipText(strings.Join(about, "  /  "), right.w-106), x, y+32, overlayMuted)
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
	column := t.rowsIn(r)
	column.each(b.offset, func(i int, at rect) {
		line, y := t.rows[i], at.y
		if i%2 == 1 {
			drawFilledRect(clip, r.x+1, y, r.w-2, line.h, overlayInput)
		}
		s := line.source
		game.DrawEditorText(clip, s.kind, r.x+14, y+9, viewerHeaderTextColor)
		for j, title := range line.titles {
			game.DrawEditorText(clip, title, r.x+154, y+9+j*19, overlayText)
		}
		p := uitext.Chance(s.chance)
		game.DrawEditorText(clip, p, r.x+r.w-20-game.ShadedTextWidth(p), y+9, overlayAccent)
		for j, detail := range line.lines {
			game.DrawEditorText(clip, detail, r.x+14, y+12+(len(line.titles)+j)*19, overlayMuted)
		}
	})
	column.drawBar(screen, b.offset)
	if icon.hovered() && v.liveControls() {
		mx, my := ebiten.CursorPosition()
		drawCardTooltip(screen, c, mx, my, contentPad, list.w+8+right.w)
	}
}
