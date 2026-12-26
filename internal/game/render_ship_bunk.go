package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// The planes a bunk's parts keep to, in tiles, so that none cuts another in the
// face tree: the beds stay between its back, its front and its two sides, the
// frame outside them; bunkFloors are where the frame is jointed, under the pan
// of either berth, a joint bunkJoint high.
const (
	bunkFront = .222
	bunkBack  = -.230
	bunkSide  = .447
	bunkJoint = .050
	bunkLip   = .236 // the face of a pan's lip
)

var bunkFloors = [2]float64{.185, .535}

// buildBunkModel is two made berths, one over the other, in a frame of steel
// tube, each behind a red curtain half drawn, over a pair of drawers.
func buildBunkModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	b.bunkFrame(steel)
	b.bunkValance(steel)
	for _, side := range [2]float64{-1, 1} {
		b.bunkEnd(side, steel)
	}
	b.bunkDrawers(steel)
	b.berth(bunkFloors[0], -1, steel, lamp, [3]int{72, 98, 86})
	b.berth(bunkFloors[1], 1, steel, lamp, [3]int{138, 104, 62})
	b.bunkLadder(.015, .125, steel)
	b.strawDoll(level(worldModelPoint{.105, -.206, bunkFloors[0] + .097}, .25))
	b.boot(level(worldModelPoint{.296, -.375, 0}, 1.35))
	if !b.coarse {
		b.clawMarks(.315, bunkFloors[1]+.026)
		b.bunkKeepsakes()
	}
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// bunkFrame is the arch of tube in front, in cast joints on splayed feet, the
// posts behind it, the back and the roof.
func (b *worldModelBuilder) bunkFrame(steel [3]int) {
	const long, r, wide, top, foot = .455, .019, .026, .965, .014
	tube, cast, back := shadeRGB(steel, 1.25), shadeRGB(steel, .72), shadeRGB(steel, .78)
	arch := func(y, z float64) worldModelPoint { return worldModelPoint{bunkFront + wide, y, z} }
	for _, side := range [2]float64{-1, 1} {
		y := side * long
		b.turned(level(arch(y, 0), 0), [][2]float64{{.034, 0}, {.031, .008}, {r, foot}}, 8, cast, fitTube)
		from := foot
		for i, z := range bunkFloors {
			b.rod(arch(y, from), arch(y, z), r, 8, tube, fitSmooth)
			joint := [][2]float64{{wide, 0}, {wide, bunkJoint - .007}, {r, bunkJoint}}
			if i == 1 { // seen from below
				joint = [][2]float64{{r, 0}, {wide, .007}, {wide, bunkJoint}}
			}
			b.turned(level(arch(y, z), 0), joint, 8, cast, fitTube)
			from = z + bunkJoint
		}
		b.rod(worldModelPoint{bunkBack - r, y, 0}, worldModelPoint{bunkBack - r, y, bunkFloors[1]}, r, 6, tube, fitSmooth)
		b.rod(worldModelPoint{bunkBack - r, y, bunkFloors[1]}, worldModelPoint{bunkBack - r, y, top}, r, 6, tube, fitSmooth)
	}
	from := bunkFloors[1] + bunkJoint
	b.pipe(bent([]worldModelPoint{arch(-long, from), arch(-long, top), arch(long, top), arch(long, from)}, .050, 3), r, 8, tube, fitSmooth)
	for _, z := range [3][2]float64{{0, bunkFloors[0]}, {bunkFloors[0], bunkFloors[1]}, {bunkFloors[1], .927}} {
		h := z[1] - z[0]
		b.wedge(facing(worldModelPoint{bunkBack - .014, 0, z[0] + h/2}, 0), .870, h, .870, h, .014, true, back, fitPaint, fitSmooth)
	}
	deep := bunkFront - bunkBack
	roof := mount{worldModelPoint{(bunkFront + bunkBack) / 2, 0, .945}, worldModelPoint{0, 1, 0}, worldModelPoint{1, 0, 0}, worldModelPoint{0, 0, -1}}
	b.wedge(roof, 2*bunkSide, deep, 2*bunkSide, deep, .018, true, shadeRGB(steel, .6), fitPaint, fitSmooth)
	// Gussets round the upper corners of either berth's mouth.
	for _, z := range [2]float64{bunkFloors[1], .885} {
		for _, side := range [2]float64{-1, 1} {
			b.gusset(facing(worldModelPoint{bunkFront, side * .4385, z}, 0), -side*.064, -.056, .014, shadeRGB(steel, .95))
		}
	}
}

// gusset is a three-cornered plate in the corner at the mount: w along it, h
// up it, either of them below 0 for the other way.
func (b *worldModelBuilder) gusset(m mount, w, h, thick float64, col [3]int) {
	corners := [][2]float64{{-w / 3, -h / 3}, {2 * w / 3, -h / 3}, {-w / 3, 2 * h / 3}}
	p, q := m.point(w, 0, 0), m.point(0, h, 0)
	if w*h < 0 {
		slices.Reverse(corners)
		p, q = q, p
	}
	b.shape(m.move(w/3, h/3, thick), corners, col, fitCast)
	b.nextPart()
	b.fitted([]worldModelPoint{p, q, q.along(m.out, thick), p.along(m.out, thick)}, fitCorners, nil, [2]float64{math.Hypot(w, h) / 2, thick / 2}, col, fitSmooth)
}

// bunkValance is the plate over the upper berth: its air, its lamp, its number.
func (b *worldModelBuilder) bunkValance(steel [3]int) {
	m := facing(worldModelPoint{bunkFront, 0, .914}, 0)
	b.block(m, .800, .060, .014, .006, steel, fitPaint)
	f := m.move(0, 0, .014)
	b.pad(f.move(-.235, 0, 0), .200, .044, .008, .004, steel, fitLouvre)
	b.pad(f.move(.245, 0, 0), .140, .042, .005, .002, shipBrass, fitBrass)
	b.plate(f.move(.245, 0, .0066), .096, .024, shipInk, fitStencil)
	// The lamp: a long lens under three bars.
	b.block(f, .104, .046, .008, .004, shadeRGB(steel, .7), fitSmooth)
	var o worldModelPoint
	b.lens(f.point(0, 0, .0092), o.along(f.u, .040), o.along(f.v, .017), 0, 12, shipAmber)
	for _, x := range [3]float64{-.020, 0, .020} {
		b.upClose(func() { b.handle(f.move(x, 0, .008).spin(math.Pi/2), .044, .012, .0026, shadeRGB(steel, .8), fitTube) })
	}
}

// bunkEnd is the head or the foot of the frame: three plates between two rails,
// and a pipe up them.
func (b *worldModelBuilder) bunkEnd(side float64, steel [3]int) {
	const thick, proud, r = .016, .026, .0095
	wide := bunkFront - bunkBack
	in := facing(worldModelPoint{(bunkFront + bunkBack) / 2, side * bunkSide, 0}, side*math.Pi/2)
	for i, z := range [3][2]float64{{.040, bunkFloors[0]}, {bunkFloors[0] + bunkJoint, bunkFloors[1]}, {bunkFloors[1] + bunkJoint, .925}} {
		h := z[1] - z[0]
		b.wedge(in.move(0, z[0]+h/2, 0), wide, h, wide, h, thick, true, shadeRGB(steel, [3]float64{.78, 1, .92}[i]), fitPaint, fitSmooth)
	}
	for _, z := range bunkFloors {
		b.pad(in.move(0, z+bunkJoint/2, 0), wide, bunkJoint, proud, .006, shadeRGB(steel, .80), fitPaint)
	}
	b.rod(in.point(-wide/2, .905, thick+.012), in.point(wide/2, .905, thick+.012), .012, 6, shadeRGB(steel, 1.25), fitSmooth)
	f := in.move(0, 0, thick)
	b.pad(f.move(side*.030, .815, 0), .230, .092, .010, .005, steel, fitLouvre)
	b.plate(f.move(side*.030, .690, .0018), .200, .066, shipLetters, fitStencil)
	// The pipe goes from box to box by the post in front, in saddles on the rails.
	up := f.move(-side*.164, 0, 0)
	low, high, lift := bunkFloors[0]+.012, bunkFloors[1]+.012, proud-thick+r
	if b.coarse {
		b.rod(up.point(0, .080, lift), up.point(0, .866, lift), r, 6, shipBrass, fitTube)
		b.partsTo(6)()
		return
	}
	for _, z := range [2]float64{.080, .866} {
		b.pad(up.move(0, z, 0), .044, .036, .034, .003, shadeRGB(steel, .70), fitCast)
	}
	for _, z := range [3][2]float64{{.098, bunkFloors[0]}, {low + .012, bunkFloors[1]}, {high + .012, .848}} {
		b.rod(up.point(0, z[0], lift), up.point(0, z[1], lift), r, 6, shipBrass, fitTube)
	}
	for _, z := range [2]float64{low, high} {
		b.wedge(up.move(0, z, proud-thick), .042, .024, .022, .024, 2.4*r, false, shadeRGB(steel, .62), fitCast, fitSmooth)
	}
}

// bunkDrawers are two lockers under the lower berth, one left open.
func (b *worldModelBuilder) bunkDrawers(steel [3]int) {
	const face = .205
	dark, deep := shadeRGB(steel, .35), face-bunkBack
	mid := (face + bunkBack) / 2
	b.wedge(level(worldModelPoint{mid - .012, 0, 0}, 0), .870, deep-.030, .870, deep-.030, .040, false, dark, fitSmooth, fitSmooth)
	b.wedge(level(worldModelPoint{mid, 0, .040}, 0), .872, deep, .872, deep, bunkFloors[0]-.040, false, dark, fitSmooth, fitSmooth)
	for i, y := range [2]float64{-.212, .212} {
		out := .045 * float64(i)
		m := facing(worldModelPoint{face, y, .111}, 0)
		if out > 0 {
			b.wedge(m.move(0, -.006, 0), .380, .098, .380, .098, out, false, shadeRGB(steel, .55), fitSmooth, fitSmooth)
		}
		b.block(m.move(0, 0, out), .404, .126, .017, .007, steel, fitWorn)
		f := m.move(0, 0, out+.017)
		b.dish(f.move(0, .016, 0), .110, .044, .011, .008, shadeRGB(steel, .9))
		b.upClose(func() { b.handle(f.move(0, .026, .002), .086, .014, .006, shipBrass, fitTube) })
		b.pad(f.move(-.140, .020, 0), .072, .034, .004, .002, shipBrass, fitBrass)
		b.pad(f.move(.140, .018, 0), .038, .048, .009, .004, shipBrass, fitCast)
	}
}

// berth is one bed, its pan on the frame's floor at that height: made, its head
// at the end head points to, a curtain over its other half.
func (b *worldModelBuilder) berth(floor, head float64, steel, lamp, wool [3]int) {
	const pan, lip = .030, .050
	pale, linen, red := [3]int{182, 172, 150}, [3]int{206, 198, 180}, [3]int{158, 44, 34}
	upper := floor > .5
	deep := bunkFront - bunkBack
	b.wedge(level(worldModelPoint{(bunkFront + bunkBack) / 2, 0, floor}, 0), 2*bunkSide, deep, 2*bunkSide, deep, pan, true, shadeRGB(steel, .6), fitPaint, fitSmooth)
	b.pad(facing(worldModelPoint{bunkFront, 0, floor + lip/2}, 0), .856, lip, bunkLip-bunkFront, .004, steel, fitPaint)
	b.panEdge(floor+lip+.011, upper, shadeRGB(steel, 1.25))
	b.wedge(level(worldModelPoint{-.007, 0, floor + pan}, math.Pi/2), .436, .860, .408, .832, .052, false, pale, fitWool, fitMatte)

	// Blanket and sheet lie over the mattress, over the edge and down the lip.
	run := []clothRow{{.2560, .034, .007}, {.2562, .058, .004}, {.2420, .0765, 0}, {bunkFront, .0845, 0}, {.0900, .084, .024}, {-.060, .084, .024}, {-.222, .084, .004}}
	if upper { // no eye sees the top
		run = slices.Delete(run, 4, 6)
	}
	bed := facing(worldModelPoint{0, 0, floor}, 0)
	foot, turn := -head*.405, head*.180
	b.drape(bed, run, 3, min(foot, turn), max(foot, turn), 8, wool, fitWool, func(s, q float64) float64 {
		return math.Sin(math.Pi*s) * (.5 + .5*math.Sin(20*s+.35*q)*math.Cos(4*s-.3*q))
	})
	fold := slices.Clone(run)
	for i := range fold {
		fold[i].loose = .011
	}
	b.drape(bed, fold, 3, min(turn, turn+head*.052), max(turn, turn+head*.052), 2, pale, fitMatte, func(s, _ float64) float64 { return math.Sin(math.Pi * s) })
	if upper { // the pillow stands against the end
		b.pillow(facing(worldModelPoint{.010, head * .372, floor + .162}, -head*math.Pi/2).tip(.42), .290, .150, .036, true, linen, fitWool)
	} else {
		b.pillow(level(worldModelPoint{-.010, head * .322, floor + .082}, .06+math.Pi/2), .300, .160, .062, false, linen, fitMatte)
	}
	b.readingLamp(worldModelPoint{bunkBack, head * .31, floor + .265}, -head, lamp)
	b.curtain(-head*.436, -head*.015, floor+.098, floor+.322, !upper, red)
	b.upClose(func() {
		for _, y := range [2]float64{foot + head*.022, turn - head*.022} { // hooks at the blanket's corners
			b.pad(facing(worldModelPoint{bunkLip, y, floor + .021}, 0), .024, .014, .032, .003, shipBrass, fitTube)
			b.pipe([]worldModelPoint{{.2640, y, floor + .028}, {.2640, y, floor + .056}}, .0036, 4, shadeRGB(shipBrass, 1.2), fitTube)
			b.shape(facing(worldModelPoint{.2590, y, floor + .050}, 0), ringCorners(.011, 6), shipBrass, fitTube)
		}
	})
}

// panEdge is the tube a pan's lip is rolled into, bitten where the claws went.
func (b *worldModelBuilder) panEdge(z float64, clawed bool, col [3]int) {
	const r, half = .011, .428
	at := func(y float64) worldModelPoint { return worldModelPoint{bunkLip + .002, y, z} }
	path, thin := []worldModelPoint{at(-half)}, map[int]bool{}
	if clawed {
		for k := range 4 {
			y := .270 + .030*float64(k)
			thin[2*k+2] = true
			path = append(path, at(y-.015), at(y))
		}
		path = append(path, at(.375))
	}
	path = append(path, at(half))
	b.sweep(path, func(t float64) float64 {
		for i, p := range path {
			if thin[i] && math.Abs(p.y+half-2*half*t) < 1e-6 {
				return .60 * r
			}
		}
		return r
	}, 5, col, fitSmooth, false)
}

// clothRow is a line across a cloth: how far out and up it lies, and how far it
// may stand off there.
type clothRow struct{ out, up, loose float64 }

// drape is a cloth over the mount from u0 to u1, laid along run from its hem in
// front up and back, in two sheets that meet in row split. swell is the share of
// its looseness it stands off by, across it and by the row.
func (b *worldModelBuilder) drape(m mount, run []clothRow, split int, u0, u1 float64, columns int, col [3]int, look int, swell func(s, q float64) float64) {
	full := columns
	if b.coarse {
		columns = (columns + 1) / 3
	}
	last := len(run) - 1
	at := func(s, q float64) worldModelPoint {
		i := max(0, min(int(q), last-1))
		f := q - float64(i)
		stand := func(i int) (out, up float64) {
			p, n := run[max(0, i-1)], run[min(last, i+1)]
			l := math.Hypot(n.out-p.out, n.up-p.up)
			k := run[i].loose * swell(s, float64(i)) / l
			return run[i].out + k*(n.up-p.up), run[i].up + k*(p.out-n.out)
		}
		o0, v0 := stand(i)
		o1, v1 := stand(i + 1)
		return m.point(mathutil.Lerp(u0, u1, s), mathutil.Lerp(v0, v1, f), mathutil.Lerp(o0, o1, f))
	}
	for _, rows := range [2][2]int{{0, split}, {split, last}} {
		n := rows[1] - rows[0]
		if n == 0 {
			continue
		}
		first := len(b.triangles)
		b.skin(columns, n, func(s, t float64) worldModelPoint { return at(s, float64(rows[0])+t*float64(n)) }, col, look)
		// Each column is a part of its own, so its creases cut no other's; a
		// crease is light, a hollow dark.
		sheet, to := slices.Clone(b.triangles[first:]), first
		for c := range columns {
			for i, f := range sheet {
				if i/2%columns != c {
					continue
				}
				q := float64(rows[0]) + float64(i/2/columns) + .5
				f.part += uint16(c)
				f.rgb = shadeRGB(col, .91+.18*swell((float64(c)+.5)/float64(columns), q))
				b.triangles[to] = f
				to++
			}
		}
		b.parts += uint16(full - 1)
	}
}

// pillow is a cushion w by h about the mount, thick over it, with the hollow a
// head has left across its middle; whole gives it its other side too.
func (b *worldModelBuilder) pillow(m mount, w, h, thick float64, whole bool, col [3]int, look int) {
	n, k := 3, 4
	if b.coarse {
		n, k = 2, 2
	}
	// A swelling from one end of the cushion to its hollow.
	half := func(side, face, sink float64, n int) {
		b.skin(n, k, func(s, t float64) worldModelPoint {
			if side*face > 0 {
				s = 1 - s
			}
			v, cv := math.Sincos(math.Pi * (t - .5))
			z := thick * math.Sqrt(max(0, math.Sin(sink*s))*max(0, cv))
			return m.point(side*(1-s*(2-s)*.5-.5*s)*w/2, v*h/2*(1-.05*math.Sin(math.Pi*s)), face*z)
		}, col, look)
	}
	for _, side := range [2]float64{-1, 1} {
		half(side, 1, 2.45, n)
		if whole {
			half(side, -1, math.Pi/2, 2)
		}
	}
}

// readingLamp is a shade on a bent arm from the back of a berth, turned along
// the bed.
func (b *worldModelBuilder) readingLamp(at worldModelPoint, along float64, lamp [3]int) {
	wall := facing(at, 0)
	neck := wall.point(along*.030, .012, .125)
	b.upClose(func() {
		b.pad(wall, .030, .044, .007, .004, shipBrass, fitCast)
		b.pipe([]worldModelPoint{wall.point(0, 0, .007), wall.point(along*.012, .034, .075), neck}, .0058, 5, shipBrass, fitTube)
	})
	out := worldModelPoint{.62, along * .22, -.75}.unit()
	_, u, v := out.axes()
	m := mount{neck, u, v, out}
	b.turned(m, [][2]float64{{.011, 0}, {.036, .039}, {.029, .042}}, 8, shipBrass, fitTube)
	var o worldModelPoint
	b.lens(m.point(0, 0, .0421), o.along(u, .029), o.along(v, .029), 0, b.facets(.029, 8, 5), lamp)
}

// curtain hangs in folds from its rail between two heights, from outer at the
// end of the berth to inner; a tied one is caught back to the end by a band.
func (b *worldModelBuilder) curtain(outer, inner, low, high float64, tied bool, col [3]int) {
	const folds, rail, back = 7, .193, .175
	const tie, band = .40, .045 // the band's middle and half its height, as shares of the drop
	runs := [][]float64{{0, 1}}
	wide := func(float64) float64 { return 1 }
	if tied {
		runs = [][]float64{{0, tie - band}, {tie + band, .58, .77, 1}}
		wide = func(t float64) float64 {
			return .36 + .64*(1-math.Pow(1-max(0, t-tie-band)/(1-tie-band), 1.8)) + .22*max(0, tie-band-t)
		}
	}
	at := func(e, t float64) worldModelPoint {
		return worldModelPoint{back, mathutil.Lerp(outer, inner, e*wide(t)), mathutil.Lerp(low, high, t)}
	}
	fold := func(k int, t float64) (mid, share float64) { // they wander towards the hem
		seam := func(k int) float64 {
			e := float64(k) / folds
			return e + .022*math.Sin(2*math.Pi*e)*math.Cos(9*e) - .016*math.Sin(6*math.Pi*e) + .034*(1-t)*math.Sin(math.Pi*e)*math.Sin(2.3*float64(k))
		}
		return (seam(k) + seam(k+1)) / 2, seam(k+1) - seam(k)
	}
	left, right := 0., 1.
	if outer > inner {
		left, right = 1, 0
	}
	for _, rows := range runs {
		laid := b.partsTo(len(rows) - 1)
		if b.coarse && len(rows) > 2 {
			rows = []float64{rows[0], .68, 1}
		}
		for i := range len(rows) - 1 { // the cloth between the folds, in their shade
			b.nextPart()
			b.fitted([]worldModelPoint{at(left, rows[i]), at(right, rows[i]), at(right, rows[i+1]), at(left, rows[i+1])}, fitCorners, nil, [2]float64{math.Abs(outer-inner) / 2, (high - low) / 2}, shadeRGB(col, .30), fitMatte)
		}
		laid()
		for k := range folds {
			_, top := fold(k, 1)
			path := make([]pleatEnd, len(rows))
			for i, t := range rows {
				e, share := fold(k, t)
				half := .46 * share * math.Abs(outer-inner) * wide(t) * (1.02 - .18*t)
				path[i] = pleatEnd{at(e, t), half, half * (.026 + .100*top) / (.46 * top * math.Abs(outer-inner))}
			}
			if rows[0] == 0 {
				path[0].at.z += .005 * math.Sin(4*float64(k))
			}
			b.pleat(path, col)
		}
	}
	if tied {
		reach, h := wide(tie)*(inner-outer), 2*band*(high-low)
		m := facing(worldModelPoint{back, outer + reach/2, mathutil.Lerp(low, high, tie)}, 0)
		b.wedge(m, math.Abs(reach)+.012, h, math.Abs(reach)-.010, h, .022, false, [3]int{190, 146, 66}, fitStrap, fitSmooth)
	}
	const r = .0055
	z := high + .014 + r
	b.rod(worldModelPoint{rail, -bunkSide, z}, worldModelPoint{rail, bunkSide, z}, r, 5, shipBrass, fitTube)
	b.upClose(func() {
		for k := range folds { // the clips it hangs in
			mid, _ := fold(k, 1)
			b.wedge(facing(worldModelPoint{rail - .007, at(mid, 1).y, high + .007}, 0), .011, .014, .009, .012, .024, false, shadeRGB(shipBrass, 1.3), fitTube, fitTube)
		}
	})
}

// pleatEnd is a fold of cloth where it is cut across: the middle of its foot,
// half its width and how far it stands out along +x.
type pleatEnd struct {
	at         worldModelPoint
	half, deep float64
}

// pleat is one hanging fold of a curtain, from its hem up through the ends.
func (b *worldModelBuilder) pleat(ends []pleatEnd, col [3]int) {
	defer b.partsTo(3)()
	turns, shades := []float64{0, .17, .37, .58, .80, 1}, []float64{.80, 1.08, 1.18, .98, .64}
	if b.coarse {
		turns, shades = []float64{0, .5, 1}, []float64{1.05, .85}
	}
	n := len(shades)
	rings, outs := make([][]worldModelPoint, len(ends)), make([][]worldModelPoint, len(ends))
	for i, e := range ends {
		for _, t := range turns {
			s, c := math.Sincos(math.Pi * t)
			rings[i] = append(rings[i], worldModelPoint{e.at.x + e.deep*s, e.at.y - e.half*c, e.at.z})
			outs[i] = append(outs[i], worldModelPoint{s / e.deep, -c / e.half, 0}.unit())
		}
	}
	for i := range len(ends) - 1 {
		b.nextPart()
		low, high := rings[i], rings[i+1]
		half := [2]float64{ends[i].half, pointGap(ends[i].at, ends[i+1].at) / 2}
		for k, shade := range shades {
			b.fitted([]worldModelPoint{low[k], low[k+1], high[k+1], high[k]}, fitCorners, []worldModelPoint{outs[i][k], outs[i][k+1], outs[i+1][k+1], outs[i+1][k]}, half, shadeRGB(col, shade), fitMatte)
		}
		b.bury(low[n], low[0], high[0], high[n])
		b.bury(high...)
		if hem := reversed(low); hem[0].z > eyeHeightTiles && i == 0 {
			b.fitted(hem, make([][2]float64, n+1), nil, half, shadeRGB(col, .25), fitMatte)
		} else {
			b.bury(hem...)
		}
	}
}

// clawMarks are four gouges down the lip of the upper pan, about y and z.
func (b *worldModelBuilder) clawMarks(y, z float64) {
	m := facing(worldModelPoint{bunkLip, y, z}, 0)
	for k := range 4 {
		at := m.move(-.049+.030*float64(k), .001*float64(k%2), 0).spin(-.16 - .03*float64(k))
		long := [4]float64{.036, .044, .042, .032}[k]
		gouge := func(w, h, lift float64, col [3]int, look int) {
			b.shape(at.move(0, 0, lift), [][2]float64{{-.2 * w, -h / 2}, {.2 * w, -h / 2}, {w / 2, h * .1}, {.3 * w, h / 2}, {-.3 * w, h / 2}, {-w / 2, h * .1}}, col, look)
		}
		gouge(.0150, long, .0016, [3]int{206, 202, 192}, fitTube)
		gouge(.0070, .86*long, .0030, [3]int{16, 18, 22}, fitMatte)
	}
}

// bunkLadder stands between y0 and y1, hooked over the edge of the upper pan.
func (b *worldModelBuilder) bunkLadder(y0, y1 float64, steel [3]int) {
	const r, x = .0095, .302
	tube, rubber := shadeRGB(steel, 1.45), shipRubber
	low, top := bunkFloors[1], bunkFloors[1]+.118
	for _, y := range [2]float64{y0, y1} {
		b.turned(level(worldModelPoint{x, y, 0}, 0), [][2]float64{{.015, 0}, {r, .016}}, 6, rubber, fitMatte)
		b.pipe([]worldModelPoint{{x, y, .016}, {x, y, bunkFloors[0]}, {x, y, low}}, r, 6, tube, fitSmooth)
		b.pipe([]worldModelPoint{{x, y, low}, {x, y, top - .028}, {x - .008, y, top - .008}, {x - .027, y, top}, {x - .052, y, top - .005}, {bunkFront + r, y, top - .030}}, r, 6, tube, fitSmooth)
	}
	for k := range 4 {
		step := mount{worldModelPoint{x, (y0 + y1) / 2, .115 + .125*float64(k)}, worldModelPoint{0, 1, 0}, worldModelPoint{-1, 0, 0}, worldModelPoint{0, 0, 1}}
		wide := y1 - y0 - 2*r
		b.wedge(step, wide, .026, wide, .022, .010, true, shadeRGB(steel, .9), fitHose, fitSmooth)
	}
}

// strawDoll sits on the mount and looks along its v.
func (b *worldModelBuilder) strawDoll(m mount) {
	straw, red := [3]int{206, 168, 92}, [3]int{168, 40, 32}
	defer b.partsTo(11)()
	b.turned(m, [][2]float64{{.027, 0}, {.0125, .034}}, 6, straw, fitHose)
	b.turned(m.move(0, 0, .034), [][2]float64{{.0135, 0}, {.0135, .007}}, 6, red, fitMatte)
	b.turned(m.move(0, 0, .041), [][2]float64{{.0125, 0}, {.0155, .014}, {.007, .021}}, 6, straw, fitHose)
	b.turned(m.move(0, 0, .062), [][2]float64{{.009, 0}, {.0170, .012}, {.007, .030}}, 6, shadeRGB(straw, 1.12), fitMatte)
	b.turned(m.move(0, 0, .092), [][2]float64{{.0065, 0}, {.0155, .019}, {0, .022}}, 6, straw, fitHose)
	if b.coarse {
		return
	}
	for _, s := range [2]float64{-1, 1} {
		b.sweep([]worldModelPoint{m.point(s*.0155, 0, .054), m.point(s*.050, .008, .049)}, func(t float64) float64 { return .0045 + .0035*t }, 5, straw, fitHose, false)
		b.sweep([]worldModelPoint{m.point(s*.012, .027, .0080), m.point(s*.018, .064, .0088)}, func(t float64) float64 { return .0055 + .003*t }, 5, straw, fitHose, false)
		b.plate(m.side(math.Pi/2).move(s*.0055, .076, .0174), .004, .006, [3]int{30, 22, 18}, fitMatte)
	}
}

// boot is a crewman's, its heel at the mount and its toe along v.
func (b *worldModelBuilder) boot(m mount) {
	hide, sole := [3]int{124, 76, 44}, [3]int{36, 30, 28}
	b.wedge(m.move(0, .030, 0), .044, .124, .040, .120, .011, false, sole, fitMatte, fitMatte)
	leg := m.move(0, -.006, .011)
	b.turned(leg, [][2]float64{{.0200, 0}, {.0262, .100}, {.0235, .106}, {0, .106}}, 7, hide, fitMatte)
	b.shape(leg.move(0, 0, .1075), ringCorners(.0205, 7), shadeRGB(hide, .3), fitMatte)
	b.sweep([]worldModelPoint{m.point(0, .0155, .0330), m.point(0, .052, .0305), m.point(0, .084, .0235)}, func(t float64) float64 { return .0215 - .009*t*t }, 7, hide, fitMatte, false)
}

// bunkKeepsakes are what the crew has about its berths: a shirt left in the
// drawer, a bag and a towel on the ends, a tin soldier in a net, and the sign of
// a tavern hung for a picture.
func (b *worldModelBuilder) bunkKeepsakes() {
	b.drape(facing(worldModelPoint{}, 0), []clothRow{{.2715, .092, .006}, {.2725, .135, .004}, {.2690, .1705, .002}, {.2585, .1770, 0}, {.2460, .1755, 0}, {.2300, .164, 0}}, 0, .285, .365, 3, [3]int{186, 186, 172}, fitWool, func(s, q float64) float64 {
		return .5 + .5*math.Sin(9*s+q)
	})
	hide := [3]int{116, 78, 46}
	bag := facing(worldModelPoint{-.030, bunkSide + .016, .385}, math.Pi/2)
	b.wedge(bag, .134, .100, .118, .090, .025, false, hide, fitMatte, fitMatte)
	b.pad(bag.move(0, .018, .025), .114, .052, .005, .003, shadeRGB(hide, .82), fitMatte)
	b.pad(bag.move(0, 0, .030), .020, .016, .004, .002, shipBrass, fitTube)
	hook := bag.move(0, .138, 0)
	b.nut(hook, .010, .012, shipBrass)
	b.pipe([]worldModelPoint{hook.point(-.050, -.088, .012), hook.point(0, -.013, .006), hook.point(.050, -.088, .012)}, .0036, 4, shadeRGB(hide, .7), fitMatte)
	rack := facing(worldModelPoint{-.030, -bunkSide - .016, .470}, -math.Pi/2)
	b.upClose(func() { b.handle(rack, .170, .018, .005, shipBrass, fitTube) })
	b.drape(rack, []clothRow{{.026, -.150, .004}, {.027, -.070, .002}, {.0265, -.004, 0}, {.018, .0075, 0}, {.0105, -.004, 0}, {.009, -.060, 0}}, 3, -.060, .060, 2, [3]int{196, 188, 164}, fitWool, func(s, q float64) float64 {
		return .5 + .5*math.Sin(8*s+2)
	})
	b.keepNet(facing(worldModelPoint{bunkBack, -.105, .385}, 0))
	wood, gold := [3]int{112, 74, 42}, [3]int{222, 166, 62}
	sign := facing(worldModelPoint{bunkBack, .165, .775}, 0).spin(.06)
	b.wedge(sign, .150, .110, .140, .100, .012, false, wood, fitMatte, fitMatte)
	mark := sign.move(.008, -.004, .0138)
	b.shape(mark.move(0, -.008, 0), [][2]float64{{-.021, -.028}, {.021, -.028}, {.024, .022}, {-.024, .022}}, gold, fitMatte)
	b.shape(mark.move(0, .023, 0), [][2]float64{{-.027, -.008}, {.027, -.008}, {.018, .010}, {-.016, .012}}, [3]int{232, 226, 206}, fitMatte)
	for _, z := range [3][4]float64{{-.0305, .006, .015, .006}, {-.0350, -.010, .006, .026}, {-.0305, -.026, .015, .006}} { // its handle
		b.plate(mark.move(z[0], z[1], 0), z[2], z[3], gold, fitMatte)
	}
	for _, x := range [2]float64{-.055, .055} {
		b.pipe([]worldModelPoint{sign.point(x, .055, .006), sign.point(.3*x, .100, .006)}, .0025, 4, shipBrass, fitTube)
	}
}

// keepNet is a pocket of net on a rail about the mount, with a tin soldier and a
// rolled chart in it.
func (b *worldModelBuilder) keepNet(m mount) {
	b.upClose(func() { b.handle(m.move(0, .048, 0), .128, .026, .004, shipBrass, fitTube) })
	at := level(m.point(.022, -.012, .0110), 0)
	b.turned(at, [][2]float64{{.0080, 0}, {.0080, .030}}, 5, [3]int{44, 52, 72}, fitTube)
	b.turned(at.move(0, 0, .030), [][2]float64{{.0080, 0}, {.0100, .022}}, 5, [3]int{172, 42, 34}, fitTube)
	b.turned(at.move(0, 0, .052), [][2]float64{{.0060, 0}, {.0066, .010}}, 5, [3]int{206, 160, 120}, fitTube)
	b.turned(at.move(0, 0, .062), [][2]float64{{.0088, 0}, {.0076, .024}, {0, .026}}, 5, [3]int{34, 40, 54}, fitTube)
	b.pipe([]worldModelPoint{m.point(-.020, -.010, .0105), m.point(-.036, .092, .0105)}, .0085, 6, [3]int{214, 202, 170}, fitMatte)
	// The net hangs from its rail out to its belly, and from there to the wall.
	cord := [3]int{206, 184, 132}
	for _, half := range [2]struct{ v, out, long, lean float64 }{{.024, .030, .049, .165}, {-.023, .019, .055, -.578}} {
		plane := m.move(0, half.v, half.out).tip(half.lean)
		for k := range 5 {
			x := -.048 + .024*float64(k)
			for _, way := range [2]float64{-1, 1} {
				b.shape(plane, [][2]float64{{x - way*.012 - .0013, -half.long / 2}, {x - way*.012 + .0013, -half.long / 2}, {x + way*.012 + .0013, half.long / 2}, {x + way*.012 - .0013, half.long / 2}}, cord, fitMatte)
			}
		}
	}
}
