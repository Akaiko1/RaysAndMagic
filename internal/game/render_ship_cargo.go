package game

import (
	"math"
)

// buildCargoModel is two transit cases on a pallet under straps that close in a
// weld, with what was swept up in Seabright caught among them.
func buildCargoModel(key propModelKey) *propModel {
	b := key.builder()
	steel, strap := key.body, key.trim
	rust := [3]int{74, 58, 46}
	// The pallet: skids with hazard ends, and its boards.
	for _, y := range [3]float64{-.37, 0, .37} {
		b.block(level(worldModelPoint{0, y, 0}, 0), .10, .64, .052, .008, shadeRGB(steel, .62), fitWorn)
		for _, a := range [2]float64{0, math.Pi} {
			b.plate(facing(worldModelPoint{.3215 * math.Cos(a), y, .026}, a), .08, .036, strap, fitHazard)
		}
	}
	for _, x := range [4]float64{-.255, -.085, .085, .255} {
		b.block(level(worldModelPoint{x, 0, .052}, 0), .94, .155, .018, .005, rust, fitWorn)
	}
	b.transitCase(mount{worldModelPoint{0, 0, .070}, worldModelPoint{0, 1, 0}, worldModelPoint{-1, 0, 0}, worldModelPoint{0, 0, 1}}, .44, .295, .48, steel, strap, 0)
	for _, y := range [2]float64{-.20, .16} {
		b.block(level(worldModelPoint{-.05, y, .5575}, .02), .07, .46, .0375, .006, rust, fitWorn)
	}
	b.transitCase(mount{worldModelPoint{-.08, -.02, .595}, worldModelPoint{0, 1, 0}, worldModelPoint{-1, 0, 0}, worldModelPoint{0, 0, 1}}.spin(.13), .335, .205, .365, shadeRGB(steel, 1.22), strap, 1)

	// An oar across the case, held by a strap, and a boat's lamp on the lid.
	wood := shipWood
	foot, head := worldModelPoint{.345, .300, .075}, worldModelPoint{.345, -.235, .665}
	b.pipe([]worldModelPoint{foot.along(head.minus(foot), .3275), head}, .0125, 8, wood, fitSmooth)
	b.drum(mount{at: head, u: worldModelPoint{1, 0, 0}, v: head.minus(foot).unit().cross(worldModelPoint{1, 0, 0}), out: head.minus(foot).unit()}, .018, .030, .006, 8, wood, fitSmooth)
	along := head.minus(foot).unit()
	blade := mount{at: foot.along(along, .125), u: along.cross(worldModelPoint{1, 0, 0}), v: along, out: worldModelPoint{1, 0, 0}}
	b.brick(blade.move(0, 0, -.007), .105, .27, .016, .006, shadeRGB(wood, 1.12), fitWorn)
	b.block(blade.move(0, -.112, .009), .107, .020, .003, .001, [3]int{150, 146, 138}, fitTube)
	b.boatLamp(worldModelPoint{.198, -.165, .557})
	// The customs seal of Seabright, on its ribbon, and a feather in the lid.
	seal := facing(worldModelPoint{.2965, .085, .355}, 0)
	b.block(seal.move(0, -.028, 0), .012, .066, .002, .0008, [3]int{196, 186, 160}, fitSmooth)
	b.turned(seal.move(0, 0, .002), [][2]float64{{.021, 0}, {.019, .006}, {.013, .0075}, {.012, .005}, {0, .005}}, 11, [3]int{168, 34, 28}, fitMatte)
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// transitCase is a riveted case half long, deep to either side and high,
// standing on the mount with its long face down the mount's v.
func (b *worldModelBuilder) transitCase(m mount, half, deep, high float64, steel, strap [3]int, n int) {
	seam := .70 * high
	dark, brass, amber := shadeRGB(steel, .66), shipBrass, shipAmber
	b.block(m, 2*half, 2*deep, seam, .014, steel, fitWorn)
	b.block(m.move(0, 0, seam), 2*half-.024, 2*deep-.024, .012, .002, shadeRGB(steel, .25), fitSmooth)
	b.block(m.move(0, 0, seam+.012), 2*half, 2*deep, high-seam-.012, .016, steel, fitPaint)
	b.pad(m.move(0, 0, high), 2*half-.17, 2*deep-.11, .007, .004, steel, fitPaint)
	b.castings(m, half, deep, high, .066, .012, true, dark)
	rail := func(f mount, z, long float64) {
		b.pad(f.move(0, z, 0), long-.145, .026, .010, .004, shadeRGB(steel, .84), fitSmooth)
	}
	for k, a := range [2]float64{-math.Pi / 2, math.Pi / 2} { // the long faces
		f := m.side(a).move(0, 0, deep)
		for _, z := range [4]float64{.018, seam - .020, seam + .032, high - .022} {
			rail(f, z, 2*half)
		}
		// Pressed ribs, and between them the handle, the letters and the valve.
		for _, x := range [2]float64{-.56, .56} {
			b.pad(f.move(x*half, .46*seam, 0), .046, .56*seam, .011, .013, steel, fitSmooth)
		}
		grip := f.move(0, .56*seam, 0)
		b.dish(grip, .155, .072, .013, .010, shadeRGB(steel, .9))
		b.handle(grip.move(0, .012, .002), .120, .018, .0075, dark, fitHose)
		if (k+n)%2 == 0 {
			b.plate(f.move(-.01*half, .22*seam, .0018), .200, .050, shipLetters, fitStencil)
			b.gauge(f.move(.39*half, .50*seam, 0), .019)
		} else {
			b.pad(f.move(.02*half, .235*seam, 0), .120, .054, .006, .002, brass, fitBrass)
			b.plate(f.move(.02*half, .235*seam, .0066), .086, .026, shipInk, fitStencil)
			b.pad(f.move(-.39*half, .50*seam, 0), .050, .110, .008, .003, steel, fitLouvre)
		}
		for _, x := range [2]float64{-.255, .255} {
			b.latch(f.move(x*half*1.02, seam+.004, .0102), .058, .100)
		}
		b.lampPane(f.move(0, seam+.006, -.0112).at, worldModelPoint{}.along(f.u, half-.09), worldModelPoint{}.along(f.v, .0045), amber)
	}
	for k, a := range [2]float64{0, math.Pi} { // the ends
		f := m.side(a).move(0, 0, half)
		for _, z := range [2]float64{.018, high - .022} {
			rail(f, z, 2*deep)
		}
		b.dish(f.move(0, .60*seam, 0), .150, .070, .013, .010, shadeRGB(steel, .9))
		b.handle(f.move(0, .60*seam+.012, .002), .112, .020, .0075, dark, fitHose)
		b.plate(f.move(0, .25*seam, .0018), .170, .042, shipLetters, fitStencil)
		if k == 0 {
			b.latch(f.move(0, seam+.004, 0), .058, .100)
		}
	}
	// Two straps round it, each closed in a weld that has not cooled.
	for _, x := range [2]float64{-.70, .70} {
		s := m.move(x*half, 0, 0)
		const up, over = .012, .012
		d, h, cut := deep+over, high+over, .020
		path := []worldModelPoint{s.point(0, -d, up), s.point(0, -d, h-cut), s.point(0, -d+.35*cut, h-.35*cut), s.point(0, -d+cut, h), s.point(0, d-cut, h), s.point(0, d-.35*cut, h-.35*cut), s.point(0, d, h-cut), s.point(0, d, up)}
		b.belt(path, worldModelPoint{}.along(m.u, .0175), .005, strap, fitStrap)
		for _, sy := range [2]float64{-1, 1} { // a guard under it at either edge of the lid
			b.pad(s.move(0, sy*(deep-.034), high), .062, .036, .010, .004, dark, fitSmooth)
		}
		weld := s.side(-math.Pi/2).move(0, .42*seam, d+.005)
		b.pad(weld, .046, .052, .006, .004, shadeRGB(strap, .62), fitTube)
		b.lampPane(weld.move(0, 0, .0066).at, worldModelPoint{}.along(weld.u, .006), worldModelPoint{}.along(weld.v, .016), amber)
	}
}

// boatLamp is a fisherman's lantern, burnt out.
func (b *worldModelBuilder) boatLamp(at worldModelPoint) {
	iron, m := [3]int{58, 52, 46}, level(at, .4)
	b.turned(m, [][2]float64{{.046, 0}, {.046, .014}, {.036, .026}, {.036, .030}, {0, .030}}, 8, iron, fitTube)
	b.turned(m.move(0, 0, .030), [][2]float64{{.010, 0}, {.010, .022}, {0, .026}}, 6, [3]int{206, 190, 150}, fitSmooth)
	b.turned(m.move(0, 0, .092), [][2]float64{{0, 0}, {.040, 0}, {.042, .010}, {.020, .030}, {.014, .032}, {0, .040}}, 8, iron, fitTube)
	m.around(4, .038, .3, func(_ int, at mount) {
		b.pipe([]worldModelPoint{at.point(0, .028, 0), at.point(0, .094, 0)}, .0032, 4, iron, fitTube)
	})
	b.pipe(bent([]worldModelPoint{m.point(-.036, 0, .100), m.point(-.040, .010, .160), m.point(.040, .010, .160), m.point(.036, 0, .100)}, .035, 2), .0030, 4, iron, fitTube)
	b.turned(m.move(0, 0, .030), [][2]float64{{.028, 0}, {.032, .022}, {.028, .062}}, 8, [3]int{170, 190, 180}, fitGlass)
}
