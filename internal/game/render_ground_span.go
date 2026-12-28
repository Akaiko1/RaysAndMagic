package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// groundSpan bounds a tile rectangle in camera space. The horizontal interval
// is in normalized perspective coordinates, before optional Panini projection.
type groundSpan struct {
	left, right, near, far float64
}

// Reject only if every corner misses the same frustum plane. A long lane can
// cross the entire screen with neither end in view. Retain the near portion
// for the edge painter even if the floor itself is below the screen.
func (r *Renderer) groundSpan(rect [4]int, pad, ts, limit float64) (groundSpan, bool) {
	return r.groundAreaSpan([4]float64{float64(rect[0]) - pad, float64(rect[1]) - pad, float64(rect[2]+1) + pad, float64(rect[3]+1) + pad}, ts, limit)
}

// groundAreaSpan is groundSpan of any rectangle, its two corners in tiles.
func (r *Renderer) groundAreaSpan(area [4]float64, ts, limit float64) (groundSpan, bool) {
	s := groundSpan{left: 1, right: -1, near: limit}
	var left, right bool
	for _, x := range [2]float64{area[0], area[2]} {
		for _, y := range [2]float64{area[1], area[3]} {
			u, z, ok := r.game.renderHelper.cameraSpaceXY(x*ts, y*ts)
			if !ok {
				return groundSpan{}, false
			}
			s.near, s.far = min(s.near, z), max(s.far, z)
			left, right = left || u >= -z, right || u <= z
			if z > 0 {
				s.left, s.right = min(s.left, u/z), max(s.right, u/z)
			}
		}
	}
	if s.near <= 0 {
		// At a camera-plane crossing a projected edge can run to infinity.
		s.left, s.right = -1, 1
	}
	return s, s.far > 0 && s.near < limit && left && right
}

// floorViewport is the part of the 3D view the floor covers: height is the row
// it ends at.
type floorViewport struct {
	width, height, horizon, rowFactor float64
	projection                        paniniProjection
}

// Clip just the rasterized quad. All material coordinates still come from
// the original floor ray. Panini is monotone in X and magnifies vertical
// distances most at the center. Leave one pixel for float32 rounding.
func (v floorViewport) clip(s groundSpan, limit float64, quad []ebiten.Vertex) bool {
	top := max(v.horizon, math.Floor(v.horizon+v.rowFactor/min(s.far, limit))-1)
	if top >= v.height {
		return false
	}
	bottom := v.height
	if s.near > 0 {
		bottom = min(bottom, math.Ceil(v.projection.presentedY(v.width/2, v.horizon+v.rowFactor/s.near))+1)
	}
	left, _ := v.projection.presentedPoint((1+max(-1., s.left))*v.width/2, v.horizon)
	right, _ := v.projection.presentedPoint((1+min(1., s.right))*v.width/2, v.horizon)
	x0, x1 := float32(max(0., math.Floor(left)-1)), float32(min(v.width, math.Ceil(right)+1))
	quad[0].DstX, quad[0].DstY = x0, float32(top)
	quad[1].DstX, quad[1].DstY = x1, float32(top)
	quad[2].DstX, quad[2].DstY = x0, float32(bottom)
	quad[3].DstX, quad[3].DstY = x1, float32(bottom)
	return true
}
