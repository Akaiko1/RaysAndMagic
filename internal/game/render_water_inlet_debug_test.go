//go:build debug

package game

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
)

// Aim along a boundary and sample just to either side of it. The bottom is
// uniform so that a seam in the surface cannot hide in the pebble texture.
func TestWaterInletContinuity(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	for _, tc := range []struct {
		name string
		a, b byte
	}{
		{"stream into lake", waterStream, waterLake},
		{"lake into stream", waterLake, waterStream},
		{"deep lake", waterStream, waterDeepLake},
		{"isolated shallows", waterSpring, waterLake},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const width, height = 2, 64
			var frames [8]*image.RGBA
			runOnDrawFrame(func(_ *ebiten.Image) {
				const size = 6
				grid := image.NewRGBA(image.Rect(0, 0, size+2, size+2))
				for y := range size {
					k := tc.a
					if y >= size/2 {
						k = tc.b
					}
					for x := range size {
						grid.SetRGBA(x+1, y+1, color.RGBA{config.FlowAlpine*waterMaterialStride + k, 128, 255, 255})
					}
				}
				dst := ebiten.NewImage(width, height)
				r := &Renderer{}
				op := &ebiten.DrawTrianglesShaderOptions{}
				op.Images[0], op.Images[1] = r.ensureFireNoise(), ebiten.NewImageFromImage(grid)
				op.Images[2], op.Images[3] = ebiten.NewImage(size, size), ebiten.NewImage(8, 8)
				op.Images[3].Fill(color.RGBA{120, 120, 120, 255})
				defer dst.Deallocate()
				for _, img := range op.Images {
					defer img.Deallocate()
				}
				r.water.quad(0, width, 0, height, [3]float32{}, [3]float32{})
				op.Uniforms = map[string]any{
					"CamPos": []float32{96, 192}, "DirCos": float32(1), "PlaneSin": float32(.00002),
					"ScreenSize": []float32{width, height}, "TileSize": float32(64),
					"Horizon": float32(-256), "RowDistFactor": float32(64 * 512),
					"ViewDist": float32(1024), "Ambient": float32(1), "MinBrightness": float32(1),
				}
				for i := range frames {
					op.Uniforms["WaterPhase"] = float32(i) * .37
					dst.Clear()
					worldDrawFloorShader(dst, r.water.verts, r.water.indices, shaderProgram("water.kage"), op)
					frames[i] = snapshotUIImage(dst)
				}
			})
			total, count := 0, 0
			for _, pixels := range frames {
				for y := range height {
					a, b := pixels.RGBAAt(0, y), pixels.RGBAAt(1, y)
					if a.A != 255 || b.A != 255 {
						t.Fatal("missing water at the inlet")
					}
					total += abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
					count += 3
				}
			}
			delta := float64(total) / float64(count)
			t.Logf("mean channel difference across inlet %.3f", delta)
			if delta > 1 {
				t.Errorf("visible water seam: mean channel difference %.3f, want <= 1", delta)
			}
		})
	}
}
