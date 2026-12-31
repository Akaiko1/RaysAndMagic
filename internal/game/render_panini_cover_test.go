package game

import (
	"image/color"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// Test the actual material dispatch and the two halves independently: the
// painter can insert another tree arm or tuft between the two submissions.
func TestPaniniCoverTracksSourceTriangle(t *testing.T) {
	dst := ebiten.NewImage(1280, 720)
	defer dst.Deallocate()
	var p paniniRasterizer
	for _, pr := range []paniniProjection{
		newPaniniProjection(640, 360, 470, 1),
		newPaniniProjection(640, 305, 220, .5),
		newPaniniProjection(640, 410, 930, 1.5),
	} {
		p.configure(dst, pr)
		for _, mat := range []int{worldGrass, worldRootShade} {
			for _, x := range []float32{42, 520, 1020} {
				for half, corners := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
					var v [3]ebiten.Vertex
					for j, i := range corners {
						uv := unitFaceUV[i]
						q := float32(1. / (150 + 20*uv[0] + 35*uv[1]))
						u := float32(uv[0])
						y := float32(uv[1])
						v[j] = ebiten.Vertex{DstX: x + 150*u + 25*y, DstY: 580 - 102*y + 13*u,
							SrcX: (u + 42) * q * worldUVScale, SrcY: y * q * worldUVScale, ColorR: 118. / 255, ColorG: 61. / 255, ColorB: 36. / 255, ColorA: .7,
							Custom0: .82, Custom1: 23456. / auraHashSteps, Custom2: q, Custom3: float32(mat) + .25}
					}
					before := v
					out, idx := projectWorldTrianglesInto(&p, v[:], weaponTriangleIndices, nil, nil)
					if v != before || len(out) != 3 || len(idx) != 3 || out[0].ColorR >= 0 || out[0].ColorA != v[0].ColorA {
						t.Fatalf("material %d x %g half %d: got %d vertices, %d indices", mat, x, half, len(out), len(idx))
					}
					id := int(-out[0].ColorR-1) / coverIDStep
					if id != 84+half {
						t.Fatalf("fan and side = %d", id)
					}
					checkCoverSamples(t, pr, v, out)
					// A part cut off a face has lost the corners this layout reads.
					for j := range v {
						v[j].Custom3 = float32(mat) + worldPartFace
					}
					if out, _ = projectWorldTrianglesInto(&p, v[:], weaponTriangleIndices, nil, nil); len(out) == 0 || out[0].ColorR < 0 {
						t.Fatalf("material %d x %g half %d: a part of a face took the whole face's layout", mat, x, half)
					}
				}
			}
		}
	}
}

func checkCoverSamples(t *testing.T, pr paniniProjection, v [3]ebiten.Vertex, out []ebiten.Vertex) {
	t.Helper()
	a, b, c := out[0], out[1], out[2]
	dx1, dy1 := float64(b.DstX-a.DstX), float64(b.DstY-a.DstY)
	dx2, dy2 := float64(c.DstX-a.DstX), float64(c.DstY-a.DstY)
	det := dx1*dy2 - dx2*dy1
	for i := 0; i <= 16; i++ {
		for j := 0; j <= 16-i; j++ {
			u, w := float64(i)/16, float64(j)/16
			src := func(a, b, c float32) float64 { return (1-u-w)*float64(a) + u*float64(b) + w*float64(c) }
			sx, sy := src(v[0].DstX, v[1].DstX, v[2].DstX), src(v[0].DstY, v[1].DstY, v[2].DstY)
			px, py := pr.presentedPoint(sx, sy)
			dx, dy := px-float64(a.DstX), py-float64(a.DstY)
			l, m := (dx*dy2-dx2*dy)/det, (dx1*dy-dx*dy1)/det
			if min(l, m, 1-l-m) < -1e-5 {
				t.Fatalf("uncovered source sample (%g,%g)", sx, sy)
			}
			eval := func(base, f0, f1, f2 float32) float64 {
				return float64(base) + ((1-l-m)*float64(f0)+l*float64(f1)+m*float64(f2))/pr.columnMagnification(sx)
			}
			q := eval(a.Custom2, a.ColorB, b.ColorB, c.ColorB)
			gotU := eval(a.Custom0, a.SrcX/worldUVScale, b.SrcX/worldUVScale, c.SrcX/worldUVScale)/q + 42
			gotV := eval(a.Custom1, a.SrcY/worldUVScale, b.SrcY/worldUVScale, c.SrcY/worldUVScale) / q
			wantQ := src(v[0].Custom2, v[1].Custom2, v[2].Custom2)
			wantU := src(v[0].SrcX, v[1].SrcX, v[2].SrcX) / (worldUVScale * wantQ)
			wantV := src(v[0].SrcY, v[1].SrcY, v[2].SrcY) / (worldUVScale * wantQ)
			if math.Abs(gotU-wantU) > 1e-5 || math.Abs(gotV-wantV) > 1e-5 || math.Abs(q-wantQ) > 1e-7 {
				t.Fatalf("UV (%g,%g), expected (%g,%g), q=%g", gotU, gotV, wantU, wantV, q)
			}
		}
	}
}

// Compare actual GPU alpha to the root shadow's radial profile. Double
// blending or a gap along the two transparent halves fails at the diagonal.
func TestPaniniCoverShadowAlpha(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires GPU")
	}
	const w, h = 640, 360
	pr := newPaniniProjection(w/2, h/2, 200, 1)
	vertices := make([]ebiten.Vertex, 4)
	for i, uv := range unitFaceUV {
		const q = 1. / 128
		vertices[i] = ebiten.Vertex{
			DstX: float32(70 + 160*uv[0]), DstY: float32(209 + 100*uv[1]),
			SrcX: float32(uv[0] * q * worldUVScale), SrcY: float32(uv[1] * q * worldUVScale),
			Custom0: .84, Custom1: .5, Custom2: q, Custom3: worldRootShade + .25,
			ColorR: 34. / 255, ColorG: 24. / 255, ColorB: 12. / 255, ColorA: .8,
		}
	}
	px := make([]byte, 4*w*h)
	var triangles int
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(w, h)
		defer dst.Deallocate()
		walls := ebiten.NewImage(w, 2)
		defer walls.Deallocate()
		walls.Fill(color.White)
		r := &Renderer{}
		m := &r.worldMesh
		m.opts.Images[0] = walls
		m.viewport = [3]float32{w, h, 512}
		m.vertices = vertices
		m.indices = []uint16{0, 1, 2, 0, 2, 3}
		var raster paniniRasterizer
		raster.configure(dst, pr)
		previous := activeWorldRaster
		defer func() { activeWorldRaster = previous }()
		activeWorldRaster = &raster
		m.bendQueued(&raster)
		triangles = len(m.bent.indices) / 3
		r.flushWorldFaces(dst)
		dst.ReadPixels(px)
	})
	if triangles != 2 {
		t.Fatalf("shadow used %d triangles", triangles)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := pr.sourcePoint(float64(x)+.5, float64(y)+.5)
			d := 2 * math.Hypot((sx-70)/160-.5, (sy-209)/100-.5)
			k := min(1., max(0., (d-.16)/.84))
			want := .62 * .8 * (1 - k*k*(3-2*k)) * 255
			if got := px[(y*w+x)*4+3]; math.Abs(float64(got)-want) > 2 {
				t.Fatalf("shadow at (%d,%d) alpha %d, want %.2f", x, y, got, want)
			}
		}
	}
}

// A camera cut produces arbitrary UVs and may turn one half into two
// painter entries. The generic path must still handle those pieces.
func TestPaniniCoverNearCutKeepsStripProjection(t *testing.T) {
	dst := ebiten.NewImage(320, 180)
	defer dst.Deallocate()
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(160, 90, 120, 1))
	for _, mat := range []int{worldGrass, worldRootShade} {
		for near := range 3 {
			v := [3]ebiten.Vertex{
				{DstX: 30, DstY: 150, SrcX: 3},
				{DstX: 100, DstY: 120, SrcX: 10},
				{DstX: 110, DstY: 165, SrcX: 12, SrcY: 6},
			}
			for i := range v {
				v[i].Custom2 = .01
				v[i].Custom3 = float32(mat) + .25
			}
			v[near].Custom2 = 1 / worldModelNear
			v[near].DstY = 800
			got, idx := projectWorldTrianglesInto(&p, v[:], weaponTriangleIndices, nil, nil)
			want, indices := projectWorldTriangles(&p, v[:], weaponTriangleIndices, false)
			if len(idx) == 0 || !slices.Equal(got, want) || !slices.Equal(idx, indices) {
				t.Fatalf("material %d near corner %d did not retain the original clipping", mat, near)
			}
		}
	}
}
