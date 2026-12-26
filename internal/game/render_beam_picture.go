package game

import (
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// BeamPicture draws the beam of a teleporter of this colour once with the game's
// own pass, on nothing: as the party sees it from the south. It fills a square of
// this many pixels, foot on the lower edge. The caller frees it.
func BeamPicture(size int, rgb [3]int, sprites *graphics.SpriteManager) *ebiten.Image {
	r := newPictureRenderer(size, sprites)
	g := r.game
	ts := g.config.GetTileSize()
	r.posePicture(.5, .5, pictureDistance(.5, .5, teleporterRiseFraction*eyeHeightTiles))
	rowFactor := r.setFloorProjection()

	f := teleporterField(0, 0, rgb, ts)
	f.span, _ = r.groundSpan(f.rect, 0, ts, f.maxDepth)
	r.groundFX.fields = append(r.groundFX.fields, f)
	view := ebiten.NewImage(g.worldFrame.X, g.worldFrame.Y)
	var quad [4]ebiten.Vertex
	for i := range quad {
		quad[i].ColorR, quad[i].ColorG, quad[i].ColorB = 1, 1, 1
	}
	horizon := g.viewHorizon()
	r.drawGroundFields(view, floorViewport{float64(g.worldFrame.X), float64(g.worldFrame.Y), horizon, rowFactor, worldProjectionOf(view)}, quad[:], quadIndices)

	_, density := r.auraEdgeParams()
	r.collectFieldEdges(&f, ts, density)
	shown := hoverHaloFlat{left: float64(g.worldFrame.X), top: float64(g.worldFrame.Y)}
	for i, e := range r.auraCurtainEdges {
		r.appendAuraCurtain(view, UnifiedSpriteRenderData{tileX: i, screenXF: e.left, sizeF: e.right - e.left})
		for _, inv := range [2]float64{e.inv0, e.inv0 + (e.right-e.left)*e.invStep} {
			rise := rowFactor * inv
			shown.top, shown.bottom = min(shown.top, horizon+rise*(1-f.rise)), max(shown.bottom, horizon+rise)
		}
		shown.left, shown.right = min(shown.left, e.left), max(shown.right, e.right)
	}
	r.flushAuraCurtains(view)

	img := cropPicture(view, size, shown)
	view.Deallocate()
	r.whiteImg.Deallocate()
	return img
}
