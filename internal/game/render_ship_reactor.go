package game

import (
	"math"

	"ugataima/internal/mathutil"
)

// The reactor's cage has six posts and a bay between each two of them.
const (
	reactorRim   = .022 // a hoop's height
	reactorCage  = .236 // how far out the posts stand
	reactorFoot  = .240 // where they begin
	reactorHead  = .704 // and end
	reactorLid   = .754 // the top of the flanges they carry
	reactorRing  = .166 // the top of the skirt
	reactorClamp = .023 // half a clamp's width
)

// reactorHoops are the heights of the cage's hoops.
var reactorHoops = [...]float64{.345, .468, .590}

// reactorPost is the angle of post i, reactorBay of the middle of the bay after it.
func reactorPost(i int) float64 { return mathutil.RingAngle(i, 6) }
func reactorBay(i int) float64  { return reactorPost(i) + math.Pi/6 }

// standing is a mount on the level z, r out along the angle.
func standing(angle, r, z float64) mount {
	si, co := math.Sincos(angle)
	return level(worldModelPoint{r * co, r * si, z}, angle)
}

// buildReactorModel is the engine room's heart: a glass column of live coil in
// a steel cage, bolted between two flanges under a crown of rod drives. Its
// second and fifth bays lie open to whoever comes along the room.
func buildReactorModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, shadeRGB(key.trim, .82)
	up := level(worldModelPoint{}, math.Pi/2)
	b.reactorSkirt(up, steel, lamp)
	b.reactorCore(up, lamp)
	b.reactorCageBars(steel)
	b.reactorCrown(up.move(0, 0, reactorHead), steel, lamp)
	for _, bay := range [2]int{0, 3} {
		b.reactorFins(bay, steel)
		b.reactorDrain(bay)
	}
	b.reactorPipe(2, steel, false)
	b.reactorPipe(5, steel, true)
	for _, a := range [3]float64{math.Pi/2 - .15, math.Pi/2 + .15, 3 * math.Pi / 2} {
		b.stemGauge(standing(a, .327, reactorRing), .034)
	}
	b.anvil(standing(math.Pi/2+.05, .330, .030))
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// reactorSkirt is the foot: a deck ring, six flared piers with the glow of the
// column's root between them, and the dish the cage stands on.
func (b *worldModelBuilder) reactorSkirt(up mount, steel, lamp [3]int) {
	dark, sides := shadeRGB(steel, .6), fullOr(b, 18, 12)
	b.cutPlate(up, ringCorners(.398, 12), plateCut{thick: .030, bevel: .008}, dark, fitWorn, fitWorn)
	b.litTube(up.move(0, 0, .030), .15, .110, fullOr(b, 12, 8), 1, lamp, worldCoil)
	for i := range 6 {
		at := standing(reactorPost(i), .298, .030)
		b.block(at, .070, .078, .062, .008, steel, fitWorn)
		b.wedge(at.move(0, 0, .062), .070, .078, .200, .078, .048, false, steel, fitSmooth, fitSmooth)
		b.plate(facing(at.point(0, .0405, .031), reactorPost(i)), .046, .040, shipHazard, fitHazard)
	}
	b.roundPlate(up.move(0, 0, .140), .352, .026, sides, dark, fitSmooth)
	b.bolts(up.move(0, 0, reactorRing).spin(math.Pi/12), 12, .328, .012, steel)
	b.turnedOr(up.move(0, 0, reactorRing), [][2]float64{{.270, 0}, {.276, boltHeight(.012)}, {.264, .028}, {.226, .046}}, [][2]float64{{.276, 0}, {.264, .028}, {.226, .046}}, sides, steel, fitSmooth)
	b.roundPlate(up.move(0, 0, .212), .270, .028, sides, shadeRGB(steel, 1.15), fitTube)
	b.bolts(up.move(0, 0, reactorFoot).spin(math.Pi/18), 18, .252, .012, shipBrass, 0, 1, 2, 5, 8, 9, 10, 11, 14, 17)
}

// reactorCore is the glass and the collars it is held in.
func (b *worldModelBuilder) reactorCore(up mount, lamp [3]int) {
	const r, collar = .145, .026
	const sides = 12
	b.turnedOr(up.move(0, 0, reactorFoot), [][2]float64{{.186, 0}, {.186, boltHeight(.012)}, {.160, collar}, {0, collar}}, [][2]float64{{.186, 0}, {.160, collar}, {0, collar}}, sides, shipBrass, fitTube)
	b.litTube(up.move(0, 0, reactorFoot+collar), r, reactorHead-reactorFoot-2*collar, fullOr(b, sides, 8), 3, lamp, worldCoil)
	b.turnedOr(up.move(0, 0, reactorHead-collar), [][2]float64{{0, 0}, {.160, 0}, {.186, collar - .010}, {.186, collar}}, [][2]float64{{0, 0}, {.160, 0}, {.186, collar}}, sides, shipBrass, fitTube)
}

// reactorTiers calls build with the foot and the head of each stretch between
// the cage's hoops, and whether a hoop closes it.
func reactorTiers(build func(low, high float64, hoop bool)) {
	low := reactorFoot
	for _, z := range reactorHoops {
		build(low, z, true)
		low = z + reactorRim
	}
	build(low, reactorHead, false)
}

// reactorCageBars are the posts, clamped to each hoop. A coarse build has no
// clamps: its hoops run through.
func (b *worldModelBuilder) reactorCageBars(steel [3]int) {
	dark, clamp := shadeRGB(steel, .72), reactorClamp
	if b.coarse {
		clamp = 0
	}
	reactorTiers(func(low, high float64, hoop bool) {
		for i := range 6 {
			at := standing(reactorPost(i), reactorCage, 0)
			b.turned(at.move(0, 0, low), [][2]float64{{.0135, 0}, {.0135, high - low}}, fullOr(b, 5, 3), dark, fitSmooth)
			if !hoop {
				continue
			}
			if b.coarse {
				b.nextPart()
			} else {
				b.wedge(at.move(0, .004, high), 2*clamp, .050, 2*clamp, .050, reactorRim, true, steel, fitSmooth, fitCast)
			}
			b.hoopArc(i, high, clamp, dark)
		}
	})
}

// hoopArc is a hoop's flat bar round bay i in two lengths, clear of the posts
// by gap at either end.
func (b *worldModelBuilder) hoopArc(i int, z, gap float64, col [3]int) {
	const in, out = reactorCage - .004, reactorCage + .012
	from, middle, to := standing(reactorPost(i), 0, z), standing(reactorBay(i), 0, z), standing(reactorPost(i+1), 0, z)
	ends := func(r float64) [3]worldModelPoint {
		x := math.Sqrt(r*r - gap*gap)
		return [3]worldModelPoint{from.point(-gap, x, 0), middle.point(0, r, 0), to.point(gap, x, 0)}
	}
	p, q := ends(in), ends(out)
	outs := [3]worldModelPoint{from.v, middle.v, to.v}
	up := func(p worldModelPoint) worldModelPoint { return p.along(from.out, reactorRim) }
	for s := range 2 {
		t := s + 1
		long := pointGap(q[s], q[t]) / 2
		face := func(a, c, d, e worldModelPoint, round []worldModelPoint, high float64) {
			b.fitted([]worldModelPoint{a, c, d, e}, fitCorners, round, [2]float64{long, high / 2}, col, fitSmooth)
		}
		b.nextPart()
		face(q[s], q[t], up(q[t]), up(q[s]), []worldModelPoint{outs[s], outs[t], outs[t], outs[s]}, reactorRim)
		face(p[t], p[s], up(p[s]), up(p[t]), nil, reactorRim)
		if z < shipEye { // seen from above, or from below
			face(up(q[s]), up(q[t]), up(p[t]), up(p[s]), nil, out-in)
			b.bury(p[s], p[t], q[t], q[s])
		} else {
			face(p[s], p[t], q[t], q[s], nil, out-in)
			b.bury(up(q[s]), up(q[t]), up(p[t]), up(p[s]))
		}
		b.bury(p[s], q[s], up(q[s]), up(p[s]))
		b.bury(q[t], p[t], up(p[t]), up(q[t]))
	}
}

// reactorFins are the cooling plates that fill a bay between the hoops.
func (b *worldModelBuilder) reactorFins(bay int, steel [3]int) {
	const thick, fins = .010, 3
	reactorTiers(func(low, high float64, _ bool) {
		defer b.partsTo(2 * fins)()
		at := standing(reactorBay(bay), .234, low)
		if b.coarse {
			b.wedge(at, .150, .104, .150, .104, high-low, true, steel, fitSmooth, fitLouvre)
			return
		}
		gap := (high - low - fins*thick) / fins
		for i := range fins {
			tone := shadeRGB(steel, 1.1)
			if bay == 0 && i == 1 && low == reactorHoops[0]+reactorRim {
				tone = shipCopper // cut from what was at hand
			}
			b.wedge(at, .060, .080, .060, .080, gap, false, shadeRGB(steel, .5), fitSmooth, fitSmooth)
			b.wedge(at.move(0, 0, gap), .165, .106, .165, .106, thick, true, tone, fitSmooth, fitTube)
			at = at.move(0, 0, gap+thick)
		}
	})
}

// reactorCrown is the closure: two flanges on a gasket, the domed head and the
// drives of seven rods, no two run out alike.
func (b *worldModelBuilder) reactorCrown(m mount, steel, lamp [3]int) {
	const stud, high = .012, .124
	sides := fullOr(b, 18, 12)
	if b.coarse {
		b.roundPlate(m, .266, reactorLid-reactorHead, sides, steel, fitSmooth)
		b.partsTo(2)()
	} else {
		b.roundPlate(m, .266, .022, sides, shadeRGB(steel, 1.15), fitTube)
		b.turned(m.move(0, 0, .022), [][2]float64{{.252, 0}, {.252, .006}}, sides, shadeRGB(steel, .3), fitSmooth)
		b.roundPlate(m.move(0, 0, .028), .266, .022, sides, steel, fitSmooth)
	}
	m = m.move(0, 0, reactorLid-reactorHead)
	b.bolts(m.spin(math.Pi/18), 18, .236, stud, shipBrass, 4, 7, 13, 16)
	// The head's foot is as high as the studs round it.
	foot := fullOr(b, boltHeight(stud), 0)
	head := m.move(0, 0, foot)
	if b.coarse {
		b.nextPart()
		head = head.spin(math.Pi / 12) // a flat to each pipe
	} else {
		b.turned(m, [][2]float64{{.205, 0}, {.205, foot}}, sides, steel, fitSmooth)
	}
	b.turnedOr(head, [][2]float64{{.205, 0}, {.205, .088 - foot}, {.184, .109 - foot}, {.130, high - foot}, {0, high - foot}},
		[][2]float64{{.205, 0}, {.205, .096}, {.130, high}, {0, high}}, sides, steel, fitSmooth)
	// The drives stand in a honeycomb, so that nothing is cut between them.
	const turn = .2
	m = m.move(0, 0, high)
	rod := func(i int) mount { return standing(turn+reactorPost(i), .084, m.at.z).spin(-reactorPost(i)) }
	run := [6]float64{.082, .114, .062, .096, .118, .074}
	b.rodDrive(level(m.at, turn), .122, steel, lamp)
	for i, high := range run {
		b.rodDrive(rod(i), high, steel, lamp)
	}
	// The leads of four drives, gathered in a box on either side.
	for k, a := range [2]float64{math.Pi / 2, 3 * math.Pi / 2} {
		box := standing(a, .234, m.at.z-high)
		b.block(box, .070, .034, .030, .005, shipBrass, fitBrass)
		if b.coarse {
			b.partsTo(8)()
			continue
		}
		for s := range 2 {
			i, side := 1+3*k+s, float64(2*s-1)
			end := standing(turn+reactorPost(i), .1005, m.at.z+run[i]-.05)
			// Upright past the head, then over to the drive.
			foot := box.move(-side*.018, 0, .030)
			rise := foot.move(0, 0, m.at.z-foot.at.z)
			b.turned(foot, [][2]float64{{.0055, 0}, {.0055, m.at.z - foot.at.z}}, 4, shipRubber, fitHose)
			b.pipe([]worldModelPoint{rise.at, rise.point(0, 0, .014), rise.point(0, -.055, .056), end.at}, .0055, 4, shipRubber, fitHose)
		}
	}
}

// rodDrive is a rod's housing, high over the head it is bolted to, a lamp
// under its cap.
func (b *worldModelBuilder) rodDrive(m mount, high float64, steel, lamp [3]int) {
	const sides, collar = 6, .010
	if b.coarse {
		b.turned(m, [][2]float64{{.017, 0}, {.017, high - .024}}, 4, shadeRGB(steel, 1.25), fitTube)
		b.nextPart()
	} else {
		b.turned(m, [][2]float64{{.017, 0}, {.017, high - .024 - collar}}, sides, shadeRGB(steel, 1.25), fitTube)
		b.turned(m.move(0, 0, high-.024-collar), [][2]float64{{0, 0}, {.022, 0}, {.022, collar}, {0, collar}}, sides, shipBrass, fitTube)
	}
	b.litTube(m.move(0, 0, high-.024), .015, .010, sides, 1, lamp, worldLamp)
	b.turnedOr(m.move(0, 0, high-.014), [][2]float64{{0, 0}, {.021, 0}, {.012, .014}, {0, .014}}, [][2]float64{{0, 0}, {.021, 0}, {0, .014}}, sides, shadeRGB(steel, .6), fitSmooth)
}

// reactorPipe takes the coolant from the head down a bay to the skirt.
func (b *worldModelBuilder) reactorPipe(bay int, steel [3]int, valve bool) {
	const r, far, high = .024, .316, .805
	sides := fullOr(b, 8, 5)
	out := facing(worldModelPoint{}, reactorBay(bay))
	at := func(d, z float64) worldModelPoint { return out.point(0, z, d) }
	joint := func(m mount) {
		b.turned(m, [][2]float64{{0, 0}, {.0355, 0}, {.0355, .014}, {0, .014}}, fullOr(b, 10, 6), shadeRGB(steel, .8), fitSmooth)
	}
	run := func(low, high float64) {
		b.turned(standing(reactorBay(bay), far, low), [][2]float64{{r, 0}, {r, high - low}}, sides, shipBrass, fitTube)
	}
	// Its lengths meet at the levels where the column's own parts do.
	joint(standing(reactorBay(bay), far, reactorRing))
	run(reactorRing+.014, reactorFoot)
	b.reactorPatch(standing(reactorBay(bay), far, reactorHoops[1]), out, r, valve)
	run(reactorHoops[1], reactorHead-.014)
	joint(standing(reactorBay(bay), far, reactorHead-.014))
	run(reactorHead, reactorLid)
	// A leg from lower down leaves room for a wide bend.
	corner := []worldModelPoint{at(far, reactorHoops[2]), at(far, high), at(.216, high)}
	elbow := bent(corner, .040, 3)
	parts := b.partsTo(len(elbow) - 1)
	if b.coarse {
		elbow = corner // a plain mitre: its foot stays level
	}
	elbow[0] = at(far, reactorLid)
	b.pipe(elbow, r, sides, shipBrass, fitTube)
	parts()
	joint(out.move(0, high, .202))
}

// reactorPatch is what was done to a pipe under the mount since it was laid: a
// strip of curtain tied round it, or a valve whose wheel is gone, its square
// spindle left bare. The pipe goes on below it to the foot of the cage.
func (b *worldModelBuilder) reactorPatch(top, out mount, r float64, valve bool) {
	const body, cord = .072, .007
	low := top.move(0, 0, -body)
	b.turned(top.move(0, 0, reactorFoot-top.at.z), [][2]float64{{r, 0}, {r, low.at.z - reactorFoot}}, fullOr(b, 8, 5), shipBrass, fitTube)
	if valve {
		b.turned(low, [][2]float64{{0, 0}, {.026, 0}, {.038, .020}, {.038, body - .020}, {.026, body}, {0, body}}, fullOr(b, 8, 6), shadeRGB(shipBrass, .8), fitTube)
		bonnet := out
		bonnet.at = low.point(0, .0355, body/2)
		b.turned(bonnet, [][2]float64{{.019, 0}, {.019, .016}, {0, .016}}, fullOr(b, 8, 5), shipBrass, fitTube)
		b.pad(bonnet.move(0, 0, .016), .012, .012, .020, .0015, [3]int{190, 184, 170}, fitTube)
		return
	}
	defer b.partsTo(3)()
	red, wool := [3]int{128, 44, 40}, (body-cord)/2
	if b.coarse {
		b.turned(low, [][2]float64{{0, 0}, {.034, 0}, {.034, body}, {0, body}}, 6, red, fitWool)
		return
	}
	b.turned(low, [][2]float64{{0, 0}, {.027, 0}, {.034, .010}, {.034, wool}}, 9, red, fitWool)
	b.turned(low.move(0, 0, wool), [][2]float64{{.0315, 0}, {.0315, cord}}, 9, [3]int{188, 166, 124}, fitStrap)
	b.turned(low.move(0, 0, wool+cord), [][2]float64{{.034, 0}, {.034, wool - .010}, {.027, wool}, {0, wool}}, 9, red, fitWool)
}

// reactorDrain is a pipe out of the column's root through an arch to the deck.
func (b *worldModelBuilder) reactorDrain(bay int) {
	out := facing(worldModelPoint{}, reactorBay(bay))
	b.pipe(bent([]worldModelPoint{out.point(0, .086, .19), out.point(0, .086, .352), out.point(0, .040, .352)}, .032, 2), .017, fullOr(b, 7, 5), shipBrass, fitTube)
	if b.coarse {
		b.nextPart()
		return
	}
	b.turned(standing(reactorBay(bay), .352, .030), [][2]float64{{.027, 0}, {.027, .010}, {0, .010}}, 8, shadeRGB(shipBrass, .8), fitTube)
}

// stemGauge is a dial of radius r on a stem out of the mount, tipped to the eye.
func (b *worldModelBuilder) stemGauge(m mount, r float64) {
	const stem = reactorFoot - reactorRing
	b.turned(m, [][2]float64{{.008, 0}, {.008, stem}}, fullOr(b, 6, 3), shipBrass, fitTube)
	b.backedGauge(mount{m.point(0, 0, stem+1.26*r), worldModelPoint{}.along(m.u, -1), m.out, m.v}, r)
}

// anvil is a village smith's, taken with whatever else was iron, and too heavy
// to be put anywhere but down.
func (b *worldModelBuilder) anvil(m mount) {
	iron := [3]int{62, 62, 66}
	b.wedge(m, .084, .052, .054, .034, .020, false, iron, fitSmooth, fitSmooth)
	b.wedge(m.move(0, 0, .020), .048, .030, .060, .036, .018, false, iron, fitSmooth, fitSmooth)
	b.block(m.move(0, 0, .038), .092, .042, .030, .004, shadeRGB(iron, 1.3), fitTube)
	b.sweep([]worldModelPoint{m.point(.046, 0, .056), m.point(.070, 0, .058), m.point(.094, 0, .064)}, func(t float64) float64 { return .013 - .010*t }, 6, shadeRGB(iron, 1.3), fitTube, false)
}
