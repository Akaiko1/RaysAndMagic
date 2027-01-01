package game

import (
	"math"

	"ugataima/internal/monster"
)

// These blows have already landed. No warning, sign or second hit.
const blowSeconds = .66

var huntInk = [3]int{255, 119, 18}

func (g *MMGame) castBlow(m *monster.Monster3D, program fieldProgram) *castImpact {
	v := g.castFrom(m, warningPaint{})
	v.frames = int64(g.framesForSeconds(blowSeconds))
	v.instant, v.source = program, m
	if program == waveCurtain {
		// Start at the drawn feet, finish at the reach about the true tile.
		v.dx, v.dy = m.X-v.x, m.Y-v.y
	}
	return v
}

// The last twist of Life Tap and the pack's reply share the hover mask.
func (r *Renderer) castGlow(m *monster.Monster3D) (life, answer float64) {
	for i := range r.game.castImpacts {
		v := &r.game.castImpacts[i]
		if v.recipient == m {
			t := v.age(r.game.frameCount)
			life = max(life, spellStep(.54, .71, t)*spellStep(.99, .73, t))
		}
		for j, a := range v.pack {
			if a == m {
				// Companions are already in order of distance.
				t := (v.age(r.game.frameCount) - .09 - .19*float64(j)/float64(len(v.pack))) / .58
				if t > 0 && t < 1 {
					answer = t
				}
				break
			}
		}
	}
	return
}

// Carry the swing and the call on a plane normal to the line of attack.
// U and the height above the foot are both in tiles. The call starts
// just above the centre of the drawn body, even for a flying caster.
func (r *Renderer) collectBlow(v *castImpact, ts, reach, t float64) {
	if v.instant == waveCurtain {
		r.collectShockwave(v, ts, reach, t)
		return
	}
	dist := math.Hypot(v.dx, v.dy)
	if dist < .01*ts {
		return
	}
	ink := [3]int{188, 223, 249}
	k := (.18 + .47*spellStep(-.1, .72, t)) * max(.0, 1.-.32*ts/dist)
	width, centre := .94, eyeHeightTiles
	if v.instant == huntCurtain {
		ink = huntInk
		k = (.055 + .43*spellStep(.0, .75, t)) * max(.0, 1.-.39*ts/dist)
		a := visualAnchorFor(v.source)
		centre += (.09*a.sizeTiles - r.game.bodyDrop(a, v.x, v.y)/ts) * (1 - k)
		width = .24 + .96*spellStep(-.17, .81, t)
	}
	x, y := v.along(k)
	ax, ay := -v.dy*width*ts/dist, v.dx*width*ts/dist
	rise := max(1.14, centre+width*.62)
	if e := r.collectAuraSegmentUV(x-ax, y-ay, x+ax, y+ay, -width, width, ts, rise/eyeHeightTiles, 0, 1+t, reach, ink); e != nil {
		e.program, e.coverageBlend = v.instant, true
		e.axis = centre
	}
}

// The front itself carries the dirt, chips and dust in one curtain. Each
// section stops on the same delivery line as the blow, including scenery
// between the troll and a visible floor behind a corner.
var waveRim = ringCorners(1, 48)

func (r *Renderer) collectShockwave(v *castImpact, ts, reach, t float64) {
	run := min(1., .055+t*(1.49-.51*t))
	radius := run * v.power * ts
	x, y := v.along(run)
	clear := r.game.clearFrom(v.along(1))
	const height = .48
	ink := [3]int{207, 146, 75}
	point := func(i int) (float64, float64, float64, bool) {
		dir := waveRim[i]
		px, py := x+radius*dir[0], y+radius*dir[1]
		// The eye can cross the front. Measure the angle at the bank,
		// so only the grazing sides fall away as the middle draws near.
		dx, dy := r.game.camera.X-px, r.game.camera.Y-py
		dist := max(auraMinDepth, math.Hypot(dx, dy))
		facing := (dx*dir[0] + dy*dir[1]) / dist
		// The near bank rises past the panel. Let a wider shoulder
		// crumble there, before the top runs out of projected width.
		facing *= 1 - .26*spellStep(2*ts, ts, dist)
		return px, py, facing, clear(px, py)
	}
	firstX, firstY, firstFacing, firstOpen := point(0)
	x0, y0, facing, open := firstX, firstY, firstFacing, firstOpen
	for i := 1; i <= len(waveRim); i++ {
		x1, y1, nextFacing, next := firstX, firstY, firstFacing, firstOpen
		if i < len(waveRim) {
			x1, y1, nextFacing, next = point(i)
		}
		if open && next {
			u0, u1 := float64(i-1)/float64(len(waveRim)), float64(i)/float64(len(waveRim))
			e := r.collectAuraSegmentUV(x0, y0, x1, y1, u0, u1, ts, height/eyeHeightTiles, 0, 1+t, reach, ink)
			if e != nil {
				e.program, e.coverageBlend = waveCurtain, true
				e.taperRim(u0, u1-u0, facing, nextFacing)
			}
		}
		x0, y0, facing, open = x1, y1, nextFacing, next
	}
}
