package game

import (
	"math"

	"ugataima/internal/mathutil"
)

// The war table's heights: the foot of its case, the shelf its rim lies on, its
// top, and the ground of the country drawn in light over it.
const (
	tableCase   = .190
	tableShelf  = .322
	tableTop    = .366
	tableGround = .376
	tableSky    = .500  // over the hills and all that stands on the margin
	townReach   = .1195 // half the square the tower and the beam stand on
)

// The table's section: how far its waist, its case, the slot under the rim, the
// rim and the glass reach, and how much its corners are cut.
const (
	waistReach, waistCut = .200, .0119
	caseReach, caseCut   = .395, .030
	slotReach            = .383
	rimReach, topReach   = .412, .396
	glassReach, glassCut = .328, .020
)

// buildWarTableModel is a chart table: a deep eight-sided instrument case on
// knees round a thin waist. Over its dark glass the Mage Tower and its hills
// stand in light, and the warship over them in red.
func buildWarTableModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	b.tablePartings()
	b.tableFoot(steel)
	b.tableWaist(steel, lamp)
	b.tableCase(steel, lamp)
	b.tableControls(steel, lamp)
	b.tableRail(steel)
	b.tableGlass(steel, lamp)
	b.tableProjectors(steel, lamp)
	b.tableMarkers()
	b.tableMap()
	b.inLight(5, func() { b.lightLand(shadeRGB(lamp, .8)) })
	b.inLight(5, func() { b.lightPens(lamp) })
	b.inLight(4, func() { b.lightTower(lamp) })
	b.inLight(6, b.lightShip)
	return &propModel{height: 1.05, base: b.triangles, layered: true}
}

// tableRing are the corners of the table's section at a height, reach from its
// middle to a wide face, the first of which faces +x. cut takes a corner off
// that far to either side; without it a corner is one point.
func tableRing(reach, cut, z float64) []worldModelPoint {
	var ring []worldModelPoint
	for k := range 8 {
		if cut == 0 {
			s, c := math.Sincos(facetAngle(k, 8))
			r := reach / math.Cos(math.Pi/8)
			ring = append(ring, worldModelPoint{r * c, r * s, z})
			continue
		}
		m, half := tableSide(k, reach, z), reach*math.Tan(math.Pi/8)-cut
		ring = append(ring, m.point(-half, 0, 0), m.point(half, 0, 0))
	}
	return ring
}

// tableSide is a mount on wide face k of the table, reach from its middle.
func tableSide(k int, reach, z float64) mount {
	a := mathutil.RingAngle(k, 8)
	s, c := math.Sincos(a)
	return facing(worldModelPoint{reach * c, reach * s, z}, a)
}

// tableCorner is a mount on the narrow face between wide faces k and k+1.
func tableCorner(k int, reach, cut, z float64) mount {
	a := facetAngle(k, 8)
	s, c := math.Sincos(a)
	r := reach/math.Cos(math.Pi/8) - cut*math.Sin(math.Pi/8)
	return facing(worldModelPoint{r * c, r * s, z}, a)
}

// eightSided is a convex solid of the table's section, its profile given as
// (reach, height) from the foot up, each flat face with a finish of its own. top
// closes it with a face to be seen.
func (b *worldModelBuilder) eightSided(profile [][2]float64, cut float64, col [3]int, look int, top bool) {
	b.nextPart()
	n := len(profile) - 1
	b.bury(reversed(tableRing(profile[0][0], cut, profile[0][1]))...)
	for i := range n {
		low, high := tableRing(profile[i][0], cut, profile[i][1]), tableRing(profile[i+1][0], cut, profile[i+1][1])
		for k := range low {
			j := (k + 1) % len(low)
			from := len(b.triangles)
			w0, w1 := pointGap(low[k], low[j])/2, pointGap(high[k], high[j])/2
			w := max(w0, w1)
			b.fitted([]worldModelPoint{low[k], low[j], high[j], high[k]}, [][2]float64{{-w0 / w, -1}, {w0 / w, -1}, {w1 / w, 1}, {-w1 / w, 1}}, nil, [2]float64{w, pointGap(low[k], high[k]) / 2}, col, look)
			for f := range b.triangles[from:] { // wear of its own
				b.triangles[from+f].fit.seed = uint8((int(b.parts)*7 + 11*k) % 61)
			}
		}
	}
	lid := tableRing(profile[n][0], cut, profile[n][1])
	if !top {
		b.bury(lid...)
		return
	}
	r := profile[n][0]
	at := make([][2]float64, len(lid))
	for i, p := range lid {
		at[i] = [2]float64{p.x / r, p.y / r}
	}
	b.fitted(lid, at, nil, [2]float64{r, r}, col, look)
}

// tablePartings are the planes that go between the table's storeys, its sides
// and what stands in light, the ones that part most first.
func (b *worldModelBuilder) tablePartings() {
	up := worldModelPoint{0, 0, 1}
	hang := shipHang()
	b.parting(hang.point(worldModelPoint{0, 0, -.68}), hang.vector(up))
	b.parting(hang.point(worldModelPoint{shipSternX, 0, 0}), hang.vector(worldModelPoint{1, 0, 0}))
	for _, z := range [...]float64{tableTop, tableSky, tableShelf, tableCase, .045, .020} {
		b.parting(worldModelPoint{0, 0, z}, up)
	}
	for _, side := range [...]struct{ reach, z float64 }{{townReach, .4}, {.3285, .4}, {rimReach, .345}, {caseReach, .25}, {waistReach, .1}} {
		for k := range 8 {
			if side.reach == townReach && k%2 != 0 {
				continue
			}
			m := tableSide(k, side.reach, side.z)
			b.partingOn(m)
		}
	}
	beam := worldModelPoint{shipOver, shipOver, 0}.unit()
	for _, z := range [2]float64{.4, .7} {
		b.parting(worldModelPoint{0, 0, z}.along(beam, .1125), beam)
	}
}

// tableFoot is the flange bolted to the deck and the step the waist stands on.
func (b *worldModelBuilder) tableFoot(steel [3]int) {
	b.eightSided([][2]float64{{.335, 0}, {.335, .013}, {.325, .020}}, 0, shadeRGB(steel, .62), fitWorn, true)
	b.eightSided([][2]float64{{.262, .020}, {.262, .034}, {.248, .045}}, 0, shadeRGB(steel, .8), fitSmooth, true)
	for k := range 8 {
		at := tableSide(k, .294, .020).at
		if k == 5 { // one was never put back
			b.shape(level(worldModelPoint{at.x, at.y, .0215}, 0), ringCorners(.007, 6), shadeRGB(steel, .15), fitMatte)
			continue
		}
		b.nut(level(at, float64(k)), .0115, .009, shadeRGB(steel, .9))
	}
}

// tableWaist is the thin trunk under the case, what is let into its sides, and
// the eight knees that carry the case.
func (b *worldModelBuilder) tableWaist(steel, lamp [3]int) {
	dark, cable := shadeRGB(steel, .62), shipRubber
	b.eightSided([][2]float64{{waistReach, .045}, {waistReach, tableCase}}, waistCut, shadeRGB(steel, .85), fitSmooth, false)
	for k := range 8 {
		b.tableKnee(tableCorner(k, waistReach, waistCut, 0), steel, dark)
		m := tableSide(k, waistReach, .105)
		switch k {
		case 0, 4: // a vent
			b.pad(m, .104, .100, .008, .003, steel, fitLouvre)
		case 2, 6:
			b.barredLamp(m, dark, lamp)
		case 3: // the ship's cables, from the trunk down into the flange
			b.pad(m, .086, .060, .012, .004, dark, fitCast)
			b.upClose(func() {
				for _, x := range [2]float64{-.021, .021} {
					b.pipe(bent([]worldModelPoint{m.point(x, .004, .012), m.point(x, .004, .096), m.point(x, -.060, .096)}, .055, 3), .0125, 5, cable, fitHose)
					b.nut(level(m.point(x, -.085, .096), 0), .018, .025, shipBrass)
				}
			})
		default: // two pipes in a saddle
			b.pad(m.move(0, .004, 0), .090, .026, .028, .006, dark, fitCast)
			for _, x := range [2]float64{-.024, .024} {
				b.rod(m.point(x, -.060, .014), m.point(x, -.009, .014), .0115, 6, shipBrass, fitTube)
			}
		}
	}
}

// barredLamp is a foot lamp: a long lens let into a housing behind two bars.
func (b *worldModelBuilder) barredLamp(m mount, steel, lamp [3]int) {
	b.pad(m, .056, .092, .006, .002, steel, fitSmooth)
	m = m.move(0, 0, .006)
	b.lens(m.point(0, 0, .0005), worldModelPoint{}.along(m.u, .017), worldModelPoint{}.along(m.v, .030), .009, b.facets(.030, 10, 6), lamp)
	b.upClose(func() {
		for _, y := range [2]float64{-.037, .037} {
			b.pad(m.move(0, y, 0), .040, .010, .012, .002, steel, fitSmooth)
		}
		for _, x := range [2]float64{-.006, .006} {
			b.wedge(m.move(x, 0, .012), .003, .084, .003, .084, .003, true, shadeRGB(steel, .8), fitTube, fitTube)
		}
	})
}

// tableKnee is a gusset from the waist out to the case's corner, a broad flange
// down its slope and a hole through its web.
func (b *worldModelBuilder) tableKnee(m mount, steel, dark [3]int) {
	const thick, broad, out, foot, brow, chin = .022, .044, .190, .048, .072, .176
	web := mount{m.at, m.out, m.v, worldModelPoint{}.along(m.u, -1)}
	if b.coarse { // one solid as broad as the flange
		b.cutPlate(web.move(0, 0, -broad/2), [][2]float64{{0, .045}, {foot, brow}, {out, chin}, {out, tableCase}, {0, tableCase}}, plateCut{thick: broad, against: 2, open: true}, steel, fitSmooth, fitSmooth)
		b.partsTo(3)()
		return
	}
	web = web.move(0, 0, -thick/2)
	b.cutPlate(web, [][2]float64{{0, .045}, {foot, .045}, {foot, brow}, {out, chin}, {out, tableCase}, {0, tableCase}}, plateCut{thick: thick, against: 2, open: true}, steel, fitSmooth, fitSmooth)
	for _, f := range [2]mount{web.move(.056, .133, thick+.0015), web.move(.056, .133, -.0015).back()} {
		b.shape(f, ringCorners(.026, 8), shadeRGB(steel, .22), fitSunk)
	}
	run, rise := out-foot, chin-brow
	long := math.Hypot(run, rise)
	way := worldModelPoint{}.along(m.out, run/long).along(m.v, rise/long)
	b.pad(mount{m.point(0, (brow+chin)/2, (foot+out)/2), m.u, way, m.u.cross(way)}, broad, long, .009, .003, dark, fitSmooth)
}

// tableCase is the instrument case: a panel to a side between corner irons, a
// lit slot under the rim, and the rim with its brass bevel in degrees.
func (b *worldModelBuilder) tableCase(steel, lamp [3]int) {
	dark := shadeRGB(steel, .62)
	b.eightSided([][2]float64{{caseReach, tableCase}, {caseReach, .306}, {slotReach, .312}}, caseCut, steel, fitPaint, false)
	b.eightSided([][2]float64{{slotReach, .312}, {slotReach, tableShelf}}, caseCut, shadeRGB(steel, .25), fitSmooth, false)
	b.eightSided([][2]float64{{rimReach, tableShelf}, {rimReach, .352}}, caseCut, steel, fitSmooth, false)
	b.eightSided([][2]float64{{rimReach, .352}, {topReach, tableTop}}, caseCut, shipBrass, fitTube, false)
	for k := range 8 {
		slot := tableSide(k, slotReach+.0015, .317)
		b.lampPane(slot.at, worldModelPoint{}.along(slot.u, .118), worldModelPoint{}.along(slot.v, .0032), lamp)
		iron := tableCorner(k, caseReach, caseCut, tableCase)
		for _, z := range [2]float64{.017, .097} {
			b.pad(iron.move(0, z, 0), .0556, .030, .012, .005, dark, fitCast)
		}
		// Five degree marks to a side, the middle one long.
		bevel := tableSide(k, (rimReach+topReach)/2, (.352+tableTop)/2).tip(math.Atan2(rimReach-topReach, tableTop-.352))
		b.upClose(func() {
			for i, long := range [5]float64{.007, .007, .014, .007, .007} {
				b.plate(bevel.move(float64(i-2)*.046, long/2-.009, .0015), .0026, long, shipInk, fitMatte)
			}
		})
	}
}

// tableControls is what each side of the case carries.
func (b *worldModelBuilder) tableControls(steel, lamp [3]int) {
	dark, brass := shadeRGB(steel, .62), shipBrass
	side := func(k int) mount { return tableSide(k, caseReach, .248) }

	m := side(0) // the switches
	b.switchPlate(m.move(-.030, 0, 0), .140, .082, 3, 4)
	b.gauge(m.move(.078, .006, 0), .024)

	m = side(1) // the chart drawer
	b.pad(m, .200, .084, .010, .004, steel, fitWorn)
	b.drawerName(m.move(0, .018, .010))
	b.handle(m.move(0, -.018, .010), .080, .016, .0055, brass, fitTube)

	m = side(2) // the speaker and its mouthpiece
	b.pad(m.move(-.034, 0, 0), .130, .084, .010, .005, steel, fitGrille)
	b.turnedOr(m.move(.070, 0, 0), [][2]float64{{.024, 0}, {.012, .008}, {.013, .018}, {.026, .030}, {.018, .030}, {0, .018}}, [][2]float64{{.013, 0}, {.026, .030}, {0, .030}}, 8, brass, fitTube)

	m = side(3) // two gauges on one pipe
	for _, x := range [2]float64{-.056, .056} {
		b.gauge(m.move(x, .008, 0), .031)
	}
	b.rod(m.point(-.0172, .008, .008), m.point(.0172, .008, .008), .007, 6, brass, fitTube)
	b.plate(m.move(0, -.0435, .0018), .150, .022, shipLetters, fitStencil)

	m = side(4) // the keys and their lamp
	b.taper(m.move(-.026, 0, 0), .150, .084, .138, .072, .016, .004, false, dark, fitKeys)
	b.turned(m.move(.078, .016, 0), [][2]float64{{.020, 0}, {.020, .008}, {.015, .012}, {0, .012}}, 8, brass, fitTube)
	b.lens(m.point(.078, .016, .0125), worldModelPoint{}.along(m.u, .013), worldModelPoint{}.along(m.v, .013), .007, b.facets(.013, 8, 6), shipAmber)
	b.pad(m.move(.078, -.026, 0), .038, .022, .006, .002, brass, fitBrass)

	b.chartDrawer(side(5), steel)

	m = side(6) // a panel from another ship
	b.pad(m, .218, .092, .007, .003, [3]int{104, 108, 100}, fitWorn)
	b.pad(m.move(-.040, .004, .007), .100, .066, .006, .002, [3]int{92, 96, 90}, fitLouvre)
	b.plate(m.move(.062, .018, .0088), .070, .024, [3]int{40, 44, 48}, fitStencil)
	b.pad(m.move(.062, -.020, .007), .070, .022, .004, .001, shipHazard, fitHazard)

	m = side(7) // the projector's knobs
	b.pad(m, .200, .082, .007, .003, brass, fitBrass)
	for i := range 3 {
		k := m.move(.062*float64(i-1), .004, .007)
		b.turnedOr(k, [][2]float64{{.022, 0}, {.016, .006}, {.013, .020}, {0, .020}}, [][2]float64{{.020, 0}, {.014, .020}, {0, .020}}, 9, [3]int{46, 48, 54}, fitSmooth)
		b.upClose(func() {
			b.plate(k.spin(.9*float64(i-1)-.3).move(0, .0055, .0215), .0025, .011, shipDial, fitMatte)
		})
	}
}

// chartDrawer is a drawer left open, rolled charts in it.
func (b *worldModelBuilder) chartDrawer(m mount, steel [3]int) {
	const w, h, open = .186, .080, .040
	dark, paper := shadeRGB(steel, .5), [3]int{206, 192, 154}
	if b.coarse {
		done := b.partsTo(0)
		b.wedge(m, w-.014, h-.018, w-.014, h-.018, open, false, dark, fitSmooth, fitSmooth)
		done()
	}
	b.upClose(func() {
		for _, s := range [2]float64{-1, 1} {
			b.pad(m.move(s*(w/2-.010), -.004, 0), .006, h-.018, open, .0001, dark, fitSmooth)
		}
		b.pad(m.move(0, -.028, 0), w-.026, .014, open, .0001, dark, fitSmooth)
		for i, y := range [2]float64{-.0085, .014} {
			r := .0125 - .002*float64(i)
			x := .010 * float64(1-2*i)
			b.pipe([]worldModelPoint{m.point(x-.066, y, .022-.004*float64(i)), m.point(x+.066, y, .022-.004*float64(i))}, r, 7, paper, fitMatte)
		}
	})
	front := m.move(0, 0, open)
	b.brick(front, w, h, .010, .003, steel, fitWorn)
	b.drawerName(front.move(0, .018, .010))
}

// drawerName is the brass plate that says what a drawer holds.
func (b *worldModelBuilder) drawerName(m mount) {
	b.pad(m, .070, .022, .004, .001, shipBrass, fitBrass)
	b.writing(m.move(0, 0, .0056), 2, .050, shipInk)
}

// writing is n lines of a hand too small to read, the last of them short.
func (b *worldModelBuilder) writing(m mount, n int, w float64, ink [3]int) {
	b.upClose(func() {
		for i := range n {
			long := w
			if i == n-1 {
				long = .55 * w
			}
			b.plate(m.move((long-w)/2, (float64(n-1)/2-float64(i))*.0065, 0), long, .0022, ink, fitMatte)
		}
	})
}

// tableRail is the elbow rail round the rim: a casting on every corner, tubes
// from one to the next, and a cord grip where the officers stand.
func (b *worldModelBuilder) tableRail(steel [3]int) {
	const reach, out, low, high, grip = .4455, .458, .326, .352, .076
	cord := [3]int{124, 86, 56}
	half := rimReach*math.Tan(math.Pi/8) - caseCut // of a wide side of the rim
	for k := range 8 {
		corner := level(worldModelPoint{0, 0, low}, facetAngle(k, 8))
		var plan [][2]float64
		for _, p := range [...]worldModelPoint{
			tableSide(k, rimReach, 0).point(half, 0, 0), tableSide(k, out, 0).point(half, 0, 0), worldModelPoint{}.along(corner.v, out/math.Cos(math.Pi/8)),
			tableSide(k+1, out, 0).point(-half, 0, 0), tableSide(k+1, rimReach, 0).point(-half, 0, 0),
		} {
			plan = append(plan, [2]float64{p.dot(corner.u), p.dot(corner.v)})
		}
		b.cutPlate(corner, plan, plateCut{thick: high - low, against: 1}, shadeRGB(steel, .62), fitCast, fitSmooth)
		b.nut(corner.move(0, .466, high-low), .0115, .008, shipBrass)
		side := tableSide(k, reach, (low+high)/2)
		tube := func(from, to float64) {
			b.rod(side.point(from, 0, 0), side.point(to, 0, 0), .0095, 6, steel, fitTube)
		}
		if k != 0 && k != 2 && k != 5 {
			tube(-half, half)
			continue
		}
		tube(-half, -grip)
		b.pipe([]worldModelPoint{side.point(-grip, 0, 0), side.point(grip, 0, 0)}, .0125, 8, cord, fitHose)
		tube(grip, half)
	}
}

// tableGlass is the table's top: a steel margin round a dark glass with a chart
// in it.
func (b *worldModelBuilder) tableGlass(steel, lamp [3]int) {
	outer, inner := tableRing(topReach, caseCut, tableTop), tableRing(glassReach, glassCut, tableTop)
	b.nextPart()
	for k := range outer {
		j := (k + 1) % len(outer)
		w, w1 := pointGap(outer[k], outer[j])/2, pointGap(inner[k], inner[j])/2
		b.fitted([]worldModelPoint{outer[k], outer[j], inner[j], inner[k]}, [][2]float64{{-1, -1}, {1, -1}, {w1 / w, 1}, {-w1 / w, 1}}, nil, [2]float64{w, pointGap(outer[k], inner[k]) / 2}, shadeRGB(steel, .62), fitSmooth)
	}
	for k := 1; k+1 < len(inner); k++ {
		p := [3]worldModelPoint{inner[0], inner[k], inner[k+1]}
		var uv [3][2]float64
		for i, q := range p {
			uv[i] = [2]float64{q.x * .7 / glassReach, q.y * .7 / glassReach}
		}
		b.surfaceTriangle(p, uv, shadeRGB(lamp, .45), worldScreen)
	}
}

// rimSpot is a level mount on the table's margin at an angle, facing the middle.
func rimSpot(angle, reach float64) mount {
	s, c := math.Sincos(angle)
	return level(worldModelPoint{reach * c, reach * s, tableTop}, angle+math.Pi)
}

// tableProjectors are the four heads on the margin's corners that throw the
// light, each a hooded lens tilted at the tower.
func (b *worldModelBuilder) tableProjectors(steel, lamp [3]int) {
	const wide, deep, low, high, back = .040, .046, .010, .034, .014
	for i := range 4 {
		at := rimSpot(facetAngle(2*i, 8), .412)
		// Seen from its side, in over the table to the right.
		body := mount{at.at, at.v, at.out, at.u}.move(0, 0, -wide/2)
		b.cutPlate(body, [][2]float64{{0, 0}, {deep, 0}, {deep, low}, {back, high}, {0, high - .008}}, plateCut{thick: wide, open: true}, shadeRGB(steel, .8), fitSmooth, fitSmooth)
		b.pad(mount{at.point(0, 0, (high-.008)/2), at.u, at.out, worldModelPoint{}.along(at.v, -1)}, .030, .018, .004, .001, shipBrass, fitLouvre)
		lens := mount{at.point(0, (deep+back)/2, (high+low)/2), worldModelPoint{}.along(at.u, -1), at.out, at.v}.tip(math.Atan2(deep-back, high-low))
		b.upClose(func() { b.turned(lens, [][2]float64{{.0185, 0}, {.0165, .006}, {0, .006}}, 8, shipBrass, fitTube) })
		b.lens(lens.point(0, 0, .0065), worldModelPoint{}.along(lens.u, .013), worldModelPoint{}.along(lens.v, .013), .004, b.facets(.013, 8, 6), lamp)
	}
}

// tableMarkers are what the crew counts its companies with: chessmen carved in
// Seabright and a pewter goat.
func (b *worldModelBuilder) tableMarkers() {
	pale, dark := [3]int{196, 154, 98}, [3]int{92, 58, 40}
	king := [][2]float64{{.0130, 0}, {.0120, .006}, {.0055, .011}, {.0045, .030}, {.0100, .037}, {.0075, .046}, {0, .048}}
	pawn := [][2]float64{{.0115, 0}, {.0045, .009}, {.0040, .018}, {.0080, .024}, {0, .034}}
	peg := [][2]float64{{.0110, 0}, {.0060, .036}, {0, .036}}
	for _, p := range [...]struct {
		angle, reach float64
		piece        [][2]float64
		col          [3]int
	}{{-.12, .364, king, dark}, {.05, .372, pawn, dark}, {math.Pi/2 - .10, .366, king, pale}, {math.Pi/2 + .05, .372, pawn, pale}} {
		b.turnedOr(rimSpot(p.angle, p.reach), p.piece, peg, 6, p.col, fitMatte)
	}
	b.pewterGoat(rimSpot(-.62, .364).spin(1.1))
}

// pewterGoat stands on the mount, looking down its v.
func (b *worldModelBuilder) pewterGoat(m mount) {
	pewter := [3]int{150, 156, 162}
	b.pad(m, .026, .048, .004, .001, shadeRGB(pewter, .7), fitTube)
	for _, y := range [2]float64{-.012, .012} {
		b.wedge(m.move(0, y, .004), .013, .006, .012, .005, .012, false, pewter, fitTube, fitTube)
	}
	b.wedge(m.move(0, 0, .016), .016, .036, .011, .030, .014, true, pewter, fitTube, fitTube)
	neck := m.move(0, .013, .030).tip(.5)
	b.wedge(neck, .010, .009, .006, .007, .010, false, pewter, fitTube, fitTube)
	b.wedge(neck.move(0, .004, .010), .009, .018, .006, .012, .009, true, pewter, fitTube, fitTube)
	b.upClose(func() {
		for _, x := range [2]float64{-.003, .003} {
			b.sweep([]worldModelPoint{neck.point(x, .002, .019), neck.point(1.6*x, -.004, .027), neck.point(2.4*x, -.013, .026)}, func(t float64) float64 { return .0024 - .0014*t }, 3, shadeRGB(pewter, .8), fitTube, false)
		}
	})
}

// tableMap is a parish map hung over the rail under the dagger that pins it.
func (b *worldModelBuilder) tableMap() {
	const wide = .110
	paper, iron, ink := [3]int{208, 190, 146}, [3]int{150, 156, 162}, [3]int{84, 52, 32}
	m := tableSide(7, 0, 0).move(-.030, 0, 0)
	// (reach, height) from its foot over the rail, and on across the margin; a
	// sheet to each storey it passes.
	for _, run := range [...][][2]float64{
		{{.461, .222}, {.4665, .280}, {.4635, tableShelf}},
		{{.4635, tableShelf}, {.460, .340}, {.446, .3535}, {.424, .3605}, {.398, .3660}},
		{{.398, .3660}, {.350, .3685}},
	} {
		n := len(run) - 1
		b.skin(1, n, func(s, t float64) worldModelPoint {
			k := t * float64(n)
			i := min(int(k), n-1)
			at := func(c int) float64 { return mathutil.Lerp(run[i][c], run[i+1][c], k-float64(i)) }
			return m.point((s-.5)*wide, at(1), at(0))
		}, paper, fitMatte)
	}
	b.writing(m.move(-.010, .238, .4650), 2, .064, ink)
	b.writing(m.move(0, .3589, .4358).tip(math.Atan2(.022, .007)), 3, .078, ink)
	// The shore, a road up from it and a cross where the tower stands.
	b.upClose(func() {
		for _, line := range [...][][2]float64{
			{{-.050, .262}, {-.030, .268}, {-.010, .260}, {.022, .263}, {.050, .254}},
			{{-.008, .264}, {-.002, .280}, {.014, .288}, {.018, .304}},
			{{.010, .302}, {.026, .316}},
			{{.026, .302}, {.010, .316}},
		} {
			for i := range line[1:] {
				p, q := line[i], line[i+1]
				b.plate(m.move((p[0]+q[0])/2, (p[1]+q[1])/2, .4684).spin(math.Atan2(q[1]-p[1], q[0]-p[0])), math.Hypot(q[0]-p[0], q[1]-p[1]), .0024, ink, fitMatte)
			}
		}
	})
	k := level(m.point(.014, .3690, .372), math.Atan2(m.out.y, m.out.x)).tip(.22).spin(.5)
	b.taper(k, .011, .003, .015, .004, .040, .001, false, iron, fitTube)
	b.brick(k.move(0, 0, .040), .038, .009, .006, .002, shipBrass, fitTube)
	b.turned(k.move(0, 0, .046), [][2]float64{{.0045, 0}, {.0045, .030}}, 6, [3]int{96, 44, 34}, fitMatte)
	b.turned(k.move(0, 0, .076), [][2]float64{{.0045, 0}, {.0080, .005}, {.0045, .011}, {0, .011}}, 6, shipBrass, fitTube)
}

// inLight turns what build adds into a hologram, its level lines fine times as
// close as they are by themselves.
func (b *worldModelBuilder) inLight(fine float64, build func()) {
	from := len(b.triangles)
	build()
	for i := range b.triangles[from:] {
		f := &b.triangles[from+i]
		f.material, f.fit, f.rounded = worldHologram, faceFit{}, false
	}
	b.levels(from)
	for i := range b.triangles[from:] {
		for k := range 3 {
			b.triangles[from+i].uv[k][1] *= fine
		}
	}
}

// lightHill is a hill over the chart, at an angle and a reach from the tower:
// deep that way, long across it, on an uneven foot.
func (b *worldModelBuilder) lightHill(angle, reach, deep, long, high float64, col [3]int) {
	shape, sides := [][2]float64{{1, 0}, {.66, .42}, {.32, .78}, {0, 1}}, 10
	if b.coarse {
		shape, sides = [][2]float64{{1, 0}, {.50, .62}, {0, 1}}, 6
	}
	s, c := math.Sincos(angle)
	m := level(worldModelPoint{reach * c, reach * s, tableGround}, angle)
	at := func(k, i int) worldModelPoint {
		sn, cs := math.Sincos(mathutil.RingAngle(k, sides))
		r, up := shape[i][0]*(1+.10*sn+.08*(cs*cs-sn*sn)*s), shape[i][1]
		return m.point(long*(r*cs+.22*up*c), deep*(r*sn-.10*up), up*high)
	}
	b.nextPart()
	from, foot := len(b.triangles), make([]worldModelPoint, sides)
	for k := range sides {
		foot[sides-1-k] = at(k, 0)
		for i := range shape[1:] {
			b.quad(at(k, i), at(k+1, i), at(k+1, i+1), at(k, i+1), col, worldFitting, 1)
		}
	}
	for i := range b.triangles[from:] {
		b.triangles[from+i].part = b.parts
	}
	b.bury(foot...)
}

// lightLand is the country round the tower: its hills, the town road and the
// woods.
func (b *worldModelBuilder) lightLand(col [3]int) {
	for _, h := range [...][5]float64{
		{.35, .238, .046, .054, .032}, {.82, .274, .034, .042, .038}, {1.75, .222, .062, .068, .048}, {2.41, .262, .046, .062, .058},
		{3.11, .222, .062, .072, .042}, {3.86, .262, .046, .060, .064}, {4.62, .224, .060, .070, .038}, {5.20, .268, .034, .040, .028},
	} {
		b.lightHill(h[0], h[1], h[2], h[3], h[4], col)
	}
	b.upClose(func() {
		for _, t := range [...][2]float64{{.066, .252}, {.082, .270}, {.098, .250}, {.112, .268}, {.092, .228}, {.112, .234}, {-.122, -.262}, {-.138, -.274}, {-.110, -.282}, {-.271, .104}, {-.284, .088}, {-.274, -.096}} {
			b.turned(level(worldModelPoint{t[0], t[1], tableGround}, t[0]*40), [][2]float64{{.0085, 0}, {0, .028}}, 4, col, fitSmooth)
		}
		road := [...]worldModelPoint{{.150, 0, 0}, {.195, .012, 0}, {.235, .000, 0}, {.262, -.030, 0}, {.312, -.040, 0}}
		for i := range len(road) - 1 {
			d := road[i+1].minus(road[i])
			mid := road[i].along(d, .5)
			b.plate(level(worldModelPoint{mid.x, mid.y, tableGround}, math.Atan2(d.y, d.x)), .010, math.Hypot(d.x, d.y), shadeRGB(col, .6), fitSmooth)
		}
	})
}

// lightPens are the goat pens under the tower, the goats in them, and behind
// them the ditch.
func (b *worldModelBuilder) lightPens(col [3]int) {
	amber := [3]int{255, 190, 90}
	m := level(worldModelPoint{.232, -.112, tableGround}, -.45) // v away from the tower
	const w, h, high = .104, .066, .017
	for _, f := range [...]struct{ x, y, long, turn float64 }{{0, -h / 2, w, -math.Pi / 2}, {0, h / 2, w, math.Pi / 2}, {-w / 2, 0, h, math.Pi}, {.006, 0, h, 0}, {w / 2, 0, h, 0}} {
		for _, back := range [2]float64{0, math.Pi} { // seen from both sides
			b.plate(m.move(f.x, f.y, high/2).side(f.turn+back).move(0, 0, .0002), f.long-.002, high, shadeRGB(col, .7), fitSmooth)
		}
	}
	b.upClose(func() {
		for _, g := range [...][3]float64{{-.032, -.010, .5}, {-.014, .014, 2.2}, {.030, .002, -1.1}, {-.078, .004, 1.4}} {
			goat := m.move(g[0], g[1], 0).spin(g[2])
			b.wedge(goat.move(0, 0, .006), .011, .027, .009, .024, .013, false, amber, fitSmooth, fitSmooth)
			b.wedge(goat.move(0, .017, .013), .007, .012, .004, .006, .015, false, amber, fitSmooth, fitSmooth)
		}
		// The ditch: a bright line under the bank they dug out of it.
		ditch := [...][2]float64{{-.104, .000}, {-.066, .056}, {.034, .060}, {.082, .034}}
		for i := range len(ditch) - 1 {
			p, q := m.point(ditch[i][0], ditch[i][1], 0), m.point(ditch[i+1][0], ditch[i+1][1], 0)
			d := q.minus(p)
			at, long := level(p.along(d, .5), math.Atan2(d.y, d.x)), pointGap(p, q)
			b.plate(at.move(-.008, 0, .001), .006, long, amber, fitSmooth)
			b.wedge(at, .010, long, .003, long-.004, .008, false, shadeRGB(col, .45), fitSmooth, fitSmooth)
		}
	})
}

// arch is a pointed window or door on the mount.
func (b *worldModelBuilder) arch(m mount, w, h float64, col [3]int) {
	b.shape(m, [][2]float64{{-w / 2, -h / 2}, {w / 2, -h / 2}, {w / 2, .15 * h}, {0, h / 2}, {-w / 2, .15 * h}}, col, fitSmooth)
}

// towerWall is one of the tower's eight walls between two rings of its corners,
// (radius, height), and up how far of it the mount stands.
func towerWall(k int, low, high [2]float64, up float64) mount {
	c := math.Cos(math.Pi / 8)
	foot, head := tableSide(k, low[0]*c, tableGround+low[1]), tableSide(k, high[0]*c, tableGround+high[1])
	way := head.at.minus(foot.at)
	v := way.unit()
	return mount{foot.at.along(way, up), foot.u, v, foot.u.cross(v)}
}

// lightTower is the Mage Tower: buttresses and four turrets round its foot, two
// arcaded galleries, the lantern and the spire.
func (b *worldModelBuilder) lightTower(col [3]int) {
	blue, pale := [3]int{80, 150, 255}, [3]int{210, 255, 250}
	turn := func(profile [][2]float64, col [3]int) {
		z := profile[0][1]
		own := make([][2]float64, len(profile))
		for i, p := range profile {
			own[i] = [2]float64{p[0], p[1] - z}
		}
		b.turned(level(worldModelPoint{0, 0, tableGround + z}, math.Pi/8), own, 8, col, fitSmooth)
	}
	foot, hip, neck := [2]float64{.080, .018}, [2]float64{.0712, tableSky - tableGround}, [2]float64{.063, .222}
	mid, brow := [2]float64{.054, .254}, [2]float64{.052, .344}
	lamp, eave := [2]float64{.045, .372}, [2]float64{.045, .420}
	turn([][2]float64{{.118, 0}, {.112, .018}, foot, hip}, col)
	turn([][2]float64{hip, neck, {.077, .234}}, col)
	turn([][2]float64{{.077, .234}, {.077, .250}}, blue)
	turn([][2]float64{mid, brow, {.064, .354}}, col)
	turn([][2]float64{{.064, .354}, {.064, .368}}, blue)
	turn([][2]float64{lamp, eave}, col)
	turn([][2]float64{eave, {.058, .424}, {.003, .512}}, blue)
	turn([][2]float64{{.003, .512}, {.0065, .518}, {0, .540}}, pale)
	for k := range 8 {
		b.arch(towerWall(k, foot, neck, .88).move(0, 0, .001), .030, .036, pale)
		b.arch(towerWall(k, mid, brow, .74).move(0, 0, .001), .026, .036, pale)
		b.arch(towerWall(k, lamp, eave, .5).move(0, 0, .001), .020, .040, pale)
		if k == 0 {
			b.arch(towerWall(k, foot, neck, .16).move(0, 0, .001), .036, .062, [3]int{255, 214, 120})
			continue
		}
		b.upClose(func() {
			for i := range 3 {
				b.plate(towerWall(k, foot, neck, .26+.17*float64(i)).move(0, 0, .001), .007, .020, pale, fitSmooth)
			}
			b.plate(towerWall(k, mid, brow, .26).move(0, 0, .001), .007, .024, pale, fitSmooth)
		})
	}
	b.upClose(func() {
		for k := range 8 { // a buttress at each corner
			s, c := math.Sincos(facetAngle(k, 8))
			out := worldModelPoint{c, s, 0}
			m := mount{worldModelPoint{0, 0, tableGround}, out, worldModelPoint{0, 0, 1}, worldModelPoint{s, -c, 0}}
			b.cutPlate(m.move(0, 0, -.004), [][2]float64{{.103, foot[1]}, hip, foot}, plateCut{thick: .008, against: 2, open: true}, col, fitSmooth, fitSmooth)
		}
	})
	for i := range 4 {
		s, c := math.Sincos(facetAngle(i, 4))
		at := level(worldModelPoint{.090 * c, .090 * s, tableGround + foot[1]}, 0)
		b.turnedOr(at, [][2]float64{{.0140, 0}, {.0125, .060}, {.0170, .066}}, [][2]float64{{.0140, 0}, {.0170, .066}}, 6, col, fitSmooth)
		b.turned(at.move(0, 0, .066), [][2]float64{{.0170, 0}, {0, .034}}, 6, blue, fitSmooth)
	}
	b.upClose(func() {
		for i := range 3 { // the steps to the door
			deep := .010 * float64(3-i)
			b.wedge(level(worldModelPoint{townReach + deep/2, 0, tableGround + .006*float64(i)}, 0), .044, deep, .044, deep, .006, false, shadeRGB(col, .5), fitSmooth, fitSmooth)
		}
	})
}

// shipOver is how far off the tower's middle the warship hangs, either way.
const shipOver = .095

// shipHang hangs the warship nose down over the table, from its own units.
func shipHang() propTransform {
	sn, cs := math.Sincos(.30)
	return propTransform{turn: propPitch(cs, sn), scale: .056, shift: worldModelPoint{shipOver, shipOver, .945}}
}

// lightShip is the warship in red over the tower, and the beam it lets down
// beside it.
func (b *worldModelBuilder) lightShip() {
	red, line, fire := [3]int{255, 84, 48}, [3]int{255, 178, 140}, [3]int{255, 226, 170}
	from, panels := len(b.triangles), 0
	sheet := func(col [3]int, p ...worldModelPoint) {
		b.fitted(p, fitCorners, nil, [2]float64{1, 1}, col, fitSmooth)
	}
	eachShipPanel(func(p [4]worldModelPoint) {
		if panels%8 == 0 { // the skin from one station to the next
			b.nextPart()
		}
		panels++
		if worldTriangleNormal(p[0], p[1], p[2]).dot(p[3].minus(p[0])) > 0 { // a twisted panel, folded to bulge
			p = [4]worldModelPoint{p[1], p[2], p[3], p[0]}
		}
		sheet(red, p[:]...)
	})
	for i := range len(shipStations) - 1 { // its edge
		p, q := shipStations[i], shipStations[i+1]
		for _, s := range [2]float64{-1, 1} {
			c := [4]worldModelPoint{{p.x, s * (p.half + .03), -.07}, {q.x, s * (q.half + .03), -.07}, {q.x, s * (q.half + .03), .07}, {p.x, s * (p.half + .03), .07}}
			if s > 0 {
				c = [4]worldModelPoint{c[1], c[0], c[3], c[2]}
			}
			b.nextPart()
			sheet(line, c[:]...)
		}
	}
	for _, side := range [2]float64{-1, 1} {
		b.upClose(func() {
			for _, j := range [2][2]float64{{1.18, .30}, {-1.10, .30}} { // the lift jets in its belly
				at := shipSkin(j[0], j[1]*side, true)
				b.shape(mount{at.along(worldModelPoint{0, 0, 1}, -.06), worldModelPoint{0, 1, 0}, worldModelPoint{1, 0, 0}, worldModelPoint{0, 0, -1}}, ringCorners(.34, 8), fire, fitSmooth)
			}
		})
		// The fins on its shoulders and the long guns down its flanks.
		seat := shipPane([4][2]float64{{-3.6, .55}, {-2.9, .55}, {-2.9, .85}, {-3.6, .85}}, side, .03)
		up := worldTriangleNormal(seat[0], seat[1], seat[2]).unit()
		fore := worldModelPoint{0, 1, 0}.cross(up).unit()
		b.wedge(mount{seat[0].along(seat[2].minus(seat[0]), .5), fore, up.cross(fore), up}, .84, .16, .5, .10, .75, false, line, fitSmooth, fitSmooth)
		b.wedge(facing(worldModelPoint{.45, side * 2.92, -.02}, -side*.33), .20, .22, .10, .12, 2.1, false, line, fitSmooth, fitSmooth)
	}
	b.cutPlate(mount{worldModelPoint{0, .62, 0}, worldModelPoint{1, 0, 0}, worldModelPoint{0, 0, 1}, worldModelPoint{0, -1, 0}}, [][2]float64{{-1.35, .765}, {.26, .668}, {-.05, 1.04}, {-1.18, 1.04}}, plateCut{thick: 1.24, open: true}, line, fitSmooth, fitSmooth)
	engine := facing(worldModelPoint{shipSternX, 0, .05}, math.Pi)
	b.wedge(engine, 4.2, 1.05, 3.9, .95, .62, false, red, fitSmooth, fitSmooth)
	for _, y := range [4]float64{-1.4, -.5, .5, 1.4} {
		b.shape(engine.move(y, 0, .65), ringCorners(.31, 8), fire, fitSmooth)
	}
	hang := shipHang()
	for i, f := range b.triangles[from:] {
		b.triangles[from+i] = hang.face(f)
	}
	b.turned(level(worldModelPoint{shipOver, shipOver, tableGround}, 0), [][2]float64{{.018, 0}, {.010, hang.shift.z - .042 - tableGround}}, 8, red, fitSmooth)
}
