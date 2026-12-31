package game

import (
	"math"
	"slices"

	"ugataima/internal/graphics"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
)

var (
	tallyBronze = [3]int{188, 113, 67}
	tallyBrass  = [3]int{248, 177, 88}
	tallyWorn   = [3]int{150, 99, 47} // the legs' brass where the art does not reach
	tallyEdge   = [3]int{255, 206, 124}
	tallyRust   = [3]int{177, 70, 26}
	tallyIron   = [3]int{85, 51, 43}
	tallyDark   = [3]int{48, 26, 26}
)

type bellPt = worldModelPoint

func bellLevel(z float64) mount { return level(bellPt{z: z}, math.Pi/2) }

func ringPt(r, a, z float64) bellPt { return bellPt{r * math.Cos(a), r * math.Sin(a), z} }

// tallyProfile turns the skirt and the waist from the edge of the cast bell:
// radius and height, from below.
var tallyProfile = [][2]float64{{0, .423}, {.297, .423}, {.271, .452}, {.245, .484}, {.222, .514}, {.199, .561}, {.186, .61}, {.174, .675}, {.17, .70}, {.164, .741}, {.152, .769}, {.135, .787}, {.106, .80}, {0, .8}}

const tallySectors = 48

// tallySkin is the point straight behind p just inside the waist, whose far
// build has half the sectors and flatter faces.
func tallySkin(p bellPt) bellPt {
	i := 2
	for tallyProfile[i][1] < p.z {
		i++
	}
	low, high := tallyProfile[i-1], tallyProfile[i]
	r := mathutil.Lerp(low[0], high[0], (p.z-low[1])/(high[1]-low[1]))*math.Cos(2*math.Pi/tallySectors) - .002
	return bellPt{math.Sqrt(r*r - p.y*p.y), p.y, p.z}
}

// A flared bronze shell. Its inside returns from the rounded lip up to
// the soundbow, dark against the clapper.
func (b *worldModelBuilder) tallyBody() {
	const sectors = tallySectors
	n := fullOr(b, sectors, sectors/2)
	from := len(b.triangles)
	b.alike(func() { b.turned(bellLevel(0), tallyProfile, n, [3]int{255, 255, 255}, fitBell) })
	for i := range b.triangles[from:] {
		f := &b.triangles[from+i]
		if f.buried {
			continue
		}
		if math.Abs(f.normal.z) > .9999 {
			f.fit.look = fitBellMetal
			f.rgb = tallyIron
			if f.normal.z < 0 {
				f.rgb = tallyDark
			}
			continue
		}
		for j, p := range f.points {
			f.uv[j] = [2]float64{f.uv[j][0] * math.Pi, p.z}
		}
	}
	path := [][2]float64{{.264, .423}, {.308, .338}, {.313, .331}, {.337, .331}, {.338, .341}, {.330, .356}, {.313, .392}, {.297, .423}}
	done := b.partsTo(sectors * (len(path) - 1))
	for i := range n {
		a := 2*math.Pi*float64(i)/float64(n) - math.Pi
		d := a + 2*math.Pi/float64(n)
		for j := 0; j+1 < len(path); j++ {
			b.nextPart()
			x, y := path[j], path[j+1]
			p := []bellPt{ringPt(x[0], a, x[1]), ringPt(x[0], d, x[1]), ringPt(y[0], d, y[1]), ringPt(y[0], a, y[1])}
			if j < 3 {
				col := tallyIron
				if j == 2 {
					col = tallyBrass
				}
				b.flat(p, nil, col, fitBellMetal)
			} else {
				b.fitted(p, [][2]float64{{a, x[1]}, {d, x[1]}, {d, y[1]}, {a, y[1]}}, nil, [2]float64{1, 1}, [3]int{255, 255, 255}, fitBell)
			}
		}
	}
	done()
	b.tallyNose()
}

func (b *worldModelBuilder) tallyNose() {
	nose := facing(bellPt{.193, 0, .581}, 0).tip(.33)
	a := nose.point(-.054, -.060, .001)
	c := nose.point(.054, -.060, .001)
	p := nose.point(0, -.043, .062)
	q := nose.point(0, .075, .003)
	b.nextPart()
	b.fitted([]bellPt{a, p, q}, [][2]float64{{286, 236}, {255, 229}, {256, 178}}, nil, [2]float64{1, 1}, tallyBrass, fitBellPaint)
	b.fitted([]bellPt{p, c, q}, [][2]float64{{255, 229}, {227, 236}, {256, 178}}, nil, [2]float64{1, 1}, tallyBrass, fitBellPaint)
	b.fitted([]bellPt{a, c, p}, [][2]float64{{286, 236}, {227, 236}, {255, 229}}, nil, [2]float64{1, 1}, tallyIron, fitBellPaint)
	b.bury(c, a, q)
	// The waist curves away behind its flat back: close the gap at the sides.
	for _, corner := range []bellPt{a, c} {
		at := func(t float64) bellPt { return corner.along(q.minus(corner), t) }
		side := []bellPt{corner, at(.8), tallySkin(at(.4)), tallySkin(corner)}
		if corner.y > 0 {
			slices.Reverse(side)
		}
		b.nextPart()
		b.flat(side, nil, tallyIron, fitBellMetal)
	}
}

func (b *worldModelBuilder) tallyBeam() {
	wood := [3]int{182, 92, 39}
	for _, sign := range []float64{-1, 1} {
		cheek := facing(bellPt{-.039, sign * .063, .819}, 0)
		b.brick(cheek, .045, .099, .078, .011, tallyIron, fitBellMetal)
	}
	beam := facing(bellPt{-.058, 0, .875}, 0)
	b.brick(beam, .662, .118, .116, .009, wood, fitPlank)
	for _, sign := range []float64{-1, 1} {
		for j := range 4 {
			h := -.058 + float64(j)*.029
			p := [][2]float64{{.33 * sign, h}, {(.366 + .021*math.Cos(4*float64(j)+sign)) * sign, h}, {(.397 + .018*math.Sin(2*float64(j)+sign)) * sign, h + .029}, {.33 * sign, h + .029}}
			if sign < 0 {
				slices.Reverse(p)
			}
			b.cutPlate(beam.move(.0, 0, .004), p, plateCut{thick: .108, bevel: .002}, shadeRGB(wood, 1-.04*float64(j)), fitPlank, fitSawn)
		}
	}
	for _, sign := range []float64{-1, 0, 1} {
		band := beam.move(.214*sign, 0, -.012)
		height := .156
		if sign == 0 {
			height = .201
		}
		b.brick(band, .083, height, .140, .013, tallyBronze, fitBellMetal)

		b.nut(band.back(), .018, .009, tallyBrass)
	}
}

func (b *worldModelBuilder) tallyChain(p bellPt, sign float64) {
	for i := range 5 {
		path := make([]bellPt, 8)
		link := facing(p, sign*(.35+math.Pi/2*float64(i%2))).move(0, -.040*float64(i), 0)
		for j := range path {
			a := 2 * math.Pi * float64(j) / float64(len(path))
			path[j] = link.point(.022*math.Cos(a), .033*math.Sin(a), 0)
		}
		b.sweep(path, func(float64) float64 { return .010 }, fullOr(b, 5, 3), tallyBronze, fitBellMetal, true)
	}
}

func (b *worldModelBuilder) tallyClapper() {
	b.turned(bellLevel(0), [][2]float64{{0, .177}, {.036, .186}, {.056, .206}, {.064, .239}, {.052, .273}, {.028, .293}, {.023, .303}, {.022, .589}, {0, .594}}, fullOr(b, 22, 10), tallyRust, fitBellMetal)
	b.turned(bellLevel(.297), [][2]float64{{.024, 0}, {.03, .003}, {.03, .02}, {.022, .024}}, 10, tallyBrass, fitBellMetal)
}

// The pivoted escapements live below the lip. A rod has no ends of its own:
// they lie well inside the axles and flush with the ankle's sleeve.
func (b *worldModelBuilder) tallyLeg(mx, my float64) {
	n := fullOr(b, 9, 6)
	hip := bellPt{mx * .140, my * .177, .355}
	knee := bellPt{mx * .189, my * .239, .217}
	heel := bellPt{mx * .197, my * .25, .077}
	// The strut into the shell is closed: a falling shell bares its top.
	b.drum(level(hip, 0), .027, .103, .004, n, tallyIron, fitBellMetal)
	b.rod(hip, knee, .033, n, tallyBrass, fitBellMetal)
	way, side, up := knee.minus(heel).axes()
	shin := mount{heel, side, up, way}
	const sleeve = .12
	b.rod(shin.point(0, 0, sleeve), knee, .031, n, tallyBrass, fitBellMetal)
	b.turned(shin, [][2]float64{{.04, 0}, {.032, .046}, {.03, .092}, {.039, sleeve}, {.027, sleeve}}, n, tallyBrass, fitBellMetal)
	const teeth = 10
	for i, axle := range []struct {
		at             bellPt
		r, reach, boss float64
		sides          int
	}{{hip, .045, .04, .022, n}, {knee, .052, .04, .025, fullOr(b, teeth, 6)}, {heel, .027, .046, .016, n}} {
		// The knee turns a flat to every tooth.
		m := facing(axle.at, math.Atan2(my*.32, mx)).spin(math.Pi / float64(axle.sides))
		r, reach := axle.r, axle.reach
		b.turned(m, [][2]float64{{0, -reach}, {r, -reach}, {r, reach - .007}, {r - .007, reach}, {0, reach}}, axle.sides, tallyBrass, fitBellMetal)
		b.drum(m.move(0, 0, reach), axle.boss, .012, .004, 10, tallyEdge, fitBellMetal)
		if i == 1 {
			b.upClose(func() {
				const deep = .016
				flat := r * math.Cos(math.Pi/teeth)
				for j := range teeth {
					tooth := m.spin(2 * math.Pi * (float64(j) + .5) / teeth)
					b.brick(tooth.move(flat+deep/2, 0, -.026), deep, .020, .052, 0, tallyBrass, fitBellMetal)
				}
			})
		}
	}
	foot := level(bellPt{heel.x, heel.y, 0}, 0)
	b.turned(foot, [][2]float64{{0, 0}, {.083, 0}, {.087, .010}, {.079, .034}, {.061, .050}, {.043, .052}, {.036, .078}, {0, .078}}, n, tallyBrass, fitBellMetal)
	b.turned(foot, [][2]float64{{.086, .002}, {.09, .010}, {.084, .016}}, n, tallyIron, fitBellMetal)
}

// Contact is the start of the second cel of the existing attack.
const (
	tallyImpact     = 1.0 / graphics.SpriteSheetFrameCount
	tallyPulseSteps = 64
)

func tallyPulse(strike float64) uint8 {
	if strike < tallyImpact {
		return 0
	}
	return 1 + uint8(tallyPulseSteps*((strike-tallyImpact)/(1-tallyImpact)))
}

func (r *Renderer) tallyMotion(m *monster.Monster3D) modelMotion {
	a := modelMotion{yaw: m.ModelYaw, strike: r.monsterStrikeProgress(m)}
	if r.game.monsterActionHeld(m, r.game.turnBasedMode) {
		return a
	}
	a.sway = 2 * math.Pi * math.Mod(r.monsterFXClock(m), 1)
	if elapsed, walking := r.monsterWalkElapsed(m); walking {
		cycle := int64(r.monsterWalkTicksPerFrame() * graphics.SpriteSheetFrameCount)
		if !r.game.turnBasedMode || elapsed < cycle {
			a.stride = float64(elapsed%cycle) / float64(cycle)
		}
	}
	return a
}

type bellPose struct {
	root, body                 propTransform
	step, swing, sway, wreck   float64
	raise, slam, clapper, ring float64
}

func bellRoll(p bellPt, a float64) propTransform {
	s, c := math.Sincos(a)
	return turnAbout(propRoll(c, s), p)
}

func bellPitch(p bellPt, a float64) propTransform {
	s, c := math.Sincos(a)
	return turnAbout(propPitch(c, s), p)
}

// The feet alternate in diagonal pairs. The shell rocks on the legs;
// the clapper and chain roots move with the shell, not the feet.
func bellAt(a modelMotion) bellPose {
	q := bellPose{wreck: a.wreck, sway: math.Sin(a.sway)}
	q.root = propTransform{turn: propTurn(math.Cos(a.yaw), math.Sin(a.yaw)), scale: 1}.then(a.stand())
	q.step, q.swing = math.Sincos(2 * math.Pi * a.stride)
	q.swing *= math.Sin(math.Pi * a.stride)
	p := a.strike
	q.raise = mathutil.SmoothStep(p/.10) * (1 - mathutil.SmoothStep((p-.10)/(tallyImpact-.10)))
	q.slam = mathutil.SmoothStep((p-.12)/(tallyImpact-.12)) * (1 - mathutil.SmoothStep((p-tallyImpact)/.26))
	q.ring = max(0, (p-tallyImpact)/(1-tallyImpact))
	q.clapper = .105*q.sway*(1-q.raise)*(1-q.slam) + .21*q.step - .17*q.raise + .39*q.slam
	if q.ring > 0 {
		q.clapper = .39*math.Cos(10*q.ring)*math.Exp(-2.7*q.ring)*(1-q.ring) + .105*q.sway*mathutil.SmoothStep(q.ring)
	}
	center := bellPt{z: .38}
	pitch := -.145 - .16*q.raise - .018*q.slam + .04*q.step*q.swing
	local := bellPitch(center, pitch).then(bellRoll(center, .045*q.step+.022*q.sway+1.36*a.wreck))
	local.shift.z += .011*q.sway + .062*q.raise - .020*q.slam + .024*math.Abs(q.step) - .05*a.wreck
	local.shift.x += .048*q.slam - .035*q.raise
	q.body = local.then(q.root)
	return q
}

func buildOldTally(coarse bool) *propModel {
	b := &worldModelBuilder{coarse: coarse}
	m := &propModel{height: 1.018, layered: true, apart: true, housing: true}
	b.contactShadow(0, 0, .483, .485, .64)
	m.base = slices.Clone(b.triangles)
	b.triangles = nil
	take := func(p bellPt, act func(bellPose) propTransform) {
		m.parts = append(m.parts, propPart{pivot: p, faces: slices.Clone(b.triangles), aimed: func(a modelMotion) (propTransform, bool) { return act(bellAt(a)), true }})
		b.triangles = b.triangles[:0]
	}
	for _, sx := range []float64{-1, 1} {
		for _, sy := range []float64{-1, 1} {
			b.tallyLeg(sx, sy)
			for i := range b.triangles {
				f := &b.triangles[i]
				if f.buried || f.rgb == tallyIron || f.center.z > .38 {
					continue
				}
				if f.normal.x*sx < .30 {
					f.rgb = tallyWorn
					continue
				}
				f.fit.look = fitBellPaint
				for j, p := range f.points {
					u := (p.z - .217) / .138
					x := p.y*sy - .239 + .054*max(0, u) - .011*max(0, -u)
					f.uv[j] = [2]float64{256. - sy*(128.-16.*max(0, u)+4.*max(0, -u)+x*474.), 398. - p.z*492. + .217*492.}
				}
			}
			anchor := bellPt{.16 * sx, .19 * sy, .35}
			take(anchor, func(q bellPose) propTransform {
				front := (sx + 1) / 2
				lift := math.Max(0, sx*sy*q.step)
				pitch := .17*sx*sy*q.swing - .29*front*q.raise
				x := bellPitch(anchor, pitch)
				x.shift.z += .072*lift + .119*front*q.raise
				return x.then(bellPitch(bellPt{.197 * sx, .25 * sy, 0}, -.94*sx*q.wreck)).then(q.root)
			})
		}
	}
	b.tallyClapper()
	for i := range b.triangles {
		f := &b.triangles[i]
		if f.buried {
			continue
		}
		f.fit.look = fitBellPaint
		for j, p := range f.points {
			f.uv[j] = [2]float64{256. - p.y*438., max(330, 366.-(p.z-.239)*454.)}
		}
	}
	pivot := bellPt{0, 0, .595}
	take(pivot, func(q bellPose) propTransform {
		return bellRoll(pivot, q.clapper).then(bellPitch(pivot, -q.slam*.68)).then(q.body)
	})
	for _, sy := range []float64{-1, 1} {
		p := bellPt{0, .288 * sy, .805}
		b.tallyChain(p, sy)
		take(p, func(q bellPose) propTransform {
			pitch := .22*q.step + .20*q.raise - .25*q.slam
			angle := .085*q.sway + sy*(.21*q.raise+.55*math.Sin(9*q.ring)*math.Exp(-2*q.ring)*(1-q.ring))
			return bellPitch(p, pitch).then(bellRoll(p, angle)).then(q.body)
		})
	}
	// The housing comes last: its tree clips the legs, tongue and chains.
	b.tallyBody()

	from := len(b.triangles)
	b.tallyBeam()
	for i := range b.triangles[from:] {
		f := &b.triangles[from+i]
		if f.buried || f.normal.x < .63 {
			continue
		}
		f.fit.look = fitBellPaint
		for j, p := range f.points {
			f.uv[j] = [2]float64{256. - p.y*486, 82. - (p.z-.875)*461}
		}
	}
	take(bellPt{0, 0, .57}, func(q bellPose) propTransform { return q.body })
	return m
}
