//go:build debug

package game

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// Compare the actual scaled panel with the original one-image-per-line path.
// Reuse the same sheet across font changes, growth and shrinking readouts.
func TestFPSLabelSheetPixels(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	keepUIScreenScale(t)
	sizes := loadTestConfig(t).Display.InterfaceSizes
	scales := map[float64]bool{}
	for _, d := range interfaceTestDisplays {
		for _, f := range resolveInterfaceFrames(sizes, d.outW, d.outH, d.scale) {
			scales[f.scale] = true
		}
	}
	var sheet liveLabelSheet
	forEachUIFont(t, func(t *testing.T) {
		for scale := range scales {
			runOnDrawFrame(func(_ *ebiten.Image) {
				const left, top = 7, 7
				bounds := image.Rect(0, 0, uiPixels(left+374, scale), uiPixels(100, scale))
				opts := &ebiten.NewImageOptions{Unmanaged: true}
				dst := ebiten.NewImageWithOptions(bounds, opts)
				defer dst.Deallocate()
				beginUIFrame(dst, scale)
				got := make([]byte, 4*bounds.Dx()*bounds.Dy())
				want := make([]byte, len(got))
				for _, lines := range [][]string{
					{"FPS: 119.9", "TPS: 120.0"},
					{"FPS: 119.9", "TPS: 120.0", "frame p50/95/99: 8.3/16.7/111.4", "  sprites: 103.45ms"},
					{"FPS: 9.9", "TPS: 120.0", "frame p50/95/99: 1.2/2.3/3.4", "  sprites: 0.42ms"},
				} {
					dst.Clear()
					sheet.drawPanel(dst, lines, left, top)
					dst.ReadPixels(got)
					dst.Clear()
					widest := 0
					for _, line := range lines {
						widest = max(widest, uiTextWidth(line))
					}
					w, h := widest+2*textPanelPadding, len(lines)*textPanelLineHeight+2*textPanelPadding
					uiFillRect(dst, left, top, float32(w), float32(h), color.RGBA{0, 0, 0, 120}, false)
					for i, line := range lines {
						drawUIText(dst, line, left+textPanelPadding, top+textPanelPadding+i*textPanelLineHeight)
					}
					dst.ReadPixels(want)
					if !bytes.Equal(got, want) {
						n, worst := 0, 0
						for i, x := range got {
							if x != want[i] {
								n++
								worst = max(worst, int(x)-int(want[i]), int(want[i])-int(x))
							}
						}
						// Filtered texel coordinates have a different atlas origin.
						// Require exact nearest pixels and at most one quantization
						// step per channel for fractional interpolation.
						if !isWholeScale(scale) && worst <= 1 {
							continue
						}
						t.Errorf("scale %.5f %q: %d channels differ, max delta %d", scale, lines[0], n, worst)
						return
					}
				}
			})
		}
	})
}

func TestFPSLabelSheetReusesImages(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	var sheet liveLabelSheet
	font := activeUIFont()
	lines := []string{"FPS: 120.0", "TPS: 120.0", "  floor: 100.00ms"}
	runOnDrawFrame(func(_ *ebiten.Image) { sheet.prepare(font, lines, 0, color.White) })
	labels, masks := sheet.labels, sheet.masks
	for i := 0; i < 600; i++ {
		lines[2] = fmt.Sprintf("  floor: %.2fms", float64(i)/100)
		runOnDrawFrame(func(_ *ebiten.Image) { sheet.prepare(font, lines, 0, color.White) })
		if sheet.labels != labels || sheet.masks != masks || sheet.rows[2].text != lines[2] {
			t.Fatalf("frame %d: backing changed or stale text", i)
		}
	}
}
