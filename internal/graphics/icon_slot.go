package graphics

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

// DrawInSlot fits the metal rail to a fixed cell. Only the decorative tips
// may extend into the gutter; freestanding previews still fit the full canvas.
func (icon IconLayers) DrawInSlot(dst *ebiten.Image, cell image.Rectangle) {
	x, y := float64(cell.Min.X), float64(cell.Min.Y)
	w, h := float64(cell.Dx()), float64(cell.Dy())
	if d := icon.relief; d != nil && d.layout.pad > 0 {
		rail := d.layout.rail
		outset := float64(rail) / float64(d.native.Bounds().Dx()-2*rail)
		dx, dy := w*outset, h*outset
		x, y, w, h = x-dx, y-dy, w+2*dx, h+2*dy
	}
	icon.Draw(dst, x, y, w, h, nil)
}
