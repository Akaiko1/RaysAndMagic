package main

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

// One row per source and map. Identical props on that map share a table
// and list every position. The same crate on another map can roll other loot.
type containerRecord struct {
	id                              string // the same container after a reload
	region, key, name, kind, detail string
	loot                            game.EditorLoot
	search                          string
}
type containerBrowser struct {
	records []containerRecord
	dropCatalog
	kinds, groups      []string
	query, kind, group string
	catalogPane
	rows  catalogCache[catalogListKey, []catalogEntryRow]
	table catalogCache[containerTableKey, dropTable]
}
type containerTableKey struct {
	index, width, revision int
	group, query           string
}

func (v *viewer) indexContainers(records []containerRecord) {
	b := &v.itemPage.containers
	b.dropCatalog = v.dropCatalog()
	slices.SortFunc(records, func(a, c containerRecord) int {
		return strings.Compare(a.detail, c.detail)
	})
	selected, copies := "", map[string]int{}
	if i := b.selection.index; i >= 0 && i < len(b.records) {
		selected = b.records[i].id
	}
	b.selection.index = -1
	for i := range records {
		r := &records[i]
		id := r.region + "/" + r.kind + "/" + r.key
		copies[id]++
		r.id = fmt.Sprintf("%s#%d", id, copies[id])
		if r.id == selected {
			b.selection.index = i
		}
		if c := config.GetCrateConfig(r.key); c != nil && r.kind == "Crate" {
			for _, part := range append(crateBonuses(c), crateTraps(c)...) {
				r.detail += " / " + part
			}
		}
		r.search = strings.ToLower(r.name + " " + r.key + " " + r.kind + " " + r.detail)
	}
	kinds := map[string]bool{}
	tags := map[string]bool{}
	for _, r := range records {
		kinds[r.kind] = true
		for key := range r.loot.Odds {
			tags[config.CatalogGroup(key)] = true
			tags[b.tags[key]] = true
			if c := b.cards[key]; c != nil {
				for _, use := range c.uses {
					tags[use] = true
				}
			}
		}
	}
	delete(tags, "")
	b.groups = slices.Sorted(maps.Keys(tags))
	b.kinds = slices.Sorted(maps.Keys(kinds))
	b.records = records
	b.rows.valid, b.table.valid = false, false
	b.ensure(v.containerRows())
}

func (b *containerBrowser) matches(key, query string) bool {
	c := b.cards[key]
	if b.group != "" && b.group != b.tags[key] && b.group != config.CatalogGroup(key) && (c == nil || !slices.Contains(c.uses, b.group)) {
		return false
	}
	if query == "" {
		return true
	}
	text := key + " " + b.tags[key]
	if c != nil {
		text += " " + c.name + " " + c.rarity + " " + strings.Join(c.uses, " ")
	}
	return strings.Contains(strings.ToLower(text), query)
}

func (b *containerBrowser) itemQuery(c *containerRecord) string {
	q := strings.ToLower(strings.TrimSpace(b.query))
	if strings.Contains(c.search, q) {
		return ""
	}
	return q
}

func rollQuery(label, q string) string {
	if strings.Contains(strings.ToLower(label), q) {
		return ""
	}
	return q
}

func (v *viewer) containerRows() []catalogEntryRow {
	b := &v.itemPage.containers
	return b.rows.get(catalogListKey{b.query, b.group, b.kind, v.browser.revision, len(b.records)}, func() []catalogEntryRow {
		byMap := map[string][]catalogEntryRow{}
		for i := range b.records {
			c := &b.records[i]
			if b.kind != "" && c.kind != b.kind {
				continue
			}
			q := b.itemQuery(c)
			if !b.hasRollMatch(c.loot, q) {
				continue
			}
			name := c.name
			if c.kind == "Reward chest" && c.key != "" {
				name = c.key
			}
			byMap[c.region] = append(byMap[c.region], catalogEntryRow{label: name, index: i})
		}
		return v.catalogGroupRows("containers/", "", byMap, func(a, b catalogEntryRow) bool { return a.label < b.label })
	})
}

func (v *viewer) resetContainers() {
	v.resetPane(&v.itemPage.containers.catalogPane, v.containerRows, "containers/", "rolls/")
}

func (v *viewer) containerControls(out []catalogControl, x, y int, fold rect) []catalogControl {
	b := &v.itemPage.containers
	out = append(out, catalogControl{r: rect{x, y, fold.x - x - 128, 36}, label: "Find container, map, table or item", field: "container"},
		catalogControl{r: rect{fold.x - 120, y, 112, 36}, label: "Reset", action: func() { b.query, b.kind, b.group = "", "", ""; v.resetContainers() }},
		v.catalogFoldControl(fold, "", v.containerRows))
	list, right, table := v.itemPanes()
	out = append(out, v.filterPicker(rect{list.x, list.y - 42, list.w, 34}, "All containers", &b.kind, b.kinds, v.resetContainers),
		v.filterPicker(rect{right.x, right.y - 42, 235, 34}, "All item groups", &b.group, b.groups, v.resetContainers))
	t := v.containerTable(table.w)
	for i, control := range []struct {
		title string
		rows  []catalogEntryRow
	}{{"blocks", t.blocks}, {"roll groups", t.headers}} {
		r := rect{right.x + right.w - 174 - (1-i)*182, right.y - 42, 174, 34}
		c := v.catalogFoldControl(r, "", func() []catalogEntryRow { return control.rows })
		c.label = strings.Replace(c.label, "all", control.title, 1)
		if toggle := c.action; toggle != nil {
			c.action = func() {
				toggle()
				b.offset = 0
			}
		}
		out = append(out, c)
	}
	return out
}

func (v *viewer) containerTable(width int) dropTable {
	b := &v.itemPage.containers
	i := b.selection.index
	if i < 0 || i >= len(b.records) {
		return dropTable{}
	}
	return b.table.get(containerTableKey{i, width, v.browser.revision, b.group, b.query}, func() dropTable {
		c := &b.records[i]
		layout := containerLayout{
			browser: b, width: width, closed: v.browser.closed,
			odds: c.loot.Odds, seen: map[string]bool{},
		}
		layout.table(c.loot, b.itemQuery(c), "rolls/"+c.id, 0, true, func(p float64) float64 { return p })
		layout.matches = len(layout.seen)
		layout.summary = blockSummary(c.loot)
		return layout.dropTable
	})
}

func (v *viewer) updateContainers() {
	_, _, r := v.itemPanes()
	b := &v.itemPage.containers
	in := readCatalogListInput()
	v.updatePane("containers", &b.catalogPane, v.containerRows, in)
	b.offset, _ = v.updateDropTable("rolls", r, v.containerTable(r.w), b.offset, in)
}

func (v *viewer) drawContainers(screen *ebiten.Image) {
	_, right, r := v.itemPanes()
	b := &v.itemPage.containers
	v.drawPane(screen, &b.catalogPane, v.containerRows())
	i := b.selection.index
	if i < 0 {
		centeredLabel(screen, right, "Expand a map or change filters to see drops.", overlayMuted)
		return
	}
	c := &b.records[i]
	t := v.containerTable(r.w)
	x, y := right.x+14, right.y+10
	v.heading.Draw(screen, c.name, x, y, right.w-200, 24, viewerHeaderTextColor)
	label := uitext.Count(len(c.loot.Odds), "possible item", "possible items")
	if b.group != "" || b.itemQuery(c) != "" {
		label = fmt.Sprintf("%d of %s", t.matches, uitext.Count(len(c.loot.Odds), "item", "items"))
	}
	game.DrawEditorText(screen, label, right.x+right.w-18-game.ShadedTextWidth(label), y+4, overlayAccent)
	detail := c.detail
	if v.itemPage.unsaved != "" {
		detail = "Saved data only / " + detail
	}
	detailLines := wrapTooltipLines(detail, game.ShadedTextColumns(right.w-30))
	for j, s := range detailLines {
		if j >= 2 {
			break
		}
		game.DrawEditorText(screen, s, x, y+30+19*j, overlayMuted)
	}
	if t.summary != "" {
		if len(detailLines) == 1 && game.ShadedTextWidth(t.summary) <= right.w-30 {
			game.DrawEditorText(screen, t.summary, x, y+49, overlayText)
		} else {
			detailLines = append(detailLines, wrapTooltipLines(t.summary, game.ShadedTextColumns(right.w-30))...)
		}
	}
	if len(detailLines) > 2 && v.liveControls() && (rect{x, y + 30, right.w - 30, 38}).hovered() {
		defer func() { mx, my := ebiten.CursorPosition(); drawTooltipBox(screen, detailLines, mx, my) }()
	}
	if len(t.lines) == 0 {
		centeredLabel(screen, r, "No item rolls", overlayMuted)
		return
	}
	end := r.x + r.w - 20
	columns := []int{end - 240, end - 120, end}
	text := func(dst *ebiten.Image, col, y int, label string, ink color.Color) {
		game.DrawEditorText(dst, label, columns[col]-game.ShadedTextWidth(label), y, ink)
	}
	drawHeaderBandRect(screen, r.x, r.y-28, r.w, 28)
	game.DrawEditorText(screen, "Rewards", x, r.y-22, viewerHeaderTextColor)
	game.DrawEditorText(screen, "Per chest = at least once", x+84, r.y-22, overlayMuted)
	for col, head := range []string{"In group", "Per roll", "Per chest"} {
		text(screen, col, r.y-22, head, viewerHeaderTextColor)
	}
	v.drawDropTable(screen, r, t, b.offset, func(clip *ebiten.Image, line dropLine, y int, ink color.Color) {
		if line.block && !line.grant {
			return
		}
		if line.key == "" {
			if !line.grant {
				text(clip, 1, y, uitext.Chance(line.perRoll), ink)
			}
			text(clip, 2, y, uitext.Chance(line.chance), overlayMuted)
			return
		}
		if !line.grant {
			text(clip, 0, y, uitext.Chance(line.inGroup), overlayMuted)
			text(clip, 1, y, uitext.Chance(line.perRoll), overlayText)
		}
		text(clip, 2, y, uitext.Chance(line.chance), overlayAccent)
	})
	if v.liveControls() && (rect{r.x, r.y - 28, r.w, 28}).hovered() {
		mx, my := ebiten.CursorPosition()
		drawTooltipBox(screen, []string{
			"Each block runs independently. A nested table runs only if picked.",
			"In group - item chance after picking this group.",
			"Per roll - chance on one roll of the enclosing block.",
			"Per chest - at least once. Items include every path to that item.",
			"Filters hide rows without changing the odds.",
		}, mx, my)
	}
}
