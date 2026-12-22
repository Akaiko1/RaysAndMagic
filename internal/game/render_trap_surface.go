package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// The layered faces queued together (worldLayered) resolve once on the
// equipment layer. A new sprite or another mesh ends the run, so interleaved
// actors, scenery and wards keep their normal painter order.
type trapMeshLayer struct {
	queued    bool       // the queued faces are layered ones
	transform [3]float32 // layer origin in the view and inverse sample scale
}

func (r *Renderer) drawTrapSurface(dst *ebiten.Image, p *paniniRasterizer) {
	m := &r.worldMesh
	verts := m.vertices
	var indices []uint32
	if p != nil {
		verts, indices = projectWorldDraw(p, verts, m.indices, false, true)
		if len(indices) == 0 {
			return
		}
	}
	x0, y0, x1, y1 := verts[0].DstX, verts[0].DstY, verts[0].DstX, verts[0].DstY
	for i := 1; i < len(verts); i++ {
		x, y := verts[i].DstX, verts[i].DstY
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	bounds := image.Rect(int(math.Floor(float64(x0))), int(math.Floor(float64(y0))), int(math.Ceil(float64(x1))), int(math.Ceil(float64(y1)))).Intersect(dst.Bounds())
	if bounds.Empty() {
		return
	}
	layer := r.beginEquipmentLayer(dst.Bounds().Size(), bounds, verts)
	r.bindWorldMaterialUniforms()
	opts := worldShaderOptions(p, &m.opts)
	m.trapLayer.transform = [3]float32{float32(bounds.Min.X), float32(bounds.Min.Y), 1. / volumeSampleScale}
	shader := shaderProgram("world_material.kage")
	if p == nil {
		layer.DrawTrianglesShader(verts, m.indices, shader, &opts)
	} else {
		layer.DrawTrianglesShader32(verts, indices, shader, &opts)
	}
	m.trapLayer.transform = [3]float32{}
	r.compositeEquipment(dst, layer, bounds, 1)
}
