package game

import (
	"math"

	"ugataima/internal/monster"
)

// The cord starts at the wound. Only the other end follows the caster.
func (g *MMGame) returnLife(m *monster.Monster3D) {
	x, y := g.partyPos()
	g.castOnSpot(warningPaint{}, x, y).recipient = m
}

var lifeInk = [3]int{96, 255, 184}

// One short pulse in the existing silhouette pass as the last twist sinks in.
func (r *Renderer) lifeGlow(m *monster.Monster3D) float64 {
	var glow float64
	for _, v := range r.game.castImpacts {
		if v.recipient == m {
			t := v.age(r.game.frameCount)
			glow = max(glow, spellStep(.54, .71, t)*spellStep(.99, .73, t))
		}
	}
	return glow
}

// lifeTether ties the caster to its bolt where the bolt is drawn.
func (r *Renderer) lifeTether(m *monster.Monster3D, shot projectileLaunch, x, y, ts, reach float64) {
	bx, by, _, _ := shot.renderMotion(r.game.combat, x, y, 0, 0)
	r.lifeCord(m, bx, by, shot.eyeDrop(r.game, x, y), ts, reach, -1)
}

// The cord's curtain stands this many eye heights tall.
const lifeCordRise = 1.58

// Bow the cord to one side of the bolt. A straight cord would disappear
// behind the shot when seen head on. U runs from the caster to the wound,
// which lies drop world units below the eye.
func (r *Renderer) lifeCord(m *monster.Monster3D, tx, ty, drop, ts, reach, age float64) {
	if m == nil || !m.IsAlive() || age >= .86 {
		return
	}
	x, y := r.monsterVisualPosition(m)
	dx, dy := tx-x, ty-y
	dist := math.Hypot(dx, dy)
	if dist < .035*ts {
		return
	}
	if age >= 0 {
		// Leave the last handspan clear of the eye.
		k := min(.39*ts/dist, .48)
		dx, dy = dx*(1-k), dy*(1-k)
	}
	height := func(d float64) float64 { return (1 - d/(eyeHeightTiles*ts)) / lifeCordRise }
	root := height(r.game.bodyDrop(visualAnchorFor(m), x, y))
	climb := height(drop) - root
	sway := min(.51, .77*ts/dist)
	x0, y0 := x, y
	const folds = 12
	for i := 1; i <= folds; i++ {
		u := float64(i) / folds
		bow := 4 * u * (1 - u) * sway
		x1, y1 := x+u*dx-bow*dy, y+u*dy+bow*dx
		if e := r.collectAuraSegmentUV(x0, y0, x1, y1, float64(i-1)/folds, u, ts, lifeCordRise, 0, 2+age, reach, lifeInk); e != nil {
			e.program, e.coverageBlend = lifeCurtain, true
			e.axis, e.axisStep = root, climb
		}
		x0, y0 = x1, y1
	}
}
