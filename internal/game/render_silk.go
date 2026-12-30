package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
)

const silkProgram = "silk_burn.kage"

// Only the picture survives the spark. Collision, consent, guards and
// inventory resolve immediately, including when the player saves mid-flame.
type silkBurn struct {
	start    int64
	duration float64
	delay    float64
}

func (b silkBurn) progress(frame int64) float64 {
	return math.Max(0, (float64(frame-b.start)/b.duration-b.delay)/(1-b.delay))
}

func (g *MMGame) igniteSilk(source *character.NPC) {
	if g.silkBurns == nil {
		g.silkBurns = make(map[*character.NPC]silkBurn)
	}
	duration := source.Site.BurnSeconds * float64(g.tickRate())
	for _, s := range g.sites[g.world] {
		n := s.n
		if n.Site.Quest != source.Site.Quest || g.npcAbsent(n) {
			continue
		}
		dist := Distance(n.X, n.Y, source.X, source.Y) / g.config.GetTileSize()
		g.silkBurns[n] = silkBurn{start: g.frameCount, duration: duration, delay: min(.26, .105*dist)}
	}
}

func (g *MMGame) silkVisible(n *character.NPC) bool {
	b, ok := g.silkBurns[n]
	return ok && b.progress(g.frameCount) < 1
}

func (r *Renderer) silkPaint(n *character.NPC, br float32) *ebiten.DrawTrianglesShaderOptions {
	b, ok := r.game.silkBurns[n]
	if !ok {
		return nil
	}
	o := &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
		"Progress": float32(b.progress(r.game.frameCount)),
		"Clock":    float32(float64(r.game.frameCount-b.start) / float64(r.game.tickRate())),
		"Seed":     float32(37 * auraHash(int(n.X), int(n.Y), 0, 0)),
		"Light":    br,
	}}
	o.Images[1] = r.ensureLatticeNoise()
	return o
}

// Use the same near surface and wall clipping as crystal shimmer. The
// normal opaque pass must not fill holes already eaten through by the fire.
func (r *Renderer) drawLitSlab(dst *ebiten.Image, slab standeeSlab, lo, hi int, burn *ebiten.DrawTrianglesShaderOptions) {
	if burn == nil {
		r.drawStandeeSlabColumns(dst, slab, lo, hi)
		return
	}
	if len(slab.surfaces) == 0 {
		return
	}
	r.flushCrossSheet()
	burn.Images[0] = slab.surfaces[len(slab.surfaces)-1].img
	r.drawSlabOverlay(dst, slab, lo, hi, silkProgram, burn)
}
