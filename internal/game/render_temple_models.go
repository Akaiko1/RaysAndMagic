package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/mathutil"
)

// The ruins' stands: one body of worn steps, a jade drum between a gilt plinth
// and a gilt hoop, and a stone edge, and what is sunk in its top. Units are
// tiles at the model's own size class.
//
// The storeys meet at level planes, and every ring turns a flat facet to the
// axes and the diagonals: along those planes the face tree parts the storeys
// and what stands on them with few cuts. A part that bites into its neighbour
// costs many.
type templeBody struct {
	drum float64 // the drum's radius
	hi   float64 // the hoop's underside, where the drum ends
}

const (
	templeSides  = 24
	templeDrumLo = .104 // the plinth's top, where the drum starts
	// What stands out from the drum, and how far over it each storey lies.
	templeEdgeOut = .068 // the hoop, the widest of what the drum carries
	templeTopOut  = .048 // the top, inside its stone edge
	templeTopUp   = .056
	templeRim     = .014 // a well's gilt rim
)

var templeJadeRGB = [3]int{52, 98, 80}

func (t templeBody) top() float64  { return t.hi + templeTopUp }
func (t templeBody) topR() float64 { return t.drum + templeTopOut }

// facetAngle is the angle of corner k of a ring of sides facets, one of which
// faces along the x axis.
func facetAngle(k, sides int) float64 {
	return mathutil.RingAngle(2*k+1, 2*sides)
}

// band turns the line p-q of (radius, z) about the axis through x, y and lays
// a material on it: around counts its units along the ring, v0 to v1 run from
// p to q. A radius of 0 closes the ring to a point.
func (b *worldModelBuilder) band(x, y float64, p, q [2]float64, around, v0, v1 float64, col [3]int, mat, sides int) {
	at := func(k int, rz [2]float64) worldModelPoint {
		sn, cs := math.Sincos(facetAngle(k, sides))
		return worldModelPoint{x + rz[0]*cs, y + rz[0]*sn, rz[1]}
	}
	for i := range sides {
		u0, u1 := around*(float64(i)+.5)/float64(sides), around*(float64(i)+1.5)/float64(sides)
		b.surfaceQuad([4]worldModelPoint{at(i, p), at(i+1, p), at(i+1, q), at(i, q)}, [4][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}, col, mat)
	}
}

// socketFaces marks the faces built since from as lit by what lies in a
// socket; dark is the share of their colour they keep while it is empty.
func (b *worldModelBuilder) socketFaces(from, socket int, dark float32) {
	for i := from; i < len(b.triangles); i++ {
		b.triangles[i].socket, b.triangles[i].dark = int8(socket+1), dark
	}
}

func shadeRGB(c [3]int, k float64) [3]int {
	for i := range c {
		c[i] = max(0, min(255, int(float64(c[i])*k)))
	}
	return c
}

// build sets the body on the ground, all but its top.
func (t templeBody) build(b *worldModelBuilder, stone, gold [3]int) {
	ring := func(p, q [2]float64, around, v0, v1 float64, col [3]int, mat int) {
		p[0], q[0] = p[0]+t.drum, q[0]+t.drum
		b.band(0, 0, p, q, around, v0, v1, col, mat, templeSides)
	}
	// Trodden earth and stones gathered against the lower step.
	ring([2]float64{.151, .003}, [2]float64{.106, .003}, 0, 0, 0, [3]int{40, 38, 24}, worldStone)
	for i, facet := range []int{1, 5, 9, 14, 18, 21} {
		s := float64(i)
		sn, cs := math.Sincos(mathutil.RingAngle(facet, templeSides))
		r := t.drum + .154
		b.propRock(r*cs, r*sn, .024+.012*math.Abs(math.Sin(s*2.1)), .022+.018*math.Abs(math.Cos(s*1.7)), s, [3]int{112, 118, 78})
	}
	// Whole blocks and ticks go round each storey, so many to its girth.
	blocks, slabs, beads, ticks, kerbs := math.Round(36.7*(t.drum+.116)), math.Round(34.5*(t.drum+.061)), math.Round(98.5*(t.drum+.032)), math.Round(130*(t.drum+.056)), math.Round(64*(t.drum+.064))
	lo, hi := templeDrumLo, t.hi
	ring([2]float64{.116, .003}, [2]float64{.110, .048}, blocks, 0, .999, stone, worldTempleStone)
	ring([2]float64{.110, .048}, [2]float64{.051, .048}, blocks, 1, 1.999, shadeRGB(stone, .96), worldTempleStone)
	ring([2]float64{.061, .048}, [2]float64{.056, .094}, slabs, 2, 2.999, shadeRGB(stone, 1.04), worldTempleStone)
	ring([2]float64{.056, .094}, [2]float64{.020, .094}, slabs, 3, 3.999, stone, worldTempleStone)
	ring([2]float64{.032, .094}, [2]float64{.030, lo}, beads, .3, .95, gold, worldTempleGold)
	ring([2]float64{.030, lo}, [2]float64{-.008, lo}, beads, .95, .1, gold, worldTempleGold)
	b.band(0, 0, [2]float64{t.drum, lo}, [2]float64{t.drum, hi}, 4, 0, .999, templeJadeRGB, worldTempleJade, templeSides)
	// The hoop and the stone edge over it swell and draw in as one solid.
	ring([2]float64{-.008, hi}, [2]float64{.056, hi}, ticks, 0, .1, gold, worldTempleGold)
	ring([2]float64{.056, hi}, [2]float64{templeEdgeOut, hi + .022}, ticks, .1, .666, gold, worldTempleGold)
	ring([2]float64{templeEdgeOut, hi + .022}, [2]float64{.064, hi + .034}, ticks, .666, .999, gold, worldTempleGold)
	ring([2]float64{.064, hi + .034}, [2]float64{.058, hi + .048}, kerbs, 4, 4.7, stone, worldTempleStone)
	ring([2]float64{.058, hi + .048}, [2]float64{templeTopOut, t.top()}, kerbs, 4.7, 4.999, shadeRGB(stone, 1.1), worldTempleStone)
}

// well sinks a bowl with a gilt rim into a top at height z, its floor at foot,
// in so many steps of its profile; what fills it lights it.
func (b *worldModelBuilder) well(x, y, z, r, foot float64, socket int, tint, gold [3]int, steps, sides int) {
	lip := r - .006
	b.band(x, y, [2]float64{r + templeRim + .004, z}, [2]float64{r + templeRim - .004, z + .013}, math.Round(174*r), 0, .999, gold, worldTempleGold, sides)
	b.band(x, y, [2]float64{r + templeRim - .004, z + .013}, [2]float64{lip, z}, math.Round(174*r), .75, .45, shadeRGB(gold, .8), worldTempleGold, sides)
	from, bowl := len(b.triangles), [2]float64{lip, z}
	for i := range steps {
		sn, cs := math.Sincos(math.Pi / 2 * float64(i+1) / float64(steps))
		next := [2]float64{max(0, lip*cs), z + (foot-z)*sn}
		b.band(x, y, bowl, next, 0, 0, 0, shadeRGB(tint, .46+.46*float64(i)/float64(steps-1)), worldSand, sides)
		bowl = next
	}
	b.socketFaces(from, socket, .18)
}

// face is a flat frame on the drum's facet at this angle: side along it, out
// from it.
func (t templeBody) face(angle float64) func(side, z, out float64) worldModelPoint {
	sn, cs := math.Sincos(angle)
	return func(side, z, out float64) worldModelPoint {
		r := t.drum*math.Cos(math.Pi/templeSides) + out
		return worldModelPoint{r*cs - side*sn, r*sn + side*cs, z}
	}
}

// medallion is the cut stone in its gilt frame on the drum, w and h half its
// width and height; what fills the socket lights it.
func (t templeBody) medallion(b *worldModelBuilder, angle, w, h float64, socket int, tint, gold [3]int) {
	face := t.face(angle)
	middle := (templeDrumLo + t.hi) / 2
	// The frame starts where the drum curves away behind its sides.
	back := math.Sqrt(t.drum*t.drum-w*w) - t.drum
	ring := func(shape [][2]float64, w, h, out float64) []worldModelPoint {
		points := make([]worldModelPoint, len(shape))
		for i, c := range shape {
			points[i] = face(c[0]*w, middle+c[1]*h, out)
		}
		return points
	}
	wall := func(p, q []worldModelPoint, v0, v1 float64, col [3]int) {
		for i := range p {
			j := (i + 1) % len(p)
			b.surfaceQuad([4]worldModelPoint{p[i], p[j], q[j], q[i]}, [4][2]float64{{.2, v0}, {.8, v0}, {.8, v1}, {.2, v1}}, col, worldTempleGold)
		}
	}
	octagon := [][2]float64{{1, -.45}, {1, .45}, {.55, 1}, {-.55, 1}, {-1, .45}, {-1, -.45}, {-.55, -1}, {.55, -1}}
	outer, lip, inner, bed := ring(octagon, w, h, back), ring(octagon, w-.002, h-.002, .012), ring(octagon, w-.011, h-.011, .017), ring(octagon, w-.015, h-.015, .017)
	wall(outer, lip, .35, .5, shadeRGB(gold, .8))
	wall(lip, inner, .6, .95, gold)
	// The groove round the stone is flat and dark: its plane parts the stone
	// from the frame, so the face tree cuts neither.
	wall(inner, bed, .3, .1, shadeRGB(gold, .42))
	for i := 1; i+1 < len(bed); i++ {
		b.triangle(bed[0], bed[i], bed[i+1], shadeRGB(tint, .10), worldStone, 1)
	}
	hexagon := [][2]float64{{1, -.5}, {1, .5}, {0, 1}, {-1, .5}, {-1, -.5}, {0, -1}}
	girdle, table := ring(hexagon, w-.017, h-.016, .017), ring(hexagon, (w-.017)*.53, (h-.016)*.61, .029)
	from := len(b.triangles)
	// Each facet by how it takes the light, and how white its glint is.
	for i, lit := range [][2]float64{{.50, 0}, {.92, .10}, {1.18, .55}, {.74, .16}, {.36, 0}, {.24, 0}} {
		j := (i + 1) % len(hexagon)
		b.surfaceQuad([4]worldModelPoint{girdle[i], girdle[j], table[j], table[i]}, [4][2]float64{}, shadeRGB(tint, .86*lit[0]), worldSand)
		glint := shadeRGB(tint, .86*(.62+.42*lit[0]))
		for c := range glint {
			glint[c] += int(float64(235-min(235, glint[c])) * lit[1])
		}
		b.surfaceTriangle([3]worldModelPoint{face(0, middle, .030), table[i], table[j]}, [3][2]float64{}, glint, worldSand)
	}
	b.socketFaces(from, socket, .58)
}

// pilaster stands on the drum between two medallions: an engraved post
// between a foot and a head.
func (t templeBody) pilaster(b *worldModelBuilder, angle, half float64, gold [3]int) {
	face := t.face(angle)
	// Plain metal lies between the engraved ticks, clear of the creases.
	plain := [4][2]float64{{.35, .45}, {.65, .45}, {.65, .85}, {.35, .85}}
	engraved := [4][2]float64{{.5, .16}, {3.5, .16}, {3.5, .72}, {.5, .72}}
	block := func(half, lo, hi, out float64, front [4][2]float64, col [3]int) {
		foot := [4]worldModelPoint{face(-half, lo, 0), face(-half, lo, out), face(half, lo, out), face(half, lo, 0)}
		head := [4]worldModelPoint{face(-half, hi, 0), face(-half, hi, out), face(half, hi, out), face(half, hi, 0)}
		for i := range 3 {
			uv := plain
			if i == 1 {
				uv = front
			}
			b.surfaceQuad([4]worldModelPoint{foot[i], foot[i+1], head[i+1], head[i]}, uv, col, worldTempleGold)
		}
		b.surfaceQuad(head, plain, col, worldTempleGold)
		b.surfaceQuad([4]worldModelPoint{foot[3], foot[2], foot[1], foot[0]}, plain, col, worldTempleGold)
	}
	foot, head := templeDrumLo+.026, t.hi-.024
	block(half, templeDrumLo, foot, .030, plain, shadeRGB(gold, .92))
	block(half-.008, foot, head, .023, engraved, shadeRGB(gold, 1.12))
	block(half, head, t.hi, .030, plain, shadeRGB(gold, 1.05))
}

// The stand holds one figure over one well: a slim body and four gilt claws
// rising round the well from its pilasters. At the small_prop size class.
const (
	standHeight = .50 // the claws' tips
	standWellR  = .115
)

var standBody = templeBody{drum: .150, hi: .312}

// The wide stand holds a level disc over a broad shallow basin, low enough for
// the party to look down on it. At the tiny_prop size class.
const (
	wideStandHeight = .30
	wideStandWellR  = .215
)

var wideStandBody = templeBody{drum: .285, hi: .194}

// gem is the colour of what floats over the stand: its well and its cut
// stones are of it.
func buildStandModel(spec character.NPCPropModel, gem [3]int) *propModel {
	b := &worldModelBuilder{}
	t, gold := standBody, spec.Trim
	t.build(b, spec.Body, gold)
	z := t.top()
	// The top is one level gilt collar: its plane parts what stands on it.
	b.band(0, 0, [2]float64{t.topR(), z}, [2]float64{standWellR + templeRim, z}, 32, .2, .8, gold, worldTempleGold, templeSides)
	b.well(0, 0, z, standWellR, z-.075, 0, gem, gold, 4, 16)
	for i := range 4 {
		angle := mathutil.RingAngle(i, 4)
		t.medallion(b, angle, .058, .090, 0, gem, gold)
		t.pilaster(b, angle+math.Pi/4, .030, gold)
		b.standClaw(angle+math.Pi/4, t, standHeight, gold)
	}
	return &propModel{height: standHeight, base: b.triangles, layered: true}
}

// standClaw is one gilt claw standing on the top at its edge, bowed outwards
// and drawn in to a point at height tip.
func (b *worldModelBuilder) standClaw(angle float64, t templeBody, tip float64, gold [3]int) {
	sn, cs := math.Sincos(angle)
	// Out from the axis, height, half the width and half the depth.
	edge, z, up := t.topR(), t.top(), tip-t.top()
	rings := [...][4]float64{
		{edge - .017, z, .026, .017},
		{edge + .016, z + up*.23, .021, .014},
		{edge + .024, z + up*.55, .016, .012},
		{edge + .006, z + up*.82, .010, .009},
		{edge - .026, tip, .002, .002},
	}
	// Its back is a ridge between two flanks, dark at their edges.
	section := [...][2]float64{{-1, .1}, {0, 1}, {1, .1}, {0, -1}}
	corners := func(c [4]float64) (p [len(section)]worldModelPoint) {
		for i, s := range section {
			out, side := c[0]+s[1]*c[3], s[0]*c[2]
			p[i] = worldModelPoint{out*cs - side*sn, out*sn + side*cs, c[1]}
		}
		return p
	}
	for k := range len(rings) - 1 {
		lo, hi := corners(rings[k]), corners(rings[k+1])
		u0, u1 := .5+1.2*float64(k), .5+1.2*float64(k+1)
		for i := range section {
			j := (i + 1) % len(section)
			across := [2]float64{.12, .95}
			if i%2 == 1 {
				across = [2]float64{.95, .12}
			}
			b.surfaceQuad([4]worldModelPoint{lo[i], lo[j], hi[j], hi[i]}, [4][2]float64{{u0, across[0]}, {u0, across[1]}, {u1, across[1]}, {u1, across[0]}}, shadeRGB(gold, 1.08), worldTempleGold)
		}
	}
}

func buildWideStandModel(spec character.NPCPropModel, gem [3]int) *propModel {
	b := &worldModelBuilder{}
	t, stone, gold := wideStandBody, spec.Body, spec.Trim
	t.build(b, stone, gold)
	z := t.top()
	const inlay = .268 // the gilt ring let into the top
	b.band(0, 0, [2]float64{t.topR(), z}, [2]float64{inlay, z}, 14, 5, 5.999, shadeRGB(stone, 1.06), worldTempleStone, templeSides)
	b.band(0, 0, [2]float64{inlay, z}, [2]float64{wideStandWellR + templeRim, z}, 49, .1, .8, gold, worldTempleGold, templeSides)
	b.well(0, 0, z, wideStandWellR, z-.036, 0, gem, gold, 7, templeSides)
	// The boss the disc hovers over stands in the basin.
	b.band(0, 0, [2]float64{.052, z - .036}, [2]float64{.036, z - .004}, 12, .2, .8, gold, worldTempleGold, 12)
	from := len(b.triangles)
	b.band(0, 0, [2]float64{.036, z - .004}, [2]float64{0, z + .004}, 0, 0, 0, gem, worldSand, 12)
	b.socketFaces(from, 0, .30)
	for i := range 4 {
		angle := mathutil.RingAngle(i, 4)
		t.medallion(b, angle, .052, .044, 0, gem, gold)
		t.pilaster(b, angle+math.Pi/4, .034, gold)
		b.standClaw(angle+math.Pi/4, t, wideStandHeight, gold)
	}
	return &propModel{height: wideStandHeight, base: b.triangles, layered: true}
}
