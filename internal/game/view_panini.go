package game

import "math"

// Panini uses x = sin(theta)/(d+cos(theta)). Normalizing at the original
// horizontal FOV endpoints keeps both side rays. Its vertical scale is >= 1
// throughout the frame, so no overscan buffer or corner filling is needed.
// The center grows and loses some vertical coverage; the horizon stays fixed.
type paniniProjection struct {
	center, horizon, focal, distance, scale float64
}

func (g *MMGame) widePaniniProjection() paniniProjection {
	if !g.combatPreferences.WideView || g.combatPreferences.PaniniDisabled || g.config.Graphics.View.WidePaniniDistance == 0 {
		return paniniProjection{}
	}
	return newPaniniProjection(float64(g.worldWidth())/2, g.viewHorizon(), g.viewFocal(), g.config.Graphics.View.WidePaniniDistance)
}

// newPaniniProjection is the projection of a view whose centre column is
// center, with its horizon row, focal length in pixels and Panini distance;
// its scale keeps the view's side rays where perspective puts them.
func newPaniniProjection(center, horizon, focal, distance float64) paniniProjection {
	return paniniProjection{center, horizon, focal, distance, 1 + distance*math.Hypot(1, center/focal)}
}

// sourcePoint maps a displayed pixel into the perspective coordinates used by
// visibility and picking. Keep this mapping in sync with panini.kageinc; input
// never reads pixels from GPU.
func (p paniniProjection) sourcePoint(x, y float64) (float64, float64) {
	if p.distance == 0 {
		return x, y
	}
	v := (x - p.center) / (p.focal * p.scale)
	d2 := p.distance * p.distance
	s := (1 + p.distance*math.Sqrt(1+(1-d2)*v*v)) / (p.scale * (1 - d2*v*v))
	return p.at(x, y, s)
}

// presentedY is used by held-target visibility: a perspective column can still
// have a visibility entry after its whole sprite has left the displayed view.
func (p paniniProjection) presentedY(x, y float64) float64 {
	if p.distance == 0 {
		return y
	}
	return p.row(y, p.columnMagnification(x))
}

// uiToViewPoint is UI point (x, y) in the pixels of the 3D view as it is shown;
// inside is false outside the window.
func (g *MMGame) uiToViewPoint(x, y int) (vx, vy float64, inside bool) {
	vx = (float64(x) + 0.5) * float64(g.worldWidth()) / float64(g.config.GetScreenWidth())
	vy = (float64(y) + 0.5) * float64(g.worldHeight()) / float64(g.config.GetScreenHeight())
	return vx, vy, x >= 0 && y >= 0 && x < g.config.GetScreenWidth() && y < g.config.GetScreenHeight()
}

func (g *MMGame) uiToScenePoint(x, y int) (int, int) {
	sx, sy, inside := g.uiToViewPoint(x, y)
	// Do not warp outside-window input back into the frame near the inverse
	// projection's asymptote. HUD ownership is resolved in UI coordinates first.
	if !inside {
		return -1, -1
	}
	if g.gameLoop != nil {
		sx, sy = g.gameLoop.worldProjection.sourcePoint(sx, sy)
	}
	return int(sx), int(sy)
}

// presentedPoint projects geometry before rasterization; textures and procedural
// materials are then evaluated at the final pixel density.
func (p paniniProjection) presentedPoint(x, y float64) (float64, float64) {
	if p.distance == 0 {
		return x, y
	}
	return p.at(x, y, p.columnMagnification(x))
}

// at scales point (x, y) by scale about the centre column and the horizon:
// the one Panini map, forward with a column's magnification and back with
// its reciprocal.
func (p paniniProjection) at(x, y, scale float64) (float64, float64) {
	return p.center + (x-p.center)*scale, p.row(y, scale)
}

// row is at's row alone.
func (p paniniProjection) row(y, scale float64) float64 {
	return rowAbout(p.horizon, y, scale)
}

// rowAbout scales row y's distance from the horizon.
func rowAbout(horizon, y, scale float64) float64 {
	return horizon + (y-horizon)*scale
}

// sourceColumns maps displayed columns left and right to perspective columns.
// Panini moves a column by the same amount on every row.
func (p paniniProjection) sourceColumns(left, right float64) (float64, float64) {
	l, _ := p.sourcePoint(left, 0)
	r, _ := p.sourcePoint(right, 0)
	return l, r
}

// coveredColumns are the first and last perspective columns that the stretch
// left..right shows in: those drawn under the displayed pixels it covers any
// part of, and those whose centres it covers. width is how many of those pixels
// it takes: a Panini pixel near the sides of the view is wider than a column, so
// the stretch's last column may lie under none.
func (p paniniProjection) coveredColumns(left, right float64) (first, last int, width float64) {
	if p.distance == 0 {
		return int(math.Floor(left)), int(math.Ceil(right)) - 1, right - left
	}
	// A pixel centre this close to a column's side may fall into the next one.
	const rounding = 0.01
	from, to := p.framePoint(left), p.framePoint(right)
	a, b := p.sourceColumns(math.Floor(from)+0.5, math.Ceil(to)-0.5)
	first, last = int(math.Floor(a-rounding)), int(math.Floor(b+rounding))
	return min(first, int(math.Ceil(left-0.5))), max(last, int(math.Floor(right-0.5))), to - from
}

// framePoint is the displayed X of perspective column x. Past the frame's
// side Panini stops it a pixel out: its inverse map holds only inside.
func (p paniniProjection) framePoint(x float64) float64 {
	if p.distance == 0 {
		return x
	}
	presented, _ := p.presentedPoint(min(max(x, -1), 2*p.center+1), p.horizon)
	return presented
}

// sourceEdgeY is the perspective Y that every source column in [left, right]
// presents at displayY or further inside the frame. Panini moves points away
// from the horizon, most in the column nearest the centre, so a world overlay
// held at a screen edge has to clamp against this rather than the edge.
func (p paniniProjection) sourceEdgeY(left, right, displayY float64) float64 {
	if p.distance == 0 {
		return displayY
	}
	return p.sourceRow(min(max(p.center, left), right), displayY)
}

// sourceRows is the perspective rows some column in [left, right] presents
// inside display rows [0, height]: those of the column farthest from the
// centre, which Panini magnifies least.
func (p paniniProjection) sourceRows(left, right, height float64) (top, bottom float64) {
	if p.distance == 0 {
		return 0, height
	}
	far := left
	if math.Abs(right-p.center) > math.Abs(left-p.center) {
		far = right
	}
	return p.sourceRow(far, 0), p.sourceRow(far, height)
}

// sourceRow is the perspective row that column x presents at displayY.
func (p paniniProjection) sourceRow(x, displayY float64) float64 {
	return p.row(displayY, 1/p.columnMagnification(x))
}

// columnMagnification owns the forward Panini scale used by geometry, cached
// columns and held-target visibility. The inverse also lives in panini.kageinc.
func (p paniniProjection) columnMagnification(x float64) float64 {
	if p.distance == 0 {
		return 1
	}
	return p.scale / (1 + p.distance*math.Hypot(1, (x-p.center)/p.focal))
}
