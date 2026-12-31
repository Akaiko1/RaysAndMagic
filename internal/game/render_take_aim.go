package game

import (
	"math"

	"ugataima/internal/mathutil"
)

const sightArrival = .112 // share of the release, also when the floor sight closes
const sprayTracer = 16

// The sight goes to the floor, even when the eye is over its centre.
// Project the two ends separately. A vertical curtain would have no width
// at all when looking straight up the line of fire.
func (r *Renderer) collectSightLine(sprites []UnifiedSpriteRenderData, v *castImpact, ts, reach float64) []UnifiedSpriteRenderData {
	g, p := r.game, v.shot
	t := v.age(g.frameCount)
	if !visualPlays(t) || t > sightArrival+.43 || p.aimDistance == 0 {
		return sprites
	}
	from, _ := g.facetGround(p.x+p.startX, p.y+p.startY)
	from[1] = p.eyeDrop(g, p.x, p.y) / ts
	to, _ := g.facetGround(v.x, v.y)
	to[1] -= .045
	dx, dz := to[0]-from[0], to[2]-from[2]
	dist := math.Hypot(dx, dz)
	if dist < .001 {
		return sprites
	}
	near, far := auraMinDepth/ts, reach/ts
	scale := max(.74, float64(g.worldHeight())/720)
	ink := fxRGB(v.ink)
	put := func(x, y, d float64, q sprayPoint) {
		pad := q.w + q.h
		if q.a < .004 || x < -pad || x > float64(g.worldWidth())+pad || y < -pad || y > float64(g.worldHeight())+pad {
			return
		}
		q.c = ink
		sprites = append(sprites, spraySprite(len(r.impacts.points), x, y, d*ts, 1))
		r.impacts.points = append(r.impacts.points, q)
	}
	// The screen scales of the two axes can differ in the classic view.
	slope := g.viewFocal() * 2 * g.cameraBasis().halfFovTan / float64(g.worldWidth())
	const trail = 1.05
	head := t / sightArrival
	if head < 1+trail {
		// Clip the run in depth before projecting. Each successive piece
		// carries on at the exact brightness of the preceding cut.
		lo, hi := max(0., head-trail), min(1., head)
		if dz != 0 {
			a, b := (near-from[2])/dz, (far-from[2])/dz
			lo, hi = max(lo, min(a, b)), min(hi, max(a, b))
		} else if from[2] < near || from[2] > far {
			hi = -1
		}
		spot := func(u float64) (x, y, d float64) {
			d = from[2] + u*dz
			x, y = g.cameraPoint(from[0]+u*dx, mathutil.Lerp(from[1], to[1], u), d)
			return
		}
		if hi > lo {
			n := max(1, int(math.Ceil(math.Abs(dz)*(hi-lo)/.22)))
			gain := func(u float64) float64 { return spellStep(trail, .13, head-u) }
			x, y, d := spot(lo)
			h := gain(lo)
			for i := 1; i <= n; i++ {
				u := mathutil.Lerp(lo, hi, float64(i)/float64(n))
				xx, yy, z := spot(u)
				f := gain(u)
				put((x+xx)*.5, (y+yy)*.5, 2*d*z/(d+z), sprayPoint{k: fxSpray, w: .5 * math.Hypot(xx-x, yy-y), h: 10 * scale,
					angle: math.Atan2(yy-y, xx-x), a: 1, t: h, seed: f, shape: sprayTracer})
				x, y, d, h = xx, yy, z, f
			}
		}
		// Two swept barbs open on the approaching point. They keep the
		// direction legible even during the foreshortened first frames.
		u := min(head, 1.)
		if d := from[2] + u*dz; d >= near && d <= far && head < 1.38 {
			x, y, _ := spot(u)
			angle := math.Atan2(slope*(to[1]*from[2]-from[1]*to[2]), to[0]*from[2]-from[0]*to[2])
			size := scale * min(42., 10.+25./d)
			a := spellStep(1.38, 1., head)
			put(x, y, d, sprayPoint{k: fxGlint, w: size, h: size, angle: angle, a: a, shape: .44})
			for _, side := range [...]float64{-1, 1} {
				tilt := angle + side*.57
				s, c := math.Sincos(tilt)
				put(x-c*size*.48, y-s*size*.48, d, sprayPoint{k: fxThread, w: size * .58, h: scale * 4.6, angle: tilt, a: .93 * a})
			}
		}
	}
	// A low skip along the line of the shot. Each splinter has its
	// own depth and a short streak tangent to its projected arc.
	if t >= sightArrival {
		for i := range 19 {
			s := fxRand(i)
			f := (t - sightArrival) / (.14 + .29*s)
			if f >= 1 {
				continue
			}
			out, side := .19+.53*fxRand(i+27), .44*(fxRand(i+61)-.5)
			vx, vz := (out*dx-side*dz)/dist, (out*dz+side*dx)/dist
			d := to[2] + f*vz
			if d < near || d > far {
				continue
			}
			up := .18 + .97*s*s
			l, h := to[0]+f*vx, to[1]-up*f*(1-f)
			x, y := g.cameraPoint(l, h, d)
			angle := math.Atan2(slope*(up*(2*f-1)*d-h*vz), vx*d-l*vz)
			put(x, y, d, sprayPoint{k: fxThread, w: scale * (3. + 9*s) * (1. - .71*f), h: scale * 3.2,
				angle: angle, a: spellStep(1., .36, f)})
		}
	}
	return sprites
}
