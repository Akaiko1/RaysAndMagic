package main

import (
	"image/color"

	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

// Shared materials. A selection is mint, section dividers are brass, and
// coloured game data (rarity, school, zone, health) retains its own ink.
var (
	brassFill             = color.RGBA{68, 53, 31, 255}
	warningFill           = color.RGBA{73, 40, 38, 255}
	disabledInk           = color.RGBA{118, 136, 147, 255}
	glint                 = color.RGBA{19, 23, 24, 26}
	bevel                 = color.RGBA{0, 0, 0, 62}
	desk                  = color.RGBA{12, 19, 26, 255}
	overlayInput          = color.RGBA{15, 24, 33, 255}
	overlayBG             = color.RGBA{23, 34, 44, 255}
	overlayButton         = color.RGBA{35, 51, 64, 255}
	overlayBorder         = color.RGBA{60, 79, 91, 255}
	hoverFill             = color.RGBA{44, 66, 80, 255}
	selectionFill         = color.RGBA{29, 70, 69, 255}
	overlayAccent         = color.RGBA{120, 228, 197, 255}
	overlayText           = color.RGBA{235, 237, 230, 255}
	overlayMuted          = color.RGBA{164, 185, 196, 255}
	overlayDanger         = color.RGBA{251, 154, 134, 255}
	viewerHeaderTextColor = color.RGBA{244, 202, 130, 255}
	brassEdge             = color.RGBA{158, 125, 75, 255}
)

// color.RGBA carries premultiplied channels, including for vector fills.
func fadedInk(c color.RGBA, a float32) color.RGBA {
	return color.RGBA{uint8(float32(c.R) * a), uint8(float32(c.G) * a), uint8(float32(c.B) * a), uint8(float32(c.A) * a)}
}

// Cut the four corners into the face, leaving the original hit rectangle.
func cutFace(dst *ebiten.Image, r rect, fill, edge color.RGBA) {
	const cut = 3
	drawFilledRect(dst, r.x+1, r.y+cut, r.w-2, r.h-2*cut, fill)
	for _, x := range []int{r.x, r.x + r.w - 1} {
		drawFilledRect(dst, x, r.y+cut, 1, r.h-2*cut, edge)
	}
	for i := 0; i < cut; i++ {
		x, w := r.x+cut-i, r.w-2*(cut-i)
		for _, y := range []int{r.y + i, r.y + r.h - 1 - i} {
			if i == 0 {
				drawFilledRect(dst, x, y, w, 1, edge)
			} else {
				drawFilledRect(dst, x, y, 1, 1, edge)
				drawFilledRect(dst, x+1, y, w-2, 1, fill)
				drawFilledRect(dst, x+w-1, y, 1, 1, edge)
			}
		}
	}
}

func panel(dst *ebiten.Image, r rect, fill color.RGBA) {
	drawFilledRect(dst, r.x, r.y, r.w, r.h, fill)
	drawRectBorder(dst, r.x, r.y, r.w, r.h, panelFrame, overlayBorder)
}

const panelFrame = 1

// inFrame is the height a panel leaves to its rows, between the frame lines.
func (r rect) inFrame() rect { return rect{r.x, r.y + panelFrame, r.w, r.h - 2*panelFrame} }

// Small registration marks sit outside the image, never over a map cell.
func registerCorners(dst *ebiten.Image, r rect, ink color.RGBA) {
	const arm = 8
	for _, x := range []int{r.x, r.x + r.w - 1} {
		for _, y := range []int{r.y, r.y + r.h - 1} {
			dx, dy := x, y
			if x != r.x {
				dx -= arm - 1
			}
			if y != r.y {
				dy -= arm - 1
			}
			drawFilledRect(dst, dx, y, arm, 1, ink)
			drawFilledRect(dst, x, dy, 1, arm, ink)
		}
	}
}

func (r rect) contains(x, y int) bool { return pointInRect(x, y, r.x, r.y, r.w, r.h) }
func (r rect) hovered() bool {
	return r.contains(ebiten.CursorPosition())
}

func (v *viewer) liveControls() bool { return v.overlay.modal == nil && !v.saveDialogOpen }

func rowState(dst *ebiten.Image, r rect, active, hover bool) {
	if active {
		drawFilledRect(dst, r.x, r.y, r.w, r.h, selectionFill)
		drawFilledRect(dst, r.x, r.y, 2, r.h, overlayAccent)
	} else if hover {
		drawFilledRect(dst, r.x, r.y, r.w, r.h, hoverFill)
	}
}

// Inactive tabs share a continuous rail. Only focus and selection rise
// above it, so group spacing is not competing with a row of boxed labels.
func tabSurface(dst *ebiten.Image, r rect, selected, hover bool) color.RGBA {
	if !selected && !hover {
		return overlayText
	}
	ink, fill, edge := overlayAccent, hoverFill, overlayBorder
	if selected {
		ink, fill, edge = viewerHeaderTextColor, selectionFill, brassEdge
	}
	if hover && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		fill = overlayInput
	}
	r.y += 3
	r.h -= 6
	cutFace(dst, r, fill, edge)
	if selected {
		drawFilledRect(dst, r.x+4, r.y+1, r.w-8, 1, glint)
		drawFilledRect(dst, r.x+r.w/4, r.y+r.h-1, r.w/2, 1, ink)
	}
	return ink
}

func drawKeycap(dst *ebiten.Image, r rect, key string, active bool) {
	ink := overlayMuted
	if active {
		ink = overlayAccent
	}
	cutFace(dst, r, overlayInput, overlayButton)
	centeredLabel(dst, r, key, ink)
}

type commandStyle uint8

const (
	command commandStyle = iota
	commit
	destructive
	picker
	subtab
)

func commandSurface(dst *ebiten.Image, r rect, style commandStyle, selected, hover, enabled bool) color.RGBA {
	if style == subtab {
		return tabSurface(dst, r, selected, hover)
	}
	fill, edge, ink := overlayButton, overlayBorder, overlayText
	switch {
	case !enabled:
		fill, edge, ink = overlayInput, overlayBG, disabledInk
	case style == commit:
		fill, edge, ink = brassFill, brassEdge, viewerHeaderTextColor
		if selected || hover {
			fill, edge, ink = viewerHeaderTextColor, viewerHeaderTextColor, desk
		}
	case style == destructive:
		ink = overlayDanger
		if hover {
			fill, edge = warningFill, overlayDanger
		}
	case selected:
		fill, edge, ink = selectionFill, overlayAccent, overlayAccent
	case hover:
		fill, edge = hoverFill, overlayAccent
	}
	down := hover && enabled && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	if down {
		fill, ink = overlayInput, edge
	}
	cutFace(dst, r, fill, edge)
	if enabled && !down {
		drawFilledRect(dst, r.x+4, r.y+1, r.w-8, 1, glint)
		drawFilledRect(dst, r.x+4, r.y+r.h-2, r.w-8, 1, bevel)
	}
	if selected && style != commit {
		drawFilledRect(dst, r.x+r.w/4, r.y+r.h-1, r.w/2, 1, ink)
	}
	if style == picker {
		x, y := r.x+r.w-14, r.y+r.h/2
		for i := 0; i < 4; i++ {
			drawFilledRect(dst, x-4+i, y-2+i, 9-2*i, 1, ink)
		}
	}
	return ink
}

func (v *viewer) drawCommand(dst *ebiten.Image, r rect, label string, style commandStyle, selected, enabled bool) {
	ink := commandSurface(dst, r, style, selected, v.liveControls() && r.hovered(), enabled)
	if style == picker {
		r.w -= 16
	}
	centeredLabel(dst, r, clipText(label, r.w-8), ink)
}

func centeredLabel(dst *ebiten.Image, r rect, label string, ink color.RGBA) {
	game.DrawEditorText(dst, label, r.x+(r.w-game.ShadedTextWidth(label))/2, r.y+(r.h-16)/2, ink)
}

func fieldSurface(dst *ebiten.Image, r rect, focus bool) {
	panel(dst, r, overlayInput)
	if focus {
		drawRectBorder(dst, r.x, r.y, r.w, r.h, 1, overlayAccent)
	}
}

// A survey line and a short brass stop identify the start of a section.
func sectionBand(dst *ebiten.Image, r rect) {
	drawFilledRect(dst, r.x, r.y, r.w, r.h, overlayButton)
	drawFilledRect(dst, r.x, r.y+2, 2, r.h-4, brassEdge)
}

func (v *viewer) section(dst *ebiten.Image, r rect, text string) {
	drawHeaderBandRect(dst, r.x, r.y, r.w, r.h)
	v.heading.Draw(dst, text, r.x+10, r.y, r.w-18, r.h, viewerHeaderTextColor)
}

func tooltipSurface(dst *ebiten.Image, r rect, accent color.RGBA) {
	panel(dst, r, overlayInput)
	drawFilledRect(dst, r.x+1, r.y+1, r.w-2, 2, accent)
}
