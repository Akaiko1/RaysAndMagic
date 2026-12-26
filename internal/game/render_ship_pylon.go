package game

import (
	"math"

	"ugataima/internal/mathutil"
)

var (
	// The sheds: steel under a clear glaze, and brown stoneware between.
	pylonSheds = [2][3]int{{92, 112, 126}, {98, 54, 40}}
)

// shipEye is how high an eye is on a model as tall as these two.
const shipEye = .4

// buildPylonModel is a humming column: an open copper coil on an eight-sided
// plinth, bus bars up to a stack of glazed sheds on live glass, and two corona
// rings standing off its head on struts.
func buildPylonModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	up := level(worldModelPoint{}, math.Pi/2)
	b.pylonPlinth(up, steel)
	b.pylonCoil(up.move(0, 0, .084), steel)
	z := b.pylonStack(up, .248, []float64{.128, .102, .128, .102}, steel, lamp)
	z = b.pylonWindow(up, z, steel, lamp)
	z = b.pylonStack(up, z, []float64{.122, .096, .122, .096, .122}, steel, lamp)
	b.pylonHead(up.move(0, 0, z), steel)
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// pylonPlinth is the foot: something else on each of its eight faces.
func (b *worldModelBuilder) pylonPlinth(up mount, steel [3]int) {
	const r, high = .262, .068
	dark := shadeRGB(steel, .6)
	b.cutPlate(up, ringCorners(r, 8), plateCut{thick: high, bevel: .010}, steel, fitWorn, fitWorn)
	b.cutPlate(up.move(0, 0, high), ringCorners(.212, 8), plateCut{thick: .016, bevel: .005}, dark, fitSmooth, fitSmooth)
	b.bolts(up.move(0, 0, high), 8, .235, .012, steel)
	up.around(8, r*math.Cos(math.Pi/8), math.Pi/8, func(i int, at mount) {
		at = at.move(0, .030, 0)
		switch i {
		case 0, 4: // the maker's plate
			b.pad(at, .112, .040, .006, .003, shipBrass, fitBrass)
			b.plate(at.move(0, 0, .0076), .076, .020, shipInk, fitStencil)
		case 2, 6: // a cable to the deck in its gland
			b.turnedOr(at, [][2]float64{{.024, 0}, {.024, .006}, {.016, .012}, {0, .012}}, [][2]float64{{.024, 0}, {.016, .012}, {0, .012}}, 8, shipBrass, fitTube)
			b.pipe([]worldModelPoint{at.point(0, 0, .012), at.point(0, -.006, .024), at.point(0, -.030, .030)}, .0095, 6, shipRubber, fitHose)
		case 5:
			b.gauge(at, .019)
		default:
			b.pad(at, .130, .044, .007, .004, shadeRGB(steel, .9), fitLouvre)
		}
	})
}

// pylonCoil is the primary: four open turns of copper tube in dark combs round
// the column's shoe, and the bars that carry its current up.
func (b *worldModelBuilder) pylonCoil(m mount, steel [3]int) {
	const turns, sides, tube, tooth = 4, 16, .0105, .016
	const pitch, top = tooth + 2*tube, turns*(tooth+2*tube) + tooth
	dark := shadeRGB(steel, .42)
	b.turned(m, [][2]float64{{.110, 0}, {.110, top}}, fullOr(b, sides, 8), shadeRGB(steel, .8), fitLouvre)
	radius := func(k int) float64 { return .194 - .008*float64(k) }
	for k := range turns + 1 {
		at := m.move(0, 0, float64(k)*pitch)
		at.around(4, radius(k)-.022, math.Pi/4, func(_ int, tine mount) {
			tine = tine.move(0, tooth/2, 0)
			if b.coarse {
				b.plate(tine.move(0, 0, .044), .030, tooth, dark, fitSmooth)
				return
			}
			b.wedge(tine, .030, tooth, .026, tooth, .044, false, dark, fitSmooth, fitSmooth)
		})
		if k < turns {
			b.ringTube(at.move(0, 0, tooth+tube), radius(k), tube, sides, 4, shipCopper, fitTube)
		}
	}
	for _, a := range [3]float64{math.Pi / 16, 15 * math.Pi / 16, 25 * math.Pi / 16} {
		bar := m.side(a).move(0, 0, .120)
		b.wedge(bar.move(0, top/2, 0), .034, top, .030, top, .009, true, shipCopper, fitTube, fitTube)
		b.nut(bar.move(0, top-.012, .009), .009, .007, shipBrass)
	}
}

// ringTube is a hoop that keeps fewer steps in a coarse build.
func (b *worldModelBuilder) ringTube(m mount, radius, r float64, steps, sides int, col [3]int, look int) {
	defer b.partsTo(steps)()
	b.hoop(m, radius, r, fullOr(b, steps, steps*5/8), fullOr(b, sides, 3), col, look)
}

// pylonStack is a flange and the sheds on it, live glass showing between them;
// it returns where they end.
func (b *worldModelBuilder) pylonStack(up mount, z float64, sheds []float64, steel, lamp [3]int) float64 {
	const gap, thick, foot = .010, .029, .020
	b.roundPlate(up.move(0, 0, z), .100, foot, 14, steel, fitSmooth)
	if z += foot; z < shipEye {
		b.bolts(up.move(0, 0, z), 6, .086, .007, shadeRGB(steel, .7))
	}
	for i, r := range sheds {
		profile := fullOr(b, [][2]float64{{.070, 0}, {r, .007}, {r, .013}, {.074, thick}}, [][2]float64{{.070, 0}, {r, .010}, {.074, thick}})
		glass := gap
		if z+gap < shipEye { // nobody sees under it
			profile, glass = profile[1:], gap+profile[1][1]
		}
		b.litTube(up.move(0, 0, z), .062, glass, fullOr(b, coilFacets, 5), 1, lamp, worldCoil)
		b.turned(up.move(0, 0, z+gap), profile, fullOr(b, 16-4*(i%2), 9), pylonSheds[i%2], fitTube)
		z += gap + thick
	}
	return z
}

// roundPlate is a closed disc r wide and thick, its upper edge cut.
func (b *worldModelBuilder) roundPlate(m mount, r, thick float64, sides int, col [3]int, look int) {
	const cut = .005
	if b.coarse {
		b.turned(m, [][2]float64{{0, 0}, {r, 0}, {r, thick}, {0, thick}}, min(sides, 12), col, look)
		return
	}
	b.turned(m, [][2]float64{{0, 0}, {r, 0}, {r, thick - cut}, {r - cut, thick}, {0, thick}}, sides, col, look)
}

// litTube is a standing tube of light, its pattern repeated turns times over
// its height.
func (b *worldModelBuilder) litTube(m mount, r, high float64, sides int, turns float64, lamp [3]int, mat int) {
	top := 2*turns - 1
	for i := range sides {
		s0, c0 := math.Sincos(mathutil.RingAngle(i, sides))
		s1, c1 := math.Sincos(mathutil.RingAngle(i+1, sides))
		b.surfaceQuad([4]worldModelPoint{m.point(r*c0, r*s0, 0), m.point(r*c1, r*s1, 0), m.point(r*c1, r*s1, high), m.point(r*c0, r*s0, high)},
			[4][2]float64{{-1, -1}, {1, -1}, {1, top}, {-1, top}}, lamp, mat)
	}
}

// pylonWindow is the bare glass at the height of an eye, between two collars
// drawn together by rods.
func (b *worldModelBuilder) pylonWindow(up mount, z float64, steel, lamp [3]int) float64 {
	const high, collar, rods = .100, .014, 5
	b.roundPlate(up.move(0, 0, z), .098, collar, 14, shipBrass, fitTube)
	z += collar
	b.litTube(up.move(0, 0, z), .062, high, coilFacets, 1, lamp, worldCoil)
	up.move(0, 0, z).around(rods, .084, .4, func(i int, at mount) {
		b.turned(level(at.at, 0), [][2]float64{{.0055, 0}, {.0055, high}}, 5, shadeRGB(steel, .8), fitTube)
		if i == 0 { // iron comes to it and stays: a horseshoe, and a nail on that
			b.horseshoe(at.move(.006, .052, .0095).spin(.35))
		}
	})
	strap := up.side(math.Pi+.5).move(0, z+high/2, .086)
	b.wedge(strap, .034, high, .034, high, .005, true, shipBrass, fitBrass, fitSmooth)
	b.backedGauge(strap.move(0, 0, .005+.3*.029), .029)
	z += high
	b.roundPlate(up.move(0, 0, z), .098, collar, 14, shipBrass, fitTube)
	return z + collar
}

// backedGauge is a dial of radius r with a case behind it, so that it can hang
// free; the mount is where the two meet.
func (b *worldModelBuilder) backedGauge(m mount, r float64) {
	b.gauge(m, r)
	front := fullOr(b, 0, .42*r) // the far dial has no body of its own
	b.turned(m.move(0, 0, front).back(), [][2]float64{{0, 0}, {1.25 * r, 0}, {1.25 * r, front + .3*r}, {0, front + .3*r}}, 12, shadeRGB(shipBrass, .8), fitTube)
}

// horseshoe hangs flat on the mount, its heels down.
func (b *worldModelBuilder) horseshoe(m mount) {
	if b.coarse {
		b.partsTo(7)()
		return
	}
	iron := [3]int{78, 74, 72}
	path := make([]worldModelPoint, 7)
	for i := range path {
		si, co := math.Sincos(mathutil.Lerp(-.9, math.Pi+.9, float64(i)/6))
		path[i] = m.point(.021*co, .025*si, 0)
	}
	b.pipe(path, .0040, 4, iron, fitTube)
	b.pipe([]worldModelPoint{path[6], path[6].along(worldModelPoint{0, 0, -1}, .030)}, .0018, 3, shadeRGB(iron, 1.3), fitTube)
}

// pylonHead is the bell cap and the rings that keep the light from leaping off.
func (b *worldModelBuilder) pylonHead(m mount, steel [3]int) {
	b.turnedOr(m, [][2]float64{{0, 0}, {.104, 0}, {.104, .014}, {.084, .034}, {.030, .050}, {0, .050}},
		[][2]float64{{0, 0}, {.104, 0}, {.104, .014}, {.030, .050}, {0, .050}}, fullOr(b, 14, 10), steel, fitSmooth)
	b.turned(m.move(0, 0, .050), [][2]float64{{.017, 0}, {.017, .104}}, fullOr(b, 8, 4), shadeRGB(steel, .7), fitTube)
	const wide, tube, ring = .164, .023, .092
	b.ringTube(m.move(0, 0, ring), wide, tube, 20, 6, shipCopper, fitTube)
	m.around(4, 0, math.Pi/4, func(_ int, at mount) {
		foot := at.point(0, .040, .070)
		b.pipe([]worldModelPoint{foot, at.point(0, .046, .112), at.point(0, .058, .136), at.point(0, ring-.0165, wide-.0165)}, .0075, 4, steel, fitTube)
	})
	b.roundPlate(m.move(0, 0, .154), .044, .008, 10, steel, fitSmooth)
	b.ringTube(m.move(0, 0, .176), .058, .014, 12, 4, shipBrass, fitTube)
	b.turned(m.move(0, 0, .162), [][2]float64{{.018, 0}, {.030, .028}, {.026, .054}, {0, .068}}, fullOr(b, 9, 6), shipCopper, fitTube)
}
