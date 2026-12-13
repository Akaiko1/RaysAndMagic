package game

import (
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// Measured in the 1536x1024 painting. The empty bowls are part of the
// landscape, so their centres follow its crop exactly, even off screen.
var entryPillars = [...]struct {
	banner string
	bowlX  float64
}{
	{"theme_banner_sun", 256},
	{"theme_banner_moon", 1281},
}

type entryScenery struct {
	start   time.Time
	cloth   []ebiten.Vertex
	indices []uint16
	fire    *ebiten.Shader
	flame   ebiten.DrawRectShaderOptions
	clock   [1]float32
}

func (ui *UISystem) drawEntryScenery(dst *ebiten.Image, plate layoutRect) {
	scene := &ui.entryScene
	// The title screen has no simulation ticks. Leave the party and world
	// clocks alone while the player is in the menu.
	if scene.start.IsZero() {
		scene.start = time.Now()
	}
	seconds := time.Since(scene.start).Seconds()
	scale := uiScaleOf(dst)
	sx, sy := float64(plate.w)*scale/1536, float64(plate.h)*scale/1024
	left, top := float64(plate.x)*scale, float64(plate.y)*scale
	// The inner edges of the pillars are 180 texels from each side.
	// Fit the entire rod to the remaining stone on a side crop. On wide
	// screens lower the rod past the top crop, keeping the hem above the base.
	width := float64(dst.Bounds().Dx())
	stone := 180*sx + min(left, width-left-float64(plate.w)*scale)
	rodY := max(top+105*sy, 35*sy)
	bannerScale := min(sy, stone/160, (top+645*sy-rodY)/440)
	for i, pillar := range entryPillars {
		if bannerScale >= .25*sy && ui.game.sprites.HasSprite(pillar.banner) {
			if banner := ui.game.sprites.GetSprite(pillar.banner); banner != nil {
				x := 80 * bannerScale
				if i == 1 {
					x = width - x
				}
				scene.drawBanner(dst, banner, x, rodY, bannerScale, seconds, float64(i))
			}
		}
		x := left + pillar.bowlX*sx
		if x+100*sx > 0 && x-100*sx < width {
			if loop := ui.game.gameLoop; loop != nil && loop.renderer != nil {
				scene.drawBrazier(dst, loop.renderer, x, top+671*sy, sy, seconds+float64(i)*2.37)
			}
		}
	}
}

// Each hanging strip bends in depth and sideways. Integrating its tangent
// keeps the fabric length fixed as a gust lifts the hem. The rod and loops
// stay rigid. Both banners see the same breeze with a short travel delay.
func (s *entryScenery) drawBanner(dst, src *ebiten.Image, x, y, scale, seconds, side float64) {
	const cols, rows = 12, 32
	const stride = cols + 1
	if s.cloth == nil {
		s.cloth = make([]ebiten.Vertex, stride*(rows+1))
		s.indices = make([]uint16, 0, cols*rows*6)
		for j := range rows {
			for i := range cols {
				k := uint16(j*stride + i)
				s.indices = append(s.indices, k, k+1, k+stride, k+1, k+stride+1, k+stride)
			}
		}
	}
	b := src.Bounds()
	// Both masters are 724x2172, with the rod at y=133 and the loose
	// cloth beginning below y=170. The visible hem ends at y=2025.
	unit := scale * 166 / float64(b.Dx())
	step := float64(b.Dy()) * unit / rows
	t := seconds - side*.46
	gust := .75 + .25*math.Sin(t*1.33)
	for i := range stride {
		u := float64(i) / cols
		px, py := x+(u-.5)*float64(b.Dx())*unit, y-133*unit
		for j := range rows + 1 {
			v := float64(j) / rows
			h := max(0, (v*2172-170)/(2025-170))
			phase := 3.1*t - 6.8*h + 1.5*u
			fold := math.Sin(phase + 7*u - .9*t)
			bend := math.Sin(phase)
			if j > 0 {
				dx := gust * h * (.18*bend + .067*fold)
				dz := gust * h * (.27*fold + .10*math.Cos(phase))
				px += step * dx
				py += step * math.Sqrt(1-dx*dx-dz*dz)
			}
			light := float32(.9 + h*gust*(.17*fold+.06*bend))
			s.cloth[j*stride+i] = ebiten.Vertex{
				DstX: float32(px), DstY: float32(py),
				SrcX: float32(float64(b.Min.X) + u*float64(b.Dx())), SrcY: float32(float64(b.Min.Y) + v*float64(b.Dy())),
				ColorR: light, ColorG: light, ColorB: light, ColorA: 1,
			}
		}
	}
	dst.DrawTriangles(s.cloth, s.indices, src, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear})
}

func (s *entryScenery) drawBrazier(dst *ebiten.Image, r *Renderer, x, y, scale, seconds float64) {
	if compileShader(&s.fire, "entry_brazier.kage") != nil {
		return
	}
	op := &s.flame
	if op.Uniforms == nil {
		op.Uniforms = map[string]any{"Time": s.clock[:]}
	}
	s.clock[0] = float32(seconds)
	op.Images[0] = r.ensureFireNoise()
	n := op.Images[0].Bounds().Dx()
	op.GeoM.Reset()
	op.GeoM.Scale(200*scale/float64(n), 200*scale/float64(n))
	op.GeoM.Translate(x-100*scale, y-100*scale)
	dst.DrawRectShader(n, n, s.fire, op)
}
