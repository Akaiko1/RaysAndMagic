package game

import (
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
)

const (
	shadeBurstSeconds = 1.2 // the broken shade's last motes
	shadeFadeSeconds  = .4  // an unused shade thins out in real time
	shadeHeight       = .92 // of a tile
	shadeFootroom     = .12

	// How far the paint reaches past the figure, in its heights: a shade that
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
	// A shade one step away outgrows the view: keep its head and foot in sight.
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
	r.drawUprightShader(dst, "borrowed_shadow.kage", s, top, height, [4]float64{-spread, -headroom, spread, 1 + shadeFootroom}, fade, map[string]any{
		"Height": float32(height), "Clock": float32(g.frameCount-v.born) / float32(g.tickRate()), "Burst": float32(since(v.burst)),
		"Guard": float32(guard), "Contact": contact, "Look": float32(slices.Index(config.ShadeLooks, v.look)),
	})
}

// drawUprightShader stands a shader's quad up at the depth of s, behind the
// walls before it. Its source coordinates are area, in units of unit
// pixels, with the zero on the middle column at height y.
func (r *Renderer) drawUprightShader(dst *ebiten.Image, program string, s UnifiedSpriteRenderData, y, unit float64, area [4]float64, fade float32, uniforms map[string]any) {
	g, x := r.game, s.screenXF
	var vertices []ebiten.Vertex
	var indices []uint16
	top, bottom := y+area[1]*unit, y+area[3]*unit
	g.uprightRuns(x+area[0]*unit, x+area[2]*unit, top, bottom, func(col int) float64 {
		return g.wallLimit(col, s.depthPerp, 0)
	}, func(left, right int, foot float64) {
		base := uint16(len(vertices))
		for _, p := range [4][2]float64{{float64(left), top}, {float64(right), top}, {float64(left), foot}, {float64(right), foot}} {
			vertices = append(vertices, ebiten.Vertex{
				DstX: float32(p[0]), DstY: float32(p[1]),
				SrcX: float32((p[0] - x) / unit), SrcY: float32((p[1] - y) / unit),
				ColorR: fade, ColorG: fade, ColorB: fade, ColorA: fade,
			})
		}
		indices = appendQuadIndices(indices, base)
	})
	if len(indices) > 0 {
		worldDrawTrianglesShader(dst, vertices, indices, shaderProgram(program), &ebiten.DrawTrianglesShaderOptions{Uniforms: uniforms})
	}
}
