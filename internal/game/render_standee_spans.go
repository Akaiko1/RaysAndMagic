package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

type standeeProjection struct {
	horizon, heightScale, bottomScale float64
}

func (slab standeeSlab) projection(horizon float64) standeeProjection {
	return standeeProjection{horizon, slab.centerSize * slab.centerDepth, (slab.bottomY - horizon) * slab.centerDepth}
}

func (p standeeProjection) atInverseDepth(inv float64) (top, bottom, height float32) {
	height = float32(p.heightScale * inv)
	bottom = float32(p.horizon + p.bottomScale*inv)
	return bottom - height, bottom, height
}

// States separate hidden surfaces, clear columns and foreground wall clips.
type standeeClipState uint8

const (
	standeeClipHidden standeeClipState = iota
	standeeClipClear
	standeeClipWall
)

type standeeClipSample struct {
	state             standeeClipState
	top, inverseDepth float64
	pixel             float64 // zero for hard edges
}

// Fit the actual clip at each column, including inside long Panini runs.
// The caller samples columns directly so clear runs need no callback per pixel.
type standeeClipRun struct {
	start            int
	first            standeeClipSample
	stepTop, stepInv float64
}

func (run *standeeClipRun) extend(x int, next standeeClipSample) bool {
	if next.state != run.first.state || (next.pixel == 0) != (run.first.pixel == 0) {
		return false
	}
	if next.state != standeeClipWall {
		return true
	}
	if x == run.start+1 {
		run.stepTop, run.stepInv = next.top-run.first.top, next.inverseDepth-run.first.inverseDepth
		return true
	}
	offset := float64(x - run.start)
	topError := next.top - (run.first.top + run.stepTop*offset)
	invError := next.inverseDepth - (run.first.inverseDepth + run.stepInv*offset)
	// A hard edge can fall right on a sample. The clip at a soft edge
	// has slack for the curvature Panini gives it. Keep depth exact in both.
	tolerance := max(1e-7, next.pixel*wallClipSlack)
	return topError >= -tolerance && topError <= tolerance && invError >= -1e-12 && invError <= 1e-12
}

func (run standeeClipRun) emit(end int, emit func(int, int, standeeClipSample, standeeClipSample) bool) bool {
	// Two unequal samples cannot distinguish a slope from a wall corner.
	// Keep those columns separate until at least a third confirms the line.
	if end-run.start == 2 && (run.stepTop != 0 || run.stepInv != 0) {
		second := run.first
		second.top += run.stepTop
		second.inverseDepth += run.stepInv
		return emit(run.start, run.start+1, run.first, run.first) && emit(run.start+1, end, second, second)
	}
	left, right := run.first, run.first
	left.top -= 0.5 * run.stepTop
	left.inverseDepth -= 0.5 * run.stepInv
	right.top += (float64(end-run.start) - 0.5) * run.stepTop
	right.inverseDepth += (float64(end-run.start) - 0.5) * run.stepInv
	return emit(run.start, end, left, right)
}

// standeeWallCut is the screen X, between the centres of columns x and x+1,
// where a flat surface passes through the wall face behind both columns; inv
// and next are the surface's reciprocal depths there. Whole columns would move
// that edge in uneven steps as the party walks, and Panini widens each step.
//
// Reciprocal depth is affine in screen X, so one face shows as three columns
// in line. Every other edge stays on its column: past a wall's last whole column
// the wall draws its own end (wallEnd), and a mounted token's allowance is not
// affine.
func (r *Renderer) standeeWallCut(x int, inv, next float64) (float64, bool) {
	depths := r.game.depthBuffer
	if x < 0 || x+1 >= len(depths) || r.standeeWallOcclusion != (standeeWallOcclusion{}) ||
		standeeColumnOccluded(1/inv, depths[x], 0) == standeeColumnOccluded(1/next, depths[x+1], 0) {
		return 0, false
	}
	wall, wallNext := 1/depths[x], 1/depths[x+1]
	inLine := func(a, b, c float64) bool { return math.Abs(a-2*b+c) <= 1e-9*b }
	if !(x > 0 && inLine(1/depths[x-1], wall, wallNext)) && !(x+2 < len(depths) && inLine(wall, wallNext, 1/depths[x+2])) {
		return 0, false
	}
	gap, gapNext := inv-wall, next-wallNext
	return float64(x) + 0.5 + max(0, min(1, gap/(gap-gapNext))), true
}

// standeeColumnEdges are the sides of column x of a surface at the given depth
// there, moved to where the surface passes through a wall (standeeWallCut).
// The ends of the drawn columns lo..hi stay whole: another arm or half of the
// prop goes on from there and cuts its own columns.
func (r *Renderer) standeeColumnEdges(sf standeeSurface, x, lo, hi int, depth float64) (left, right float64) {
	cam, basis := r.game.camera, r.cameraBasis()
	neighbour := func(x int) (inv float64, ok bool) {
		rx, ry := standeeRayAtScreenX(float64(x)+0.5, r.game.worldWidth(), basis.dirX, basis.dirY, basis.planeX, basis.planeY)
		t, _, ok := standeeColumnHit(cam.X, cam.Y, rx, ry, sf.p0x, sf.p0y, sf.dx, sf.dy)
		return 1 / t, ok
	}
	left, right = float64(x), float64(x+1)
	if x > lo {
		if inv, ok := neighbour(x - 1); ok {
			if cut, ok := r.standeeWallCut(x-1, inv, 1/depth); ok {
				left = cut
			}
		}
	}
	if x < hi {
		if inv, ok := neighbour(x + 1); ok {
			if cut, ok := r.standeeWallCut(x, 1/depth, inv); ok {
				right = cut
			}
		}
	}
	return left, right
}

// appendStandeeSurfaceSpans keeps the material path's painter order, tint and
// filtering, but coalesces columns along a linear wall boundary into one quad.
// Reciprocal depth, U/depth and projected vertical edges are affine in screen X;
// the fragment shader reconstructs the same pixel-centre sample from them.
// Near-plane crossings and clips narrower than three columns use the fallback.
// A strip that ends at a wall ends where the surface meets it (standeeWallCut).
// The ends of minX..maxX, the columns whose centres the surface covers
// (standeeRaisedColumns), go on to their soft edges (sides) or stay whole
// (standeeColumnEdges).
//
// sheet selects the standee_sheet.kage layout: material already addresses the
// level block, and the strip carries its projected height and U times height.
// trim cuts each strip down to the rows its art can colour.
func (r *Renderer) appendStandeeSurfaceSpans(vertices []ebiten.Vertex, indices []uint32, slab standeeSlab, sf standeeSurface, minX, maxX int, material ebiten.Vertex, sourceOrigin image.Point, sheet bool, trim standeeTrim, sides standeeSides) ([]ebiten.Vertex, []uint32, bool) {
	if maxX-minX < 2 {
		return vertices, indices, false
	}
	cam := r.game.camera
	basis := r.cameraBasis()
	w, h := r.game.worldWidth(), r.game.worldHeight()
	intersection := func(x float64) (float64, float64, bool) {
		rx, ry := standeeRayAtScreenX(x, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
		return standeeColumnIntersection(cam.X, cam.Y, rx, ry, sf.p0x, sf.p0y, sf.dx, sf.dy)
	}
	d0, u0, ok0 := intersection(float64(minX))
	d1, u1, ok1 := intersection(float64(maxX + 1))
	if !ok0 || !ok1 {
		return vertices, indices, false
	}
	if sf.mirrored {
		u0, u1 = 1-u0, 1-u1
	}
	width := float64(maxX + 1 - minX)
	inv0, uq0 := 1/d0, u0/d0
	invStep, uqStep := (1/d1-inv0)/width, (u1/d1-uq0)/width
	projection := slab.projection(r.game.viewHorizon())

	// The strip layout (standeeStripMarker): integers encode the layer and
	// filter flags, the fraction keeps the mip blend, inside each flag interval
	// and away from floor boundaries even when interpolating constant
	// attributes introduces a few ULPs of error.
	if !sheet {
		material.Custom2 = -(standeeStripMarker + standeeStripLayerStride*material.Custom1 + standeeStripFilterStride*material.Custom2 +
			standeeStripBlendBase + standeeStripBlendSpan*material.Custom0)
	}
	column := func(x int) standeeClipSample {
		offset := float64(x-minX) + 0.5
		inv := inv0 + invStep*offset
		top, bottom, _ := projection.atInverseDepth(inv)
		if bottom <= 0 || top >= float32(h) {
			return standeeClipSample{}
		}
		return r.standeeColumnClip(x, 1/inv, top, bottom)
	}
	// edge is the boundary between columns x-1 and x inside minX..maxX.
	edge := func(x int) float64 {
		before, after := float64(x-minX)-0.5, float64(x-minX)+0.5
		if cut, ok := r.standeeWallCut(x-1, inv0+invStep*before, inv0+invStep*after); ok {
			return cut
		}
		return float64(x)
	}
	// endpoint is the strip's untrimmed edge at screen x: its top and bottom
	// vertices and the projected height there.
	endpoint := func(x float64, clip standeeClipSample) (hi, lo ebiten.Vertex, height float32) {
		offset := x - float64(minX)
		inv := inv0 + invStep*offset
		top, bottom, height := projection.atInverseDepth(inv)
		v := material
		v.DstX = float32(x)
		v.DstY = top
		if sheet {
			v.Custom0 = height
			v.Custom1 = float32(projection.heightScale * (uq0 + uqStep*offset))
		} else {
			v.SrcX = float32(sourceOrigin.X) + top
			v.SrcY = float32(sourceOrigin.Y) + height
			v.Custom0 = float32(inv)
			v.Custom1 = float32(uq0 + uqStep*offset)
		}
		lo = v
		lo.DstY = bottom
		if clip.state == standeeClipWall {
			lo.DstY = float32(clip.top)
		}
		return v, lo, height
	}
	// uSpan is the stretch of source U between two columns; it is the whole
	// art where the surface runs behind the camera plane.
	uSpan := func(xa, xb float64) (float64, float64) {
		invA, invB := inv0+invStep*(xa-float64(minX)), inv0+invStep*(xb-float64(minX))
		if invA <= 0 || invB <= 0 {
			return 0, 1
		}
		return (uq0 + uqStep*(xa-float64(minX))) / invA, (uq0 + uqStep*(xb-float64(minX))) / invB
	}
	// A nearer wall beside an end stops its soft edge.
	for i := range sides {
		if side := &sides[i]; side.step != 0 {
			side.stopBefore([2]int{minX - 1, maxX + 1}[i], 1, func(x int) bool {
				return r.game.tokenBehindWall(side.beside, x, 1/(inv0+invStep*(float64(x-minX)+0.5)))
			})
		}
	}
	run, runEnd := standeeClipRun{start: minX, first: column(minX)}, minX
	runLeft, runRight := float64(minX), 0.0
	if sides[0].step != 0 {
		runLeft = sides[0].until(sides[0].solid)
	}
	emit := func(start, end int, left, right standeeClipSample) bool {
		if left.state == standeeClipHidden {
			return true
		}
		// The clip's line runs on to the strip's own ends.
		from, to := float64(start), float64(end)
		slope := (right.top - left.top) / (to - from)
		if start == run.start && runLeft != from {
			left.top += slope * (runLeft - from)
			from = runLeft
		}
		if end == runEnd && runRight != to {
			right.top += slope * (runRight - to)
			to = runRight
		}
		// Past the whole part of a soft edge the surface thins out to nothing.
		for i, at := range [2]standeeClipSample{left, right} {
			side := &sides[i]
			if side.step == 0 || i == 0 && start != minX || i == 1 && end != maxX+1 {
				continue
			}
			inner, outer := side.until(side.solid), side.until(side.gone)
			if inner == outer {
				continue
			}
			past := at
			past.top += slope * (outer - inner)
			var quad [4]ebiten.Vertex
			for j, edge := range [2]struct {
				x    float64
				clip standeeClipSample
			}{{inner, at}, {outer, past}} {
				hi, lo, _ := endpoint(edge.x, edge.clip)
				corner, share := j, float32(side.share(edge.x))
				if i == 0 {
					corner = 1 - j
				}
				quad[corner], quad[corner+2] = thinned(hi, share), thinned(lo, share)
			}
			vertices, indices = r.treeCover.appendStrip(vertices, indices, &quad)
		}
		pieces := trim.pieces(end-start, left, right)
		trimmed := pieces > 0
		pieces = max(pieces, 1)
		for piece := 0; piece < pieces; piece++ {
			xa, xb := from, to
			clipA, clipB := left, right
			if piece > 0 {
				xa = float64(start + (end-start)*piece/pieces)
				clipA.top = left.top + (right.top-left.top)*(xa-from)/(to-from)
			}
			if piece < pieces-1 {
				xb = float64(start + (end-start)*(piece+1)/pieces)
				clipB.top = left.top + (right.top-left.top)*(xb-from)/(to-from)
			}
			leftTop, leftBottom, heightA := endpoint(xa, clipA)
			rightTop, rightBottom, heightB := endpoint(xb, clipB)
			if trimmed {
				u0, u1 := uSpan(xa-standeeTrimMargin, xb+standeeTrimMargin)
				vTop, vBottom, ok := trim.span(u0, u1, float64(min(heightA, heightB)))
				if !ok {
					continue
				}
				// The top edge may only err upward, onto transparent rows. A
				// wall's top stays the bottom edge unless the art ends above
				// it at both ends: two lines that cross would leave the quad
				// short of one of them. Art that reaches the frame's edge
				// keeps that edge to the bit: a recomputed one could move a
				// pixel centre lying on it to the other side.
				artA, artB := leftTop.DstY+float32(vBottom)*heightA, rightTop.DstY+float32(vBottom)*heightB
				if vBottom < 1 && artA <= leftBottom.DstY && artB <= rightBottom.DstY {
					leftBottom.DstY, rightBottom.DstY = artA, artB
				}
				if vTop > 0 {
					leftTop.DstY = min(leftTop.DstY+float32(vTop)*heightA, leftBottom.DstY)
					rightTop.DstY = min(rightTop.DstY+float32(vTop)*heightB, rightBottom.DstY)
				}
				if leftTop.DstY >= leftBottom.DstY && rightTop.DstY >= rightBottom.DstY {
					continue
				}
			}
			vertices, indices = r.treeCover.appendStrip(vertices, indices, &[4]ebiten.Vertex{leftTop, rightTop, leftBottom, rightBottom})
		}
		return true
	}
	for x := minX + 1; x <= maxX; x++ {
		clip := column(x)
		if clip.state != standeeClipWall && clip.state == run.first.state {
			continue
		}
		if !run.extend(x, clip) {
			runEnd, runRight = x, edge(x)
			run.emit(x, emit)
			run, runLeft = standeeClipRun{start: x, first: clip}, runRight
		}
	}
	runEnd, runRight = maxX+1, float64(maxX+1)
	if sides[1].step != 0 {
		runRight = sides[1].until(sides[1].solid)
	}
	run.emit(runEnd, emit)
	return vertices, indices, true
}
