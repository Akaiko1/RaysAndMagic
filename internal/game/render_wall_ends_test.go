package game

import (
	"math"
	"slices"
	"testing"

	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// A block's picture ends where its outermost corner stands, wherever the rays
// fall: the drawn end is half a column past it at every step of a walk, so it
// moves with the party and not from column to column. Where a face ends inside a
// column, the rows of the slice stay between the depths of its own block, also
// if the plane of a wall far behind happens to cross its plane there. The end
// goes on at such a depth too, and at the sides of a Panini picture, where a
// final pixel holds several columns, it stops at a nearer wall. Past the corner
// of a near block, whose steep second face turns up a hair wide, the drawn edge
// moves on without a jump, and the end shows the face whose depth it has.
func TestWallEndsFollowTheirCorners(t *testing.T) {
	cfg := loadTestConfig(t)
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig(testRepoPath("assets/tiles.yaml")); err != nil {
		t.Fatal(err)
	}
	old := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = old })
	world.GlobalTileManager = tm
	wall, ok := tm.GetTileTypeFromKey("church_wall")
	if !ok || !texturedWall(wall) {
		t.Fatal("church_wall is not a textured wall")
	}
	w := newTestWorldSized(cfg, 24, 14)
	// x0, y0, x1, y1 in tiles: apart from each other, none hollow.
	blocks := [][4]int{{4, 4, 7, 5}, {9, 2, 10, 3}, {21, 1, 22, 2}, {12, 6, 14, 9}, {8, 11, 9, 12}, {5, 9, 6, 10}}
	blockAt := func(h *RaycastHit) int {
		for i, b := range blocks {
			if h != nil && h.TileX >= b[0] && h.TileX < b[2] && h.TileY >= b[1] && h.TileY < b[3] {
				return i
			}
		}
		return -1
	}
	for _, b := range blocks {
		for y := b[1]; y < b[3]; y++ {
			for x := b[0]; x < b[2]; x++ {
				w.Tiles[y][x] = wall
			}
		}
	}
	g := newTestGame(cfg, w)
	g.renderHelper = NewRenderingHelper(g)
	g.combatPreferences.WideView = true
	r := &Renderer{game: g}
	ts, rayWidth := cfg.GetTileSize(), float64(cfg.Graphics.ColumnsPerRay())
	g.camera.X, g.camera.ViewDist = 1.5*ts, 21*ts // short of the map's edge: open sky
	ends := 0
	for _, angle := range []float64{0, .35} {
		g.camera.Angle = angle
		for y := 1.98; y < 3.5; y += .071 {
			g.camera.Y = y * ts
			r.precomputeRayDirections()
			at := func(x, y float64) (column, depth float64) { // the test's own projection
				x, y = x-1.5, y-g.camera.Y/ts
				depth = x*math.Cos(angle) + y*math.Sin(angle)
				side := (y*math.Cos(angle) - x*math.Sin(angle)) / depth
				half := math.Hypot(r.rayBasis.planeX, r.rayBasis.planeY)
				return (side/half + 1) / 2 * float64(len(r.rayDirectionsX)), depth
			}
			results := make([]rendering.RaycastResult, len(r.rayDirectionsX))
			for i := range results {
				hit := r.performMultiHitRaycastWithDirection(r.rayDirectionsX[i], r.rayDirectionsY[i], nil)
				results[i].TileType = &hit
			}
			r.placeWalls(nil, results)
			for i := range results {
				hit, next := nearestWall(results, i), nearestWall(results, i+1)
				for side, beside := range []*RaycastHit{nearestWall(results, i-1), next} {
					if hit == nil || beside != nil && beside.WallSide == hit.WallSide && beside.WallGridLine == hit.WallGridLine {
						continue // the face goes on into the next tile
					}
					if blockAt(hit) < 0 {
						continue // the map's border
					}
					near, far, own := math.Inf(1), 0., blocks[blockAt(hit)]
					for _, c := range [4][2]int{{0, 1}, {2, 1}, {0, 3}, {2, 3}} {
						_, depth := at(float64(own[c[0]]), float64(own[c[1]]))
						near, far = min(near, depth), max(far, depth)
					}
					if d := r.wallSideDepth(hit, beside, i, side) / ts; d < near-1e-9 || d > far+1e-9 {
						t.Fatalf("y %.3f column %d: side %d stands at %g, the block at %g to %g", y, i, side, d, near, far)
					}
				}
				left, right := blockAt(hit), blockAt(next)
				r.wallEnds, r.wallJoins = r.wallEnds[:0], r.wallJoins[:0]
				if i+1 < len(results) && !onOnePlane(hit, next) {
					r.addWallEnds(nil, results, i+1)
				}
				if left == right || i+1 == len(results) {
					continue
				}
				block, step := left, 1.
				if left < 0 || right >= 0 && next.Distance < hit.Distance {
					block, step = right, -1
				}
				want := math.Inf(-1)
				for _, c := range [4][2]int{{0, 1}, {2, 1}, {0, 3}, {2, 3}} {
					column, _ := at(float64(blocks[block][c[0]]), float64(blocks[block][c[1]]))
					want = max(want, column*step)
				}
				want = (want*step + .5*step) * rayWidth
				if len(r.wallEnds) != 1 || math.Abs(r.wallEnds[0].solid-want) > 1e-6 {
					t.Fatalf("angle %g, y %.3f: block %d ends at %g, drawn %+v", angle, y, block, want, r.wallEnds)
				}
				far := 0.
				for _, c := range [4][2]int{{0, 1}, {2, 1}, {0, 3}, {2, 3}} {
					_, depth := at(float64(blocks[block][c[0]]), float64(blocks[block][c[1]]))
					far = max(far, depth)
				}
				if r.wallEnds[0].hit.Distance > far*ts+1e-9 {
					t.Fatalf("angle %g, y %.3f: the end of block %d goes on at depth %g, its farthest corner stands at %g", angle, y, block, r.wallEnds[0].hit.Distance/ts, far)
				}
				ends++
			}
		}
	}
	if ends < 100 {
		t.Fatalf("only %d ends seen", ends)
	}

	const samples = 4 // a column
	g.camera.X = 2.5 * ts
	for _, angle := range []float64{0, .1} {
		g.camera.Angle = angle
		var last []float64
		turned := false
		for y := 4.001; y > 3.98; y -= 1e-5 {
			g.camera.Y = y * ts
			r.precomputeRayDirections()
			results := make([]rendering.RaycastResult, len(r.rayDirectionsX))
			corner := int((math.Tan(-angle)/math.Hypot(r.rayBasis.planeX, r.rayBasis.planeY) + 1) / 2 * float64(len(results)))
			for i := range results {
				hit := MultiRaycastHit{}
				if i > corner-6 && i < corner+6 {
					hit = r.performMultiHitRaycastWithDirection(r.rayDirectionsX[i], r.rayDirectionsY[i], nil)
				}
				results[i].TileType = &hit
			}
			r.placeWalls(nil, results)
			tops := make([]float64, 12*samples) // above the horizon
			top := func(depth float64) float64 {
				_, foot := g.renderHelper.CalculateWallDimensionsWithHeightF(depth, 1)
				return foot
			}
			for s := range tops {
				x := float64(corner-6) + float64(s)/samples
				i := int(x)
				if hit := nearestWall(results, i); blockAt(hit) == 0 {
					turned = turned || hit.WallSide == 1
					a, b := top(r.wallSides[i][0]), top(r.wallSides[i][1])
					tops[s] = a + (b-a)*(x-float64(i))
				}
				for _, end := range r.wallEnds {
					if left, right := end.columns(int(rayWidth)); blockAt(&end.hit) == 0 && x*rayWidth >= left && x*rayWidth < right {
						tops[s] = top(end.hit.Distance)
						if front := math.Abs(end.hit.Distance-1.5*ts) < 1e-6; angle == 0 && front != (end.hit.WallSide == 0) {
							t.Fatalf("y %.5f: the end shows side %d at depth %g", y, end.hit.WallSide, end.hit.Distance/ts)
						}
					}
				}
			}
			for s := range last {
				if tops[s] != 0 && last[s] != 0 && math.Abs(tops[s]-last[s]) > 12 {
					t.Fatalf("angle %g, y %.5f: the wall's foot jumps from %g to %g at sample %d", angle, y, last[s], tops[s], s)
				}
			}
			last = tops
		}
		if !turned {
			t.Fatalf("angle %g: the second face never got a ray", angle)
		}
	}

	// The corner of the farther block stands less than a column beside the
	// nearer one, and the ramp there is several columns wide.
	screen := ebiten.NewImage(g.worldWidth(), g.worldHeight())
	var raster paniniRasterizer
	previous := activeWorldRaster
	defer func() { activeWorldRaster = previous }()
	activeWorldRaster = &raster
	g.camera.X, g.camera.Angle = 1.003947*ts, .2
	stopped := 0
	for y := 1.2; y < 1.7; y += .0005 {
		g.camera.Y = y * ts
		r.precomputeRayDirections()
		raster.configure(screen, g.widePaniniProjection())
		results := make([]rendering.RaycastResult, len(r.rayDirectionsX))
		for i := range results {
			hit := MultiRaycastHit{}
			if i >= len(results)*9/10 {
				hit = r.performMultiHitRaycastWithDirection(r.rayDirectionsX[i], r.rayDirectionsY[i], nil)
			}
			results[i].TileType = &hit
		}
		r.placeWalls(screen, results)
		for _, end := range r.wallEnds {
			if end.column < len(results)*9/10+8 {
				continue // beside the columns left out
			}
			if end.reach != end.gone {
				stopped++
			}
			left, right := end.columns(int(rayWidth))
			for x := left; x < right; x++ {
				if past := nearestWall(results, int(x/rayWidth)); past != nil && past.Distance < end.hit.Distance {
					t.Fatalf("y %.4f: an end %g tiles away covers column %g, whose wall stands at %g", y, end.hit.Distance/ts, x, past.Distance/ts)
				}
			}
		}
	}
	if stopped == 0 {
		t.Fatal("no end met a nearer wall")
	}

	// Two tiles in line, seen along their side: the corner is the far tile's,
	// while half a column before it the near tile still shows.
	activeWorldRaster = nil
	for _, b := range blocks {
		for y := b[1]; y < b[3]; y++ {
			clear(w.Tiles[y][b[0]:b[2]])
		}
	}
	w.Tiles[4][5], w.Tiles[3][5] = wall, wall
	g.camera.Y, g.camera.Angle = 6.5*ts, -math.Pi/2
	r.precomputeRayDirections()
	middle := float64(len(r.rayDirectionsX)) / 2
	g.camera.X = (5 - 2.5*math.Hypot(r.rayBasis.planeX, r.rayBasis.planeY)/middle) * ts // the corner is .71 columns off the middle
	results := make([]rendering.RaycastResult, len(r.rayDirectionsX))
	for i := range results {
		hit := MultiRaycastHit{}
		if math.Abs(float64(i)-middle) < 8 {
			hit = r.performMultiHitRaycastWithDirection(r.rayDirectionsX[i], r.rayDirectionsY[i], nil)
		}
		results[i].TileType = &hit
	}
	r.placeWalls(nil, results)
	near := slices.IndexFunc(r.wallEnds, func(end wallEnd) bool { return end.column == int(middle) && end.step == -1 })
	if near < 0 || r.wallEnds[near].hit.TileX != 5 || r.wallEnds[near].hit.TileY != 4 {
		t.Fatalf("the end beside column %g shows another tile than 5, 4: %+v", middle, r.wallEnds)
	}
}
