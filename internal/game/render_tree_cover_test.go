package game

import (
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/graphics"
	"ugataima/internal/world"
)

// What the near trees hide may be left out only where nothing of it shows:
// the frame must look the same with the grid as without one. Without measured
// art (standeeLevelRows.solid) there is no grid.
func TestTreeCoverKeepsThePicture(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	p, err := NewFxPreview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.g.Shutdown()
	g, r := p.g, p.g.gameLoop.renderer
	const w, h = 640, 480
	// Cut lines move a rounding here and there; a gap shows the sky or the
	// floor behind the tree.
	const rounding = 6
	g.handleResize(image.Pt(w, h), image.Pt(w, h))
	p.clearTransient()
	tile := func(key string) world.TileType3D {
		tt, ok := world.GlobalTileManager.GetTileTypeFromKey(key)
		if !ok {
			t.Fatalf("no tile %s", key)
		}
		return tt
	}
	tree, wall := tile("tree"), tile("wall")
	for y := range p.arena.Tiles {
		for x := 5; x < 11; x++ {
			if (x+y)%2 == 0 {
				p.arena.Tiles[y][x] = tree
			}
		}
		p.arena.Tiles[y][11] = wall
	}
	r.buildTransparentSpriteCache()
	ts := cfg.GetTileSize()
	g.setPartyPosition(p.homeX, p.homeY)
	frame := func(dst *ebiten.Image) []byte {
		dst.Clear()
		r.groundFX.prepared = false
		g.gameLoop.worldProjection = g.widePaniniProjection()
		g.gameLoop.renderProjectedWorld(dst)
		pix := make([]byte, 4*dst.Bounds().Dx()*dst.Bounds().Dy())
		dst.ReadPixels(pix)
		return pix
	}
	// Art still loading ends a frame while its trees are collected. The next
	// frame starts over instead of drawing on with half of them.
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
		defer dst.Deallocate()
		lantern := TransparentSpriteData{tileX: 5, tileY: 8, worldX: 5.5 * ts, worldY: 8.5 * ts, tileType: tile("castle_lantern"), spriteName: "stone_lantern"}
		trees := r.treeTilesCache
		r.treeTilesCache = append(slices.Clone(trees), lantern)
		r.treeSpatial.rebuild(r.treeTilesCache, ts)
		opened := false
		g.sprites.SetDeferredResourceHandler(func(request graphics.SpriteResourceRequest) bool {
			if request.Name != lantern.spriteName {
				return false
			}
			opened = r.crossedGeometry.active
			panic(loadingRenderMiss{})
		})
		var caught any
		func() {
			defer func() { caught = recover() }()
			frame(dst)
		}()
		g.sprites.SetDeferredResourceHandler(nil)
		r.treeTilesCache = trees
		r.treeSpatial.rebuild(trees, ts)
		if _, missed := caught.(loadingRenderMiss); !missed || !opened {
			t.Errorf("the frame ended with %v, its trees open %v: no interruption was tested", caught, opened)
		}
		if r.crossedGeometry.active || r.treeCover.ready {
			t.Errorf("the interrupted frame left its trees open %v, its grid %v", r.crossedGeometry.active, r.treeCover.ready)
		}
	})
	for _, panini := range []bool{false, true} {
		g.combatPreferences.WideView = panini
		for _, pose := range []struct{ x, y, turn float64 }{{0, 0, 0}, {.9, .45, .35}, {1.7, -.3, -.6}, {4.1, .1, .2}} {
			t.Run(fmt.Sprintf("panini=%v/%v", panini, pose), func(t *testing.T) {
				g.setPartyPosition(p.homeX+pose.x*ts, p.homeY+pose.y*ts)
				g.camera.Angle = p.homeA + pose.turn
				runOnDrawFrame(func(_ *ebiten.Image) {
					dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
					defer dst.Deallocate()
					frame(dst) // the art is prepared on first use
					clear(r.treeCover.cells)
					r.treeCover.floorVertices = r.treeCover.floorVertices[:0]
					cut := frame(dst)
					hidden := 0
					for _, arm := range r.treeCover.cells {
						if arm != 0 {
							hidden++
						}
					}
					if hidden <= len(r.treeCover.cells)/20 {
						t.Errorf("the trees hide %d of %d cells: nothing was tested", hidden, len(r.treeCover.cells))
					}
					var drawn, x0, y0, x1, y1 float32
					for i, quad := 0, r.treeCover.floorVertices; i < len(quad); i += 4 {
						a, b := quad[i], quad[i+3]
						if i == 0 {
							x0, y0, x1, y1 = a.DstX, a.DstY, b.DstX, b.DstY
						}
						drawn += (b.DstX - a.DstX) * (b.DstY - a.DstY)
						x0, y0, x1, y1 = min(x0, a.DstX), min(y0, a.DstY), max(x1, b.DstX), max(y1, b.DstY)
					}
					if floor := (x1 - x0) * (y1 - y0); drawn == 0 || drawn >= .99*floor {
						t.Errorf("%g of the floor's %g pixels were drawn: nothing was left out", drawn, floor)
					}
					for _, mips := range r.standeeMipCache {
						for i := range mips.rows {
							defer func(rows *standeeLevelRows, solid *solidArt) { rows.solid = solid }(&mips.rows[i], mips.rows[i].solid)
							mips.rows[i].solid = nil
						}
					}
					whole, most, at := frame(dst), 0., 0
					for i := range whole {
						if d := math.Abs(float64(whole[i]) - float64(cut[i])); d > most {
							most, at = d, i/4
						}
					}
					if most > rounding {
						t.Errorf("pixel %d,%d differs by %g levels", at%g.worldWidth(), at/g.worldWidth(), most)
					}
				})
			})
		}
	}
}

// The last rows of a tree fade into the ground over the length of a pixel's
// step through the art, and the floor shows through them. On a face seen along
// its length the rows run steeply across the screen too, so the fade reaches
// far above the last row. No cell it touches may count as hidden. The steps are
// taken between neighbouring pixels, as the shaders take them.
func TestTreeCoverLeavesTheGroundFadeOpen(t *testing.T) {
	g, r := solidTreeWorld(t, 1920, 1080)
	ts := float64(g.config.GetTileSize())
	for x := range g.depthBuffer {
		g.depthBuffer[x] = g.camera.ViewDist
	}
	dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
	defer dst.Deallocate()
	treeX, treeY := TileCenterFromTile(10, 10, ts)
	g.camera.Angle = math.Pi / 4 // along one plane of the cross
	previous := activeWorldRaster
	defer func() { activeWorldRaster = previous }()
	for _, panini := range []bool{false, true} {
		g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = panini, !panini
		projection := g.widePaniniProjection()
		if (projection.distance != 0) != panini {
			t.Fatalf("fixture: Panini %v is drawn with distance %g", panini, projection.distance)
		}
		activeWorldRaster = &paniniRasterizer{target: dst, projection: projection}
		for _, tiles := range [][2]float64{{1.1, .008}, {1.53, .02}, {1.53, .3}} {
			forward, right := tiles[0]*ts, tiles[1]*ts+g.standeeHalfThickness()
			basis := r.cameraBasis()
			g.camera.X = treeX - basis.dirX*forward + basis.dirY*right
			g.camera.Y = treeY - basis.dirY*forward - basis.dirX*right
			r.crossedGeometry.begin()
			r.unifiedSprites = r.splitCrossedTreesForPainterOrder([]UnifiedSpriteRenderData{solidTreeAt(g, 10, 10)}, 0, 1)
			r.prepareTreeCover(dst)
			c, hidden := &r.treeCover, 0
			for cell, owner := range c.cells {
				if owner == 0 {
					continue
				}
				hidden++
				slab, ok := r.crossArmSlab(&r.unifiedSprites[owner-1])
				if !ok {
					t.Fatal("a cell hidden by an arm that is not drawn")
				}
				near, rows := slab.surfaces[len(slab.surfaces)-1], slab.projection(g.viewHorizon())
				height := float64(near.img.Bounds().Dy())
				// row is the art's row under a pixel's centre.
				row := func(x, y int) float64 {
					sx, sy := projection.sourcePoint(float64(x)+.5, float64(y)+.5)
					rx, ry := standeeRayAtScreenX(sx, g.worldWidth(), basis.dirX, basis.dirY, basis.planeX, basis.planeY)
					depth, _, _ := standeeColumnIntersection(g.camera.X, g.camera.Y, rx, ry, near.p0x, near.p0y, near.dx, near.dy)
					top, bottom, _ := rows.atInverseDepth(1 / depth)
					return (sy - float64(top)) / float64(bottom-top) * (height - 1)
				}
				x0, y0 := cell/c.rows*treeCoverCell, cell%c.rows*treeCoverCell
				for y := y0; y < min(y0+treeCoverCell, g.worldHeight()); y++ {
					for x := x0; x < min(x0+treeCoverCell, g.worldWidth()); x++ {
						step := math.Hypot(row(x|1, y)-row(x&^1, y), row(x, y|1)-row(x, y&^1))
						if left := height - 1 - row(x, y); left < step {
							t.Fatalf("Panini %v, %v tiles away: pixel %d,%d is hidden, and shows %.3f of the floor", panini, tiles, x, y, 1-left/step)
						}
					}
				}
			}
			r.crossedGeometry.end()
			if hidden == 0 {
				t.Errorf("Panini %v, %v tiles away: the tree hides nothing, so nothing was tested", panini, tiles)
			}
		}
	}
}
