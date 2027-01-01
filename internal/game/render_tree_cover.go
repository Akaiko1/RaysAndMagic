package game

import (
	"cmp"
	"image"
	"math"
	"runtime"
	"slices"
	"sync/atomic"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// In a forest the near trees hide most of the floor and of the trees behind
// them, yet every layer is blended in turn and only the last one is seen.
// treeCover finds, before anything of the world is drawn, the cells of the
// picture that a near tree fills with solid art, and the parts of the layers
// behind them are never submitted. A cell counts only when every texel the
// tree's shaders can read for its pixels is fully opaque, so the picture
// stays the same.

const (
	// treeCoverCell is a cell's side in pixels of the presented picture. Even,
	// so that a cut never splits the 2x2 pixels a shader takes derivatives over.
	treeCoverCell = 8
	// treeCoverBlock is the side, in texels, of the squares solidArt counts.
	treeCoverBlock = 4
	// treeCoverMinColumns is the narrowest arm tested, in screen columns:
	// narrower ones are the most numerous and together hide almost nothing.
	treeCoverMinColumns = 64
	// treeCoverMaxLanes is how many lanes share the cells at most.
	treeCoverMaxLanes = 4
	// treeCoverPaniniSlack is the share of a pixel by which Panini's strips
	// may miss the projection (paniniKnotError), rounded up.
	treeCoverPaniniSlack = .25
	// treeCoverWallMargin is how much nearer than the wall a tree must be, for
	// the rounding of the depths the shaders compare.
	treeCoverWallMargin = 1.0001
	// treeCoverMinGap is the least rows of cells left out of the middle of a
	// strip: a smaller gap does not repay the second quad.
	treeCoverMinGap = 2
	// treeCoverMinShare is the least part of the picture, one cell in this
	// many, worth leaving out: below it asking the grid costs more.
	treeCoverMinShare = 100
)

// solidArt tells whether a rectangle of a token's full-size art is opaque
// throughout. holes[x*(rows+1)+y] counts the squares left of x and above y
// that hold a texel which is not. The count wraps; no cell asks for a
// rectangle large enough for that to matter.
type solidArt struct {
	columns, rows int
	holes         []uint16
}

func newSolidArt(art *image.RGBA) *solidArt {
	size := art.Bounds().Size()
	s := &solidArt{columns: mathutil.CeilDiv(size.X, treeCoverBlock), rows: mathutil.CeilDiv(size.Y, treeCoverBlock)}
	stride := s.rows + 1
	s.holes = make([]uint16, (s.columns+1)*stride)
	for y := range size.Y {
		row := art.Pix[y*art.Stride : y*art.Stride+4*size.X]
		for x := range size.X {
			if row[4*x+3] != 255 {
				s.holes[(x/treeCoverBlock+1)*stride+y/treeCoverBlock+1] = 1
			}
		}
	}
	for x := 1; x <= s.columns; x++ {
		sum := uint16(0)
		for y := 1; y <= s.rows; y++ {
			at := x*stride + y
			sum += s.holes[at]
			s.holes[at] = s.holes[at-stride] + sum
		}
	}
	return s
}

// column is the running count of holes above each row, left of column x.
func (s *solidArt) column(x int) []uint16 {
	stride := s.rows + 1
	return s.holes[x*stride : (x+1)*stride]
}

// treeCover is the frame's grid of hidden cells, column by column.
type treeCover struct {
	ready         bool
	columns, rows int
	// cells holds the arm that hides each cell, or zero: its place in the
	// collected sprites plus one, and from orderBy on its painter place.
	cells []uint16
	// place is the painter place of the arm or door lintel being drawn, zero
	// for anything else.
	place uint16
	edges []treeCoverEdge
	// at is the grid at each perspective column's left side.
	at    []treeCoverColumn
	walls []float64 // the most reciprocal wall depth over each column of cells
	arms  []coverArm
	near  []int // the arms worth testing, nearest first
	lanes int
	found atomic.Int64 // the hidden cells of all lanes

	projection    paniniProjection
	width, height int
	horizon       float64
	slack         float64
	bend          float64  // the most Panini's row scale curves over the columns
	places        []uint16 // orderBy's table

	floorVertices []ebiten.Vertex
	floorIndices  []uint32
	floorRuns     [2][]floorRun
}

// treeCoverEdge is a side of a column of cells: its perspective column and
// how much perspective rows shrink toward the horizon there.
type treeCoverEdge struct{ x, scale float64 }

// treeCoverColumn is the first column of cells reaching right of a perspective
// column's side, the last one reaching left of it, and the row scale there.
type treeCoverColumn struct {
	right, left int
	scale       float64
}

// coverArm is a crossed standee's arm as the grid tests it: the near sticker,
// which its shaders paint over all its other layers. Reciprocal depth and
// source U over depth are affine in the perspective column.
type coverArm struct {
	cell                     uint16
	art                      *solidArt
	left, right              float64 // the perspective columns it is drawn over
	inv, invStep, uq, uqStep float64
	from, to                 float64 // the half of the surface it shows
	mirrored                 bool
	rowScale, rowOffset      float64 // v = rows below the horizon * depth * rowScale + rowOffset
	width, height            float64 // of the art, in texels
	reach                    float64 // texels a sample reads around its own
	fine, footprint          float64 // the finest level's texel; the slab's own footprint
}

// prepareTreeCover fills the grid from the frame's crossed trees and walls.
// Only the complete world pass has one: a pass that draws a part of the world
// alone draws all of it.
// The walls' depths must be final.
func (r *Renderer) prepareTreeCover(screen *ebiten.Image) {
	c := &r.treeCover
	c.ready = false
	c.near = c.near[:0]
	for i := range r.unifiedSprites {
		s := &r.unifiedSprites[i]
		if s.treeArmOnly && s.panelArms == 0 && s.treeArmHi-s.treeArmLo+1 >= treeCoverMinColumns && i < math.MaxUint16 {
			c.near = append(c.near, i)
		}
	}
	if len(c.near) == 0 {
		return
	}
	c.configure(r.game, worldProjectionOf(screen))
	c.measureWalls(r.game.depthBuffer)
	slices.SortFunc(c.near, func(a, b int) int {
		return cmp.Or(cmp.Compare(r.unifiedSprites[a].depthPerp, r.unifiedSprites[b].depthPerp), cmp.Compare(a, b))
	})
	c.arms = c.arms[:0]
	for _, i := range c.near {
		if arm, ok := r.coverArmOf(screen, &r.unifiedSprites[i]); ok {
			arm.cell = uint16(i + 1)
			c.arms = append(c.arms, arm)
		}
	}
	if len(c.arms) == 0 {
		return
	}
	clear(c.cells)
	c.found.Store(0)
	c.lanes = min(treeCoverMaxLanes, runtime.GOMAXPROCS(0))
	if t := r.game.threading; t != nil && t.ParallelRenderer != nil && c.lanes > 1 {
		t.ParallelRenderer.RunLanes(c.lanes, c)
	} else {
		c.lanes = 1
		c.RunLane(0)
	}
	c.ready = c.found.Load()*treeCoverMinShare >= int64(len(c.cells))
}

// finish ends the frame's grid. The arms' art belongs to their tokens.
func (c *treeCover) finish() {
	c.ready, c.place = false, 0
	clear(c.arms)
	c.arms = c.arms[:0]
}

// configure lays the grid over the frame. It changes only with the view.
func (c *treeCover) configure(g *MMGame, projection paniniProjection) {
	width, height, horizon := g.worldWidth(), g.worldHeight(), g.viewHorizon()
	if len(c.edges) > 0 && c.projection == projection && c.width == width && c.height == height && c.horizon == horizon {
		return
	}
	c.projection, c.width, c.height, c.horizon = projection, width, height, horizon
	c.columns, c.rows = mathutil.CeilDiv(width, treeCoverCell), mathutil.CeilDiv(height, treeCoverCell)
	c.cells = make([]uint16, c.columns*c.rows)
	c.slack, c.bend = 0, 0
	if projection.distance != 0 {
		c.slack = treeCoverPaniniSlack
		c.bend = projection.distance / (projection.focal * projection.focal * projection.scale)
	}
	c.edges, c.at = c.edges[:0], c.at[:0]
	for i := 0; i <= c.columns; i++ {
		x, _ := projection.sourcePoint(float64(min(i*treeCoverCell, width)), horizon)
		c.edges = append(c.edges, treeCoverEdge{x, 1 / projection.columnMagnification(x)})
	}
	for x := 0; x <= width; x++ {
		side := float64(x)
		c.at = append(c.at, treeCoverColumn{
			right: max(firstEdge(c.edges, math.Nextafter(side, math.Inf(1)))-1, 0),
			left:  min(firstEdge(c.edges, side), c.columns) - 1,
			scale: 1 / projection.columnMagnification(side),
		})
	}
}

// measureWalls finds the most reciprocal depth a tree's shaders can take for
// the wall over each column of cells. They run a line through the depths at
// the centres of the screen columns, and half a column past the ends of a wall
// (standeeClipRun.emit), so the columns beside the cells count too.
func (c *treeCover) measureWalls(depths []float64) {
	c.walls = c.walls[:0]
	at := func(x int) float64 { return 1 / depths[min(max(x, 0), c.width-1)] }
	for i := range c.columns {
		first, last := int(c.edges[i].x)-1, int(math.Ceil(c.edges[i+1].x))
		before, wall, nearest := at(first-1), at(first), 0.
		for x := first; x <= last; x++ {
			after := at(x + 1)
			nearest = max(nearest, wall+max(0, wall-before, wall-after)/2)
			before, wall = wall, after
		}
		c.walls = append(c.walls, nearest)
	}
}

// coverArmOf measures a split arm for the grid; false when it may show what
// lies behind it: its art is not measured, or still turning over.
func (r *Renderer) coverArmOf(screen *ebiten.Image, s *UnifiedSpriteRenderData) (coverArm, bool) {
	slab, ok := r.crossArmSlab(s)
	if !ok || slab.flipBlend > 0 || slab.fade > 0 {
		return coverArm{}, false
	}
	minX, maxX := max(slab.minX, s.treeArmLo), min(slab.maxX, s.treeArmHi)
	near := &slab.surfaces[len(slab.surfaces)-1]
	mips := r.standeeMipCache[near.mipKey]
	slab.half = s.treeArmSide
	// The arm's own columns: one that its half ends in may be the other half's.
	raised, ok := r.standeeRaisedColumns(worldProjectionOf(screen), slab, *near, minX, maxX)
	if !ok || mips == nil || len(mips.rows) == 0 || mips.rows[0].solid == nil {
		return coverArm{}, false
	}
	size := near.img.Bounds().Size()
	a := coverArm{
		art: mips.rows[0].solid, left: float64(raised.first), right: float64(raised.last + 1), mirrored: near.mirrored,
		width: float64(size.X), height: float64(size.Y),
	}
	if a.art.columns != mathutil.CeilDiv(size.X, treeCoverBlock) || a.art.rows != mathutil.CeilDiv(size.Y, treeCoverBlock) {
		return coverArm{}, false
	}
	a.from, a.to = slab.raisedSpan()

	// standeeColumnIntersection's depth and U, as lines over the columns.
	cam, basis, w := r.game.camera, r.cameraBasis(), r.game.worldWidth()
	ex, ey := near.p0x-cam.X, near.p0y-cam.Y
	facing := near.dx*ey - near.dy*ex
	if math.Abs(facing) < 1e-9 {
		return coverArm{}, false
	}
	at := func(x float64) (inv, uq float64) {
		rx, ry := standeeRayAtScreenX(x, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
		return (near.dx*ry - near.dy*rx) / facing, (rx*ey - ry*ex) / facing
	}
	inv, uq := at(float64(w))
	a.inv, a.uq = at(0)
	a.invStep, a.uqStep = (inv-a.inv)/float64(w), (uq-a.uq)/float64(w)
	p := slab.projection(r.game.viewHorizon())
	if !(p.heightScale > 0) {
		return coverArm{}, false
	}
	a.rowScale, a.rowOffset = 1/p.heightScale, 1-p.bottomScale/p.heightScale

	// A bilinear sample of a level reads a texel and a half around itself; a
	// level reduced from an odd size averages up to one more.
	sampling := standeeSamplingOf(screen, &slab, minX, maxX, a.width, a.height, len(mips.levels))
	texel := func(level int) float64 {
		across, down := mipTexel(size, mips.levels[level].Bounds().Size())
		return max(across, down)
	}
	a.fine = texel(sampling.level)
	coarse := texel(sampling.next)
	a.reach = 1.5*coarse + .5
	if coarse != float64(int(1)<<sampling.next) {
		a.reach += coarse
	}
	a.footprint = sampling.footprintX
	return a, true
}

// RunLane tests every c.lanes-th column of cells (rendering.LaneWork).
func (c *treeCover) RunLane(lane int) {
	found := 0
	for i := range c.arms {
		a := &c.arms[i]
		first := firstEdge(c.edges, a.left)
		for column := first + ((lane-first)%c.lanes+c.lanes)%c.lanes; column < c.columns && c.edges[column+1].x <= a.right; column += c.lanes {
			found += c.cover(a, column)
		}
	}
	c.found.Add(int64(found))
}

// firstEdge is the first edge at or right of perspective column x.
func firstEdge(edges []treeCoverEdge, x float64) int {
	i, _ := slices.BinarySearchFunc(edges, x, func(e treeCoverEdge, x float64) int { return cmp.Compare(e.x, x) })
	return i
}

// cover marks the free cells of one column that arm a fills with solid art,
// and returns how many.
func (c *treeCover) cover(a *coverArm, column int) (found int) {
	e0, e1 := c.edges[column], c.edges[column+1]
	inv0, inv1 := a.inv+a.invStep*e0.x, a.inv+a.invStep*e1.x
	invMin, invMax := min(inv0, inv1), max(inv0, inv1)
	// Whole in front of the camera and of every wall there.
	if invMin <= 0 || 1/invMax < standeeMinDepth || invMin <= c.walls[column]*treeCoverWallMargin {
		return 0
	}
	u0, u1 := (a.uq+a.uqStep*e0.x)/inv0, (a.uq+a.uqStep*e1.x)/inv1
	u0, u1 = min(u0, u1), max(u0, u1)
	if u0 < a.from || u1 > a.to {
		return 0
	}
	if a.mirrored {
		u0, u1 = 1-u1, 1-u0
	}
	// v runs with rows from the horizon at a rate between these two.
	slow, fast := a.rowScale*min(e0.scale, e1.scale)/invMax, a.rowScale*max(e0.scale, e1.scale)/invMin
	// The most texels a pixel here steps along either axis: U over depth and
	// reciprocal depth are lines, so U changes fastest where the depth is
	// greatest. A face seen at an angle changes its rows across the screen too,
	// the most in the row farthest from the horizon.
	pixels := float64(min((column+1)*treeCoverCell, c.width) - column*treeCoverCell)
	stepX := math.Abs(a.uqStep*a.inv-a.uq*a.invStep) / (invMin * invMin) * (e1.x - e0.x) / pixels * a.width
	slant := max(math.Abs(a.rowOffset), math.Abs(1-a.rowOffset)) *
		((invMax-invMin)/invMin + math.Abs(e1.scale-e0.scale)/min(e0.scale, e1.scale)) / pixels
	stepY := math.Hypot(fast, slant) * a.height
	reach := a.reach + c.slack*max(stepX, stepY) + standeeTapsReach(max(stepX, stepY, a.footprint), a.fine)

	x0, x1 := (u0*a.width+.5-reach)/treeCoverBlock, (u1*a.width+.5+reach)/treeCoverBlock
	left := a.art.column(max(int(x0), 0))
	right := a.art.column(min(int(x1)+1, a.art.columns))

	// The rows of cells inside the art. Its first and last ones fade out
	// (standeeRowCoverage).
	start := max(stepY, 1) / (a.height - 1)
	end := 1 - start
	top, bottom := (start-a.rowOffset)/slow, (end-a.rowOffset)/slow
	if top < 0 {
		top = (start - a.rowOffset) / fast
	}
	if bottom > 0 {
		bottom = (end - a.rowOffset) / fast
	}
	from := max(int(math.Ceil((c.horizon+top)/treeCoverCell)), 0)
	to := min(int(math.Floor((c.horizon+bottom)/treeCoverCell)), c.rows)
	if from >= to {
		return 0
	}
	// block is the square holding the art's row a number of texels past the
	// screen row's.
	block := func(row int, low, high, past float64) int {
		y := float64(row*treeCoverCell) - c.horizon
		rate := low
		if y < 0 {
			rate = high
		}
		return min(max(int(((y*rate+a.rowOffset)*(a.height-1)+.5+past)/treeCoverBlock), 0), a.art.rows-1)
	}
	holes := func(row int) uint16 { return right[row] - left[row] }
	cells := c.cells[column*c.rows : (column+1)*c.rows]
	solid := holes(block(from, slow, fast, -reach)) == holes(block(to, fast, slow, reach)+1)
	for row := from; row < to; row++ {
		if cells[row] == 0 && (solid || holes(block(row, slow, fast, -reach)) == holes(block(row+1, fast, slow, reach)+1)) {
			cells[row] = a.cell
			found++
		}
	}
	return found
}

// floorRun is a stretch of open cells in a row, and its quad.
type floorRun struct {
	first, last int
	vertices    int
}

// openFloor is the floor quad without the cells the trees hide, as one quad
// per run of open cells, joined over the rows that share it; false when there
// is nothing to leave out. Every vertex carries the quad's own attributes:
// the floor's shader works from the pixel alone.
func (c *treeCover) openFloor(quad [4]ebiten.Vertex) ([]ebiten.Vertex, []uint32, bool) {
	if !c.ready {
		return nil, nil, false
	}
	vertices, indices := c.floorVertices[:0], c.floorIndices[:0]
	above, runs := c.floorRuns[0][:0], c.floorRuns[1][:0]
	top, bottom := quad[0].DstY, quad[3].DstY
	for row := max(int(top)/treeCoverCell, 0); row < c.rows && float32(row*treeCoverCell) < bottom; row++ {
		y0, y1 := max(top, float32(row*treeCoverCell)), min(bottom, float32((row+1)*treeCoverCell))
		runs = runs[:0]
		next := 0
		for column := 0; column < c.columns; column++ {
			if c.cells[column*c.rows+row] != 0 {
				continue
			}
			run := floorRun{first: column}
			for column+1 < c.columns && c.cells[(column+1)*c.rows+row] == 0 {
				column++
			}
			run.last = column
			for next < len(above) && above[next].first < run.first {
				next++
			}
			if next < len(above) && above[next].first == run.first && above[next].last == run.last {
				run.vertices = above[next].vertices
				vertices[run.vertices+2].DstY, vertices[run.vertices+3].DstY = y1, y1
			} else {
				run.vertices = len(vertices)
				x0, x1 := float32(run.first*treeCoverCell), float32(min((run.last+1)*treeCoverCell, c.width))
				cells := quad
				for i, at := range [4][2]float32{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
					cells[i].DstX, cells[i].DstY = at[0], at[1]
				}
				vertices, indices = appendQuad(vertices, indices, &cells)
			}
			runs = append(runs, run)
		}
		above, runs = runs, above
	}
	c.floorVertices, c.floorIndices = vertices, indices
	c.floorRuns = [2][]floorRun{above, runs}
	return vertices, indices, true
}

// orderBy turns the arms in the cells into painter places, one past an arm's
// place in keys: an arm hides what has a lower one.
func (c *treeCover) orderBy(keys []spritePaintKey) {
	if !c.ready {
		return
	}
	if len(keys) >= math.MaxUint16 {
		c.ready = false
		return
	}
	c.places = slices.Grow(c.places[:0], len(keys)+1)[:len(keys)+1]
	c.places[0] = 0
	for i, key := range keys {
		c.places[key.index+1] = uint16(i + 1)
	}
	for i, arm := range c.cells {
		c.cells[i] = c.places[arm]
	}
}

// hidden reports whether arms painted over the one being drawn hide every one
// of the cells first..last of a row.
func (c *treeCover) hidden(row, first, last int) bool {
	for at := first*c.rows + row; at <= last*c.rows+row; at += c.rows {
		if c.cells[at] <= c.place {
			return false
		}
	}
	return true
}

// coverStrip is a stretch of perspective columns on the grid: the cells it
// lies in, and how much perspective rows shrink toward the horizon at its ends.
type coverStrip struct {
	first, last           int
	leftScale, rightScale float64
}

func (c *treeCover) stripOver(left, right float64) coverStrip {
	a, b := &c.at[max(int(left), 0)], &c.at[min(int(math.Ceil(right)), c.width)]
	s := coverStrip{first: a.right, last: b.left, leftScale: a.scale, rightScale: b.scale}
	if c.projection.distance != 0 {
		if left != math.Trunc(left) {
			s.leftScale = 1 / c.projection.columnMagnification(left)
		}
		if right != math.Trunc(right) {
			s.rightScale = 1 / c.projection.columnMagnification(right)
		}
	}
	return s
}

// rowsOver is the rows of cells that perspective rows top to bottom reach
// anywhere in the strip.
func (c *treeCover) rowsOver(s coverStrip, left, right, top, bottom float64) (from, to int) {
	least, most := 1/max(s.leftScale, s.rightScale), 1/min(s.leftScale, s.rightScale)
	if left < c.projection.center && right > c.projection.center {
		most = c.projection.columnMagnification(c.projection.center)
	}
	reach := func(row, out, in float64) float64 {
		if row < c.horizon {
			out, in = in, out
		}
		return c.horizon + (row-c.horizon)*out
	}
	rows := float64(c.rows)
	from = int(min(max((reach(top, least, most)-c.slack)/treeCoverCell, 0), rows))
	to = int(math.Ceil(min(max((reach(bottom, most, least)+c.slack)/treeCoverCell, 0), rows)))
	return from, to
}

// hides reports whether near trees painted after place (0: any of them) fill
// the picture over all of perspective rows top..bottom of columns left..right.
func (c *treeCover) hides(left, right, top, bottom float64, place uint16) bool {
	if !c.ready {
		return false
	}
	strip := c.stripOver(left, right)
	if strip.first > strip.last {
		return false
	}
	from, to := c.rowsOver(strip, left, right, top, bottom)
	for column := strip.first; column <= strip.last; column++ {
		for _, arm := range c.cells[column*c.rows+from : column*c.rows+max(from, to)] {
			if arm <= place {
				return false
			}
		}
	}
	return true
}

// armHidden reports whether the arms painted over a slab's columns minX..maxX
// hide all of it there. One they hide nothing of is drawn whole.
func (r *Renderer) armHidden(slab *standeeSlab, minX, maxX int) bool {
	c := &r.treeCover
	if c.place == 0 || minX > maxX {
		return false
	}
	cam, basis, w := r.game.camera, r.cameraBasis(), r.game.worldWidth()
	p := slab.projection(r.game.viewHorizon())
	top, bottom := math.Inf(1), math.Inf(-1)
	left, right := float64(minX), float64(maxX+1)
	for _, i := range [2]int{0, len(slab.surfaces) - 1} {
		sf := &slab.surfaces[i]
		for _, x := range [2]float64{left, right} {
			rx, ry := standeeRayAtScreenX(x, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
			depth, _, ok := standeeColumnIntersection(cam.X, cam.Y, rx, ry, sf.p0x, sf.p0y, sf.dx, sf.dy)
			if !ok {
				return false
			}
			y0, y1, _ := p.atInverseDepth(1 / depth)
			top, bottom = min(top, float64(y0)), max(bottom, float64(y1))
		}
	}
	strip := c.stripOver(left, right)
	if strip.first > strip.last {
		return false
	}
	from, to := c.rowsOver(strip, left, right, top, bottom)
	open, hidden := false, false
	for column := strip.first; column <= strip.last; column++ {
		for _, arm := range c.cells[column*c.rows+from : column*c.rows+to] {
			if arm > c.place {
				hidden = true
			} else {
				open = true
			}
		}
		if open && hidden {
			return false
		}
	}
	if !hidden {
		c.place = 0
	}
	return !open
}

// appendStrip adds a strip of a standee - its left and right top corners, then
// the bottom ones - without the rows the arms painted over it hide. A strip's
// attributes run with X alone, so its rows can go without moving the rest: the
// lines of a cut may only lie inside the hidden rows, never outside them.
func (c *treeCover) appendStrip(vertices []ebiten.Vertex, indices []uint32, quad *[4]ebiten.Vertex) ([]ebiten.Vertex, []uint32) {
	left, right := float64(quad[0].DstX), float64(quad[1].DstX)
	if c.place == 0 || quad[0].DstY > quad[2].DstY || quad[1].DstY > quad[3].DstY {
		return appendQuad(vertices, indices, quad)
	}
	strip := c.stripOver(left, right)
	if strip.first > strip.last {
		return appendQuad(vertices, indices, quad)
	}
	first, end := c.rowsOver(strip, left, right, float64(min(quad[0].DstY, quad[1].DstY)), float64(max(quad[2].DstY, quad[3].DstY)))
	bend := c.bend * (right - left) * (right - left) / 8
	// line is a row of the presented picture at both ends of the strip, moved
	// by what the straight edge between them can miss of it.
	line := func(row, inside float64) (a, b float32) {
		y := row*treeCoverCell - c.horizon
		slack := math.Abs(y) * bend
		return float32(c.horizon + y*strip.leftScale + inside*(slack+c.slack*strip.leftScale)),
			float32(c.horizon + y*strip.rightScale + inside*(slack+c.slack*strip.rightScale))
	}
	rest := *quad
	for row := first; row < end; row++ {
		if !c.hidden(row, strip.first, strip.last) {
			continue
		}
		from := row
		for row+1 < end && c.hidden(row+1, strip.first, strip.last) {
			row++
		}
		if from > first && row+1 < end && row+1-from < treeCoverMinGap {
			continue
		}
		a0, b0 := line(float64(from), 1)
		a1, b1 := line(float64(row+1), -1)
		if from == first {
			a0, b0 = rest[0].DstY, rest[1].DstY
		}
		if row+1 == end {
			a1, b1 = rest[2].DstY, rest[3].DstY
		}
		// Only a gap that clears both slopes of the strip can be cut.
		if a1 < rest[0].DstY || b1 < rest[1].DstY || a0 > rest[2].DstY || b0 > rest[3].DstY || a0 > a1 || b0 > b1 {
			continue
		}
		if a0 > rest[0].DstY || b0 > rest[1].DstY {
			above := rest
			above[2].DstY, above[3].DstY = max(a0, rest[0].DstY), max(b0, rest[1].DstY)
			vertices, indices = appendQuad(vertices, indices, &above)
		}
		if a1 >= rest[2].DstY && b1 >= rest[3].DstY {
			return vertices, indices
		}
		rest[0].DstY, rest[1].DstY = min(a1, rest[2].DstY), min(b1, rest[3].DstY)
	}
	return appendQuad(vertices, indices, &rest)
}
