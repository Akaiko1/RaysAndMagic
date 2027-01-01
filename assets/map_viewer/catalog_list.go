package main

import (
	"fmt"
	"image/color"
	"maps"
	"slices"

	"ugataima/internal/game"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// A leaf is identified by both its group and source index: the same source can
// occur in multiple groups. Headers have index -1.
type catalogEntryRow struct {
	label, group string
	index        int
	ink          color.Color // of the label; nil takes the list's own
}

// Catalog content is immutable after boot; query/sort/fold changes rebuild only
// the derived rows. Maps/encounter edits invalidate caches via refreshLegend.
type catalogCache[K comparable, V any] struct {
	key   K
	value V
	valid bool
}

func (c *catalogCache[K, V]) get(key K, build func() V) V {
	if !c.valid || c.key != key {
		c.key, c.value, c.valid = key, build(), true
	}
	return c.value
}

type catalogListKey struct {
	query, group, order string
	revision, count     int
}

func (v *viewer) catalogGroupRows(prefix, query string, groups map[string][]catalogEntryRow, less func(a, b catalogEntryRow) bool) []catalogEntryRow {
	var rows []catalogEntryRow
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		entries := groups[group]
		slices.SortStableFunc(entries, func(a, b catalogEntryRow) int {
			if less(a, b) {
				return -1
			}
			if less(b, a) {
				return 1
			}
			return 0
		})
		id := prefix + group
		mark := "-"
		if v.browser.closed[id] && query == "" {
			mark = "+"
		}
		rows = append(rows, catalogEntryRow{label: fmt.Sprintf("%s %s (%d)", mark, group, len(entries)), group: id, index: -1})
		if mark == "-" {
			for _, entry := range entries {
				entry.group = id
				rows = append(rows, entry)
			}
		}
	}
	return rows
}

// catalogAllFolded reports whether rows list groups and every one is folded.
func (v *viewer) catalogAllFolded(rows []catalogEntryRow) bool {
	headers := false
	for _, row := range rows {
		if row.index < 0 {
			if !v.browser.closed[row.group] {
				return false
			}
			headers = true
		}
	}
	return headers
}

// foldCatalogGroups folds every listed group, or unfolds them all once every
// group is already folded.
func (v *viewer) foldCatalogGroups(rows []catalogEntryRow) {
	fold := !v.catalogAllFolded(rows)
	v.setCatalogFolds(rows, func(string) bool { return fold })
}

// setCatalogFolds folds or opens each listed group as fold answers for it.
func (v *viewer) setCatalogFolds(rows []catalogEntryRow, fold func(group string) bool) {
	if v.browser.closed == nil {
		v.browser.closed = map[string]bool{}
	}
	for _, row := range rows {
		if row.index < 0 {
			v.browser.closed[row.group] = fold(row.group)
		}
	}
	v.browser.revision++
}

func foldLabel(folded bool) string {
	if folded {
		return "Unfold all"
	}
	return "Fold all"
}

func (v *viewer) catalogFoldControl(r rect, query string, rows func() []catalogEntryRow) catalogControl {
	list := rows()
	c := catalogControl{r: r, label: foldLabel(v.catalogAllFolded(list))}
	if query == "" && len(list) > 0 {
		c.action = func() { v.foldCatalogGroups(list) }
	}
	return c
}

func catalogSelectedRow(rows []catalogEntryRow, selected catalogEntryRow, source int) int {
	fallback := -1
	for i, row := range rows {
		if row.index < 0 || row.index != source {
			continue
		}
		if row.group == selected.group && row.index == selected.index {
			return i
		}
		if fallback < 0 {
			fallback = i
		}
	}
	return fallback
}

type catalogListInput struct {
	x, y, delta int
	wheel       float64
	click, held bool // left button just pressed / still down
}

func readCatalogListInput() catalogListInput {
	x, y := ebiten.CursorPosition()
	_, wheel := ebiten.Wheel()
	click := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	if click {
		wheel = 0 // a press takes the row it was shown on
	}
	return catalogListInput{x, y, catalogNavigationDelta(), wheel, click, ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)}
}

func catalogRows(panel rect, count int) paneRows {
	return equalRows(panel.inFrame(), count, catalogRowHeight)
}

// catalogScrollTo is the scroll position that puts row i in the middle.
func catalogScrollTo(panel rect, count, i int) int {
	p := catalogRows(panel, count)
	return clampInt(i*catalogRowHeight-p.view.h/2, 0, p.limit())
}

// Both catalogs use the same occurrence-aware input path. Drag input on the
// map is separate and deliberately does not pass through this handler.
func (v *viewer) updateCatalogList(id string, r rect, rows []catalogEntryRow, scroll *int, selected *catalogEntryRow, source int, in catalogListInput, selectSource func(int)) {
	column := catalogRows(r, len(rows))
	var dragging bool
	if *scroll, dragging = v.scrollRows(id, column, *scroll, catalogRowHeight*3, in); dragging {
		return
	}
	i := column.clicked(*scroll, in)
	if i < 0 && in.delta != 0 {
		i = catalogMoveSelection(rows, catalogSelectedRow(rows, *selected, source), in.delta)
		if i >= 0 {
			*scroll = catalogScrollTo(r, len(rows), i)
		}
	}
	if i < 0 {
		return
	}
	row := rows[i]
	if row.index < 0 {
		v.toggleCatalogSection(row.group)
		return
	}
	*selected = row
	// Preserve reselect/replay behavior even when this is another occurrence
	// of the same source or the user clicks the already selected effect.
	selectSource(row.index)
}

func catalogNavigationDelta() int {
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyDown):
		return 1
	case inpututil.IsKeyJustPressed(ebiten.KeyUp):
		return -1
	case inpututil.IsKeyJustPressed(ebiten.KeyPageDown):
		return 10
	case inpututil.IsKeyJustPressed(ebiten.KeyPageUp):
		return -10
	}
	return 0
}

// Move through visible leaf occurrences, not source indices.
func catalogMoveSelection(rows []catalogEntryRow, current, delta int) int {
	var leaves []int
	position := -1
	for i, row := range rows {
		if row.index >= 0 {
			if i == current {
				position = len(leaves)
			}
			leaves = append(leaves, i)
		}
	}
	if len(leaves) == 0 {
		return -1
	}
	return leaves[clampInt(position+delta, 0, len(leaves)-1)]
}

func (v *viewer) drawCatalogList(screen *ebiten.Image, r rect, rows []catalogEntryRow, scroll, selected int) {
	column := catalogRows(r, len(rows))
	list := catalogClip(screen, column.view)
	hovered := v.hoveredRow(column, scroll)
	column.each(scroll, func(i int, at rect) {
		row := rows[i]
		line := rect{at.x + 1, at.y, at.w - 2, at.h}
		hover := i == hovered
		var ink color.Color = overlayText
		if row.index < 0 {
			drawHeaderBandRect(list, line.x, line.y, line.w, line.h)
			ink = viewerHeaderTextColor
			if hover {
				ink = overlayAccent
			}
		} else {
			rowState(list, line, i == selected, hover)
			if i == selected {
				ink = overlayAccent
			}
			if row.ink != nil {
				ink = row.ink
			}
		}
		game.DrawEditorText(list, clipText(row.label, r.w-24), r.x+12, line.y+(line.h-16)/2, ink)
	})
	if len(rows) == 0 {
		game.DrawShadedText(list, "No matching entries", r.x+12, r.y+12, overlayMuted)
	}
	column.drawBar(screen, scroll)
}

// The scene owns the middle of the stage, between the identity and playback
// strips. Use the full available height while preserving its camera aspect.
func (v *viewer) drawStage(dst *ebiten.Image, r rect, scene *ebiten.Image, title, key, status string) {
	panel(dst, r, overlayBG)
	v.heading.Draw(dst, clipText(title, r.w-24), r.x+12, r.y+8, r.w-24, 24, viewerHeaderTextColor)
	game.DrawEditorText(dst, clipText(key, r.w-24), r.x+12, r.y+34, overlayMuted)
	view := rect{r.x + 8, r.y + 60, r.w - 16, r.h - 96}
	drawFilledRect(dst, view.x, view.y, view.w, view.h, desk)
	sw, sh := scene.Bounds().Dx(), scene.Bounds().Dy()
	scale := min(float64(view.w)/float64(sw), float64(view.h)/float64(sh))
	w, h := float64(sw)*scale, float64(sh)*scale
	graphics.DrawImageScaled(dst, scene, float64(view.x)+(float64(view.w)-w)/2, float64(view.y)+(float64(view.h)-h)/2, w, h, nil)
	registerCorners(dst, rect{view.x - 2, view.y - 2, view.w + 4, view.h + 4}, brassEdge)
	game.DrawEditorText(dst, status, r.x+12, r.y+r.h-25, overlayAccent)
}

func (v *viewer) drawLabHeading(dst *ebiten.Image, title string, list, stage rect) {
	v.heading.Draw(dst, title, 16, pageBarHeight+4, list.w, 28, viewerHeaderTextColor)
	game.DrawEditorText(dst, "CATALOG", list.x, 120, overlayMuted)
	game.DrawEditorText(dst, "PREVIEW", stage.x, 120, overlayMuted)
}
