package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	shadeBurstSeconds = 1.2 // the broken shade's last motes
	shadeFadeSeconds  = .4  // an unused shade thins out in real time
	shadeHeight       = .92 // of a tile
	shadeFootroom     = .12

	// How far the paint reaches past the cloak, in its heights: a shade that
	// only stands, and one that guards or breaks.
	shadeSpread, shadeHeadroom             = .66, .12
	shadeActionSpread, shadeActionHeadroom = 1.16, .42
)

func (r *Renderer) collectBorrowedShadow(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	g := r.game
	v := g.shadeView
	if v == nil || v.burst > 0 && g.frameCount-v.burst > int64(g.framesForSeconds(shadeBurstSeconds)) {
		return sprites
	}
	sx, depth, ok := g.renderHelper.projectToScreenXF(v.x, v.y)
	if !ok || depth < .1*g.config.GetTileSize() {
		return sprites
	}
	return append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeShade, screenXF: sx, depthPerp: depth})
}

// drawBorrowedShadow paints the shade in its own place in the painter: walls
// hide its columns, nearer sprites cover it.
func (r *Renderer) drawBorrowedShadow(dst *ebiten.Image, s UnifiedSpriteRenderData) {
	g := r.game
	v := g.shadeView
	since := func(frame int64) float64 {
		if frame == 0 {
			return -1
		}
		return float64(g.frameCount-frame) / float64(g.tickRate())
	}
	x, horizon, viewH := s.screenXF, g.viewHorizon(), float64(worldViewportBottom(g))
	foot := g.renderHelper.calculateFloorScreenYF(s.depthPerp)
	// A shade one step away outgrows the view: keep its hood and hem in sight.
	height := min((foot-horizon)/eyeHeightTiles*shadeHeight, viewH*.79)
	bottom := min(foot, viewH*.966)
	top := bottom - height
	if height < 1 {
		return
	}
	guard, contact := -1., []float32{0, 0}
	if v.burst > 0 || g.frameCount-v.guardSeen <= 1 {
		if hx, _, ok := g.renderHelper.projectToScreenXF(v.hitX, v.hitY); ok {
			guard = since(v.guard)
			contact = []float32{float32((hx - x) / height), float32((horizon - top) / height)}
		}
	}
	fade := float32(1)
	if life := g.wraithGear.Shade.Life; !g.turnBasedMode && life.Active() {
		fade = float32(min(1, float64(life.Frames)/float64(g.framesForSeconds(shadeFadeSeconds))))
	}
	spread, headroom := shadeSpread, shadeHeadroom
	if guard >= 0 || v.burst > 0 {
		spread, headroom = shadeActionSpread, shadeActionHeadroom
	}
	y0, y1 := -headroom, 1+shadeFootroom
	var vertices []ebiten.Vertex
	var indices []uint16
	lo, hi := max(0, int(math.Floor(x-spread*height))), min(g.worldWidth(), int(math.Ceil(x+spread*height)))
	visibleColumnRuns(lo, hi, func(col int) bool {
		return col >= len(g.depthBuffer) || s.depthPerp < g.depthBuffer[col]
	}, func(left, right int) {
		base := uint16(len(vertices))
		for _, p := range [4][2]float64{{float64(left), y0}, {float64(right), y0}, {float64(left), y1}, {float64(right), y1}} {
			vertices = append(vertices, ebiten.Vertex{
				DstX: float32(p[0]), DstY: float32(top + p[1]*height),
				SrcX: float32((p[0] - x) / height), SrcY: float32(p[1]),
				ColorR: fade, ColorG: fade, ColorB: fade, ColorA: fade,
			})
		}
		indices = appendQuadIndices(indices, base)
	})
	if len(indices) == 0 {
		return
	}
	worldDrawTrianglesShader(dst, vertices, indices, shaderProgram("borrowed_shadow.kage"), &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
		"Height": float32(height), "Clock": float32(since(v.born)), "Burst": float32(since(v.burst)),
		"Guard": float32(guard), "Contact": contact,
	}})
}
