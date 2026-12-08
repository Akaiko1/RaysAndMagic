package game

import (
	"image"
	"math"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// The rim's wall cut reads one depth per column: the token's nearest drawn
// surface there, or in a column none crosses that of the crossed column
// nearest on screen. A deeper value lets a wall in front of the visible part
// cut the rim; a shallower one lets the rim glow over a wall hiding the token.
// A mesh prop's rim column also paints where the face giving it its depth
// paints, so each column is drawn in exactly one band of the painter.
func TestHoverRimDepthIsTheNearestDrawnSurface(t *testing.T) {
	g, _ := summonTileWorld(t)
	g.appScreen = AppScreenInGame
	g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = 640, 480
	g.camera.FOV = squareProjectionFOV(640, 480)
	g.camera.X, g.camera.Y, g.camera.Angle = 1000, 1000, 0 // looking along +X
	r := &Renderer{game: g}
	w := g.worldWidth()
	bounds := image.Rect(0, 0, w, g.worldHeight())
	basis := r.cameraBasis()
	ray := func(x int) (float64, float64) {
		return standeeRayAtScreenX(float64(x)+0.5, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
	}
	layer := new(ebiten.Image) // a drawn layer; its pixels are never read
	// segment is a surface from (x0, y0) to (x1, y1), relative to the camera.
	segment := func(x0, y0, x1, y1 float64) standeeSurface {
		return standeeSurface{p0x: g.camera.X + x0, p0y: g.camera.Y + y0, dx: x1 - x0, dy: y1 - y0, img: layer}
	}
	// face is a mesh triangle over view columns lo..hi at one depth; its
	// painter depth (its centre's) lies paintLag behind.
	const paintLag = 0.5
	face := func(lo, hi, depth float64) worldMeshFace {
		var f worldMeshFace
		for i, x := range [3]float64{lo, hi, (lo + hi) / 2} {
			f.vertices[i] = ebiten.Vertex{DstX: float32(x), DstY: [3]float32{100, 100, 140}[i], Custom2: float32(1 / depth)}
		}
		f.depth = depth + paintLag
		return f
	}
	slab := standeeSlab{centerDepth: 100, centerSize: 300, bottomY: 400}

	for _, tc := range []struct {
		name   string
		flat   *hoverHaloFlat
		layers []standeeSurface
		ends   []standeeSurface
		want   func(x int) (float64, bool) // expected depth, and whether column x is checked
	}{
		{
			name: "billboard: its one plane",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 140, bottom: 90, depth: 80},
			want: func(x int) (float64, bool) { return 80, x >= 100 && x < 140 },
		},
		{
			name: "mesh prop: a column past the near face keeps the far face's depth",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 151, 70), face(140, 201, 90)}},
			want: func(x int) (float64, bool) {
				if x <= 150 {
					return 70, x >= 100
				}
				return 90, x <= 200
			},
		},
		{
			name: "mesh prop pieces apart: a gap column takes the piece nearer on screen",
			flat: &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 121, 90), face(180, 201, 70)}},
			want: func(x int) (float64, bool) {
				if x < 150 { // columns 100..120 are the far piece's, 150 is the gap's middle
					return 90, x >= 100
				}
				return 70, x <= 200
			},
		},
		{
			name:   "slab face-on: the near layer",
			layers: []standeeSurface{segment(104, -20, 104, 20), segment(102, -20, 102, 20), segment(100, -20, 100, 20)},
			want: func(x int) (float64, bool) {
				rx, ry := ray(x)
				return 100 / rx, math.Abs(ry*100/rx) < 19.9
			},
		},
		{
			name:   "slab edge-on: the end wall where it is nearer than every layer",
			layers: []standeeSurface{segment(70, 6, 130, 6), segment(70, 8, 130, 8), segment(70, 10, 130, 10)},
			ends:   []standeeSurface{segment(70, 6, 70, 10)},
			want: func(x int) (float64, bool) {
				rx, ry := ray(x)
				y := ry * 70 / rx // where the ray meets the slab's end
				return 70 / rx, y > 6.05 && y < 9.95
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &hoverHaloPass{capturing: true}
			if len(tc.layers) > 0 {
				s := slab
				s.surfaces = tc.layers
				p.captureSlab(s, 0, w-1, g.viewHorizon(), standeeWallOcclusion{})
				for _, e := range tc.ends {
					p.captureEndWall(e)
				}
			}
			p.capturing = false
			_, _, _, _, first, last, ok := r.hoverTokenShape(p, tc.flat, bounds)
			if !ok {
				t.Fatal("no rim shape")
			}
			checked := 0
			for x := first; x <= last; x++ {
				want, check := tc.want(x)
				if !check {
					continue
				}
				checked++
				if got := p.depth[x-first]; math.Abs(got-want) > 1e-3*want {
					t.Fatalf("column %d: rim depth %.3f, want %.3f", x, got, want)
				}
				if tc.flat != nil && len(tc.flat.faces) > 0 && math.Abs(p.paint[x-first]-(want+paintLag)) > 1e-3*want {
					t.Fatalf("column %d: rim paints at %.3f, want its face's %.3f", x, p.paint[x-first], want+paintLag)
				}
			}
			if checked == 0 {
				t.Fatal("fixture: no column checked")
			}
		})
	}

	t.Run("mesh prop rim bands: each column once, after its face", func(t *testing.T) {
		p := &hoverHaloPass{}
		flat := &hoverHaloFlat{left: 100, top: 50, right: 201, bottom: 90, depth: 70, faces: []worldMeshFace{face(100, 151, 90), face(140, 201, 70)}}
		_, _, _, _, first, last, ok := r.hoverTokenShape(p, flat, bounds)
		if !ok {
			t.Fatal("no rim shape")
		}
		p.first, p.last, p.rimTop, p.rimBottom = first, last, 40, 100
		// The painter reaches the far face, then a sprite between the faces,
		// then the near face: one band before the sprite, one after it.
		drawn, after := map[int]int{}, math.Inf(1)
		for band, upTo := range []float64{90 + paintLag, 70 + paintLag} {
			verts, _, _ := r.hoverRimQuads(p, nil, bounds, first-5, last+5, hoverHaloColumns{banded: true, after: after, upTo: upTo})
			for v := 0; v < len(verts); v += 4 {
				x := int(verts[v].DstX)
				if x >= 100 && x < 140 && band != 0 || x > 151 && band != 1 {
					t.Fatalf("column %d rimmed in band %d, not with its face", x, band)
				}
				drawn[x]++
			}
			after = upTo
		}
		for x := first - 5; x <= last+5; x++ {
			if drawn[x] != 1 {
				t.Fatalf("column %d rimmed %d times, want once", x, drawn[x])
			}
		}
	})
}
