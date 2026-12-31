//go:build debug

package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/shaders"
)

// Exercise the shipped floor shader on high-frequency ground while moving.
// A minified stripe texture must not turn into broad moving bright/dark bands.
func TestDebugSim_FloorMinificationStable(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	for _, angle := range []float64{0, math.Pi / 4, math.Pi / 2} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			var shader *ebiten.Shader
			var dst, atlas, base, index *ebiten.Image
			const w, h = 640, 120
			const rowFactor = 23040
			runOnDrawFrame(func(_ *ebiten.Image) {
				shader = shaderProgram(portableFloor)
				cpu := image.NewRGBA(image.Rect(0, 0, 64, 64))
				for y := 0; y < 64; y++ {
					for x := 0; x < 64; x++ {
						v := uint8(0)
						axis := x
						if angle == math.Pi/2 {
							axis = y
						}
						if axis%2 == 0 {
							v = 255
						}
						// Green runs along the ray at angle zero. Its four-texel
						// stripes are still resolvable across a grazing pixel.
						cpu.SetRGBA(x, y, color.RGBA{v, byte((y / 4 % 2) * 255), v, 255})
					}
				}
				packed, _ := prepareFloorAtlas([]floorTexture{{pixels: cpu.Pix, width: 64, height: 64}})
				atlas = ebiten.NewImageFromImage(packed)
				base = ebiten.NewImage(32, 32)
				base.Fill(color.RGBA{128, 128, 128, 255})
				index = ebiten.NewImage(32, 32)
				index.Fill(color.RGBA{1, 0, 0, 255})
				dst = ebiten.NewImage(w, h)
			})
			defer dst.Deallocate()
			defer atlas.Deallocate()
			defer base.Deallocate()
			defer index.Deallocate()
			worst, transition := 0, 0
			minContrast := 255
			seamJump := 0
			var seamRows [10]int
			for step := 0; step < 12; step++ {
				runOnDrawFrame(func(_ *ebiten.Image) {
					op := &ebiten.DrawTrianglesShaderOptions{}
					op.Images[0], op.Images[1], op.Images[2] = base, atlas, index
					shift := float32(step) * 0.17
					op.Uniforms = map[string]interface{}{
						"CamPos": []float32{512 + shift, 512 + shift}, "DirCos": float32(math.Cos(angle)), "DirSin": float32(math.Sin(angle)),
						"PlaneCos": float32(-math.Sin(angle)), "PlaneSin": float32(math.Cos(angle)), "ScreenSize": []float32{w, 720},
						"Horizon": float32(0), "RowDistFactor": float32(rowFactor), "TileSize": float32(64), "WorldSize": []float32{32, 32},
						"ViewDist": float32(99999), "MinBrightness": float32(1), "Ambient": float32(1), "ViewerAmbient": float32(1),
						"TexCount": float32(1), "TexTileSize": []float32{64, 64}, "MaxMip": float32(6), "LightCount": float32(0), "Lights": make([]float32, 128),
					}
					vertices := []ebiten.Vertex{{DstX: 0, DstY: 0}, {DstX: w, DstY: 0}, {DstX: 0, DstY: h}, {DstX: w, DstY: h}}
					worldDrawFloorShader(dst, vertices, quadIndices, shader, op)
					pixels := snapshotUIImage(dst)
					if angle == 0 {
						// Rows 50-59 span about eight texels in depth but only
						// 1.4 across, and row 51 lies on a tile seam. Blurring
						// each tap for the entire depth, there or anywhere,
						// erases most of the green contrast in the centre.
						for y := 50; y < 60; y++ {
							low, high := 255, 0
							for x := w/2 - 12; x < w/2+12; x++ {
								g := int(pixels.RGBAAt(x, y).G)
								low, high = min(low, g), max(high, g)
							}
							minContrast = min(minContrast, high-low)
						}
					}
					if angle == math.Pi/2 {
						// Rows 50-59 lie about seven tiles out and span about
						// eight texels in depth; row 51 crosses a tile seam
						// between steps 3 and 4. Tiles of one texture must
						// filter across it, or the seam jumps.
						for i := range seamRows {
							g := int(pixels.RGBAAt(w/2, 50+i).G)
							if step > 0 {
								seamJump = max(seamJump, abs(g-seamRows[i]))
							}
							seamRows[i] = g
						}
					}
					// At the centre of this view, rows 88-106 span two to three
					// texels in depth but less than one across. A horizontal-only
					// sharp filter makes alternating stripes flash as the camera
					// advances. Keep this probe away from the clamped tile edges.
					if angle != math.Pi/4 {
						for y := 88; y <= 106; y++ {
							depth := rowFactor / (float64(y) + 0.5)
							local := math.Mod(depth+float64(shift), 64)
							if local >= 3 && local <= 61 {
								transition = max(transition, abs(int(pixels.RGBAAt(w/2, y).R)-128))
							}
						}
					}
					for y := 50; y < 73; y++ {
						for x := 0; x < w; x += 7 {
							worst = max(worst, abs(int(pixels.RGBAAt(x, y).R)-128))
						}
					}
				})
			}
			if angle == 0 {
				t.Logf("minimum across-ray stripe contrast: %d", minContrast)
				if minContrast < 170 {
					t.Errorf("floor blurs resolvable stripes: contrast = %d, want >= 170", minContrast)
				}
			}
			if angle == math.Pi/2 {
				t.Logf("largest step change at a distant tile seam: %d", seamJump)
				if seamJump > 16 {
					t.Errorf("floor tile seam jumps as the camera moves: %d, want <= 16", seamJump)
				}
			}
			t.Logf("worst stripe deviation from its average: far=%d, transition=%d", worst, transition)
			// One-texel stripes over this whole range keep some movement as long as
			// the filter keeps them visible at all.
			if transition > 12 {
				t.Errorf("floor stripes flicker in the mip transition: max deviation=%d", transition)
			}
			if worst > 35 {
				t.Fatalf("minified floor aliases into broad bands: max deviation=%d", worst)
			}
		})
	}
}

// Three cells of one texture meet a fourth of another at every corner of the
// isolated cells here. The three continue into each other across their seams
// but never into the fourth, and near the camera a pixel's three taps merge
// into one. Both textures share one solid colour, so every blend of them
// shows that colour: weights that do not sum to one, or sum to zero, change it.
// A black patch in the first texture's top left corner lies a whole tile away
// from the corner it leaves to the fourth cell, so it must not show there.
func TestDebugSim_FloorSeamCornersStayInRange(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	for _, size := range []int{32, 64} {
		t.Run(fmt.Sprintf("native_%d", size), func(t *testing.T) {
			checkFloorCorners(t, size)
		})
	}
}

func checkFloorCorners(t *testing.T, size int) {
	px := floorCornerScene(t, shaderProgram(portableFloor), 180, size)
	// Rows from 40 down stay inside the world; from about 56 the taps merge.
	for y := 40; y < px.Rect.Dy(); y++ {
		for x := 0; x < px.Rect.Dx(); x++ {
			// 0.8 of the texture's 180 plus 0.2 of the base 128.
			if c := px.RGBAAt(x, y); abs(int(c.R)-170) > 2 || c.R != c.G || c.G != c.B {
				t.Fatalf("pixel (%d,%d) = %v, want 170 grey", x, y, c)
			}
		}
	}
	if x, y, c, seen := floorCornerLeak(floorCornerScene(t, shaderProgram(portableFloor), 0, size)); c != 170 || seen < 200 {
		t.Fatalf("pixel (%d,%d) = %d by a foreign corner, want 170 grey (%d pixels seen)", x, y, c, seen)
	}
}

// floorCornerLeak is the pixel of floorCornerScene that differs most from the
// plain floor within a quarter tile of the corners the first texture leaves to
// the second, where one pixel is at most a third of a tile deep; 170 when none
// is off by more than rounding. seen counts those pixels.
func floorCornerLeak(px *image.RGBA) (atX, atY, grey, seen int) {
	grey = 170
	sin, cos := math.Sincos(floorCornerAngle)
	for y := range px.Rect.Dy() {
		row := float64(y) + .5
		dist := floorCornerRowFactor / row / 64
		for x := range px.Rect.Dx() {
			side := 2*(float64(x)+.5)/float64(px.Rect.Dx()) - 1
			u := floorCornerCamX/64 + dist*(cos-sin*side)
			v := floorCornerCamY/64 + dist*(sin+cos*side)
			nearU, nearV := 3*math.Round(u/3), 3*math.Round(v/3)
			if dist/row*math.Hypot(1, side) > 1./3 || max(math.Abs(u-nearU), math.Abs(v-nearV)) > .25 {
				continue
			}
			seen++
			if c := int(px.RGBAAt(x, y).R); abs(c-170) > max(2, abs(grey-170)) {
				atX, atY, grey = x, y, c
			}
		}
	}
	return atX, atY, grey, seen
}

// The camera of floorCornerScene.
const (
	floorCornerAngle     = .8
	floorCornerCamX      = 600.5
	floorCornerCamY      = 610.25
	floorCornerRowFactor = 6144.
)

// floorCornerScene draws a floor of texture 1 with every third cell on both
// axes texture 2, both solid grey 180, looking diagonally across the corners
// from close by. mark is the grey of texture 1's top left corner.
func floorCornerScene(t *testing.T, shader *ebiten.Shader, mark byte, native int) *image.RGBA {
	t.Helper()
	const w, h = 1024, 160
	var px *image.RGBA
	runOnDrawFrame(func(_ *ebiten.Image) {
		var textures []floorTexture
		for k, size := range []int{native, 32} {
			tex := image.NewRGBA(image.Rect(0, 0, size, size))
			for i := range tex.Pix {
				tex.Pix[i] = 180
				if x, y := i/4%size, i/4/size; k == 0 && x < size/8 && y < size/8 && i%4 < 3 {
					tex.Pix[i] = mark
				}
			}
			textures = append(textures, floorTexture{pixels: tex.Pix, width: size, height: size})
		}
		packed, layout := prepareFloorAtlas(textures)
		index := image.NewRGBA(image.Rect(0, 0, 32, 32))
		for y := range 32 {
			for x := range 32 {
				tex := byte(1)
				if x%3 == 0 && y%3 == 0 {
					tex = 2
				}
				index.SetRGBA(x, y, color.RGBA{tex, 0, floorBlendNatural | floorBlendBoundary, 255})
			}
		}
		atlas, idx := ebiten.NewImageFromImage(packed), ebiten.NewImageFromImage(index)
		base := ebiten.NewImage(32, 32)
		base.Fill(color.RGBA{128, 128, 128, 255})
		dst := ebiten.NewImage(w, h)
		defer func() {
			for _, img := range []*ebiten.Image{atlas, idx, base, dst} {
				img.Deallocate()
			}
		}()
		op := &ebiten.DrawTrianglesShaderOptions{}
		op.Images[0], op.Images[1], op.Images[2] = base, atlas, idx
		op.Uniforms = map[string]any{
			"CamPos": []float32{floorCornerCamX, floorCornerCamY}, "DirCos": float32(math.Cos(floorCornerAngle)), "DirSin": float32(math.Sin(floorCornerAngle)),
			"PlaneCos": float32(-math.Sin(floorCornerAngle)), "PlaneSin": float32(math.Cos(floorCornerAngle)), "ScreenSize": []float32{w, h},
			"RowDistFactor": float32(floorCornerRowFactor), "TileSize": float32(64), "WorldSize": []float32{32, 32},
			"ViewDist": float32(99999), "MinBrightness": float32(1), "Ambient": float32(1), "ViewerAmbient": float32(1),
			"TexCount": float32(2), "DoubleTiles": float32(layout.doubles), "TexTileSize": []float32{32, 32}, "MaxMip": float32(5),
		}
		verts := []ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
		worldDrawFloorShader(dst, verts, quadIndices, shader, op)
		px = snapshotUIImage(dst)
	})
	return px
}

// Compare both call layouts on the same GPU. The tap loop must never reach FXC.
func TestDebugSim_FloorBackendParity(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	var info ebiten.DebugInfo
	runOnDrawFrame(func(_ *ebiten.Image) { ebiten.ReadDebugInfo(&info) })
	programs, err := shaderPrograms()
	if err != nil {
		t.Fatal(err)
	}
	want := portableFloor
	if info.GraphicsLibrary == ebiten.GraphicsLibraryOpenGL || info.GraphicsLibrary == ebiten.GraphicsLibraryMetal {
		want = shaders.LoopedFloor
	}
	if shaderProgram(floorProgramName(graphicsBackend(), 256, 160)) != programs[want] {
		t.Fatalf("wrong floor selected for %v", info.GraphicsLibrary)
	}
	if info.GraphicsLibrary != ebiten.GraphicsLibraryOpenGL && info.GraphicsLibrary != ebiten.GraphicsLibraryMetal {
		return
	}
	for _, panini := range []bool{false, true} {
		const w, h = 256, 160
		var samples [2]*image.RGBA
		runOnDrawFrame(func(_ *ebiten.Image) {
			cpu := image.NewRGBA(image.Rect(0, 0, 32, 32))
			for y := range 32 {
				for x := range 32 {
					cpu.SetRGBA(x, y, color.RGBA{byte(8 * x), byte(8 * y), byte((x + y) % 2 * 255), 255})
				}
			}
			atlas, _ := prepareFloorAtlas([]floorTexture{{pixels: cpu.Pix, width: 32, height: 32}})
			index := image.NewRGBA(cpu.Bounds())
			flags := [...]byte{floorBlendNatural, floorBlendNatural | floorBlendShore, floorBlendWater | floorBlendShore | floorOpenWater,
				floorBlendWater | floorBlendShore | floorSurfWater, floorBlendWater | floorFrozenWater,
				floorBlendChasm, floorBlendHard, floorBlendWater | floorWaterGroupEdge, floorBlendWater | floorWaterGroupEdge}
			shore := image.NewRGBA(image.Rect(0, 0, 33, 33))
			for y := range 33 {
				for x := range 33 {
					f := flags[(x+y)%len(flags)]
					var beach, edge byte
					if f == floorBlendNatural|floorBlendShore {
						beach = 1
					}
					// Only mark a vertex between the two water groups.
					if f&floorWaterGroupEdge != 0 && flags[(x+y+len(flags)-1)%len(flags)]&floorWaterGroupEdge != 0 {
						edge = 255
					}
					shore.SetRGBA(x, y, color.RGBA{byte(7 * x), byte(7 * y), edge, 255})
					if x < 32 && y < 32 {
						index.SetRGBA(x, y, color.RGBA{1, beach, f | floorBlendBoundary, 255})
					}
				}
			}
			op := &ebiten.DrawTrianglesShaderOptions{}
			// Textures of their own: a place in the shared atlas depends on the tests before this one.
			for i, src := range []*image.RGBA{cpu, atlas, index, shore} {
				op.Images[i] = ebiten.NewImageFromImageWithOptions(src, &ebiten.NewImageFromImageOptions{Unmanaged: true})
				defer op.Images[i].Deallocate()
			}
			op.Uniforms = map[string]any{
				"CamPos": []float32{515.25, 1020.375}, "DirCos": float32(1), "PlaneSin": float32(1),
				"ScreenSize": []float32{w, h}, "RowDistFactor": float32(6144), "TileSize": float32(64),
				"WorldSize": []float32{32, 32}, "ViewDist": float32(4096), "Ambient": float32(1),
				"TexCount": float32(1), "TexTileSize": []float32{32, 32}, "MaxMip": float32(5), "SurfClock": float32(.37),
				"Rain": []float32{.37, 1},
			}
			if panini {
				op.Uniforms["WorldPanini"] = []float32{.5, 1.5, 128, 0}
				op.Uniforms["WorldCenter"] = float32(w / 2)
			}
			dst := ebiten.NewImageWithOptions(image.Rect(0, 0, w, h), &ebiten.NewImageOptions{Unmanaged: true})
			defer dst.Deallocate()
			verts := []ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
			for i, name := range []string{portableFloor, shaders.LoopedFloor} {
				dst.Clear()
				dst.DrawTrianglesShader(verts, quadIndices, programs[name], op)
				samples[i] = snapshotUIImage(dst)
			}
		})
		for i, v := range samples[0].Pix {
			if other := samples[1].Pix[i]; abs(int(v)-int(other)) > 1 {
				t.Fatalf("Panini %t pixel (%d,%d) channel %d differs: %d vs %d", panini, i/4%w, i/4/w, i%4, v, other)
			}
		}
	}
}
