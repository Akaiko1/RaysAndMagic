package game

import (
	"cmp"
	"math"
	"slices"

	"ugataima/internal/mathutil"
)

// The vessel of a trophy: where its floor and its ceiling lie, and how far its
// glass stands from the middle.
const (
	capsuleSeat    = .173
	capsuleFloor   = .176
	capsuleCeiling = .830
	capsuleGlass   = .204
	capsuleRods    = .240
	capsuleLid     = .25893 // the flats of the lid's rim
)

// buildCapsuleModel is a glass tube held between two heads by tie rods, with
// what trophy builds inside it, between capsuleFloor and capsuleCeiling.
func buildCapsuleModel(key propModelKey, trophy func(b *worldModelBuilder, steel [3]int)) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	b.parting(worldModelPoint{z: capsuleSeat}, worldModelPoint{z: 1})
	b.parting(worldModelPoint{z: capsuleCeiling}, worldModelPoint{z: 1})
	for k := range 4 {
		a := math.Pi/4 + float64(k)*math.Pi/2
		b.parting(polarTrap(.213, a, .5), polarTrap(1, a, 0))
	}
	for _, s := range [2]float64{-1, 1} { // the hoses' ends
		a := s * 3 * math.Pi / 4
		b.parting(polarTrap(capsuleLid, a, .870), polarTrap(1, a, 0))
		b.parting(polarTrap(.2950, a, .071), polarTrap(1, a, 0))
	}
	b.capsuleFoot(steel, lamp)
	b.capsuleHead(steel, lamp)
	b.capsuleFrame(steel)
	b.capsuleTube(lamp)
	trophy(b, steel)
	return &propModel{height: 1, base: b.triangles, layered: true}
}

// capsuleRound is a level mount at p for the vessel's rounds, turned so that a
// flat of theirs looks ahead, and how many sides they have.
func (b *worldModelBuilder) capsuleRound(p worldModelPoint) (mount, int) {
	sides := 16
	if b.coarse {
		sides = 12
	}
	return level(p, math.Pi/float64(sides)), sides
}

// capsuleFoot is the deck ring, the machine drum with its eight panels, and the
// lower flange with the light in its seam.
func (b *worldModelBuilder) capsuleFoot(steel, lamp [3]int) {
	const flat, low, high = .285, .024, .118
	dark, brass := shadeRGB(steel, .6), shipBrass
	round, sides := b.capsuleRound(worldModelPoint{})
	b.turned(round, [][2]float64{{.385, 0}, {.385, .012}, {.372, low}, {0, low}}, sides, shadeRGB(steel, .8), fitTube)
	for k := range 8 {
		b.pad(level(polarTrap(.341, math.Pi/8+float64(k)*math.Pi/4, low), math.Pi/8+float64(k)*math.Pi/4), .046, .034, .010, .005, steel, fitCast)
	}

	b.cutPlate(level(worldModelPoint{z: low}, math.Pi/8), ringCorners(flat/math.Cos(math.Pi/8), 8), plateCut{thick: high - low}, steel, fitSmooth, fitPaint)

	for k := range 8 {
		a := float64(k) * math.Pi / 4
		m := facing(polarTrap(flat, a, (low+high)/2), a)
		switch {
		case k == 0:
			b.switchPlate(m.move(.030, 0, 0), .130, .066, 2, 3)
			b.gauge(m.move(-.074, 0, 0), .025)
		case k == 1, k == 7:
			b.pad(m, .190, .068, .012, .006, steel, fitLouvre)
		case k == 2, k == 6:
			b.dish(m, .150, .036, .013, .012, steel)
			b.lampPane(m.move(0, 0, .0035).at, worldModelPoint{}.along(m.u, .066), worldModelPoint{}.along(m.v, .009), lamp)
		case k == 3, k == 5:
			b.pad(m, .190, .070, .010, .005, shadeRGB(steel, 1.15), fitSmooth)
			b.upClose(func() { b.nut(m.move(0, 0, .010), .026, .014, brass) })
		default:
			b.pad(m.move(.045, 0, 0), .100, .064, .008, .004, brass, fitBrass)
			b.plate(m.move(.045, 0, .0098), .078, .030, shipInk, fitStencil)
			b.gauge(m.move(-.060, 0, 0), .025)
		}
	}

	b.turned(round, [][2]float64{{.262, high}, {.262, .138}, {0, .138}}, sides, dark, fitSmooth)
	b.lampRing(.2585, .138, .146, lamp)
	b.turned(round, [][2]float64{{.262, .146}, {.262, .157}, {.256, .162}, {0, .162}}, sides, steel, fitSmooth)
	for k := range 8 {
		if k%2 == 1 {
			b.nextPart()
			continue // a tie rod stands there
		}
		b.pad(level(polarTrap(.2375, float64(k)*math.Pi/4, .162), float64(k)*math.Pi/4), .034, .026, .009, .004, dark, fitCast)
	}
	b.turned(round, [][2]float64{{.216, .162}, {.216, capsuleSeat}, {0, capsuleSeat}}, sides, brass, fitTube)
	b.turned(round, [][2]float64{{.172, capsuleSeat}, {.172, capsuleFloor}, {0, capsuleFloor}}, sides, dark, fitGrille)
}

// capsuleFlats visits the flats of a band round the vessel, r from its middle
// between two heights: the corners of each, from below and round.
func (b *worldModelBuilder) capsuleFlats(r, low, high float64, visit func(flat [4]worldModelPoint)) {
	_, n := b.capsuleRound(worldModelPoint{})
	for i := range n {
		a0, a1 := mathutil.RingAngle(2*i-1, 2*n), mathutil.RingAngle(2*i+1, 2*n)
		visit([4]worldModelPoint{polarTrap(r, a0, low), polarTrap(r, a1, low), polarTrap(r, a1, high), polarTrap(r, a0, high)})
	}
}

// lampRing is a lit band round the vessel between two heights.
func (b *worldModelBuilder) lampRing(r, low, high float64, lamp [3]int) {
	b.capsuleFlats(r, low, high, func(flat [4]worldModelPoint) {
		b.surfaceQuad(flat, [4][2]float64{{0, -1}, {0, -1}, {0, 1}, {0, 1}}, lamp, worldLamp)
	})
}

// capsuleHead is the upper flange, seen from below, the lid in its clamps and
// the lamp that shines down on the trophy.
func (b *worldModelBuilder) capsuleHead(steel, lamp [3]int) {
	const seat = .838
	dark, brass := shadeRGB(steel, .6), shipBrass
	round, sides := b.capsuleRound(worldModelPoint{})
	down := round.move(0, 0, seat).tip(math.Pi)
	b.turned(round, [][2]float64{{0, seat}, {.264, seat}, {.264, .852}, {.256, .856}}, sides, shadeRGB(steel, 1.2), fitTube)
	b.turned(round, [][2]float64{{.253, .856}, {.253, .862}}, sides, brass, fitTube)
	b.turned(round, [][2]float64{{.253, .862}, {.264, .862}, {.264, .886}, {.160, .946}}, sides, shadeRGB(steel, 1.35), fitTube)
	b.turned(round, [][2]float64{{.150, .946}, {.150, .982}, {0, .982}}, sides, dark, fitSmooth)
	b.turned(down, [][2]float64{{.216, 0}, {.216, seat - capsuleCeiling}, {0, seat - capsuleCeiling}}, sides, shadeRGB(brass, .8), fitTube)
	b.turned(down, [][2]float64{{.086, .008}, {.066, .020}, {0, .020}}, 12, dark, fitSmooth)
	b.lens(worldModelPoint{0, 0, seat - .0215}, worldModelPoint{0, .054, 0}, worldModelPoint{.054, 0, 0}, .006, 12, lamp)
	for k := range 4 {
		b.pad(level(polarTrap(.240, float64(k)*math.Pi/2, seat), float64(k)*math.Pi/2).tip(math.Pi), .034, .026, .009, .004, dark, fitCast)
	}
	for i := range 5 {
		a := float64(i-2) * math.Pi / 4
		if b.coarse && i%2 > 0 {
			b.parts += 2
			continue
		}
		m := facing(polarTrap(capsuleLid, a, .861), a)
		b.wedge(m, .040, .050, .032, .038, .020, true, dark, fitSmooth, fitSmooth)
		b.nut(m.move(0, .004, .020), .012, .008, brass)
	}
}

// capsuleFrame is what joins the two heads: the tie rods and the hoses.
func (b *worldModelBuilder) capsuleFrame(steel [3]int) {
	const mid, half = .5, .020
	brass, rubber, bare := shipBrass, shipRubber, [3]int{138, 148, 160}
	for k := range 4 {
		a := math.Pi/4 + float64(k)*math.Pi/2
		reach := .034
		if k == 1 || k == 2 {
			reach = .1130 // it holds the hose too
		}
		low, high := capsuleSeat, capsuleCeiling
		if b.coarse {
			low, high = .162, .838
			b.parts += 2
		} else {
			b.nut(level(polarTrap(capsuleRods, a, low-.011), a), .018, .011, brass)
			b.nut(level(polarTrap(capsuleRods, a, high+.008), a).tip(math.Pi), .018, .008, brass)
		}
		b.pipe([]worldModelPoint{polarTrap(capsuleRods, a, low), polarTrap(capsuleRods, a, mid-half)}, .0095, 7, bare, fitTube)
		b.pipe([]worldModelPoint{polarTrap(capsuleRods, a, mid+half), polarTrap(capsuleRods, a, high)}, .0095, 7, bare, fitTube)
		b.wedge(facing(polarTrap(.222, a, mid), a), .034, 2*half, .032, 2*half-.003, reach, true, steel, fitCast, fitCast)
	}
	for _, s := range [2]float64{-1, 1} {
		a := s * 3 * math.Pi / 4
		if b.coarse {
			b.nextPart()
		} else {
			b.nut(facing(polarTrap(capsuleLid, a, .874), a), .022, .014, brass)
		}
		from := .309
		if b.coarse {
			from = .296 // without its nut
		}
		path := bent([]worldModelPoint{polarTrap(from, a, .071), polarTrap(.350, a, .071), polarTrap(.350, a, .874), polarTrap(.273, a, .874)}, .036, 2)
		path = slices.Insert(path, len(path)/2, polarTrap(.350, a, capsuleSeat), polarTrap(.350, a, capsuleCeiling))
		b.pipe(path, .015, 7, rubber, fitHose)
	}
}

// capsuleScreen is three steel staves inside the glass behind the trophy.
func (b *worldModelBuilder) capsuleScreen(steel [3]int) {
	const high, r, thick, turn = capsuleCeiling - capsuleSeat, .192, .014, .454
	wide := func(r float64) float64 { return 2*r*math.Tan(turn/2) - .0002 }
	for i := range 3 {
		a := math.Pi + float64(i-1)*turn
		b.wedge(facing(polarTrap(r, a, capsuleSeat+high/2), a+math.Pi), wide(r), high, wide(r-thick), high, thick, true, shadeRGB(steel, [3]float64{.50, .42, .50}[i]), fitTube, fitTube)
	}
}

// capsuleTube is the glass, seen from both sides.
func (b *worldModelBuilder) capsuleTube(lamp [3]int) {
	const clear = .40
	b.capsuleFlats(capsuleGlass, capsuleSeat, capsuleCeiling, func(flat [4]worldModelPoint) {
		b.quad(flat[0], flat[1], flat[2], flat[3], lamp, worldGlass, clear)
	})
}

// oval is a section of a hammered part: its middle, the way the part runs
// there, and how far its metal stands from the middle ahead, behind and to
// either side. keel, 0 to 1, draws the front out to a ridge.
type oval struct {
	at, out               worldModelPoint
	fore, aft, side, keel float64
}

// rim is the oval's edge at an angle from its front, which turns ahead: a way
// across the part, never along it.
func (o oval) rim(ahead worldModelPoint, angle float64) worldModelPoint {
	u := ahead.along(o.out, -ahead.dot(o.out)).unit()
	si, co := math.Sincos(angle)
	x := o.aft * co
	if co > 0 {
		x = o.fore * ((1-o.keel)*co + o.keel*(1-math.Abs(si)))
	}
	return o.at.along(u, x).along(o.out.cross(u), o.side*si)
}

// plainOvals leaves out the sections nobody misses from afar: flat ends, and
// those that hardly leave the line between their neighbours.
func plainOvals(sections []oval) []oval {
	size := func(o oval) float64 { return max(o.fore, o.aft, o.side) }
	if size(sections[0]) == 0 && sections[0].at == sections[1].at {
		sections = sections[1:]
	}
	if n := len(sections); size(sections[n-1]) == 0 && sections[n-1].at == sections[n-2].at {
		sections = sections[:n-1]
	}
	last := len(sections) - 1
	kept := []oval{sections[0]}
	for i := 1; i < last; i++ {
		p, o, q := kept[len(kept)-1], sections[i], sections[i+1]
		way := q.at.minus(p.at)
		t := pointGap(p.at, o.at) / (pointGap(p.at, o.at) + pointGap(o.at, q.at))
		miss := func(p, o, q float64) float64 { return math.Abs(p + (q-p)*t - o) }
		if pointGap(o.at, p.at.along(way, t))+max(miss(p.fore, o.fore, q.fore), miss(p.aft, o.aft, q.aft), miss(p.side, o.side, q.side)) > 1.5*coarseMiss {
			kept = append(kept, o)
		}
	}
	return append(kept, sections[last])
}

// hammered is a plate or a limb through sections, ahead being the way their
// fronts turn. It is lit as the round it stands for and stays sharp where its
// faces bend hard. A section of no size closes an end that shows.
func (b *worldModelBuilder) hammered(sections []oval, ahead worldModelPoint, sides int, col [3]int, look int) {
	defer b.partsTo(len(sections) - 1)()
	if b.coarse {
		sections = plainOvals(sections)
	}
	widest := 0.
	for _, o := range sections {
		widest = max(widest, o.fore, o.aft, o.side)
	}
	sides = max(4, b.facets(widest, sides, 4)/2*2)
	skin, last := newOvalSkin(sections, ahead, sides), len(sections)-1
	long := make([]float64, last+1) // the way along the metal to each section
	for j := range last {
		o, next := sections[j], sections[j+1]
		long[j+1] = long[j] + max(1e-6, pointGap(o.at, next.at)+math.Abs(next.side-o.side))
	}
	half := [2]float64{math.Pi * widest, long[last] / 2}
	for from := 0; from < last; {
		to := from + 1
		for to < last && skin.bulges(from, to+1) {
			to++
		}
		b.nextPart()
		b.bury(reversed(skin.rings[from])...)
		b.bury(skin.rings[to]...)
		for j := from; j < to; j++ {
			v0, v1 := 2*long[j]/long[last]-1, 2*long[j+1]/long[last]-1
			for i := range sides {
				s := (i + sides/2) % sides // the seam lies behind
				u0, u1 := evenStrip(i, sides)
				p, k := skin.quad(j, s)
				light := skin.light(j, s)
				if look == fitTube || look == fitBrass {
					for c, n := range light {
						light[c] = mirror(n)
					}
				}
				at := [4][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}
				b.fitted(startAt(p, k), startAt(at, k), startAt(light, k), half, col, look)
			}
		}
		from = to
	}
}

// startAt is a face's four corners told from corner k on.
func startAt[T any](corners [4]T, k int) []T {
	return append(slices.Clone(corners[k:]), corners[:k]...)
}

// ovalSkin is the skin over a row of ovals: the ring of corners round each, and
// which way each face between two rings looks.
type ovalSkin struct {
	rings, out [][]worldModelPoint
}

func newOvalSkin(sections []oval, ahead worldModelPoint, sides int) ovalSkin {
	skin := ovalSkin{make([][]worldModelPoint, len(sections)), make([][]worldModelPoint, len(sections)-1)}
	for j, o := range sections {
		for s := range sides {
			skin.rings[j] = append(skin.rings[j], o.rim(ahead, mathutil.RingAngle(s, sides)))
		}
	}
	for j := range skin.out {
		for s := range sides {
			p, _ := skin.quad(j, s)
			d := p[2].minus(p[0]).cross(p[3].minus(p[1]))
			if d.dot(d) > 1e-24 {
				d = d.unit()
			}
			skin.out[j] = append(skin.out[j], d)
		}
	}
	return skin
}

// quad is face s of the course above ring j, and the corner to start it from:
// the one whose diagonal folds it outward.
func (skin ovalSkin) quad(j, s int) (p [4]worldModelPoint, first int) {
	low, high := skin.rings[j], skin.rings[j+1]
	t := (s + 1) % len(low)
	p = [4]worldModelPoint{low[s], low[t], high[t], high[s]}
	if worldTriangleNormal(p[0], p[1], p[2]).dot(p[3].minus(p[0])) > 0 {
		first = 1
	}
	return p, first
}

// light is where the round skin faces at the corners of face s above ring j:
// between the faces that meet there, but for those across a sharp edge.
func (skin ovalSkin) light(j, s int) [4]worldModelPoint {
	own, sides := skin.out[j][s], len(skin.rings[j])
	at := func(j, s int) worldModelPoint {
		var sum worldModelPoint
		for a := max(0, j-1); a <= min(j, len(skin.out)-1); a++ {
			for _, c := range [2]int{(s + sides - 1) % sides, s % sides} {
				if d := skin.out[a][c]; d.dot(own) > .70 {
					sum = sum.along(d, 1)
				}
			}
		}
		if sum.dot(sum) < 1e-12 {
			return own
		}
		return sum.unit()
	}
	return [4]worldModelPoint{at(j, s), at(j, s+1), at(j+1, s+1), at(j+1, s)}
}

// bulges reports that the skin between two rings is convex.
func (skin ovalSkin) bulges(from, to int) bool {
	for j := from; j < to; j++ {
		for s := range skin.rings[j] {
			q, first := skin.quad(j, s)
			p := startAt(q, first)
			for _, f := range [2][3]worldModelPoint{{p[0], p[1], p[2]}, {p[0], p[2], p[3]}} {
				out := worldTriangleNormal(f[0], f[1], f[2])
				if out.dot(out) < 1e-20 {
					continue // two of its corners are one
				}
				out = out.unit()
				for _, ring := range skin.rings[from : to+1] {
					if slices.ContainsFunc(ring, func(q worldModelPoint) bool { return out.dot(q.minus(f[0])) > 1e-8 }) {
						return false
					}
				}
			}
		}
	}
	return true
}

// mirror is where polished metal that faces along n is lit as if it faced: the
// light runs round it twice as fast, bright and dark along a limb by turns.
func mirror(n worldModelPoint) worldModelPoint {
	si, co := math.Sincos(2*math.Atan2(n.y, n.x) + 2.83)
	level := math.Hypot(n.x, n.y)
	return worldModelPoint{level * co, level * si, n.z}
}

// plates are lames and plates that lap one another along a limb. A light copy
// makes one of them all.
func (b *worldModelBuilder) plates(ahead worldModelPoint, sides int, groups ...[]oval) {
	n := 0
	for _, g := range groups {
		n += len(g) + 1
	}
	defer b.partsTo(n)()
	if b.coarse {
		b.hammered(slices.Concat(groups...), ahead, sides, suitPlate, fitTube)
		return
	}
	for _, g := range groups {
		look := fitTube
		if len(g) == 2 {
			look = fitBrass // a lame, its edges bright
		}
		b.parting(g[0].at, g[0].out)
		b.hammered(g, ahead, sides, suitPlate, look)
	}
}

// underside closes the end of a plate that is seen from below, where it stands
// out over the next one. A light copy goes without.
func (b *worldModelBuilder) underside(end oval, ahead worldModelPoint, sides int) {
	b.nextPart()
	if b.coarse {
		return
	}
	ring, at := make([]worldModelPoint, sides), ringCorners(1, sides)
	for s := range ring {
		ring[s] = end.rim(ahead, mathutil.RingAngle(s, sides))
	}
	if end.out.z > 0 {
		slices.Reverse(ring)
		slices.Reverse(at)
	}
	b.fitted(ring, at, nil, [2]float64{end.fore, end.side}, shadeRGB(suitPlate, .4), fitMatte)
}

// mark is a flat patch on facet i of n between two ovals of a hammered part,
// its corners at these shares of its width and height.
func (b *worldModelBuilder) mark(low, high oval, ahead worldModelPoint, i, n int, corners [4][2]float64, col [3]int, look int) {
	a0, a1 := mathutil.RingAngle(i, n), mathutil.RingAngle(i+1, n)
	between := func(p, q worldModelPoint, t float64) worldModelPoint { return p.along(q.minus(p), t) }
	at := func(s, t float64) worldModelPoint {
		return between(between(low.rim(ahead, a0), low.rim(ahead, a1), s), between(high.rim(ahead, a0), high.rim(ahead, a1), s), t)
	}
	p := make([]worldModelPoint, 4)
	for k, c := range corners {
		p[k] = at(c[0], c[1])
	}
	out := worldTriangleNormal(p[0], p[1], p[2]).unit()
	for k := range p {
		p[k] = p[k].along(out, .0012)
	}
	b.nextPart()
	b.flat(p, nil, col, look)
}

// figure is a standing man's own space: x ahead of him, y to his right and z up
// from his soles, all in shares of his height.
type figure struct{ height, soles float64 }

func (f figure) point(x, y, z float64) worldModelPoint {
	return worldModelPoint{x * f.height, y * f.height, f.soles + z*f.height}
}

// oval is a section of his at a point, square to the way out.
func (f figure) oval(at, out worldModelPoint, fore, aft, side, keel float64) oval {
	return oval{f.point(at.x, at.y, at.z), out.unit(), fore * f.height, aft * f.height, side * f.height, keel}
}

// girth is a level section over (x, y).
func (f figure) girth(x, y, z, fore, aft, side, keel float64) oval {
	return f.oval(worldModelPoint{x, y, z}, worldModelPoint{0, 0, 1}, fore, aft, side, keel)
}

// The suit's metals and what is soft in it.
var (
	suitPlate   = [3]int{206, 214, 226}
	suitTrim    = [3]int{206, 158, 76}
	suitMail    = [3]int{104, 110, 122}
	suitLeather = [3]int{104, 64, 38}
	suitPlume   = [3]int{166, 40, 34}
	suitShadow  = [3]int{14, 15, 18}
)

// capsuleArmour is a suit of Seabright plate, standing as if worn.
func capsuleArmour(b *worldModelBuilder, steel [3]int) {
	man := figure{height: .612, soles: .188}
	// Where one part of him stands clear of another.
	part := func(x, y, z, dx, dy, dz float64) { b.parting(man.point(x, y, z), worldModelPoint{dx, dy, dz}) }
	b.parting(worldModelPoint{-.14, 0, .5}, worldModelPoint{1, 0, 0})
	part(0, 0, .750, 0, 0, 1)
	for _, s := range [2]float64{-1, 1} {
		part(.078, .098*s, .779, 1, .15*s, 0)
		part(0, .1035*s, .750001, 0, s, .36)
		part(0, .1035*s, .749999, 0, s, .054)
	}
	part(0, 0, .846, 0, 0, 1)
	part(0, 0, .936, 0, 0, 1)
	part(-.0795, 0, .930, 1, 0, 0)
	part(0, 0, .500, 0, 0, 1)
	part(0, 0, .616, 0, 0, 1)
	part(0, 0, .400, 0, 0, 1)
	part(.0615, 0, .440, 1, 0, 0)
	part(0, 0, .446, 0, 0, 1)
	part(0, 0, .420, 0, 1, 0)
	part(0, 0, .200, 0, 1, 0)
	part(0, 0, 0, 0, 0, 1)

	stand, sides := b.capsuleRound(worldModelPoint{z: capsuleFloor})
	b.turned(stand, [][2]float64{{.128, 0}, {.128, .007}, {.120, .012}, {0, .012}}, sides, shadeRGB(steel, 1.2), fitTube)
	for _, side := range [2]float64{-1, 1} {
		b.suitLeg(man, side)
	}
	for _, side := range [2]float64{-1, 1} {
		b.suitArm(man, side)
	}
	b.suitBody(man)
	b.suitHelm(man)
	b.capsuleScreen(steel)
}

// suitLeg is one leg from the sabaton to the cuisse, and the tasset over it.
func (b *worldModelBuilder) suitLeg(man figure, side float64) {
	ahead, up := worldModelPoint{1, 0, 0}, worldModelPoint{0, 0, 1}
	// The poleyn's wing, on the outer side.
	b.suitRoundel(man, worldModelPoint{.008, .0952 * side, .265}, worldModelPoint{0, side, 0}, .033)

	turn := .10
	if side > 0 {
		turn = .42 // the right foot stands out
	}
	si, co := math.Sincos(side * turn)
	toe := worldModelPoint{co, si, 0}
	ankle := worldModelPoint{-.012, .060 * side, .006}
	step := func(s, high, wide float64) oval {
		return man.oval(ankle.along(toe, s), toe, high, .005, wide, 0)
	}
	b.plates(up, 8,
		[]oval{step(-.038, .022, .012), step(-.028, .033, .021), step(.022, .033, .026)},
		[]oval{step(.022, .0355, .029), step(.048, .032, .028)},
		[]oval{step(.048, .035, .030), step(.076, .025, .026)},
		[]oval{step(.076, .028, .027), step(.102, .013, .017), step(.112, .003, .006)})

	shin := func(z, x, y, fore, aft, wide, keel float64) oval {
		return man.girth(x, y*side, z, fore, aft, wide, keel)
	}
	b.plates(ahead, 10,
		[]oval{shin(.042, -.012, .060, .031, .030, .028, 0), shin(.062, -.010, .060, .024, .026, .023, .2)},
		[]oval{shin(.062, -.010, .060, .024, .026, .023, .2), shin(.100, -.006, .059, .026, .031, .026, .3), shin(.160, 0, .058, .029, .043, .033, .3), shin(.224, .004, .056, .033, .034, .032, .2)},
		[]oval{shin(.224, .006, .055, .041, .036, .038, .2), shin(.240, .006, .055, .038, .033, .036, .2)},
		[]oval{shin(.240, .006, .055, .040, .033, .037, .2), shin(.256, .008, .055, .052, .034, .042, .4), shin(.274, .008, .054, .053, .034, .042, .4), shin(.292, .006, .053, .041, .033, .038, .2)},
		[]oval{shin(.292, .006, .053, .044, .036, .040, .2), shin(.310, .005, .052, .039, .036, .038, .2)},
		[]oval{shin(.310, .005, .052, .039, .036, .038, .2), shin(.400, .001, .050, .049, .046, .044, .15), shin(.446, 0, .049, .050, .049, .046, .1)})
	// The tasset hangs from the fauld.
	tasset := func(z, x, y, fore, wide float64) oval { return man.girth(x, y*side, z, fore, .004, wide, .7) }
	b.plates(ahead, 8, []oval{tasset(.401, .068, .056, .002, .004), tasset(.418, .070, .056, .010, .022), tasset(.440, .073, .055, .013, .036), tasset(.499, .078, .053, .015, .041)})
}

// suitRoundel is a domed plate of radius r on a joint, facing out.
func (b *worldModelBuilder) suitRoundel(man figure, at, out worldModelPoint, r float64) {
	out, u, v := out.axes()
	m := mount{man.point(at.x, at.y, at.z), u, v, out}
	b.parting(m.at, m.out)
	r *= man.height
	defer b.partsTo(2)()
	if b.coarse {
		b.turned(m, [][2]float64{{r, 0}, {0, .5 * r}}, 6, suitPlate, fitTube)
		return
	}
	b.turned(m, [][2]float64{{r, 0}, {.90 * r, .16 * r}}, 8, suitTrim, fitTube)
	b.turned(m.move(0, 0, .16*r), [][2]float64{{.90 * r, 0}, {0, .34 * r}}, 8, suitPlate, fitTube)
}

// suitArm is one arm from the pauldron to the closed gauntlet.
func (b *worldModelBuilder) suitArm(man figure, side float64) {
	ahead := worldModelPoint{1, 0, 0}
	at := func(p worldModelPoint) worldModelPoint { p.y *= side; return p }
	shoulder, elbow, wrist := at(worldModelPoint{0, .130, .760}), at(worldModelPoint{-.022, .154, .632}), at(worldModelPoint{.028, .154, .512})
	size := 1.
	if side < 0 { // the bridle side has the larger pauldron and bends more
		size, wrist = 1.06, at(worldModelPoint{.044, .149, .518})
	}
	b.suitRoundel(man, elbow.along(worldModelPoint{0, side, 0}, .0350).along(ahead, .004), worldModelPoint{0, side, 0}, .034)
	// The pauldron's lames sweep down about the armpit.
	hinge := at(worldModelPoint{0, .070, .750})
	lame := func(deg, in, out, long float64) oval {
		si, co := math.Sincos(deg * math.Pi / 180)
		up, way := at(worldModelPoint{0, si, co}), at(worldModelPoint{0, co, -si})
		return man.oval(hinge.along(up, (in+out*size)/2), way, long*size, long*size, (out*size-in)/2, 0)
	}
	pauldron := [][]oval{
		{lame(12, .062, .094, .034), lame(40, .046, .109, .052)},
		{lame(40, .046, .102, .048), lame(62, .040, .111, .058)},
		{lame(62, .040, .104, .054), lame(78, .036, .108, .058)},
		{lame(78, .036, .101, .055), lame(90, .034, .104, .058)}}
	b.plates(ahead, 12, pauldron...)
	for _, plate := range pauldron {
		b.underside(plate[1], ahead, 12)
	}
	upper, fore := elbow.minus(shoulder).unit(), wrist.minus(elbow).unit()
	limb := func(from, way worldModelPoint, s, ahead, behind, wide float64) oval {
		return man.oval(from.along(way, s), way, ahead, behind, wide, 0)
	}
	b.plates(ahead, 10,
		[]oval{man.oval(at(worldModelPoint{0, .132, .7499}), worldModelPoint{0, 0, -1}, .030, .031, .028, 0), limb(elbow, upper, -.060, .029, .030, .028), limb(elbow, upper, -.038, .027, .029, .027)},
		[]oval{limb(elbow, upper, -.038, .029, .032, .029), limb(elbow, upper, -.016, .034, .044, .036), limb(elbow, fore, .014, .034, .044, .036), limb(elbow, fore, .036, .028, .032, .029)},
		[]oval{limb(elbow, fore, .036, .028, .029, .026), limb(elbow, fore, .056, .029, .030, .027), limb(elbow, fore, .080, .024, .024, .022)})
	// The gauntlet: a flared cuff in a brass edge, the back of the hand, and the
	// fist.
	b.parting(man.point(elbow.x+.080*fore.x, elbow.y+.080*fore.y, elbow.z+.080*fore.z), fore)
	b.hammered([]oval{limb(elbow, fore, .080, .036, .036, .033), limb(elbow, fore, .086, .034, .034, .031)}, ahead, 12, suitTrim, fitTube)
	b.hammered([]oval{limb(elbow, fore, .086, .034, .034, .031), limb(elbow, fore, .126, .021, .021, .018)}, ahead, 12, suitPlate, fitTube)
	down := worldModelPoint{.25, 0, -1}.unit()
	hand := elbow.along(fore, .131)
	b.plates(ahead, 8,
		[]oval{limb(elbow, fore, .1262, .019, .019, .015), limb(hand, down, .014, .024, .024, .018), limb(hand, down, .034, .026, .026, .018)},
		[]oval{limb(hand, down, .034, .029, .029, .021), limb(hand, down, .042, .029, .029, .021)})
	h := man.height
	knuckles := hand.along(down, .042)
	fist := mount{man.point(knuckles.x, knuckles.y, knuckles.z), worldModelPoint{0, 1, 0}, down.cross(worldModelPoint{0, 1, 0}), down}
	b.parting(fist.at, fist.out)
	defer b.partsTo(5)()
	if b.coarse { // one block for the fist
		b.wedge(fist, .034*h, .052*h, .028*h, .044*h, .026*h, true, shadeRGB(suitPlate, .7), fitTube, fitTube)
		return
	}
	for i := range 4 {
		b.wedge(fist.move(-.004*side*h, (float64(i)-1.5)*.0136*h, 0), .034*h, .0134*h, .028*h, .011*h, .026*h, true, shadeRGB(suitPlate, .7), fitTube, fitTube)
	}
	// The thumb lies over the foremost finger.
	b.wedge(fist.move(-.006*side*h, .0272*h, .013*h).side(math.Pi/2), .013*h, .022*h, .009*h, .016*h, .010*h, false, shadeRGB(suitPlate, .85), fitTube, fitTube)
}

// suitBody is the mail, the fauld, the belt, the cuirass and the gorget.
func (b *worldModelBuilder) suitBody(man figure) {
	ahead := worldModelPoint{1, 0, 0}
	for _, side := range [2]float64{-1, 1} { // besagews before the armpits
		b.suitRoundel(man, worldModelPoint{.078, .098 * side, .779}, worldModelPoint{1, .15 * side, 0}, .026)
	}
	b.hammered([]oval{man.girth(0, 0, .446, .050, .054, .094, 0), man.girth(0, 0, .500, .054, .056, .092, 0)}, ahead, 12, suitMail, fitStrap)
	hoop := func(t, lip float64) oval {
		return man.girth(0, 0, .500+.0255*t, .092-.0095*t-lip, .080-.0085*t-lip, .114-.0105*t-lip, .15)
	}
	b.plates(ahead, 16, []oval{hoop(0, 0), hoop(1, .002)}, []oval{hoop(1, 0), hoop(2, .002)}, []oval{hoop(2, 0), hoop(3, .002)}, []oval{hoop(3, 0), hoop(4, .002)})
	for t := range 3 {
		b.underside(hoop(float64(t+1), 0), ahead, 16)
	}
	b.hammered([]oval{man.girth(0, 0, .602, .061, .053, .080, .1), man.girth(0, 0, .616, .061, .053, .080, .1)}, ahead, 16, suitLeather, fitSmooth)
	low, high := man.girth(0, 0, .666, .083, .060, .095, .35), man.girth(0, 0, .738, .089, .063, .102, .35)
	armpit := man.girth(0, 0, .750, .085, .062, .102, .3)
	b.hammered([]oval{man.girth(0, 0, .616, .058, .050, .077, .1), man.girth(0, 0, .640, .072, .055, .087, .25), low, high, armpit}, ahead, 16, suitPlate, fitTube)
	b.hammered([]oval{armpit, man.girth(0, 0, .778, .071, .060, .093, .2), man.girth(0, 0, .800, .057, .055, .078, .1), man.girth(0, 0, .814, .046, .049, .062, 0)}, ahead, 16, suitPlate, fitTube)
	// The plackart laps the breast up to a point: its brass edge.
	for i := range 3 {
		t0, t1 := .92-.30*float64(i), .62-.30*float64(i)
		b.mark(low, high, ahead, i, 16, [4][2]float64{{0, t0 - .09}, {1, t1 - .09}, {1, t1}, {0, t0}}, suitTrim, fitTube)
		b.mark(low, high, ahead, 15-i, 16, [4][2]float64{{0, t1 - .09}, {1, t0 - .09}, {1, t0}, {0, t1}}, suitTrim, fitTube)
	}
	b.pad(facing(man.point(.0612, 0, .609), 0), .030*man.height, .020*man.height, .006*man.height, .003, suitTrim, fitTube)
	ring, collar := man.girth(0, 0, .814, .050, .052, .066, 0), man.girth(0, 0, .834, .048, .050, .053, 0)
	b.hammered([]oval{ring, man.girth(0, 0, .821, .050, .052, .066, 0)}, ahead, 16, suitTrim, fitTube)
	b.plates(ahead, 12,
		[]oval{man.girth(0, 0, .821, .049, .051, .058, 0), man.girth(0, 0, .834, .044, .047, .050, 0)},
		[]oval{collar, man.girth(0, 0, .846, .045, .048, .049, 0)})
	b.underside(ring, ahead, 16)
	b.underside(collar, ahead, 12)
}

// suitHelm is the armet: bevor and visor drawn out to a prow, the slit under
// a brass brow, the skull, the rondel behind and a plume.
func (b *worldModelBuilder) suitHelm(man figure) {
	ahead := worldModelPoint{1, 0, 0}
	b.suitRoundel(man, worldModelPoint{-.080, 0, .902}, worldModelPoint{-1, 0, 0}, .020)
	neck, chin, prow, sight, brow := man.girth(0, 0, .846, .052, .058, .053, .2), man.girth(0, 0, .862, .066, .065, .059, .5), man.girth(.002, 0, .890, .094, .073, .064, .85), man.girth(0, 0, .922, .080, .076, .066, .7), man.girth(0, 0, .936, .072, .076, .066, .5)
	b.hammered([]oval{neck, chin, prow, sight, brow}, ahead, 16, suitPlate, fitTube)
	b.underside(neck, ahead, 16)
	b.hammered([]oval{man.girth(0, 0, .936, 0, 0, 0, 0), man.girth(0, 0, .936, .079, .079, .069, .35), man.girth(0, 0, .943, .078, .079, .068, .33)}, ahead, 16, suitTrim, fitTube)
	b.hammered([]oval{man.girth(0, 0, .943, .076, .077, .066, .33), man.girth(0, 0, .962, .070, .072, .061, .2), man.girth(-.002, 0, .982, .051, .057, .046, .1), man.girth(-.004, 0, .995, .025, .031, .022, 0), man.girth(-.004, 0, 1, 0, 0, 0, 0)}, ahead, 16, suitPlate, fitTube)
	for i, f := range [3][5][3]float64{ // three feathers, the longest on top
		{{-.087, 0, .972}, {-.104, 0, 1.000}, {-.136, 0, 1.006}, {-.166, 0, .978}, {-.180, 0, .915}},
		{{-.088, .010, .957}, {-.108, .014, .972}, {-.134, .017, .960}, {-.150, .019, .918}, {-.153, .019, .858}},
		{{-.088, -.010, .954}, {-.105, -.014, .964}, {-.126, -.017, .944}, {-.136, -.019, .896}, {-.134, -.019, .828}}} {
		if b.coarse && i > 0 {
			b.parts += 4
			continue
		}
		var path []worldModelPoint
		for _, p := range f {
			path = append(path, man.point(p[0], p[1], p[2]))
		}
		b.sweep(path, func(t float64) float64 { return man.height * (.005 + .064*t*(1-t)*(1.4-t)) }, 6, shadeRGB(suitPlume, 1-.16*float64(i)), fitMatte, false)
	}
	for _, i := range [4]int{0, 1, 14, 15} {
		b.mark(sight, brow, ahead, i, 16, [4][2]float64{{0, .10}, {1, .10}, {1, .84}, {0, .84}}, suitShadow, fitMatte)
	}
	if b.coarse {
		b.parts += 6
		return
	}
	for i := range 6 { // the breaths
		facet, at := 0, .30+.24*float64(i%3)
		if i > 2 {
			facet, at = 15, 1-at
		}
		b.mark(prow, sight, ahead, facet, 16, [4][2]float64{{at - .06, .18}, {at + .06, .18}, {at + .06, .72}, {at - .06, .72}}, suitShadow, fitMatte)
	}
}

// The oak's stuffs.
var (
	oakBark  = [3]int{116, 88, 62}
	oakLeaf  = [3]int{96, 158, 60}
	oakYoung = [3]int{176, 204, 88}
	oakSoil  = [3]int{92, 64, 45}
	oakMoss  = [3]int{80, 78, 44}
	oakTwine = [3]int{168, 138, 92}
	oakWorm  = [3]int{190, 118, 104}
)

const (
	oakTop = .349 // where the trunk leaves the earth
	oakTie = .035 // half a turn of twine, to the earth's radius
)

// capsuleSapling is a young oak hung by wires from the lid, the earth still on
// its roots.
func capsuleSapling(b *worldModelBuilder, _ [3]int) {
	b.parting(worldModelPoint{z: oakTop}, worldModelPoint{z: 1})
	clod := b.oakEarth()
	b.oakRoots(clod)
	for i := range 3 {
		b.oakWire(clod, 1.82+mathutil.RingAngle(i, 3))
	}
	b.oakLitter()
	b.oakTree()
}

// aimed is the direction that turns from +x by turn and rises by rise.
func aimed(turn, rise float64) worldModelPoint {
	return worldModelPoint{math.Cos(turn) * math.Cos(rise), math.Sin(turn) * math.Cos(rise), math.Sin(rise)}
}

// hull is the convex solid round points: the corners of its faces.
func hull(points []worldModelPoint) [][3]int {
	low, next := 0, -1
	for i, p := range points {
		if p.z < points[low].z {
			low = i
		}
	}
	climb := func(i int) float64 {
		d := points[i].minus(points[low])
		return d.z / math.Hypot(d.x, d.y)
	}
	for i := range points {
		if i != low && (next < 0 || climb(i) < climb(next)) {
			next = i
		}
	}
	var faces [][3]int
	done := map[[2]int]bool{}
	for open := [][2]int{{low, next}, {next, low}}; len(open) > 0; {
		e := open[len(open)-1]
		open = open[:len(open)-1]
		if done[e] {
			continue
		}
		third := -1
		for i := range points {
			if i != e[0] && i != e[1] && (third < 0 || worldTriangleNormal(points[e[0]], points[e[1]], points[third]).dot(points[i].minus(points[e[0]])) > 0) {
				third = i
			}
		}
		faces = append(faces, [3]int{e[0], e[1], third})
		done[e], done[[2]int{e[1], third}], done[[2]int{third, e[0]}] = true, true, true
		open = append(open, [2]int{e[1], e[0]}, [2]int{third, e[1]}, [2]int{e[0], third})
	}
	return faces
}

// clodWays is where the corners of the earth lie from its middle, in the space of
// its three turns of twine, each of which lies along one plane of it.
func (b *worldModelBuilder) clodWays() [][3]float64 {
	var ways [][3]float64
	steps, lumps := 3, 4
	if b.coarse {
		steps, lumps = 2, 1
	}
	for a := range 3 {
		e, g := (a+1)%3, (a+2)%3
		for _, s := range [2]float64{-oakTie, oakTie} {
			for i := range 4 * steps {
				if i%steps == 0 {
					continue // where two turns cross
				}
				var w [3]float64
				w[a] = s
				w[g], w[e] = math.Sincos(mathutil.RingAngle(i, 4*steps))
				ways = append(ways, w)
			}
			for i := range 4 {
				var w [3]float64
				w[a], w[e], w[g] = math.Copysign(1, s), oakTie*float64(i/2*2-1), oakTie*float64(i%2*2-1)
				ways = append(ways, w)
			}
		}
	}
	for i := range 8 * lumps { // the bare earth between them
		a := .35 + .25*(hashNoise(float64(i))-.5) + 2.1*float64(i/8)
		var w [3]float64
		for k := range w {
			w[k] = (1 + .75*math.Cos(a+2.09*float64(k))) * float64(1-i>>k&1*2)
		}
		ways = append(ways, w)
	}
	return ways
}

// oakEarth is the ball of earth tied crosswise with three turns of twine, moss
// on top. It returns its faces to build on.
func (b *worldModelBuilder) oakEarth() []mount {
	const wide, high = .096, .0725
	middle := worldModelPoint{z: oakTop - high}
	along, side, up := worldModelPoint{.571, .241, .785}.axes()
	ties := mount{middle, side, up, along}.spin(.5)
	ways := b.clodWays()
	points, outs := make([]worldModelPoint, len(ways)), make([]worldModelPoint, len(ways))
	for i, w := range ways {
		d := worldModelPoint{}.along(ties.u, w[0]).along(ties.v, w[1]).along(ties.out, w[2]).unit()
		points[i] = middle.along(worldModelPoint{d.x * wide, d.y * wide, d.z * high}, 1)
		outs[i] = worldModelPoint{d.x / wide, d.y / wide, d.z / high}.unit()
	}
	for i := range 6 { // a flat crown for the trunk to stand on
		points = append(points, polarTrap(.020, mathutil.RingAngle(i, 6), oakTop-.0002))
	}
	points = append(points, worldModelPoint{z: oakTop})
	for len(outs) < len(points) {
		outs, ways = append(outs, worldModelPoint{z: 1}), append(ways, [3]float64{1, 1, 1})
	}
	b.nextPart()
	var faces []mount
	for i, f := range hull(points) {
		p, w := [3]worldModelPoint{points[f[0]], points[f[1]], points[f[2]]}, [3][3]float64{ways[f[0]], ways[f[1]], ways[f[2]]}
		out, u, v := worldTriangleNormal(p[0], p[1], p[2]).axes()
		faces = append(faces, mount{worldTriangleCenter(p[0], p[1], p[2]), u, v, out})
		tie := slices.IndexFunc([]int{0, 1, 2}, func(a int) bool {
			near := math.Max(math.Abs(w[0][a]), math.Max(math.Abs(w[1][a]), math.Abs(w[2][a])))
			return near < 1.1*oakTie && math.Abs(w[0][a]+w[1][a]+w[2][a]) < 2*oakTie
		})
		wear := hashNoise(float64(i))
		moss := 1.3 - (oakTop-faces[i].at.z)/.022 // it thins out down the ball
		col, look, half := shadeRGB(mixColor(oakSoil, oakMoss, moss), .88+.24*wear), fitMatte, [2]float64{.1, .1}
		if tie >= 0 {
			col, look, half = oakTwine, fitStrap, [2]float64{.1, oakTie * high}
		}
		at, round := make([][2]float64, 3), make([]worldModelPoint, 3)
		turn := func(k int) float64 { return math.Atan2(w[k][(tie+2)%3], w[k][(tie+1)%3]) }
		for k := range 3 {
			at[k], round[k] = [2]float64{(p[k].x + p[k].y) * 9, p[k].z * 9}, outs[f[k]].along(out, .3).unit()
			if tie >= 0 {
				at[k] = [2]float64{turn(0) + math.Remainder(turn(k)-turn(0), 2*math.Pi), math.Copysign(1, w[k][tie])}
			}
		}
		b.fitted(p[:], at, round, half, col, look)
	}
	return faces
}

// toward is the face that looks most along way.
func toward(faces []mount, way worldModelPoint) mount {
	return slices.MaxFunc(faces, func(p, q mount) int { return cmp.Compare(p.out.dot(way), q.out.dot(way)) })
}

// grown is the sections of a round along path, as thick at each point as thick
// says. It starts on a face that looks along out.
func grown(path []worldModelPoint, out worldModelPoint, thick ...float64) []oval {
	sections := make([]oval, len(path))
	for i, p := range path {
		if i > 0 {
			out = p.minus(path[i-1]).unit()
		}
		if i > 0 && i+1 < len(path) {
			out = out.along(path[i+1].minus(p).unit(), 1).unit()
		}
		sections[i] = oval{at: p, out: out, fore: thick[i], aft: thick[i], side: thick[i]}
	}
	return sections
}

// oakRoots are the roots that hang out of the earth, and the worm asleep in it.
func (b *worldModelBuilder) oakRoots(clod []mount) {
	up := worldModelPoint{z: 1}
	for i := range 7 {
		if b.coarse && i%2 > 0 {
			b.parts += 3
			continue
		}
		n := float64(i)
		from := toward(clod, aimed(2.4*n+.5, -.62-.25*hashNoise(n)))
		turn := math.Atan2(from.out.y, from.out.x) + .6*(hashNoise(n+9)-.5)
		reach, drop := .018+.018*hashNoise(n+20), .024+.016*hashNoise(n+40)
		p := from.point(0, 0, .010)
		q := p.along(aimed(turn, 0), reach).along(up, -.35*drop)
		end := q.along(aimed(turn+.8, 0), .4*reach).along(up, -.65*drop)
		end.z = max(end.z, .180)
		b.hammered(grown([]worldModelPoint{from.at, p, q, end}, from.out, .0060, .0046, .0030, .0006), up, 4, shadeRGB(oakBark, .9), fitMatte)
	}
	at := toward(clod, aimed(-1.32, .62))
	b.parting(at.at, at.out)
	path, thick := []worldModelPoint{at.point(-.027, 0, 0)}, []float64{.0046}
	for i := range 9 {
		t := float64(i) / 8
		path, thick = append(path, at.point(-.025+.050*t, .008*math.Sin(6.5*t), .0052)), append(thick, .0052-.0036*t*t*t)
	}
	worm := grown(path, at.out, thick...)
	worm = append(worm, oval{at: worm[9].at, out: worm[9].out})
	b.hammered(worm[:4], at.v, 6, oakWorm, fitMatte)
	b.hammered(worm[3:5], at.v, 6, shadeRGB(oakWorm, 1.25), fitMatte)
	b.hammered(worm[4:], at.v, 6, oakWorm, fitMatte)
}

// oakWire is one of the wires the oak hangs by, shackled to the earth at turn.
func (b *worldModelBuilder) oakWire(clod []mount, turn float64) {
	at := toward(clod, aimed(turn, .35))
	b.nut(at, .007, .010, shipBrass)
	foot, head := at.point(0, 0, .0125), polarTrap(.184, math.Atan2(at.out.y, at.out.x), capsuleCeiling-.0005)
	level := foot.along(head.minus(foot), (oakTop-foot.z)/(head.z-foot.z))
	b.pipe([]worldModelPoint{foot, level, head}, .0020, 3, [3]int{160, 168, 176}, fitTube)
}

// oakLitter is what has dropped on the grille: crumbs of earth and two leaves.
func (b *worldModelBuilder) oakLitter() {
	defer b.partsTo(6)()
	if b.coarse {
		return
	}
	for i := range 4 {
		n := float64(i)
		r := .006 + .006*hashNoise(n+60)
		b.turned(level(polarTrap(.125+.030*hashNoise(n+3), 1.2+1.7*n, capsuleFloor), n), [][2]float64{{r, 0}, {.7 * r, .7 * r}, {0, .8 * r}}, 5, oakSoil, fitMatte)
	}
	for i := range 2 {
		n := float64(i)
		b.leaf(polarTrap(.118, .35+2.9*n, capsuleFloor+.002), aimed(1.9+2.2*n, .03), worldModelPoint{z: 1}, .046, shadeRGB(oakLeaf, 1-.2*n))
	}
}

// oakTree is the trunk with three storeys of three boughs, and a tuft on top.
func (b *worldModelBuilder) oakTree() {
	up := worldModelPoint{z: 1}
	trunk := []worldModelPoint{{0, 0, oakTop}, {.003, .002, .366}, {.008, .004, .430}, {-.004, .006, .556}, {.005, -.003, .668}, {.001, .002, .755}}
	last := len(trunk) - 1
	thick := func(z float64) float64 {
		t := (z - oakTop) / (trunk[last].z - oakTop)
		return .0125 - .0085*t + .006*math.Exp(-22*t)
	}
	var sections []oval
	for _, p := range trunk {
		sections = append(sections, oval{p, up, thick(p.z), thick(p.z), thick(p.z), 0})
	}
	for i, s := range [3]struct{ turn, long, rise float64 }{{.5, .115, .36}, {1.6, .105, .32}, {.4, .075, .45}} {
		foot, way := trunk[i+2], trunk[i+3].minus(trunk[i+2])
		b.parting(foot, up)
		for k := range 3 {
			n := float64(3*i + k)
			at := foot.along(way, (.012+.045*hashNoise(n+14))/way.z)
			b.oakBough(n, at, thick(at.z)+.0006, s.turn+mathutil.RingAngle(k, 3)+.5*(hashNoise(n+21)-.5), s.long*(.88+.24*hashNoise(n+32)), s.rise*(.7+.6*hashNoise(n+43)))
		}
	}
	b.hammered(append(sections, oval{at: trunk[last], out: up}), worldModelPoint{x: 1}, 8, oakBark, fitMatte)
	b.whorl(18, trunk[last], worldModelPoint{.2, .1, 1}.unit(), true)
}

// oakBough is bough n: it leaves the trunk's middle by clear, turned and rising
// so, and forks once. Leaves grow at both its ends.
func (b *worldModelBuilder) oakBough(n float64, from worldModelPoint, clear, turn, long, rise float64) {
	up := worldModelPoint{z: 1}
	hand := 1 - 2*math.Mod(n, 2) // the side it forks to
	out := aimed(turn, 0)
	foot := from.along(out, clear)
	b.parting(foot.along(out, -.0002), out)
	fork, way := foot.along(aimed(turn, rise), .40*long), aimed(turn-.42*hand, rise+.25)
	tip := fork.along(way, .60*long)
	aside := aimed(turn+.80*hand, rise)
	aside = aside.along(way, -aside.dot(way)).unit()
	bud := fork.along(way, .006).along(aside, .0050)
	b.parting(bud.along(aside, -.0001), aside)
	twig := bud.along(aimed(turn+.72*hand, rise+.30), .50*long)
	for i, path := range [2][]worldModelPoint{{foot, fork, tip}, {bud, twig}} {
		look, r := [2]worldModelPoint{out, aside}[i], [3]float64{.0060, .0047, .0027}
		if i > 0 {
			r = [3]float64{.0036, .0016}
		}
		limb := grown(path, look, r[:]...)
		end := limb[len(limb)-1]
		b.hammered(append(limb, oval{at: end.at, out: end.out}), up, 4, shadeRGB(oakBark, .95), fitMatte)
		b.whorl(2*n+float64(i), end.at, end.out.along(up, .5).unit(), n > 5)
	}
}

// whorl is the leaves round the tip of twig i, on one cone about the way it
// grows, so that none crosses another. The young ones are pale.
func (b *worldModelBuilder) whorl(i float64, tip, grows worldModelPoint, young bool) {
	defer b.partsTo(6)()
	each, size := 6, 1.1
	if b.coarse {
		each, size = 3, 1.2
	}
	_, u, v := grows.axes()
	lean := 1.25 + .12*hashNoise(i+100)
	turn := 6 * hashNoise(i)
	for k := range each {
		n := 7*i + float64(k)
		si, co := math.Sincos(turn + mathutil.RingAngle(k, each) + .05*(hashNoise(n+50)-.5))
		way := worldModelPoint{}.along(grows, math.Cos(lean)).along(u, co*math.Sin(lean)).along(v, si*math.Sin(lean))
		col := shadeRGB(oakLeaf, .74+.42*hashNoise(n+300))
		if young && k%2 == 0 {
			col = oakYoung
		}
		b.leaf(tip.along(way, .009*size), way, grows, size*(.040+.014*hashNoise(n+200)), col)
	}
}

// leaf is an oak's leaf from its stalk at p along way, its upper side toward
// up. Its face narrows to the stalk: the corners it leaves out are clear.
func (b *worldModelBuilder) leaf(p, way, up worldModelPoint, long float64, col [3]int) {
	b.nextPart()
	across := way.cross(up).unit()
	at := [][2]float64{{-.30, -1}, {.30, -1}, {1.65, 1}, {-1.65, 1}}
	// Lit as part of the round crown it belongs to.
	crown := p.minus(worldModelPoint{z: .40}).unit().along(across.cross(way), 1).unit()
	points, round := make([]worldModelPoint, 4), make([]worldModelPoint, 4)
	for i, c := range at {
		points[i], round[i] = p.along(across, .33*long*c[0]).along(way, long*(1+c[1])/2), crown
	}
	from := len(b.triangles)
	b.fitted(points, at, round, [2]float64{.33 * long, long / 2}, col, fitLeaf)
	for i := from; i < len(b.triangles); i++ {
		b.triangles[i].material = worldFoliage
	}
}
