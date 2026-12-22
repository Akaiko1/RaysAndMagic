//go:build debug

package game

import (
	"image"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// The hit glyph goes through the world material renderer, which consumes
// physical pixels even though the portrait is laid out in UI units: at 2x it
// stays inside the opening, centred on it, and twice its 1x size. Every school
// shares this path, so one school stands for all.
func TestPartyCardElementalHitPixels(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("needs a live draw frame")
	}
	g := newTestCombatSystemWithConfig(t).game
	hero := g.party.Members[0]
	g.gameLoop = &GameLoop{renderer: &Renderer{game: g}}
	ui := UISystem{game: g}
	p := partyPortraitRect(partyCardPanelNativeWidth)
	p.x += 180
	p.y += 100
	fx := g.addElementalAttackFX(0, 0, hero, "fire")
	fx.Age = fx.Frames * 4 / 10
	extent := map[float64]image.Point{}
	for _, scale := range []float64{1, 2} {
		var frame *image.RGBA
		runOnDrawFrame(func(_ *ebiten.Image) {
			previous := uiScreenScale
			uiScreenScale = scale
			defer func() { uiScreenScale = previous }()
			dst := uiLayer(nil, 300, 200)
			defer uiReleaseLayer(dst)
			ui.drawPortraitElementalAttackFX(dst, hero, p.x, p.y, p.w, p.h)
			frame = snapshotUIImage(dst)
		})
		aperture, _ := framePixels(p, scale, slotFrame, false)
		var count int
		var weight, sx, sy float64
		var paint image.Rectangle
		for y := 0; y < frame.Bounds().Dy(); y++ {
			for x := 0; x < frame.Bounds().Dx(); x++ {
				a := float64(frame.RGBAAt(x, y).A)
				if a <= 8 {
					continue
				}
				count++
				weight, sx, sy = weight+a, sx+a*(float64(x)+.5), sy+a*(float64(y)+.5)
				paint = paint.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		if count < 25 || !paint.In(aperture) {
			t.Fatalf("hit at %gx paints %d pixels in %v, want a glyph inside %v", scale, count, paint, aperture)
		}
		cx, cy := float64(aperture.Min.X+aperture.Max.X)/2, float64(aperture.Min.Y+aperture.Max.Y)/2
		if off, limit := math.Hypot(sx/weight-cx, sy/weight-cy), float64(min(aperture.Dx(), aperture.Dy()))/4; off > limit {
			t.Fatalf("hit at %gx: centroid %.1f,%.1f is %.1f px from the opening centre %.1f,%.1f (limit %.1f)", scale, sx/weight, sy/weight, off, cx, cy, limit)
		}
		extent[scale] = paint.Size()
	}
	// Rounding and the soft edge move the painted border by a few pixels.
	if one, two := extent[1], extent[2]; abs(two.X-2*one.X) > 4 || abs(two.Y-2*one.Y) > 4 {
		t.Fatalf("hit extent %v at 2x, want twice %v at 1x", two, one)
	}
}
