package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// How the desk is laid out, in radians and model units. Heights are over the
// ground; depths are out from the edge of a wing's shelf, so most are negative.
const (
	deskTurn = .72   // how far a wing turns from the next
	deskLean = .60   // how far the charts lean back from upright
	deskSkew = .2239 // how far the joint between two wings runs in, off straight back

	deskFront  = .375 // where the middle shelf ends, out from the middle of the tile
	deskMiddle = .280 // half the middle wing's front
	deskSide   = .209 // half a side wing's front
	deskFrame  = .028 // how thick the frame on a side wing's outer end is

	deskBack  = -.340
	deskCase  = -.055 // the front of the cabinets
	deskShelf = .405  // the height of the shelf's underside
	deskEdge  = .448  // and of its edge, where the keys begin
	deskFoot  = .500  // where the chart's slope begins: its height
	deskSlope = -.123 // and depth
	deskRim   = .022  // round a chart
	deskHood  = .042  // how thick the hood is

	deskGlobeAt = -.130 // where the globe stands, out from the middle of the tile
	deskClaw    = .656  // the top of its stand, under the claw
)

// buildHelmModel is a watch desk in three wings round its keeper's place: a
// chart on each slope, keys under it, and a globe of the world in the crook.
// The slopes lean to whoever walks up to it.
func buildHelmModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	wings := [3]deskWing{deskWingAt(-1), deskWingAt(0), deskWingAt(1)}
	b.deskPartings(wings)
	for _, w := range wings {
		b.deskBody(w, steel)
		b.deskCabinet(w, steel, lamp)
		b.deskKeys(w, steel, lamp)
		b.deskChart(w, steel, lamp)
	}
	b.deskRail(wings, steel)
	b.deskCables(wings, steel)
	shelf := func(w deskWing, x float64) mount { return w.move(x, w.head+deskHood, -.225) }
	b.bottledShip(shelf(wings[2], .070))
	b.sextant(shelf(wings[0], -.080))
	b.deskGlobe(level(worldModelPoint{deskGlobeAt, 0, 0}, 0), steel, lamp)
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// deskWing is a wing of the desk, a mount on the ground under its shelf's edge.
// from and to are its ends along x, side is which way it stands from the middle
// one, head and brow are how high the slope ends and how deep.
type deskWing struct {
	mount
	from, to         deskEnd
	side, head, brow float64
}

// deskEnd is an end of a wing: at along its shelf's edge, and run further for
// each step out from it.
type deskEnd struct{ at, run float64 }

func (e deskEnd) x(out float64) float64 { return e.at + e.run*out }

// deskWingAt is the wing to this side, -1 or 1, or 0 for the middle one, which
// is wider and stands over the others.
func deskWingAt(side float64) deskWing {
	run := math.Tan(deskSkew)
	w := deskWing{facing(worldModelPoint{deskFront, 0, 0}, 0), deskEnd{-deskMiddle, -run}, deskEnd{deskMiddle, run}, side, .710, 0}
	if side != 0 {
		// Its inner end lies along the middle wing's, its outer one is square.
		w.mount = facing(worldModelPoint{deskFront, side * deskMiddle, 0}, side*deskTurn).move(side*deskSide, 0, 0)
		w.from, w.to, w.head = deskEnd{at: -deskSide}, deskEnd{at: deskSide}, .670
		run = math.Tan(deskTurn - deskSkew)
		if side > 0 {
			w.from.run = -run
		} else {
			w.to.run = run
		}
	}
	w.brow = deskSlope - (w.head-deskFoot)*math.Tan(deskLean)
	return w
}

// between is the wing cut to a length of it, both ends square.
func (w deskWing) between(x0, x1 float64) deskWing {
	w.from, w.to = deskEnd{at: min(x0, x1)}, deskEnd{at: max(x0, x1)}
	return w
}

// deck is a mount on the wing's sloping shelf, y in from its edge.
func (w deskWing) deck() mount {
	return w.move(0, deskEdge, -.008).tip(math.Pi/2 - math.Atan2(deskFoot-deskEdge, -.008-deskSlope))
}

// slope is a mount at the foot of the wing's charts, y up along them.
func (w deskWing) slope() mount { return w.move(0, deskFoot, deskSlope).tip(deskLean) }

// deskPartings are the planes between the wings and the globe, and between the
// storeys of each wing.
func (b *worldModelBuilder) deskPartings(wings [3]deskWing) {
	for _, w := range [2]deskWing{wings[0], wings[2]} {
		b.partingOn(facing(worldModelPoint{deskFront, w.side * deskMiddle, .5}, w.side*(math.Pi/2+deskSkew)).move(w.side*.3, 0, 0))
	}
	b.partingOn(wings[1].move(0, .5, deskBack))
	// Under the claw, and through the middle of the globe.
	b.partingOn(level(worldModelPoint{deskGlobeAt, 0, deskClaw}, 0))
	b.partingOn(facing(worldModelPoint{deskGlobeAt, 0, .85}, 0))
	for _, w := range wings {
		b.partingOn(w.move(0, deskShelf, -.1).tip(math.Pi / 2))
		b.partingOn(w.move(0, w.head, -.2).tip(math.Pi / 2))
		b.partingOn(w.move(0, w.head+deskHood, -.2).tip(math.Pi / 2))
		// Half way between the deck and the slope.
		b.partingOn(w.move(0, deskFoot, deskSlope).tip(-.70))
	}
}

// deskBar lays a solid from end to end of a wing. section goes round it as corners
// (height, out): up the front, back over the top, down the back. Short edges
// are lit as the rounding between their neighbours; those listed in hidden are
// covered by what stands there.
func (b *worldModelBuilder) deskBar(w deskWing, section [][2]float64, col [3]int, look int, hidden ...int) {
	const cut = .022
	b.nextPart()
	n := len(section)
	var left, right []worldModelPoint
	low, high := section[0], section[0]
	for _, c := range section {
		left, right = append(left, w.point(w.from.x(c[1]), c[0], c[1])), append(right, w.point(w.to.x(c[1]), c[0], c[1]))
		for k := range c {
			low[k], high[k] = min(low[k], c[k]), max(high[k], c[k])
		}
	}
	outs := make([]worldModelPoint, n)
	for i := range n {
		outs[i] = right[i].minus(left[i]).cross(left[(i+1)%n].minus(left[i])).unit()
	}
	for i := range n {
		j := (i + 1) % n
		p := []worldModelPoint{left[i], right[i], right[j], left[j]}
		if slices.Contains(hidden, i) {
			b.bury(p...)
			continue
		}
		size := [2]float64{(pointGap(p[0], p[1]) + pointGap(p[2], p[3])) / 4, pointGap(left[i], left[j]) / 2}
		var round []worldModelPoint
		face := look
		if 2*size[1] < cut {
			a, c := outs[(i+n-1)%n], outs[j]
			round, face = []worldModelPoint{a, a, c, c}, fitSmooth
		}
		b.fitted(p, fitCorners, round, size, col, face)
	}
	flank := [2]float64{(high[1] - low[1]) / 2, (high[0] - low[0]) / 2}
	at := make([][2]float64, n)
	for i, c := range section {
		at[i] = [2]float64{(c[1] - (high[1]+low[1])/2) / flank[0], (c[0] - (high[0]+low[0])/2) / flank[1]}
	}
	b.fitted(left, at, nil, flank, col, look)
	slices.Reverse(at)
	for i := range at {
		at[i][0] *= -1
	}
	b.fitted(reversed(right), at, nil, flank, col, look)
}

// deskBezel is a frame of four mitred lengths round an opening w by h, rim wide,
// its lips sloping up to lift.
func (b *worldModelBuilder) deskBezel(m mount, w, h, rim, lift float64, col [3]int) {
	// A length's section, from its outer foot over the crest to the inner one.
	section := [4][2]float64{{rim, 0}, {.72 * rim, lift}, {.30 * rim, lift}, {0, 0}}
	flat := b.coarse && lift <= 1.2*coarseCut
	if flat {
		section[1][0], section[2][0] = rim, 0
	}
	for i := range 4 {
		b.nextPart()
		side := m.spin(float64(i) * math.Pi / 2)
		half, off := w/2, h/2
		if i%2 == 1 {
			half, off = off, half
		}
		var ends [2][]worldModelPoint
		for _, s := range section {
			ends[0] = append(ends[0], side.point(-half-s[0], -off-s[0], s[1]))
			ends[1] = append(ends[1], side.point(half+s[0], -off-s[0], s[1]))
		}
		for k := range 3 {
			if flat && k != 1 {
				continue
			}
			p := []worldModelPoint{ends[0][k], ends[1][k], ends[1][k+1], ends[0][k+1]}
			b.flat(p, nil, col, fitSmooth)
		}
		if flat {
			continue
		}
		b.bury(ends[0][3], ends[1][3], ends[1][0], ends[0][0])
		b.bury(ends[0]...)
		b.bury(reversed(ends[1])...)
	}
}

// deskRing is a flat ring about the mount from one radius to another, thick to
// either side of it, its marks counted along it. It is cut like a camera's iris:
// each length ends on the line of the next one's inner side, so the face tree
// takes them off what the ring holds one by one, whole.
func (b *worldModelBuilder) deskRing(m mount, in, out, thick float64, steps int, col [3]int, look int) {
	if b.coarse {
		defer b.partsTo(steps)()
		steps = 12
	}
	step := 2 * math.Pi / float64(steps)
	ahead := math.Acos(in / out)
	type corner struct {
		at   worldModelPoint
		turn float64
	}
	for i := range steps {
		b.nextPart()
		// The way its inner side faces; one length's outer side lies lowest.
		a := float64(i)*step - math.Pi/2 - ahead + step/2
		at := func(turn, r, z float64) corner {
			s, c := math.Sincos(turn)
			return corner{m.point(r*c, r*s, z), turn / math.Pi}
		}
		var p [2][3]corner // the two flat sides: its inner corner, and the ends of its outer side
		for k, z := range [2]float64{-thick, thick} {
			p[k] = [3]corner{at(a-step/2, in/math.Cos(step/2), z), at(a-step+ahead, out, z), at(a+ahead, out, z)}
		}
		face := func(wide float64, corners ...corner) {
			points, uv := make([]worldModelPoint, len(corners)), make([][2]float64, len(corners))
			for k, c := range corners {
				points[k], uv[k] = c.at, [2]float64{c.turn, 0}
			}
			b.fitted(points, uv, nil, [2]float64{math.Pi * out, wide}, col, look)
		}
		face((out-in)/2, p[1][0], p[1][1], p[1][2])
		face((out-in)/2, p[0][2], p[0][1], p[0][0])
		face(thick, p[0][1], p[0][2], p[1][2], p[1][1])
		face(thick, p[0][2], p[0][0], p[1][0], p[1][2])
		b.bury(p[0][0].at, p[0][1].at, p[1][1].at, p[1][0].at)
	}
}

// deskLampRing is a circle of light on a chart, wide across.
func (b *worldModelBuilder) deskLampRing(m mount, r, wide float64, sides int, lamp [3]int) {
	at := func(i int, r float64) worldModelPoint {
		s, c := math.Sincos(mathutil.RingAngle(i%sides, sides))
		return m.point(r*c, r*s, 0)
	}
	for i := range sides {
		b.surfaceQuad([4]worldModelPoint{at(i, r), at(i+1, r), at(i+1, r-wide), at(i, r-wide)}, coreFaceUV, lamp, worldLamp)
	}
}

// deskBody is a wing's own masses: kick recess, cabinet, shelf, slope, hood,
// and the frame that closes a side wing's outer end.
func (b *worldModelBuilder) deskBody(w deskWing, steel [3]int) {
	const back = deskBack
	dark := shadeRGB(steel, .60)
	b.deskBar(w, [][2]float64{{0, -.125}, {.05, -.125}, {.05, back + .01}, {0, back + .01}}, dark, fitWorn, 1, 3)
	b.deskBar(w, [][2]float64{{.05, deskCase}, {deskShelf, deskCase}, {deskShelf, back}, {.05, back}}, steel, fitPaint, 1, 3)
	b.deskBar(w, [][2]float64{{deskShelf, 0}, {deskEdge - .008, 0}, {deskEdge, -.008}, {deskFoot, deskSlope}, {deskFoot, back}, {deskShelf, back}}, shadeRGB(steel, 1.08), fitSmooth, 3, 5)
	b.deskBar(w, [][2]float64{{deskFoot, deskSlope}, {w.head, w.brow}, {w.head, back}, {deskFoot, back}}, steel, fitPaint, 1, 3)
	hood := w
	if s := w.side; s != 0 {
		const proud = .008
		c := w.between(s*deskSide, s*(deskSide+deskFrame))
		frame := shadeRGB(steel, .80)
		b.deskBar(c, [][2]float64{{0, deskCase + .010}, {deskShelf, deskCase + .010}, {deskShelf, back - proud}, {0, back - proud}}, frame, fitWorn, 1, 3)
		b.deskBar(c, [][2]float64{{deskShelf, proud}, {deskEdge, proud}, {deskEdge + .010, -.004}, {deskFoot + proud, deskSlope}, {deskFoot + proud, back - proud}, {deskShelf, back - proud}}, frame, fitWorn, 3)
		b.deskBar(c, [][2]float64{{deskFoot + proud, deskSlope + .010}, {w.head, w.brow + .015}, {w.head, back - proud}, {deskFoot + proud, back - proud}}, frame, fitWorn, 1, 3)
		if s > 0 {
			hood.to.at += deskFrame + .010
		} else {
			hood.from.at -= deskFrame + .010
		}
	}
	const over, tall = .090, deskHood
	lip := w.brow + over
	b.deskBar(hood, [][2]float64{{w.head, lip - .006}, {w.head + .006, lip}, {w.head + tall - .008, lip}, {w.head + tall, lip - .008}, {w.head + tall, back}, {w.head, back}}, shadeRGB(steel, 1.05), fitPaint)
	brow := w.move(0, w.head+(tall-.002)/2, lip)
	for _, x := range [2]float64{hood.from.x(lip) + .020, hood.to.x(lip) - .020} {
		b.pad(brow.move(x, 0, 0), .030, .026, .009, .004, dark, fitCast)
	}
	if w.side == 0 {
		b.pad(brow, .128, .024, .005, .002, shipBrass, fitBrass)
		b.plate(brow.move(0, 0, .0065), .092, .014, shipInk, fitStencil)
	}
}

// deskCabinet is what the wing wears under its shelf: louvres between posts in
// the middle, a door on one side, a valve and a pipe on the other.
func (b *worldModelBuilder) deskCabinet(w deskWing, steel, lamp [3]int) {
	dark, brass, red := shadeRGB(steel, .60), shipBrass, [3]int{150, 40, 32}
	face := w.move(.020*w.side, 0, deskCase)
	wide := .30
	if w.side == 0 {
		face, wide = w.move(0, 0, deskCase), .36
	}
	// A lit slot under the shelf, and a scuffed plate where boots reach.
	slot := face.move(0, .366, 0)
	b.upClose(func() { b.deskBezel(slot, wide, .012, .010, .008, dark) })
	b.lampPane(slot.move(0, 0, .002).at, worldModelPoint{}.along(slot.u, wide/2), worldModelPoint{}.along(slot.v, .006), lamp)
	b.pad(face.move(0, .078, 0), wide+.02, .044, .008, .003, shadeRGB(steel, .72), fitWorn)
	switch w.side {
	case 0:
		vent := face.move(0, .222, 0)
		const w0, h0 = .330, .186
		b.deskBezel(vent, w0, h0, .020, .013, shadeRGB(steel, .85))
		b.plate(vent.move(0, 0, .0015), w0, h0, shadeRGB(steel, .40), fitSunk)
		for k := range 5 {
			b.pad(vent.move(0, (float64(k)-2)*.036, .0015), w0-.012, .029, .012, .011, shadeRGB(steel, .92), fitSmooth)
		}
		for _, x := range [2]float64{-1, 1} { // posts under the shelf's corners, on their feet
			b.block(face.move(x*.226, (deskShelf+.05)/2, 0), .052, deskShelf-.05, .038, .010, shadeRGB(steel, .76), fitPaint)
			b.pad(level(w.point(x*.226, 0, -.066), 0), .078, .116, .05, .012, dark, fitCast)
		}
	case 1:
		door := face.move(0, .222, 0)
		b.pad(door, .270, .220, .010, .005, shadeRGB(steel, 1.10), fitPaint)
		b.upClose(func() {
			for _, y := range [2]float64{-.070, .070} { // a hinge and a quarter turn catch
				b.pad(door.move(-.145, y, 0), .026, .046, .016, .006, dark, fitCast)
				at := door.move(.108, y, .010)
				b.nut(at, .015, .006, brass)
				b.pad(at.move(0, 0, .006).spin(.5*y/.07), .011, .036, .008, .003, brass, fitTube)
			}
		})
		b.plate(door.move(-.02, .035, .012), .150, .046, shipLetters, fitStencil)
		b.pad(door.move(-.02, -.055, .010), .120, .056, .005, .003, dark, fitGrille)
	case -1:
		// A pipe and a cable from flange to flange.
		lay := func(x, r float64, col [3]int, look int) {
			const low, high = .125, .325
			for _, y := range [2]float64{low - .011, high + .011} {
				b.pad(face.move(x, y, 0), 3*r, .022, .022+r, .004, dark, fitSmooth)
			}
			b.conduit(w.out, []worldModelPoint{face.point(x, low, .020), face.point(x, high, .020)}, r, .020, .15, 7, col, dark, look)
		}
		lay(-.115, .013, brass, fitTube)
		b.upClose(func() { lay(-.065, .009, shipRubber, fitHose) })
		valve := face.move(.055, .222, 0)
		b.pad(valve, .110, .110, .012, .007, dark, fitPaint)
		b.turned(valve.move(0, 0, .012), [][2]float64{{.020, 0}, {.017, .010}, {.008, .012}, {.008, .030}, {0, .030}}, 8, brass, fitTube)
		b.deskWheel(valve.move(0, 0, .036), red)
		// The number on the frame.
		flank := facing(w.point(-deskSide-deskFrame, .300, -.190), -deskTurn-math.Pi/2)
		b.plate(flank.move(0, 0, .0018), .150, .050, shipLetters, fitStencil)
		b.pad(flank.move(0, -.150, 0), .130, .110, .009, .005, steel, fitLouvre)
	}
}

// deskWheel is a hand wheel about the end of its spindle.
func (b *worldModelBuilder) deskWheel(m mount, col [3]int) {
	const steps, radius, r = 10, .044, .0062
	if b.coarse {
		defer b.partsTo(steps + 3)()
		b.hoop(m, radius, r, 6, 3, col, fitSmooth)
		return
	}
	b.hoop(m, radius, r, steps, 5, col, fitSmooth)
	m.around(3, 0, .4, func(_ int, at mount) {
		b.pipe([]worldModelPoint{at.point(0, 0, .0085), at.point(0, 0, .0355)}, .0045, 4, col, fitSmooth)
	})
}

// deskKeys is what lies under the keeper's hands.
func (b *worldModelBuilder) deskKeys(w deskWing, steel, lamp [3]int) {
	dark, brass, ivory := shadeRGB(steel, .60), shipBrass, shipNickel
	deck := w.deck().move(0, .062, 0)
	switch w.side {
	case 0:
		b.pad(deck.move(-.055, 0, 0), .176, .072, .010, .004, dark, fitKeys)
		b.deskPalm(deck.move(.100, 0, 0), .104, .096, lamp)
		// A ball the size of a fist, half sunk in its collar.
		ball := deck.move(.206, 0, 0)
		b.turned(ball, [][2]float64{{.038, 0}, {.036, .009}, {.027, .013}, {0, .013}}, 12, brass, fitTube)
		b.dome(ball.move(0, 0, .013), .023, .018, 3, 10, ivory, fitMatte)
		// Two levers in their slots.
		box := deck.move(-.203, 0, 0)
		b.pad(box, .078, .096, .012, .005, dark, fitPaint)
		b.partingOn(box.move(.043, 0, .03).side(0))
		b.partingOn(box.move(0, 0, .03).side(0))
		for k, x := range [2]float64{-.018, .018} {
			at := box.move(x, 0, .012)
			b.plate(at.move(0, 0, .0015), .010, .070, [3]int{14, 18, 22}, fitSunk)
			stick := at.move(0, .012-.030*float64(k), .0036).tip(.30 - .75*float64(k))
			b.pipe([]worldModelPoint{stick.point(0, 0, 0), stick.point(0, 0, .046)}, .0042, 5, ivory, fitTube)
			b.turned(stick.move(0, 0, .046), [][2]float64{{.005, 0}, {.012, .007}, {.012, .014}, {.006, .020}, {0, .020}}, 7, [2][3]int{{168, 40, 32}, brass}[k], fitSmooth)
		}
	case 1:
		b.deskPalm(deck.move(-.080, 0, 0), .104, .096, lamp)
		b.pad(deck.move(.165, 0, 0), .060, .070, .006, .003, dark, fitGrille)
		b.upClose(func() {
			for k := range 3 {
				knob := deck.move(.012+.046*float64(k), .014*float64(k%2), 0)
				b.turned(knob, [][2]float64{{.020, 0}, {.0145, .007}, {.013, .021}, {0, .021}}, 8, [2][3]int{dark, brass}[k%2], fitSmooth)
				b.plate(knob.spin(.9-.8*float64(k)).move(0, .005, .0225), .0035, .013, ivory, fitMatte)
			}
		})
	case -1:
		b.switchPlate(deck.move(-.115, 0, 0), .150, .070, 4, 0)
		// A red button, its cover flipped open.
		cell := deck.move(.005, 0, 0)
		b.pad(cell, .062, .070, .006, .003, shipHazard, fitHazard)
		b.drum(cell.move(0, -.008, .006), .017, .010, .004, 9, [3]int{176, 36, 28}, fitSmooth)
		b.wedge(cell.move(0, .026, .006).tip(-.35), .050, .008, .046, .006, .044, false, shadeRGB(brass, .8), fitSmooth, fitSmooth)
		b.pad(deck.move(.100, 0, 0), .098, .072, .010, .004, dark, fitKeys)
	}
}

// deskPalm is a brass plate cut for a hand with three fingers, a light where
// each ends.
func (b *worldModelBuilder) deskPalm(m mount, w, h float64, lamp [3]int) {
	b.pad(m, w, h, .008, .003, shipBrass, fitBrass)
	cut, floor := m.move(0, -.17*h, .0095), [3]int{22, 30, 36}
	r := .235 * w
	b.shape(cut, [][2]float64{{-.8 * r, -r}, {.8 * r, -r}, {1.15 * r, 0}, {.95 * r, .75 * r}, {-.95 * r, .75 * r}, {-1.15 * r, 0}}, floor, fitSunk)
	for k := -1; k <= 1; k++ {
		f := cut.move(.72*r*float64(k), .85*r, 0).spin(-.38 * float64(k))
		x, long := .28*r, .42*h
		b.shape(f, [][2]float64{{-.8 * x, 0}, {.8 * x, 0}, {x, .8 * long}, {.5 * x, long}, {-.5 * x, long}, {-x, .8 * long}}, floor, fitSunk)
		tip := f.move(0, .80*long, .0015)
		b.lampPane(tip.at, worldModelPoint{}.along(tip.u, .55*x), worldModelPoint{}.along(tip.v, .55*x), lamp)
	}
}

// deskChart is a wing's slope: its chart sunk in a bezel under a row of lamps.
func (b *worldModelBuilder) deskChart(w deskWing, steel, lamp [3]int) {
	dark, amber, white := shadeRGB(steel, .60), shipAmber, [3]int{190, 250, 240}
	rim := shadeRGB(steel, .85)
	wide, high, x := .215, .138, w.side*.066
	if w.side == 0 {
		wide, high, x = .275, .182, .052
	}
	chart := w.slope().move(x, deskRim+high/2+.002, 0)
	b.deskBezel(chart, wide, high, deskRim, .014, rim)
	glass := chart.move(0, 0, .002)
	b.screenPane(glass.at, worldModelPoint{}.along(chart.u, wide/2), worldModelPoint{}.along(chart.v, high/2), lamp, worldScreen, int(w.side)+1)
	b.upClose(func() {
		for _, c := range fitCorners {
			b.plate(chart.move(c[0]*(wide+deskRim)/2, c[1]*(high+deskRim)/2, .0155), .017, .017, rim, fitCast)
		}
	})
	// Signal lamps over it.
	row := chart.move(0, high/2+deskRim+.012, 0)
	n := int(wide/.040) + 1
	b.pad(row, wide+.02, .017, .006, .003, dark, fitSmooth)
	for k := range n {
		at := row.move((float64(k)-float64(n-1)/2)*.040, 0, .0065)
		tone := [5][3]int{lamp, amber, lamp, {236, 70, 52}, {120, 232, 120}}[(k*3+int(w.side)+1)%5]
		u, v := worldModelPoint{}.along(at.u, .0055), worldModelPoint{}.along(at.v, .0055)
		if b.coarse {
			b.lampPane(at.at, u, v, tone)
			continue
		}
		b.lens(at.at, u, v, .003, 6, tone)
	}
	mark := glass.move(0, 0, .002)
	switch w.side {
	case 0:
		// The boats off Seabright.
		for _, p := range [3][3]float64{{-.060, -.038, .7}, {-.022, .010, .5}, {.066, -.020, 1.1}} {
			boat := mark.move(p[0], p[1], 0).spin(p[2])
			hull := [5]worldModelPoint{boat.point(.013, 0, 0), boat.point(.002, .0050, 0), boat.point(-.010, .0040, 0), boat.point(-.010, -.0040, 0), boat.point(.002, -.0050, 0)}
			for k := range 3 {
				b.surfaceTriangle([3]worldModelPoint{hull[0], hull[k+1], hull[k+2]}, [3][2]float64{{.8, .5}, {.8, .5}, {.8, .5}}, amber, worldLamp)
			}
		}
		dial := w.slope().move(-.176, .150, 0)
		b.gauge(dial, .043)
		b.switchPlate(dial.move(0, -.100, 0), .092, .058, 0, 3)
	case 1:
		// The Mage Tower from above: its wall, its turrets and its stair.
		b.deskLampRing(mark.move(-.010, 0, 0), .044, .0030, 12, white)
		b.deskLampRing(mark.move(-.010, 0, 0), .024, .0022, 8, white)
		for k := range 4 {
			at := mark.move(-.010, 0, 0).spin(math.Pi/4+mathutil.RingAngle(k, 4)).move(.044, 0, 0)
			b.lampPane(at.at, worldModelPoint{}.along(at.u, .007), worldModelPoint{}.along(at.v, .007), white)
		}
	}
}

// deskRail is the handrail before the shelves, on its brackets.
func (b *worldModelBuilder) deskRail(wings [3]deskWing, steel [3]int) {
	const off, r, high = .042, .0105, .424
	left, middle, right := wings[0], wings[1], wings[2]
	end := deskSide - .025
	corner := deskMiddle + off*math.Tan(deskTurn/2)
	path := []worldModelPoint{left.point(-end, high, 0), left.point(-end, high, off), middle.point(-corner, high, off), middle.point(corner, high, off), right.point(end, high, off), right.point(end, high, 0)}
	b.pipe(bent(path, .030, 2), r, 7, shipBrass, fitTube)
	b.upClose(func() {
		for i, w := range wings {
			for _, x := range [3][2]float64{{-.060, .110}, {-.170, .170}, {-.110, .060}}[i] {
				b.pad(w.move(x, high, 0), .034, .034, off-r-.0005, .010, shadeRGB(steel, .60), fitSmooth)
			}
		}
	})
}

// deskGlobe is the globe of the world on its stand, held in a claw of three
// fingers inside a graduated ring.
func (b *worldModelBuilder) deskGlobe(m mount, steel, lamp [3]int) {
	const mid, r, in, out = .848, .128, .131, .152
	dark := shadeRGB(steel, .70)
	b.deskWorld(m.move(0, 0, mid), r, 16, 8, lamp)
	b.deskRing(mount{m.point(0, .005, mid), m.u, m.out, worldModelPoint{}.along(m.v, -1)}, in, out, .005, 20, shipBrass, fitHose)
	b.wedge(m.move(0, .010, deskClaw), .034, .020, .028, .014, mid-out-deskClaw, false, shipBrass, fitTube, fitTube)
	m.around(3, 0, -math.Pi/2, func(_ int, f mount) {
		b.sweep(bent([]worldModelPoint{f.point(0, deskClaw, .036), f.point(0, deskClaw+.022, .042), f.point(0, .715, .146), f.point(0, .826, .141)}, .04, 1), func(t float64) float64 { return .011 - .006*t }, 5, dark, fitTube, false)
	})
	b.turnedOr(m, [][2]float64{{.088, 0}, {.088, .018}, {.034, .046}, {.034, .300}, {.046, .315}, {.046, .345}, {.030, .360}, {.030, .620}, {.050, .640}, {.050, deskClaw}, {0, deskClaw}},
		[][2]float64{{.088, 0}, {.034, .046}, {.030, .620}, {.050, deskClaw}, {0, deskClaw}}, fullOr(b, 10, 7), dark, fitTube)
}

// deskWorld is a globe lit from within: the chart after the desk's three, its
// far half the mirror of the near one.
func (b *worldModelBuilder) deskWorld(m mount, r float64, sides, rings int, lamp [3]int) {
	if b.coarse {
		sides, rings = 12, 5
	}
	at := func(i, k int) (worldModelPoint, [2]float64) {
		lat := math.Pi * (float64(k)/float64(rings) - .5)
		s, c := math.Sincos(mathutil.RingAngle(i%sides, sides))
		return m.point(r*math.Cos(lat)*s, r*math.Cos(lat)*c, r*math.Sin(lat)), [2]float64{3*chartStep + 1.6/math.Pi*math.Asin(s), 1.6 / math.Pi * lat}
	}
	for k := range rings {
		for i := range sides {
			p0, u0 := at(i, k)
			p1, u1 := at(i+1, k)
			p2, u2 := at(i+1, k+1)
			p3, u3 := at(i, k+1)
			b.surfaceTriangle([3]worldModelPoint{p0, p2, p1}, [3][2]float64{u0, u2, u1}, lamp, worldScreen)
			b.surfaceTriangle([3]worldModelPoint{p0, p3, p2}, [3][2]float64{u0, u3, u2}, lamp, worldScreen)
		}
	}
}

// deskCables is what joins the desk to the ship: two cables from the frame of
// one wing into the ground, one from the back to the globe's stand.
func (b *worldModelBuilder) deskCables(wings [3]deskWing, steel [3]int) {
	dark := shadeRGB(steel, .60)
	w := wings[2]
	gland := facing(w.point(deskSide+deskFrame, .300, -.215), deskTurn+math.Pi/2)
	b.pad(gland, .084, .060, .020, .006, dark, fitCast)
	b.pad(level(gland.point(0, -.300, .062), deskTurn+math.Pi/2), .100, .050, .012, .005, dark, fitSmooth)
	lay := func(x float64) {
		b.pipe(bent([]worldModelPoint{gland.point(x, 0, .020), gland.point(x, .010, .066), gland.point(1.3*x, -.288, .060)}, .040, 3), .0105, 6, shipRubber, fitHose)
	}
	lay(-.020)
	b.upClose(func() { lay(.020) })
	// The backs, which the helm shows to its windows.
	rear := facing(wings[1].point(0, 0, deskBack), math.Pi)
	b.pad(rear.move(0, .260, 0), .240, .150, .010, .005, steel, fitLouvre)
	b.pad(rear.move(0, .110, 0), .090, .060, .018, .006, dark, fitCast)
	b.upClose(func() {
		b.pipe(slack(rear.point(0, .110, .018), rear.point(0, .150, .130), .045, 5), .0095, 6, shipRubber, fitHose)
	})
	for _, w := range [2]deskWing{wings[0], wings[2]} {
		b.pad(facing(w.point(.095*w.side, .230, deskBack), math.Pi+deskTurn*w.side), .150, .220, .010, .005, shadeRGB(steel, .92), fitPaint)
	}
}

// bottledShip is a ship in a bottle, off a shelf in Seabright, lying on two
// chocks.
func (b *worldModelBuilder) bottledShip(m mount) {
	const r, axis = .035, .042
	wood, cream := shipWood, [3]int{222, 210, 176}
	flat := mount{m.at, m.u, worldModelPoint{}.along(m.out, -1), m.v}
	for _, x := range [2]float64{-.034, .034} {
		b.pad(flat.move(x, 0, 0), .012, .056, axis-r, .002, shadeRGB(wood, .8), fitSmooth)
	}
	b.upClose(func() {
		b.wedge(flat.move(0, 0, axis-.022), .052, .010, .068, .018, .012, false, wood, fitSmooth, fitSmooth)
		for k, x := range [2]float64{-.014, .014} {
			b.wedge(flat.move(x, 0, axis-.010), .024, .003, .012, .003, .033-.007*float64(k), true, cream, fitMatte, fitMatte)
		}
	})
	at := mount{m.point(-.064, axis, 0), m.v, m.out, m.u}
	green := [3]int{88, 146, 124}
	b.turned(at, [][2]float64{{0, 0}, {.030, 0}, {r, .008}}, 9, green, fitTube)
	// The clear part has an end of glass: closed by buried lids alone, it would
	// pass for a solid, and the face tree drops what stands in one.
	b.turned(at.move(0, 0, .008), [][2]float64{{0, 0}, {r, 0}, {r, .090}}, 9, [3]int{170, 225, 200}, fitGlass)
	b.turned(at.move(0, 0, .098), [][2]float64{{r, 0}, {.013, .028}, {.012, .048}}, 9, green, fitTube)
	b.upClose(func() { b.drum(at.move(0, 0, .146), .011, .016, .003, 6, [3]int{150, 34, 28}, fitMatte) })
}

// sextant is a pilot's, stood up to be looked at.
func (b *worldModelBuilder) sextant(m mount) {
	const r, high = .078, .098
	brass := [3]int{196, 164, 112}
	b.pad(mount{m.at, m.u, worldModelPoint{}.along(m.out, -1), m.v}, .066, .034, high-r-.005, .003, [3]int{120, 84, 52}, fitSmooth)
	rim := func(a, r, z float64) worldModelPoint {
		s, c := math.Sincos(a)
		return m.point(r*s, high-r*c, z)
	}
	arc := make([]worldModelPoint, 6)
	for i := range arc {
		arc[i] = rim(.56*(float64(i)/2.5-1), r, 0)
	}
	b.pipe(arc, .0045, 4, brass, fitTube)
	for _, a := range [2]float64{-.50, .50} {
		b.pipe([]worldModelPoint{rim(a, r-.006, 0), rim(a, .010, 0)}, .0034, 4, brass, fitTube)
	}
	// The arm that swings before them, and the spyglass before that.
	b.partingOn(m.move(0, high/2, .0050))
	b.upClose(func() {
		b.pipe([]worldModelPoint{rim(.16, r+.004, .009), rim(.16, 0, .009)}, .0036, 4, shipNickel, fitTube)
	})
	b.partingOn(m.move(0, high/2, .0130))
	b.upClose(func() {
		b.turned(mount{m.point(-.030, .066, .021), m.v, m.out, m.u}, [][2]float64{{0, 0}, {.007, 0}, {.007, .034}, {.010, .038}, {.010, .056}, {0, .056}}, 7, brass, fitTube)
	})
}
