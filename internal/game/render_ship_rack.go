package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// The beetle rack's measures: how far apart its bays are, where the front of
// their plates is and how far what belongs to the back comes out, the top of
// the chargers below, the foot of the hood above, the tail of a beetle, and the
// middle of the hook under its shoulders.
const (
	rackBay   = .310
	rackWall  = -.130
	rackBack  = -.105
	rackShelf = .205
	rackHood  = .845
	beetleLow = .265
	hookHigh  = beetleLow + .2265
	hookLip   = .020 // where the lip on a hook's end begins
)

// buildDroneRackModel is a stand of three hooks with a golden beetle asleep on
// each but the middle one.
func buildDroneRackModel(key propModelKey) *propModel {
	b := key.builder()
	steel, gold := key.body, key.trim
	b.rackFrame(steel)
	b.rackTop(steel)
	for i := -1; i <= 1; i++ {
		y := rackBay * float64(i)
		lamp := shipAmber
		if i == 0 {
			lamp = [3]int{255, 70, 44}
			b.beetleForm(facing(worldModelPoint{rackWall - .022, y, beetleLow}, 0), .286, .055, .575, .022, steel)
		} else {
			b.pad(facing(worldModelPoint{rackWall - .022, .963 * y, .525}, 0), .262, .630, .022, .008, shadeRGB(steel, .85), fitPaint)
			b.beetle(facing(worldModelPoint{-.080, y, beetleLow}, 0), i, gold, lamp)
		}
		b.charger(facing(worldModelPoint{.115, y, .145}, 0), steel, lamp, i)
		b.hook(facing(worldModelPoint{rackWall, y, hookHigh}, 0), steel)
		b.bayMeter(facing(worldModelPoint{rackWall, y, .790}, 0), steel, i)
		b.bayHead(facing(worldModelPoint{.030, y, .909}, 0), steel, lamp, i)
	}
	b.leftOnHook(facing(worldModelPoint{hookLip + .014, 0, hookHigh + .054}, 0))
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// rackFrame is the plinth, the chargers' cabinet, the back and its posts.
func (b *worldModelBuilder) rackFrame(steel [3]int) {
	defer b.partsTo(80)()
	dark := shadeRGB(steel, .6)
	b.wedge(level(worldModelPoint{-.045, 0, 0}, 0), .91, .34, .91, .34, .035, false, shadeRGB(steel, .4), fitSmooth, fitSmooth)
	b.block(level(worldModelPoint{-.04, 0, .035}, 0), .966, .40, .05, .012, steel, fitWorn)
	b.block(level(worldModelPoint{-.055, 0, .085}, 0), .94, .34, .12, .012, steel, fitPaint)
	b.wedge(level(worldModelPoint{-.1885, 0, rackShelf}, 0), .860, .073, .860, .073, rackHood-rackShelf, false, shadeRGB(steel, .6), fitSmooth, fitSmooth)
	for _, side := range [2]float64{-1, 1} {
		b.plate(facing(worldModelPoint{.1615, side * .40, .060}, 0), .110, .026, shipHazard, fitHazard)
		post := level(worldModelPoint{-.1655, side * .457, rackShelf}, 0)
		b.block(post, .052, .119, .070, .010, dark, fitCast)
		b.wedge(level(worldModelPoint{-.1735, side * .452, .275}, 0), .028, .085, .028, .085, .500, false, steel, fitPaint, fitPaint)
		b.block(post.move(0, 0, .570), .052, .119, .070, .010, dark, fitCast)
		// The conduit that covers the joint between two bays.
		b.pipe([]worldModelPoint{{rackWall + .0115, side * rackBay / 2, .206}, {rackWall + .0115, side * rackBay / 2, .844}}, .0100, 7, shipBrass, fitTube)
		// The feed out of the wall.
		b.pipe([]worldModelPoint{{-.235, side * .24, .908}, {-.49, side * .24, .908}}, .014, 7, shipRubber, fitHose)
	}
	// The rail along the front of the shelf.
	low, high := worldModelPoint{.092, -.445, rackShelf}, worldModelPoint{.092, -.445, rackShelf + .028}
	b.conduit(worldModelPoint{z: 1}, []worldModelPoint{low, high, {high.x, -high.y, high.z}, {low.x, -low.y, low.z}}, .0075, .028, .42, 6, shipBrass, dark, fitTube)
	if b.coarse {
		return
	}
	for _, side := range [2]float64{-1, 1} { // two cables and a pipe up the outer side of each post
		for k, x := range [3]float64{-.142, -.161, -.194} {
			col, look := shipRubber, fitHose
			if k == 2 {
				col, look = shipBrass, fitTube
			}
			b.pipe([]worldModelPoint{{x, side * .474, .275}, {x, side * .474, .775}}, .008, 5, col, look)
		}
	}
}

// rackTop is the hood: a lip, the face with the bays' lamps, and a crown.
func (b *worldModelBuilder) rackTop(steel [3]int) {
	b.wedge(level(worldModelPoint{-.090, 0, rackHood}, 0), .966, .29, .966, .28, .022, true, shadeRGB(steel, .75), fitSmooth, fitSmooth)
	b.wedge(level(worldModelPoint{-.1025, 0, .867}, 0), .95, .265, .95, .265, .083, false, steel, fitPaint, fitPaint)
	b.brick(level(worldModelPoint{-.089, 0, .950}, 0), .97, .302, .035, .010, steel, fitWorn)
}

// charger is a bay's drawer in the cabinet, and the grating over it.
func (b *worldModelBuilder) charger(m mount, steel, lamp [3]int, bay int) {
	defer b.partsTo(16)()
	b.pad(level(worldModelPoint{-.022, m.at.y, rackShelf}, 0), .262, .150, .006, .004, shadeRGB(steel, .6), fitGrille)
	d := .014
	if bay == 0 { // left open
		d = .034
	}
	b.pad(m, .280, .094, d, .006, steel, fitPaint)
	m = m.move(0, 0, d)
	b.pad(m.move(-.092, 0, 0), .060, .058, .005, .003, steel, fitLouvre)
	b.wedge(m.move(0, -.004, 0), .090, .030, .076, .012, .020, false, shadeRGB(steel, .7), fitSmooth, fitSmooth) // its pull
	b.pad(m.move(.092, .013, 0), .058, .030, .004, .002, shipBrass, fitBrass)
	b.lampPane(m.move(.092, -.022, .007).at, worldModelPoint{}.along(m.u, .022), worldModelPoint{}.along(m.v, .0035), lamp)
	if b.coarse {
		return
	}
	b.pad(m.move(.092, -.022, 0), .058, .015, .005, .002, shadeRGB(steel, .5), fitSmooth)
	b.plate(m.move(.092, .013, .006), .038, .015, shipInk, fitStencil)
}

// hook is a bay's two padded arms, each with an upright lip.
func (b *worldModelBuilder) hook(m mount, steel [3]int) {
	defer b.partsTo(8)()
	const out = hookLip - rackBack
	leather, bright := [3]int{128, 60, 42}, shadeRGB(steel, 1.15)
	lip := [][2]float64{{-.014, -.038}, {.014, -.038}, {.019, .018}, {.011, .040}, {-.011, .040}, {-.019, .018}}
	roll := [][2]float64{{.0150, 0}, {.0150, out}}
	for _, side := range [2]float64{-1, 1} {
		arm := m.move(side*.113, 0, 0)
		b.pad(arm, .034, .078, rackBack-rackWall, .004, shadeRGB(steel, .6), fitCast)
		pad, end := arm.move(0, 0, rackBack-rackWall), arm.move(0, .014, hookLip-rackWall)
		if b.coarse {
			b.turned(pad, roll, 5, leather, fitStrap)
			b.pad(end, .034, .074, .014, .003, bright, fitSmooth)
			continue
		}
		b.turned(pad, roll, 7, leather, fitStrap)
		b.husk(end, lip, [][2]float64{{0, 1}, {.011, 1}, {.014, .88}}, 0, func(s, _ float64) ([3]int, int) {
			if s == 0 {
				return bright, fitCast
			}
			return bright, fitSmooth
		})
	}
}

// bayMeter is the dial over a bay, its cables run down to the hooks, and the
// lamp under the hood that lights it.
func (b *worldModelBuilder) bayMeter(m mount, steel [3]int, bay int) {
	defer b.partsTo(24)()
	b.pad(m, .080, .064, .015, .006, shadeRGB(steel, .7), fitSmooth)
	b.gauge(m.move(0, 0, .015), .020)
	if b.coarse {
		return
	}
	for _, side := range [2]float64{-1, 1} {
		if bay == int(side) { // the outer cable of an outer bay lies in the post
			continue
		}
		b.pipe(bent([]worldModelPoint{m.point(side*.040, 0, .008), m.point(side*.122, 0, .008), m.point(side*.122, hookHigh+.039-m.at.z, .008)}, .03, 1), .007, 5, shipRubber, fitHose)
	}
	if bay != 0 {
		return
	}
	for k := range 5 { // five nights, scratched in the paint
		mark := m.move(-.102+.007*float64(k), -.052, .0018).spin(.06 * float64(k%3-1))
		if k == 4 {
			mark = m.move(-.0915, -.052, .0022).spin(1.25)
		}
		b.plate(mark, .0028, .028, [3]int{160, 158, 150}, fitMatte)
	}
}

// bayHead is what a bay has on the hood: its lamp, number and speaker.
func (b *worldModelBuilder) bayHead(m mount, steel, lamp [3]int, bay int) {
	defer b.partsTo(20)()
	bar := lamp
	if bay == 0 {
		bar = shadeRGB(lamp, .25)
	}
	b.pad(m.move(-.090, 0, 0), .084, .040, .005, .003, shipBrass, fitBrass)
	b.pad(m.move(.085, 0, 0), .070, .044, .005, .003, steel, fitGrille)
	// The bar under the hood that lights the bay, dark over the empty one.
	under := mount{worldModelPoint{-.025, m.at.y, rackHood}, m.u, m.out, worldModelPoint{z: -1}}
	b.pad(under, .190, .036, .008, .004, shadeRGB(steel, .7), fitSmooth)
	b.lampPane(under.point(0, 0, .010), worldModelPoint{}.along(m.u, .075), worldModelPoint{}.along(m.out, .006), bar)
	b.upClose(func() { b.plate(m.move(-.090, 0, .007), .060, .026, shipInk, fitStencil) })
	if b.coarse { // its cage is a hair
		b.pad(m, .060, .068, .008, .003, steel, fitSmooth)
		b.lens(m.point(0, 0, .010), worldModelPoint{}.along(m.u, .022), worldModelPoint{}.along(m.v, .028), .012, 6, lamp)
		return
	}
	b.caged(m, .044, .056, steel, lamp, -1)
}

// leftOnHook is what someone who kept watch left on the empty hook: a candle
// burnt down on one lip and a silver spoon hung on the other. The mount is on
// the front of the lips, level with their tops.
func (b *worldModelBuilder) leftOnHook(m mount) {
	defer b.partsTo(32)()
	wax, silver := [3]int{232, 214, 166}, [3]int{232, 236, 242}
	left := m.move(-.113, 0, 0)
	up := mount{left.point(0, 0, -.007), m.out, m.u, m.v}
	b.turned(up, [][2]float64{{.0115, 0}, {.0100, .025}, {.0070, .027}, {0, .027}}, 8, wax, fitMatte)
	hung := m.move(.115, 0, .0050).spin(-.07)
	b.husk(hung.move(0, -.110, -.0045), arc(0, 2*math.Pi*7/8, 7, .0165, .0225), [][2]float64{{0, .80}, {.002, 1}, {.0055, .90}, {.0085, .60}, {.0098, .20}}, 8, plainFinish(silver, fitMatte))
	b.sweep([]worldModelPoint{hung.point(0, -.0872, 0), hung.point(0, .0045, 0), hung.point(0, .0075, -.007), hung.point(0, .0045, -.023)}, func(t float64) float64 { return .0028 + .0014*t }, 4, silver, fitSmooth, false)
	if b.coarse {
		return
	}
	b.pipe([]worldModelPoint{up.point(0, 0, .027), up.point(.001, .001, .037)}, .0014, 4, [3]int{30, 26, 24}, fitMatte)
	for _, run := range [3][2]float64{{-.0115, .030}, {-.0010, .062}, {.0100, .017}} { // it ran down the front
		x, long := run[0], run[1]
		b.sweep([]worldModelPoint{left.point(x, -.0005, .0032), left.point(x, -.6*long, .0032), left.point(x, -long, .0048)}, func(t float64) float64 { return .0028 + .0018*t*t }, 4, wax, fitMatte, false)
	}
}

// The beetle's measures: half the width and the depth of its wing cases and of
// its shield, and the share of them each has at a height over its tail.
const (
	wingWide, wingDeep     = .124, .094
	shieldWide, shieldDeep = .126, .086
)

var (
	wingCourses   = [][2]float64{{0, .34}, {.017, .63}, {.050, .87}, {.096, .99}, {.142, .98}, {.184, .85}, {.210, .67}}
	shieldCourses = [][2]float64{{.243, .95}, {.257, .995}, {.283, 1}, {.320, .90}, {.349, .73}, {.362, .58}}
)

// arc is a run of an oval's edge about its middle, counter-clockwise.
func arc(from, to float64, steps int, x, y float64) [][2]float64 {
	points := make([][2]float64, steps+1)
	for i := range points {
		s, c := math.Sincos(mathutil.Lerp(from, to, float64(i)/float64(steps)))
		points[i] = [2]float64{x * c, y * s}
	}
	return points
}

// beetle is a golden drone hung head up, its back to the front. The mount is
// at its tail, where its wing cases lie on its belly.
func (b *worldModelBuilder) beetle(m mount, bay int, trim, ember [3]int) {
	defer b.partsTo(80)()
	// Its shells are gilded; what works under them is bare metal, darker and
	// green where nothing rubs it.
	gilt := [3]int{min(255, trim[0]*107/100), trim[1] * 102 / 100, trim[2] * 94 / 100}
	metal := [3]int{min(255, trim[0]*113/100), trim[1] * 110 / 100, trim[2] * 115 / 100}
	bronze := [3]int{122, 78, 38}
	along := mount{m.at, m.out, m.u, m.v} // from tail to head
	b.husk(along, arc(-math.Pi/2, math.Pi/2, 4, .060, .080), [][2]float64{{.210, 1}, {.243, 1}}, 4, plainFinish(shadeRGB(bronze, .5), fitSmooth))
	b.wingCases(m, gilt, ember)
	b.husk(along, arc(-math.Pi/2, math.Pi/2, 8, shieldDeep, shieldWide), shieldCourses, 8, func(s, t float64) ([3]int, int) {
		if math.Abs(t) > .72 { // its rims
			return bronze, fitSmooth
		}
		return enamelled(gilt, (math.Abs(s)-.47)/.28, t/.66)
	})
	b.beetleHead(m.move(0, .362, .010).tip(.25), gilt, metal)
	for _, side := range [2]float64{-1, 1} {
		b.beetleLeg(m, side, [2]float64{.092, .262}, [2]float64{.146, .294}, [2]float64{.100, .420}, 3, metal, bronze)
		b.beetleLeg(m, side, [2]float64{.092, .160}, [2]float64{.147, .180}, [2]float64{.146, .100}, 2, metal, bronze)
		foot := [2]float64{.098, -.010}
		if bay < 0 && side > 0 { // one leg has slipped loose
			foot = [2]float64{.150, -.026}
		}
		b.beetleLeg(m, side, [2]float64{.092, .092}, [2]float64{.143, .074}, foot, 2, metal, bronze)
	}
	if b.coarse {
		return
	}
	// Its belly and chest.
	b.pad(m.move(0, .112, -.024), .156, .196, .024, .010, bronze, fitSmooth)
	b.pad(m.move(0, .302, -.024), .150, .118, .024, .010, bronze, fitSmooth)
	for _, side := range [2]float64{-1, 1} { // the hinges its wing cases turn on
		b.turned(mount{m.point(side*.036-.019, .2265, .0755), m.v, m.out, m.u}, [][2]float64{{0, 0}, {.0145, 0}, {.0145, .038}, {0, .038}}, 7, shipBrass, fitTube)
	}
	eye := m.move(0, .286, .0865).tip(.10) // the eye on its shield, shut down
	b.drum(eye, .022, .006, .003, 8, shipBrass, fitTube)
	b.dome(eye.move(0, 0, .006), .014, .006, 2, 8, [3]int{128, 34, 22}, fitMatte)
	if bay > 0 { // a scrap of altar cloth, caught in a leg
		b.skin(5, 2, func(s, t float64) worldModelPoint {
			hem := (1 - t) * .007 * math.Abs(math.Sin(2.5*math.Pi*s))
			return m.point(-.150+.044*s+.012*(1-t)*(s-.5), .034-.074*(1-t)+hem, .005+.007*math.Sin(3*math.Pi*s)*(1-.6*t))
		}, [3]int{244, 232, 206}, fitWool)
	}
}

// enamelled is the finish of a gilt shell at s and t off the middle of an enamel
// panel, 1 at the panel's edge: gold lies round it.
func enamelled(gilt [3]int, s, t float64) ([3]int, int) {
	if s*s*s*s+t*t*t*t < 1 {
		return [3]int{255, 104, 10}, fitShell
	}
	return gilt, fitSmooth
}

// wingCases are the two halves of a beetle's back, enamel in a gold frame, a
// little apart at the tail, and the light between them.
func (b *worldModelBuilder) wingCases(m mount, gilt, ember [3]int) {
	const ajar, gap = .020, .002
	top := wingCourses[len(wingCourses)-1][0]
	for _, side := range [2]float64{-1, 1} {
		wing := m.move(0, top, 0).spin(side*ajar).move(side*gap, -top, 0)
		section := make([][2]float64, 0, 8)
		for _, a := range [7]float64{0, 12, 30, 48, 65, 79, 90} {
			s, c := math.Sincos(side * a * math.Pi / 180)
			section = append(section, [2]float64{wingDeep * c, wingWide * s})
		}
		if side < 0 {
			slices.Reverse(section)
		}
		b.husk(mount{wing.at, wing.out, wing.u, wing.v}, append(section, [2]float64{}), wingCourses, 6, func(s, t float64) ([3]int, int) {
			return enamelled(gilt, (s*side-.045)/.74, (t+.05)/.72)
		})
	}
	b.nextPart()
	for k := 1; k+1 < len(wingCourses); k++ {
		var p [4]worldModelPoint
		uv := coreFaceUV
		for i, c := range coreFaceUV {
			at := wingCourses[k+int(c[1]+1)/2]
			p[i] = m.point(c[0]*.96*(gap+(top-at[0])*ajar), at[0], wingDeep*at[1]-.005)
			uv[i][1] = 2*at[0]/top - 1
		}
		b.surfaceQuad(p, uv, ember, worldLamp)
	}
}

// beetleHead is the shovel over its six teeth, and the eyes beside it.
func (b *worldModelBuilder) beetleHead(m mount, gilt, metal [3]int) {
	defer b.partsTo(12)()
	const teeth, thick, from = 6, .011, .42
	for i := range teeth {
		s, c := math.Sincos(mathutil.Lerp(from, math.Pi-from, (float64(i)+.5)/teeth))
		way := worldModelPoint{}.along(m.u, c).along(m.v, s)
		b.wedge(mount{m.point(.052*c, .046*s, thick/2), way.cross(m.out), worldModelPoint{}.along(m.out, -1), way}, .019, thick, .008, .006, .036, false, metal, fitTube, fitTube)
	}
	edge := append([][2]float64{{.034, 0}}, arc(from, math.Pi-from, 6, .064, .054)...)
	b.husk(m.move(0, 0, thick), append(edge, [2]float64{-.034, 0}), [][2]float64{{0, 1}, {.005, 1}, {.020, .60}}, 0, plainFinish(gilt, fitSmooth))
	if b.coarse {
		return
	}
	for _, side := range [2]float64{-1, 1} {
		eye := mount{m.point(side*.066, .002, .014), m.out, m.u, m.v}
		b.turned(eye, [][2]float64{{.0125, 0}, {.0125, .005}, {.0110, .007}}, 6, shipBrass, fitTube)
		b.dome(eye.move(0, 0, .007), .0110, .012, 2, 6, [3]int{60, 24, 24}, fitSmooth)
	}
}

// beetleLeg folds a leg along the beetle's side, behind the edge of its wing
// cases: hip, knee and ankle are where its joints lie to the right side of it;
// its shin has teeth on its outer edge.
func (b *worldModelBuilder) beetleLeg(m mount, side float64, hip, knee, ankle [2]float64, teeth int, metal, bronze [3]int) {
	defer b.partsTo(3 + teeth)()
	at := func(p [2]float64) worldModelPoint { return m.point(side*p[0], p[1], -.0100) }
	const pin, wide = .012, .022
	h, k, a := at(hip), at(knee), at(ankle)
	way := a.minus(k).unit()
	outer := way.cross(m.out).unit()
	if outer.dot(m.u)*side < 0 {
		outer = worldModelPoint{}.along(outer, -1)
	}
	long := pointGap(k, a) - pin
	shin := mount{k.along(way, pin), outer, way.cross(outer), way}
	b.wedge(shin, .6*wide, .013, wide, .013, long, true, metal, fitTube, fitTube)
	b.nut(mount{k.along(m.out, -.009), m.u, m.v, m.out}, pin, .019, shipBrass)
	if b.coarse {
		return
	}
	in := h.minus(k).unit()
	b.wedge(mount{k.along(in, pin), in.cross(m.out), worldModelPoint{}.along(m.out, -1), in}, .015, .015, .018, .018, pointGap(h, k)-pin, false, bronze, fitSmooth, fitSmooth)
	for i := range teeth {
		t := (float64(i) + .7) / float64(teeth)
		b.wedge(shin.side(0).move(0, t*long, wide/2*mathutil.Lerp(.6, 1, t)), .008, .014, .004, .004, .012, false, metal, fitTube, fitTube)
	}
}

// plainFinish is one colour and look all over a husk.
func plainFinish(col [3]int, look int) func(s, t float64) ([3]int, int) {
	return func(float64, float64) ([3]int, int) { return col, look }
}

// huskRim keeps a husk's paint whole up to its edges: the finish thinks them
// this much farther off, which is as far in as it chips.
const huskRim = .017

// husk is a convex shell standing on the mount: the section, given
// counter-clockwise about it, at each course's height the course's share as
// wide. Its first round edges are lit as the curve they stand for. finish is
// asked for each piece at its middle, along the curve and up, -1 to 1; for a
// flat side s is 1, for an end 0.
func (b *worldModelBuilder) husk(m mount, section, courses [][2]float64, round int, finish func(s, t float64) ([3]int, int)) {
	b.nextPart()
	if b.coarse {
		section, courses, round = b.coarseHusk(section, courses, round)
	}
	n, last := len(section), len(courses)-1
	high := (courses[last][0] - courses[0][0]) / 2
	at := func(i, k int) worldModelPoint {
		p, c := section[i%n], courses[k]
		return m.point(p[0]*c[1], p[1]*c[1], c[0])
	}
	up := func(k int) float64 { return (courses[k][0]-courses[0][0])/high - 1 }
	// off is where edge i faces between two courses, seen at corner j.
	off := func(i, j, k int) worldModelPoint {
		p, q, c := section[i], section[(i+1)%n], section[j%n]
		x, y := q[1]-p[1], p[0]-q[0]
		lean := (courses[k+1][1] - courses[k][1]) / (courses[k+1][0] - courses[k][0])
		var o worldModelPoint
		return o.along(m.u, x).along(m.v, y).along(m.out, -lean*(x*c[0]+y*c[1])).unit()
	}
	turn := func(j, k int) (sum worldModelPoint) {
		for _, i := range [2]int{j - 1, j} {
			if round == n { // it closes in itself
				i = (i + n) % n
			}
			for _, c := range [2]int{k - 1, k} {
				if i >= 0 && i < round && c >= 0 && c < last {
					sum = sum.along(off(i, j, c), 1)
				}
			}
		}
		return sum.unit()
	}
	add := func(face, round []worldModelPoint, uv [][2]float64, half [2]float64, s, t float64) {
		col, look := finish(s, t)
		if look != fitCast { // its bolt is as big as its face
			for i := range uv {
				uv[i] = [2]float64{uv[i][0] * half[0] / (half[0] + huskRim), uv[i][1] * half[1] / (half[1] + huskRim)}
			}
			half = [2]float64{half[0] + huskRim, half[1] + huskRim}
		}
		b.fitted(face, uv, round, half, col, look)
	}
	gone := make([]float64, round+1)
	for i := range round {
		p, q := section[i], section[(i+1)%n]
		gone[i+1] = gone[i] + math.Hypot(q[0]-p[0], q[1]-p[1])
	}
	for k := range last {
		v0, v1 := up(k), up(k+1)
		for i := range round {
			u0, u1 := 2*gone[i]/gone[round]-1, 2*gone[i+1]/gone[round]-1
			face := [4]worldModelPoint{at(i, k), at(i+1, k), at(i+1, k+1), at(i, k+1)}
			outs := [4]worldModelPoint{turn(i, k), turn(i+1, k), turn(i+1, k+1), turn(i, k+1)}
			uv := [4][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}
			from := 0
			if (u0+u1)*(v0+v1) > 0 { // halved so that a finish can cut its corner off
				from = 1
			}
			for half := range 2 {
				c := [3]int{from, (from + 1 + half) % 4, (from + 2 + half) % 4}
				at := [][2]float64{uv[c[0]], uv[c[1]], uv[c[2]]}
				add([]worldModelPoint{face[c[0]], face[c[1]], face[c[2]]}, []worldModelPoint{outs[c[0]], outs[c[1]], outs[c[2]]}, at, [2]float64{gone[round] / 2, high},
					(at[0][0]+at[1][0]+at[2][0])/3, (at[0][1]+at[1][1]+at[2][1])/3)
			}
		}
	}
	for i := round; i < n; i++ { // the flat sides
		p, q := section[i], section[(i+1)%n]
		long := math.Hypot(q[0]-p[0], q[1]-p[1])
		x, y := (q[0]-p[0])/long, (q[1]-p[1])/long
		a, c := p[0]*x+p[1]*y, q[0]*x+q[1]*y
		half := max(math.Abs(a), math.Abs(c))
		for k := range last {
			k0, k1 := courses[k][1]/half, courses[k+1][1]/half
			add([]worldModelPoint{at(i, k), at(i+1, k), at(i+1, k+1), at(i, k+1)}, nil, [][2]float64{{a * k0, up(k)}, {c * k0, up(k)}, {c * k1, up(k + 1)}, {a * k1, up(k + 1)}}, [2]float64{half, high}, 1, (up(k)+up(k+1))/2)
		}
	}
	for _, end := range [2]int{0, last} {
		points, uv := make([]worldModelPoint, n), make([][2]float64, n)
		half := [2]float64{}
		for i, p := range section {
			points[i], uv[i] = at(i, end), [2]float64{p[0] * courses[end][1], p[1] * courses[end][1]}
			half = [2]float64{max(half[0], math.Abs(uv[i][0])), max(half[1], math.Abs(uv[i][1]))}
		}
		for i := range uv {
			uv[i] = [2]float64{uv[i][0] / half[0], uv[i][1] / half[1]}
		}
		if end == 0 {
			slices.Reverse(points)
			slices.Reverse(uv)
		}
		add(points, nil, uv, half, 0, up(end))
	}
}

// coarseHusk leaves out of a husk's curves what is too fine to see afar.
func (b *worldModelBuilder) coarseHusk(section, courses [][2]float64, round int) ([][2]float64, [][2]float64, int) {
	thin := func(points [][2]float64, k float64) [][2]float64 {
		path := make([]worldModelPoint, len(points))
		for i, p := range points {
			path[i] = worldModelPoint{p[0], p[1] * k, 0}
		}
		path = b.course(path)
		out := make([][2]float64, len(path))
		for i, p := range path {
			out[i] = [2]float64{p.x, p.y / k}
		}
		return out
	}
	wide := 0.
	for _, p := range section {
		wide = max(wide, math.Hypot(p[0], p[1]))
	}
	if run := min(round+1, len(section)); round > 0 {
		curve := thin(section[:run], 1)
		if round < len(section) {
			round = len(curve) - 1
		} else {
			round = len(curve)
		}
		section = append(curve, section[run:]...)
	}
	return section, thin(courses, wide), round
}

// beetleForm is a bay's plate w wide, from low under the mount to high over
// it and d thick, with a beetle's outline pressed through it, tail on the mount.
func (b *worldModelBuilder) beetleForm(m mount, w, low, high, d float64, steel [3]int) {
	defer b.partsTo(24)()
	const middle, room = .230, 1.06
	edge := b.beetleOutline(middle)
	n := len(edge)
	half := [2]float64{w / 2, (low + high) / 2}
	centre := m.move(0, middle, 0)
	drop := (high-low)/2 - middle // from the outline's middle to the plate's
	front := func(points ...[2]float64) {
		p, at := make([]worldModelPoint, len(points)), make([][2]float64, len(points))
		for i, q := range points {
			p[i], at[i] = centre.point(q[0], q[1], d), [2]float64{q[0] / half[0], (q[1] - drop) / half[1]}
		}
		b.fitted(p, at, nil, half, steel, fitPaint)
	}
	// rim is where the ray from the middle through an edge point leaves the plate.
	rim := func(p [2]float64) [2]float64 {
		up := high - middle
		if p[1] < 0 {
			up = low + middle
		}
		k := min(half[0]/max(1e-9, math.Abs(p[0])), up/max(1e-9, math.Abs(p[1])))
		return [2]float64{p[0] * k, p[1] * k}
	}
	b.nextPart()
	for i := range n {
		p, q := edge[i], edge[(i+1)%n]
		a, c := rim(p), rim(q)
		pp, qq := [2]float64{p[0] * room, p[1] * room}, [2]float64{q[0] * room, q[1] * room}
		if math.Abs(a[0]-c[0]) > 1e-9 && math.Abs(a[1]-c[1]) > 1e-9 { // round a corner of the plate
			corner := [2]float64{math.Copysign(half[0], p[0]+q[0]), drop + math.Copysign(half[1], p[1]+q[1])}
			front(pp, a, corner)
			a = corner
		}
		front(pp, a, c)
		front(pp, c, qq)
	}
	b.nextPart()
	for i := range n { // the outline's brass edge
		p, q := edge[i], edge[(i+1)%n]
		in := func(p [2]float64, k, z float64) worldModelPoint { return centre.point(p[0]*k, p[1]*k, z) }
		face := []worldModelPoint{in(p, room, d), in(q, room, d), in(q, .90*room, 0), in(p, .90*room, 0)}
		b.fitted(face, fitCorners, nil, [2]float64{pointGap(face[0], face[1]) / 2, d / 2}, shipBrass, fitTube)
	}
	b.nextPart()
	for i := range 4 { // the plate's own edges
		s := m.move(0, (high-low)/2, 0).side(float64(i) * math.Pi / 2)
		long, out := half[0], half[1]
		if i%2 == 0 {
			long, out = half[1], half[0]
		}
		s = s.move(0, d/2, out)
		b.fitted([]worldModelPoint{s.point(-long, -d/2, 0), s.point(long, -d/2, 0), s.point(long, d/2, 0), s.point(-long, d/2, 0)}, fitCorners, nil, [2]float64{long, d / 2}, steel, fitSmooth)
	}
	// The contacts a beetle draws on, and the lead the one that is out left hanging.
	for _, v := range [2]float64{.080, .150} {
		b.pad(m.move(0, v, 0), .050, .030, .014, .004, shipBrass, fitTube)
	}
	b.pad(m.move(0, .300, 0), .090, .060, .010, .006, shadeRGB(steel, .7), fitLouvre)
	b.pipe(bent([]worldModelPoint{m.point(.030, .225, 0), m.point(.030, .225, .038), m.point(.050, -.020, .038)}, .035, 2), .0065, 5, shipRubber, fitHose)
	b.turned(mount{m.point(.050, -.020, .038), m.out, worldModelPoint{}.along(m.u, -1), worldModelPoint{}.along(m.v, -1)}, [][2]float64{{.0095, 0}, {.0095, .014}, {.0055, .016}, {.0055, .026}, {0, .026}}, 6, shipBrass, fitTube)
}

// beetleOutline is a beetle's edge about a point this high over its tail,
// counter-clockwise from the tail.
func (b *worldModelBuilder) beetleOutline(middle float64) [][2]float64 {
	var path []worldModelPoint
	for _, c := range wingCourses {
		path = append(path, worldModelPoint{wingWide * c[1], c[0] - middle, 0})
	}
	for _, c := range shieldCourses {
		path = append(path, worldModelPoint{shieldWide * c[1], c[0] - middle, 0})
	}
	for i := 1; i <= 6; i++ { // the head's teeth
		s, c := math.Sincos(float64(i) * math.Pi / 12)
		r := .024 * float64(i%2)
		path = append(path, worldModelPoint{(.062 + r) * c, .372 - middle + (.052+r)*s, 0})
	}
	var edge [][2]float64
	for _, p := range b.course(path) {
		edge = append(edge, [2]float64{p.x, p.y})
	}
	for i := len(edge) - 2; i >= 0; i-- { // and its other side
		edge = append(edge, [2]float64{-edge[i][0], edge[i][1]})
	}
	return edge
}
