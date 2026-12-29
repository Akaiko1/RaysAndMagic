package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
)

// catalogPane is the list on the left of an item browser: the entry picked in
// it, and how far the list and the panel beside it are scrolled.
type catalogPane struct {
	selection      catalogEntryRow
	scroll, offset int
}

// ensure keeps an entry that is still listed and otherwise takes the first one.
func (p *catalogPane) ensure(rows []catalogEntryRow) {
	if p.selection.group != "" && catalogSelectedRow(rows, p.selection, p.selection.index) >= 0 {
		return
	}
	p.selection, p.offset = catalogEntryRow{index: -1}, 0
	if i := slices.IndexFunc(rows, func(r catalogEntryRow) bool { return r.index >= 0 }); i >= 0 {
		p.selection = rows[i]
	}
}

// resetPane starts over after a changed filter, with the groups under the
// given prefixes open again.
func (v *viewer) resetPane(p *catalogPane, rows func() []catalogEntryRow, prefixes ...string) {
	*p = catalogPane{}
	maps.DeleteFunc(v.browser.closed, func(group string, _ bool) bool {
		return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(group, prefix) })
	})
	v.browser.revision++
	p.ensure(rows())
}

func (v *viewer) updatePane(id string, p *catalogPane, rows func() []catalogEntryRow, in catalogListInput) {
	list, _, _ := v.itemPanes()
	v.updateCatalogList(id, list, rows(), &p.scroll, &p.selection, p.selection.index, in, func(int) { p.offset = 0 })
	p.ensure(rows())
}

// drawPane draws the list and the empty panel beside it.
func (v *viewer) drawPane(screen *ebiten.Image, p *catalogPane, rows []catalogEntryRow) {
	list, right, _ := v.itemPanes()
	p.ensure(rows)
	panel(screen, list, overlayBG)
	panel(screen, right, overlayBG)
	v.drawCatalogList(screen, list, rows, min(p.scroll, max(0, len(rows)*catalogRowHeight-list.h)), catalogSelectedRow(rows, p.selection, p.selection.index))
}

// chooseFilter opens a list whose first line, all, takes the filter off again.
func (v *viewer) chooseFilter(title, all string, field *string, choices []string, changed func()) {
	v.catalogChoose(title, append([]string{all}, choices...), func(s string) {
		if s == all {
			s = ""
		}
		*field = s
		changed()
	})
}

// filterPicker is the button of such a filter, lit while it is on.
func (v *viewer) filterPicker(r rect, all string, field *string, choices []string, changed func()) catalogControl {
	return catalogControl{r: r, style: picker, label: cmp.Or(*field, all), active: *field != "",
		action: func() { v.chooseFilter(all, all, field, choices, changed) }}
}
