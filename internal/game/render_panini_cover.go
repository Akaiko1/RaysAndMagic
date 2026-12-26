package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// coverIDStep places a cover vertex's fan/side id above the red and green
// bytes of its packed colour. The fraction of its material id holds the edge
// shade as coverShadeBase + coverShadeSpan*shade, clear of the id's rounding.
// world_material.kageinc declares all three.
const (
	coverIDStep    = 65536
	coverShadeBase = 0.125
	coverShadeSpan = 0.75
)

// Each grass tuft and root shadow consists of two transparent triangles.
// Keep their individual painter positions. A curved triangle fits inside
// one slightly enlarged chord triangle. The shader clips it to its original
// UV half and evaluates the material at the exact inverse-projected ray.
// Near cuts and ill-conditioned projections keep ordinary strip clipping.
func (p *paniniRasterizer) appendCoverTriangle(t *[3]ebiten.Vertex) bool {
	a, b, c := t[0], t[1], t[2]
	if max(a.Custom2, b.Custom2, c.Custom2) >= 1/worldModelNear {
		return false
	}
	pr := p.projection
	var x, y, screenX, screenY [3]float64
	for j, v := range t {
		x[j] = float64(v.DstX) - pr.center
		y[j] = float64(v.DstY) - pr.horizon
		scale := pr.columnMagnification(float64(v.DstX))
		screenX[j], screenY[j] = x[j]*scale, y[j]*scale
	}
	det := (x[1]-x[0])*(y[2]-y[0]) - (x[2]-x[0])*(y[1]-y[0])
	projected := (screenX[1]-screenX[0])*(screenY[2]-screenY[0]) - (screenX[2]-screenX[0])*(screenY[1]-screenY[0])
	if det == 0 {
		return true
	}
	if det*projected <= 0 {
		return false
	}

	// Reciprocal magnification is convex in x. Its chord error is bounded
	// by twice the midpoint error. Apply that bound to the barycentric
	// weights of the projection centre in the projected triangle.
	lo, hi := min(x[0], x[1], x[2]), max(x[0], x[1], x[2])
	gap := 1/pr.columnMagnification(pr.center+lo) + 1/pr.columnMagnification(pr.center+hi) - 2/pr.columnMagnification(pr.center+(lo+hi)*.5)
	extra := max(0., gap) * pr.columnMagnification(pr.center+min(max(lo, 0), hi))
	var sx, sy, sum float64
	for j := range t {
		k, l := (j+1)%3, (j+2)%3
		margin := max(0., (screenX[k]*screenY[l]-screenX[l]*screenY[k])/projected) * extra
		sum += margin
		sx += margin * screenX[j]
		sy += margin * screenY[j]
	}
	// Twice the linear span already covers four times the area. For
	// nearly edge-on or very wide faces the strip path costs less.
	if sum > 1 {
		return false
	}

	// The first UV is the integer fan offset. The shared diagonal has
	// u == v in fan-local coordinates. Colour and seed are exact bytes
	// and 16-bit fractions from projectEdge and auraHash respectively.
	fan := math.Round(float64(a.SrcX) / (worldUVScale * float64(a.Custom2)))
	id := 2*int(fan) + int(math.Round(float64(b.SrcY)/(worldUVScale*float64(b.Custom2))))
	if id < 0 || id >= 128 {
		return false
	}
	// Store RG and fan/side in 23 bits, blue and seed in 24. Mark this
	// layout with a negative red so ordinary strips still use normal tint.
	w := a
	w.ColorR = -1 - float32(id*coverIDStep+int(a.ColorR*255+.5)*256+int(a.ColorG*255+.5))
	w.ColorG = float32(int(a.ColorB*255+.5)*auraHashSteps) + a.Custom1*auraHashSteps
	w.Custom3 = float32(int(a.Custom3)) + coverShadeBase + coverShadeSpan*a.Custom0

	// Each of u/z, v/z and 1/z is affine in perspective space. Inverse
	// Panini scales both axes about the same anchor, so only its linear
	// part needs the per-pixel scale. Keep UVs local to avoid cancellation.
	type plane struct{ origin, dx, dy float64 }
	fit := func(f0, f1, f2 float64) plane {
		dx := ((f1-f0)*(y[2]-y[0]) - (f2-f0)*(y[1]-y[0])) / det
		dy := ((f2-f0)*(x[1]-x[0]) - (f1-f0)*(x[2]-x[0])) / det
		return plane{f0 - dx*x[0] - dy*y[0], dx, dy}
	}
	var u, v plane
	if id%2 == 1 {
		u = fit(0, float64(b.Custom2), 0)
		v = fit(0, float64(b.Custom2), float64(c.Custom2))
	} else {
		u = fit(0, float64(b.Custom2), float64(c.Custom2))
		v = fit(0, 0, float64(c.Custom2))
	}
	q := fit(float64(a.Custom2), float64(b.Custom2), float64(c.Custom2))
	w.Custom0, w.Custom1, w.Custom2 = float32(u.origin), float32(v.origin), float32(q.origin)
	base := uint32(len(p.vertices))
	for j := range t {
		w.DstX, w.DstY = float32(pr.center+screenX[j]*(1+sum)-sx), float32(pr.horizon+screenY[j]*(1+sum)-sy)
		px, py := float64(w.DstX)-pr.center, float64(w.DstY)-pr.horizon
		w.SrcX, w.SrcY = float32(worldUVScale*(u.dx*px+u.dy*py)), float32(worldUVScale*(v.dx*px+v.dy*py))
		w.ColorB = float32(q.dx*px + q.dy*py)
		p.vertices = append(p.vertices, w)
	}
	p.indices = append(p.indices, base, base+1, base+2)
	return true
}
