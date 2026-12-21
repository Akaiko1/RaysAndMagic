//go:build debug

package game

import (
	"bytes"
	"image/color"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestWorldMeshDepthUpload(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	runOnDrawFrame(func(_ *ebiten.Image) {
		white := ebiten.NewImage(1, 1)
		defer white.Deallocate()
		white.Fill(color.White)
		var info ebiten.DebugInfo
		ebiten.ReadDebugInfo(&info)
		var m worldMeshRenderer
		for _, w := range []int{1, 1920, 4097, 257} {
			m.walls = newWorldDepthImage(w)
			m.pixels = make([]byte, 8*w)
			got := make([]byte, len(m.pixels))
			for _, run := range []int{1, 7, w, 2} {
				for i := range 2 * w {
					k := (i%w)/run + (i/w)*119 + run
					m.pixels[i*4], m.pixels[i*4+1] = byte(k), byte(k*19)
					m.pixels[i*4+2], m.pixels[i*4+3] = byte(255-k), 255
				}
				m.uploadWallDepth(white)
				m.walls.ReadPixels(got)
				if !bytes.Equal(got, m.pixels) {
					t.Errorf("depth bytes differ at width %d, run %d", w, run)
					return
				}
				want := 0
				if info.GraphicsLibrary == ebiten.GraphicsLibraryOpenGL {
					want = 2 * ((w + run - 1) / run) * 6
				}
				if len(m.depthIndices) != want {
					t.Errorf("width %d run %d: got %d indices, want %d", w, run, len(m.depthIndices), want)
				}
			}
			m.walls.Deallocate()
		}
	})
}
