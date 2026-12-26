package game

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
)

// cutMesh gathers convex pieces of art into one triangle list. pastWalls is the
// one cut of world art by the walls in front of it.
type cutMesh struct {
	verts   []ebiten.Vertex
	indices []uint32
}

// wallTopStep is the screen step, in pixels, of the wall tops art is cut to.
const wallTopStep = 4

func (m *cutMesh) reset() { m.verts, m.indices = m.verts[:0], m.indices[:0] }

func (m *cutMesh) polygon(v []ebiten.Vertex) {
	m.verts, m.indices = appendConvex(m.verts, m.indices, v)
}

// vertexSpan is the part of the view a convex piece covers: screen columns
// [left, right) and its rows, ok false when that is none.
func (g *MMGame) vertexSpan(v []ebiten.Vertex) (left, right int, top, bottom float32, ok bool) {
	lo, hi := v[0].DstX, v[0].DstX
	top, bottom = v[0].DstY, v[0].DstY
	for _, p := range v[1:] {
		lo, hi = min(lo, p.DstX), max(hi, p.DstX)
		top, bottom = min(top, p.DstY), max(bottom, p.DstY)
	}
	left, right = max(0, int(math.Floor(float64(lo)))), min(len(g.depthBuffer), int(math.Ceil(float64(hi))))
	return left, right, top, bottom, right > left && top < float32(g.worldHeight()) && bottom > 0
}

// pastWalls adds what the walls leave in view of convex piece v at depth, or
// all of it at depth 0, which stands in no world. Columns [faceL, faceR) show
// the face the art lies on (wallFaceSpan) and hide none of it.
func (m *cutMesh) pastWalls(g *MMGame, v []ebiten.Vertex, depth float64, faceL, faceR int) {
	if depth <= 0 || len(g.depthBuffer) == 0 {
		m.polygon(v)
		return
	}
	left, right, top, bottom, ok := g.vertexSpan(v)
	if !ok {
		return
	}
	if depth <= slices.Min(g.depthBuffer[left:right]) {
		var cut [10]ebiten.Vertex
		m.polygon(clipVertexSlab(cut[:0], v, float32(left), float32(right)))
		return
	}
	// A nearer wall hides only what lies below its top. The top is rounded so
	// that a slanting one does not cut a piece per column.
	columnLimitRuns(left, right, func(x int) float64 {
		if x >= faceL && x < faceR {
			return math.Inf(1)
		}
		limit := math.Floor(g.wallLimit(x, depth, 0)/wallTopStep) * wallTopStep
		return limitSpan(limit, float64(top), float64(bottom))
	}, func(start, end int, limit float64) {
		var cut, below [10]ebiten.Vertex
		part := clipVertexSlab(cut[:0], v, float32(start), float32(end))
		if !math.IsInf(limit, 1) {
			part = clipVertexPolygon(below[:0], part, 1, float32(limit), false)
		}
		m.polygon(part)
	})
}

// flashCut is where the hit flash being drawn stands, for the walls before it
// to cut it. The zero value cuts nothing: held weapons and portraits.
type flashCut struct {
	mesh         cutMesh
	depth        float64
	faceL, faceR int
}

// standFlash sets the flash at screen column x and depth; the caller clears it
// with leaveFlash.
func (r *Renderer) standFlash(x, depth float64) {
	r.flash.depth = depth
	r.flash.faceL, r.flash.faceR = r.wallFaceSpan(x, depth)
}

func (r *Renderer) leaveFlash() { r.flash.depth, r.flash.faceL, r.flash.faceR = 0, 0, 0 }

// drawFlashImage draws a picture that is part of the flash, or of art that
// stands in no world.
func (r *Renderer) drawFlashImage(dst, src *ebiten.Image, op *ebiten.DrawImageOptions) {
	if r.flash.depth <= 0 {
		worldDrawImage(dst, src, op)
		return
	}
	v, opts := imageCorners(src, op)
	m := &r.flash.mesh
	m.reset()
	m.pastWalls(r.game, v[:], r.flash.depth, r.flash.faceL, r.flash.faceR)
	if len(m.indices) > 0 {
		worldDrawTriangles(dst, m.verts, m.indices, src, &opts)
	}
}

// drawFlash draws one convex piece of flash material, corners in order.
func (r *Renderer) drawFlash(dst *ebiten.Image, v []ebiten.Vertex, program string) {
	r.drawFlashPieces(dst, v, len(v), shaderProgram(program), &r.weaponMaterialOpts)
}

// drawFlashFaces draws a solid of the flash: three vertices a face, faces in
// paint order.
func (r *Renderer) drawFlashFaces(dst *ebiten.Image, v []ebiten.Vertex, shader *ebiten.Shader, opts *ebiten.DrawTrianglesShaderOptions) {
	r.drawFlashPieces(dst, v, 3, shader, opts)
}

func (r *Renderer) drawFlashPieces(dst *ebiten.Image, v []ebiten.Vertex, corners int, shader *ebiten.Shader, opts *ebiten.DrawTrianglesShaderOptions) {
	m := &r.flash.mesh
	m.reset()
	for ; len(v) >= corners; v = v[corners:] {
		m.pastWalls(r.game, v[:corners], r.flash.depth, r.flash.faceL, r.flash.faceR)
	}
	if len(m.indices) > 0 {
		worldDrawTrianglesShader32(dst, m.verts, m.indices, shader, opts)
	}
}
