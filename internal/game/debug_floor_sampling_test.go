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
						cpu.SetRGBA(x, y, color.RGBA{v, v, v, 255})
					}
				}
				packed, _, _, _ := prepareFloorAtlas([]floorTexture{{pixels: cpu.Pix, width: 64, height: 64}})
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
					worldDrawFloorShader(dst, vertices, []uint16{0, 1, 2, 1, 3, 2}, shader, op)
					pixels := snapshotUIImage(dst)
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
			t.Logf("worst stripe deviation from its average: far=%d, transition=%d", worst, transition)
			if transition > 6 {
				t.Errorf("floor stripes flicker in the mip transition: max deviation=%d", transition)
			}
			if worst > 35 {
				t.Fatalf("minified floor aliases into broad bands: max deviation=%d", worst)
			}
		})
	}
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
			atlas, _, _, _ := prepareFloorAtlas([]floorTexture{{pixels: cpu.Pix, width: 32, height: 32}})
			index := image.NewRGBA(cpu.Bounds())
			flags := [...]byte{floorBlendNatural, floorBlendNatural | floorBlendShore, floorBlendWater | floorBlendShore,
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
			for i, src := range []*image.RGBA{cpu, atlas, index, shore} {
				op.Images[i] = ebiten.NewImageFromImage(src)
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
			dst := ebiten.NewImage(w, h)
			defer dst.Deallocate()
			verts := []ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
			for i, name := range []string{portableFloor, shaders.LoopedFloor} {
				dst.Clear()
				dst.DrawTrianglesShader(verts, []uint16{0, 1, 2, 1, 3, 2}, programs[name], op)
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
