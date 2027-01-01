package game

import (
	"math"

	"ugataima/internal/config"
	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// softEdge is a vertical edge on screen that glides: whole up to screen X
// solid and gone one displayed pixel farther on. It never passes reach: a nearer
// wall stands there.
type softEdge struct {
	step               int // the way out: 1 to the right, -1 to the left, 0 for none
	solid, gone, reach float64
}

// softEdgePast is the edge of a thing that ends at screen X x. It stands half a
// ray column farther out. A ray column that misses the thing by its centre shows
// what stands beside it; one that meets it may show what lies behind, so that
// one has to be covered whole.
func (r *Renderer) softEdgePast(screen *ebiten.Image, x float64, step int) softEdge {
	e := softEdge{step: step, solid: x + .5*float64(step*r.game.config.Graphics.ColumnsPerRay())}
	gx, _ := worldPixelScale(screen, e.solid, r.game.viewHorizon(), false)
	e.gone = e.solid + float64(step)/gx
	e.reach = e.gone
	return e
}

// stopBefore sets the edge's reach: where it is gone, or the near side of the
// first column from i outward that blocked reports. The columns are width wide.
func (e *softEdge) stopBefore(i int, width float64, blocked func(i int) bool) {
	e.reach = e.gone
	for ; ; i += e.step {
		side := float64(i+(1-e.step)/2) * width
		if (e.gone-side)*float64(e.step) <= 0 {
			return
		}
		if blocked(i) {
			e.reach = side
			return
		}
	}
}

// share is how much of the thing is there at screen X.
func (e *softEdge) share(x float64) float64 {
	return max(0, min(1, (e.gone-x)/(e.gone-e.solid)))
}

// until is screen X x held within the edge's reach.
func (e *softEdge) until(x float64) float64 {
	return float64(e.step) * min(x*float64(e.step), e.reach*float64(e.step))
}

// thinned is vertex v at a share of its light and coverage. A standee sheet's
// vertex may keep the level's sizes in green, then negative, and blue
// (standee_sheet.kage).
func thinned(v ebiten.Vertex, share float32) ebiten.Vertex {
	v.ColorR, v.ColorA = v.ColorR*share, v.ColorA*share
	if v.ColorG >= 0 {
		v.ColorG, v.ColorB = v.ColorG*share, v.ColorB*share
	}
	return v
}

// wallEnd is a vertical edge of a wall, drawn past the last whole column.
//
// A ray column shows one face, so a wall alone ends on a column's side and
// jumps by whole columns as the party walks, each edge in a moment of its own.
// The end goes on from there to where the wall really stops. The wall's depth
// keeps its whole columns: the end only adds, and is painted among the sprites
// at its own depth, over everything behind the wall.
//
// It is half a column longer than the wall (addWallEnds) and has one depth, its
// hit's distance: that of the wall half a column before its last corner. The
// last whole slice closes at the same depth. So nothing jumps when the next ray
// finds the wall, nor when a second face turns up round the corner, however
// steeply it runs.
type wallEnd struct {
	softEdge
	hit    RaycastHit // the face it shows, at the depth it stands at
	joined bool       // two faces meet there, and hit goes straight on
	column int        // the first ray column past the wall
}

// wallChainFaces bounds the faces followed to a wall's end: they all lie
// within one screen column.
const wallChainFaces = 32

// cornerColumn is where a corner (in tiles) stands on screen, in ray columns;
// false behind the camera and out of its sight.
func (r *Renderer) cornerColumn(corner [2]float64) (column float64, ok bool) {
	tileSize := r.game.config.GetTileSize()
	x, depth, ok := r.game.renderHelper.projectToScreenXF(corner[0]*tileSize, corner[1]*tileSize)
	return x / float64(r.game.worldWidth()) * float64(len(r.rayDirectionsX)), ok && depth <= r.game.camera.ViewDist
}

// endingWall reports whether a hit is a plain wall, whose ends are drawn.
func endingWall(h *RaycastHit) bool {
	return h.HasWallGridLine && !h.IsTransparent && h.Course == fullWall && texturedWall(h.TileType)
}

// solidWall is a wall nothing is seen through, texturedWall one with a picture.
func solidWall(tile world.TileType3D) bool {
	tm := world.GlobalTileManager
	return tile != world.TileEmpty && tm != nil && !tm.IsTransparent(tile) && tm.GetRenderType(tile) == config.TileRenderWall
}

func texturedWall(tile world.TileType3D) bool {
	return solidWall(tile) && world.GlobalTileManager.GetSprite(tile) != ""
}

// addWallEnds records the edge between ray columns b-1 and b, whose centres
// show different faces or none. Open sea is behind any wall, also one in line.
func (r *Renderer) addWallEnds(screen *ebiten.Image, results []rendering.RaycastResult, b int) {
	left, right := nearestWall(results, b-1), nearestWall(results, b)
	if left == nil && right == nil {
		return
	}
	if left != nil && right != nil && endingWall(left) && endingWall(right) &&
		r.drawnWallHeight(left.TileType) == r.drawnWallHeight(right.TileType) {
		if corner, ok := r.facesMeet(left, right); ok {
			if column, ok := r.cornerColumn(corner); ok && math.Abs(column-float64(b)) <= .5 {
				r.joinWalls(screen, results, b, column)
				return
			}
		}
	}
	hit, behind, step := left, right, 1
	if left == nil || right != nil && (left.Course == seaHorizon || right.Course != seaHorizon && right.Distance < left.Distance) {
		hit, behind, step = right, left, -1
	}
	if !endingWall(hit) {
		return
	}
	last, column, ok := r.followWall(hit, step, b)
	if !ok {
		return
	}
	// The next ray finds the wall when it ends half a column farther on, where
	// its soft edge stands: that ray takes over without a jump.
	rayWidth := float64(r.game.config.Graphics.ColumnsPerRay())
	end := wallEnd{softEdge: r.softEdgePast(screen, column*rayWidth, step), column: b + (step-1)/2}
	whole := end.column - step
	end.hit = r.endFace(results, hit, last, whole, step, column-.5*float64(step))
	if behind.hides(&end) {
		return
	}
	r.aimEnd(&end)
	r.wallSides[whole][(1+step)/2] = end.hit.Distance
	end.stopAtWalls(results, nil, rayWidth)
	r.wallEnds = append(r.wallEnds, end)
}

// endFace is what a wall shows at a place in ray columns, with its depth there:
// hit, which ray column i shows, or last, the face the wall stops with.
func (r *Renderer) endFace(results []rendering.RaycastResult, hit *RaycastHit, last RaycastHit, i, step int, column float64) RaycastHit {
	camX, camY := r.game.cameraTiles()
	x, y := r.columnRay(column)
	if (column-float64(i)-.5)*float64(step) <= 0 {
		face, depth := r.wallAt(hit, nearestWall(results, i-step), i, -step, column)
		if !onOnePlane(face, &last) {
			last = *face
		}
		last.Distance = depth
	} else {
		inv, own := last.inverseDepth(camX, camY, x, y), hit.inverseDepth(camX, camY, x, y)
		if own < inv && !onOnePlane(hit, &last) { // the corner points at the party: the farther plane shows
			last, inv = *hit, own
		}
		last.Distance = r.game.config.GetTileSize() / inv
	}
	// The place may lie on another tile of the plane, with a texture of its own.
	depth, along := last.Distance/r.game.config.GetTileSize(), 1-last.WallSide
	tile := [2]int{last.TileX, last.TileY}
	tile[along] = int(math.Floor([2]float64{camX, camY}[along] + [2]float64{x, y}[along]*depth))
	if kind := r.gateWallAt(r.game.GetCurrentWorld(), tile[0], tile[1]); texturedWall(kind) {
		last.TileX, last.TileY, last.TileType = tile[0], tile[1], kind
	}
	return last
}

// hides reports whether a ray column's nearest wall stands before the end.
func (h *RaycastHit) hides(e *wallEnd) bool {
	return h != nil && h.Course != seaHorizon && h.Distance < e.hit.Distance
}

// stopAtWalls ends the end's way at the first ray column that shows a nearer
// wall. At the picture's sides Panini packs several columns into the final pixel
// of the ramp. A join blends into the face other and lies on that one alone.
func (e *wallEnd) stopAtWalls(results []rendering.RaycastResult, other *RaycastHit, rayWidth float64) {
	e.stopBefore(e.column+e.step, rayWidth, func(i int) bool {
		past := nearestWall(results, i)
		if other != nil {
			return !onOnePlane(past, other)
		}
		return past.hides(e)
	})
}

// joinWalls lets each of the two faces beside b go on to the corner they share.
// They lie on walls alone, so they are drawn with them.
func (r *Renderer) joinWalls(screen *ebiten.Image, results []rendering.RaycastResult, b int, column float64) {
	rayWidth := float64(r.game.config.Graphics.ColumnsPerRay())
	x, side := column*rayWidth, float64(b)*rayWidth
	gx, _ := worldPixelScale(screen, x, r.game.viewHorizon(), false)
	for i := range 2 {
		step := 1 - 2*i
		half := .5 / gx * float64(step)
		if (x+half-side)*float64(step) <= 0 {
			continue
		}
		hit, other := nearestWall(results, b-1+i), nearestWall(results, b-i)
		end := wallEnd{softEdge: softEdge{step: step, solid: x - half, gone: x + half}, hit: *hit, joined: true, column: b - i}
		r.aimEnd(&end)
		end.stopAtWalls(results, other, rayWidth)
		r.wallJoins = append(r.wallJoins, end)
	}
}

// aimEnd gives the end's hit the texture its first column shows.
func (r *Renderer) aimEnd(end *wallEnd) {
	camX, camY := r.game.cameraTiles()
	x, y := r.rayDirectionsX[end.column], r.rayDirectionsY[end.column]
	_, end.hit.TextureCoord, _ = wallRayHitAtGridLine(camX, camY, x, y, end.hit.WallSide, end.hit.WallGridLine)
}

// followWall goes along the wall from its hit in the last whole column, step
// columns at a time, round each corner whose next face looks at the party, to the
// last corner in sight. All of that lies between the rays on both
// sides of b, or one of them had found it. It returns the face that ends there and
// the corner's ray column. False: something nearer or the view distance cuts the
// wall off.
func (r *Renderer) followWall(hit *RaycastHit, step, b int) (last RaycastHit, column float64, ok bool) {
	last = *hit
	camX, camY := r.game.cameraTiles()
	camera := [2]float64{camX, camY}
	sign := func(v float64) int {
		if v < 0 {
			return -1
		}
		return 1
	}
	tile, axis, grid := [2]int{hit.TileX, hit.TileY}, hit.WallSide, hit.WallGridLine
	height := r.drawnWallHeight(hit.TileType)
	// The way along the plane that leads on past the end.
	basis := &r.rayBasis
	along := sign((grid - camera[axis]) * (basis.dirX*basis.planeY - basis.dirY*basis.planeX) * float64(1-2*axis) * float64(step))
	for range wallChainFaces {
		other := 1 - axis
		at := float64(tile[other])
		if along > 0 {
			at++
		}
		var corner [2]float64
		corner[axis], corner[other] = grid, at
		column, ok := r.cornerColumn(corner)
		if !ok || math.Abs(column-float64(b)) > .5+1e-6 {
			return last, 0, false
		}
		next, goes, nearer := r.faceWay(tile, axis, grid, along)
		if nearer {
			return last, 0, false // it begins at this corner
		}
		if goes {
			if r.drawnWallHeight(next) != height {
				return last, 0, false
			}
			tile[other] += along
			continue
		}
		side := tile
		side[other] += along
		if (camera[other]-at)*float64(along) <= 0 || r.water.opens(side[0], side[1], tile[0], tile[1]) {
			last.TileX, last.TileY, last.TileType = tile[0], tile[1], r.gateWallAt(r.game.GetCurrentWorld(), tile[0], tile[1])
			last.WallSide, last.WallGridLine = axis, grid
			return last, column, true
		}
		axis, grid, along = other, at, sign(grid-camera[axis]) // the face round the corner
	}
	return last, 0, false
}

// endSides are the depths an end stands at.
func (r *Renderer) endSides(end *wallEnd) wallSides {
	if end.joined {
		return r.wallSides[end.column]
	}
	return wallSides{end.hit.Distance, end.hit.Distance}
}

// columns are the end's outermost screen columns.
func (e *wallEnd) columns(rayWidth int) (left, right float64) {
	near := float64((e.column + (1-e.step)/2) * rayWidth)
	return min(near, e.reach), max(near, e.reach)
}

// drawWallEnd draws one end into the wall batches.
func (r *Renderer) drawWallEnd(screen *ebiten.Image, end *wallEnd) {
	rayWidth := r.game.config.Graphics.ColumnsPerRay()
	x := end.column * rayWidth
	sides := r.endSides(end)
	r.drawTexturedWallSlice(screen, x, &end.hit, &sides, min(rayWidth, r.game.worldWidth()-x), end)
}

// wallEndOutline is the end's outline across its ray column, all courses.
func (r *Renderer) wallEndOutline(end *wallEnd) wallOutline {
	return r.wallSliceOutline(r.endSides(end), r.drawnWallHeight(end.hit.TileType))
}

// wallEndHidden reports whether the trees painted after place cover the end.
func (r *Renderer) wallEndHidden(end *wallEnd, place int) bool {
	if !r.treeCover.ready {
		return false
	}
	top, bottom := r.wallEndOutline(end).softRows()
	left, right := end.columns(r.game.config.Graphics.ColumnsPerRay())
	return r.treeCover.hides(left, right, top, bottom, uint16(place))
}

// wallEndPieces is how many strips fade makes of one at most: whole and two
// halves of the ramp, in the end's column and past it.
const wallEndPieces = 6

// fade cuts the strip of v from base on (wallRamps.apply) into strips side by
// side where the end stops being whole and where it is gone, and thins them out
// between the two. Its two halves bring the corner of an end, thin both ways,
// closer to the product of its two ramps. Past the end's column, whose far side
// is given, they show its texture turned round. Vertices are premultiplied,
// light and coverage alike.
func (e *wallEnd) fade(v []ebiten.Vertex, base int, side float64) (out []ebiten.Vertex, strips int) {
	var strip [wallStripVertices]ebiten.Vertex
	count, step := copy(strip[:], v[base:]), float64(e.step)
	n, f := (1-e.step)/2, (1+e.step)/2 // the near and the far vertex of a row
	near, far := float64(strip[n].DstX), float64(strip[f].DstX)
	v = v[:base]
	for range 2 {
		from := near
		for _, to := range [3]float64{e.solid, (e.solid + e.gone) / 2, e.gone} {
			to = near + step*max(0, min((to-near)*step, (far-near)*step, (e.reach-near)*step))
			if to == from {
				continue
			}
			for row := 0; row < count; row += 2 {
				for _, x := range [2]float64{min(from, to), max(from, to)} {
					p := vertexBetween(strip[row+n], strip[row+f], float32((x-near)/(far-near)))
					v = append(v, thinned(p, float32(e.share(x))))
				}
			}
			strips++
			from = to
		}
		if far != side || (e.reach-side)*step <= 0 {
			break
		}
		for row := 0; row < count; row += 2 {
			past := strip[row+f]
			past.DstX, past.SrcX = float32(e.reach), strip[row+n].SrcX
			strip[row+n], strip[row+f] = strip[row+f], past
		}
		near, far = side, e.reach
	}
	return v, strips
}
