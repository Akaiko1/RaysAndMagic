package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// Wide spans must preserve the exact column path's perspective, alpha and wall
// clipping, and trimming them to the art's rows must never cut art. Drawing
// one-column clips selects the production fallback, and swapping a token's
// measured rows selects the trim, without a second rasterizer or a test-only
// switch in the renderer.
func TestStandeeSpansPreserveColumnRendering(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live GPU harness")
	}
	cfg := loadTestConfig(t)
	const w, h = 640, 480
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r := &Renderer{game: g}

	// Non-zero source bounds exercise animated-sheet normalization. Asymmetric
	// colours and transparent holes expose UV distortion, mirroring and alpha.
	pixels := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			if (x/13+y/19)%4 == 0 {
				continue
			}
			pixels.SetRGBA(x, y, color.RGBA{uint8(40 + x), uint8(30 + y), 70, 190})
		}
	}
	sheet := ebiten.NewImage(256, 256)
	defer sheet.Deallocate()
	sprite := sheet.SubImage(image.Rect(32, 48, 160, 176)).(*ebiten.Image)
	sprite.WritePixels(pixels.Pix)
	key := makeStandeeCoreKey("span-parity", sprite, false)
	r.standeeCoreSilhouetteFromCPU(key, sprite, pixels)
	// Single columns have no soft edges (TestStandeeGroundContact looks at them).
	r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipSticker}].rows[0].framed = [2]bool{}
	spanImage, columnImage := ebiten.NewImage(w, h), ebiten.NewImage(w, h)
	defer spanImage.Deallocate()
	defer columnImage.Deallocate()
	spanPixels, columnPixels, trimPixels := make([]byte, 4*w*h), make([]byte, 4*w*h), make([]byte, 4*w*h)

	// The trim check's art leaves most of its frame empty: a crown, a trunk,
	// single texels near two corners and a faint line, all of which must
	// draw. A solid token of the same size carrying the tree's rows shows
	// where the trimmed mesh reaches.
	newToken := func(name string, colour func(x, y int) color.RGBA) (*ebiten.Image, standeeCoreKey) {
		pixels := image.NewRGBA(image.Rect(0, 0, 128, 128))
		for y := 0; y < 128; y++ {
			for x := 0; x < 128; x++ {
				pixels.SetRGBA(x, y, colour(x, y))
			}
		}
		token := ebiten.NewImage(128, 128)
		token.WritePixels(pixels.Pix)
		key := makeStandeeCoreKey(name, token, false)
		r.standeeCoreSilhouetteFromCPU(key, token, pixels)
		return token, key
	}
	tree, treeKey := newToken("trim-tree", func(x, y int) color.RGBA {
		dx, dy := x-64, y-44
		switch {
		case dx*dx+dy*dy < 34*34, x >= 58 && x < 70 && y >= 70, x == 3 && y == 5, x == 124 && y == 30:
			return color.RGBA{60, uint8(110 + y/2), 50, 255}
		case x == 100 && y >= 80 && y < 120:
			return color.RGBA{3, 3, 3, 3}
		}
		return color.RGBA{}
	})
	defer tree.Deallocate()
	solid, solidKey := newToken("trim-solid", func(x, y int) color.RGBA { return color.RGBA{200, 200, 200, 255} })
	defer solid.Deallocate()
	treeRows := r.standeeMipCache[standeeMipKey{frame: treeKey, layer: standeeMipSticker}].rows
	if len(treeRows) == 0 {
		t.Fatal("the tree fixture measured no rows")
	}
	withRows := func(key standeeCoreKey, rows []standeeLevelRows) {
		for _, layer := range []standeeMipLayer{standeeMipSticker, standeeMipCore} {
			r.standeeMipCache[standeeMipKey{frame: key, layer: layer}].rows = rows
		}
	}
	withRows(treeKey, nil)
	trimmedTokens := 0

	type spanCase struct {
		name                   string
		depth, size, yaw       float64
		fade                   float32
		mirror, single, hidden bool
		walls, mounted         bool
		slope                  float64
		volume, brokenWall     bool
		panini                 bool
	}
	cases := []spanCase{
		{name: "angled transparent stack", depth: 100, size: 350, yaw: 0.8},
		{name: "mirrored fading stack", depth: 100, size: 350, yaw: 2.1, mirror: true, fade: 0.4, volume: true},
		{name: "tinted fading token", depth: 100, size: 350, yaw: 0.8, fade: 0.4},
		{name: "minified single face", depth: 600, size: 45, yaw: 1.2, single: true},
		{name: "minified stack", depth: 300, size: 110, yaw: 0.8},
		{name: "steep stack", depth: 100, size: 350, yaw: 1.4},
		{name: "stepped foreground walls", depth: 100, size: 350, yaw: 0.8, walls: true},
		{name: "backing wall and foreground wall", depth: 100, size: 350, yaw: math.Pi / 2, walls: true, mounted: true},
		{name: "fully hidden", depth: 100, size: 350, yaw: 0.8, hidden: true},
		{name: "crossing viewport edges", depth: 30, size: 1100, yaw: 0.8},
		{name: "near plane crossing", depth: 4.5, size: 2000, yaw: 0.6},
		{name: "grazing face", depth: 100, size: 350, yaw: 0.001},
	}
	for _, volume := range []bool{false, true} {
		for _, slope := range []float64{0.03, 0.12, 0.5, -0.5} {
			cases = append(cases, spanCase{name: fmt.Sprintf("sloped wall %g volume=%v", slope, volume), depth: 100, size: 350, yaw: 0.8, slope: slope, volume: volume})
		}
		cases = append(cases, spanCase{name: fmt.Sprintf("slopes with corners and gaps volume=%v", volume), depth: 100, size: 350, yaw: 0.8, slope: 0.5, volume: volume, brokenWall: true})
	}
	for _, volume := range []bool{false, true} {
		cases = append(cases, spanCase{name: fmt.Sprintf("Panini sloped wall volume=%v", volume), depth: 100, size: 350, yaw: 0.8, slope: 0.5, volume: volume, panini: true})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g.camera.FOV = squareProjectionFOV(w, h)
			g.combatPreferences.WideView = tc.panini
			if tc.panini {
				g.camera.FOV = 108 * math.Pi / 180
			}
			bottom := float64(h)/2 + tc.size/2
			// The compositor carries one brightness: its rows draw untinted.
			gg, bb := float32(0.7), float32(0.4)
			if tc.volume {
				gg, bb = 1, 1
			}
			prepare := func(sprite *ebiten.Image, key standeeCoreKey) standeeSlab {
				slab, ok := r.prepareStandeeSlab(sprite, key, tc.depth, 0, tc.yaw, tc.depth, tc.size, bottom, 1, gg, bb, false, tc.mirror, 0, nil, -1)
				if !ok {
					t.Fatal("fixture did not project")
				}
				slab.fade = tc.fade
				// Crosses opt in; a fading token takes the compositor by itself.
				slab.volumeComposite = tc.volume && tc.fade == 0
				if tc.volume != canUseStandeeVolume(slab) {
					t.Fatalf("volume compositor engaged=%v, want %v", canUseStandeeVolume(slab), tc.volume)
				}
				if tc.single {
					slab.thin(1)
				}
				return slab
			}
			slab := prepare(sprite, key)
			r.standeeWallOcclusion = standeeWallOcclusion{}
			if tc.mounted {
				r.standeeWallOcclusion = standeeWallOcclusion{hasBackingWall: true, backingX: tc.depth - 2, backingYaw: tc.yaw}
			}
			for x := range g.depthBuffer {
				g.depthBuffer[x], g.wallTopBuffer[x] = g.camera.ViewDist, 0
				if tc.walls {
					g.depthBuffer[x] = tc.depth - 2
					g.wallTopBuffer[x] = float64(h/3+(x/31)%4*30) + 0.375
					if x > w/2 && x < 3*w/4 {
						g.depthBuffer[x] = tc.depth / 2
					}
				}
				if tc.slope != 0 {
					offset := float64(x-w/2) + 0.5
					// Both inputs come from one planar wall: reciprocal depth and
					// its projected top vary linearly, not depth itself.
					inv := 1/(tc.depth/2) + offset*tc.slope*1e-5
					g.depthBuffer[x] = 1 / inv
					g.wallTopBuffer[x] = float64(h)/2 + 0.375 + offset*tc.slope
					if tc.brokenWall {
						switch {
						case x%79 == 0: // One isolated, fully hiding column.
							g.wallTopBuffer[x] = 0
						case x%79 < 13: // A gap in the wall.
							g.depthBuffer[x] = g.camera.ViewDist
						case x%79 < 40: // Opposite slope meeting a step.
							g.wallTopBuffer[x] = float64(h)/2 - offset*tc.slope
						}
					}
				}
				if tc.hidden {
					g.depthBuffer[x] = tc.depth / 10
				}
			}
			var spanVertices, columnVertices int
			runOnDrawFrame(func(_ *ebiten.Image) {
				previous := activeWorldRaster
				defer func() { activeWorldRaster = previous }()
				var raster paniniRasterizer
				if tc.panini {
					raster.configure(spanImage, g.widePaniniProjection())
					activeWorldRaster = &raster
				}
				spanImage.Clear()
				r.statStandeeVertices = 0
				r.drawStandeeSlabColumns(spanImage, slab, math.MinInt, math.MaxInt)
				spanVertices = r.statStandeeVertices
				if tc.panini {
					raster.configure(columnImage, g.widePaniniProjection())
				}
				columnImage.Clear()
				r.statStandeeVertices = 0
				for x := slab.minX; x <= slab.maxX; x++ {
					r.drawStandeeSlabColumns(columnImage, slab, x, x)
				}
				columnVertices = r.statStandeeVertices
				spanImage.ReadPixels(spanPixels)
				columnImage.ReadPixels(columnPixels)
			})
			var covered, coverageMismatch, delta int
			for i := 0; i < len(spanPixels); i += 4 {
				a, b := spanPixels[i+3] > 8, columnPixels[i+3] > 8
				if a || b {
					covered++
					if a != b {
						coverageMismatch++
					}
					for c := 0; c < 4; c++ {
						delta += abs(int(spanPixels[i+c]) - int(columnPixels[i+c]))
					}
				}
			}
			if tc.hidden {
				if covered != 0 || spanVertices != 0 {
					t.Fatalf("hidden surface rendered: pixels=%d vertices=%d", covered, spanVertices)
				}
				return
			}
			if covered == 0 {
				t.Fatal("fixture drew nothing")
			}
			mismatch := float64(coverageMismatch) / float64(covered)
			meanDelta := float64(delta) / float64(4*covered)
			t.Logf("coverage mismatch %.5f; mean RGBA delta %.3f/255; vertices %d -> %d", mismatch, meanDelta, columnVertices, spanVertices)
			coverageLimit, colorLimit := 0.002, 0.5
			if tc.panini {
				// The column fallback holds U constant across each source column;
				// spans sample continuously. Panini magnifies that subpixel
				// reference error, so permit one colour level in the mean.
				coverageLimit, colorLimit = 0.007, 1
			} else if tc.yaw < 0.01 {
				// Near edge-on the frame's top and foot climb many rows a column.
				// The share of its first and last rows follows that slope in a
				// span; a column by itself has none.
				colorLimit = 1
			}
			if mismatch > coverageLimit || meanDelta > colorLimit {
				t.Fatalf("span rendering changed coverage or sampling: mismatch %.5f delta %.3f", mismatch, meanDelta)
			}
			if !tc.walls && !tc.brokenWall && tc.depth >= 100 && tc.yaw > 0.01 && spanVertices > columnVertices/4 {
				t.Fatalf("affine geometry was not reduced: %d -> %d vertices", columnVertices, spanVertices)
			}

			// The trim never cuts art: wherever the trimmed mesh leaves the
			// screen empty, the untrimmed tree draws nothing either.
			drawToken := func(sprite *ebiten.Image, key standeeCoreKey, rows []standeeLevelRows, pixels []byte) {
				withRows(key, rows)
				token := prepare(sprite, key)
				runOnDrawFrame(func(_ *ebiten.Image) {
					previous := activeWorldRaster
					defer func() { activeWorldRaster = previous }()
					var raster paniniRasterizer
					if tc.panini {
						raster.configure(spanImage, g.widePaniniProjection())
						activeWorldRaster = &raster
					}
					spanImage.Clear()
					r.drawStandeeSlabColumns(spanImage, token, math.MinInt, math.MaxInt)
					spanImage.ReadPixels(pixels)
				})
			}
			art, mesh, full := spanPixels, columnPixels, trimPixels
			drawToken(tree, treeKey, nil, art)
			drawToken(solid, solidKey, treeRows, mesh)
			drawToken(solid, solidKey, nil, full)
			lost, skipped := 0, 0
			for i := 3; i < len(art); i += 4 {
				if mesh[i] == 0 {
					if art[i] != 0 {
						lost++
					}
					if full[i] != 0 {
						skipped++
					}
				}
			}
			t.Logf("the trim skips %d empty pixels", skipped)
			if lost > 0 {
				t.Fatalf("the trim cut %d pixels of art", lost)
			}
			if skipped > 0 {
				trimmedTokens++
			}
		})
	}
	if trimmedTokens == 0 {
		t.Fatal("no case trimmed the tree: the trim check proves nothing")
	}
	t.Run("packed flags tolerate interpolation rounding", func(t *testing.T) {
		clear(g.depthBuffer)
		for i := range g.depthBuffer {
			g.depthBuffer[i] = math.Inf(1)
		}
		r.standeeWallOcclusion = standeeWallOcclusion{}
		opts := &ebiten.DrawTrianglesShaderOptions{}
		for i, c := range []color.RGBA{{255, 255, 0, 255}, {255, 0, 0, 255}, {0, 0, 255, 255}, {0, 255, 0, 255}} {
			opts.Images[i] = ebiten.NewImage(8, 8)
			opts.Images[i].Fill(c)
			defer opts.Images[i].Deallocate()
		}
		shader := shaderProgram("standee_trilinear.kage")
		for _, tc := range []struct {
			layer, filtered, blend float32
			want                   color.RGBA
		}{
			{0, 0, 0, color.RGBA{255, 255, 0, 255}},
			{0, 1, 0, color.RGBA{255, 0, 0, 255}},
			{0, 1, 1, color.RGBA{0, 0, 255, 255}},
			{1, 0, 0, color.RGBA{0, 255, 0, 255}},
			{2, 0, 0, color.RGBA{255, 0, 0, 255}},
			{2, 1, 0.5, color.RGBA{128, 0, 128, 255}},
			{2, 1, 1, color.RGBA{0, 0, 255, 255}},
		} {
			for _, direction := range []float32{float32(math.Inf(-1)), float32(math.Inf(1))} {
				material := ebiten.Vertex{ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: tc.blend, Custom1: tc.layer, Custom2: tc.filtered}
				slab := standeeSlab{centerDepth: 100, centerSize: 300, bottomY: 400}
				surface := standeeSurface{p0x: 100, p0y: -100, dy: 200}
				vertices, indices, ok := r.appendStandeeSurfaceSpans(nil, nil, slab, surface, 200, 440, material, image.Point{}, false, standeeTrim{}, standeeSides{})
				if !ok || len(vertices) == 0 {
					t.Fatal("flag fixture did not project")
				}
				for i := range vertices {
					vertices[i].Custom2 = math.Nextafter32(vertices[i].Custom2, direction)
				}
				runOnDrawFrame(func(_ *ebiten.Image) {
					spanImage.Clear()
					spanImage.DrawTrianglesShader32(vertices, indices, shader, opts)
					got := color.RGBAModel.Convert(spanImage.At(320, 250)).(color.RGBA)
					if abs(int(got.R)-int(tc.want.R)) > 1 || abs(int(got.G)-int(tc.want.G)) > 1 || abs(int(got.B)-int(tc.want.B)) > 1 || got.A != tc.want.A {
						t.Errorf("layer=%g filtered=%g blend=%g rounding=%g: got %v want %v", tc.layer, tc.filtered, tc.blend, direction, got, tc.want)
					}
				})
			}
		}
	})

}

// A prop that stands partly inside a wall ends on screen where the two planes
// meet, not at the nearest column: whole columns make that edge tremble while
// the party walks past. Where the wall itself ends, its last column stays the
// edge, because the wall is drawn by whole columns.
func TestStandeeEndsWhereItEntersTheWall(t *testing.T) {
	const w, h, wallY = 640, 480, 90.
	cfg := loadTestConfig(t)
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.combatPreferences.WideView = false
	g.camera.Y, g.camera.Angle, g.camera.FOV, g.camera.ViewDist = 0, 0, squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r := &Renderer{game: g}
	slope := math.Tan(g.camera.FOV / 2)
	screenX := func(x, y float64) float64 { return w / 2 * (1 + y/((x-g.camera.X)*slope)) }
	// The wall runs along the view, wallY to the right; the prop crosses it
	// diagonally, as the arm of a crossed prop does.
	const meetX = 400.
	surface := standeeSurface{p0x: meetX - 60, p0y: wallY - 60, dx: 120, dy: 120}
	for _, tc := range []struct {
		name            string
		wallEnd, wallUp float64
	}{
		{"a wall over the whole prop", 2000, 0},
		{"a wall the prop rises above", 2000, 265},
		{"a wall that ends before the prop", meetX - 40, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for step := range 80 {
				g.camera.X = 1.37 * float64(step)
				wallColumn := w
				for x := range w {
					g.depthBuffer[x], g.wallTopBuffer[x] = math.Inf(1), 0
					side := 2*(float64(x)+0.5)/w - 1
					if depth := wallY / (side * slope); side > 0 && g.camera.X+depth <= tc.wallEnd {
						g.depthBuffer[x], g.wallTopBuffer[x] = depth, tc.wallUp
						wallColumn = min(wallColumn, x)
					}
				}
				slab := standeeSlab{centerDepth: meetX - g.camera.X, centerSize: 60, bottomY: 300}
				lo, hi := int(screenX(meetX-60, wallY-60))-2, int(screenX(meetX+60, wallY+60))+2
				vertices, _, ok := r.appendStandeeSurfaceSpans(nil, nil, slab, surface, lo, hi, ebiten.Vertex{}, image.Point{}, false, standeeTrim{}, standeeSides{})
				if !ok || len(vertices) == 0 {
					t.Fatalf("step %d: no strips", step)
				}
				want := screenX(meetX, wallY)
				if tc.wallEnd < meetX {
					want = float64(wallColumn)
				}
				// Vertices come as left top, right top, left bottom, right bottom.
				if got := float64(vertices[1].DstX); math.Abs(got-want) > 1e-3 {
					t.Fatalf("step %d: the prop ends at %.3f, want %.3f", step, got, want)
				}
				if tc.wallUp > 0 {
					if got := vertices[4].DstX; got != vertices[1].DstX {
						t.Fatalf("step %d: the part above the wall starts at %.3f, the rest ends at %.3f", step, got, vertices[1].DstX)
					}
					// Two parts of a prop that share the columns right there
					// must still meet: neither knows how the other ends.
					for split := int(want) - 1; split <= int(want)+2; split++ {
						before, _, ok := r.appendStandeeSurfaceSpans(nil, nil, slab, surface, lo, split-1, ebiten.Vertex{}, image.Point{}, false, standeeTrim{}, standeeSides{})
						after, _, okAfter := r.appendStandeeSurfaceSpans(nil, nil, slab, surface, split, hi, ebiten.Vertex{}, image.Point{}, false, standeeTrim{}, standeeSides{})
						if !ok || !okAfter {
							t.Fatalf("step %d: no strips either side of column %d", step, split)
						}
						if end, start := before[len(before)-1].DstX, after[0].DstX; end != start {
							t.Fatalf("step %d: parts split at column %d leave %.3f..%.3f open", step, split, end, start)
						}
					}
				}
				// Narrow props draw column by column and must end there too.
				right := 0.
				for x := lo; x <= hi; x++ {
					side := (2*(float64(x)+0.5)/w - 1) * slope
					if depth, _, hit := standeeColumnHit(g.camera.X, 0, 1, side, surface.p0x, surface.p0y, surface.dx, surface.dy); hit && depth < g.depthBuffer[x] {
						_, right = r.standeeColumnEdges(surface, x, lo, hi, depth)
					}
				}
				if math.Abs(right-want) > 1e-3 {
					t.Fatalf("step %d: its last column ends at %.3f, want %.3f", step, right, want)
				}
			}
		})
	}
}

// The wall blends over white sky before the dark token is drawn. No white
// should remain between them.
func TestWallTopAgainstScenery(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	const w, h = 320, 240
	cfg := loadTestConfig(t)
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle, g.camera.ViewDist = 0, 0, 0, 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r := &Renderer{game: g}
	dst := ebiten.NewImage(w, h)
	defer dst.Deallocate()
	art := image.NewRGBA(image.Rect(0, 0, 64, 64))
	// Red can only come from the sky. Green distinguishes the token
	// (120) from the same texture shaded to a quarter on the wall (30).
	for i := 0; i < len(art.Pix); i += 4 {
		art.Pix[i+1], art.Pix[i+3] = 120, 255
	}
	token := ebiten.NewImageFromImage(art)
	defer token.Deallocate()
	defer r.resetMapRenderResourceResidency()
	key := makeStandeeCoreKey("wall-clip", token, false)
	r.standeeCoreSilhouetteFromCPU(key, token, art)
	rm := r.wallRipmapForCPU(token, art)
	pixels := make([]byte, w*h*4)
	r.bindWorldMaterialUniforms()
	defer func() {
		if r.worldMesh.walls != nil {
			r.worldMesh.walls.Deallocate()
			r.fireNoise.Deallocate()
		}
	}()
	// A straight wall in perspective gives the compositor a long strip
	// crossing multiple Panini knots. Check its centre as the edge crosses
	// a whole row in either direction.
	fractions := []float64{-.26, .01, .25, .5, .74}
	for _, tc := range []struct{ panini, straight bool }{{false, false}, {true, false}, {true, true}} {
		panini := tc.panini
		g.combatPreferences.WideView = panini
		slab, ok := r.prepareStandeeSlab(token, key, 48, 0, .8, 48, 160, g.viewHorizon()+80, 1, 1, 1, false, false, 0, nil, -1)
		if !ok {
			t.Fatal("standee not visible")
		}
		runOnDrawFrame(func(_ *ebiten.Image) {
			prev := activeWorldRaster
			defer func() { activeWorldRaster = prev }()
			activeWorldRaster = nil
			if panini {
				var p paniniRasterizer
				p.configure(dst, g.widePaniniProjection())
				activeWorldRaster = &p
			}
			row, radius := int(g.viewHorizon())-8, 16
			if tc.straight {
				row, radius = int(g.viewHorizon())-20, 1
			}
			for _, fraction := range fractions {
				for _, path := range []string{"spans", "columns", "volume", "mesh"} {
					dst.Fill(color.White)
					r.renderRaycastResults(dst, nil)
					for x := range w {
						column := x
						if tc.straight {
							column = w / 2
						}
						_, gy := worldPixelScale(dst, float64(column)+.5, g.viewHorizon(), false)
						top := g.viewHorizon() + (float64(row)+fraction-g.viewHorizon())/gy
						g.depthBuffer[x], g.wallTopBuffer[x] = 20, top
						r.drawWallMipLayers(dst, rm, 64, 64, x, 1, flatWall(top, 24), 0, 1./16, .25, true, false, nil)
					}
					r.flushMipmappedWallBatch(dst)
					slab.volumeComposite = path == "volume"
					if slab.volumeComposite && !canUseStandeeVolume(slab) {
						t.Error("fixture did not enable the volume compositor")
						return
					}
					switch path {
					case "mesh":
						// Send a green face through the packed wall texture and
						// production shader, including its 16-bit rounding.
						r.prepareWorldMaterial()
						var v [3]ebiten.Vertex
						for i := range v {
							v[i] = ebiten.Vertex{DstX: w/2 - 32, DstY: float32(row - 8),
								ColorG: 1, ColorA: 1, Custom0: 1, Custom2: 1. / 48, Custom3: worldIron}
						}
						v[1].DstX += 128
						v[2].DstY += 64
						worldDrawTrianglesShader(dst, v[:], weaponTriangleIndices, shaderProgram(worldProgram), &r.worldMesh.opts)
					case "columns":
						for x := slab.minX; x <= slab.maxX; x++ {
							r.drawStandeeSlabColumns(dst, slab, x, x)
						}
					default:
						r.drawStandeeSlabColumns(dst, slab, 0, w-1)
					}
					dst.ReadPixels(pixels)
					for x := w/2 - radius; x < w/2+radius; x++ {
						i := 4 * (row*w + x)
						p := pixels[i : i+4]
						wantScenery := fraction > 0
						if p[0] > 2 || (p[1] > 70) != wantScenery || pixels[i+4*w+1] > 35 || pixels[i-4*w+1] < 70 {
							t.Errorf("panini=%v straight=%v %s fraction=%.3f x=%d row=%v above=%d below=%d wantScenery=%v", panini, tc.straight, path, fraction, x, p, pixels[i-4*w+1], pixels[i+4*w+1], wantScenery)
							break
						}
					}
				}
			}
		})
	}
}
