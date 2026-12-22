package game

import (
	"math"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// facetNear is how close to the eye, in tiles, a faceted solid is still drawn.
const facetNear = .08

// The axial stations of a six-sided solid are (height, radius, twist).
// Solids stand or fly in camera space, in tiles; project puts them on screen.
type spellFacet struct {
	p     [3]float64
	local [3]float64
	x, y  float64
}

func (b *magicBatch) facetedSolid(base, axis, right, side [3]float64, stations [][3]float64, roll, h, seed float64, project func(p [3]float64) (x, y float64), ink magicInk, tint int) {
	if h < .01 {
		return
	}
	var prev, row [6]spellFacet
	for n, station := range stations {
		for i := range row {
			angle := roll + station[2] + mathutil.RingAngle(i, len(row))
			w := station[1] * (.93 + .07*math.Sin(float64(i)*2.1+5*seed))
			z := station[0]
			if ink == fxGranite {
				w *= .80 + .32*spellRand(seed+float64(13*i+n))
				z += .16 * w * (spellRand(seed+float64(i+13*n)) - .5)
			}
			sn, cs := math.Sincos(angle)
			f := &row[i]
			for k := range f.p {
				f.p[k] = base[k] + axis[k]*z + w*(cs*right[k]+sn*side[k])
			}
			if ink != fxIceFace {
				// Local coordinates follow a rolling stone. Adjacent facets
				// sample the same strata at their shared vertices.
				u, v := math.Sincos(angle - roll)
				f.local = [3]float64{v * w, u * w, z}
			} else if f.p[2] < facetNear {
				return
			}
			if f.p[2] >= facetNear {
				f.x, f.y = project(f.p)
			}
		}
		if n > 0 {
			for i := range row {
				j := (i + 1) % len(row)
				b.solidTriangle(ink, tint, [3]spellFacet{prev[i], prev[j], row[j]}, h, seed+float64(i), project)
				b.solidTriangle(ink, tint, [3]spellFacet{prev[i], row[j], row[i]}, h, seed+float64(i)+.6, project)
			}
		}
		prev = row
	}
}

func (b *magicBatch) solidTriangle(ink magicInk, tint int, corners [3]spellFacet, h, seed float64, project func(p [3]float64) (x, y float64)) {
	points := corners[:]
	var clipped [4]spellFacet
	if min(corners[0].p[2], corners[1].p[2], corners[2].p[2]) < facetNear {
		points = clipNear(clipped[:0], points, facetNear, func(f spellFacet) float64 { return f.p[2] }, func(a, c spellFacet, t float64) spellFacet {
			for k := range a.p {
				a.p[k] += (c.p[k] - a.p[k]) * t
				a.local[k] += (c.local[k] - a.local[k]) * t
			}
			a.p[2] = facetNear
			a.x, a.y = project(a.p)
			return a
		})
		if len(points) < 3 {
			return
		}
	}
	area := 0.
	for i := 2; i < len(points); i++ {
		a, d, e := &points[0], &points[i-1], &points[i]
		area += (d.x-a.x)*(e.y-a.y) - (d.y-a.y)*(e.x-a.x)
	}
	if area >= -.012 {
		return
	}
	n := triangleNormal(corners[0].p, corners[1].p, corners[2].p)
	l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	if l <= 1e-9 {
		return
	}
	for i := range n {
		n[i] /= l
	}
	light := fxSaturate(.42 + .56*(-.51*n[0]-.78*n[1]-.37*n[2]))
	highlight := satDot(n)
	if ink == fxIceFace {
		col := mixColor([3]int{6, 40, 119}, [3]int{19, 143, 232}, min(1., light/.62))
		if light > .62 {
			col = mixColor(col, [3]int{172, 248, 255}, (light-.62)/.38)
		}
		rim := math.Pow(fxSaturate(1+n[2]), 2.5)
		col = mixColor(col, [3]int{216, 252, 255}, min(.7, .32*rim+.19*math.Pow(highlight, 12)))
		tint, highlight = fxRGB(col), 0
	}
	var verts [4]ebiten.Vertex
	for i, v := range points {
		u, w, phase := float64(i%2), float64(i/2), seed
		if ink == fxGranite || ink == fxJade {
			u, w, phase = v.local[0], v.local[1], v.local[2]
		}
		verts[i] = magicVertex(v.x, v.y, u, w, ink, tint, h, light, phase, highlight)
	}
	b.submit(ink, verts[:len(points)])
}
