package game

import (
	"math"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// The striking edge is the origin of every encounter mesh. The ribbon samples
// that same point at earlier times, even on a hook or a reversing saw cut.
type strikePose struct {
	x, y               float64
	angle, pitch, roll float64
	scale              float64
}

type encounterSwing struct {
	swordSwing
	body meleeBody
}

// The edge accelerates into the contact tick, then carries through with
// continuous velocity. Negative travel is the approach. Zero is contact.
func (s encounterSwing) stroke(t float64) float64 {
	v := t/s.contact - 1
	if v < 0 {
		return v * (1 + .38*v)
	}
	return v / (1 + .57*v)
}

// Set the haft and the edge from the same rotation about the arm pivot.
// The working face (+Y in the mesh) leads the point along the tangent.
func pivotStrike(cx, cy, radius, angle, pitch, roll, scale float64) strikePose {
	sine, cosine := math.Sincos(angle)
	return strikePose{cx + radius*cosine, cy + radius*sine, angle, pitch, roll, scale}
}

func (s encounterSwing) pose(t float64) strikePose {
	u := s.travel(t)
	// Separate approach and withdrawal for attacks that stop on impact.
	in := mathutil.SmoothStep(t / s.contact)
	out := max(0, (t-s.contact)/(1-s.contact))
	switch s.body {
	case bodyWakefireBrand:
		x, y := (swordCurve{{-.38, -.414}, {-.28, -.268}, {.17, .084}, {.48, .008}}).point(u)
		return strikePose{x, y, -1.88 + 1.59*u, .19 + .50*math.Sin(math.Pi*u), -.74 + 1.75*u, .069}
	case bodyDaybreakKhopesh:
		// A low draw across the target. The silver belly leads to the right.
		v := s.stroke(t)
		return pivotStrike(-.054, .52, .71, -1.497+.486*v, .39-.11*v*v, -.12+.51*v, .069)
	case bodyShardSaw:
		// Pull the teeth back through the cut. Reversing the wrist with the
		// velocity would flip the entire blade between teeth.
		bite := mathutil.SmoothStep((u-.37)/.17) * (1 - mathutil.SmoothStep((u-.70)/.20))
		drag := u + .11*bite*math.Sin((u-.46)*math.Pi*6)
		return strikePose{.46 - .91*drag, -.205 + .071*drag + .047*math.Sin(math.Pi*u), -1.86 + .79*drag, .12 + .53*bite, -.67 + .93*drag, .068}
	case bodyTrollgateBreaker:
		// Over the left shoulder, down hard, hang in the dent and pry out.
		haul := mathutil.SmoothStep((out - .13) / .50)
		drop := in * in
		return strikePose{-.31 + .43*in - .23*haul, .066 - .425*(1-drop) - .21*haul, -1.08 + 1.34*in - .86*haul, .22 + .24*drop - .33*haul, -.61 + .74*in + .40*haul, .069}
	case bodyPendulumMaul:
		// A brass weight swings under the grip, then ticks back a little.
		tick := mathutil.SmoothStep((out - .37) / .26)
		a := 1.01*(1-in) - .94*mathutil.SmoothStep(out/.40) + .38*tick
		return strikePose{.385 * math.Sin(a), -.30 + .35*math.Cos(a), math.Pi/2 - a, .18 + .28*math.Cos(a), .79 * math.Sin(a), .067}
	case bodyLoadWedge:
		// Punch the jade wedge squarely in, then kick the wrist back.
		push := in * in
		kick := mathutil.SmoothStep((out - .05) / .22)
		lower := mathutil.SmoothStep((out - .22) / .42)
		return strikePose{-.39 + .41*push - .19*kick - .08*lower, -.21 + .13*push + .16*lower, -1.01 - .21*push + .34*kick + .43*lower, .17 + .25*push - .28*kick, -.8 - .38*push + .86*kick, .079 - .006*push}
	case bodyEmbalmersCrook:
		// Catch the far side, roll the blue hook over and draw it inward.
		snag := mathutil.SmoothStep(out / .29)
		pull := mathutil.SmoothStep((out - .21) / .43)
		return strikePose{.31 - .37*in - .13*snag + .44*pull, -.22 + .13*in - .15*snag + .24*pull, -2.31 - .42*in + 1.08*snag + .71*pull, .27 + .39*in - .55*pull, -.36 + .98*snag - .91*pull, .064 + .004*pull}
	case bodySurveyorsSquare:
		// Drop the jade bit in a single overhead chop.
		v := s.stroke(t)
		return pivotStrike(-.495, .251, .61, -.76+.463*v, .24+.075*v, -.19+.26*v, .067)
	case bodyDrownedBoatswainsGaff:
		// Drive the shaft lengthwise, then haul with the barbed side.
		twist := mathutil.SmoothStep(out / .22)
		drag := mathutil.SmoothStep((out - .12) / .46)
		return strikePose{.19 - .28*in - .07*twist + .49*drag, .10 - .19*in - .054*twist + .25*drag, -2.43 + .58*in - .82*drag, .39 + .39*in - .52*drag, -.74 + 1.84*twist - .72*drag, .064 - .004*in + .011*drag}
	case bodyFordKnife:
		// One short rising cut from the left, with the flint held obliquely.
		v := s.stroke(t)
		return pivotStrike(.286, .374, .68, -2.081+.31*v, .26-.089*v, .54-.62*v, .052)
	case bodyFurnaceTooth:
		// One deep puncture. Twist while buried before breaking free.
		twist := mathutil.SmoothStep((out - .031) / .21)
		back := mathutil.SmoothStep((out - .23) / .29)
		return strikePose{.14 - .15*in + .26*back, -.02 - .181*in + .142*back, -2.41 + .65*in - .83*back, .23 + .52*in - .56*back, -.87 + 1.61*twist - .54*back, .052}
	case bodyLastAmen:
		// Thrust from the right hip. Drive the guard behind the point, then
		// withdraw along the blade axis while the hand fades out of view.
		const angle = -2.10
		reach := in*in - .84*mathutil.SmoothStep((out-.21)/.49)
		return pivotStrike(.148, .080, .272*reach, angle, .34+.52*reach, -.43+.38*reach, .059-.008*reach)
	}
	panic("missing encounter strike")
}

type strikeTrail struct {
	material      int
	width, memory float64
	core          [3]int
}

func (s encounterSwing) trail() strikeTrail {
	switch s.body {
	case bodyWakefireBrand:
		return strikeTrail{weaponHeat, .051, .36, [3]int{255, 186, 48}}
	case bodyDaybreakKhopesh:
		return strikeTrail{weaponMetal, .035, .25, [3]int{255, 255, 244}}
	case bodyShardSaw:
		return strikeTrail{weaponStone, .027, .16, [3]int{240, 149, 85}}
	case bodyTrollgateBreaker:
		return strikeTrail{weaponStone, .055, .13, [3]int{167, 136, 83}}
	case bodyPendulumMaul:
		return strikeTrail{weaponMetal, .031, .23, [3]int{255, 235, 139}}
	case bodyLoadWedge:
		return strikeTrail{weaponStone, .044, .08, [3]int{123, 235, 180}}
	case bodyEmbalmersCrook:
		return strikeTrail{weaponMetal, .018, .15, [3]int{80, 153, 255}}
	case bodySurveyorsSquare:
		return strikeTrail{weaponMetal, .032, .17, [3]int{183, 255, 211}}
	case bodyDrownedBoatswainsGaff:
		return strikeTrail{weaponLiquid, .028, .16, [3]int{158, 220, 228}}
	case bodyFordKnife:
		return strikeTrail{weaponStone, .022, .09, [3]int{194, 190, 155}}
	case bodyFurnaceTooth:
		return strikeTrail{weaponHeat, .032, .14, [3]int{255, 186, 51}}
	case bodyLastAmen:
		// Only the forward stroke cuts. Do not trace the withdrawal.
		return strikeTrail{weaponMetal, .014, max(0, .09-max(0, s.time-s.contact)), [3]int{255, 252, 202}}
	}
	panic("missing encounter wake")
}

func (r *Renderer) drawEncounterSwing(dst *ebiten.Image, s SlashEffect, cx, cy, screenH float64, body meleeBody) {
	swing := encounterSwing{newSwordSwing(s), body}
	r.weaponMaterialState.bodyHandled = true
	alpha := swing.opacity()
	if alpha <= 0 {
		return
	}
	h, _ := arenaFxScale(s, screenH)
	now := swing.time
	pose := swing.pose(now)
	trail := swing.trail()
	opacity := .32
	if body == bodyWakefireBrand {
		opacity = .71
	}
	r.weaponMaterialState.material = trail.material
	seed := r.weaponMaterialState.seed
	start := max(0., now-trail.memory)
	path := func(t float64) (float64, float64) {
		p := swing.pose(t)
		return cx + p.x*h, cy + p.y*h
	}
	// Cache the curve once per stroke. Ribbon normals sample this path
	// several times per vertex. Keep both ends exact, including reversals.
	const steps = 32
	var points [steps + 1][2]float64
	length := 0.
	for j := range points {
		x, y := path(mathutil.Lerp(start, now, float64(j)/steps))
		points[j] = [2]float64{x, y}
		if j > 0 {
			length += math.Hypot(x-points[j-1][0], y-points[j-1][1])
		}
	}
	if length > 1 {
		r.drawDissolveStroke(dst, dissolveStroke{
			path: func(t float64) (float64, float64) {
				i := min(int(t*steps), steps-1)
				u := t*steps - float64(i)
				a, b := points[i], points[i+1]
				return mathutil.Lerp(a[0], b[0], u), mathutil.Lerp(a[1], b[1], u)
			},
			width: func(t float64) float64 {
				width := trail.width
				if body == bodyShardSaw {
					width *= .72 + .27*math.Sin(mathutil.Lerp(start, now, t)*127)
				}
				return h * width * (.34 + .66*math.Sin(t*math.Pi))
			},
			color:  func(t float64) [3]int { return mixColor(s.Color, trail.core, t*.8) },
			alpha:  func(t float64) float64 { return alpha * mathutil.Lerp(opacity, .98, t) },
			length: length, seed: seed, salt: 317, blend: ebiten.BlendSourceOver,
		}, 1, now*.64)
	}
	if now >= swing.contact {
		age := (now - swing.contact) / (1 - swing.contact)
		swing.impact(r, dst, path, h, age, alpha, s.Color)
	}
	tr := equipmentTransform(pose.angle, pose.pitch, pose.roll, 1)
	mesh := meleeWeaponMeshes.get(body, buildMeleeWeaponMesh)
	r.drawRangedHeldMesh(dst, dst.Bounds().Size(), cx+h*pose.x, cy+h*pose.y, h*pose.scale, alpha, tr, mesh)
}

// These are material accents, never notifications that a combat proc fired.
func (s encounterSwing) impact(r *Renderer, dst *ebiten.Image, path func(float64) (float64, float64), h, age, alpha float64, color [3]int) {
	seed := r.weaponMaterialState.seed
	// Sample the edge at the birth of each particle, not its current pose.
	edge := func(birth float64) (float64, float64) {
		return path(mathutil.Lerp(s.contact, 1, birth))
	}
	x, y := edge(0)
	switch s.body {
	case bodyWakefireBrand:
		// Hot drops peel off the oil gutter in sequence and fall from the
		// point where they separated, even after the blade has passed.
		for i := 0; i < 9; i++ {
			birth := float64(i) * .042
			u := (age - birth) / .42
			if u < 0 || u >= 1 {
				continue
			}
			px, py := edge(birth)
			px += h * .06 * u
			py += h * (.08 + .11*auraHash(seed, i, 18, 0)) * u * u
			r.weaponFxSegment(dst, px, py, px-h*.006, py-h*.047*u, h*.008*(1-u), color, alpha*(1-u), ebiten.BlendSourceOver)
		}
	case bodyDaybreakKhopesh:
		// The edge throws a narrow sunrise across the cut.
		if age < .36 {
			r.drawSparkStar(dst, x, y, h*.045, color, [3]int{255, 249, 199}, alpha*(1-age/.36), 2.3)
		}
	case bodyShardSaw:
		for i := 0; i < 2; i++ {
			birth := .14 * float64(i)
			u := (age - birth) / .39
			if u >= 0 && u < 1 {
				px, py := edge(birth)
				r.arenaDebrisSpray(dst, px, py, u, alpha, h, 2.6, .4, .081, .23, .009, 6, 2, seed, 41+i*3, color, [3]int{113, 42, 28})
			}
		}
	case bodyTrollgateBreaker:
		r.arenaImpactCloud(dst, x, y, age, h*.23, .38, [3]int{134, 111, 83}, alpha*.73)
		r.arenaDebrisSpray(dst, x, y, age, alpha, h, 2.78, .41, .18, .43, .024, 10, 3, seed, 77, [3]int{90, 86, 78}, [3]int{116, 150, 38})
	case bodyPendulumMaul:
		if age < .30 {
			u := age / .30
			r.weaponFxHalo(dst, x, y, h*(.026+.11*u), h*(.01+.054*u), h*.007, 0, color, alpha*(1-u))
		}
	case bodyLoadWedge:
		if age < .42 {
			u := age / .42
			for _, side := range []float64{-1, 1} {
				x1, y1 := x+h*.044*u, y+h*.054*u*side
				r.weaponFxSegment(dst, x, y, x1, y1, h*.006, color, alpha*(1-u), ebiten.BlendSourceOver)
				r.weaponFxSegment(dst, x1, y1, x+h*.17*u, y+h*.066*u*side, h*.004, [3]int{80, 216, 142}, alpha*(1-u), ebiten.BlendSourceOver)
			}
		}
	case bodyEmbalmersCrook:
		if age < .45 {
			t := age / .45
			r.drawSparkStar(dst, x-h*.05*t, y-h*.12*t, h*.033, [3]int{66, 129, 245}, color, alpha*math.Sin(t*math.Pi), .62)
		}
	case bodySurveyorsSquare:
		// Chips stay at the cut as the axe carries through.
		if age < .34 {
			r.arenaDebrisSpray(dst, x, y, age/.34, alpha, h, 2.1, .45, .094, .16, .009, 5, 2, seed, 115, paleGold, [3]int{78, 174, 139})
		}
	case bodyDrownedBoatswainsGaff:
		for i := 0; i < 6; i++ {
			b := .19 + .055*float64(i)
			u := (age - b) / .28
			if u < 0 || u >= 1 {
				continue
			}
			px, py := edge(b)
			px += h * .034 * u
			py += h * .11 * u * u
			r.weaponFxSegment(dst, px, py, px-h*.008, py-h*.026*u, h*.005, [3]int{153, 230, 240}, alpha*(1-u), ebiten.BlendSourceOver)
		}
	case bodyFordKnife:
		if age < .38 {
			r.arenaDebrisSpray(dst, x, y, age/.38, alpha, h, 1.7, .23, .085, .147, .009, 4, 2, seed, 121, [3]int{88, 75, 63}, color)
		}
	case bodyFurnaceTooth:
		if age < .44 {
			u := age / .44
			r.drawGlowSprite(dst, x, y, h*.063*(1-u), color, .75*alpha*(1-u), additiveGlowBlend)
			r.arenaDebrisSpray(dst, x, y, u, alpha, h, 1.24, .16, .16, .14, .009, 6, 2, seed, 159, color, [3]int{255, 168, 45})
		}
	case bodyLastAmen:
		if age < .26 {
			r.drawSparkStar(dst, x, y, h*.029, color, [3]int{255, 255, 255}, alpha*(1-age/.26), 2)
		}
	}
}
