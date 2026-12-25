package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// The layered faces queued together (worldMeshFace.layered) resolve once on
// the equipment layer. A new sprite or another mesh ends the run, so
// interleaved actors, scenery and wards keep their normal painter order.
type worldMeshLayer struct {
	queued    bool       // the queued faces are layered ones
	transform [3]float32 // layer origin in the view and inverse sample scale
}

func (r *Renderer) drawWorldLayer(dst *ebiten.Image) {
	m := &r.worldMesh
	r.bindWorldMaterialUniforms()
	r.drawOnWorldLayer(dst, m.vertices, m.indices, shaderProgram("world_material.kage"), &m.opts)
}

// drawOnWorldLayer draws a world mesh on the supersampled layer and resolves
// it onto the view. It moves the vertices.
func (r *Renderer) drawOnWorldLayer(dst *ebiten.Image, verts []ebiten.Vertex, indices []uint16, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	p := worldRaster(dst)
	var projected []uint32
	if p != nil {
		verts, projected = projectWorldDraw(p, verts, indices, false, true)
		if len(projected) == 0 {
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
	opts := worldShaderOptions(p, op)
	transform := &r.worldMesh.layer.transform
	*transform = [3]float32{float32(bounds.Min.X), float32(bounds.Min.Y), 1. / volumeSampleScale}
	if p == nil {
		layer.DrawTrianglesShader(verts, indices, shader, &opts)
	} else {
		layer.DrawTrianglesShader32(verts, projected, shader, &opts)
	}
	*transform = [3]float32{}
	r.compositeEquipment(dst, layer, bounds, 1)
}
