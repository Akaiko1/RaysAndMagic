package main

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// paneRows is a column of rows scrolled inside a view. Rows are shown whole:
// the first is the one that starts at or below the scroll position, and one
// that would cross the bottom edge waits for the next step. At the end of the
// scroll the last row closes the view. Only a row taller than the view is cut
// and moves by pixels. Drawing, hover and clicks ask one column.
type paneRows struct {
	view  rect
	count int
	place func(i int) (y, h int) // where a row lies in the column
}

func equalRows(view rect, count, height int) paneRows {
	return paneRows{view, count, func(i int) (int, int) { return i * height, height }}
}

func (p paneRows) height() int {
	if p.count == 0 {
		return 0
	}
	y, h := p.place(p.count - 1)
	return y + h
}

// limit is the furthest scroll position.
func (p paneRows) limit() int { return max(0, p.height()-p.view.h) }

// each visits the rows shown at a scroll position with their screen places.
func (p paneRows) each(scroll int, visit func(i int, r rect)) {
	scroll = clampInt(scroll, 0, p.limit())
	top := -1
	for i := range p.count {
		y, h := p.place(i)
		tall := h > p.view.h
		if y < scroll && (!tall || y+h <= scroll) {
			continue
		}
		if top < 0 {
			top = max(y, scroll)
		}
		if y-top >= p.view.h || !tall && y+h-top > p.view.h {
			return
		}
		visit(i, rect{p.view.x, p.view.y + y - top, p.view.w, h})
	}
}

// under is the row shown at a point, -1 for none. The strip of a shown
// scrollbar belongs to the bar.
func (p paneRows) under(scroll, x, y int) int {
	found := -1
	if _, _, bar := catalogScrollThumb(p.view, 0, p.height()); !p.view.contains(x, y) || bar && x >= p.view.x+p.view.w-catalogScrollGrip {
		return found
	}
	p.each(scroll, func(i int, r rect) {
		if r.contains(x, y) {
			found = i
		}
	})
	return found
}

// clicked is the row a press takes, -1 for none.
func (p paneRows) clicked(scroll int, in catalogListInput) int {
	if !in.click {
		return -1
	}
	return p.under(scroll, in.x, in.y)
}

func (p paneRows) drawBar(dst *ebiten.Image, scroll int) {
	drawCatalogScroll(dst, p.view, scroll, p.height())
}

// hoveredRow is the row under the pointer, -1 while a dialog is open.
func (v *viewer) hoveredRow(p paneRows, scroll int) int {
	if !v.liveControls() {
		return -1
	}
	x, y := ebiten.CursorPosition()
	return p.under(scroll, x, y)
}

func (v *viewer) scrollRows(id string, p paneRows, scroll, step int, in catalogListInput) (_ int, held bool) {
	return v.scrollPane(id, p.view, scroll, p.height(), step, in)
}

// scrollPane moves a pane by the wheel over it, step pixels a notch, and by
// its scrollbar. held means the left button belongs to the bar this frame.
func (v *viewer) scrollPane(id string, view rect, scroll, total, step int, in catalogListInput) (_ int, held bool) {
	limit := max(0, total-view.h)
	if view.contains(in.x, in.y) {
		scroll = v.wheelScroll(id, scroll, limit, step, in.wheel)
	}
	return v.dragCatalogScroll(id, view, clampInt(scroll, 0, limit), total, in)
}

// wheelScroll is the scroll position after the wheel, step units a notch. The
// part of a unit left over waits for the same pane's next frame, so a slow
// trackpad moves it too; at an end of the pane there is nothing to wait for.
func (v *viewer) wheelScroll(pane any, scroll, limit, step int, wheel float64) int {
	b := &v.browser
	if b.wheelPane != pane {
		b.wheelPane, b.wheelRest = pane, 0
	}
	whole, rest := math.Modf(b.wheelRest - wheel*float64(step))
	scroll = clampInt(scroll+int(whole), 0, limit)
	if scroll == 0 && rest < 0 || scroll == limit && rest > 0 {
		rest = 0
	}
	b.wheelRest = rest
	return scroll
}
