package game

import (
	"math"
	"slices"
)

// The fittings of the warship's shield: its gates and the switch that shuts
// them. Units are the model's own height unless said otherwise.
const (
	laserGateHeight = 1. // it fills its doorway: a tile wide, a wall high
	laserGateHalf   = .5
	laserPost       = .085 // half of how far a post stands out from the wall
	laserPaneFoot   = .012 // the pane of beams, from the sill to the lintel
	laserPaneTop    = .96
)

// How a post is laid out: heights, depths from its middle along the passage,
// and how far each thing stands out from the wall.
const (
	postFoot   = .112 // the top of the foot block
	postHead   = .855 // the underside of the head block
	postFootY  = .190 // half their depths
	postHeadY  = .175
	postSpineY = .135  // half the spine's depth
	postSlot   = .052  // half the slot down its middle
	postSpine  = .098  // how far the spine stands out, and the housings on it
	postLamps  = .0685 // how far out the lamps on its flanks stand
)

// buildLaserGateModel is a doorway of emitters, a post at each wall, and the
// beams between them. Only the beams go when its switch is thrown. It spans x:
// a door's slab lies along its yaw (doorPose).
func buildLaserGateModel(key propModelKey) *propModel {
	b := key.builder()
	steel, beam := key.body, key.trim
	for i, a := range [2]float64{0, math.Pi} {
		b.gatePost(gatePost{facing(worldModelPoint{-laserGateHalf * math.Cos(a), 0, 0}, a), a}, i, steel, beam)
	}
	b.gateLintel(steel)
	b.gateSill(steel)
	m := &propModel{height: laserGateHeight, base: slices.Clone(b.triangles), layered: true, switches: true}
	b.triangles = b.triangles[:0]
	half := laserGateHalf - 2*laserPost
	b.surfaceQuad([4]worldModelPoint{{-half, 0, laserPaneFoot}, {half, 0, laserPaneFoot}, {half, 0, laserPaneTop}, {-half, 0, laserPaneTop}}, unitFaceUV, beam, worldLaser)
	m.parts = []propPart{{faces: b.triangles, gone: true, pose: func(float64) propTransform { return propTransform{turn: propTurn(1, 0), scale: 1} }}}
	return m
}

// laserBars is how many beams cross the gate; ship_materials.kageinc draws as many.
const laserBars = 8

// laserBarZ is how high a beam crosses, in the middle of its share of the pane.
func laserBarZ(i int) float64 {
	return laserPaneFoot + (laserPaneTop-laserPaneFoot)*(float64(i)+.5)/laserBars
}

// gatePost is a post of the gate: a mount at the foot of its wall that looks
// into the passage along the level angle.
type gatePost struct {
	mount
	angle float64
}

// flank is a mount on the side of the post that faces along the passage, k one
// way or the other: y along it from the middle, z up, x out from the wall.
func (p gatePost) flank(k, x, y, z float64) mount {
	return facing(p.point(k*y, z, x), p.angle+k*math.Pi/2)
}

// top is a mount on a level of the post.
func (p gatePost) top(x, y, z float64) mount { return level(p.point(y, z, x), p.angle) }

// gatePost builds the post n: a foot and a head, an open spine between them and
// an emitter on it for every beam. One flank carries the wiring, the other the
// cooling, and whoever comes sees one of each.
func (b *worldModelBuilder) gatePost(p gatePost, n int, steel, lamp [3]int) {
	const deep, cut, edge = 2 * laserPost, .012, .006 // the blocks are cut deeper than the spine
	dark := shadeRGB(steel, .76)
	b.block(p.top(laserPost, 0, 0), 2*postFootY, deep, postFoot, cut, dark, fitWorn)
	b.block(p.top(laserPost, 0, laserGateHeight).tip(math.Pi), 2*postHeadY, deep, laserGateHeight-postHead, cut, dark, fitWorn)
	for _, k := range [2]float64{-1, 1} {
		b.block(p.top(postSpine/2, k*(postSpineY+postSlot)/2, postFoot), postSpineY-postSlot, postSpine, postHead-postFoot, edge, steel, fitPaint)
	}
	middle, high := (postFoot+postHead)/2, postHead-postFoot
	b.plate(p.move(0, middle, .006), 2*postSlot, high, shadeRGB(steel, .4), fitSunk)
	b.plate(facing(p.point(0, middle, 0), p.angle+math.Pi), 2*(postSlot+edge), high, steel, fitSmooth) // to the wall

	for i := range laserBars {
		b.emitter(p.move(0, laserBarZ(i), deep), steel, lamp)
		if i == 0 || i == laserBars-1 { // let into the foot and the head
			continue
		}
		tone := shadeRGB(steel, 1.24)
		if i == 3+2*n { // out of another gate
			tone = [3]int{128, 108, 70}
		}
		b.wedge(p.move(0, laserBarZ(i), postSpine), .148, .094, .148, .094, .010, false, shadeRGB(steel, .55), fitSmooth, fitSmooth)
		b.taper(p.move(0, laserBarZ(i), postSpine+.010), .126, .086, .108, .080, deep-postSpine-.010, .008, false, tone, fitCast)
	}
	b.postWiring(p, steel, lamp)
	b.postCooling(p, steel, lamp)
}

// emitter is a stepped barrel round a lens, under a hood.
func (b *worldModelBuilder) emitter(m mount, steel, lamp [3]int) {
	const long, mouth = .034, .0205
	sides := fullOr(b, 8, 6)
	b.turnedOr(m, [][2]float64{{.0285, 0}, {.0285, .010}, {mouth, .014}, {mouth, long}, {0, long}}, [][2]float64{{.026, 0}, {mouth, long}, {0, long}}, sides, [3]int{118, 124, 132}, fitTube)
	from := len(b.triangles)
	b.eye(m.move(0, 0, long+.0016), .016, .016, sides, lamp)
	b.socketFaces(from, 0, .14)
	b.wedge(m.move(0, .0315, 0), .076, .006, .058, .006, .048, true, shadeRGB(steel, .55), fitSmooth, fitSmooth)
}

// eye is a flat lit glass w and h to either side of the mount.
func (b *worldModelBuilder) eye(m mount, w, h float64, sides int, lamp [3]int) {
	b.lens(m.at, worldModelPoint{}.along(m.u, w), worldModelPoint{}.along(m.v, h), 0, sides, lamp)
}

// stay is a flat bar bent over a lamp, half to either side and high over it.
func (b *worldModelBuilder) stay(m mount, half, high, wide float64, col [3]int) {
	b.belt([]worldModelPoint{m.point(-half, 0, 0), m.point(-.62*half, 0, high), m.point(.62*half, 0, high), m.point(half, 0, 0)}, worldModelPoint{}.along(m.v, -wide/2), .002, col, fitTube)
}

// stateLamps are three lit segments up a flank, each in its cage.
func (b *worldModelBuilder) stateLamps(p gatePost, k float64, steel, lamp [3]int) {
	for i := 2; i < 5; i++ {
		m := p.flank(k, postLamps, postSpineY, (laserBarZ(i)+laserBarZ(i+1))/2)
		b.pad(m, .038, .084, .008, .004, shadeRGB(steel, .7), fitSmooth)
		from := len(b.triangles)
		b.eye(m.move(0, 0, .0095), .0115, .037, 10, lamp)
		b.socketFaces(from, 0, .14)
		if b.coarse { // its cage is hair
			b.partsTo(6)()
			continue
		}
		for _, y := range [2]float64{-.016, .016} {
			b.stay(m.move(0, y, .008), .015, .010, .005, shadeRGB(steel, .55))
		}
	}
}

// beacon is a round warning lamp under two crossed stays.
func (b *worldModelBuilder) beacon(m mount, steel, lamp [3]int) {
	b.drum(m, .021, .010, .003, 10, shadeRGB(steel, .7), fitSmooth)
	from := len(b.triangles)
	b.lens(m.point(0, 0, .0105), worldModelPoint{}.along(m.u, .0165), worldModelPoint{}.along(m.v, .0165), .014, 10, lamp)
	b.socketFaces(from, 0, .14)
	if b.coarse {
		b.partsTo(6)()
		return
	}
	b.stay(m.move(0, 0, .010), .020, .018, .005, shadeRGB(steel, .5))
	b.stay(m.move(0, 0, .010).spin(math.Pi/2), .020, .021, .005, shadeRGB(steel, .5))
}

// postWiring is the flank with the beacon on it: a brass conduit up the wall
// with a box at every housing and a jumper from it to the emitter.
func (b *worldModelBuilder) postWiring(p gatePost, steel, lamp [3]int) {
	const x, r, lift, box = .028, .011, .014, .032
	at := func(x, y, z float64) worldModelPoint { return p.point(y, z, x) }
	pipe := func(low, high float64) {
		b.pipe([]worldModelPoint{at(x, postSpineY+lift, low), at(x, postSpineY+lift, high)}, r, 7, shipBrass, fitTube)
	}
	if b.coarse {
		pipe(postFoot, postHead)
	}
	low := postFoot
	for i := 1; i < laserBars-1; i++ {
		z := laserBarZ(i)
		if b.coarse { // the conduit runs through
			b.partsTo(2)()
		} else {
			pipe(low, z-box/2)
			b.wedge(p.flank(1, x, postSpineY, z), .042, box, .042, box, .030, false, shadeRGB(steel, .62), fitCast, fitSmooth)
		}
		// The jumper passes the edge of the spine at its crest, a joint in that
		// plane, so the face tree parts them there.
		const from, crest, sag, down = .049, .013, .010, .62
		b.pipe([]worldModelPoint{
			at(from, .150, z), at(postSpine, .150+crest, z-sag),
			at(postSpine+down*(postSpine-from), .150+crest-down*crest, z-sag+down*sag), at(.128, .061, z),
		}, .0062, 5, shipRubber, fitHose)
		low = z + box/2
	}
	if !b.coarse {
		pipe(low, postHead)
	}
	b.stateLamps(p, 1, steel, lamp)
	b.beacon(p.flank(1, .0705, postSpineY, (laserBarZ(5)+laserBarZ(6))/2), steel, lamp)
	b.pad(p.flank(1, postLamps, postSpineY, (laserBarZ(1)+laserBarZ(2))/2), .038, .062, .006, .002, shipBrass, fitBrass)
	b.plate(p.flank(1, laserPost, postFootY+.0018, .055), .120, .056, shipHazard, fitHazard)
	b.nut(p.top(.135, .163, postFoot), .014, .012, steel)
	b.nut(p.top(.075, .163, postFoot), .014, .012, steel)
}

// postCooling is the other flank: two stacks of fins, a thick cable up the wall
// and a capacitor on the foot.
func (b *worldModelBuilder) postCooling(p gatePost, steel, lamp [3]int) {
	const pitch, thick, x, r = .024, .008, .021, .016
	for _, fins := range [2]struct {
		low float64
		n   int
	}{{.200, 5}, {.676, 7}} {
		if b.coarse {
			high := pitch*float64(fins.n-1) + thick
			b.wedge(p.flank(-1, .066, postSpineY, fins.low+high/2-thick/2), .051, high, .044, high, .042, false, steel, fitLouvre, fitLouvre)
			b.partsTo(fins.n - 1)()
			continue
		}
		for i := range fins.n {
			b.wedge(p.flank(-1, .066, postSpineY, fins.low+pitch*float64(i)), .051, thick, .044, .005, .042, false, steel, fitSmooth, fitSmooth)
		}
	}
	at := func(z float64) worldModelPoint { return p.point(-postSpineY-r, z, x) }
	b.pipe([]worldModelPoint{at(postFoot), at(postHead)}, r, 7, shipRubber, fitHose)
	b.stateLamps(p, -1, steel, lamp)
	b.drum(p.top(.0695, -.1565, postFoot), .021, .060, .006, 10, [3]int{132, 142, 150}, fitTube)
	b.nut(p.top(.0695, -.1565, postFoot+.060), .010, .012, shipBrass)
	b.plate(p.flank(-1, laserPost, postFootY+.0018, .055), .120, .056, shipHazard, fitHazard)
}

// gateLintel is a cable tray from head to head, seen from below, in two halves.
func (b *worldModelBuilder) gateLintel(steel [3]int) {
	const half, floor = laserGateHalf - 2*laserPost, .975
	for _, side := range [2]float64{-1, 1} {
		under := level(worldModelPoint{side * half / 2, 0, laserGateHeight}, 0).tip(math.Pi)
		b.wedge(under, .26, half, .26, half, laserGateHeight-floor, false, shadeRGB(steel, .5), fitSmooth, fitSmooth)
		b.wedge(under.move(0, 0, laserGateHeight-floor), .028, half, .022, half, floor-laserPaneTop, false, shadeRGB(steel, .8), fitSmooth, fitSmooth)
		for _, k := range [2]float64{-1, 1} {
			b.wedge(under.move(k*.1425, 0, 0), .025, half, .021, half, .056, false, steel, fitWorn, fitWorn)
			b.pipe([]worldModelPoint{{0, k * .070, floor - .012}, {side * half, k * .070, floor - .012}}, .012, 6, shipRubber, fitHose)
		}
	}
}

// gateSill is the grating under the beams between two ramps, in two halves, and
// what the beams cut.
func (b *worldModelBuilder) gateSill(steel [3]int) {
	const half = laserGateHalf - 2*laserPost
	up := level(worldModelPoint{}, math.Pi/2)
	for _, side := range [2]float64{-1, 1} {
		at := up.move(side*half/2, 0, 0)
		b.wedge(at, half, .23, half, .23, laserPaneFoot, false, shadeRGB(steel, .6), fitGrille, fitSmooth)
		for _, k := range [2]float64{-1, 1} {
			b.pad(at.move(0, k*.140, 0), half, .050, .010, .012, shipHazard, fitHazard)
		}
	}
	b.gateSpoils(up.move(0, 0, laserPaneFoot))
}

// gateSpoils is what the beams cut through: a pike, whose butt leans on the post
// and whose head lies beyond, two arrows, and a horseshoe half melted.
func (b *worldModelBuilder) gateSpoils(sill mount) {
	wood, iron := shipWood, [3]int{112, 108, 104}
	b.pipe([]worldModelPoint{{.350, .166, postFoot}, {.3935, .121, .62}}, .008, 7, wood, fitMatte)
	head := sill.move(.21, -.072, .008).spin(.20)
	b.pipe([]worldModelPoint{head.point(-.17, 0, 0), head.point(-.035, 0, 0)}, .0078, 6, wood, fitMatte)
	b.sweep([]worldModelPoint{head.point(-.035, 0, .001), head.point(.012, 0, .001)}, func(t float64) float64 { return .009 - .004*t }, 6, iron, fitTube, false)
	b.cutPlate(head.move(.012, 0, -.002), [][2]float64{{0, -.004}, {.018, -.017}, {.080, 0}, {.018, .017}, {0, .004}}, plateCut{thick: .005, open: true}, iron, fitTube, fitTube)
	for _, x := range [2]float64{.02, .11} {
		b.pipe([]worldModelPoint{sill.point(x, .090, 0), sill.point(x+.02, .012, laserBarZ(0)-laserPaneFoot)}, .0045, 5, wood, fitMatte)
	}
	shoe := make([]worldModelPoint, 8)
	for i := range shoe {
		si, co := math.Sincos(.5 + 4.9*float64(i)/7)
		shoe[i] = sill.point(-.17+.030*co, .062+.034*si, .006)
	}
	b.sweep(shoe, func(t float64) float64 { return .0062 + .003*t*t }, 5, shadeRGB(iron, .7), fitTube, false)
	b.drum(sill.move(-.135, .044, 0), .020, .004, .003, 9, shadeRGB(iron, .7), fitTube)
}

// The breaker cabinet: how far forward its parts reach, and what it holds.
const (
	breakerHalf  = .25  // half its width
	breakerBack  = -.22 // where it ends behind
	breakerFront = .040 // the front of its case
	breakerSlab  = .080 // the face of the slate the switch works on
	breakerFrame = .092 // the frame round it
	breakerPole  = .070 // the two poles, either side of the middle
	breakerLow   = .255 // the opening in the frame
	breakerHigh  = .805 //
	breakerOpen  = .216 // and half its width
)

// breakerPivot is what the lever turns about.
var breakerPivot = worldModelPoint{.10, 0, .52}

// buildPowerSwitchModel is a breaker cabinet with a knife switch: up and red
// while it holds the shield, down and green once thrown.
func buildPowerSwitchModel(key propModelKey) *propModel {
	b := key.builder()
	steel := key.body
	b.breakerCase(steel)
	b.breakerPanels(steel)
	b.breakerSlate()
	b.breakerPipes(steel)
	m := &propModel{height: 1, base: slices.Clone(b.triangles), layered: true, switches: true, settled: 1}
	b.triangles = b.triangles[:0]
	b.breakerLever(steel)
	m.parts = []propPart{{faces: b.triangles, pivot: breakerPivot, pose: func(p float64) propTransform {
		sn, cs := math.Sincos(p * math.Pi * .86)
		return turnAbout(propPitch(cs, sn), breakerPivot)
	}}}
	return m
}

// breakerAt is a mount on the cabinet's front, x forward: y to its viewer's left, z up.
func breakerAt(x, y, z float64) mount { return facing(worldModelPoint{x, y, z}, 0) }

// breakerCase is the plinth, the case, the frame round its opening and the hood.
func (b *worldModelBuilder) breakerCase(steel [3]int) {
	dark := shadeRGB(steel, .72)
	b.block(level(worldModelPoint{-.04, 0, 0}, 0), .60, .36, .07, .012, dark, fitWorn)
	b.block(level(worldModelPoint{(breakerBack + breakerFront) / 2, 0, .07}, 0), 2*breakerHalf, breakerFront-breakerBack, .86, .008, steel, fitPaint)
	b.block(level(worldModelPoint{-.075, 0, 1}, 0).tip(math.Pi), .56, .35, .07, .012, dark, fitWorn)
	b.plate(breakerAt(.1018, 0, .965), .46, .036, shipHazard, fitHazard)
	for _, y := range [2]float64{-.262, .262} {
		b.nut(level(worldModelPoint{.105, y, .07}, 0), .016, .014, steel)
	}
	const deep = breakerFrame - breakerFront
	middle := breakerAt(breakerFront, 0, (breakerLow+breakerHigh)/2)
	b.plate(middle.move(0, 0, .0018), 2*breakerOpen, breakerHigh-breakerLow, shadeRGB(steel, .35), fitSunk)
	for _, k := range [2]float64{-1, 1} {
		b.block(middle.move(k*(breakerOpen+.013), 0, 0), .026, breakerHigh-breakerLow+.06, deep, .008, steel, fitWorn)
		b.block(middle.move(0, k*(.5*(breakerHigh-breakerLow)+.015), 0), 2*breakerOpen, .030, deep, .008, steel, fitWorn)
		// What is left of the hinges its door hung on.
		b.drum(level(worldModelPoint{breakerFront + .030, breakerOpen + .035, middle.at.z + .19*k - .030}, 0), .010, .060, .003, 7, shipBrass, fitTube)
	}
}

// breakerPanels are the lamps over the switch, and the meter and the fuses
// under it.
func (b *worldModelBuilder) breakerPanels(steel [3]int) {
	top := breakerAt(breakerFront, 0, .8825)
	b.caged(top.move(-.115, 0, 0).spin(math.Pi/2), .046, .115, steel, [3]int{255, 62, 40}, 0)
	b.caged(top.move(.115, 0, 0).spin(math.Pi/2), .046, .115, steel, [3]int{84, 240, 138}, 1)
	b.pad(top, .080, .050, .006, .002, shipBrass, fitBrass)
	b.plate(top.move(0, 0, .0076), .054, .022, shipInk, fitStencil)

	low := breakerAt(breakerFront, 0, .148)
	b.gauge(low.move(-.155, 0, 0), .046)
	b.plate(low.move(-.025, 0, .0018), .100, .056, shipHazard, fitHazard)
	b.pad(low.move(.140, 0, 0), .170, .130, .008, .003, [3]int{44, 42, 44}, fitSmooth)
	for _, y := range [2]float64{.100, .180} {
		at := low.move(y, 0, .008)
		for _, z := range [2]float64{-.042, .042} {
			b.wedge(at.move(0, z, 0), .044, .022, .034, .022, .036, false, shipCopper, fitTube, fitTube)
		}
		b.pipe([]worldModelPoint{at.point(0, -.031, .018), at.point(0, .031, .018)}, .0155, 8, [3]int{206, 196, 166}, fitSmooth)
	}
}

// breakerSlate is the slab and the copper on it: for each pole a hinge, the
// jaws that hold the blade up and those that hold it down, and the bars that
// feed them.
func (b *worldModelBuilder) breakerSlate() {
	const plate, thick = .006, .008 // of a contact's foot, of a bar
	slab := breakerAt(breakerSlab, 0, 0)
	b.block(slab.move(0, (breakerLow+breakerHigh)/2, -.022), 2*breakerOpen-.012, breakerHigh-breakerLow-.012, .022, .006, [3]int{62, 74, 88}, fitSlate)
	for _, k := range [2]float64{-1, 1} {
		pole := slab.move(k*breakerPole, 0, 0)
		// A pair of cheeks on a brass foot, a blade's width apart.
		contact := func(z, h, h1, d float64) {
			b.pad(pole.move(0, z, 0), .074, h+.012, plate, .002, shipBrass, fitBrass)
			for _, c := range [2]float64{-1, 1} {
				b.wedge(pole.move(c*.0145, z, plate), .011, h, .009, h1, d, false, shipCopper, fitTube, fitTube)
			}
		}
		contact(breakerPivot.z, .056, .040, .040)
		contact(.677, .054, .044, .043)
		contact(.384, .064, .044, .104)
		for _, c := range [2]float64{-1, 1} {
			b.nut(facing(pole.point(c*.020, breakerPivot.z, breakerPivot.x-breakerSlab), c*math.Pi/2), .012, .010, shipBrass)
		}
		bar := func(y, z, w, h float64) { b.pad(slab.move(k*y, z, 0), w, h, thick, .002, shipCopper, fitTube) }
		bar(breakerPole, .7305, .030, .041)
		bar(.112, .765, .114, .028)
		bar(.138, breakerPivot.z, .062, .028)
		bar(breakerPole, .325, .030, .042)
		bar(.112, .290, .114, .028)
		for i, z := range [3]float64{.765, breakerPivot.z, .290} {
			b.nut(slab.move(k*.150, z, thick), .016, .012, shipBrass)
			b.nut(slab.move(k*.192, .277+.2525*float64(i), 0), .012, .010, shipBrass)
		}
	}
	for _, z := range [2]float64{.650, .390} { // a barrier between the poles
		b.wedge(slab.move(0, z, 0), .014, .100, .010, .080, .044, false, [3]int{104, 54, 40}, fitSmooth, fitSmooth)
	}
	// Where it arced: soot thrown over the slate from behind the jaws.
	for i, long := range [9]float64{.030, .058, .040, .076, .050, .082, .044, .062, .028} {
		at := slab.move(breakerPole, .672, .0015).spin(-1.25+.27*float64(i)).move(.040, 0, 0)
		b.shape(at, [][2]float64{{0, -.0062}, {.4 * long, -.0044}, {long, 0}, {.4 * long, .0044}, {0, .0062}}, [3]int{36, 42, 50}, fitMatte)
	}
	// The inspector's tag on the other side of it.
	tag := slab.move(-.158, .640, .0018).spin(.10)
	b.plate(tag, .050, .072, [3]int{226, 212, 176}, fitMatte)
	b.plate(tag.move(0, .008, .0016), .036, .020, [3]int{60, 46, 40}, fitStencil)
}

// breakerPipes are the conduits up its sides, the thick cable behind and the
// hooked pole the crew throw it with when it spits.
func (b *worldModelBuilder) breakerPipes(steel [3]int) {
	dark := shadeRGB(steel, .7)
	left, right := worldModelPoint{0, -1, 0}, worldModelPoint{0, 1, 0}
	for _, z := range [2][2]float64{{.07, .445}, {.485, .80}} { // in two lengths, a coupling between
		b.conduit(left, []worldModelPoint{{-.03, -breakerHalf - .026, z[0]}, {-.03, -breakerHalf - .026, z[1]}}, .022, .026, .25, 10, shipBrass, dark, fitTube)
	}
	b.drum(level(worldModelPoint{-.03, -breakerHalf - .026, .445}, 0), .026, .040, .004, 10, shipBrass, fitTube)
	b.block(facing(worldModelPoint{-.03, -breakerHalf, .845}, -math.Pi/2), .10, .09, .055, .008, steel, fitCast)
	b.conduit(right, []worldModelPoint{{0, breakerHalf + .018, .07}, {0, breakerHalf + .018, .46}, {-.09, breakerHalf + .018, .58}, {-.09, breakerHalf + .018, .93}}, .014, .018, .25, 8, shipBrass, dark, fitTube)
	for _, k := range [2]float64{-1, 1} {
		b.pad(facing(worldModelPoint{-.135, k * breakerHalf, .34}, k*math.Pi/2), .110, .140, .008, .004, steel, fitLouvre)
	}
	b.pad(facing(worldModelPoint{-.150, breakerHalf, .70}, math.Pi/2), .080, .240, .008, .004, shadeRGB(steel, 1.15), fitPaint)
	const r, x, y = .033, breakerBack - .035, .175
	b.conduit(worldModelPoint{-1, 0, 0}, []worldModelPoint{{x, y, 0}, {x, y, .66}, {breakerBack, y, .73}}, r, .035, .30, 10, shipRubber, dark, fitHose)

	foot, head := worldModelPoint{.105, .321, 0}, worldModelPoint{.075, .290, .930}
	b.pipe([]worldModelPoint{foot, head}, .009, 8, shipWood, fitMatte)
	along := head.minus(foot).unit()
	b.pipe(bent([]worldModelPoint{head, head.along(along, .050), head.along(along, .052).along(worldModelPoint{1, 0, 0}, .045), head.along(along, .020).along(worldModelPoint{1, 0, 0}, .050)}, .022, 2), .006, 5, shipBrass, fitTube)
}

// breakerLever is what turns: two blades, the bar across them and the handle,
// with a rag tied round it. All of it stays clear of the slab, up and down.
func (b *worldModelBuilder) breakerLever(steel [3]int) {
	const half, bar = .008, .190 // half a blade's thickness, where the bar begins
	m := breakerAt(breakerPivot.x, 0, breakerPivot.z)
	for _, k := range [2]float64{-1, 1} {
		// Seen from the side: u back, v up.
		blade := mount{m.point(k*breakerPole-half, 0, 0), worldModelPoint{-1, 0, 0}, worldModelPoint{0, 0, 1}, worldModelPoint{0, 1, 0}}
		b.cutPlate(blade, [][2]float64{{-.008, -.008}, {.007, -.008}, {.004, .020}, {.004, bar}, {-.018, bar}, {-.024, .150}, {-.024, .030}}, plateCut{thick: 2 * half, open: true}, shipCopper, fitTube, fitTube)
	}
	b.brick(level(m.point(0, bar, .010), 0), .230, .032, .024, .006, [3]int{62, 46, 42}, fitMatte)
	grip := level(m.point(0, bar+.024, .012), 0).tip(.55)
	b.turned(grip, [][2]float64{{.011, 0}, {.011, .018}}, 10, steel, fitTube)
	b.drum(grip.move(0, 0, .018), .031, .007, .002, 10, shipBrass, fitTube)
	b.turned(grip.move(0, 0, .043), [][2]float64{{.014, 0}, {.020, .016}, {.020, .042}, {.014, .062}}, 10, [3]int{206, 36, 26}, fitMatte)
	b.turned(grip.move(0, 0, .105), [][2]float64{{.015, 0}, {.023, .006}, {.023, .016}, {.011, .025}, {0, .025}}, 10, shipBrass, fitTube)
	rag := [3]int{244, 228, 190}
	b.turned(grip.move(0, 0, .025), [][2]float64{{.019, 0}, {.023, .007}, {.018, .018}}, 9, rag, fitMatte)
	for _, tail := range [2]struct{ x, z, turn, long float64 }{{-.004, .234, .14, .088}, {.010, .236, -.50, .056}} {
		at := m.move(tail.x, tail.z, .052+tail.x*.2).spin(tail.turn)
		b.cutPlate(at, [][2]float64{{-.006, 0}, {-.015, -.8 * tail.long}, {-.004, -tail.long}, {.014, -.88 * tail.long}, {.006, 0}}, plateCut{thick: .0025, open: true}, rag, fitMatte, fitMatte)
	}
}
