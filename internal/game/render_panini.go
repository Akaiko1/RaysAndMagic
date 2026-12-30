package game

import (
	"cmp"
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// Only final world submissions are projected. Resource uploads, the panorama,
// HUD and previews keep their own coordinates. Draw runs on the engine thread;
// the scoped binding is restored even if a loading preflight aborts the pass.
var activeWorldRaster *paniniRasterizer
var zeroWorldPanini [4]float32

// A uniform map holds its values as interfaces. Boxing the same slice on
// every world draw allocated twice per call; these are boxed once.
var zeroWorldPaniniUniform any = zeroWorldPanini[:]

// The scale used by ordinary surfaces is interpolated between knots.
// Keep it distinct from the analytic scale used by column materials.
type paniniSample struct {
	x, scale float64
}

// A strip grid shares the exact same X cuts across adjacent triangles.
type paniniStrips struct {
	knots       []float64
	columnStrip []int32
}

// paniniTables is what configure works a projection out into: read-only for
// the rest of the frame, so any lane may bend with it.
type paniniTables struct {
	surfaceSamples []paniniSample
	projection     paniniProjection
	bounds         image.Rectangle
	paniniStrips
	analytic paniniStrips
	// Per strip between two knots: the reciprocal of the Panini scale at its
	// left knot and that reciprocal's slope across the strip. Per pixel
	// column: the strip its left edge lies in. See columnMagnification.
	knotInverse, knotSlope []float64
	// Per strip: what bounds the drift of an edge in it (keepsWhole).
	knotDrift, knotLean []float64

	// Column materials use the analytic projection, including between knots.
	// Cache both the half-pixel grid and the shared fractional cuts.
	columnSamples, analyticSamples []paniniSample
}

type paniniRasterizer struct {
	paniniTables
	target *ebiten.Image
	// columns is set while a column material is projected: its geometry takes
	// the projection's own scale (columnMagnification).
	columns     bool
	multisample bool // Pixel-center culling only applies to single-sampled draws.
	// attributeDrift replaces surfaceSplitError while a soft material is
	// projected; zero keeps the default.
	attributeDrift float64
	// knotError replaces paniniKnotError in the raster of a mesh that shares no
	// edge with the rest of the world; zero keeps the default.
	knotError     float64
	vertices      []ebiten.Vertex
	indices       []uint32
	uniform       [4]float32
	centerUniform [1]float32
	// uniformValue and centerValue are uniform and centerUniform as the
	// uniform map stores them; they alias the arrays above.
	uniformValue, centerValue any
	emptyUniforms             map[string]any
	// The last row of a wall strip appended: one past the index of its left
	// vertex in the submission (0: none), and its index here.
	wallRowOf int
	wallRow   uint32
}

func (gl *GameLoop) renderProjectedWorld(dst *ebiten.Image) {
	if gl.worldProjection.distance == 0 {
		gl.renderer.RenderFirstPersonView(dst)
		return
	}
	p := &gl.paniniRaster
	p.configure(dst, gl.worldProjection)
	previous := activeWorldRaster
	activeWorldRaster = p
	defer func() { activeWorldRaster = previous; p.target = nil }()
	gl.renderer.RenderFirstPersonView(dst)
}

// paniniKnotError is the most, in pixels, the rasterizer's map between two
// shared X knots (columnMagnification) may miss the projection on the view's
// top and bottom rows. configure holds it on views up to 172 degrees; on
// wider ones the narrowest strips miss more (RENDERING.md).
const paniniKnotError = .08

func (p *paniniRasterizer) configure(dst *ebiten.Image, projection paniniProjection) {
	p.target = dst
	if p.projection == projection && p.bounds == dst.Bounds() {
		return
	}
	p.projection, p.bounds = projection, dst.Bounds()
	p.centerUniform[0] = float32(projection.center)
	p.uniform = [4]float32{float32(projection.distance), float32(projection.scale), float32(projection.focal), float32(projection.horizon)}
	// Ordinary surfaces interpolate attributes inside each projective strip.
	// Keep their subdivision fixed for picking and for shared model edges.
	// Column shaders reconstruct rows from the exact inverse, so their
	// geometry can use the full error budget between consecutive cuts.
	reach := max(math.Abs(float64(p.bounds.Min.Y)-projection.horizon), math.Abs(float64(p.bounds.Max.Y)-projection.horizon))
	knotError := cmp.Or(p.knotError, paniniKnotError)
	fits := func(a, b float64) bool {
		ia, ib := 1/projection.columnMagnification(a), 1/projection.columnMagnification(b)
		for i := 1; i < 16; i++ {
			t := float64(i) / 16
			x := a + (b-a)*t
			gap := math.Abs(1/(ia+(ib-ia)*t) - projection.columnMagnification(x))
			if gap*max(math.Abs(x-projection.center), reach) > knotError*.99 {
				return false
			}
		}
		return true
	}
	p.paniniStrips.configure(p.bounds, fits, false)
	p.analytic.configure(p.bounds, fits, true)
	p.analyticSamples = p.analyticSamples[:0]
	for _, x := range p.analytic.knots {
		p.analyticSamples = append(p.analyticSamples, p.sampleAt(x, projection.columnMagnification(x)))
	}
	p.knotInverse, p.knotSlope = p.knotInverse[:0], p.knotSlope[:0]
	p.knotDrift, p.knotLean = p.knotDrift[:0], p.knotLean[:0]
	away := max(reach, math.Abs(float64(p.bounds.Min.X)-projection.center), math.Abs(float64(p.bounds.Max.X)-projection.center))
	for k := 0; k+1 < len(p.knots); k++ {
		a, b := 1/projection.columnMagnification(p.knots[k]), 1/projection.columnMagnification(p.knots[k+1])
		slope := 0.0
		if width := p.knots[k+1] - p.knots[k]; width > 0 {
			slope = (b - a) / width
		}
		p.knotInverse, p.knotSlope = append(p.knotInverse, a), append(p.knotSlope, slope)
		lean := math.Abs(slope) / min(a, b)
		p.knotDrift, p.knotLean = append(p.knotDrift, lean/min(a, b)/4), append(p.knotLean, lean*away)
	}
	p.columnSamples = p.columnSamples[:0]
	p.surfaceSamples = p.surfaceSamples[:0]
	for i := 0; i <= 2*p.bounds.Dx(); i++ {
		x := float64(p.bounds.Min.X) + float64(i)*.5
		p.columnSamples = append(p.columnSamples, p.sampleAt(x, projection.columnMagnification(x)))
		p.surfaceSamples = append(p.surfaceSamples, p.sampleAt(x, p.stripScale(x)))
	}
}

// Test every sixteenth of a strip against 99% of the error budget to
// cover the peak between samples. At extreme FOV the minimum width is
// 1/64 pixel. These fractions are exact at float32 vertex precision.
func (s *paniniStrips) configure(bounds image.Rectangle, fits func(float64, float64) bool, analytic bool) {
	const steps = 64
	s.knots = append(s.knots[:0], float64(bounds.Min.X))
	if analytic {
		// Reciprocal magnification is convex. Extending a strip increases
		// the chord error at its interior points. Find a wide passing cut.
		for left, end := bounds.Min.X*steps, bounds.Max.X*steps; left < end; {
			lo, hi := left+1, end
			for lo < hi {
				mid := lo + (hi-lo+1)/2
				if fits(float64(left)/steps, float64(mid)/steps) {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			s.knots = append(s.knots, float64(lo)/steps)
			left = lo
		}
	} else {
		var divide func(float64, float64)
		divide = func(a, b float64) {
			if b-a > 1./steps && !fits(a, b) {
				m := (a + b) * .5
				divide(a, m)
				divide(m, b)
				return
			}
			s.knots = append(s.knots, b)
		}
		divide(float64(bounds.Min.X), float64(bounds.Max.X))
	}
	s.columnStrip = s.columnStrip[:0]
	for i, k := 0, 0; i <= bounds.Dx(); i++ {
		for k+2 < len(s.knots) && s.knots[k+1] <= float64(bounds.Min.X+i) {
			k++
		}
		s.columnStrip = append(s.columnStrip, int32(k))
	}
}

// Material helpers inherit their caller's pass. Camera-local effects can reuse
// worldDraw helpers: without this target binding they submit ordinary pixels.
func worldRaster(dst *ebiten.Image) *paniniRasterizer {
	if p := activeWorldRaster; p != nil && p.target == dst {
		return p
	}
	return nil
}

// worldProjectionOf is the projection a world draw onto dst goes through.
func worldProjectionOf(dst *ebiten.Image) paniniProjection {
	if p := worldRaster(dst); p != nil {
		return p.projection
	}
	return paniniProjection{}
}

func vertexBetween(a, b ebiten.Vertex, t float32) ebiten.Vertex {
	return ebiten.Vertex{
		DstX: a.DstX + (b.DstX-a.DstX)*t, DstY: a.DstY + (b.DstY-a.DstY)*t,
		SrcX: a.SrcX + (b.SrcX-a.SrcX)*t, SrcY: a.SrcY + (b.SrcY-a.SrcY)*t,
		ColorR: a.ColorR + (b.ColorR-a.ColorR)*t, ColorG: a.ColorG + (b.ColorG-a.ColorG)*t,
		ColorB: a.ColorB + (b.ColorB-a.ColorB)*t, ColorA: a.ColorA + (b.ColorA-a.ColorA)*t,
		Custom0: a.Custom0 + (b.Custom0-a.Custom0)*t, Custom1: a.Custom1 + (b.Custom1-a.Custom1)*t,
		Custom2: a.Custom2 + (b.Custom2-a.Custom2)*t, Custom3: a.Custom3 + (b.Custom3-a.Custom3)*t,
	}
}

// vertexCut is the point where side a-b meets the line dst[axis] == edge:
// every attribute interpolated, the cut coordinate exactly edge. It reads the
// side's corners in one fixed order, so the pieces on both sides of the line
// get the same vertex there and meet without a gap.
func vertexCut(a, b ebiten.Vertex, axis int, edge float32) ebiten.Vertex {
	if a.DstX > b.DstX || a.DstX == b.DstX && a.DstY > b.DstY {
		a, b = b, a
	}
	av, bv := a.DstX, b.DstX
	if axis != 0 {
		av, bv = a.DstY, b.DstY
	}
	v := vertexBetween(a, b, (edge-av)/(bv-av))
	if axis == 0 {
		v.DstX = edge
	} else {
		v.DstY = edge
	}
	return v
}

// clipVertexSlab keeps the part of convex polygon in between the lines
// x == lo and x == hi, cutting each side of in itself (vertexCut) where it
// crosses one. Two slabs that share a line cut the same sides there, so
// their pieces share the vertices on it.
func clipVertexSlab(out, in []ebiten.Vertex, lo, hi float32) []ebiten.Vertex {
	out = out[:0]
	if len(in) == 0 {
		return out
	}
	a := in[len(in)-1]
	for _, b := range in {
		lines := [2]float32{lo, hi} // in the side's own direction
		if a.DstX > b.DstX {
			lines = [2]float32{hi, lo}
		}
		for _, line := range lines {
			if a.DstX < line && b.DstX > line || a.DstX > line && b.DstX < line {
				out = append(out, vertexCut(a, b, 0, line))
			}
		}
		if b.DstX >= lo && b.DstX <= hi {
			out = append(out, b)
		}
		a = b
	}
	return out
}

// clipVertexPolygon keeps the part of convex polygon in on one side of the
// line dst[axis] == edge, cutting with vertexCut.
func clipVertexPolygon(out, in []ebiten.Vertex, axis int, edge float32, greater bool) []ebiten.Vertex {
	out = out[:0]
	if len(in) == 0 {
		return out
	}
	a := in[len(in)-1]
	av := a.DstX
	if axis != 0 {
		av = a.DstY
	}
	for i := range in {
		b := in[i]
		bv := b.DstX
		if axis != 0 {
			bv = b.DstY
		}
		ai, bi := av >= edge, bv >= edge
		if !greater {
			ai, bi = av <= edge, bv <= edge
		}
		if ai != bi {
			out = append(out, vertexCut(a, b, axis, edge))
		}
		if bi {
			out = append(out, b)
		}
		a, av = b, bv
	}
	return out
}

// Antialiasing can cover samples away from pixel centers. Scope that
// exception to this draw so it cannot leak into another material.
func projectWorldDraw[I ~uint16 | ~uint32](p *paniniRasterizer, vs []ebiten.Vertex, is []I, columns, antialias bool) ([]ebiten.Vertex, []uint32) {
	p.multisample = antialias
	v, i := projectWorldTriangles(p, vs, is, columns)
	p.multisample = false
	return v, i
}

// Keep perspective coordinates for visibility and painter order, but project
// each surface before the GPU samples its material. This never resamples a
// rendered scene. Subdivision bounds nonlinear attribute interpolation error.
func projectWorldTriangles[I ~uint16 | ~uint32](p *paniniRasterizer, vs []ebiten.Vertex, is []I, columnMaterial bool) ([]ebiten.Vertex, []uint32) {
	p.vertices, p.indices = p.vertices[:0], p.indices[:0]
	appendProjectedTriangles(p, vs, is, columnMaterial)
	return p.vertices, p.indices
}

// projectWorldTrianglesInto appends world material faces to reusable buffers
// for the regular and hover passes, with the same projection as flushWorldFaces.
func projectWorldTrianglesInto[I ~uint16 | ~uint32](p *paniniRasterizer, vs []ebiten.Vertex, is []I, vertices []ebiten.Vertex, indices []uint32) ([]ebiten.Vertex, []uint32) {
	ownVertices, ownIndices := p.vertices, p.indices
	p.vertices, p.indices = vertices, indices
	appendSurfaceMesh(p, vs, is, paniniWorldMaterial)
	vertices, indices = p.vertices, p.indices
	p.vertices, p.indices = ownVertices, ownIndices
	return vertices, indices
}

func appendProjectedTriangles[I ~uint16 | ~uint32](p *paniniRasterizer, vs []ebiten.Vertex, is []I, columnMaterial bool) {
	mode := paniniSurface
	if columnMaterial {
		mode = paniniColumn
	}
	appendSurfaceMesh(p, vs, is, mode)
}

type paniniMaterial uint8

const (
	paniniSurface paniniMaterial = iota
	paniniColumn
	paniniWorldMaterial
)

func appendSurfaceMesh[I ~uint16 | ~uint32](p *paniniRasterizer, vs []ebiten.Vertex, is []I, mode paniniMaterial) {
	columnMaterial, worldMaterial := mode == paniniColumn, mode == paniniWorldMaterial
	var a, b [12]ebiten.Vertex // clip scratch, zeroed once per submission
	strips := &p.paniniStrips
	if columnMaterial {
		strips = &p.analytic
	}
	p.columns = columnMaterial
	p.wallRowOf = 0
	minBoundX, maxBoundX := float32(p.bounds.Min.X), float32(p.bounds.Max.X)
	minBoundY, maxBoundY := float32(p.bounds.Min.Y), float32(p.bounds.Max.Y)
	for i := 0; i+2 < len(is); i += 3 {
		if !worldMaterial && i+5 < len(is) {
			if [6]I(is[i:i+6]) == quadFrom(is[i]) {
				q := int(is[i])
				if columnMaterial && p.appendColumnQuad(&vs[q], &vs[q+1], &vs[q+2], &vs[q+3]) || !columnMaterial && p.appendWallColumn(vs, q) {
					i += 3
					continue
				}
			}
		}
		tri := [3]ebiten.Vertex{vs[is[i]], vs[is[i+1]], vs[is[i+2]]}
		analyticColumn := false
		if columnMaterial {
			for j := 0; j < 3; j++ {
				a, b := tri[j], tri[(j+1)%3]
				if a.DstX == b.DstX && a.DstY != b.DstY {
					a.DstY = b.DstY
					analyticColumn = a == b
					break
				}
			}
		}
		minX, maxX := min(tri[0].DstX, tri[1].DstX, tri[2].DstX), max(tri[0].DstX, tri[1].DstX, tri[2].DstX)
		lo := max(float64(p.bounds.Min.X), float64(minX))
		hi := min(float64(p.bounds.Max.X), float64(maxX))
		if hi <= lo {
			continue
		}
		if worldMaterial && worldCoverFace(tri[0].Custom3) && p.appendCoverTriangle(&tri) {
			continue
		}
		start := strips.stripAt(lo)
		insideY := min(tri[0].DstY, tri[1].DstY, tri[2].DstY) >= minBoundY && max(tri[0].DstY, tri[1].DstY, tri[2].DstY) <= maxBoundY
		w, h := hi-lo, float64(max(tri[0].DstY, tri[1].DstY, tri[2].DstY)-min(tri[0].DstY, tri[1].DstY, tri[2].DstY))
		if hi <= strips.knots[start+1] && minX >= minBoundX && maxX <= maxBoundX && insideY {
			p.appendSurfaceTriangle(&tri[0], &tri[1], &tri[2], 0, analyticColumn || !columnMaterial && p.keepsWhole(start, w, h))
			continue
		}
		for k := start; k+1 < len(strips.knots) && strips.knots[k] < hi; k++ {
			// Every strip cuts the triangle itself, so neighbours share the
			// vertices on their knot.
			poly := clipVertexSlab(a[:0], tri[:], float32(strips.knots[k]), float32(strips.knots[k+1]))
			if !insideY {
				poly = clipVertexPolygon(b[:0], poly, 1, minBoundY, true)
				poly = clipVertexPolygon(a[:0], poly, 1, maxBoundY, false)
			}
			if len(poly) < 3 {
				continue
			}
			p.appendSurfaceFan(poly, analyticColumn || !columnMaterial && p.keepsWhole(k, min(w, strips.knots[k+1]-strips.knots[k]), h))
		}
	}
	p.columns = false
}

// worldDrawImage takes no ColorM or CompositeMode (both deprecated): the raster
// path draws triangles and drops them; use ColorScale and Blend.
func worldDrawImage(dst, src *ebiten.Image, op *ebiten.DrawImageOptions) {
	p := worldRaster(dst)
	if p == nil {
		dst.DrawImage(src, op)
		return
	}
	v, opts := imageCorners(src, op)
	v[2], v[3] = v[3], v[2] // quadIndices goes row by row
	vertices, indices := projectWorldTriangles(p, v[:], quadIndices, false)
	dst.DrawTriangles32(vertices, indices, src, &opts)
}

// imageCorners is what DrawImage draws as a convex piece, corners in order, and
// the options that draw it alike.
func imageCorners(src *ebiten.Image, op *ebiten.DrawImageOptions) (v [4]ebiten.Vertex, opts ebiten.DrawTrianglesOptions) {
	var o ebiten.DrawImageOptions
	if op != nil {
		o = *op
	}
	b := src.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	for i, q := range [4][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}} {
		x, y := o.GeoM.Apply(q[0], q[1])
		v[i] = ebiten.Vertex{DstX: float32(x), DstY: float32(y), SrcX: float32(q[0] + float64(b.Min.X)), SrcY: float32(q[1] + float64(b.Min.Y)), ColorR: o.ColorScale.R(), ColorG: o.ColorScale.G(), ColorB: o.ColorScale.B(), ColorA: o.ColorScale.A()}
	}
	return v, ebiten.DrawTrianglesOptions{ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha, Blend: o.Blend, Filter: o.Filter, DisableMipmaps: o.DisableMipmaps}
}

func worldDrawTriangles[I uint16 | uint32](dst *ebiten.Image, v []ebiten.Vertex, i []I, src *ebiten.Image, op *ebiten.DrawTrianglesOptions) {
	if p := worldRaster(dst); p != nil {
		v, j := projectWorldDraw(p, v, i, false, op != nil && op.AntiAlias)
		dst.DrawTriangles32(v, j, src, op)
		return
	}
	switch i := any(i).(type) {
	case []uint16:
		dst.DrawTriangles(v, i, src, op)
	case []uint32:
		dst.DrawTriangles32(v, i, src, op)
	}
}
func worldShaderOptions(p *paniniRasterizer, op *ebiten.DrawTrianglesShaderOptions) ebiten.DrawTrianglesShaderOptions {
	var o ebiten.DrawTrianglesShaderOptions
	if op != nil {
		o = *op
	}
	if p == nil {
		if o.Uniforms != nil {
			o.Uniforms["WorldPanini"] = zeroWorldPaniniUniform
		}
		return o
	}
	if o.Uniforms == nil {
		if op != nil {
			op.Uniforms = make(map[string]any)
			o.Uniforms = op.Uniforms
		} else {
			if p.emptyUniforms == nil {
				p.emptyUniforms = make(map[string]any)
			}
			o.Uniforms = p.emptyUniforms
		}
	}
	if p.uniformValue == nil {
		p.uniformValue, p.centerValue = p.uniform[:], p.centerUniform[:]
	}
	o.Uniforms["WorldPanini"] = p.uniformValue
	o.Uniforms["WorldCenter"] = p.centerValue
	return o
}
func worldDrawTrianglesShader(dst *ebiten.Image, v []ebiten.Vertex, i []uint16, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	p := worldRaster(dst)
	o := worldShaderOptions(p, op)
	if p != nil {
		v, j := projectWorldDraw(p, v, i, false, o.AntiAlias)
		dst.DrawTrianglesShader32(v, j, shader, &o)
		return
	}
	dst.DrawTrianglesShader(v, i, shader, &o)
}

// softSurfaceDrift is the most, in pixels, a soft material may slide along its
// quad under Panini. Smoke and flame hide what a texture would show, and the
// quad's outline does not depend on it (surfaceEdgeError).
const softSurfaceDrift = 1.5

// worldDrawSoftShader draws smoke, flame and light: the Panini raster splits
// their quads only past softSurfaceDrift.
func worldDrawSoftShader(dst *ebiten.Image, v []ebiten.Vertex, i []uint32, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	if p := worldRaster(dst); p != nil {
		p.attributeDrift = softSurfaceDrift
		defer func() { p.attributeDrift = 0 }()
	}
	worldDrawTrianglesShader32(dst, v, i, shader, op)
}

func worldDrawTrianglesShader32(dst *ebiten.Image, v []ebiten.Vertex, i []uint32, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	p := worldRaster(dst)
	o := worldShaderOptions(p, op)
	if p != nil {
		v, i = projectWorldDraw(p, v, i, false, o.AntiAlias)
	}
	dst.DrawTrianglesShader32(v, i, shader, &o)
}

// Mip selection measures the final pixel footprint, not the temporary
// perspective coordinates used by visibility and primitive construction,
// through the projection the geometry is drawn with: the exact one for a
// column material (columnPoint), the strip map for the rest.
func worldPixelScale(dst *ebiten.Image, x, y float64, column bool) (float64, float64) {
	p := worldRaster(dst)
	if p == nil {
		return 1, 1
	}
	var left, mid, right paniniSample
	if column {
		left, mid, right = p.columnSample(x-.5), p.columnSample(x), p.columnSample(x+.5)
	} else {
		left, mid, right = p.surfaceSample(x-.5), p.surfaceSample(x), p.surfaceSample(x+.5)
	}
	// Panini scales a column's rows about the horizon, all alike.
	rise := (y - p.projection.horizon) * (right.scale - left.scale)
	return max(.001, math.Hypot(right.x-left.x, rise)), max(.001, mid.scale)
}

// The horizon remains horizontal in Panini. The floor's quads generate the final
// pixel rays directly in Kage; tessellating them adds no detail.
func worldDrawFloorShader[I uint16 | uint32](dst *ebiten.Image, v []ebiten.Vertex, i []I, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	if shader == shaderProgram(portableFloor) {
		size := dst.Bounds().Size()
		shader = shaderProgram(floorProgramName(graphicsBackend(), size.X, size.Y))
	}
	o := worldShaderOptions(worldRaster(dst), op)
	switch i := any(i).(type) {
	case []uint16:
		dst.DrawTrianglesShader(v, i, shader, &o)
	case []uint32:
		dst.DrawTrianglesShader32(v, i, shader, &o)
	}
}

// surfaceSplitError is the most, in pixels, a projected edge's midpoint may
// miss the projection of the edge's midpoint before the edge is split.
const surfaceSplitError = .1

// The world pass is single sampled. A projected interval strictly between
// two pixel centers cannot generate fragments. Leave a subpixel guard for
// vertex snapping on different backends and float32 viewport arithmetic.
// Always keep a boundary touch: which triangle owns it is a rasterizer rule.
func missesPixelCenters(lo, hi float32) bool {
	const guard = 1.0 / 16
	return hi-lo < 1-2*guard && math.Floor(float64(lo)+.5-guard) == math.Floor(float64(hi)+.5+guard)
}

func emptyPixelBounds(x, y *[3]float32) bool {
	return missesPixelCenters(min(x[0], x[1], x[2]), max(x[0], x[1], x[2])) ||
		missesPixelCenters(min(y[0], y[1], y[2]), max(y[0], y[1], y[2]))
}

// surfaceFlat reports a triangle covering no pixels: clipping can repeat a
// boundary vertex.
func surfaceFlat(a, b, c *ebiten.Vertex) bool {
	return (float64(b.DstX)-float64(a.DstX))*(float64(c.DstY)-float64(a.DstY)) == (float64(b.DstY)-float64(a.DstY))*(float64(c.DstX)-float64(a.DstX))
}

// surfaceEdgeError is how far, in pixels, the projection of source edge a-b's
// midpoint lies from the midpoint of its projected corners (ax, ay) and
// (bx, by). Inside one strip the map keeps the edge straight, but the GPU
// spreads the edge's attributes evenly along it while the map does not: the
// miss is how far they drift. One column has one magnification: a vertical
// edge never drifts.
func (p *paniniRasterizer) surfaceEdgeError(a, b *ebiten.Vertex, ax, ay, bx, by float32) float64 {
	if a.DstX == b.DstX {
		return 0
	}
	x, y := p.presentedPoint((float64(a.DstX)+float64(b.DstX))*.5, (float64(a.DstY)+float64(b.DstY))*.5)
	return max(midpointError(x, ax, bx), midpointError(y, ay, by))
}

func midpointError(mid float64, a, b float32) float64 {
	return math.Abs(mid - (float64(a)+float64(b))*.5)
}

// Split an edge while the projection of its midpoint misses the midpoint of
// its projected corners by more than surfaceSplitError (surfaceEdgeError),
// sixteen bisections deep at most. A whole one is known not to split: too
// small to (keepsWhole), or an analytic column (a column material's triangle
// with a vertical edge whose attributes stay constant), whose shader reads
// rows back itself. The vertices are read, never kept.
func (p *paniniRasterizer) appendSurfaceTriangle(a, b, c *ebiten.Vertex, level int, whole bool) {
	if surfaceFlat(a, b, c) {
		return
	}
	raw := [3]*ebiten.Vertex{a, b, c}
	var px, py [3]float32
	for i, v := range raw {
		x, y := p.presentedPoint(float64(v.DstX), float64(v.DstY))
		px[i], py[i] = float32(x), float32(y)
	}
	// Within a strip the mapping is projective: bisection cannot
	// extend the bounds. The analytic column path uses curved edges.
	if !p.columns && !p.multisample && emptyPixelBounds(&px, &py) {
		return
	}
	// Inputs are clipped to the viewport. Sixteen bisections bound work even
	// for degenerate imported geometry without depending on texture resolution.
	if worst, split := p.surfaceSplitEdge(&raw, &px, &py, whole); split && level < 16 {
		p.splitSurfaceTriangle(raw, worst, level)
		return
	}
	base := uint32(len(p.vertices))
	for i, v := range raw {
		p.vertices = append(p.vertices, *v)
		p.vertices[len(p.vertices)-1].DstX, p.vertices[len(p.vertices)-1].DstY = px[i], py[i]
	}
	p.indices = append(p.indices, base, base+1, base+2)
}

// surfaceSplitEdge is the triangle's edge (from corner worst to the next)
// whose midpoint attributes drift most from where the map puts that point
// (surfaceEdgeError), and whether the drift passes surfaceSplitError. px, py
// are the corners projected; a whole triangle never splits.
func (p *paniniRasterizer) surfaceSplitEdge(raw *[3]*ebiten.Vertex, px, py *[3]float32, whole bool) (worst int, split bool) {
	error := 0.0
	for i := 0; !whole && i < 3; i++ {
		j := (i + 1) % 3
		if e := p.surfaceEdgeError(raw[i], raw[j], px[i], py[i], px[j], py[j]); e > error {
			error, worst = e, i
		}
	}
	return worst, error > p.splitLimit()
}

// keepsWhole reports, without projecting its midpoints, that no edge of an
// ordinary surface's triangle w by h pixels in strip k drifts past the split
// limit. A strip's scale is s = 1/(i + mx), so a coordinate d away from the
// centre lands at ds; along an edge its second derivative is at most
// 2|m|s^2 w (max(w, h) + |m|s d w), and a midpoint misses its chord by an
// eighth of that. The hundredth held back covers float32 corners.
func (p *paniniRasterizer) keepsWhole(k int, w, h float64) bool {
	return p.knotDrift[k]*w*(max(w, h)+p.knotLean[k]*w) <= .99*p.splitLimit()
}

func (p *paniniRasterizer) splitLimit() float64 {
	if p.attributeDrift > 0 {
		return p.attributeDrift
	}
	return surfaceSplitError
}

// splitSurfaceTriangle halves the triangle's edge from corner worst and
// appends the two halves, level bisections deep.
func (p *paniniRasterizer) splitSurfaceTriangle(raw [3]*ebiten.Vertex, worst, level int) {
	i, j, k := worst, (worst+1)%3, (worst+2)%3
	mid := vertexBetween(*raw[i], *raw[j], .5)
	p.appendSurfaceTriangle(raw[i], &mid, raw[k], level+1, false)
	p.appendSurfaceTriangle(&mid, raw[j], raw[k], level+1, false)
}

// appendSurfaceFan appends the fan of convex polygon poly about its first
// vertex: the triangles appendSurfaceTriangle would append one by one, with
// the polygon's vertices projected once and shared by the triangles that need
// no split.
func (p *paniniRasterizer) appendSurfaceFan(poly []ebiten.Vertex, whole bool) {
	var px, py [12]float32
	for i := range poly {
		x, y := p.presentedPoint(float64(poly[i].DstX), float64(poly[i].DstY))
		px[i], py[i] = float32(x), float32(y)
	}
	shared := -1
	for j := 1; j+1 < len(poly); j++ {
		raw := [3]*ebiten.Vertex{&poly[0], &poly[j], &poly[j+1]}
		if surfaceFlat(raw[0], raw[1], raw[2]) {
			continue
		}
		cx, cy := [3]float32{px[0], px[j], px[j+1]}, [3]float32{py[0], py[j], py[j+1]}
		if !p.columns && !p.multisample && emptyPixelBounds(&cx, &cy) {
			continue
		}
		if worst, split := p.surfaceSplitEdge(&raw, &cx, &cy, whole); split {
			p.splitSurfaceTriangle(raw, worst, 0)
			continue
		}
		if shared < 0 {
			shared = len(p.vertices)
			p.vertices = append(p.vertices, poly...)
			for i := range poly {
				p.vertices[shared+i].DstX, p.vertices[shared+i].DstY = px[i], py[i]
			}
		}
		p.indices = append(p.indices, uint32(shared), uint32(shared+j), uint32(shared+j+1))
	}
}

// appendWallColumn handles two ordinary triangles spanning one pixel column,
// the upper and the lower edge each at its own slope. Inside one strip such a
// column has only three nonvertical edges. Check the same midpoint tolerance
// as surfaceSplitEdge before emitting both triangles in their original order,
// on four shared vertices. The quads of one strip share their rows as well.
func (p *paniniRasterizer) appendWallColumn(vs []ebiten.Vertex, q int) bool {
	a, b, c, d := &vs[q], &vs[q+1], &vs[q+2], &vs[q+3]
	x := a.DstX
	if b.DstX-x != 1 || c.DstX != x || d.DstX != b.DstX || a.DstY == c.DstY || b.DstY == d.DstY || (a.DstY < c.DstY) != (b.DstY < d.DstY) ||
		x < float32(p.bounds.Min.X) || b.DstX > float32(p.bounds.Max.X) {
		return false
	}
	if max(a.DstY, b.DstY, c.DstY, d.DstY) <= float32(p.bounds.Min.Y) || min(a.DstY, b.DstY, c.DstY, d.DstY) >= float32(p.bounds.Max.Y) {
		return true // above or below the picture
	}
	col := int(x) - p.bounds.Min.X
	if float32(int(x)) != x || float64(b.DstX) > p.knots[p.columnStrip[col]+1] {
		return false
	}
	l, mid, r := &p.surfaceSamples[2*col], &p.surfaceSamples[2*col+1], &p.surfaceSamples[2*col+2]
	left, right := float32(l.x), float32(r.x)
	if !p.multisample && missesPixelCenters(left, right) {
		return true
	}
	h := p.projection.horizon
	ay, by, cy, dy := float64(a.DstY), float64(b.DstY), float64(c.DstY), float64(d.DstY)
	pa, pb := float32(rowAbout(h, ay, l.scale)), float32(rowAbout(h, by, r.scale))
	pc, pd := float32(rowAbout(h, cy, l.scale)), float32(rowAbout(h, dy, r.scale))
	if max(midpointError(mid.x, left, right), midpointError(rowAbout(h, (ay+by)*.5, mid.scale), pa, pb),
		midpointError(rowAbout(h, (cy+dy)*.5, mid.scale), pc, pd), midpointError(rowAbout(h, (by+cy)*.5, mid.scale), pb, pc)) > p.splitLimit() {
		return false
	}
	n := len(p.vertices)
	top := p.wallRow
	if p.wallRowOf != q+1 {
		top = uint32(n)
		p.vertices = append(p.vertices, *a, *b)
		v := p.vertices[n:]
		v[0].DstX, v[0].DstY, v[1].DstX, v[1].DstY = left, pa, right, pb
		n += 2
	}
	p.vertices = append(p.vertices, *c, *d)
	v := p.vertices[n:]
	v[0].DstX, v[0].DstY, v[1].DstX, v[1].DstY = left, pc, right, pd
	bottom := uint32(n)
	strip := quadCorners(top, top+1, bottom, bottom+1)
	p.indices = append(p.indices, strip[:]...)
	p.wallRowOf, p.wallRow = q+3, bottom
	return true
}

// appendColumnQuad cuts one column-material quad (top-left, top-right,
// bottom-left, bottom-right; vertical side edges, attributes constant along
// each) at the shared X knots: two vertices per cut, two triangles per strip.
// It reports false for any other quad, which the triangle clipper then takes.
// Projected Y is linear in Y within a column, so no vertical clip is needed.
func (p *paniniRasterizer) appendColumnQuad(tl, tr, bl, br *ebiten.Vertex) bool {
	x0, x1 := tl.DstX, tr.DstX
	if !(x0 < x1) || bl.DstX != x0 || br.DstX != x1 || bl.DstY < tl.DstY || br.DstY < tr.DstY {
		return false
	}
	side := *bl
	side.DstY = tl.DstY
	if side != *tl {
		return false
	}
	side = *br
	side.DstY = tr.DstY
	if side != *tr {
		return false
	}
	lo, hi := max(float32(p.bounds.Min.X), x0), min(float32(p.bounds.Max.X), x1)
	if hi <= lo {
		return true
	}
	inverseWidth := 1 / (x1 - x0)
	cut := func(x float32, s paniniSample) {
		top, bottomY := *tl, bl.DstY
		if x != x0 {
			t := (x - x0) * inverseWidth
			top = vertexBetween(*tl, *tr, t)
			bottomY += (br.DstY - bottomY) * t
		}
		top.DstX, top.DstY = float32(s.x), float32(p.projection.row(float64(top.DstY), s.scale))
		bottom := top
		bottom.DstY = float32(p.projection.row(float64(bottomY), s.scale))
		p.vertices = append(p.vertices, top, bottom)
	}
	base := uint32(len(p.vertices))
	join := func() {
		x0, x1 := p.vertices[base].DstX, p.vertices[base+2].DstX
		top := min(p.vertices[base].DstY, p.vertices[base+2].DstY)
		bottom := max(p.vertices[base+1].DstY, p.vertices[base+3].DstY)
		if (p.multisample || !missesPixelCenters(x0, x1)) && bottom >= float32(p.bounds.Min.Y) && top <= float32(p.bounds.Max.Y) {
			strip := quadCorners(base, base+2, base+1, base+3)
			p.indices = append(p.indices, strip[:]...)
		}
		base += 2
	}
	cut(lo, p.columnSample(float64(lo)))
	for k := p.analytic.stripAt(float64(lo)) + 1; k < len(p.analytic.knots) && float32(p.analytic.knots[k]) < hi; k++ {
		if float32(p.analytic.knots[k]) <= lo {
			continue
		}
		cut(float32(p.analytic.knots[k]), p.analyticSamples[k])
		join()
	}
	cut(hi, p.columnSample(float64(hi)))
	join()
	return true
}

// Column materials reconstruct their vertical sample analytically from dstPos.
// Their remaining attributes vary only with X: vertical tessellation would add
// geometry without improving their sampling or their projected outer edges.
func worldDrawColumnShader32(dst *ebiten.Image, v []ebiten.Vertex, i []uint32, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	p := worldRaster(dst)
	o := worldShaderOptions(p, op)
	if p != nil {
		v, i = projectWorldDraw(p, v, i, true, o.AntiAlias)
	}
	dst.DrawTrianglesShader32(v, i, shader, &o)
}

// surfaceSample is presentedPoint's column at x, from the table for the sides
// and centres of whole columns.
func (p *paniniRasterizer) surfaceSample(x float64) paniniSample {
	if s := p.tabulated(p.surfaceSamples, x); s != nil {
		return *s
	}
	return p.sampleAt(x, p.columnMagnification(x))
}

// presentedPoint is where the rasterizer puts perspective point (x, y).
func (p *paniniRasterizer) presentedPoint(x, y float64) (float64, float64) {
	return p.presentAt(x, y, p.columnMagnification(x))
}

// columnPoint is where the rasterizer puts point (x, y) of a column
// material's geometry, wherever it is called from.
func (p *paniniRasterizer) columnPoint(x, y float64) (float64, float64) {
	s := p.columnSample(x)
	return s.x, p.projection.row(y, s.scale)
}

func (p *paniniRasterizer) presentAt(x, y, scale float64) (float64, float64) {
	return p.projection.at(x, y, scale)
}

// columnMagnification is the scale the rasterizer gives column x: the
// projection's own at the shared X knots, and between two knots the one whose
// reciprocal runs straight from knot to knot. That makes each strip a
// projective map, so a straight edge stays straight in it and a corner lying
// on another face's edge lands on that edge. With the projection's own scale
// at every vertex an edge bent away from such a corner, and single pixels of
// the scene behind showed through. Between knots a point lies within
// knotError of the projection's on views up to 172 degrees (configure spaces
// the knots for it; RENDERING.md says what wider ones keep).
//
// A column material takes the projection's own scale instead: its shader
// reads its rows back through that projection's inverse (paniniSourcePoint),
// so they land where its geometry puts them.
func (p *paniniRasterizer) columnMagnification(x float64) float64 {
	if p.columns {
		return p.columnSample(x).scale
	}
	if n := len(p.knots); n < 2 || !(x >= p.knots[0] && x <= p.knots[n-1]) {
		return p.projection.columnMagnification(x)
	}
	return p.stripScale(x)
}

// stripAt finds the strip containing an in-bounds X, including the
// right edge. A narrow strip can share its pixel with other strips.
func (p *paniniStrips) stripAt(x float64) int {
	k := int(p.columnStrip[int(x-p.knots[0])])
	for k+2 < len(p.knots) && x >= p.knots[k+1] {
		k++
	}
	return k
}

func (p *paniniRasterizer) stripScale(x float64) float64 {
	k := p.stripAt(x)
	return 1 / (p.knotInverse[k] + (x-p.knots[k])*p.knotSlope[k])
}

func (p *paniniRasterizer) sampleAt(x, scale float64) paniniSample {
	px, _ := p.presentAt(x, 0, scale)
	return paniniSample{px, scale}
}

// tabulated is X in a table of whole and half columns, nil between and beyond
// them. Never snap a clipped edge.
func (p *paniniRasterizer) tabulated(samples []paniniSample, x float64) *paniniSample {
	fx := 2 * (x - float64(p.bounds.Min.X))
	if i := int(fx); i >= 0 && i < len(samples) && fx == float64(i) {
		return &samples[i]
	}
	return nil
}

// A column's projected X and scale are shared by all rows at that X.
func (p *paniniRasterizer) columnSample(x float64) paniniSample {
	if s := p.tabulated(p.columnSamples, x); s != nil {
		return *s
	}
	return p.sampleAt(x, p.projection.columnMagnification(x))
}
