package game

import (
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// wallOutline is where a slice stands: its first row and its height at the
// left and the right side. Reciprocal depth is affine in screen X, so a face's
// outline runs straight between them. A negative height grows up from top.
type wallOutline struct {
	top, height [2]float64
	// skip is the share of the picture left out before the first row and after
	// the last: a course can show its own half of a picture two tiles high.
	skip [2]float64
}

func flatWall(top, height float64) wallOutline {
	return wallOutline{top: [2]float64{top, top}, height: [2]float64{height, height}}
}

func (o wallOutline) flipped() wallOutline {
	o.height = [2]float64{-o.height[0], -o.height[1]}
	return o
}

// shown is the share of the picture on the outline.
func (o wallOutline) shown() float64 { return 1 - o.skip[0] - o.skip[1] }

// courses are the courses of a slice, the ground one first: the last has the
// wall's outer top.
func (o wallOutline) courses(mirror bool) (courses [2]wallOutline, count int) {
	courses = [2]wallOutline{o, o.flipped()}
	if mirror {
		return courses, 2
	}
	return courses, 1
}

// middle is the outline on the slice's centre column.
func (o wallOutline) middle() (top, height float64) {
	return (o.top[0] + o.top[1]) / 2, (o.height[0] + o.height[1]) / 2
}

// rows are the outermost rows of the slice.
func (o wallOutline) rows() (top, bottom float64) {
	end0, end1 := o.top[0]+o.height[0], o.top[1]+o.height[1]
	return min(o.top[0], o.top[1], end0, end1), max(o.top[0], o.top[1], end0, end1)
}

// part is the outline between two fractions of the slice's width.
func (o wallOutline) part(from, to float64) wallOutline {
	at := func(v [2]float64) [2]float64 {
		return [2]float64{v[0] + (v[1]-v[0])*from, v[0] + (v[1]-v[0])*to}
	}
	o.top, o.height = at(o.top), at(o.height)
	return o
}

// nearestWall is the hit that closes the ray at ground level, nil where it runs
// free. The hits run front to back.
func (ray *MultiRaycastHit) nearestWall() *RaycastHit {
	for h := range ray.Hits {
		if ray.Hits[h].occludes() {
			return &ray.Hits[h]
		}
	}
	return nil
}

// nearestWall is the nearest wall of column i, nil past the picture too.
func nearestWall(results []rendering.RaycastResult, i int) *RaycastHit {
	if i < 0 || i >= len(results) {
		return nil
	}
	return results[i].TileType.(*MultiRaycastHit).nearestWall()
}

// onOnePlane reports whether two hits show one flat run of wall.
func onOnePlane(a, b *RaycastHit) bool {
	return a != nil && b != nil && a.HasWallGridLine && b.HasWallGridLine &&
		a.WallSide == b.WallSide && a.WallGridLine == b.WallGridLine
}

// drawnWallHeight is how many tiles of wall stand on a tile, with the course
// mirrored under a ceiling.
func (r *Renderer) drawnWallHeight(tile world.TileType3D) float64 {
	if r.mirroredWall(tile) {
		return config.CeilingHeight
	}
	return world.GetTileHeight(tile)
}

// wallMeetsCeiling reports whether a tile's wall is drawn in two courses' height.
func (r *Renderer) wallMeetsCeiling(tile world.TileType3D) bool {
	return r.drawnWallHeight(tile) == config.CeilingHeight
}

// wallCourseOutline makes the outline of a wall's first tile of height that of
// one course: the upper course of a mirrored wall is its reflection, any other
// course shows its half of the picture.
func (r *Renderer) wallCourseOutline(tile world.TileType3D, first wallOutline, course wallCourse) wallOutline {
	mirror := r.mirroredWall(tile)
	switch {
	case course == upperCourse && mirror:
		return first.flipped()
	case course == upperCourse:
		first.top = [2]float64{first.top[0] - first.height[0], first.top[1] - first.height[1]}
		first.skip = [2]float64{0, .5}
	case course == lowerCourse && !mirror:
		first.skip = [2]float64{.5, 0}
	}
	return first
}

// columnRay is the ray through a place in ray columns: i is the left side of
// column i, i+.5 its centre.
func (r *Renderer) columnRay(column float64) (x, y float64) {
	numRays := len(r.rayDirectionsX)
	if numRays <= 0 {
		numRays = r.rayCount(r.game.worldWidth())
	}
	b := &r.rayBasis
	return standeeRayAtScreenX(column, numRays, b.dirX, b.dirY, b.planeX, b.planeY)
}

// inverseDepth is the reciprocal depth, in tiles, of the hit's plane on a ray.
func (h *RaycastHit) inverseDepth(camX, camY, rayX, rayY float64) float64 {
	if h.WallSide == 0 {
		return rayX / (h.WallGridLine - camX)
	}
	return rayY / (h.WallGridLine - camY)
}

// faceWay is the way along a hit's face, step tiles on: the next tile, whether
// the wall goes on there, and whether a nearer wall begins before it. Neither
// where open sea shows in its place.
func (r *Renderer) faceWay(tile [2]int, axis int, grid float64, step int) (next world.TileType3D, goes, nearer bool) {
	place := r.game.GetCurrentWorld()
	camX, camY := r.game.cameraTiles()
	front := tile
	if grid > [2]float64{camX, camY}[axis] {
		front[axis]--
	} else {
		front[axis]++
	}
	before := front
	before[1-axis] += step
	tile[1-axis] += step
	next = place.GetTileAtGrid(tile[0], tile[1])
	if solidWall(place.GetTileAtGrid(before[0], before[1])) {
		if !r.water.opens(front[0], front[1], before[0], before[1]) {
			return next, false, true
		}
		if place.InVoid(before[0], before[1]) {
			return next, false, false
		}
	}
	return next, texturedWall(next) && !r.water.opens(before[0], before[1], tile[0], tile[1]), false
}

// faceReach is how far a hit's face comes on the way along its plane to a grid
// place: the wall may run over several tiles within one ray column.
func (r *Renderer) faceReach(h *RaycastHit, to float64) float64 {
	tile, along := [2]int{h.TileX, h.TileY}, 1-h.WallSide
	for range wallChainFaces {
		edge, step := float64(tile[along]), -1
		if to >= edge && to <= edge+1 {
			return to
		}
		if to > edge {
			edge, step = edge+1, 1
		}
		if _, goes, _ := r.faceWay(tile, h.WallSide, h.WallGridLine, step); !goes {
			return edge
		}
		tile[along] += step
	}
	return float64(tile[along])
}

// facesMeet reports whether the faces of two hits end at one grid corner.
func (r *Renderer) facesMeet(a, b *RaycastHit) (corner [2]float64, ok bool) {
	if a.WallSide == b.WallSide || !a.HasWallGridLine || !b.HasWallGridLine {
		return corner, false
	}
	corner[a.WallSide], corner[b.WallSide] = a.WallGridLine, b.WallGridLine
	for _, h := range [2]*RaycastHit{a, b} {
		if at := corner[1-h.WallSide]; r.faceReach(h, at) != at {
			return corner, false
		}
	}
	return corner, true
}

// wallSideDepth is the depth of the picture at one side of ray column i (0
// left, 1 right), whose centre shows hit and whose neighbour there shows
// beside. Both columns get the same answer wherever the depth is continuous:
// along one plane, and at a corner of two faces. Elsewhere the face ends, at
// its own corner and not at the column's side.
func (r *Renderer) wallSideDepth(hit, beside *RaycastHit, i, side int) float64 {
	_, depth := r.wallAt(hit, beside, i, 2*side-1, float64(i+side))
	return depth
}

// wallAt is wallSideDepth, with the face that has it, at any column between the
// centres of ray column i, which shows hit, and of its neighbour i+step, which
// shows beside.
func (r *Renderer) wallAt(hit, beside *RaycastHit, i, step int, column float64) (face *RaycastHit, depth float64) {
	if !hit.HasWallGridLine {
		return hit, hit.Distance
	}
	tileSize := r.game.config.GetTileSize()
	camX, camY := r.game.cameraTiles()
	x, y := r.columnRay(column)
	inv := hit.inverseDepth(camX, camY, x, y)
	if onOnePlane(hit, beside) {
		if inv > 0 {
			return hit, tileSize / inv
		}
	} else if beside != nil {
		if _, ok := r.facesMeet(hit, beside); ok {
			// The planes cross between the two centres: the corner is there.
			gap := func(i int) float64 {
				x, y := r.rayDirectionsX[i], r.rayDirectionsY[i]
				return hit.inverseDepth(camX, camY, x, y) - beside.inverseDepth(camX, camY, x, y)
			}
			if own := gap(i); own*gap(i+step) < 0 {
				other := beside.inverseDepth(camX, camY, x, y)
				face = hit
				// A corner towards the party shows the farther plane.
				if own < 0 && other < inv || own > 0 && other > inv {
					face, inv = beside, other
				}
				if inv > 0 {
					return face, tileSize / inv
				}
			}
		}
	}
	return hit, r.faceDepth(hit, x, y)
}

// faceDepth is the depth of a hit's face on a ray, that of the face's nearest
// place where the ray passes beside it.
func (r *Renderer) faceDepth(hit *RaycastHit, rayX, rayY float64) float64 {
	tileSize := r.game.config.GetTileSize()
	camX, camY := r.game.cameraTiles()
	camera := [2]float64{camX, camY}
	ray, ahead := [2]float64{rayX, rayY}, [2]float64{r.rayBasis.dirX, r.rayBasis.dirY}
	side, along := hit.WallSide, 1-hit.WallSide
	at := math.Copysign(math.Inf(1), ahead[along]) // where the plane runs from the ray, the far end
	if inv := hit.inverseDepth(camX, camY, rayX, rayY); inv > 0 {
		at = camera[along] + ray[along]/inv
	}
	var offset [2]float64
	offset[side], offset[along] = hit.WallGridLine-camera[side], r.faceReach(hit, at)-camera[along]
	_, depth := r.rayBasis.toCamera(offset[0], offset[1])
	if depth <= 0 {
		return hit.Distance
	}
	return depth * tileSize
}

// wallSides are the depths at which a slice stands at its left and right side.
type wallSides [2]float64

// hitSides are the sides of a hit in ray column i with nothing in line beside it.
func (r *Renderer) hitSides(hit *RaycastHit, i int) wallSides {
	return wallSides{r.wallSideDepth(hit, nil, i, 0), r.wallSideDepth(hit, nil, i, 1)}
}

// placeWalls settles where the frame's walls stand before anything is drawn:
// the sides of every ray column's nearest wall, and the edges between columns.
func (r *Renderer) placeWalls(screen *ebiten.Image, results []rendering.RaycastResult) {
	r.wallEnds, r.wallJoins = r.wallEnds[:0], r.wallJoins[:0]
	r.wallSides = slices.Grow(r.wallSides[:0], len(results))[:len(results)]
	var left *RaycastHit
	for b := range len(results) + 1 {
		right := nearestWall(results, b)
		if onOnePlane(left, right) {
			depth := r.wallSideDepth(left, right, b-1, 1)
			r.wallSides[b-1][1], r.wallSides[b][0] = depth, depth
			if (left.Course == seaHorizon) != (right.Course == seaHorizon) {
				r.addWallEnds(screen, results, b) // the wall stops where the sea opens
			}
		} else {
			if left != nil {
				r.wallSides[b-1][1] = r.wallSideDepth(left, right, b-1, 1)
			}
			if right != nil {
				r.wallSides[b][0] = r.wallSideDepth(right, left, b, 0)
			}
			if b > 0 && b < len(results) {
				r.addWallEnds(screen, results, b)
			}
		}
		left = right
	}
}

// wallSliceOutline is the outline of a slice that stands at sides.
func (r *Renderer) wallSliceOutline(sides wallSides, heightMultiplier float64) wallOutline {
	var o wallOutline
	for side, depth := range sides {
		height, bottom := r.game.renderHelper.CalculateWallDimensionsWithHeightF(depth, heightMultiplier)
		o.top[side], o.height[side] = bottom-height, height
	}
	return o
}

// wallRamps are the soft edges at a slice's first and last row: half the
// height, in perspective rows, of the band about the edge in which the wall's
// coverage runs from nothing to all. A band one final pixel high, or as high
// as a steep edge rises across one, gives every pixel about the share of it
// the wall covers. Whole rows would step as the party walks. 0 is a hard edge.
type wallRamps struct {
	first, last float64
	inner       bool // the whole rows alone: a join lies on a slice with ramps of its own
}

// wallEdgeRamps are the ramps of a slice with a known coverage: an opaque one.
// The seam of two courses gets none. sides are the projected X and vertical
// scale of the slice's two sides, viewTop and viewBottom the final rows in view.
func wallEdgeRamps(o wallOutline, sides [2]paniniSample, horizon, viewTop, viewBottom float64, mirror bool) wallRamps {
	_, height := o.middle()
	scale := (sides[0].scale + sides[1].scale) / 2
	if math.Abs(height)*scale < 2 {
		return wallRamps{}
	}
	limit := min(math.Abs(o.height[0]), math.Abs(o.height[1])) / 2
	half := func(left, right float64) float64 {
		left, right = rowAbout(horizon, left, sides[0].scale), rowAbout(horizon, right, sides[1].scale)
		h := max(1, math.Abs((right-left)/(sides[1].x-sides[0].x))) / 2
		if max(left, right)+h <= viewTop || min(left, right)-h >= viewBottom {
			return 0
		}
		return min(limit, h/scale)
	}
	ramps := wallRamps{last: half(o.top[0]+o.height[0], o.top[1]+o.height[1])}
	if !mirror && height > 0 {
		ramps.first = half(o.top[0], o.top[1])
	}
	return ramps
}

// rampReach bounds half the height of the slice's ramps, whatever they come to:
// a perspective column is never drawn narrower than a quarter of a final pixel.
func (o wallOutline) rampReach() float64 {
	return 1 + 2*max(math.Abs(o.top[0]-o.top[1]), math.Abs(o.top[0]+o.height[0]-o.top[1]-o.height[1]))
}

// softRows are the outermost rows a slice covers with its ramps.
func (o wallOutline) softRows() (top, bottom float64) {
	top, bottom = o.rows()
	reach := o.rampReach()
	return top - reach, bottom + 2*reach
}

// apply turns the slice quad that ends v into a strip of rows, two vertices
// each: nothing, the whole wall, nothing again. The foot's ramp lies wholly
// below the edge: a pixel of floor there reaches in under the wall and would
// show the ground hidden beneath it, a line that came and went row by row as
// the party walked. Its texture runs back up the wall. light is the brightness
// times the weight of the quad's mip level. Only the lowest level carries the
// coverage as alpha, the others add their light with none: the sum is then
// linear in the coverage at any blend of levels, while stacked source-over
// passes would sag in the middle of a ramp.
func (e wallRamps) apply(v []ebiten.Vertex, light, coverage float64) []ebiten.Vertex {
	quad := [4]ebiten.Vertex(v[len(v)-4:])
	v = v[:len(v)-4]
	body, alpha := float32(light), float32(coverage)
	outer := quad
	for i, half := range [4]float64{e.first, e.first, e.last, e.last} {
		edge, far, out := &quad[i], &quad[(i+2)%4], &outer[i]
		edge.ColorR, edge.ColorG, edge.ColorB, edge.ColorA = body, body, body, alpha
		if half == 0 {
			continue
		}
		out.ColorR, out.ColorG, out.ColorB, out.ColorA = 0, 0, 0, 0
		// The ramp shows the rows it covers of the wall and no other; its
		// texture keeps a slope, which FilterPixelated divides by.
		slope := (far.SrcY - edge.SrcY) / (far.DstY - edge.DstY)
		inset := float32(half)
		if far.DstY < edge.DstY {
			if i >= 2 {
				out.DstY += 2 * inset
				out.SrcY -= 2 * inset * slope
				continue
			}
			inset = -inset
		}
		out.DstY -= inset
		edge.SrcY += inset * slope
		edge.DstY += inset
	}
	if e.first != 0 && !e.inner {
		v = append(v, outer[0], outer[1])
	}
	// Two triangles bend the texture of a slice whose sides differ in height.
	// Rows of its own keep that below half a pixel.
	bend := math.Abs(float64(quad[2].DstY - quad[0].DstY - quad[3].DstY + quad[1].DstY))
	v = append(v, quad[0], quad[1])
	for row, rows := 1, min(wallBodyRows, int(math.Ceil(bend/2))); row < rows; row++ {
		t := float32(row) / float32(rows)
		v = append(v, vertexBetween(quad[0], quad[2], t), vertexBetween(quad[1], quad[3], t))
	}
	v = append(v, quad[2], quad[3])
	if e.last != 0 && !e.inner {
		v = append(v, outer[2], outer[3])
	}
	return v
}

// wallBodyRows bounds the rows of one slice (wallRamps.apply): only a wall
// beside the party's shoulder is steep enough to reach it. wallStripVertices is
// the longest strip, with both ramps.
const (
	wallBodyRows      = 16
	wallStripVertices = 2 * (wallBodyRows + 3)
)

// wallClipSlack is how many final pixels scenery may be cut off a straight
// clip line, and how far that line lies inside the opaque part of the wall, so
// that no backdrop shows between the two.
const wallClipSlack = 1. / 8

// A soft edge's inset and final pixel height in perspective coordinates.
type wallRasterEdge struct {
	inset, pixel float64
}

// wallCourseRamps readies one course of a slice for drawing: its ramps, the
// scale of its pixels, and whether near trees hide all of it. The outer top
// clips scenery; the seam of two courses and the end of a wall (end) do not.
func (r *Renderer) wallCourseRamps(screen *ebiten.Image, o wallOutline, screenX, width int, queued, mirror, outer bool, end *wallEnd) (ramps wallRamps, gx, gy float64, hidden bool) {
	top, height := o.middle()
	gx, gy = worldPixelScale(screen, float64(screenX)+float64(width)*.5, top+height*.5, false)
	// Transparent hits have no known coverage.
	if queued {
		x0, x1 := float64(screenX), float64(screenX+width)
		sides := [2]paniniSample{{x: x0, scale: 1}, {x: x1, scale: 1}}
		horizon, viewTop, viewBottom := 0., math.Inf(-1), math.Inf(1)
		if p := worldRaster(screen); p != nil {
			sides = [2]paniniSample{p.surfaceSample(x0), p.surfaceSample(x1)}
			horizon, viewTop, viewBottom = p.projection.horizon, float64(p.bounds.Min.Y), float64(p.bounds.Max.Y)
		} else if screen != nil {
			viewTop, viewBottom = float64(screen.Bounds().Min.Y), float64(screen.Bounds().Max.Y)
		}
		ramps = wallEdgeRamps(o, sides, horizon, viewTop, viewBottom, mirror)
		ramps.inner = end != nil && end.joined
		if outer && end == nil && len(r.wallEdges) != 0 {
			soft := ramps.first
			if height < 0 {
				top, soft = top+height, ramps.last
			}
			// The slice's own middle: the ray's row lies elsewhere where
			// the face ends inside the column.
			edge := wallRasterEdge{inset: top - r.game.wallTopAt(screenX), pixel: 1 / gy}
			if soft > 0 {
				edge.inset += soft + edge.pixel*wallClipSlack
			}
			for x := screenX; x < screenX+width; x++ {
				r.wallEdges[x] = edge
			}
		}
	}
	if end != nil {
		return ramps, gx, gy, false // wallEndHidden has asked
	}
	first, last := o.rows()
	reach := max(ramps.first, 2*ramps.last)
	return ramps, gx, gy, r.treeCover.hides(float64(screenX), float64(screenX+width), first-reach, last+reach, r.treeCover.place)
}

// Clip background art where the soft top (wallRamps) has become opaque. A zero
// top hides all of it: under a roof nothing shows above a wall.
func (r *Renderer) standeeWallClip(x int) standeeClipSample {
	clip := standeeClipSample{state: standeeClipWall, top: r.game.wallTopAt(x)}
	if clip.top > 0 && x < len(r.wallEdges) {
		edge := r.wallEdges[x]
		clip.top += edge.inset
		clip.pixel = edge.pixel
	}
	return clip
}

func (r *Renderer) sceneryWallTop(x int) float64 {
	return r.standeeWallClip(x).top
}
