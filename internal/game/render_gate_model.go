package game

import (
	"math"
	"sync"

	"ugataima/internal/mathutil"
)

// gateBuildings are the buildings a facade can stand as (facade_model): the
// program that colours one and its solid parts, built and ordered once.
var gateBuildings = map[string]*gateBuilding{
	"pyramid":     newGateBuilding("gate_sand.kage", (*gateBuilder).pyramid),
	"clock_tower": newGateBuilding("gate_clock.kage", (*gateBuilder).clockTower),
	"solstice":    newGateBuilding("gate_solstice.kage", (*gateBuilder).sunGate),
}

type gateBuilding struct {
	shader string
	tree   func() *worldFaceTree
}

func newGateBuilding(shader string, build func(*gateBuilder)) *gateBuilding {
	return &gateBuilding{shader, sync.OnceValue(func() *worldFaceTree {
		var b gateBuilder
		build(&b)
		return buildWorldFaceTree(b.model.triangles, math.Inf(1))
	})}
}

// gateBuilder lays a building out of convex solids, in tiles: x across the
// facade from its middle, y up, z into the wall from the toe of the steps.
type gateBuilder struct{ model worldModelBuilder }

// A face's side, as the building's masonry() reads it. The numbers are the
// shader's: a face's code is its material times four plus its side.
const (
	gateFront = iota
	gateFlank
	gateLevel
	gateHidden = -1 // it closes the solid; nobody sees it
)

func gateCode(mat, side int) int { return mat*4 + side }

type gateFace struct {
	code   int // gateHidden, or a gateCode
	points []worldModelPoint
}

func gatePoint(x, y, z float64) worldModelPoint { return worldModelPoint{x, z, y} }

// Measures the buildings' programs repeat, to colour each part where it is.
const (
	courseRise  = .0716 // a course of the pyramid, and how much narrower the next is
	courseInset = .0704
	stairRise   = .0522

	dialHeight = 1.25 // the clock's middle
	lampAcross = .509
	lampDepth  = .123

	sunHeight   = 1.531 // the calendar's middle, its first ring and the step of the next
	sunFront    = .098
	sunStep     = .044
	jewelAcross = .7105 // the jewels' middles, and the face of their frames
	jewelLow    = .54
	jewelHigh   = 1.0203
	jewelFace   = .312

	railHigh = .443 // the top of the bronze rail about the pedestals
)

// solid adds a convex solid. Its faces may run either way round.
func (b *gateBuilder) solid(faces ...gateFace) {
	b.model.nextPart()
	outlines := make([][]worldModelPoint, len(faces))
	for i, f := range faces {
		outlines[i] = f.points
	}
	middle := middleOf(outlines...)
	for _, f := range faces {
		p := f.points
		from := len(b.model.triangles)
		inward := worldTriangleNormal(p[0], p[1], p[2]).dot(p[0].minus(middle)) < 0
		for i := 1; i+1 < len(p); i++ {
			second, third := p[i], p[i+1]
			if inward {
				second, third = third, second
			}
			b.model.triangle(p[0], second, third, [3]int{f.code}, worldStone, 1)
		}
		for i := from; i < len(b.model.triangles); i++ {
			t := &b.model.triangles[i]
			t.part, t.buried = b.model.parts, f.code == gateHidden
		}
	}
}

// extrude runs a convex outline of (x, y) corners from z0 into the wall to z1.
// flank tells the code of the face along an edge by the edge's own direction.
func (b *gateBuilder) extrude(front int, outline [][2]float64, z0, z1 float64, flank func(dx, dy float64) int) {
	near, far := make([]worldModelPoint, len(outline)), make([]worldModelPoint, len(outline))
	for i, p := range outline {
		near[i], far[i] = gatePoint(p[0], p[1], z0), gatePoint(p[0], p[1], z1)
	}
	faces := []gateFace{{front, near}, {gateHidden, far}}
	for i, p := range outline {
		j := (i + 1) % len(outline)
		q := outline[j]
		faces = append(faces, gateFace{flank(q[0]-p[0], q[1]-p[1]), []worldModelPoint{near[i], near[j], far[j], far[i]}})
	}
	b.solid(faces...)
}

// upright tells a solid's flanks from its tops and undersides.
func upright(mat int) func(dx, dy float64) int {
	return func(dx, dy float64) int {
		if math.Abs(dy) > math.Abs(dx) {
			return gateCode(mat, gateFlank)
		}
		return gateCode(mat, gateLevel)
	}
}

func always(code int) func(dx, dy float64) int { return func(float64, float64) int { return code } }

func (b *gateBuilder) box(mat int, x0, x1, y0, y1, z0, z1 float64) {
	b.extrude(gateCode(mat, gateFront), rectangle(x0, x1, y0, y1), z0, z1, upright(mat))
}

func rectangle(x0, x1, y0, y1 float64) [][2]float64 {
	return [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
}

// slab is a box about the middle of the facade.
func (b *gateBuilder) slab(mat int, half, y0, y1, z0, z1 float64) {
	b.box(mat, -half, half, y0, y1, z0, z1)
}

// pair is a box on the right and its mirror on the left.
func (b *gateBuilder) pair(mat int, x0, x1, y0, y1, z0, z1 float64) {
	b.box(mat, x0, x1, y0, y1, z0, z1)
	b.box(mat, -x1, -x0, y0, y1, z0, z1)
}

// drum is a disc with a rim about (x, y).
func (b *gateBuilder) drum(front, rim int, x, y, r, z0, z1 float64, sides int) {
	outline := make([][2]float64, sides)
	for i := range outline {
		a := mathutil.RingAngle(i, sides)
		outline[i] = [2]float64{x + r*math.Cos(a), y + r*math.Sin(a)}
	}
	b.extrude(front, outline, z0, z1, always(rim))
}

// gable is a roof running back into the building.
func (b *gateBuilder) gable(mat int, x, y, half, height, z0, z1 float64) {
	b.extrude(gateCode(mat, gateFront), [][2]float64{{x - half, y}, {x + half, y}, {x, y + height}}, z0, z1, func(_, dy float64) int {
		if dy != 0 {
			return gateCode(mat, gateFlank)
		}
		return gateCode(mat, gateLevel)
	})
}

// arch fills between an arched opening and the lintel over it: the opening
// is half wide, springs at spring and rises by rise.
func (b *gateBuilder) arch(front, soffit int, half, spring, rise, lintel, z0, z1 float64, steps int) {
	at := func(i int) [2]float64 {
		a := math.Pi * float64(i) / float64(steps)
		return [2]float64{-half * math.Cos(a), spring + rise*math.Sin(a)}
	}
	under := func(dx, _ float64) int {
		if dx > 0 {
			return soffit
		}
		return gateHidden
	}
	for i := range steps {
		p, q := at(i), at(i+1)
		b.extrude(front, [][2]float64{p, q, {q[0], lintel}, {p[0], lintel}}, z0, z1, under)
	}
}

// finial is a turned cap: rings of a radius and a height over its foot, which
// reaches out past the ridge it stands on.
func (b *gateBuilder) finial(code int, x, y, z float64, profile [][2]float64) {
	b.model.turned(level(gatePoint(x, y, z), 0), append([][2]float64{{0, 0}}, profile...), 10, [3]int{code}, fitSmooth)
}

// jewel is the hull of its girdle at z0 and its smaller table at z1, both
// convex and running counterclockwise.
func (b *gateBuilder) jewel(code int, girdle, table [][2]float64, z0, z1 float64) {
	points := func(outline [][2]float64, z float64) []worldModelPoint {
		ps := make([]worldModelPoint, len(outline))
		for i, p := range outline {
			ps[i] = gatePoint(p[0], p[1], z)
		}
		return ps
	}
	low, high := points(girdle, z0), points(table, z1)
	faces := []gateFace{{gateHidden, low}, {code, high}}
	// Each edge of the girdle leans to the table's corner that lies farthest out
	// that way, or to its edge where the two run level; the table's other edges
	// lean back to the girdle.
	outermost := func(p, q [2]float64, corners [][2]float64) (far int, level bool) {
		reach := func(k int) float64 {
			c := corners[k%len(corners)]
			return (c[0]-p[0])*(q[1]-p[1]) - (c[1]-p[1])*(q[0]-p[0])
		}
		for k := range corners {
			if reach(k) > reach(far)+1e-9 {
				far = k
			}
		}
		if last := len(corners) - 1; far == 0 && math.Abs(reach(last)-reach(0)) < 1e-9 {
			return last, true
		}
		return far, math.Abs(reach(far+1)-reach(far)) < 1e-9
	}
	level := make([]bool, len(table))
	for i, p := range girdle {
		j := (i + 1) % len(girdle)
		k, along := outermost(p, girdle[j], table)
		if along {
			level[k] = true
			faces = append(faces, gateFace{code, []worldModelPoint{low[i], low[j], high[(k+1)%len(table)], high[k]}})
			continue
		}
		faces = append(faces, gateFace{code, []worldModelPoint{low[i], low[j], high[k]}})
	}
	for i, p := range table {
		if j := (i + 1) % len(table); !level[i] {
			k, _ := outermost(p, table[j], girdle)
			faces = append(faces, gateFace{code, []worldModelPoint{high[i], high[j], low[k]}})
		}
	}
	b.solid(faces...)
}

// octagon is a rectangle about (x, y) with its corners cut by cx and cy.
func octagon(x, y, w, h, cx, cy float64) [][2]float64 {
	return [][2]float64{
		{x - w + cx, y - h}, {x + w - cx, y - h}, {x + w, y - h + cy}, {x + w, y + h - cy},
		{x + w - cx, y + h}, {x - w + cx, y + h}, {x - w, y + h - cy}, {x - w, y - h + cy},
	}
}

// pyramid: a stepped mass, its gatehouse and the vaulted passage.
func (b *gateBuilder) pyramid() {
	const (
		half, floor, spring, back = .212, .262, .59, 1.40 // the passage
		top                       = .81                   // of what the arch is cut out of
		house                     = .515
	)
	inside := gateCode(10, gateFront)
	// The gatehouse round the passage: what looks into it is the vault.
	b.box(4, -house, house, top, 1.036, .30, 1.42)
	b.arch(gateCode(4, gateFront), inside, half, spring, half, top, .30, back, 24)
	for _, sg := range [2]float64{-1, 1} {
		outline := [][2]float64{{sg * half, 0}, {sg * house, 0}, {sg * house, top}, {sg * half, top}}
		b.extrude(gateCode(4, gateFront), outline, .30, 1.42, func(dx, dy float64) int {
			if dy < 0 { // down the passage's wall
				return inside
			}
			return upright(4)(dx, dy)
		})
	}
	b.extrude(gateCode(4, gateFront), rectangle(-half, half, 0, floor), .30, back, always(inside))
	b.extrude(inside, rectangle(-half, half, 0, top), back, 1.42, always(gateHidden))

	b.slab(5, .555, 1.035, 1.08, .226, 1.40)
	b.slab(5, .539, .853, .88, .242, 1.41)
	b.pair(6, .333, .506, 0, .875, .233, 1.08)
	b.pair(5, .307, .542, .843, .892, .206, .53)
	b.pair(5, .323, .526, 0, .215, .184, .52)
	b.pair(7, .578, 1.437, .102, .39, .234, .86)
	for j := range 5 {
		n := float64(j)
		b.slab(8, .46-n*.029, 0, stairRise*(n+1), .003+n*.06, .318)
	}
	b.slab(9, .182, 1.295, 1.64, 1.24, 2)
	// Each course returns round the corner. The passage runs through the low
	// ones, inside the gatehouse.
	// Each one sits a little in the one under it: what they hide of each other
	// is then cut away for good (worldClipHidden).
	const courses, seat = 27, .001
	for j := range courses {
		n := float64(j)
		y, width, z0, z1 := n*courseRise, 2-n*courseInset, .339+n*.0605, 4-n*.068
		if y < top {
			b.pair(1, house-.01, width, y-seat, y+courseRise, z0, z1)
			continue
		}
		b.slab(1, width, y-seat, y+courseRise, z0, z1)
	}
}

// clockTower: a keep between two low wings, its clock and its porch.
func (b *gateBuilder) clockTower() {
	b.slab(1, 1.926, 0, .596, .766, 4)
	b.slab(2, 1.922, .591, .622, .702, 4)
	b.slab(3, 1.905, .621, .651, .822, 3.89)
	b.slab(4, .655, 0, 1.496, .434, 3.57)
	b.slab(8, .589, 1.48, 1.667, .45, 3.58)
	b.slab(8, .585, 1.647, 1.674, .407, 3.65)
	b.gable(10, 0, 1.525, .302, .324, .355, 3.65)
	b.slab(5, .587, .636, .709, .148, .65)
	b.slab(11, .329, 0, .075, .285, .78)
	b.slab(11, .358, 0, .034, .15, .41)
	b.pair(12, 1.664, 1.971, 0, .621, .486, 1.093)
	b.pair(12, 1.648, 1.985, .58, .641, .445, 1.121)
	b.pair(12, 1.655, 1.982, 0, .086, .411, 1.163)
	b.pair(13, .397, .668, 0, 1.448, .287, .861)
	b.pair(13, .43, .577, 0, .66, .163, .44)
	b.pair(13, .404, .591, 0, .082, .13, .521)
	b.pair(13, .408, .591, .62, .696, .121, .514)
	b.pair(13, .381, .698, 1.388, 1.468, .222, .91)
	for _, sg := range [2]float64{-1, 1} {
		b.gable(10, sg*1.803, .631, .179, .081, .40, 1.139)
		b.gable(10, sg*.503, 1.45, .185, .296, .182, .94)
	}
	// The lamp: a bronze cap, tapered glazing and a foot, on its bracket.
	for i, r := range [...]float64{.018, .044, .036, .039, .042, .044, .013} {
		y := .337 + .025*float64(i)
		b.pair(15, lampAcross-r, lampAcross+r, y, y+.025, lampDepth-r, lampDepth+r)
	}
	b.pair(15, .501, .517, .339, .362, .126, .216)
	for i := range 4 { // buttresses along the hall
		z := 1.18 + .54*float64(i)
		b.pair(16, .646, .699, .61, 1.477, z, z+.071)
		b.pair(16, .645, .72, 1.348, 1.401, z-.016, z+.084)
	}
	b.drum(gateCode(17, gateFront), gateCode(23, gateFront), 0, dialHeight, .311, .315, .456, 48)
	// The porch's arch, and the jambs under it.
	const half, spring, rise = .345, .259, .345 / 1.164
	front, soffit := gateCode(18, gateFront), gateCode(19, gateFront)
	b.arch(front, soffit, half, spring, rise, .655, .232, .434, 32)
	for _, sg := range [2]float64{-1, 1} {
		b.extrude(front, [][2]float64{{sg * half, 0}, {sg * .465, 0}, {sg * .465, .655}, {sg * half, .655}}, .232, .434, func(_, dy float64) int {
			if dy < 0 {
				return soffit
			}
			return gateHidden
		})
	}
	// The caps, turned to the painted outline.
	cap := gateCode(20, gateFront)
	b.finial(cap, 0, 1.78, .40, [][2]float64{{.062, 0}, {.039, .05}, {.034, .07}, {.022, .096}, {.037, .12}, {.022, .134}, {.011, .16}, {.001, .196}})
	for _, sg := range [2]float64{-1, 1} {
		b.finial(cap, sg*.5, 1.699, .235, [][2]float64{{.039, 0}, {.030, .03}, {.018, .058}, {.028, .092}, {.016, .108}, {.006, .134}, {.001, .16}})
		b.finial(cap, sg*1.801, .657, .45, [][2]float64{{.075, 0}, {.034, .036}, {.018, .05}, {.026, .074}, {.011, .096}, {.001, .128}})
	}
}

// sunGate: the ceremonial court of the Solstice, its calendar and its jewels.
func (b *gateBuilder) sunGate() {
	// The battered walls stop at the passage, which runs in to the sealed door.
	const passage, batter = .5, .349
	wall := func(mat int, z, breadth, y0, y1 float64) {
		for _, sg := range [2]float64{-1, 1} {
			b.extrude(gateCode(mat, gateFront), [][2]float64{{sg * passage, y0}, {sg * (breadth - batter*y0), y0}, {sg * (breadth - batter*y1), y1}, {sg * passage, y1}}, z, 4, upright(mat))
		}
	}
	wall(1, .762, 1.951, .05, 1.322)
	wall(2, .65, 2, .12, 1.295)
	wall(2, .581, 2.003, 1.217, 1.298)
	b.slab(3, 1.286, 1.252, 1.386, .669, 3.776)
	b.slab(4, 1.156, 1.3, 1.548, .637, 3.545)
	b.slab(4, .74, 1.444, 1.624, .738, 3.482)
	b.slab(4, .55, 1.552, 1.777, .84, 3.381)
	b.slab(5, 2, 0, .142, .331, 4)
	b.slab(6, .928, .131, .207, .36, 1.76)
	for i := range 5 {
		n := float64(i)
		b.slab(7, .907-.029*n, 0, .0416*(n+1), .006+.092*n, .519)
	}
	b.pair(8, .444, 1.042, .128, 1.393, .466, 1.32)
	b.pair(9, .87, 1.174, .14, 1.635, .264, 1.38)
	b.pair(5, .907, 1.32, 0, .142, .1, .331) // the pedestals' footing
	b.pair(10, .99, 1.275, .119, .453, .134, .867)
	b.pair(12, .963, 1.287, .36, railHigh, .075, .84)
	b.pair(11, .852, 1.145, 1.291, 1.498, .199, .881)
	b.pair(11, .811, 1.167, 1.575, 1.69, .156, 1.369)
	b.pair(13, .44, .588, .181, 1.377, .346, 1.424)
	b.pair(13, .43, .607, 1.345, 1.405, .293, .77)
	b.pair(14, .682, .742, .209, 1.413, .414, .487) // the rod the jewels hang on, and its blocks
	for _, y := range [...][2]float64{{.209, .283}, {.751, .815}, {1.297, 1.347}} {
		b.pair(14, .665, .757, y[0], y[1], .392, .48)
	}
	// The passage and its door.
	b.slab(15, .446, 0, 1.343, 1.28, 3.68)
	b.pair(13, .438, .563, .179, 1.409, .468, 1.32)
	b.pair(16, .431, .521, .178, 1.366, .904, .98)
	b.slab(16, .578, 1.297, 1.38, .47, 1.41)
	b.calendar(0, sunHeight)
	for _, sg := range [2]float64{-1, 1} {
		for _, y := range [2]float64{jewelLow, jewelHigh} {
			b.mountedJewel(sg*jewelAcross, y)
		}
	}
}

// calendar is a stepped drum held off the lintel. The painting lies on it
// once: each ring shows its own band, the rest is under the ring before it.
func (b *gateBuilder) calendar(x, y float64) {
	front, rim := gateCode(21, gateFront), gateCode(21, gateFlank)
	rings := [...]struct {
		r     float64
		sides int
	}{{.078, 24}, {.155, 32}, {.235, 40}, {.374, 56}}
	for i, ring := range rings {
		z := sunFront + sunStep*float64(i)
		b.drum(front, rim, x, y, ring.r, z, z+sunStep, ring.sides)
	}
	const body, back = sunFront + sunStep*float64(len(rings)), .432
	b.drum(front, rim, x, y, .408, body, back, 56)
	b.drum(rim, rim, x, y, .2, back, .66, 24)
	// The four pointers over the rings, and the stud at the foot of each.
	const bar, tail, over = .031, .24, .186
	for _, r := range [...][4]float64{{-.451, -tail, -bar, bar}, {tail, .451, -bar, bar}, {-bar, bar, tail, .408}, {-bar, bar, -.42, -tail}} {
		b.extrude(front, rectangle(x+r[0], x+r[1], y+r[2], y+r[3]), over, body+sunStep, always(rim))
	}
	for _, at := range [...][2]float64{{-.25, 0}, {.25, 0}, {0, .223}, {0, -.223}} {
		b.drum(front, rim, x+at[0], y+at[1], .037, over-.022, over+.044, 16)
	}
}

// mountedJewel is a cut stone in a bronze frame, both to the painting's lines.
func (b *gateBuilder) mountedJewel(x, y float64) {
	const wall = .466
	frame := gateCode(24, gateFlank)
	b.extrude(gateCode(24, gateFront), octagon(x, y, .122, .149, .073, .075), jewelFace, wall, always(frame))
	table := [][2]float64{{x, y - .072}, {x + .040, y - .037}, {x + .040, y + .044}, {x, y + .074}, {x - .040, y + .044}, {x - .040, y - .037}}
	b.jewel(gateCode(22, gateFront), octagon(x, y, .0845, .1125, .05, .053), table, jewelFace, jewelFace-.045)
}
