package game

import (
	"math"
	"slices"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// The kit the warship's furniture is built from (render_ship_*.go), each piece
// of it facing +x. A face made here knows its own
// size and finish (faceFit), so its material can draw the chamfer round it, the
// bolts in its corners and the paint chipped off its edges; a round part is
// lit smoothly over its few flat faces. Units are the model's own.

// The finishes, by name in ship_fittings.kageinc.
const (
	fitPaint       = iota // a painted plate: joint, chamfer, corner bolts, chips
	fitWorn               // the same, knocked about
	fitSmooth             // painted, without joint or bolts: small and round parts
	fitSunk               // the floor of a recess
	fitBrass              // a brass plate on its screws
	fitSlate              // veined stone
	fitLouvre             // slots across the plate
	fitHazard             // warning stripes
	fitGrille             // round holes
	fitKeys               // rows of keys
	fitStencil            // letters painted on what lies under them
	fitStrap              // webbing, along the face
	fitDial               // a gauge's face and needle
	fitTube               // bare metal
	fitHose               // ribbed rubber
	fitWool               // a blanket
	fitLeaf               // an oak's leaf, cut out of its face
	fitShell              // a beetle's enamel
	fitGlass              // clear glass
	fitCast               // cast metal with one bolt in its middle
	fitMatte              // wax, paper, earth: nothing to chip or shine
	fitPetal              // a cherry's petal, cut out of its face
	fitPlank              // a sawn board, its grain along the longer side
	fitBeam               // the same, nailed down at both ends
	fitLog                // bark along the face, burnt toward its far end
	fitSawn               // the end of a log
	fitStone              // rough stone
	fitCoal               // charred wood with its colour glowing in the cracks
	fitBellMetal          // the belfry's dark bronze and brass
	fitBell               // skirt and waist, in angle and height
	fitBellPaint          // timbers, nose and escapements, in painted pixels
	fitPortalPaint        // the wardens and stonework, in painting UVs
	fitPortalPool         // the current, in radii
)

// fitUnits is how many steps of a half size make a tile in a packed colour.
const fitUnits = 256

// faceFit is a face's half size and finish. The face's coordinates run from -1
// to 1 over that size. seed sets its wear apart from its neighbours'.
type faceFit struct {
	half       [2]float64
	look, seed uint8
}

func (f faceFit) scaled(k float64) faceFit {
	f.half[0], f.half[1] = f.half[0]*k, f.half[1]*k
	return f
}

// pack hides the fit in the whole part of the vertex's colour, which is the
// same all over the face: shipFitting takes it out.
func (f faceFit) pack(v *ebiten.Vertex) {
	const spare = .5 // keeps a colour of 0 or 1 clear of the next step
	size := func(half float64) float32 { return float32(2 * math.Max(1, math.Round(half*fitUnits))) }
	v.ColorR += spare + size(f.half[0])
	v.ColorG += spare + size(f.half[1])
	v.ColorB += spare + 2*float32(f.look)
	v.ColorA += spare + 2*float32(f.seed)
}

// worldFitted reports the materials that read a faceFit.
func worldFitted(material int) bool { return material == worldFitting || material == worldFoliage }

// fittingLight is the light and the glint on a fitting's surface facing along
// n, height tiles over the deck: a lamp from above, a cold fill from the other
// side, so no two sides of a box shade alike, and less of both by the deck.
func fittingLight(n, toEye worldModelPoint, height float64) (shade, spec float64) {
	lamp, fill := worldModelPoint{-.35, -.45, .82}, worldModelPoint{.867, .379, .325}
	lit := n.dot(lamp)
	shade = .17 + .065*(1+n.z) + .62*math.Max(0, lit) + .15*math.Max(0, n.dot(fill))
	shade *= .76 + .28*mathutil.SmoothStep(height/.45)
	return shade, glint(lit + n.dot(toEye.unit()))
}

// glint is the highlight of a face: toward is how far its normal leans to the
// lamp and to the eye together, up to 2.
func glint(toward float64) float64 {
	g := max(0, toward*.5)
	g *= g
	g *= g
	return g * g * g
}

// mount is a place on a model to build on: v is up and out points at whoever
// looks at it. u runs to their left, since the map's y grows southward.
type mount struct{ at, u, v, out worldModelPoint }

// facing is a mount on an upright surface that faces along the level angle.
func facing(at worldModelPoint, angle float64) mount {
	si, co := math.Sincos(angle)
	return mount{at, worldModelPoint{-si, co, 0}, worldModelPoint{0, 0, 1}, worldModelPoint{co, si, 0}}
}

// level is a mount on a flat top, its v along the level angle.
func level(at worldModelPoint, angle float64) mount {
	si, co := math.Sincos(angle)
	return mount{at, worldModelPoint{si, -co, 0}, worldModelPoint{co, si, 0}, worldModelPoint{0, 0, 1}}
}

func (m mount) point(x, y, z float64) worldModelPoint {
	return m.at.along(m.u, x).along(m.v, y).along(m.out, z)
}

func (m mount) move(x, y, z float64) mount {
	m.at = m.point(x, y, z)
	return m
}

// spin turns the mount about its out.
func (m mount) spin(angle float64) mount {
	si, co := math.Sincos(angle)
	var o worldModelPoint
	m.u, m.v = o.along(m.u, co).along(m.v, si), o.along(m.v, co).along(m.u, -si)
	return m
}

// tip leans out toward v.
func (m mount) tip(angle float64) mount {
	si, co := math.Sincos(angle)
	var o worldModelPoint
	m.v, m.out = o.along(m.v, co).along(m.out, -si), o.along(m.out, co).along(m.v, si)
	return m
}

// back is the mount on the other side of what this one stands on.
func (m mount) back() mount {
	var o worldModelPoint
	return mount{m.at, o.along(m.u, -1), m.v, o.along(m.out, -1)}
}

// side is the mount turned to look along its u, or against it: what stands on
// the edge of a block.
func (m mount) side(angle float64) mount {
	si, co := math.Sincos(angle)
	var o worldModelPoint
	out := o.along(m.u, co).along(m.v, si)
	return mount{m.at, m.out.cross(out), m.out, out}
}

// onFlat is a mount on flat i of a part turned on this one with so many sides,
// this share of the way along the course of its profile between two points.
func (m mount) onFlat(from, to [2]float64, share float64, i, sides int) mount {
	half := math.Pi / float64(sides)
	in := math.Cos(half)
	r, z := mathutil.Lerp(from[0], to[0], share)*in, mathutil.Lerp(from[1], to[1], share)
	return m.side(math.Pi+mathutil.RingAngle(i, sides)+half).move(0, z, r).tip(math.Atan2((from[0]-to[0])*in, to[1]-from[1]))
}

// around calls build at n places on a circle of this radius about the mount,
// each facing out of the circle.
func (m mount) around(n int, radius, from float64, build func(i int, at mount)) {
	for i := range n {
		at := m.side(from + mathutil.RingAngle(i, n))
		at.at = at.at.along(at.out, radius)
		build(i, at)
	}
}

// fitted adds a convex polygon with a finish. at are its corners' coordinates,
// -1 to 1 over the half size, round where the surface faces at them, if curved.
func (b *worldModelBuilder) fitted(points []worldModelPoint, at [][2]float64, round []worldModelPoint, half [2]float64, col [3]int, look int) {
	for k := 1; k+1 < len(points); k++ {
		n := len(b.triangles)
		b.triangle(points[0], points[k], points[k+1], col, worldFitting, 1)
		if len(b.triangles) == n {
			continue // no area
		}
		f := &b.triangles[n]
		f.uv = [3][2]float64{at[0], at[k], at[k+1]}
		f.fit, f.part = faceFit{half, uint8(look), uint8(b.parts * 7 % 61)}, b.parts
		if round != nil {
			f.rounded, f.round = true, [3]worldModelPoint{round[0], round[k], round[k+1]}
		}
	}
}

// bury closes the part being built with a face nobody sees (buried).
func (b *worldModelBuilder) bury(points ...worldModelPoint) {
	from := len(b.triangles)
	b.fitted(points, make([][2]float64, len(points)), nil, [2]float64{}, [3]int{}, fitSmooth)
	for i := from; i < len(b.triangles); i++ {
		b.triangles[i].buried = true
	}
}

// What a coarse build may miss of a model's outline, in tiles, and the largest
// cut or stud it leaves out: about two pixels at farModelTiles in 4K.
const (
	coarseMiss = .004
	coarseCut  = .012
)

// facets is how many of its sides a round of radius r keeps.
func (b *worldModelBuilder) facets(r float64, sides, least int) int {
	if !b.coarse || r <= 0 {
		return sides
	}
	return min(sides, max(least, int(math.Ceil(math.Pi/math.Acos(1-min(1, coarseMiss/r))))))
}

// course is the path a coarse build follows: without the points that hardly
// leave the line between their neighbours.
func (b *worldModelBuilder) course(path []worldModelPoint) []worldModelPoint {
	if !b.coarse || len(path) < 3 {
		return path
	}
	first, last := path[0], path[len(path)-1]
	way, far, at := last.minus(first).unit(), coarseMiss, 0
	for i := 1; i+1 < len(path); i++ {
		off := path[i].minus(first)
		off = off.along(way, -off.dot(way))
		if d := math.Sqrt(off.dot(off)); d > far {
			far, at = d, i
		}
	}
	if at == 0 {
		return []worldModelPoint{first, last}
	}
	return append(b.course(path[:at+1]), b.course(path[at:])[1:]...)
}

// nextPart begins another convex part (worldModelTriangle.part): the fitted
// faces that follow are one, with wear of their own.
func (b *worldModelBuilder) nextPart() { b.parts++ }

// partsTo leaves the count where the full build has it after n more parts, so
// what follows wears the same in both.
func (b *worldModelBuilder) partsTo(n int) func() {
	to := b.parts + uint16(n)
	return func() { b.parts = to }
}

// parting offers the face tree a plane through a point to split the model on,
// between things that stand apart there: two parts that share a buried face
// (worldPartJoints). Nothing of it is drawn.
func (b *worldModelBuilder) parting(at, normal worldModelPoint) {
	_, side, up := normal.axes()
	for range 2 {
		b.nextPart()
		b.bury(at.along(side, .1), at.along(up, .1), at.along(side, -.1).along(up, -.1))
	}
}

// upClose builds what only the full model shows. The parts after it are counted
// alike in both builds, so what follows wears the same.
func (b *worldModelBuilder) upClose(build func()) {
	from := len(b.triangles)
	build()
	if b.coarse {
		b.triangles = b.triangles[:from]
	}
}

// alike builds the same in both: what other parts are laid out on.
func (b *worldModelBuilder) alike(build func()) {
	coarse := b.coarse
	b.coarse = false
	build()
	b.coarse = coarse
}

// fullOr picks between the two builds.
func fullOr[T any](b *worldModelBuilder, full, coarse T) T {
	if b.coarse {
		return coarse
	}
	return full
}

// partingOn is a parting along the surface a mount stands on.
func (b *worldModelBuilder) partingOn(m mount) { b.parting(m.at, m.out) }

var fitCorners = [][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}

// flat is a four-cornered face, measured along its first two sides; round
// is as fitted's.
func (b *worldModelBuilder) flat(p, round []worldModelPoint, col [3]int, look int) {
	b.fitted(p, fitCorners, round, [2]float64{pointGap(p[0], p[1]) / 2, pointGap(p[1], p[2]) / 2}, col, look)
}

// plate is a flat face w by h about the mount.
func (b *worldModelBuilder) plate(m mount, w, h float64, col [3]int, look int) {
	b.nextPart()
	x, y := w/2, h/2
	b.fitted([]worldModelPoint{m.point(-x, -y, 0), m.point(x, -y, 0), m.point(x, y, 0), m.point(-x, y, 0)}, fitCorners, nil, [2]float64{x, y}, col, look)
}

// shape is a flat convex face with these corners about the mount.
func (b *worldModelBuilder) shape(m mount, corners [][2]float64, col [3]int, look int) {
	b.nextPart()
	half, at := outlineFit(corners)
	b.fitted(m.outline(corners, 0), at, nil, half, col, look)
}

// outlineFit is the half size of a flat face with these corners, and their
// coordinates over it.
func outlineFit(corners [][2]float64) (half [2]float64, at [][2]float64) {
	for _, c := range corners {
		half[0], half[1] = max(half[0], math.Abs(c[0])), max(half[1], math.Abs(c[1]))
	}
	at = make([][2]float64, len(corners))
	for i, c := range corners {
		at[i] = [2]float64{c[0] / half[0], c[1] / half[1]}
	}
	return half, at
}

// evenStrip is where the i-th of n even strips of a face begins and ends, its
// coordinate running from -1 to 1.
func evenStrip(i, n int) (from, to float64) {
	return 2*float64(i)/float64(n) - 1, 2*float64(i+1)/float64(n) - 1
}

// outline are these corners z off the mount.
func (m mount) outline(corners [][2]float64, z float64) []worldModelPoint {
	points := make([]worldModelPoint, len(corners))
	for i, c := range corners {
		points[i] = m.point(c[0], c[1], z)
	}
	return points
}

// plateCut is how a cutPlate stands: thick off its mount, the edge of its front
// cut by bevel. The last against sides of its outline lie on something, and so
// does its back unless it is open.
type plateCut struct {
	thick, bevel float64
	against      int
	open         bool
}

// cutPlate is a flat piece cut to a convex outline, its sides and back in a
// finish of their own.
func (b *worldModelBuilder) cutPlate(m mount, corners [][2]float64, cut plateCut, col [3]int, look, edge int) {
	bevel, n := cut.bevel, len(corners)
	if b.coarse && bevel <= coarseCut {
		bevel = 0
	}
	// inward is the way into the outline from its side i.
	inward := func(i int) (x, y float64) {
		p, q := corners[(i+n)%n], corners[(i+1)%n]
		l := math.Hypot(q[0]-p[0], q[1]-p[1])
		return (p[1] - q[1]) / l, (q[0] - p[0]) / l
	}
	front := make([][2]float64, n)
	for i, c := range corners {
		x0, y0 := inward(i - 1)
		x1, y1 := inward(i)
		k := bevel / (1 + x0*x1 + y0*y1)
		front[i] = [2]float64{c[0] + k*(x0+x1), c[1] + k*(y0+y1)}
	}
	foot, brow, face := m.outline(corners, 0), m.outline(corners, cut.thick-bevel), m.outline(front, cut.thick)
	b.nextPart()
	half, at := outlineFit(front)
	b.fitted(face, at, nil, half, col, look)
	for i := range n {
		j := (i + 1) % n
		side := []worldModelPoint{foot[i], foot[j], brow[j], brow[i]}
		if i >= n-cut.against {
			b.bury(side...)
			continue
		}
		b.flat(side, nil, col, edge)
		if bevel > 0 {
			x, y := inward(i)
			out := worldModelPoint{}.along(m.u, -x).along(m.v, -y)
			b.flat([]worldModelPoint{brow[i], brow[j], face[j], face[i]}, []worldModelPoint{out, out, m.out, m.out}, col, fitSmooth)
		}
	}
	if !cut.open {
		b.bury(reversed(foot)...)
		return
	}
	half, at = outlineFit(corners)
	slices.Reverse(at)
	b.fitted(reversed(foot), at, nil, half, col, edge)
}

// block is a box w by h standing d out of the mount, every edge but those on
// the mount cut by bevel. Its cuts are lit as a rounding between their faces.
func (b *worldModelBuilder) block(m mount, w, h, d, bevel float64, col [3]int, look int) {
	b.taper(m, w, h, w, h, d, bevel, false, col, look)
}

// brick is a block that hangs free: its near end is cut and closed too.
func (b *worldModelBuilder) brick(m mount, w, h, d, bevel float64, col [3]int, look int) {
	b.taper(m, w, h, w, h, d, bevel, true, col, look)
}

// edgeLook is the finish of a block's sides under a front with this one.
func edgeLook(look int) int {
	switch look {
	case fitStencil, fitDial, fitKeys, fitGrille, fitLouvre, fitSunk:
		return fitSmooth
	}
	return look
}

// taper is a block, or a brick if closed, whose far end is w1 by h1 instead.
func (b *worldModelBuilder) taper(m mount, w, h, w1, h1, d, bevel float64, closed bool, col [3]int, look int) {
	bevel = min(bevel, .45*min(w, h, w1, h1), .9*d)
	if b.coarse && bevel <= coarseCut {
		b.wedge(m, w, h, w1, h1, d, closed, col, look, edgeLook(look))
		return
	}
	// The outline at the mount, where the front's cut begins, and the front.
	ring := func(w, h, cut, z float64) (p [8]worldModelPoint) {
		x, y := w/2, h/2
		for i, c := range [8][2]float64{{-x + cut, -y}, {x - cut, -y}, {x, -y + cut}, {x, y - cut}, {x - cut, y}, {-x + cut, y}, {-x, y - cut}, {-x, -y + cut}} {
			p[i] = m.point(c[0], c[1], z)
		}
		return p
	}
	k := (d - bevel) / d
	near := 0.
	if closed {
		near = bevel
	}
	foot, brow := ring(w+(w1-w)*near/d, h+(h1-h)*near/d, bevel, near), ring(w+(w1-w)*k, h+(h1-h)*k, bevel, d-bevel)
	x, y := w1/2-bevel, h1/2-bevel
	front := [4]worldModelPoint{m.point(-x, -y, d), m.point(x, -y, d), m.point(x, y, d), m.point(-x, y, d)}
	b.nextPart()
	b.fitted(front[:], fitCorners, nil, [2]float64{x, y}, col, look)
	edge := edgeLook(look)
	outs := [4]worldModelPoint{}
	for i := range 4 {
		p := []worldModelPoint{foot[2*i], foot[2*i+1], brow[2*i+1], brow[2*i]}
		outs[i] = worldTriangleNormal(p[0], p[1], p[2]).unit()
		b.flat(p, nil, col, edge)
	}
	for i := range 4 {
		j := (i + 1) % 4
		a, c := brow[2*i], brow[2*i+1]
		b.flat([]worldModelPoint{a, c, front[j], front[i]}, []worldModelPoint{outs[i], outs[i], m.out, m.out}, col, fitSmooth)
		// The upright cut between this side and the next, and the corner over it.
		e := brow[2*j]
		b.flat([]worldModelPoint{foot[2*i+1], foot[2*j], e, c}, []worldModelPoint{outs[i], outs[j], outs[j], outs[i]}, col, fitSmooth)
		b.fitted([]worldModelPoint{c, e, front[j]}, [][2]float64{{-1, -1}, {1, -1}, {0, 1}}, []worldModelPoint{outs[i], outs[j], m.out}, [2]float64{bevel, bevel}, col, fitSmooth)
	}
	if !closed {
		b.bury(foot[7], foot[6], foot[5], foot[4], foot[3], foot[2], foot[1], foot[0])
		return
	}
	x, y = w/2-bevel, h/2-bevel
	back, in := [4]worldModelPoint{m.point(-x, -y, 0), m.point(x, -y, 0), m.point(x, y, 0), m.point(-x, y, 0)}, worldModelPoint{}.along(m.out, -1)
	b.fitted([]worldModelPoint{back[1], back[0], back[3], back[2]}, fitCorners, nil, [2]float64{x, y}, col, look)
	for i := range 4 {
		j := (i + 1) % 4
		b.flat([]worldModelPoint{foot[2*i+1], foot[2*i], back[i], back[j]}, []worldModelPoint{outs[i], outs[i], in, in}, col, fitSmooth)
		b.fitted([]worldModelPoint{foot[2*j], foot[2*i+1], back[j]}, [][2]float64{{-1, -1}, {1, -1}, {0, 1}}, []worldModelPoint{outs[j], outs[i], in}, [2]float64{bevel, bevel}, col, fitSmooth)
	}
}

// pad is a thin raised plate w by h, d off the mount, its sides sloping in by
// slope: a rail, a rib, a guard. It costs a third of a block.
func (b *worldModelBuilder) pad(m mount, w, h, d, slope float64, col [3]int, look int) {
	slope = min(slope, .4*w, .4*h)
	if b.coarse && d <= coarseCut { // its sides are too low to see
		b.plate(m.move(0, 0, d), w, h, col, look)
		return
	}
	b.wedge(m, w, h, w-2*slope, h-2*slope, d, false, col, look, fitSmooth)
}

// wedge is a taper without cuts, its sides in a finish of their own.
func (b *worldModelBuilder) wedge(m mount, w, h, w1, h1, d float64, closed bool, col [3]int, look, edge int) {
	b.nextPart()
	corners := func(x, y, z float64) [4]worldModelPoint {
		return [4]worldModelPoint{m.point(-x, -y, z), m.point(x, -y, z), m.point(x, y, z), m.point(-x, y, z)}
	}
	foot, face := corners(w/2, h/2, 0), corners(w1/2, h1/2, d)
	b.fitted(face[:], fitCorners, nil, [2]float64{w1 / 2, h1 / 2}, col, look)
	for i := range 4 {
		j := (i + 1) % 4
		b.fitted([]worldModelPoint{foot[i], foot[j], face[j], face[i]}, fitCorners, nil, [2]float64{pointGap(foot[i], foot[j]) / 2, d / 2}, col, edge)
	}
	if closed {
		b.fitted([]worldModelPoint{foot[1], foot[0], foot[3], foot[2]}, fitCorners, nil, [2]float64{w / 2, h / 2}, col, look)
		return
	}
	b.bury(foot[3], foot[2], foot[1], foot[0])
}

// castings are the corner irons of a box half by deep about the mount and high
// over it: plates round each upright edge, foot and head, and over its top if it
// is shut.
func (b *worldModelBuilder) castings(m mount, half, deep, high, size, lift float64, shut bool, col [3]int) {
	slope := .5 * lift
	for _, sx := range [2]float64{-1, 1} {
		for _, sy := range [2]float64{-1, 1} {
			for _, z := range [2]float64{size / 2, high - size/2} {
				over := m.side(sy*math.Pi/2).move(-sy*sx*(half-(size-lift)/2), z, deep)
				if b.coarse {
					b.pad(over, size+lift, size, lift, slope, col, fitCast)
				} else { // it stands over the edge, and there its back shows
					b.wedge(over, size+lift, size, size+lift-2*slope, size-2*slope, lift, true, col, fitCast, fitSmooth)
				}
				b.pad(m.side((1-sx)*math.Pi/2).move(sx*sy*(deep-size/2), z, half), size, size, lift, slope, col, fitCast)
			}
			if shut {
				b.pad(m.move(sx*(half-(size-lift)/2), sy*(deep-(size-lift)/2), high), size+lift, size+lift, lift, slope, col, fitCast)
			}
		}
	}
}

// contactShadow is the shade on the ground round what stands about x, y, as far
// as rx and ry.
func (b *worldModelBuilder) contactShadow(x, y, rx, ry, alpha float64) {
	from := len(b.triangles)
	b.quad(worldModelPoint{x - rx, y - ry, 0}, worldModelPoint{x + rx, y - ry, 0}, worldModelPoint{x + rx, y + ry, 0}, worldModelPoint{x - rx, y + ry, 0}, trapDark, worldShadow, alpha)
	for i := from; i < len(b.triangles); i++ {
		for j, p := range b.triangles[i].points {
			b.triangles[i].uv[j] = [2]float64{(p.x - x) / rx, (p.y - y) / ry}
		}
	}
}

func pointGap(a, b worldModelPoint) float64 {
	d := b.minus(a)
	return math.Sqrt(d.dot(d))
}

// turnedCrease is the cosine of the least bend of a profile left sharp.
const turnedCrease = .80

// turned revolves a profile of (radius, height) points about the mount's out,
// lit as the round it stands for. Bends gentler than a crease are smoothed.
func (b *worldModelBuilder) turned(m mount, profile [][2]float64, sides int, col [3]int, look int) {
	widest := 0.
	for _, p := range profile {
		widest = max(widest, p[0])
	}
	sides = b.facets(widest, sides, 4)
	n := len(profile) - 1
	slope := make([][2]float64, n) // each course's direction: out and up
	for i := range n {
		dr, dz := profile[i+1][0]-profile[i][0], profile[i+1][1]-profile[i][1]
		l := math.Hypot(dr, dz)
		slope[i] = [2]float64{dz / l, -dr / l}
	}
	// at blends course i's direction with its neighbour k's where they meet.
	at := func(i, k int) [2]float64 {
		if k < 0 || k >= n || slope[i][0]*slope[k][0]+slope[i][1]*slope[k][1] < turnedCrease {
			return slope[i]
		}
		x, z := slope[i][0]+slope[k][0], slope[i][1]+slope[k][1]
		l := math.Hypot(x, z)
		return [2]float64{x / l, z / l}
	}
	// lid closes a part at a height, facing up or down.
	lid := func(r, z float64, up bool) {
		if r == 0 {
			return
		}
		points := make([]worldModelPoint, sides)
		for s := range points {
			si, co := math.Sincos(math.Pi + mathutil.RingAngle(s, sides))
			points[s] = m.point(r*co, r*si, z)
		}
		if !up {
			slices.Reverse(points)
		}
		b.bury(points...)
	}
	for i := range n {
		// A run of the profile that bulges is one part; a hollow begins the next.
		if i == 0 || profileHollow(profile, i) {
			if i > 0 {
				lid(profile[i][0], profile[i][1], true)
			}
			b.nextPart()
			lid(profile[i][0], profile[i][1], false)
		}
		r0, z0, r1, z1 := profile[i][0], profile[i][1], profile[i+1][0], profile[i+1][1]
		low, high := at(i, i-1), at(i, i+1)
		half := [2]float64{math.Pi * (r0 + r1) / 2, math.Hypot(r1-r0, z1-z0) / 2}
		if r := max(r0, r1); z0 == z1 && min(r0, r1) == 0 {
			// A flat end is one face, its coordinates across it.
			points, flat := make([]worldModelPoint, sides), make([][2]float64, sides)
			for s := range sides {
				k := s
				if r0 == 0 { // it faces back
					k = sides - 1 - s
				}
				si, co := math.Sincos(math.Pi + mathutil.RingAngle(k, sides))
				points[s], flat[s] = m.point(r*co, r*si, z0), [2]float64{co, si}
			}
			b.fitted(points, flat, nil, [2]float64{r, r}, col, look)
			continue
		}
		for s := range sides {
			// The seam lies at the back of a mount that faces its viewer.
			a0, a1 := math.Pi+mathutil.RingAngle(s, sides), math.Pi+mathutil.RingAngle((s+1)%sides, sides)
			s0, c0 := math.Sincos(a0)
			s1, c1 := math.Sincos(a1)
			u0, u1 := evenStrip(s, sides)
			var o worldModelPoint
			out := func(co, si float64, d [2]float64) worldModelPoint {
				return o.along(m.u, co*d[0]).along(m.v, si*d[0]).along(m.out, d[1])
			}
			points := []worldModelPoint{m.point(r0*c0, r0*s0, z0), m.point(r0*c1, r0*s1, z0), m.point(r1*c1, r1*s1, z1), m.point(r1*c0, r1*s0, z1)}
			round := []worldModelPoint{out(c0, s0, low), out(c1, s1, low), out(c1, s1, high), out(c0, s0, high)}
			uv := [][2]float64{{u0, -1}, {u1, -1}, {u1, 1}, {u0, 1}}
			switch {
			case r0 == 0:
				b.fitted(points[1:], uv[1:], round[1:], half, col, look)
			case r1 == 0:
				b.fitted(points[:3], uv[:3], round[:3], half, col, look)
			default:
				b.fitted(points, uv, round, half, col, look)
			}
		}
	}
	lid(profile[n][0], profile[n][1], true)
}

// profileHollow is whether a profile bends back out at its point i.
func profileHollow(profile [][2]float64, i int) bool {
	r0, z0 := profile[i][0]-profile[i-1][0], profile[i][1]-profile[i-1][1]
	r1, z1 := profile[i+1][0]-profile[i][0], profile[i+1][1]-profile[i][1]
	return r0*z1-z0*r1 < -1e-9*math.Hypot(r0, z0)*math.Hypot(r1, z1)
}

// turnedOr is turned, by the plain profile in a coarse build. That one has no
// more parts than the full one, and ends on the same.
func (b *worldModelBuilder) turnedOr(m mount, profile, plain [][2]float64, sides int, col [3]int, look int) {
	if b.coarse {
		hollows := func(profile [][2]float64) (n uint16) {
			for i := 1; i+1 < len(profile); i++ {
				if profileHollow(profile, i) {
					n++
				}
			}
			return n
		}
		b.parts += hollows(profile) - hollows(plain)
		profile = plain
	}
	b.turned(m, profile, sides, col, look)
}

// drum is a closed round, r wide and h high on the mount, its rim cut by bevel.
func (b *worldModelBuilder) drum(m mount, r, h, bevel float64, sides int, col [3]int, look int) {
	b.turned(m, [][2]float64{{r, 0}, {r, h - bevel}, {r - bevel, h}, {0, h}}, sides, col, look)
}

// dome is a ball's cap on the mount, r wide and h high.
func (b *worldModelBuilder) dome(m mount, r, h float64, rings, sides int, col [3]int, look int) {
	profile := make([][2]float64, rings+1)
	for i := range profile {
		s, c := math.Sincos(float64(i) / float64(rings) * math.Pi / 2)
		profile[i] = [2]float64{r * c, h * s}
	}
	profile[rings][0] = 0
	b.turned(m, profile, sides, col, look)
}

// nut is a hexagon r across its flats' middle and h high.
func (b *worldModelBuilder) nut(m mount, r, h float64, col [3]int) {
	b.nextPart()
	if b.coarse && r <= coarseCut {
		return
	}
	var foot, head [6]worldModelPoint
	at := make([][2]float64, 6)
	for i := range 6 {
		s, c := math.Sincos(mathutil.RingAngle(i, 6))
		foot[i], head[i] = m.point(r*c, r*s, 0), m.point(.88*r*c, .88*r*s, h)
		at[i] = [2]float64{c, s}
	}
	for i := range 6 {
		j := (i + 1) % 6
		b.fitted([]worldModelPoint{foot[i], foot[j], head[j], head[i]}, fitCorners, nil, [2]float64{r / 2, h / 2}, col, fitTube)
	}
	b.fitted(head[:], at, nil, [2]float64{r, r}, col, fitTube)
}

// pipe sweeps a round of radius r along path, lit as a round.
func (b *worldModelBuilder) pipe(path []worldModelPoint, r float64, sides int, col [3]int, look int) {
	b.sweep(path, func(float64) float64 { return r }, sides, col, look, false)
}

// rod is a straight pipe that runs from part to part: its ends are not drawn.
func (b *worldModelBuilder) rod(from, to worldModelPoint, r float64, sides int, col [3]int, look int) {
	way, side, up := to.minus(from).axes()
	b.turned(mount{from, side, up, way}, [][2]float64{{r, 0}, {r, pointGap(from, to)}}, sides, col, look)
}

// hoop is a pipe closed in a ring of this radius about the mount.
func (b *worldModelBuilder) hoop(m mount, radius, r float64, steps, sides int, col [3]int, look int) {
	path := make([]worldModelPoint, steps)
	for i := range path {
		s, c := math.Sincos(mathutil.RingAngle(i, steps))
		path[i] = m.point(radius*c, radius*s, 0)
	}
	b.sweep(path, func(float64) float64 { return r }, sides, col, look, true)
}

// sweep is a pipe whose radius follows the share of the path gone by. A closed
// one runs from its last point into its first; an open one is capped.
func (b *worldModelBuilder) sweep(path []worldModelPoint, radius func(t float64) float64, sides int, col [3]int, look int, closed bool) {
	if !closed {
		defer b.partsTo(len(path) - 1)()
		path = b.course(path)
	}
	sides = b.facets(max(radius(0), radius(.5), radius(1)), sides, 3)
	n := len(path)
	gone := make([]float64, n+1)
	for i := range n {
		gone[i+1] = gone[i] + pointGap(path[i], path[(i+1)%n])
	}
	length := gone[n-1]
	if closed {
		length = gone[n]
	}
	way := func(i int) worldModelPoint { return path[(i+1+n)%n].minus(path[(i+n)%n]).unit() }
	rings, outs := make([][]worldModelPoint, n), make([][]worldModelPoint, n)
	_, side, _ := way(0).axes()
	if closed {
		// A flat ring keeps one axis across its plane.
		side = way(0).cross(way(n / 3)).unit()
	}
	for i := range n {
		before, after := way(i-1), way(i)
		if !closed && i == 0 {
			before = after
		}
		if !closed && i == n-1 {
			after = before
		}
		// Carry the frame round the bend, and cut the joint on its mitre.
		var o worldModelPoint
		mid := o.along(before, 1).along(after, 1).unit()
		across := side.swung(before, mid)
		third := mid.cross(across)
		stretch := 1 / math.Max(.5, mid.dot(after))
		bend := after.minus(before)
		r := radius(gone[i] / length)
		rings[i], outs[i] = make([]worldModelPoint, sides), make([]worldModelPoint, sides)
		for s := range sides {
			si, co := math.Sincos(mathutil.RingAngle(s, sides))
			d := o.along(across, co).along(third, si)
			reach := d
			if bend.dot(bend) > 1e-12 {
				in := bend.unit()
				in = in.along(mid, -in.dot(mid))
				if in.dot(in) > 1e-12 {
					in = in.unit()
					reach = d.along(in, d.dot(in)*(stretch-1))
				}
			}
			rings[i][s], outs[i][s] = path[i].along(reach, r), d
		}
		side = side.swung(before, after)
	}
	courses := n - 1
	if closed {
		courses = n
	}
	for i := range courses {
		b.nextPart()
		j := (i + 1) % n
		if closed || i > 0 {
			b.bury(reversed(rings[i])...)
		}
		if closed || i+1 < courses {
			b.bury(rings[j]...)
		}
		half := [2]float64{length / 2, math.Pi * radius(gone[i]/length)}
		u0, u1 := 2*gone[i]/length-1, 2*gone[i+1]/length-1
		for s := range sides {
			t := (s + 1) % sides
			v0, v1 := evenStrip(s, sides)
			b.fitted([]worldModelPoint{rings[i][s], rings[i][t], rings[j][t], rings[j][s]},
				[][2]float64{{u0, v0}, {u0, v1}, {u1, v1}, {u1, v0}},
				[]worldModelPoint{outs[i][s], outs[i][t], outs[j][t], outs[j][s]}, half, col, look)
		}
	}
	if closed {
		return
	}
	for _, end := range [2]int{0, n - 1} {
		points, at := make([]worldModelPoint, sides), make([][2]float64, sides)
		for s := range sides {
			k := s
			if end == 0 {
				k = sides - 1 - s
			}
			si, co := math.Sincos(mathutil.RingAngle(k, sides))
			points[s], at[s] = rings[end][k], [2]float64{co, si}
		}
		r := radius(gone[end] / length)
		if r > 0 {
			b.fitted(points, at, nil, [2]float64{r, r}, col, fitSmooth)
		}
	}
}

// swung turns v as the shortest turn from direction a to direction b does.
func (v worldModelPoint) swung(a, b worldModelPoint) worldModelPoint {
	sum := a.along(b, 1)
	return v.along(sum, -sum.dot(v)/(1+a.dot(b))).along(b, 2*a.dot(v))
}

func reversed(points []worldModelPoint) []worldModelPoint {
	points = slices.Clone(points)
	slices.Reverse(points)
	return points
}

// bent rounds the corners of a path: each is cut off cut short of it and
// replaced by steps chords of the curve between.
func bent(path []worldModelPoint, cut float64, steps int) []worldModelPoint {
	out := []worldModelPoint{path[0]}
	for i := 1; i+1 < len(path); i++ {
		p := path[i]
		before, after := path[i-1].minus(p), path[i+1].minus(p)
		c := min(cut, .49*math.Sqrt(before.dot(before)), .49*math.Sqrt(after.dot(after)))
		from, to := p.along(before.unit(), c), p.along(after.unit(), c)
		for k := range steps + 1 {
			t := float64(k) / float64(steps)
			q := from.along(p.minus(from), t)
			out = append(out, q.along(p.along(to.minus(p), t).minus(q), t))
		}
	}
	return append(out, path[len(path)-1])
}

// slack is a cable hanging from a to b, drop below the straight line at its middle.
func slack(a, b worldModelPoint, drop float64, steps int) []worldModelPoint {
	path := make([]worldModelPoint, steps+1)
	for i := range path {
		t := float64(i) / float64(steps)
		path[i] = a.along(b.minus(a), t)
		path[i].z -= 4 * drop * t * (1 - t)
	}
	return path
}

// skin is a curved sheet n by k faces, at taking both shares of it from 0 to 1.
// Seen from outside, s runs as a mount's u does and t as its v.
func (b *worldModelBuilder) skin(n, k int, at func(s, t float64) worldModelPoint, col [3]int, look int) {
	b.nextPart()
	const h = 1e-4
	points, outs := make([]worldModelPoint, (n+1)*(k+1)), make([]worldModelPoint, (n+1)*(k+1))
	for j := range k + 1 {
		for i := range n + 1 {
			s, t := float64(i)/float64(n), float64(j)/float64(k)
			points[j*(n+1)+i] = at(s, t)
			// Where the sheet closes to a point, its direction is read beside it.
			for _, in := range [...]float64{0, .01, .03} {
				q, r := s+(.5-s)*in, t+(.5-t)*in
				d := at(q+h, r).minus(at(q-h, r)).cross(at(q, r+h).minus(at(q, r-h)))
				if d.dot(d) > 1e-24 {
					outs[j*(n+1)+i] = d.unit()
					break
				}
			}
		}
	}
	middle := func(run func(t float64) worldModelPoint) float64 {
		long := 0.
		for i := range 8 {
			long += pointGap(run(float64(i)/8), run(float64(i+1)/8))
		}
		return long / 2
	}
	half := [2]float64{middle(func(t float64) worldModelPoint { return at(t, .5) }), middle(func(t float64) worldModelPoint { return at(.5, t) })}
	for j := range k {
		for i := range n {
			c := [4]int{j*(n+1) + i, j*(n+1) + i + 1, (j+1)*(n+1) + i + 1, (j+1)*(n+1) + i}
			u0, u1 := evenStrip(i, n)
			v0, v1 := evenStrip(j, k)
			b.fitted([]worldModelPoint{points[c[0]], points[c[1]], points[c[2]], points[c[3]]},
				[][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}},
				[]worldModelPoint{outs[c[0]], outs[c[1]], outs[c[2]], outs[c[3]]}, half, col, look)
		}
	}
}

// belt lays a flat band along path, across to either side and thick over it,
// turned outward from the middle the path goes round.
func (b *worldModelBuilder) belt(path []worldModelPoint, across worldModelPoint, thick float64, col [3]int, look int) {
	half := math.Sqrt(across.dot(across))
	defer b.partsTo(len(path) - 1)()
	path = b.course(path)
	n := len(path)
	outs := make([]worldModelPoint, n)
	for i := range path {
		way := path[min(i+1, n-1)].minus(path[max(i-1, 0)])
		outs[i] = way.cross(across).unit()
	}
	for i := range n - 1 {
		b.nextPart()
		p, q := path[i].along(outs[i], thick), path[i+1].along(outs[i+1], thick)
		size := [2]float64{pointGap(p, q) / 2, half}
		b.fitted([]worldModelPoint{p.along(across, 1), q.along(across, 1), q.along(across, -1), p.along(across, -1)}, fitCorners, []worldModelPoint{outs[i], outs[i+1], outs[i+1], outs[i]}, size, col, look)
		for _, side := range [2]float64{-1, 1} {
			e := [4]worldModelPoint{path[i].along(across, side), path[i+1].along(across, side), q.along(across, side), p.along(across, side)}
			if side < 0 {
				e = [4]worldModelPoint{e[1], e[0], e[3], e[2]}
			}
			b.fitted(e[:], fitCorners, nil, [2]float64{size[0], thick / 2}, shadeRGB(col, .7), fitSmooth)
		}
	}
}

// handle is a bar bent out of a surface at both ends, w long, standing d off.
func (b *worldModelBuilder) handle(m mount, w, d, r float64, col [3]int, look int) {
	b.pipe(bent([]worldModelPoint{m.point(-w/2, 0, 0), m.point(-w/2, 0, d), m.point(w/2, 0, d), m.point(w/2, 0, 0)}, .8*d, 1), r, 6, col, look)
}

// dish is a well let into a surface: its floor in shade inside a raised rim.
func (b *worldModelBuilder) dish(m mount, w, h, rim, lift float64, col [3]int) {
	b.plate(m.move(0, 0, .0015), w, h, shadeRGB(col, .55), fitSunk)
	for _, s := range [2]float64{-1, 1} {
		b.pad(m.move(0, s*(h+rim)/2, 0), w+2*rim, rim, lift, .4*rim, col, fitSmooth)
		b.pad(m.move(s*(w+rim)/2, 0, 0), rim, h, lift, .4*rim, col, fitSmooth)
	}
}

// latch is a toggle clasp across a seam that runs level through the mount.
func (b *worldModelBuilder) latch(m mount, w, h float64) {
	col := shipBrass
	b.pad(m.move(0, -.22*h, 0), w, .56*h, .12*w, .07*w, col, fitBrass)
	b.pad(m.move(0, .36*h, 0), .8*w, .26*h, .12*w, .07*w, col, fitBrass)
	b.taper(m.move(0, -.05*h, .12*w), .40*w, .60*h, .32*w, .54*h, .16*w, .05*w, false, shadeRGB(col, 1.15), fitTube)
	b.upClose(func() { // its bail
		b.pipe([]worldModelPoint{m.point(-.30*w, -.02*h, .18*w), m.point(-.30*w, .38*h, .18*w), m.point(.30*w, .38*h, .18*w), m.point(.30*w, -.02*h, .18*w)}, .055*w, 4, shadeRGB(col, .8), fitTube)
	})
}

// gauge is a dial of radius r under a brass bezel, from afar a disc in a ring.
func (b *worldModelBuilder) gauge(m mount, r float64) {
	if b.coarse {
		b.shape(m.move(0, 0, .44*r), ringCorners(1.15*r, 8), shipBrass, fitTube)
		b.shape(m.move(0, 0, .46*r), ringCorners(r, 8), shipDial, fitDial)
		return
	}
	b.turned(m, [][2]float64{{1.25 * r, 0}, {1.25 * r, .28 * r}, {1.05 * r, .44 * r}, {0, .44 * r}}, 12, shipBrass, fitTube)
	b.shape(m.move(0, 0, .46*r), ringCorners(r, 12), shipDial, fitDial)
}

// ringCorners are the corners of a flat round.
func ringCorners(r float64, sides int) [][2]float64 {
	corners := make([][2]float64, sides)
	for i := range corners {
		s, c := math.Sincos(mathutil.RingAngle(i, sides))
		corners[i] = [2]float64{r * c, r * s}
	}
	return corners
}

// The colours the ship's things share.
var (
	shipBrass   = [3]int{158, 112, 52} // hinges, plates, bezels, pipes
	shipCopper  = [3]int{186, 106, 58}
	shipNickel  = [3]int{206, 200, 184} // toggles and small bright rods
	shipRubber  = [3]int{40, 44, 50}
	shipWood    = [3]int{150, 112, 70}
	shipHazard  = [3]int{206, 146, 44} // the yellow of its warnings
	shipLetters = [3]int{196, 204, 204}
	shipInk     = [3]int{40, 30, 22} // letters cut in brass
	shipDial    = [3]int{214, 206, 178}
	shipAmber   = [3]int{255, 176, 64} // its small lamps
)

// levels gives the faces from this one on the height of their corners for a
// second coordinate: a hologram's level lines run round it.
func (b *worldModelBuilder) levels(from int) {
	for i := range b.triangles[from:] {
		f := &b.triangles[from+i]
		for k, p := range f.points {
			f.uv[k] = [2]float64{p.x + p.y, p.z}
		}
	}
}

// coreFaceUV are a four-cornered face's coordinates about its own middle, as
// the lamp and coil materials read them.
var coreFaceUV = [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}

// lampPane is a flat lit pane facing along u x v, which are half its sides.
func (b *worldModelBuilder) lampPane(mid, u, v worldModelPoint, col [3]int) {
	at := func(s, t float64) worldModelPoint {
		return mid.along(u, s).along(v, t)
	}
	b.surfaceQuad([4]worldModelPoint{at(-1, -1), at(1, -1), at(1, 1), at(-1, 1)}, coreFaceUV, col, worldLamp)
}

// coilFacets is how many sides a column of live coil has.
const coilFacets = 10

// chartStep parts the coordinates of a desk's charts and of a wall's monitors; ship_materials.kageinc
// has the same.
const chartStep = 4

// screenPane is a lit chart facing along u x v, half its foot and half its
// height; n tells a desk's charts, or a wall's monitors, apart.
func (b *worldModelBuilder) screenPane(mid, u, v worldModelPoint, col [3]int, mat, n int) {
	uv := coreFaceUV
	var p [4]worldModelPoint
	for i, c := range uv {
		p[i] = mid.along(u, c[0]).along(v, c[1])
		uv[i][0] += chartStep * float64(n)
	}
	b.surfaceQuad(p, uv, col, mat)
}

// clamp is a cast saddle over a pipe of radius r that runs along the mount's u,
// its axis lift off the surface. The pipe stops at either side of it.
func (b *worldModelBuilder) clamp(m mount, r, lift float64, col [3]int) {
	b.taper(m, clampWide*r, 4.2*r, clampWide*r, 2.3*r, lift+1.35*r, .3*r, false, col, fitCast)
}

// clampWide is a clamp's width in the radii of its pipe.
const clampWide = 2.4

// conduit is a pipe of radius r laid through path, lift off the surface that
// faces out, held by a clamp at least once in every on each leg that long.
func (b *worldModelBuilder) conduit(out worldModelPoint, path []worldModelPoint, r, lift, every float64, sides int, col, clamp [3]int, look int) {
	run := []worldModelPoint{path[0]}
	lay := func() { b.pipe(bent(run, 2.5*r, 2), r, sides, col, look) }
	for i := range len(path) - 1 {
		leg := path[i+1].minus(path[i])
		u, n := leg.unit(), int(math.Sqrt(leg.dot(leg))/every)
		for k := range n {
			at := path[i].along(leg, (float64(k)+.5)/float64(n))
			run = append(run, at.along(u, -clampWide*r/2))
			lay()
			b.clamp(mount{at.along(out, -lift), u, out.cross(u), out}, r, lift, clamp)
			run = []worldModelPoint{at.along(u, clampWide*r/2)}
		}
		run = append(run, path[i+1])
	}
	lay()
}

// caged is a bulkhead lamp w by h: a lit lens in a collar behind two bars.
func (b *worldModelBuilder) caged(m mount, w, h float64, steel, lamp [3]int, socket int) {
	b.block(m, 1.35*w, 1.2*h, .16*w, .05*w, steel, fitSmooth)
	from := len(b.triangles)
	b.lens(m.point(0, 0, .17*w), worldModelPoint{}.along(m.u, .5*w), worldModelPoint{}.along(m.v, .5*h), .30*w, b.facets(h/2, 12, 6), lamp)
	if socket >= 0 {
		b.socketFaces(from, socket, .14)
	}
	r := .055 * w
	for _, x := range [2]float64{-.2, .2} {
		b.pipe([]worldModelPoint{m.point(x*w, -.56*h, .16*w), m.point(x*w, -.40*h, .55*w), m.point(x*w, .40*h, .55*w), m.point(x*w, .56*h, .16*w)}, r, 5, shadeRGB(steel, .8), fitTube)
	}
	b.pipe([]worldModelPoint{m.point(-.62*w, 0, .16*w), m.point(-.45*w, 0, .60*w+r), m.point(.45*w, 0, .60*w+r), m.point(.62*w, 0, .16*w)}, r, 5, shadeRGB(steel, .8), fitTube)
}

// switchPlate is a brass plate w by h with toggles over a row of buttons, or
// with one of the two across its middle. From afar the buttons are flat.
func (b *worldModelBuilder) switchPlate(m mount, w, h float64, toggles, buttons int) {
	b.pad(m, w, h, .006, .003, shipBrass, fitBrass)
	m = m.move(0, 0, .006)
	// place is the i-th of n in a row this high up the plate.
	place := func(i, n int, high float64) mount {
		if toggles == 0 || buttons == 0 {
			high = 0
		}
		return m.move(((float64(i)+.5)/float64(n)-.5)*.8*w, high*h, 0)
	}
	b.upClose(func() {
		for i := range toggles {
			at := place(i, toggles, .18)
			b.nut(at, .010, .005, shipBrass)
			b.pipe([]worldModelPoint{at.point(0, 0, .005), at.point(0, .010-.020*float64(i%2), .026)}, .0032, 5, shipNickel, fitTube)
		}
	})
	const r, lift = .0085, .007
	for i := range buttons {
		at, tone := place(i, buttons, -.25), [3][3]int{{176, 44, 34}, {208, 200, 176}, {40, 46, 54}}[i%3]
		if b.coarse {
			b.shape(at.move(0, 0, lift), ringCorners(r, 6), tone, fitSmooth)
			continue
		}
		b.drum(at, r, lift, .002, 7, tone, fitSmooth)
	}
}

// bolts is a ring of n bolt heads of radius r about the mount, without those
// something stands on.
func (b *worldModelBuilder) bolts(m mount, n int, radius, r float64, col [3]int, without ...int) {
	for i := range n {
		if slices.Contains(without, i) {
			continue
		}
		si, co := math.Sincos(mathutil.RingAngle(i, n))
		b.nut(m.move(radius*co, radius*si, 0), r, boltHeight(r), col)
	}
}

// boltHeight is how far the head of a bolt of radius r stands out: what they
// ring begins no lower, so that no face is cut between them.
func boltHeight(r float64) float64 { return .7 * r }
