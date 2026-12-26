package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

const (
	turretBarrels = 6
	turretAxis    = .66  // how high its barrels lie
	turretRing    = .398 // how high its head turns on the foot
	turretMuzzle  = .627 // how far out its barrels end
	turretCircle  = .052 // how far its barrels lie from their axis
)

// The gun's paints; its brass is the ship's.
var (
	turretSteel = [3]int{88, 104, 120}
	turretDark  = [3]int{54, 64, 75}
	turretPlate = [3]int{104, 119, 133}
	turretEye   = [3]int{92, 232, 224}
)

// turretTurn is how the head stands: it points where the gun aims, and a
// broken one drops its nose and sinks on its yoke.
func turretTurn(aim gunAim) propTransform {
	sn, cs := math.Sincos(.62 * aim.wreck)
	drop := turnAbout(propPitch(cs, sn), worldModelPoint{-.03, 0, turretAxis})
	drop.shift.z -= .05 * aim.wreck
	return drop.then(propTransform{turn: propTurn(math.Cos(aim.yaw), math.Sin(aim.yaw)), scale: 1})
}

// buildTurretModel is the ship's deck gun: a bolted foot on three toes, a head
// turning on its ring with a shield, a drum of rounds and a sensor eye, and six
// barrels that spin as it fires.
func buildTurretModel(coarse bool) *propModel {
	b := &worldModelBuilder{coarse: coarse}
	m := &propModel{height: 1, layered: true}
	take := func() []worldModelTriangle {
		faces := slices.Clone(b.triangles)
		b.triangles = b.triangles[:0]
		return faces
	}
	part := func(aimed func(gunAim) (propTransform, bool)) {
		m.parts = append(m.parts, propPart{faces: take(), pivot: worldModelPoint{0, 0, turretAxis}, aimed: aimed})
	}
	// Each group counts its parts from a place of its own, what only the full
	// build has comes last in it: so both builds wear the same.
	group := func(n uint16, build func()) {
		b.parts = 64 * n
		build()
	}
	group(0, b.turretFoot)
	group(1, b.turretColumn)
	m.base = take()

	group(2, b.turretYoke)
	group(3, b.turretReceiver)
	group(4, b.turretDrum)
	group(5, func() { b.turretShield(-1) })
	group(6, func() { b.turretShield(1) })
	group(7, b.turretSensor)
	part(func(aim gunAim) (propTransform, bool) { return turretTurn(aim), true })

	group(8, b.turretCluster)
	part(func(aim gunAim) (propTransform, bool) {
		sn, cs := math.Sincos(aim.spin)
		spin := turnAbout([3]worldModelPoint{{1, 0, 0}, {0, cs, -sn}, {0, sn, cs}}, worldModelPoint{0, 0, turretAxis})
		spin.shift.x -= .05 * aim.kick
		return spin.then(turretTurn(aim)), true
	})

	b.turretFire()
	part(func(aim gunAim) (propTransform, bool) { return turretTurn(aim), aim.flash > 0 })
	return m
}

// turretMount is a mount whose out runs along a direction, u across it.
func turretMount(at, out, u worldModelPoint) mount { return mount{at, u, out.cross(u), out} }

// turretFoot is the ring bolted to the deck, and three toes that hold the
// column through a strut each.
func (b *worldModelBuilder) turretFoot() {
	b.turned(level(worldModelPoint{}, 0), [][2]float64{{.235, 0}, {.235, .030}, {0, .030}}, fullOr(b, 16, 12), turretDark, fitSmooth)
	b.cutPlate(level(worldModelPoint{0, 0, .030}, 0), ringCorners(.144, 6), plateCut{thick: .036, bevel: .012, open: true}, turretSteel, fitSmooth, fitSmooth)
	for i := range 3 {
		done := b.partsTo(8)
		a := mathutil.RingAngle(i, 3) + math.Pi/3
		f := level(worldModelPoint{}, a)
		b.block(f.move(0, .318, 0), .125, .164, .050, .012, turretDark, fitSmooth)
		b.pad(f.move(0, .358, .050), .090, .066, .012, .006, turretPlate, fitCast)
		foot, head := f.point(0, .298, .074), f.point(0, turretPost+.022, .290)
		if b.coarse {
			b.pipe([]worldModelPoint{foot, head}, .022, 4, turretSteel, fitTube)
		} else {
			b.pipe([]worldModelPoint{foot.along(f.u, -.036), foot.along(f.u, .036)}, .024, 6, turretPlate, fitTube)
			b.pipe([]worldModelPoint{head.along(f.u, -.026), head.along(f.u, .026)}, .022, 6, turretSteel, fitSmooth)
			up := head.minus(foot).unit()
			b.turned(turretMount(foot.along(up, .024), up, f.u), [][2]float64{{.024, 0}, {.024, .120}, {.013, .132}, {.013, pointGap(foot, head) - .046}}, 6, turretSteel, fitTube)
			for _, off := range [2]float64{-.26, .26} { // the bolts between this toe and the next
				si, co := math.Sincos(a + math.Pi/3 + off)
				b.nut(level(worldModelPoint{.194 * co, .194 * si, .030}, a+off), .018, .014, shipBrass)
			}
		}
		done()
	}
	b.brokenLance(level(worldModelPoint{}, math.Pi/3))
}

// brokenLance is the head of a lance, snapped off with its point under the toe.
func (b *worldModelBuilder) brokenLance(toe mount) {
	tip := toe.point(.084, .264, .016)
	way := toe.point(.30, .30, .90).minus(toe.at).unit()
	at := func(t float64) worldModelPoint { return tip.along(way, t) }
	red, bone := [3]int{160, 44, 34}, [3]int{204, 194, 166}
	const head, band = .066, .072
	for i, col := range [3][3]int{red, bone, red} {
		foot := at(head + band*float64(i))
		if b.coarse {
			b.pipe([]worldModelPoint{foot, foot.along(way, band)}, .014, 3, col, fitSmooth)
			continue
		}
		b.turned(turretMount(foot, way, toe.u), [][2]float64{{.015, 0}, {.015, band}}, 5, col, fitSmooth)
	}
	if b.coarse {
		return
	}
	b.turned(turretMount(tip, way, toe.u), [][2]float64{{0, -.010}, {.020, .050}, {.013, head}}, 5, turretPlate, fitTube)
	b.turned(turretMount(at(.282), way.along(toe.u, .28).unit(), toe.u), [][2]float64{{.013, 0}, {0, .046}}, 4, [3]int{190, 150, 98}, fitMatte)
}

// turretPost is how far the flats of the column stand from its middle; every
// other one faces a toe.
const turretPost = .088

// turretColumn is the post with its door and its cable, and the toothed ring
// the head turns on with the motor that turns it.
func (b *worldModelBuilder) turretColumn() {
	const collar, race = .318, .358
	b.cutPlate(level(worldModelPoint{0, 0, .066}, 0), ringCorners(turretPost/math.Cos(math.Pi/6), 6), plateCut{thick: collar - .066, open: true}, turretSteel, fitSmooth, fitSmooth)
	b.turned(level(worldModelPoint{0, 0, collar}, 0), [][2]float64{{.100, 0}, {.132, .014}, {.132, race - collar}, {0, race - collar}}, fullOr(b, 14, 9), turretDark, fitSmooth)
	const teeth, high = 14, turretRing - .002 - race
	ring, done := level(worldModelPoint{0, 0, race}, 0), b.partsTo(2+teeth)
	if b.coarse {
		b.turned(ring, [][2]float64{{.140, 0}, {.140, high}, {0, high}}, 10, turretSteel, fitTube)
	} else {
		b.turned(ring, [][2]float64{{.128, 0}, {.128, high}}, teeth, turretSteel, fitTube)
		b.shape(ring.move(0, 0, high), ringCorners(.128, teeth), turretSteel, fitTube)
		ring.around(teeth, .128*math.Cos(math.Pi/teeth), math.Pi/teeth, func(_ int, at mount) {
			b.pad(at.move(0, high/2, 0), .030, high, .018, .006, turretSteel, fitTube)
		})
	}
	done()
	flat := func(a, z float64) mount {
		si, co := math.Sincos(a)
		return facing(worldModelPoint{turretPost * co, turretPost * si, z}, a)
	}
	door := flat(0, .192)
	b.pad(door, .086, .200, .010, .004, turretPlate, fitPaint)
	b.pad(door.move(0, -.052, .010), .058, .062, .005, .002, turretSteel, fitLouvre)
	b.gauge(door.move(0, .056, .010), .023)
	// The cable from the deck, through a box beside the foot.
	out := level(worldModelPoint{}, 4*math.Pi/3)
	b.block(out.move(0, .336, 0), .090, .070, .055, .010, turretSteel, fitCast)
	b.pipe(bent([]worldModelPoint{out.point(0, turretPost+.016, .206), out.point(0, .178, .206), out.point(0, .192, .056), out.point(0, .262, .052), out.point(0, .301, .030)}, .040, 1), .014, 6, shipRubber, fitHose)
	// The motor stands off another flat, its pinion in the teeth.
	motor := flat(2*math.Pi/3, .285)
	b.turnedOr(level(motor.point(0, 0, .088), 0).move(0, 0, -.049), [][2]float64{{.040, 0}, {.040, .082}, {.026, .082}, {.026, .158}, {0, .158}}, [][2]float64{{.040, 0}, {.040, .082}, {0, .158}}, fullOr(b, 8, 5), turretSteel, fitSmooth)
	if !b.coarse {
		b.wedge(motor, .056, .034, .040, .030, .049, true, turretDark, fitSmooth, fitSmooth)
		b.nut(flat(4*math.Pi/3, .206), .026, .016, shipBrass) // the cable's gland
		b.nut(door.move(.026, .012, .010), .011, .010, shipBrass)
	}
}

// turretYoke is the turntable with the lit slots of its bearing, and the two
// cheeks the gun hangs between.
func (b *worldModelBuilder) turretYoke() {
	facets := fullOr(b, 16, 10)
	table := level(worldModelPoint{0, 0, turretRing}, 0)
	b.turned(table, [][2]float64{{0, 0}, {.140, 0}, {.140, .018}, {.170, .022}, {.170, .058}, {0, .058}}, facets, turretSteel, fitTube)
	step := math.Pi / float64(facets)
	table.around(facets, .140*math.Cos(step)+.0015, step, func(_ int, at mount) {
		b.lampPane(at.point(0, .010, 0), worldModelPoint{}.along(at.u, .72*.140*step), worldModelPoint{}.along(at.v, .006), turretEye)
	})
	b.wedge(level(worldModelPoint{-.030, 0, .456}, 0), .356, .206, .344, .194, .032, true, turretSteel, fitTube, fitTube)
	for _, side := range [2]float64{-1, 1} {
		done := b.partsTo(12)
		b.taper(level(worldModelPoint{-.030, side * .152, .488}, 0), .036, .180, .036, .100, .250, .012, false, turretSteel, fitPaint)
		cap := facing(worldModelPoint{-.030, side * .170, turretAxis}, side*math.Pi/2)
		b.turnedOr(cap, [][2]float64{{.054, 0}, {.054, .014}, {.046, .020}, {0, .020}}, [][2]float64{{.054, 0}, {.054, .020}, {0, .020}}, fullOr(b, 12, 6), shipBrass, fitTube)
		if !b.coarse {
			b.nut(cap.move(0, 0, .020), .021, .014, turretDark)
			b.bolts(cap.move(0, 0, .020).spin(.4), 5, .036, .008, turretDark)
			b.turned(facing(worldModelPoint{-.030, side * .0855, turretAxis}, side*math.Pi/2), [][2]float64{{.030, 0}, {.030, .048}}, 8, turretDark, fitTube)
			b.wedge(facing(worldModelPoint{.0605, side * .152, .514}, 0), .026, .044, .026, .034, .049, true, turretDark, fitSmooth, fitSmooth) // it carries the shield
			// The slot that lightens the cheek.
			b.turretSlot(facing(worldModelPoint{-.030, side * .170, .545}, side*math.Pi/2), .070, .040)
		}
		done()
	}
}

// turretSlot is a dark slot w by h in a frame.
func (b *worldModelBuilder) turretSlot(m mount, w, h float64) {
	b.pad(m, w+.020, h+.020, .008, .006, turretSteel, fitTube)
	b.plate(m.move(0, 0, .0095), w, h, shadeRGB(turretDark, .6), fitSunk)
}

// turretReceiver is the box the rounds are fed through, over the feed that
// comes up from the deck.
func (b *worldModelBuilder) turretReceiver() {
	// The feed: its middle is where a pointer aims.
	b.wedge(level(worldModelPoint{-.030, 0, .488}, 0), .154, .150, .146, .150, .087, false, turretDark, fitSmooth, fitSmooth)
	plate := facing(worldModelPoint{.045, 0, .530}, 0)
	b.pad(plate, .120, .060, .008, .003, shipBrass, fitSmooth)
	b.plate(plate.move(0, 0, .0095), .096, .038, shipInk, fitStencil)
	b.brick(facing(worldModelPoint{-.124, 0, turretAxis}, 0), .170, .170, .214, fullOr(b, .020, 0), turretSteel, fitPaint)
	b.turnedOr(facing(worldModelPoint{.090, 0, turretAxis}, 0), [][2]float64{{.080, 0}, {.080, .030}, {.070, .040}, {0, .040}}, [][2]float64{{.080, 0}, {.080, .040}, {0, .040}}, fullOr(b, 12, 8), turretDark, fitSmooth)
	b.wedge(level(worldModelPoint{-.069, 0, .745}, 0), .136, .108, .124, .096, .016, false, turretPlate, fitLouvre, fitSmooth)
}

// turretDrum is the drum of rounds behind the receiver, on a fork from the
// cheeks, and the two chutes its belts run through.
func (b *worldModelBuilder) turretDrum() {
	const x, z = -.246, .627
	const body, wall = .048, .0855 // half the drum between its hoops, and to its ends
	sides := fullOr(b, 14, 10)
	end := func(side, y float64) mount { return facing(worldModelPoint{x, side * y, z}, side*math.Pi/2) }
	b.turned(end(-1, body), [][2]float64{{.106, -2 * body}, {.106, 0}}, sides, turretSteel, fitPaint)
	// The hatch it is filled through, behind.
	flat := .106 * math.Cos(math.Pi/float64(sides))
	hatch := facing(worldModelPoint{x - flat, 0, z}, math.Pi)
	b.pad(hatch, .080, .042, .010, .003, turretPlate, fitSmooth)
	for _, side := range [2]float64{-1, 1} {
		const deep, links = wall - .0015 - body, 8
		done := b.partsTo(10 + links)
		b.turnedOr(end(side, body), [][2]float64{{.106, 0}, {.118, .006}, {.118, deep}, {0, deep}}, [][2]float64{{.116, 0}, {.116, deep}, {0, deep}}, sides, shipBrass, fitTube)
		lid := end(side, wall)
		b.shape(lid, ringCorners(.104, sides), turretSteel, fitSmooth)
		// The fork's arm runs from the hub to the cheek.
		b.wedge(lid.move(-side*.082, 0, .018), .208, .044, .208, .034, .030, true, turretDark, fitSmooth, fitSmooth)
		b.turretChute(side*.033, fullOr(b, links, links/2))
		if !b.coarse {
			b.turned(lid, [][2]float64{{.036, 0}, {.030, .018}, {0, .018}}, 8, turretDark, fitSmooth)
			for k := range 5 {
				rib := lid.spin(mathutil.RingAngle(k+1, 6)+(1+side)*math.Pi/2).move(-.068, 0, 0)
				b.pad(rib, .052, .016, .010, .005, turretDark, fitSmooth)
			}
			b.nut(lid.move(0, 0, .048), .022, .012, shipBrass)
		}
		done()
	}
	if !b.coarse {
		for _, y := range [2]float64{-.026, .026} {
			b.pad(hatch.move(y, 0, .010), .014, .034, .008, .003, shipBrass, fitTube)
		}
		b.pad(level(worldModelPoint{x, 0, z + flat}, 0), .094, .044, .745-z-flat, .002, turretDark, fitTube) // the mouth of the chutes
	}
}

// turretChute is an arch of links at y, from the top of the drum down into the
// receiver's lid, each let into the next.
func (b *worldModelBuilder) turretChute(y float64, links int) {
	const half, thick = .025, .014 // across the arch and through it, to either side
	across := worldModelPoint{0, 1, 0}
	path := make([]worldModelPoint, links+1)
	for i := range path {
		t := float64(i) / float64(links)
		sn, cs := math.Sincos(math.Pi * t)
		path[i] = worldModelPoint{-.158 - .088*cs, y, mathutil.Lerp(.748, .764, t) + .102*sn}
	}
	n := len(path)
	ring := func(i int, grow float64) (p [4]worldModelPoint) {
		way := path[min(i+1, n-1)].minus(path[max(i-1, 0)]).unit()
		up := way.cross(across)
		for k, c := range fitCorners {
			p[k] = path[i].along(across, c[0]*half*grow).along(up, c[1]*thick*grow)
		}
		return p
	}
	for i := range n - 1 {
		b.nextPart()
		slim, wide := ring(i, .78), ring(i+1, 1)
		tone := [2][3]int{turretPlate, turretDark}[i%2]
		b.bury(slim[1], slim[0], slim[3], slim[2])
		b.fitted(wide[:], fitCorners, nil, [2]float64{half, thick}, tone, fitMatte)
		for k := range 4 {
			j := (k + 1) % 4
			size := [2]float64{pointGap(wide[k], wide[j]) / 2, pointGap(wide[k], slim[k]) / 2}
			b.fitted([]worldModelPoint{slim[k], slim[j], wide[j], wide[k]}, fitCorners, nil, size, tone, fitMatte)
		}
	}
}

// turretShield is one half of the shield: a plate that leans back over a skirt
// that leans in, hinged on a rod.
func (b *worldModelBuilder) turretShield(side float64) {
	knee := facing(worldModelPoint{.165, side * .099, .600}, side*.38)
	outline := func(corners ...[2]float64) [][2]float64 { // x runs outward
		if side < 0 {
			slices.Reverse(corners)
		}
		for i := range corners {
			corners[i][0] *= side
		}
		return corners
	}
	upper, skirt := knee.tip(.16), knee.tip(-.32)
	b.cutPlate(upper, outline([2]float64{0, .006}, [2]float64{.184, .006}, [2]float64{.200, .050}, [2]float64{.176, .222}, [2]float64{.128, .262}, [2]float64{.018, .232}, [2]float64{0, .200}), plateCut{thick: .020, bevel: .007, open: true}, turretSteel, fitSmooth, fitSmooth)
	b.cutPlate(skirt, outline([2]float64{0, -.084}, [2]float64{.036, -.110}, [2]float64{.150, -.110}, [2]float64{.184, -.066}, [2]float64{.184, -.006}, [2]float64{0, -.006}), plateCut{thick: .020, bevel: .007, open: true}, turretDark, fitSmooth, fitSmooth)
	b.pipe([]worldModelPoint{knee.point(side*.006, 0, .014), knee.point(side*.178, 0, .014)}, .011, 6, shipBrass, fitTube)
	warning := skirt.move(side*.093, -.050, .020)
	b.pad(warning, .156, .044, .008, .003, shipHazard, fitSmooth)
	for _, x := range [3]float64{-.052, 0, .052} {
		b.shape(warning.move(side*x, 0, .0098), outline([2]float64{-.022, -.018}, [2]float64{-.002, -.018}, [2]float64{.022, .018}, [2]float64{.002, .018}), [3]int{30, 32, 36}, fitMatte)
	}
	panel := upper.move(side*.090, .116, .020)
	b.pad(panel, .150, .170, .010, .005, turretPlate, fitPaint)
	if side > 0 {
		b.turretTally(panel.move(0, 0, .0118))
	} else { // the sight: a pane behind a slot under its own brow
		slot := panel.move(0, .034, .010)
		b.turretSlot(slot, .084, .030)
		b.lampPane(slot.point(0, 0, .0110), worldModelPoint{}.along(slot.u, .030), worldModelPoint{}.along(slot.v, .005), turretEye)
		b.pad(slot.move(0, .031, 0), .110, .016, .024, .003, turretSteel, fitSmooth)
		b.pad(panel.move(0, -.042, .010), .090, .046, .006, .003, turretSteel, fitLouvre)
	}
	if b.coarse {
		return
	}
	for _, at := range [3][2]float64{{.036, .217}, {.126, .234}, {.183, .052}} {
		b.nut(upper.move(side*at[0], at[1], .020), .010, .009, shipBrass)
	}
	// Two ribs stiffen it behind.
	behind := upper.back()
	b.pad(behind.move(-side*.092, .176, 0), .150, .022, .014, .005, turretDark, fitTube)
	b.pad(behind.move(-side*.092, .104, 0), .160, .022, .014, .005, turretDark, fitTube)
}

// turretTally are the shields of the knights it has shot, painted on the plate.
func (b *worldModelBuilder) turretTally(m mount) {
	red, blue, bone, green := [3]int{164, 42, 34}, [3]int{52, 84, 150}, [3]int{206, 196, 168}, [3]int{62, 112, 66}
	for i, c := range [5][2][3]int{{red, bone}, {blue, bone}, {green, bone}, {red, blue}, {bone, red}} {
		at := m.move(-.042+.042*float64(i%3), .034-.056*float64(i/3), 0)
		const w, h = .016, .022
		b.shape(at, [][2]float64{{0, -h}, {0, .7 * h}, {-w, .7 * h}, {-w, -.1 * h}}, c[0], fitMatte)
		b.shape(at, [][2]float64{{0, -h}, {w, -.1 * h}, {w, .7 * h}, {0, .7 * h}}, c[1], fitMatte)
	}
}

// turretSensor is the hooded eye over the barrels, and the aerials.
func (b *worldModelBuilder) turretSensor() {
	b.wedge(level(worldModelPoint{.034, 0, .745}, 0), .070, .066, .050, .060, .040, false, turretDark, fitSmooth, fitSmooth)
	b.brick(facing(worldModelPoint{-.030, 0, .826}, 0), .112, .082, .100, .012, turretSteel, fitSmooth)
	eye := facing(worldModelPoint{.070, -.016, .824}, 0)
	b.turnedOr(eye, [][2]float64{{.037, 0}, {.037, .014}, {.029, .022}, {0, .022}}, [][2]float64{{.035, 0}, {.035, .022}, {0, .022}}, fullOr(b, 10, 6), turretDark, fitTube)
	b.lens(eye.point(0, 0, .0235), worldModelPoint{}.along(eye.u, .026), worldModelPoint{}.along(eye.v, .026), .012, fullOr(b, 10, 6), turretEye)
	b.wedge(facing(worldModelPoint{.052, 0, .8725}, 0), .126, .011, .110, .009, .046, true, turretDark, fitTube, fitTube)
	// The tall aerial carries a pennon from the lists.
	foot := level(worldModelPoint{-.060, -.152, .738}, 0)
	b.pipe([]worldModelPoint{foot.at, foot.point(0, -.020, .262)}, .0060, 5, shipRubber, fitTube)
	fly := worldModelPoint{-.62, -.78, 0}
	for i, c := range [2][3]int{{172, 40, 34}, {214, 204, 176}} {
		cloth := func(s, t float64) worldModelPoint { // s along the pennon, t up this half of it
			edge := 1 - float64(i) - (1 - t) // from its middle, in halves of its width
			part := .38 * math.Max(0, s-.45) * (.5 - float64(i))
			high := .212 + .036*edge*(1-.55*s) + .12*part - .030*s*s
			p := foot.point(0, -.0165, high).along(fly, .007+.185*s)
			return p.along(worldModelPoint{fly.y, -fly.x, 0}, .018*math.Sin(6*s)*s)
		}
		tail := fullOr(b, 4, 2)
		b.skin(tail, 1, cloth, c, fitMatte)
		b.skin(tail, 1, func(s, t float64) worldModelPoint { return cloth(1-s, t) }, c, fitMatte)
	}
	if !b.coarse {
		b.nut(eye.move(.050, .010, 0), .014, .012, shipBrass)
		b.pipe([]worldModelPoint{{-.060, .152, .738}, {-.078, .152, .900}}, .0055, 4, shipRubber, fitTube)
	}
}

// turretCluster are the barrels between their clamps, turning as one.
func (b *worldModelBuilder) turretCluster() {
	at := func(x float64) mount { return facing(worldModelPoint{x, 0, turretAxis}, 0) }
	const rear, middle, front = .132, .345, .530
	rim := fullOr(b, 12, 8)
	b.turned(at(middle), [][2]float64{{0, 0}, {.078, 0}, {.078, .024}, {0, .024}}, rim, shipBrass, fitTube)
	b.turnedOr(at(front), [][2]float64{{0, 0}, {.078, 0}, {.078, .018}, {.072, .024}, {0, .024}}, [][2]float64{{0, 0}, {.078, 0}, {.078, .024}, {0, .024}}, rim, shipBrass, fitTube)
	// The flats of a barrel face its neighbours', so that a plane parts them.
	sides, turn, fat := fullOr(b, 6, 4), fullOr(b, math.Pi/6, math.Pi/4), fullOr(b, 1, 1.12)
	for i := range turretBarrels {
		sn, cs := math.Sincos(mathutil.RingAngle(i, turretBarrels) + math.Pi/2) // one lies on top
		on, done := func(x float64) mount { return at(x).move(turretCircle*cs, turretCircle*sn, 0).spin(turn) }, b.partsTo(5)
		breech := [][2]float64{{.0225, 0}, {.0225, .060}, {.0175, .070}, {.0175, middle - rear - .018}}
		if b.coarse {
			breech = [][2]float64{{.0190 * fat, 0}, {.0190 * fat, middle - rear - .018}}
		}
		b.turned(on(middle+.024), [][2]float64{{.0165 * fat, 0}, {.0165 * fat, front - middle - .024}}, sides, turretSteel, fitTube)
		b.turned(on(front+.024), [][2]float64{{.0215 * fat, 0}, {.0215 * fat, turretMuzzle - front - .024}, {0, turretMuzzle - front - .024}}, sides, turretSteel, fitLouvre)
		b.shape(on(turretMuzzle+.0015), ringCorners(.0135, fullOr(b, 7, 4)), [3]int{8, 9, 11}, fitMatte)
		b.turned(on(rear+.018), breech, sides, turretSteel, fitTube)
		done()
	}
	if !b.coarse {
		b.turned(at(rear), [][2]float64{{0, 0}, {.074, 0}, {.074, .018}, {0, .018}}, rim, turretDark, fitTube)
		b.nut(at(front+.024), .025, .018, turretDark)
		b.bolts(at(front+.024).spin(math.Pi/turretBarrels), turretBarrels, .061, .008, turretDark)
	}
}

// turretFire is the flash at the upper barrel: crossed tongues, and a star to
// whoever looks down it. Each reaches to the middle only: none cuts another.
func (b *worldModelBuilder) turretFire() {
	const from, wide, tip = turretMuzzle, turretMuzzle + .036, .830
	pale, amber, white := [3]int{255, 196, 96}, [3]int{255, 150, 52}, [3]int{255, 214, 140}
	for i := range 6 {
		sn, cs := math.Sincos(mathutil.RingAngle(i, 6))
		at := func(x, r, aside float64) worldModelPoint {
			return worldModelPoint{x, r*cs - aside*sn, turretAxis + turretCircle + r*sn + aside*cs}
		}
		b.surfaceQuad([4]worldModelPoint{at(from, 0, 0), at(wide, 0, 0), at(wide, .075, 0), at(from, .035, 0)}, [4][2]float64{{0, .5}, {.5, .5}, {.5, 1}, {0, 1}}, pale, worldGlow)
		b.surfaceQuad([4]worldModelPoint{at(wide, 0, 0), at(tip, 0, 0), at(tip, .012, 0), at(wide, .075, 0)}, [4][2]float64{{.5, .5}, {1, .5}, {1, .7}, {.5, 1}}, amber, worldGlow)
		b.surfaceQuad([4]worldModelPoint{at(wide, 0, 0), at(wide, .034, -.020), at(wide, .100, 0), at(wide, .034, .020)}, [4][2]float64{{0, .5}, {.3, .1}, {1, .5}, {.3, .9}}, white, worldGlow)
	}
}
