package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// Gallery time at the instantaneous release of a special spell. Its windup
// is illustrative only: the game never delays damage to wait for the picture.
const spellReleasePhase = .82

// releaseClock is the overlay's gallery time: past the windup from the start.
func (a buffFxAnim) releaseClock(g *MMGame) float64 {
	return float64(a.age)/float64(g.config.GetTPS()) + spellReleasePhase
}

func (a buffFxAnim) infernoTime(g *MMGame) (t, rise, heat float64) {
	t = .73 + float64(a.age)/float64(g.config.GetTPS())
	return t, spellStep(.49, .94, t), spellFade((t-.41)/2.59, .35)
}

// The flame sheet is cut into infernoSpans across the view, each sorted with
// the actors where its own columns stand, in pieces infernoStepPx wide.
const (
	infernoSpans  = 16
	infernoStepPx = 4
)

// infernoFront is how far the sheet has come in screen column x, the wall
// there at most, and the column's place across the view.
func (g *MMGame) infernoFront(x int, t float64) (u, front float64) {
	w := float64(g.worldWidth())
	u = (float64(x) - w*.5) * 1024 / w / 720
	front = g.config.GetTileSize() * (1.12 + (mapWideNovaFxRadiusTiles-1.12)*spellStep(.73, 1.46+.19*u*u, t))
	if len(g.depthBuffer) > 0 {
		front = min(front, g.depthBuffer[min(x, len(g.depthBuffer)-1)])
	}
	return u, front
}

// infernoSpan is the first and the last screen column of a span; neighbours
// share that column.
func (g *MMGame) infernoSpan(part int) (lo, hi int) {
	return g.worldWidth() * part / infernoSpans, g.worldWidth() * (part + 1) / infernoSpans
}

// drawInfernoFront projects the foot of one span of the flame sheet along the
// view rays. Only the picture stops at the wall: the nova resolves region-wide.
func (r *Renderer) drawInfernoFront(dst *ebiten.Image, a buffFxAnim, part int) {
	g := r.game
	t, rise, heat := a.infernoTime(g)
	b := r.magicBatch(dst, t, 0)
	w, h := float64(g.worldWidth()), float64(g.worldHeight())/768
	ts := g.config.GetTileSize()
	lo, hi := g.infernoSpan(part)
	b.flameSheet(lo, hi, infernoStepPx, heat*.83, t, 12, 2.31, func(x int) (u, foot, height float64) {
		u, front := g.infernoFront(x, t)
		return u, min(h*794, g.renderHelper.calculateFloorScreenYF(max(front, .1*ts))+h*74), 404 * rise * h
	})
	if part == infernoSpans/2 {
		b.local(w*.5, 0, h)
		b.embers(0, 461, 528, heat, t, 87, 153)
	}
	b.flush()
}

// flameSheet is one unbroken sheet of fire over the screen columns lo..hi, in
// pieces step wide. edge gives a column's place across the sheet (its sides die
// out past .9 either way), its foot and its height; grain is how many tongues
// stand along it.
func (b *magicBatch) flameSheet(lo, hi, step int, alpha, t, seed, grain float64, edge func(x int) (u, foot, height float64)) {
	var prev [2]ebiten.Vertex
	for x := lo; ; x = min(x+step, hi) {
		u, foot, height := edge(x)
		var side [2]ebiten.Vertex
		for k := range side {
			side[k] = magicVertex(float64(x), foot-float64(k)*height, u, 1-float64(k*2), fxInferno, magicFire, alpha, t, seed, grain)
		}
		if x > lo {
			b.submit(fxInferno, []ebiten.Vertex{prev[0], prev[1], side[1], side[0]})
		}
		if x >= hi {
			return
		}
		prev = side
	}
}

func (b *magicBatch) embers(x, y, r, h, t float64, n int, seed float64) {
	for i := 0; i < n; i++ {
		a := seed + float64(i)*7
		u := math.Mod(t*(.54+spellRand(a)*.62)+spellRand(a+2), 1)
		dx := math.Sin(a + u*7)
		xx, yy := x+r*(spellRand(a+5)*2-1)+dx*23*u, y-(130+275*spellRand(a+6))*u
		c := magicFire
		if i%2 == 1 {
			c = 0xffdb75
		}
		b.streak(xx, yy, xx+dx*5, yy+6+17*spellRand(a+2), 1.8+3*spellRand(a+4), c, fxFade(u)*h, 0, 0, .83)
	}
}
