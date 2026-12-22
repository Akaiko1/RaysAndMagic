package game

import (
	"cmp"
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// Rock, granite petals and the gem use the same camera-space facets as ice.
// Local Z is the growth (or flight) axis, with a right-handed cross section.
type earthShape struct {
	center, axis, right      [3]float64
	length, width, thickness float64
	spin, seed, alpha        float64
	color                    int
	profile                  [][3]float64
	ink                      magicInk
}

var (
	rockCuts  = [][3]float64{{-.98, 0, 0}, {-.62, .73, .12}, {.09, 1, .33}, {.65, .69, .09}, {1.16, 0, 0}}
	chipCuts  = [][3]float64{{-.9, 0, 0}, {-.26, .84, .2}, {.37, .67, .53}, {1.12, 0, 0}}
	petalCuts = [][3]float64{{0, 0, 0}, {.19, .64, 0}, {.52, 1, .11}, {.78, .68, .18}, {1, 0, .22}}
	jewelCuts = [][3]float64{{0, 0, 0}, {.29, .93, 0}, {.62, 1, .05}, {.81, .71, .14}, {1, 0, .17}}
)

func (p *earthShape) depth() float64 {
	return p.center[2] + .5*(p.profile[0][0]+p.profile[len(p.profile)-1][0])*p.length*p.axis[2]
}

// earthShapes draws the pieces far to near. Loose ones meet the walls each at
// its own depth, the pieces of one body at the body's.
func (b *magicBatch) earthShapes(parts []earthShape, loose bool, project func([3]float64) (float64, float64)) {
	slices.SortStableFunc(parts, func(a, c earthShape) int { return cmp.Compare(c.depth(), a.depth()) })
	for i := range parts {
		p := &parts[i]
		if loose {
			b.depth = p.center[2] * b.game.config.GetTileSize()
		}
		axis, right := p.axis, p.right
		side := cross3(axis, right)
		for j := range axis {
			axis[j] *= p.length
			right[j] *= p.width
			side[j] *= p.thickness
		}
		b.facetedSolid(p.center, axis, right, side, p.profile, p.spin, p.alpha, p.seed, project, p.ink, p.color)
	}
}

func stoneChip(center [3]float64, size, spin, seed, alpha float64, color int) earthShape {
	sn, cs := math.Sincos(spin)
	axis, right, _ := axisFrame([3]float64{cs, sn, .77 * math.Cos(spin*1.27+seed)})
	return earthShape{center, axis, right, size * 1.18, size * .72, size * .86, spin * .77, seed, alpha, color, chipCuts, fxGranite}
}

func (b *magicBatch) earthFlight(p *boltPose, kind, color int, clock float64) {
	r := p.radius
	if kind == spellStoneBud {
		// The pointed end faces back along the arc, exposing the jewel.
		up := p.axis
		base := p.base
		for i := range up {
			base[i] += .76 * r * up[i]
			up[i] = -up[i]
		}
		b.stoneFlower(base, up, p.level, r, clock*2.62, .29, 1, color, p.project)
		return
	}
	spin := clock * 3
	axis, right := p.axis, p.level
	sn, cs := math.Sincos(spin * 1.26)
	for i := range axis {
		axis[i], right[i] = cs*p.axis[i]+sn*p.level[i], cs*p.level[i]-sn*p.axis[i]
	}
	var parts [8]earthShape
	parts[0] = earthShape{p.base, axis, right, .94 * r, .93 * r, .85 * r, spin, 5, 1, color, rockCuts, fxGranite}
	orbit := func(phase float64) (along, level, down float64) {
		sn, cs := math.Sincos(phase)
		return -.49 + .62*sn, cs * .89, sn * .82
	}
	for i := 1; i < len(parts); i++ {
		seed := float64(i)
		phase := seed*2.4 - clock*5
		along, level, down := orbit(phase)
		center := p.point(along, level, down)
		// A brief dust wake follows each chip along its orbit.
		x, y := p.project(center)
		_, level, down = orbit(phase + .22)
		tx, ty, w := p.at(along-.52, level, down)
		b.line(fxThread, tx, ty, x, y, .031*w, 0xffaa48, .29, 0, seed)
		parts[i] = stoneChip(center, r*(.108+.118*fxRand(i)), spin+seed*5, seed, 1, color)
	}
	b.earthShapes(parts[:], false, p.project)
}

// A bud unfolds in two staggered whorls. The thick roots stay in the
// socket as the tips sweep away from the central crystal.
func (b *magicBatch) stoneFlower(base, up, right [3]float64, size, roll, open, fade float64, tint int, project func([3]float64) (float64, float64)) {
	const count = 8
	var parts [2*count + 1]earthShape
	side := cross3(up, right)
	for i := 0; i < 2*count; i++ {
		outer := i >= count
		a := roll + mathutil.RingAngle(i, count)
		tilt, length, spread := .41+.41*open, 1.62, .35
		if outer {
			a += math.Pi / count
			tilt, length, spread = .66+.54*open, 1.19, .41
		}
		seed := fxRand(19 + i)
		lift, out := math.Cos(tilt), math.Sin(tilt)
		sn, cs := math.Sincos(a)
		var axis, tangent, root [3]float64
		for k := range axis {
			radial := right[k]*cs + side[k]*sn
			axis[k] = up[k]*lift + radial*out
			tangent[k] = side[k]*cs - right[k]*sn
			root[k] = base[k] + size*(.13*radial+.045*up[k])
		}
		l := size * length * (.88 + .21*seed)
		parts[i] = earthShape{root, axis, tangent, l, size * spread, size * .22, .26 + seed*.4, seed * 13, fade, 0xb39774, petalCuts, fxGranite}
	}
	parts[len(parts)-1] = earthShape{base, up, right, size * 1.73, size * .55, size * .55, roll, 7, fade, tint, jewelCuts, fxJade}
	b.earthShapes(parts[:], false, project)
}

// facetGround is where faceted solids stand at a map point: that point of the
// floor and the map's east as the camera sees them, in tiles.
func (g *MMGame) facetGround(x, y float64) (foot, east [3]float64) {
	basis, ts := g.cameraBasis(), g.config.GetTileSize()
	right, ahead := basis.toCamera(x-g.camera.X, y-g.camera.Y)
	return [3]float64{right / ts, eyeHeightTiles, ahead / ts}, [3]float64{-basis.dirY, 0, basis.dirX}
}

// cameraSpot is cameraPoint of a facet's camera-space point.
func (g *MMGame) cameraSpot(p [3]float64) (x, y float64) { return g.cameraPoint(p[0], p[1], p[2]) }

func (b *magicBatch) blossom(v zoneVisual, x, y, s, u float64) {
	b.local(x, y, s/192)
	open := spellStep(.067, .51, u)
	fade := spellStep(1.81, 1.06, u)
	size := .43 * spellStep(0, .28, u) * fade
	if size > .002 {
		b.haze(0, -143*size, 222*size, magicJade, .61*fade)
		foot, east := b.game.facetGround(v.x, v.y)
		b.stoneFlower(foot, [3]float64{0, -1, 0}, east, size, .19, open, fade, magicJade, b.game.cameraSpot)
		b.spark(-21*size, -258*size, 36*size, 0xcbffce, fade, .3+u)
		for i := range 12 {
			t := float64(i)
			q := fxSaturate((u - .12 - .024*t) / (.7 + .42*fxRand(i)))
			b.spark((130+102*fxRand(i+17))*math.Cos(t*2.4)*size, -size*(90+q*256), size*(7+15*fxRand(i+4)), 0x99ffa6, fxFade(q)*fade, t+.6*u)
		}
	}
	b.earthBurst(x, y, s, 0, u/1.34, 0xb38455)
	b.blast(0, -.15*66, u, 134, 0xb0f760, 38)
}

// Chips follow separate ballistic paths in tile space. Perspective and
// angular velocity change their apparent size without a screen-space orbit.
func (b *magicBatch) earthBurst(x, y, s, floor, t float64, color int) {
	if t <= 0 || t >= 1.1 {
		return
	}
	g := b.game
	away := g.viewFocal() / s
	base := g.boltPoint(x, y, away)
	var chips [42]earthShape
	n := 0
	for i := range chips {
		seed := float64(i)
		q := t - .084*fxRand(i+22)
		if q <= 0 {
			continue
		}
		sn, cs := math.Sincos(spellAngle(seed))
		// Keep the ejection directions fixed in the world during turns.
		cs, sn = g.cameraBasis().toCamera(cs, sn)
		speed := .41 + 1.48*fxRand(i+1)
		lift := q * (.57 + 2.63*fxRand(11*i) - 3.49*q)
		z := base[2] + q*sn*speed
		if lift < -floor || z < .16 {
			continue
		}
		center := [3]float64{base[0] + q*cs*speed, base[1] - lift, z}
		radius := .018 + .082*math.Pow(fxRand(i+19), 2)
		alpha := spellFade(q, .105) * spellStep(-floor, .064-floor, lift)
		chips[n] = stoneChip(center, radius, seed+q*(4+8*fxRand(i+8)), seed, alpha, color)
		n++
	}
	pose := boltPose{game: g}
	depth, left, right := b.depth, b.surfaceL, b.surfaceR
	b.surfaceL, b.surfaceR = 0, 0 // chips leave the wall the bolt met
	b.earthShapes(chips[:n], true, pose.project)
	b.depth, b.surfaceL, b.surfaceR = depth, left, right
}
