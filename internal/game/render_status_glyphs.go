package game

import (
	"image/color"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

// World and portrait status effects share material coordinates. Each painter
// projects the batch into its own destination before the shader covers it.
type statusGlyphBatch struct {
	vertices []ebiten.Vertex
	indices  []uint32
	shader   *ebiten.Shader
	opts     ebiten.DrawTrianglesShaderOptions
}

func (b *statusGlyphBatch) reset() { b.vertices, b.indices = b.vertices[:0], b.indices[:0] }

var statusGlyphProgram = sync.OnceValues(func() (*ebiten.Shader, error) {
	var program *ebiten.Shader
	err := compileShader(&program, "status_glyphs.kage")
	return program, err
})

func (b *statusGlyphBatch) ensureShader() error {
	if b.shader != nil {
		return nil
	}
	var err error
	b.shader, err = statusGlyphProgram()
	return err
}

// drawStatusGlyphWarm submits one invisible glyph during the map prewarm, so
// the first status in a fight finds the program built. Party cards and the
// world share the program.
func (r *Renderer) drawStatusGlyphWarm(target *ebiten.Image) {
	if r.statusGlyphsWarmed {
		return
	}
	b := &r.statusGlyphs
	b.reset()
	b.circle(0, 0, 1, color.RGBA{})
	b.flushWorld(target)
	b.reset()
	r.statusGlyphsWarmed = b.shader != nil
}

func (b *statusGlyphBatch) flushWorld(dst *ebiten.Image) {
	if len(b.indices) == 0 || b.ensureShader() != nil {
		return
	}
	worldDrawTrianglesShader32(dst, b.vertices, b.indices, b.shader, &b.opts)
}

// Status glyph shapes: status_glyphs.kage branches on them by name and
// TestShaderConstantsMatchGo keeps its const block equal.
const (
	statusShapeDisc = iota
	statusShapeBox
	statusShapeDiamond
	statusShapeTriangle
	statusShapeBubble
	statusShapeShield
	statusShapeFlame
	statusShapeHeat
	statusShapeStar
	statusShapeLinks
	statusShapeMelt
	statusShapeRoot
	statusShapeHourglass
	statusShapeHeart
	statusShapeChevron
	statusShapeSpore
	statusShapeSleep
	statusShapeBolt
	statusShapeFearEye
	statusShapeGroundRoot
	statusShapeEnrageArrow
)

// flush2D draws in destination coordinates for party cards and cached badges.
// uiScaleOf is one for an unscaled badge texture.
func (b *statusGlyphBatch) flush2D(dst *ebiten.Image) {
	if len(b.indices) == 0 || b.ensureShader() != nil {
		return
	}
	if scale := float32(uiScaleOf(dst)); scale != 1 {
		for i := range b.vertices {
			b.vertices[i].DstX *= scale
			b.vertices[i].DstY *= scale
		}
	}
	dst.DrawTrianglesShader32(b.vertices, b.indices, b.shader, nil)
}

func statusGlyphVertex(x, y, u, v, a, c float64, kind int, col color.RGBA) ebiten.Vertex {
	scale := colorScaleRGBA(col.RGBA())
	return ebiten.Vertex{
		DstX: float32(x), DstY: float32(y), SrcX: float32(u), SrcY: float32(v),
		ColorR: scale.R(), ColorG: scale.G(), ColorB: scale.B(), ColorA: scale.A(),
		Custom0: float32(a), Custom1: float32(c), Custom3: float32(kind) + .25,
	}
}

func (b *statusGlyphBatch) vertex(x, y, u, v, a, c float64, kind int, col color.RGBA) {
	b.vertices = append(b.vertices, statusGlyphVertex(x, y, u, v, a, c, kind, col))
}

// statusQuadCorners are a turned quad's corners in quadIndices order. Two
// extra source pixels cover the final one-pixel antialias fringe in either
// projection. Panini's viewport-normalized magnification is >= 1.
func statusQuadCorners(x, y, rx, ry, co, si float64, kind int, col color.RGBA) [4]ebiten.Vertex {
	var corners [4]ebiten.Vertex
	for i, q := range [4][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		u, v := q[0]*(rx+2), q[1]*(ry+2)
		corners[i] = statusGlyphVertex(x+u*co-v*si, y+u*si+v*co, u, v, rx, ry, kind, col)
	}
	return corners
}

func (b *statusGlyphBatch) quad(x, y, rx, ry, co, si float64, kind int, col color.RGBA) {
	base := uint32(len(b.vertices))
	corners := statusQuadCorners(x, y, rx, ry, co, si, kind, col)
	b.vertices = append(b.vertices, corners[:]...)
	b.quadIndices(base)
}

// strip draws the columns x0..x1 of the same quad above screen Y yMax (+Inf:
// all of it): its corners clipped to that band, so the piece shades exactly
// as the whole quad does there and never reaches past its edges.
func (b *statusGlyphBatch) strip(x0, x1, yMax, x, y, rx, ry, co, si float64, kind int, col color.RGBA) {
	c := statusQuadCorners(x, y, rx, ry, co, si, kind, col)
	ring := [4]ebiten.Vertex{c[0], c[1], c[3], c[2]}
	var left, band, piece [8]ebiten.Vertex
	poly := clipVertexPolygon(left[:0], ring[:], 0, float32(x0), true)
	poly = clipVertexPolygon(band[:0], poly, 0, float32(x1), false)
	if !math.IsInf(yMax, 1) {
		poly = clipVertexPolygon(piece[:0], poly, 1, float32(yMax), false)
	}
	base := uint32(len(b.vertices))
	b.vertices = append(b.vertices, poly...)
	for i := 2; i < len(poly); i++ {
		b.indices = append(b.indices, base, base+uint32(i-1), base+uint32(i))
	}
}

func (b *statusGlyphBatch) quadIndices(base uint32) {
	for _, i := range weaponQuadIndices {
		b.indices = append(b.indices, base+uint32(i))
	}
}

func (b *statusGlyphBatch) circle(x, y, radius float64, col color.RGBA) {
	if radius > 0 {
		b.quad(x, y, radius, radius, 1, 0, statusShapeDisc, col)
	}
}

func (b *statusGlyphBatch) line(x0, y0, x1, y1, width float64, col color.RGBA) {
	dx, dy := x1-x0, y1-y0
	length := math.Hypot(dx, dy)
	if length > 0 && width > 0 {
		b.quad((x0+x1)/2, (y0+y1)/2, length/2, width/2, dx/length, dy/length, statusShapeBox, col)
	}
}

func (b *statusGlyphBatch) triangle(p [3][2]float64, col color.RGBA) {
	ax, ay := p[1][0]-p[0][0], p[1][1]-p[0][1]
	cx, cy := p[2][0]-p[0][0], p[2][1]-p[0][1]
	det := ax*cy - ay*cx
	if math.Abs(det) < 1e-8 {
		return
	}
	// A padded bounding quad lets the shader cover every triangle edge once;
	// no stencil, overlapping triangle fan or internal antialias seam is needed.
	x0, x1 := min(p[0][0], p[1][0], p[2][0])-2, max(p[0][0], p[1][0], p[2][0])+2
	y0, y1 := min(p[0][1], p[1][1], p[2][1])-2, max(p[0][1], p[1][1], p[2][1])+2
	base := uint32(len(b.vertices))
	for _, q := range [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		x, y := q[0]-p[0][0], q[1]-p[0][1]
		b.vertex(q[0], q[1], (x*cy-y*cx)/det, (ax*y-ay*x)/det, 0, 0, statusShapeTriangle, col)
	}
	b.quadIndices(base)
}
