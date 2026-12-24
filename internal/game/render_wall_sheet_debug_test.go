//go:build debug

package game

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestWallRipmapSheetPixels(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	runOnDrawFrame(func(_ *ebiten.Image) {
		const w, h = 320, 176
		dst := ebiten.NewImage(w, h)
		defer dst.Deallocate()
		prev := activeWorldRaster
		defer func() { activeWorldRaster = prev }()
		for _, size := range []image.Point{{64, 64}, {17, 33}, {512, 16}} {
			cpu := image.NewRGBA(image.Rectangle{Max: size})
			for y := range size.Y {
				for x := range size.X {
					cpu.SetRGBA(x, y, color.RGBA{uint8(x * 11), uint8(y * 7), uint8(x * y), 255})
				}
			}
			src := ebiten.NewImageFromImage(cpu)
			defer src.Deallocate()
			r := &Renderer{}
			builder := newMapRenderWallRipmapBuilder(r, src, cpu)
			for !builder.done {
				builder.advance(1024)
			}
			rm := builder.ripmap
			defer r.deallocateWallRipmap(src)
			if len(rm.owned) == 0 || (size.X != 512) != (len(rm.owned) == 1) {
				t.Errorf("unexpected backing for %v: %d", size, len(rm.owned))
				continue
			}
			var reference wallRipmap
			for iy, sizes := range wallRipmapSizes(size.X, size.Y) {
				if iy > 0 {
					cpu = downsampleMip(cpu, sizes[0])
				}
				level := cpu
				var row []*ebiten.Image
				for ix, cell := range sizes {
					if ix > 0 {
						level = downsampleMip(level, cell)
					}
					tiled := tileWallMipLevel(level, wallMipRepeats)
					got := make([]byte, len(tiled.Pix))
					rm.levels[iy][ix].ReadPixels(got)
					if !bytes.Equal(got, tiled.Pix) {
						t.Errorf("%v level %d,%d: uploaded pixels differ", size, ix, iy)
						return
					}
					single := ebiten.NewImageFromImage(tiled)
					defer single.Deallocate()
					row = append(row, single)
				}
				reference.levels = append(reference.levels, row)
			}
			for _, panini := range []bool{false, true} {
				activeWorldRaster = nil
				if panini {
					var p paniniRasterizer
					p.configure(dst, newPaniniProjection(w/2, h/2, 130, 1))
					activeWorldRaster = &p
				}
				draw := func(grid *wallRipmap) []byte {
					dst.Clear()
					for i := range 16 {
						r.drawWallMipLayers(dst, grid, float64(size.X), float64(size.Y), 20*i, 20, flatWall(91, float64(7+i*3)), .82, 1.33, .9, i%2 == 0, true, nil)
					}
					r.flushMipmappedWallBatch(dst)
					pixels := make([]byte, w*h*4)
					dst.ReadPixels(pixels)
					return pixels
				}
				got, want := draw(rm), draw(&reference)
				worst := 0
				for i, x := range got {
					worst = max(worst, int(x)-int(want[i]), int(want[i])-int(x))
				}
				if worst > 2 || bytes.Equal(want, make([]byte, len(want))) {
					t.Errorf("wall %v Panini=%t: max channel delta %d or empty frame", size, panini, worst)
				}
			}
		}
	})
}
