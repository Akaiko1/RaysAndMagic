package game

import (
	"bytes"
	"image"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/monster"
)

// The rim's wall cut reads one depth per column: the token's nearest drawn
// surface there, or in a column none crosses that of the crossed column
// nearest on screen. A deeper value lets a wall in front of the visible part
// cut the rim; a shallower one lets the rim glow over a wall hiding the token.
// A mesh prop's rim column also paints where the face giving it its depth
// paints, so each column is drawn in exactly one band of the painter.
func TestHoverRimDepthIsTheNearestDrawnSurface(t *testing.T) {
	g, _ := summonTileWorld(t)
	g.appScreen = AppScreenInGame
	g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = 640, 480
	g.camera.FOV = squareProjectionFOV(640, 480)
	g.camera.X, g.camera.Y, g.camera.Angle = 1000, 1000, 0 // looking along +X
	r := &Renderer{game: g}
	w := g.worldWidth()
	bounds := image.Rect(0, 0, w, g.worldHeight())
	basis := r.cameraBasis()
	ray := func(x int) (float64, float64) {
		return standeeRayAtScreenX(float64(x)+0.5, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
	}
	layer := new(ebiten.Image) // a drawn layer; its pixels are never read
	// segment is a surface from (x0, y0) to (x1, y1), relative to the camera.
	segment := func(x0, y0, x1, y1 float64) standeeSurface {
		return standeeSurface{p0x: g.camera.X + x0, p0y: g.camera.Y + y0, dx: x1 - x0, dy: y1 - y0, img: layer}
	}
	// face is a mesh triangle over view columns lo..hi at one depth; its
	// painter depth (its centre's) lies paintLag behind.
	const paintLag = 0.5
	face := func(lo, hi, depth float64) worldMeshFace {
		var f worldMeshFace
		for i, x := range [3]float64{lo, hi, (lo + hi) / 2} {
			f.vertices[i] = ebiten.Vertex{DstX: float32(x), DstY: [3]float32{100, 100, 140}[i], Custom2: float32(1 / depth)}
		}
		f.depth = depth + paintLag
		return f
	}
	slab := standeeSlab{centerDepth: 100, centerSize: 300, bottomY: 400}

	for _, tc := range []struct {
		name   string
		flat   *hoverHaloFlat
		layers []standeeSurface
		ends   []standeeSurface
		want   func(x int) (float64, bool) // expected depth, and whether column x is checked
	}{
		{
			name: "billboard: its one plane",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 140, bottom: 90, depth: 80},
			want: func(x int) (float64, bool) { return 80, x >= 100 && x < 140 },
		},
		{
			name: "mesh prop: a column past the near face keeps the far face's depth",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 151, 70), face(140, 201, 90)}},
			want: func(x int) (float64, bool) {
				if x <= 150 {
					return 70, x >= 100
				}
				return 90, x <= 200
			},
		},
		{
			name: "mesh prop pieces apart: a gap column takes the piece nearer on screen",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 121, 90), face(180, 201, 70)}},
			want: func(x int) (float64, bool) {
				if x < 150 { // columns 100..120 are the far piece's, 150 is the gap's middle
					return 90, x >= 100
				}
				return 70, x <= 200
			},
		},
		{
			name:   "slab face-on: the near layer",
			layers: []standeeSurface{segment(104, -20, 104, 20), segment(102, -20, 102, 20), segment(100, -20, 100, 20)},
			want: func(x int) (float64, bool) {
				rx, ry := ray(x)
				return 100 / rx, math.Abs(ry*100/rx) < 19.9
			},
		},
		{
			name:   "slab edge-on: the end wall where it is nearer than every layer",
			layers: []standeeSurface{segment(70, 6, 130, 6), segment(70, 8, 130, 8), segment(70, 10, 130, 10)},
			ends:   []standeeSurface{segment(70, 6, 70, 10)},
			want: func(x int) (float64, bool) {
				rx, ry := ray(x)
				y := ry * 70 / rx // where the ray meets the slab's end
				return 70 / rx, y > 6.05 && y < 9.95
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &hoverHaloPass{capturing: true}
			if len(tc.layers) > 0 {
				s := slab
				s.surfaces = tc.layers
				p.captureSlab(s, 0, w-1, g.viewHorizon(), standeeWallOcclusion{})
				for _, e := range tc.ends {
					p.captureEndWall(e)
				}
			}
			p.capturing = false
			_, _, _, _, first, last, ok := r.hoverTokenShape(p, tc.flat, bounds)
			if !ok {
				t.Fatal("no rim shape")
			}
			checked := 0
			for x := first; x <= last; x++ {
				want, check := tc.want(x)
				if !check {
					continue
				}
				checked++
				if got := p.depth[x-first]; math.Abs(got-want) > 1e-3*want {
					t.Fatalf("column %d: rim depth %.3f, want %.3f", x, got, want)
				}
				if tc.flat != nil && len(tc.flat.faces) > 0 && math.Abs(p.paint[x-first]-(want+paintLag)) > 1e-3*want {
					t.Fatalf("column %d: rim paints at %.3f, want its face's %.3f", x, p.paint[x-first], want+paintLag)
				}
			}
			if checked == 0 {
				t.Fatal("fixture: no column checked")
			}
		})
	}

	t.Run("mesh prop rim bands: each column once, after its face", func(t *testing.T) {
		p := &hoverHaloPass{}
		flat := &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 151, 90), face(140, 201, 70)}}
		_, _, _, _, first, last, ok := r.hoverTokenShape(p, flat, bounds)
		if !ok {
			t.Fatal("no rim shape")
		}
		p.first, p.last, p.rimTop, p.rimBottom = first, last, 40, 100
		// The painter reaches the far face, then a sprite between the faces,
		// then the near face: one band before the sprite, one after it.
		drawn, after := map[int]int{}, math.Inf(1)
		for band, upTo := range []float64{90 + paintLag, 70 + paintLag} {
			verts, _, _ := r.hoverRimQuads(p, nil, bounds, first-5, last+5, hoverHaloColumns{banded: true, after: after, upTo: upTo})
			for v := 0; v < len(verts); v += 4 {
				x := int(verts[v].DstX)
				if x >= 100 && x < 140 && band != 0 || x > 151 && band != 1 {
					t.Fatalf("column %d rimmed in band %d, not with its face", x, band)
				}
				drawn[x]++
			}
			after = upTo
		}
		for x := first - 5; x <= last+5; x++ {
			if drawn[x] != 1 {
				t.Fatalf("column %d rimmed %d times, want once", x, drawn[x])
			}
		}
	})
}

// Hover may add a rim but must not move the opaque body. In Wide view a
// deferred sheet draw used to lose its projection when the mask took over.
func TestHoverKeepsProjectedSpriteInPlace(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	p, err := NewFxPreview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	g := p.g
	defer g.Shutdown()
	g.editorPreview = nil // enable gameplay pointer picking on the empty stage
	g.appScreen = AppScreenInGame
	g.combatPreferences.WideView = true
	fp := installFakePointer(t)
	size := image.Pt(960, 540)
	g.handleResize(size, size)
	ts := float64(cfg.GetTileSize())
	r := g.gameLoop.renderer
	g.gameLoop.worldProjection = g.widePaniniProjection()
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(size.X, size.Y)
		defer dst.Deallocate()
		previous := activeWorldRaster
		defer func() { activeWorldRaster = previous }()
		activeWorldRaster = &g.gameLoop.paniniRaster
		activeWorldRaster.configure(dst, g.gameLoop.worldProjection)
		for i := range g.depthBuffer {
			g.depthBuffer[i] = g.camera.ViewDist
		}
		draw := func() []byte {
			dst.Clear()
			r.drawAllSpritesSorted(dst)
			pixels := make([]byte, size.X*size.Y*4)
			dst.ReadPixels(pixels)
			return pixels
		}
		check := func(kind string) {
			fp.moveTo(-1, -1)
			r.standeeSheetOpts.Images[0] = nil
			plain := draw()
			if r.standeeSheetOpts.Images[0] == nil {
				t.Errorf("%s fixture did not use a reduced texture sheet", kind)
			}
			for i := 3; i < len(plain); i += 4 {
				if plain[i] == 255 {
					x, y := i/4%size.X, i/4/size.X
					if g.monsterAtScreen(x, y) != nil || g.findGroundContainerIndexAtScreen(x, y, cfg.InteractionDistance()) >= 0 {
						fp.moveTo(x, y)
						break
					}
				}
			}
			lit := draw()
			rim, lost := 0, 0
			for i := 3; i < len(plain); i += 4 {
				if plain[i] == 255 && lit[i] < 254 {
					lost++
				}
				if plain[i] == 0 && lit[i] > 0 {
					rim++
				}
			}
			if rim == 0 || lost != 0 {
				t.Errorf("%s hover: added %d rim pixels, lost %d opaque body pixels", kind, rim, lost)
			}
		}
		empty := draw()
		m := monster.NewMonster3DFromConfig(p.homeX+3*ts, p.homeY+ts, "orc", cfg)
		m.Direction = math.Pi
		g.world.Monsters = []*monster.Monster3D{m}
		check("monster")
		g.world.Monsters = nil
		g.addGroundContainer(GroundContainer{X: p.homeX + 1.75*ts, Y: p.homeY - .5*ts, Gold: 1})
		check("bag")
		g.pickupGroundContainerAt(0)
		if !bytes.Equal(empty, draw()) {
			t.Error("sprite pass did not return to the empty scene after pickup")
		}
	})
}

// Under Panini the hovered prop's faces are projected once a frame and drawn
// from that buffer in runs (appendWorldFace); the runs must paint what the
// faces' own path paints. The hovered pile's faces interleave with a second
// pile's in paint order and overlap them on screen, so a run out of order
// changes pixels; one hovered face lies wholly off screen. A second frame
// from another eye takes the projection afresh (hoverProp).
func TestHoveredPropQueueDrawsLikeItsFaces(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	g := crateTestGame(t)
	setTestWorldManager(t, nil)
	g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = true, false
	g.renderHelper = NewRenderingHelper(g)
	g.camera.ViewDist = 1024
	w, h := g.worldWidth(), g.worldHeight()
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	for i := range g.depthBuffer {
		g.depthBuffer[i] = 1024
	}
	ts := g.config.GetTileSize()
	g.camera.Angle = 0
	g.world.NPCs = nil
	// One behind the other and offset sideways: their depths overlap, and so
	// do their pictures.
	spawnCrate(t, g, "pile_of_old_boxes", g.camera.X+1.75*ts, g.camera.Y+.22*ts)
	hovered := spawnCrate(t, g, "pile_of_old_boxes", g.camera.X+2.15*ts, g.camera.Y-.22*ts)
	r := &Renderer{game: g}
	m := &r.worldMesh
	// collect lays out a frame's prop faces, the first hovered face moved
	// off screen.
	collect := func() (first, last int) {
		collectPropFrame(r)
		m.sortFaces()
		m.hoverProp(hovered)
		first, last = m.hover.first, m.hover.last
		if last <= first {
			t.Fatal("the hovered pile drew no faces")
		}
		for i := range m.faces[first].vertices {
			m.faces[first].vertices[i].DstX -= float32(4 * w)
		}
		return first, last
	}
	first, last := collect()
	switches := 0
	for k := 1; k < len(m.order); k++ {
		if a, b := m.order[k-1], m.order[k]; (a >= first && a < last) != (b >= first && b < last) {
			switches++
		}
	}
	if switches < 3 {
		t.Fatalf("the piles' faces switch only %d times in paint order", switches)
	}

	runOnDrawFrame(func(*ebiten.Image) {
		r.prepareWorldMaterial()
		dst := ebiten.NewImage(w, h)
		defer dst.Deallocate()
		var raster paniniRasterizer
		previous := activeWorldRaster
		activeWorldRaster = &raster
		defer func() { activeWorldRaster = previous }()
		draw := func(hover bool, order []int) []byte {
			if hover {
				m.hoverProp(hovered)
			} else {
				m.hoverProp(nil)
			}
			raster.configure(dst, g.widePaniniProjection())
			dst.Clear()
			for _, i := range order {
				r.appendWorldFace(dst, i)
			}
			r.flushWorldFaces(dst)
			pixels := make([]byte, 4*w*h)
			dst.ReadPixels(pixels)
			return pixels
		}
		compare := func(a, b []byte) (painted, differ int) {
			for i := 0; i < len(a); i += 4 {
				if a[i+3] != 0 {
					painted++
				}
				// The GPU rounds a shared corner one level apart now and then.
				for c := i; c < i+4; c++ {
					if absInt(int(a[c])-int(b[c])) > 1 {
						differ++
						break
					}
				}
			}
			return painted, differ
		}
		for frame := range 2 {
			if frame == 1 {
				g.camera.X, g.camera.Y, g.camera.Angle = g.camera.X+.3*ts, g.camera.Y+.2*ts, -.1
				first, last = collect()
			}
			own, queued := draw(false, m.order), draw(true, m.order)
			empty := false
			for k := range m.hover.ends {
				empty = empty || m.hoveredFaceStart(k) == m.hover.ends[k]
			}
			if !empty {
				t.Errorf("frame %d: the off-screen face still projected to something", frame)
			}
			// Positive control: the hovered pile drawn after the other.
			var apart []int
			for _, hoveredFirst := range []bool{false, true} {
				for _, i := range m.order {
					if (i >= first && i < last) == hoveredFirst {
						apart = append(apart, i)
					}
				}
			}
			_, reordered := compare(own, draw(false, apart))
			painted, differ := compare(own, queued)
			t.Logf("frame %d: %d hovered faces of %d, %d pixels painted, %d differ; %d differ with the piles drawn apart", frame, last-first, len(m.faces), painted, differ, reordered)
			if painted == 0 || reordered == 0 {
				t.Errorf("frame %d: the fixture cannot show a run out of order (%d pixels painted, %d change)", frame, painted, reordered)
			}
			if differ != 0 {
				t.Errorf("frame %d: the hovered queue painted %d of %d pixels unlike the faces' own path", frame, differ, painted)
			}
		}
	})
}
