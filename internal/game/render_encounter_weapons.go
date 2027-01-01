package game

import (
	"math"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// The local X axis runs from the pommel to the point. Each cutting edge
// ends at the origin so the strike and its trail follow the same tip.
func (m *weaponMeshBuilder) encounterWeapon(body meleeBody) weaponPoint {
	switch body {
	case bodyTrollgateBreaker:
		return m.trollgateBreaker()
	case bodyEmbalmersCrook:
		return m.embalmersCrook()
	case bodyPendulumMaul:
		return m.pendulumMaul()
	case bodySurveyorsSquare:
		return m.surveyorsSquare()
	case bodyLoadWedge:
		return m.loadWedge()
	case bodyDrownedBoatswainsGaff:
		m.boatswainsGaff()
	case bodyDaybreakKhopesh:
		m.daybreakKhopesh()
	case bodyWakefireBrand:
		m.wakefireBrand()
	case bodyFurnaceTooth:
		m.furnaceTooth()
	case bodyLastAmen:
		m.lastAmen()
	case bodyFordKnife:
		m.fordKnife()
	case bodyShardSaw:
		m.shardSaw()
	}
	return weaponPoint{}
}

// A suspended luminous tube, three cut vents and a scalloped grip.
// Side plates are built in Y,Z, leaving the trigger loop open.
func lamplighter() []modelFace {
	type v = weaponPoint
	var m weaponMeshBuilder
	iron, armor, nickel := [3]int{32, 24, 51}, [3]int{49, 42, 71}, [3]int{92, 87, 128}
	plasma := [3]int{53, 233, 248}
	rangedSidePlate(&m, weaponProfile{{-.701, .02}, {-.553, .213}, {-.366, .189}, {-.237, .137}, {.486, .127}, {.676, .207}, {.78, .105}, {.687, -.166}, {.244, -.189}, {.116, -.26}, {-.393, -.188}, {-.77, -.121}}, 0, .149, .265, iron, meshBurnished)
	rangedSidePlate(&m, weaponProfile{{-.555, -.098}, {-.234, -.116}, {-.297, -.265}, {-.222, -.39}, {-.367, -.428}, {-.282, -.557}, {-.417, -.59}, {-.378, -.716}, {-.711, -.807}, {-.753, -.622}, {-.636, -.294}}, 0, .15, .247, armor, meshBurnished)
	m.curve(v{0, -.391, -.366}, v{0, .162, -.543}, v{0, .148, -.18}, .039, armor, meshBurnished)
	m.curve(v{0, -.096, -.155}, v{0, -.149, -.34}, v{0, -.031, -.36}, .027, nickel, meshBurnished)
	rangedGunLathe(&m, weaponProfile{{.51, .144}, {.589, .263}, {.711, .25}, {.774, .288}, {.924, .295}, {.977, .254}, {.965, .191}, {.861, .162}}, .046, armor, meshBurnished)
	rangedGunLathe(&m, weaponProfile{{.618, .262}, {.666, .269}, {.691, .26}}, .046, [3]int{144, 67, 233}, meshGlow)
	rangedGunLathe(&m, weaponProfile{{.817, .295}, {.846, .309}, {.892, .299}}, .046, nickel, meshBurnished)
	m.cabochon(v{0, .888, .046}, v{.198, .053, .19}, [3]int{180, 52, 255}, meshEnamel)
	rangedGunLathe(&m, weaponProfile{{-.274, .075}, {-.18, .104}, {.337, .106}, {.432, .074}}, .176, plasma, meshCrystal)
	for _, y := range []float64{-.247, .391} {
		rangedGunLathe(&m, weaponProfile{{y - .077, .104}, {y - .045, .147}, {y + .052, .132}}, .175, armor, meshBurnished)
	}
	for _, s := range []float64{-1, 1} {
		rangedSidePlate(&m, weaponProfile{{-.798, -.09}, {-.527, .28}, {-.291, .288}, {-.176, .089}, {.412, .096}, {.447, .248}, {.712, .226}, {.646, -.048}, {.376, -.049}, {.314, -.148}, {-.269, -.128}, {-.452, -.061}}, s*.154, .053, .426, nickel, meshBurnished)
		rangedSidePlate(&m, weaponProfile{{-.724, -.709}, {-.632, -.335}, {-.525, -.164}, {-.332, -.136}, {-.481, -.391}, {-.531, -.705}}, s*.15, .023, .52, oldBrass, meshBurnished)
		for _, p := range (weaponProfile{{-.632, -.611}, {-.512, -.266}, {-.444, .186}, {.504, .164}}) {
			rangedGunScrew(&m, v{s * .192, p[0], p[1]}, .035, paleGold)
		}
		for j := 0; j < 3; j++ {
			y := .031 + .112*float64(j)
			rangedSidePlate(&m, weaponProfile{{y, -.09}, {y + .056, .042}, {y + .116, .042}, {y + .06, -.09}}, s*.205, .008, .32, iron, meshGrip)
		}
		m.rod(v{.129 * s, -.14, .194}, v{.129 * s, .285, .194}, .021, .023, plasma, meshGlow)
		m.box(v{.117 * s, -.45, .251}, v{.043, .103, .029}, .013, iron, meshBurnished)
		m.box(v{.117 * s, -.517, .279}, v{.026, .018, .014}, .006, plasma, meshGlow)
	}
	return m.faces
}

// A walnut pistol grip, brass scrollwork and three thin hoops standing
// clear of a single blue glass reservoir. The barrel ends in a crystal.
func skyCantor() []modelFace {
	type v = weaponPoint
	var m weaponMeshBuilder
	walnut := [3]int{129, 54, 26}
	rangedSidePlate(&m, weaponProfile{{-.594, -.085}, {-.274, -.144}, {-.27, -.324}, {-.471, -.427}, {-.527, -.552}, {-.484, -.719}, {-.72, -.787}, {-.805, -.612}, {-.755, -.431}, {-.617, -.27}}, 0, .147, .39, walnut, meshHaft)
	rangedSidePlate(&m, weaponProfile{{-.776, -.792}, {-.746, -.699}, {-.47, -.623}, {-.43, -.757}, {-.707, -.832}}, 0, .165, .25, paleGold, meshBurnished)
	rangedSidePlate(&m, weaponProfile{{-.768, -.261}, {-.608, -.166}, {-.533, .107}, {-.204, .127}, {.334, -.076}, {.179, -.273}, {-.295, -.294}, {-.367, -.396}, {-.639, -.333}}, 0, .163, .33, oldBrass, meshBurnished)
	m.curve(v{0, -.454, -.408}, v{0, .11, -.618}, v{0, .144, -.227}, .031, paleGold, meshBurnished)
	m.curve(v{0, -.136, -.206}, v{0, -.232, -.354}, v{0, -.139, -.386}, .027, oldBrass, meshBurnished)
	rangedGunLathe(&m, weaponProfile{{-.642, .122}, {-.588, .205}, {-.489, .217}, {-.398, .174}, {-.32, .264}}, .111, oldBrass, meshBurnished)
	rangedGunLathe(&m, weaponProfile{{.225, .251}, {.336, .297}, {.398, .218}, {.492, .212}, {.571, .167}, {.896, .109}, {.961, .059}}, .111, oldBrass, meshBurnished)
	for _, q := range (weaponProfile{{-.535, .224}, {-.392, .226}, {.406, .247}, {.544, .194}, {.838, .143}}) {
		y, r := q[0], q[1]
		rangedGunLathe(&m, weaponProfile{{y - .042, r * .82}, {y - .014, r}, {y + .022, r}, {y + .04, r * .84}}, .111, paleGold, meshBurnished)
	}
	rangedSpheroid(&m, v{0, 0, .111}, v{.341, .452, .341}, 12, 20, nil, true, [3]int{19, 94, 197}, meshCrystal)
	for _, y := range []float64{-.235, 0, .235} {
		r := .365 - .247*math.Abs(y)
		rangedGunLathe(&m, weaponProfile{{y - .041, r - .06}, {y - .033, r - .002}, {y + .012, r + .011}, {y + .032, r}, {y + .043, r - .06}}, .111, paleGold, meshBurnished)
	}
	for _, s := range []float64{-1, 1} {
		m.rod(v{.142 * s, -.391, -.116}, v{.198 * s, -.398, -.116}, .155, .113, oldBrass, meshBurnished)
		m.cabochon(v{.195 * s, -.391, -.116}, v{.063, .089, .089}, paleGold, meshBurnished)
		m.rod(v{.102 * s, -.447, .229}, v{.168 * s, -.547, .399}, .066, .047, oldBrass, meshBurnished)
		m.cabochon(v{.167 * s, -.544, .389}, v{.081, .082, .084}, paleGold, meshBurnished)
	}
	m.cabochon(v{0, .94, .111}, v{.087, .133, .089}, [3]int{21, 84, 249}, meshEnamel)
	return m.faces
}

// A ring pommel, leather binding and two hollow grinds meeting at a spine.
// The grip runs up inside the narrow heel of the point.
func (m *weaponMeshBuilder) throwingKnife() {
	iron := [3]int{106, 111, 121}
	m.ring(weaponPoint{-1.1, 0, 0}, .139, .043, meshSilver)
	m.ferrule(-.945, .044, .115, iron)
	rangedLathe(m, weaponProfile{{-.91, .089}, {-.63, .099}, {-.272, .084}}, [3]int{53, 28, 20}, meshGrip)
	rangedHelix(m, -.888, -.371, .088, .024, 5.5, [3]int{146, 77, 40}, meshBraid)
	m.ferrule(-.332, .053, .128, meshSilver)
	m.ferrule(-.267, .024, .107, iron)
	m.loftBlade([]bladeSection{
		{-.295, 0, .068, .057}, {-.192, 0, .132, .078},
		{-.087, 0, .235, .097}, {.21, 0, .217, .087},
		{.66, 0, .144, .061}, {1.28, 0, 0, 0},
	}, weaponProfile{{-1, 0}, {-.81, .39}, {-.09, .91}, {0, 1}, {.09, .91}, {.81, .39}, {1, 0}},
		func(j int) ([3]int, int) {
			switch j {
			case 1, 6:
				return [3]int{252, 248, 228}, meshBurnished
			case 2:
				return meshSilver, meshBurnished
			case 5:
				return iron, meshBurnished
			}
			return [3]int{233, 241, 255}, meshMetal
		})
}

// The flight frame is centred about the projectile. Its long axis is X.
func (m *weaponMeshBuilder) fieldDart(id relicBody) {
	type v = weaponPoint
	if id == relicRedQuill {
		m.loftBlade([]bladeSection{{-.522, 0, .053, .056}, {-.367, 0, .158, .109}, {-.267, 0, .179, .112}, {.392, 0, .127, .089}, {1.37, 0, 0, 0}},
			weaponProfile{{-1, 0}, {-.745, .48}, {.071, 1}, {.812, .4}, {1, 0}}, func(j int) ([3]int, int) {
				return [][3]int{meshSilver, {44, 39, 55}, {109, 22, 32}, {245, 50, 21}}[j-1], meshBurnished
			})
		rangedLathe(m, weaponProfile{{-1.088, .11}, {-.592, .108}, {-.458, .092}}, [3]int{25, 94, 66}, meshHaft)
		rangedHelix(m, -1.05, -.52, .104, .022, 4, meshJade, meshBraid)
		m.ring(v{-1.207, 0, 0}, .129, .035, paleGold)
		m.feather(v{-1.017, .043, -.021}, v{-1.282, .632, -.064}, -.069, .124, 5, meshRed, [3]int{185, 19, 36}, [3]int{252, 65, 59})
		return
	}
	rangedLathe(m, weaponProfile{{-1.077, .102}, {-.567, .129}, {-.439, .097}}, [3]int{120, 68, 36}, meshHaft)
	rangedHelix(m, -1.026, -.508, .108, .025, 3.75, [3]int{78, 37, 20}, meshBraid)
	m.ring(v{-1.208, 0, 0}, .133, .043, paleGold)
	m.ferrule(-.465, .065, .174, paleGold)
	m.loftBlade([]bladeSection{{-.507, 0, .098, .074}, {-.324, 0, .319, .092}, {-.207, 0, .391, .109}, {.199, 0, .342, .11}, {.629, 0, .225, .079}, {.97, 0, .11, .045}, {1.294, 0, 0, 0}},
		weaponProfile{{-1, 0}, {-.888, .4}, {-.801, .691}, {0, 1}, {.801, .691}, {.888, .4}, {1, 0}},
		func(j int) ([3]int, int) {
			switch j {
			case 1, 6:
				return paleGold, meshBurnished
			case 2, 5:
				return oldBrass, meshBurnished
			}
			return [3]int{19, 131, 62}, meshScales
		})
	for _, s := range []float64{-1, 1} {
		rangedPlate(m, weaponProfile{{-.427, s * .085}, {-.206, s * .391}, {-.572, s * .39}, {-.407, s * .263}}, 0, .061, .46, paleGold, meshBurnished)
	}

}

// These accents sit on the existing shaft, slug or charge. The longitudinal
// coordinate contracts with the view, the transverse radius stays constant.
func flightAccent(draw weaponProjectileFxSideDraw) weaponProjectileFxStyle {
	return weaponProjectileFxStyle{side: draw, headOn: func(r *Renderer, dst *ebiten.Image, x, y, size, alpha float64, id int) {
		draw(r, dst, x, y, size, 0, 0, alpha, id)
	}}
}

// The gold limbs sweep towards each other around the shaft.
func (r *Renderer) windgateFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	px, py := projectilePerpendicular(dx, dy)
	open := .34 + .09*math.Sin(r.weaponMaterialState.phase*19)
	for _, side := range []float64{-1, 1} {
		tx, ty := x+size*(-.57*dx+px*open*side), y+size*(-.57*dy+py*open*side)
		r.weaponFxSegment(dst, x, y, tx, ty, max(1, .097*size), meshGold, alpha, additiveGlowBlend)
		r.weaponFxSegment(dst, tx, ty, x-dx*size, y-dy*size, max(1, .055*size), paleGold, .76*alpha, additiveGlowBlend)
	}
}

// A pair of flat leaves tilt to show their bright and dark faces.
func (r *Renderer) riverblindFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	px, py := projectilePerpendicular(dx, dy)
	tilt := .16 * math.Sin(r.weaponMaterialState.phase*13)
	for j, c := range [][3]int{{161, 204, 71}, {57, 165, 91}} {
		side := float64(j*2 - 1)
		d := .34*side + tilt
		r.weaponFxPlate(dst, x+size*(d*px-.53*dx), y+size*(d*py-.53*dy), size*.78, max(1, .23*size), math.Atan2(d*py-dy, d*px-dx), c, .89*alpha, ebiten.BlendSourceOver)
	}
}

func (r *Renderer) crosswindFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	px, py := projectilePerpendicular(dx, dy)
	sway := .17 * math.Sin(r.weaponMaterialState.phase*17)
	for _, side := range []float64{-1, 1} {
		for i := 0; i < 3; i++ {
			t := float64(i)
			fan := (.6-.14*t)*side + sway
			back := 1.33 - .21*t
			r.weaponFxSegment(dst, x-.19*t*dx*size, y-.19*t*dy*size, x+size*(px*fan-back*dx), y+size*(py*fan-back*dy), max(1, .073*size), mixColor([3]int{70, 124, 237}, meshSilver, .38*t), alpha, additiveGlowBlend)
		}
	}
}

// A thin cyan filament pierces the violet lens.
func (r *Renderer) lampFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	cyan := [3]int{123, 240, 255}
	r.weaponFxHalo(dst, x, y, .57*size, .43*size, max(1, size*.08), 0, [3]int{144, 46, 239}, alpha)
	r.weaponFxSegment(dst, x, y, x-dx*2.4*size, y-dy*2.4*size, max(1, size*.098), cyan, alpha, additiveGlowBlend)
	r.drawSparkStar(dst, x, y, .47*size, cyan, meshSilver, alpha, 1.83)
}

// Three expanding pressure bands echo the air chamber's brass hoops.
func (r *Renderer) cantorFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	for j := 0; j < 3; j++ {
		t := float64(j)
		rad := size * (.32 + .24*t)
		r.weaponFxHalo(dst, x-dx*size*.57*t, y-dy*size*.57*t, rad*(1-.51*math.Abs(dx)), rad, max(1, size*.073), 0, [3]int{43, 161, 255}, alpha*(1-.19*t))
	}
	r.weaponFxAccent(dst, x, y, .39*size, paleGold, alpha, additiveGlowBlend)
}

// Use Ray of Light's material on the real shot. Only the staff that released
// it supplies a beam: neither an incoming bolt nor one the hand has fired past
// connects to it.
func (r *Renderer) scribeFlight(dst *ebiten.Image, x, y, size float64, view projectileView, boost, _ float64, idx int) {
	g := r.game
	a := &g.arrows[idx]
	depth := view.distance * view.forward
	scale := g.spellBodyScale(depth)
	rad := size * math.Sqrt(boost)
	b := r.magicBatch(dst, g.worldSeconds(), depth)
	defer b.flush()
	// The beam already bridges the gap to the held staff. The head stays on
	// the projected flight line instead of following the bow hand offset.
	axis := view.flightAxis(0)
	var sx, sy, beam float64
	if a.Launch.release != 0 && !a.Continuation && !view.incoming() {
		for _, fx := range g.rangedHeld {
			if fx.shot != a.Launch.release {
				continue
			}
			retreat := fx.retreat()
			sx, sy = g.widePaniniProjection().sourcePoint(g.staffCrown(1-2*float64(fx.hand), retreat))
			beam = 1 - mathutil.SmoothStep(retreat/.45)
			axis = g.lightRayAxis(sx, sy, x, y, depth)
			break
		}
	}
	body := g.boltPose(x, y, depth, rad/scale, axis)
	u := fxSaturate(a.DistanceTraveled / max(1, r.flightReach(a.Launch)))
	gain := mathutil.SmoothStep(a.DistanceTraveled / (boltKindleTiles * g.config.GetTileSize()))
	b.lightRay(sx, sy, x, y, rad, body, u, gain, beam, 0xffe7ae, 0xffefc6)
}

// A split nib with a vermilion stroke and a fine gold return.
func (r *Renderer) marginFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	px, py := projectilePerpendicular(dx, dy)
	for j, c := range [][3]int{{246, 51, 18}, {255, 186, 111}} {
		d := float64(j)*.96 - .63
		back := 2.21 - .75*float64(j)
		r.weaponFxSegment(dst, x, y, x+size*(px*d-back*dx-.34*d), y+size*(py*d-back*dy), max(1, size*(.19-.10*float64(j))), c, alpha, additiveGlowBlend)
	}
}

func (r *Renderer) undertowFlight(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
	// Two crests wind down the wake of the orb.
	phase := r.weaponMaterialState.phase * 8
	for j, col := range [][3]int{{27, 102, 239}, {71, 208, 255}} {
		r.drawDissolveStroke(dst, dissolveStroke{
			path: func(t float64) (float64, float64) {
				a := phase + math.Pi*(t+float64(j))
				rad := (.92 - .54*t) * size
				return x - 2*t*size*dx + rad*math.Cos(a)*(1-math.Abs(dx)), y - 2*t*size*dy + rad*math.Sin(a)
			},
			width:  func(t float64) float64 { return max(1, .17*size) * math.Sin(t*math.Pi) },
			alpha:  func(t float64) float64 { return alpha * (1 - .54*t) },
			color:  func(float64) [3]int { return col },
			length: 3 * size, seed: id, salt: 471 + j, blend: additiveGlowBlend,
		}, 1, -1-phase)
	}
}
