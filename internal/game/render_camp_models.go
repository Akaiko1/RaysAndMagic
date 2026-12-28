package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// What a party finds at an old camp: a pile of crates and a fire. Sizes are in
// tiles at the size class each is authored for.
const (
	cratesHeight   = .50
	campfireHeight = .30
)

// How a crate is nailed together: boards on a dark lining, a frame of beams over
// them, irons at the corners, and a lid of boards under two cleats.
const (
	crateBoard  = .006 // how thick a board is, and the lining behind it
	crateFrame  = .011 // how far the frame stands off the boards
	crateBeam   = .030 // how wide its beams are, and the cut along their edges
	crateBevel  = .0032
	crateIron   = .046 // a corner iron, and how thick it is
	crateGauge  = .005
	crateGap    = .005 // between two boards; afar it would only flicker
	crateLid    = .008 // the lid's boards
	crateCleat  = .011
	crateBrim   = .003 // how far the lid stands over its sides
	crateFloor  = .012
	crateFall   = .41 // how far the top crate slides off the pile
	crateFallen = .9  // the share of the search after which it is gone
)

var (
	crateDark  = [3]int{26, 19, 14}     // behind the gaps
	crateRope  = [3]int{172, 142, 92}   // the handles
	crateStraw = [3]int{204, 170, 92}   // what was packed with the goods
	crateInk   = [3]int{44, 32, 26}     // the mark
	campAsh    = [3]int{66, 60, 55}     // under the fire
	campCoal   = [3]int{214, 62, 14}    // the glow in its cracks
	campSawn   = [3]int{176, 122, 68}   // the ends of its logs
	campChar   = [3]int{50, 45, 41}     // its wood, burnt out
	campGlow   = [3]float64{2, 1.1, .3} // what the flame adds to what it shines on
)

// crate is one box of the pile: the middle of its foot, its turn, half its sides
// and its height with the lid on.
type crate struct {
	at               worldModelPoint
	yaw              float64
	wide, deep, high float64
	upright          bool    // its boards stand
	broken           int     // the side with a broken board, from 0; -1 for none
	falls            bool    // it slides off the pile whole
	side             float64 // otherwise its lid does: along its u, or against it
}

var crates = [3]crate{
	{at: worldModelPoint{-.150, 0, 0}, yaw: -.14, wide: .1200, deep: .1050, high: .250, upright: true, broken: 3, side: -1},
	{at: worldModelPoint{.137, .020, 0}, yaw: .12, wide: .1250, deep: .1080, high: .250, broken: 1, side: 1},
	{at: worldModelPoint{-.030, .015, .250}, yaw: -.28, wide: .1190, deep: .1020, high: .238, upright: true, broken: -1, falls: true},
}

// body is how high the crate's sides are.
func (c crate) body() float64 { return c.high - crateLid - crateCleat }

// mount stands on the crate's foot, its u along the wide side.
func (c crate) mount() mount {
	si, co := math.Sincos(c.yaw)
	return mount{c.at, worldModelPoint{co, si, 0}, worldModelPoint{-si, co, 0}, worldModelPoint{0, 0, 1}}
}

// buildCratesModel is the pile. Searched, its top crate slides off and is gone,
// and the lids of the two under it come to lean on their sides.
func buildCratesModel(key propModelKey) *propModel {
	b := key.builder()
	m := &propModel{height: cratesHeight, layered: true, settled: 1}
	b.contactShadow(0, .010, .345, .185, .55)
	b.parting(worldModelPoint{z: crates[len(crates)-1].at.z}, worldModelPoint{z: 1})
	b.parting(worldModelPoint{-.0085, 0, .12}, worldModelPoint{x: 1}) // between the two under it
	still := func() { m.base, b.triangles = append(m.base, b.triangles...), nil }
	still()
	for i, c := range crates {
		b.crateBody(c, float64(100*i), key)
		if !c.falls {
			still()
		}
		b.crateLid(c, float64(100*i+50), key)
		part := propPart{faces: b.triangles, pivot: c.mount().point(0, 0, c.body()), pose: c.lidOff}
		if c.falls {
			part.pivot, part.pose = c.mount().point(0, 0, c.high/2), c.fall
		}
		m.parts, b.triangles = append(m.parts, part), nil
	}
	return m
}

// tipped is a crate or its lid carried out over the ground toward an angle, and
// down, its far edge lowered by tilt.
func tipped(pivot worldModelPoint, toward, tilt, out, down float64) propTransform {
	si, co := math.Sincos(toward)
	st, ct := math.Sincos(tilt)
	move := turnAbout(propTurn(co, -si), pivot).then(turnAbout(propPitch(ct, st), pivot)).then(turnAbout(propTurn(co, si), pivot))
	return move.then(propTransform{turn: propTurn(1, 0), scale: 1, shift: worldModelPoint{out * co, out * si, -down}})
}

// lidOff is the lid's way: out over the side, then down to lean on it.
func (c crate) lidOff(progress float64) propTransform {
	pivot, half := c.mount().point(0, 0, c.body()), c.wide+crateBrim
	slide, lean := mathutil.SmoothStep(progress/.35), mathutil.SmoothStep((progress-.35)/.65)
	si, co := math.Sincos(lean * math.Pi / 3)
	const clear = .005
	return tipped(pivot, c.yaw+(1-c.side)*math.Pi/2, lean*math.Pi/3, c.wide*slide+(half*co+clear)*lean, (pivot.z-half*si-clear)*lean)
}

// fall is the top crate's way: out over the edge while it tips, down, and gone.
func (c crate) fall(progress float64) propTransform {
	if progress >= crateFallen {
		return propTransform{}
	}
	t := min(1, progress/.82)
	drop := mathutil.SmoothStep((t - .25) / .75)
	pivot, tilt := c.mount().point(0, 0, c.high/2), .78*drop
	si, co := math.Sincos(tilt)
	lies := co*c.high/2 + si*c.deep + .009
	return tipped(pivot, c.yaw-math.Pi/2, tilt, crateFall*mathutil.SmoothStep(t/.65), min(pivot.z-lies, .475*drop*drop))
}

// oldWood is the colour of board n: weathered, each its own way.
func oldWood(body [3]int, n float64) [3]int {
	grey := (body[0] + body[1] + body[2]) / 3
	return shadeRGB(mixColor(body, [3]int{grey, grey, grey}, .30*hashNoise(n+3)), .84+.32*hashNoise(n+7))
}

// crateBody is the crate without its lid; n sets its wood apart.
func (b *worldModelBuilder) crateBody(c crate, n float64, key propModelKey) {
	m, high := c.mount(), c.body()
	bx, by := c.wide-crateFrame, c.deep-crateFrame // to the face of its boards
	ix, iy := bx-2*crateBoard, by-2*crateBoard     // to its lining
	b.partingOn(m.move(0, 0, high))
	for _, to := range [][2]float64{{c.wide, c.deep}, {bx, by}, {ix, iy}} { // the irons, the frame, the boards
		for k := range 4 {
			b.partingOn(m.side(float64(k)*math.Pi/2).move(0, high/2, to[k%2]))
		}
	}
	wood := func(i int) [3]int { return oldWood(key.body, n+float64(i)) }
	for k := range 4 {
		// The short sides stand between the long ones' frames, over their boards.
		reach, boards, frame, in := bx, by, c.deep-crateBevel, iy
		if k%2 > 0 {
			reach, boards, frame, in = by, ix, bx, ix
		}
		f := m.side(float64(k)*math.Pi/2).move(0, high/2, reach)
		b.crateBoards(f, boards, high, c.upright, k == c.broken, n+float64(10*k), key)
		b.crateFrame(f, frame, high, k, c, n+float64(10*k), key)
		b.plate(f.move(0, crateFloor/2, -2*crateBoard).back(), 2*in, high-crateFloor, shadeRGB(wood(40+k), .74), fitPlank)
	}
	b.castings(m, c.wide, c.deep, high, crateIron, crateGauge, false, key.trim)
	for _, s := range [2]float64{-1, 1} { // the rim, over boards and lining
		b.plate(m.move(s*(ix+bx)/2, 0, high), bx-ix, 2*by, wood(45), fitPlank)
		b.plate(m.move(0, s*(iy+by)/2, high), 2*ix, by-iy, wood(46), fitPlank)
	}
	if c.falls { // nobody looks into it, but under it
		b.plate(m.back(), 2*bx, 2*by, shadeRGB(wood(47), .7), fitPlank)
		return
	}
	b.plate(m.move(0, 0, crateFloor), 2*ix, 2*iy, shadeRGB(wood(47), .7), fitPlank)
	b.packing(m.move(.012, -.008, crateFloor), n)
}

// packing is the straw left in an empty crate.
func (b *worldModelBuilder) packing(m mount, n float64) {
	const top, layer = .022, .0034 // every straw lies in a layer of its own
	b.turned(m, [][2]float64{{.082, 0}, {.070, .012}, {.046, .020}, {0, top}}, 9, shadeRGB(crateStraw, .62), fitMatte)
	b.upClose(func() {
		for i := range 9 {
			h := n + float64(i)
			lies := m.spin(7*hashNoise(h)).move(0, .080*(hashNoise(h+31)-.5), top+layer*(float64(i)+.5))
			b.straw([]worldModelPoint{lies.point(-.036, 0, 0), lies.point(.002, .005, 0), lies.point(.040, .001, 0)}, h)
		}
	})
}

func (b *worldModelBuilder) straw(path []worldModelPoint, n float64) {
	b.pipe(path, .0015, 3, shadeRGB(crateStraw, .78+.40*hashNoise(n+13)), fitMatte)
}

// crateBoards nails five boards on a side, along to either hand of the mount and
// high; one of them may be broken through.
func (b *worldModelBuilder) crateBoards(f mount, along, high float64, upright, broken bool, n float64, key propModelKey) {
	const boards, slope = 5, .0018
	gap := fullOr(b, crateGap, 0)
	back := f.move(0, 0, -crateBoard)
	b.plate(back, 2*along, high, crateDark, fitMatte)
	if !upright {
		back = back.spin(math.Pi / 2)
		along, high = high/2, 2*along
	}
	share := func(i int) float64 { return .80 + .40*hashNoise(n+float64(i)+.5) }
	whole := 0.
	for i := range boards {
		whole += share(i)
	}
	at := -along
	for i := range boards {
		w := 2 * along * share(i) / whole
		mid, col := back.move(at+w/2, 0, 0), oldWood(key.body, n+float64(i))
		at += w
		if !broken || i != 2 {
			b.pad(mid, w-gap, high, crateBoard, slope, col, fitPlank)
			continue
		}
		x, y := (w-gap)/2, high/2
		b.cutPlate(mid, [][2]float64{{-x, -y}, {x, -y}, {x, .004}, {-x, -.018}}, plateCut{thick: crateBoard}, col, fitPlank, fitPlank)
		b.cutPlate(mid, [][2]float64{{-x, .016}, {x, .040}, {x, y}, {-x, y}}, plateCut{thick: crateBoard}, col, fitPlank, fitPlank)
		b.upClose(func() { // its splinters, and the straw that hangs out
			b.shape(mid.move(0, 0, .0030), [][2]float64{{-.6 * x, -.0120}, {.1 * x, -.0075}, {-.1 * x, .012}}, shadeRGB(col, 1.25), fitPlank)
			b.shape(mid.move(0, 0, .0026), [][2]float64{{.1 * x, .0290}, {.45 * x, .0120}, {.8 * x, .0365}}, shadeRGB(col, 1.25), fitPlank)
			for k := range 3 {
				h, x := n+float64(60+k), (float64(k)-1)*.45*x
				b.straw([]worldModelPoint{mid.point(x, .006, .0005), mid.point(x+.006*(hashNoise(h)-.5), .008, .012), mid.point(x+.020*(hashNoise(h+5)-.5), -.010-.014*hashNoise(h+9), .019)}, h)
			}
		})
	}
}

// crateFrame is the frame of side k over its boards, along to either hand: an
// upright by each corner, rails between them, and over those a brace, or on the
// short sides a rail with a rope to carry the crate by.
func (b *worldModelBuilder) crateFrame(f mount, along, high float64, k int, c crate, n float64, key propModelKey) {
	const rail = .8 * crateBeam
	wood := func(i int) [3]int { return shadeRGB(oldWood(key.body, n+float64(20+i)), 1.10) }
	x, y := along-crateBeam, high/2-rail
	for i, s := range [2]float64{-1, 1} {
		b.block(f.move(s*(along-crateBeam/2), 0, 0), crateBeam, high, crateFrame, crateBevel, wood(i), fitBeam)
		b.block(f.move(0, s*(y+rail/2), 0), 2*x, rail, crateFrame, crateBevel, wood(2+i), fitBeam)
	}
	if k%2 == 0 {
		b.block(f.move(0, .022, 0), 2*x, .032, crateFrame, crateBevel, wood(4), fitBeam)
		b.ropeHandle(f.move(0, .022, crateFrame), .070)
	} else {
		lean := 1.
		if (k == 1) == c.upright {
			lean = -1
		}
		b.brace(f, x, y, .024, .8*crateFrame, lean, wood(5))
	}
	if !c.upright && k == 3 {
		b.packersMark(f.move(-.040, -.034, .0009))
	}
}

// brace is a beam w wide across a panel x to either hand of the mount and y up
// and down, cut to fit its corners.
func (b *worldModelBuilder) brace(f mount, x, y, w, thick, lean float64, col [3]int) {
	si, co := math.Sincos(math.Atan2(y, x))
	cx, cy := w/2/si, w/2/co
	corners := [][2]float64{{-x, -y}, {-x + cx, -y}, {x, y - cy}, {x, y}, {x - cx, y}, {-x, -y + cy}}
	for i, p := range corners { // along the beam and across it
		corners[i] = [2]float64{p[0]*co + p[1]*si, p[1]*co - p[0]*si}
	}
	if lean < 0 {
		for i := range corners {
			corners[i][1] = -corners[i][1]
		}
		slices.Reverse(corners)
	}
	b.cutPlate(f.spin(lean*math.Atan2(y, x)), corners, plateCut{thick: thick, bevel: crateBevel}, col, fitBeam, fitPlank)
}

// ropeHandle is a loop of rope w wide, knotted at both ends.
func (b *worldModelBuilder) ropeHandle(m mount, w float64) {
	const r = .0044
	for _, s := range [2]float64{-1, 1} {
		b.dome(m.move(s*w/2, 0, 0), 1.9*r, 1.7*r, 2, 7, crateRope, fitStrap)
	}
	b.pipe(bent([]worldModelPoint{m.point(-w/2, -1.6*r, r), m.point(-.43*w, -.030, .013), m.point(.43*w, -.030, .013), m.point(w/2, -1.6*r, r)}, .014, 2), r, 6, crateRope, fitStrap)
}

// packersMark is painted on the boards: this side up.
func (b *worldModelBuilder) packersMark(m mount) {
	for _, s := range [2]float64{-1, 1} {
		at := m.move(s*.016, 0, 0)
		b.plate(at.move(0, -.012, 0), .007, .032, crateInk, fitMatte)
		b.shape(at.move(0, .004, 0), [][2]float64{{-.0115, 0}, {.0115, 0}, {0, .020}}, crateInk, fitMatte)
	}
	b.plate(m.move(0, -.035, 0), .056, .005, crateInk, fitMatte)
}

// crateLid is five boards under two cleats, with irons at its corners.
func (b *worldModelBuilder) crateLid(c crate, n float64, key propModelKey) {
	const boards = 5
	m := c.mount().move(0, 0, c.body())
	wide, deep := 2*(c.wide+crateBrim), 2*(c.deep+crateBrim)
	w := deep / boards
	for i := range boards {
		b.wedge(m.move(0, (float64(i)+.5)*w-deep/2, 0), wide, w, wide-.003, w-fullOr(b, crateGap, 0), crateLid, true, oldWood(key.body, n+float64(i)), fitPlank, fitPlank)
	}
	top := m.move(0, 0, crateLid)
	for i, s := range [2]float64{-1, 1} {
		b.block(top.move(s*.46*c.wide, 0, 0), .029, deep-.006, crateCleat, crateBevel, shadeRGB(oldWood(key.body, n+float64(20+i)), 1.10), fitBeam)
		for _, t := range [2]float64{-1, 1} {
			b.pad(top.move(s*(wide-crateIron)/2, t*(deep-crateIron)/2, 0), .94*crateIron, .94*crateIron, crateGauge, .0016, key.trim, fitCast)
		}
	}
}

// The camp fire is laid out in sectors, one stone to each, and its wood lies
// over the coals: nothing crosses into its neighbour's place, so the face tree
// has little to cut.
const (
	campSectors = 12
	campRing    = .127  // from its middle to the middle of the stones
	campInner   = .0968 // the ash ends here, and the stones begin
	campCoals   = .0695 // between the two rings of coals
	campOver    = .0455 // the logs lie over this height
	campBed     = .004  // the ash under the coals
)

// The sectors its logs lie in, their feet out on the stones and their heads in
// the fire, and those of the split wood leaning together between them.
var campLogs, campSplits = [...]int{0, 2, 6, 8, 10}, [...]int{1, 5, 9}

func campSector(i int) float64 { return mathutil.RingAngle(i, campSectors) }

// campPartings are the borders of the sectors, and in each the plane its wood
// lies over and those between its coals, its stone and the pebble before it.
func (b *worldModelBuilder) campPartings() {
	for i := range campSectors {
		at, edge := campSector(i), campSector(i)+math.Pi/campSectors
		for _, z := range [2]float64{.5 * campOver, 1.5 * campOver} { // under that plane and over it
			b.parting(polarTrap(.1, edge, z), polarTrap(1, edge+math.Pi/2, 0))
		}
		b.parting(polarTrap(.05, at, campOver), worldModelPoint{z: 1})
		for _, r := range [3]float64{campInner, campCoals, .158} {
			b.parting(polarTrap(r, at, .5*campOver), polarTrap(1, at, 0))
		}
	}
}

// buildCampfireModel is a fire in a ring of stones: logs laid like a star, their
// heads burning, and split wood stacked over them. As it burns down the wood
// chars and the coals go out (propPose.burnt).
func buildCampfireModel(key propModelKey) *propModel {
	b := key.builder()
	b.contactShadow(0, 0, .205, .205, .62)
	b.campPartings()
	ground := level(worldModelPoint{}, 0).spin(math.Pi / campSectors) // its flats face the stones
	heap := [][2]float64{{.090, campBed}, {.066, .020}, {.036, .036}, {0, .042}}
	b.alike(func() {
		b.turned(ground, [][2]float64{{campInner, 0}, {.095, campBed}, {0, campBed}}, campSectors, campAsh, fitMatte)
		b.turned(ground, heap, campSectors, campCoal, fitCoal)
	})
	for i := range campSectors {
		n := float64(i)
		turn := campSector(i) + .04*(hashNoise(n+2)-.5)
		at := polarTrap(campRing+.007*(hashNoise(n+4)-.5), turn, 0)
		size := worldModelPoint{.0215 + .0045*hashNoise(n+6), .0245 + .0065*hashNoise(n+8), .034 + .010*hashNoise(n+10)}
		b.lump(level(at, turn-math.Pi/2), size, fullOr(b, 24, 13), n, shadeRGB(key.trim, .74+.46*hashNoise(n+12)), fitStone)
	}
	for i := range 6 { // pebbles kicked aside
		n := float64(i + 40)
		b.lump(level(polarTrap(.168+.012*hashNoise(n), campSector(2*i+1)+.2*(hashNoise(n+1)-.5), 0), n), worldModelPoint{.0095, .0075, .0090}, fullOr(b, 11, 7), n, shadeRGB(key.trim, .70+.4*hashNoise(n+2)), fitStone)
	}
	for i := range 2 * campSectors { // coals in two rings, where no wood stands
		sector, ring := i%campSectors, i/campSectors
		if ring == 0 && slices.Contains(campSplits[:], sector) || ring == 1 && sector%2 == 0 {
			continue
		}
		n := float64(i + 60)
		on := ground.onFlat(heap[ring], heap[ring+1], [2]float64{.22, .34}[ring], sector-campSectors/3, campSectors)
		b.lump(on.move(.004*(hashNoise(n)-.5), 0, 0).spin(7*hashNoise(n+3)), worldModelPoint{.0085 + .0035*hashNoise(n+5), .0078, .0115 + .005*hashNoise(n+7)}, fullOr(b, 12, 7), n, campCoal, fitCoal)
	}
	for i, sector := range campLogs {
		n := float64(i + 80)
		turn := campSector(sector) + .04*(hashNoise(n)-.5)
		r := .0148 + .0022*hashNoise(n+1)
		b.campLog(polarTrap(.150+.018*hashNoise(n+2), turn, campOver+1.1*r+.004*hashNoise(n+3)), polarTrap(.043, campSector(sector), campOver+.0165), r, 9, n, key.body)
	}
	for i, sector := range campSplits {
		turn := campSector(sector)
		b.campLog(polarTrap(.079, turn, .0195), polarTrap(.021, turn, .118+.012*float64(i)), .0082, 6, float64(i+90), shadeRGB(key.body, 1.25))
	}
	// The flame's box is measured in its model's height, and so is the fire.
	m := &propModel{height: 1, base: b.triangles, layered: true, hearth: true}
	grown := propTransform{turn: propTurn(1, 0), scale: 1 / campfireHeight}
	for i, f := range m.base {
		m.base[i] = grown.face(f)
	}
	f := &worldModelBuilder{}
	f.fireBox(0, 1, worldFlame)
	m.flame = f.triangles
	return m
}

// campLog is a log of radius r from its sawn foot to its head in the fire, the
// last of it burning through.
func (b *worldModelBuilder) campLog(foot, head worldModelPoint, r float64, sides int, n float64, col [3]int) {
	const burns = .64
	way := head.minus(foot)
	_, side, up := way.axes()
	long, log := pointGap(foot, head), mount{foot, side, up, way.unit()}
	bark := [2][2]float64{{r, 0}, {.92 * r, burns * long}}
	b.partingOn(log)
	b.turned(log, bark[:], sides, col, fitLog)
	b.turned(log.move(0, 0, burns*long), [][2]float64{{.92 * r, 0}, {.80 * r, .22 * long}, {.52 * r, (1 - burns) * long}, {0, (1 - burns) * long}}, sides, campCoal, fitCoal)
	b.drum(log.back(), .93*r, .0016, .0008, sides, campSawn, fitSawn)
	b.upClose(func() { // a stub where a twig was
		if hashNoise(n+9) > .5 {
			return
		}
		flat := -sides*2/5 + int(2.99*hashNoise(n+13)) // one of those that look up
		b.turned(log.onFlat(bark[0], bark[1], .30+.40*hashNoise(n+11), flat, sides), [][2]float64{{.32 * r, 0}, {.25 * r, .60 * r}, {0, .60 * r}}, 5, shadeRGB(col, 1.1), fitLog)
	})
}

// lump is a rough stone or a coal on the mount, size its half sides and how high
// it stands: what a round one keeps after a few flat breaks. It is convex.
func (b *worldModelBuilder) lump(m mount, size worldModelPoint, corners int, n float64, col [3]int, look int) {
	const breaks, sunk = 7, .38 // how much of the round lies under the ground
	var cuts [breaks]struct {
		way  worldModelPoint
		away float64
	}
	for i := range cuts {
		k := 17*n + float64(i)
		cuts[i].way, cuts[i].away = aimed(7*hashNoise(k), 1.3*hashNoise(k+.3)), .72+.20*hashNoise(k+.6)
	}
	half := size.z / (2 - 2*sunk)
	points, outs := make([]worldModelPoint, corners), make([]worldModelPoint, corners)
	for i := range points {
		// Evenly round the ball, from under the ground to the crown.
		h := 1 - (1+1.1*(1-sunk))*(float64(i)+.5)/float64(corners)
		si, co := math.Sincos(mathutil.GoldenAngle*float64(i) + n)
		r := math.Sqrt(max(0, 1-h*h))
		d := worldModelPoint{r * co, r * si, h}
		reach, out := 1., d
		for _, c := range cuts {
			if s := d.dot(c.way); s > 0 && c.away/s < reach {
				reach, out = c.away/s, c.way
			}
		}
		z := max(0, d.z*reach*half+half*(1-2*sunk))
		points[i] = m.point(d.x*reach*size.x, d.y*reach*size.y, z)
		outs[i] = worldModelPoint{}.along(m.u, out.x/size.x).along(m.v, out.y/size.y).along(m.out, out.z/half).unit()
	}
	b.nextPart()
	const unit = .1 // a face's coordinates are its place on its own plane
	for _, f := range hull(points) {
		p := []worldModelPoint{points[f[0]], points[f[1]], points[f[2]]}
		normal := worldTriangleNormal(p[0], p[1], p[2])
		if normal.dot(normal) < 1e-20 {
			continue
		}
		if normal.unit().dot(m.out) < -.999 { // it lies on this one
			b.bury(p...)
			continue
		}
		out, u, v := normal.axes()
		at, round := make([][2]float64, 3), make([]worldModelPoint, 3)
		for k := range p {
			at[k] = [2]float64{p[k].dot(u) / unit, p[k].dot(v) / unit}
			round[k] = outs[f[k]].along(out, 1.2).unit()
		}
		b.fitted(p, at, round, [2]float64{unit, unit}, col, look)
	}
}

// burnt is a face of the fire this far burnt down: its wood chars, its coals go
// out.
func (pose propPose) burnt(f *worldModelTriangle) {
	switch f.fit.look {
	case fitLog, fitSawn:
		f.rgb = mixColor(f.rgb, campChar, pose.progress)
	case fitCoal:
		f.rgb = shadeRGB(f.rgb, 1-pose.progress)
	}
}

// fireGlow warms a posed face by the flame it looks at.
func (pose propPose) fireGlow(f *worldModelTriangle) {
	to := worldModelPoint{z: .40 * pose.scale * pose.model.height}.minus(f.center)
	lit := pose.flameAlpha() * max(0, f.normal.dot(to.unit()))
	for i, k := range campGlow {
		f.rgb[i] = min(255, int(float64(f.rgb[i])*(1+k*lit)))
	}
}
