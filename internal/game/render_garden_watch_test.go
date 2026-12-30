package game

import (
	"math"
	"testing"
)

// A pan across the ridge may change an arm's painter key. It cannot
// move the arm through the plane of the seated figures.
func TestGardenWatchOcclusion(t *testing.T) {
	g, r, _, ts := crossArmScene(t)
	x, y := TileCenterFromTile(20, 20, ts)
	layout := twoPlaneCross(standeeStaticYaw, standeeStaticYaw+math.Pi/2, ts)
	judged := false
	for deg := range 360 {
		angle := float64(deg) * math.Pi / 180
		sin, cos := math.Sincos(angle)
		g.camera.X, g.camera.Y = x-3*ts*cos, y-3*ts*sin
		for _, pan := range []float64{0, -.22, .22} {
			g.camera.Angle = angle + pan
			arms, count, ok := r.crossedStandeeArms(x, y, layout)
			if !ok || count != 4 {
				t.Fatalf("angle %d pan %v: missing cross arms", deg, pan)
			}
			near := 0
			basis := g.cameraBasis()
			for _, a := range arms[:count] {
				ahead := (x-a.endX)*cos + (y-a.endY)*sin
				back, face := r.splitWatchArm(x, y, a)
				for col := a.lo; col <= a.hi; col++ {
					behind, before := back.lo <= col && col <= back.hi, face.lo <= col && col <= face.hi
					if behind == before {
						t.Fatalf("angle %d pan %v: gap or overlap at %d", deg, pan, col)
					}
					// Where the rays beside this column meet the blade itself, against
					// the plane of the seats. The crossing's own column may fall
					// either way, and so may the blade's edge beyond its middle.
					rise := func(at float64) (float64, bool) {
						rx, ry := standeeRayAtScreenX(at, g.worldWidth(), basis.dirX, basis.dirY, basis.planeX, basis.planeY)
						depth, _, ok := standeeColumnHit(g.camera.X, g.camera.Y, rx, ry, x, y, a.endX-x, a.endY-y)
						return (x-g.camera.X-depth*rx)*cos + (y-g.camera.Y-depth*ry)*sin - g.standeeHalfThickness(), ok
					}
					l, lok := rise(float64(col) - .5)
					h, hok := rise(float64(col) + 1.5)
					if lok && hok && l > 0 == (h > 0) && before != (l > 0) {
						t.Fatalf("angle %d pan %v: column %d of arm %d/%d stands %.2f to %.2f before the seats, drawn over them: %t", deg, pan, col, a.slabIdx, a.side, l, h, before)
					}
					judged = judged || lok && hok && l > 0 && h > 0
				}
				if math.Abs(a.toward-ahead) > 1e-7 {
					t.Fatalf("angle %d pan %v: arm %d/%d, toward %v, got %v", deg, pan, a.slabIdx, a.side, ahead, a.toward)
				}
				if a.toward > paintDepthTie {
					near++
				}
			}
			want := 2
			if deg%90 == 45 {
				want = 1
			}
			if near != want {
				t.Fatalf("angle %d pan %v: %d foreground arms, want %d", deg, pan, near, want)
			}
		}
	}
	if !judged {
		t.Fatal("no blade stood before the seats")
	}
}
