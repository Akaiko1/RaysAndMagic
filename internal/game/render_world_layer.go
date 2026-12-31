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
	queued    bool         // the queued faces are layered ones
	bodies    []*layerBody // the queued whole models
	vertices  []ebiten.Vertex
	indices   []uint32
	transform [3]float32 // layer origin in the view and inverse sample scale
}

// layerBody is a layered model's mesh in view pixels, far to near, as the view
// projection bends it. It is built beside the frame, on the model's own lane,
// and kept while the model's projection is.
type layerBody struct {
	vertices   []ebiten.Vertex
	indices    []uint32
	bounds     image.Rectangle  // the pixels it can cover
	projection paniniProjection // what bent it
	ship       bool             // it has the warship's materials
	paint      *ebiten.Image    // streamed monster paint for this draw only
	fade       float64          // fade the resolved body as a whole
}

// emptied is the body's storage for the next model.
func (d *layerBody) emptied() layerBody {
	return layerBody{vertices: d.vertices[:0], indices: d.indices[:0]}
}

// through reports the body bent as raster, or a flat view without one, does it.
func (d *layerBody) through(raster *paniniRasterizer) bool {
	if raster == nil {
		return d.projection == paniniProjection{}
	}
	return d.projection == raster.projection
}

func (d *layerBody) build(faces []worldMeshFace, raster *paniniRasterizer, lane *propLane) {
	*d = d.emptied()
	lane.flat = lane.flat[:0]
	for i := range faces {
		lane.flat = append(lane.flat, faces[i].vertices[:]...)
		d.ship = d.ship || worldShipMaterial(int(faces[i].vertices[0].Custom3))
	}
	for i := len(lane.corners); i < len(lane.flat); i++ {
		lane.corners = append(lane.corners, uint32(i))
	}
	vertices, corners := lane.flat, lane.corners[:len(lane.flat)]
	if raster != nil {
		d.projection = raster.projection
		// Only the tables: the frame bends other things with raster meanwhile.
		lane.raster.paniniTables = raster.paniniTables
		vertices, corners = projectWorldDraw(&lane.raster, vertices, corners, false, true)
	}
	d.join(vertices, corners)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := range d.vertices {
		x, y := float64(d.vertices[i].DstX), float64(d.vertices[i].DstY)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	if len(d.vertices) != 0 {
		// Clamped first: a face crossing the camera can project past any int.
		const far = 1 << 20
		d.bounds = image.Rect(int(math.Floor(max(x0, -far))), int(math.Floor(max(y0, -far))), int(math.Ceil(min(x1, far))), int(math.Ceil(min(y1, far))))
	}
}

// missesLayerSamples reports a triangle that slips between the layer's
// samples: a far model has many, and none of them would show.
func missesLayerSamples(a, b, c *ebiten.Vertex) bool {
	x := [3]float32{a.DstX * volumeSampleScale, b.DstX * volumeSampleScale, c.DstX * volumeSampleScale}
	y := [3]float32{a.DstY * volumeSampleScale, b.DstY * volumeSampleScale, c.DstY * volumeSampleScale}
	return emptyPixelBounds(&x, &y)
}

// join takes triangles over, sharing the corners each has in common with the
// one before it: the halves of a quad, a disc's fan, the strip round a pipe.
func (d *layerBody) join(vertices []ebiten.Vertex, corners []uint32) {
	for i := 0; i+2 < len(corners); i += 3 {
		if a, b, c := &vertices[corners[i]], &vertices[corners[i+1]], &vertices[corners[i+2]]; missesLayerSamples(a, b, c) {
			continue
		}
		last := d.indices[max(0, len(d.indices)-3):]
		for _, c := range corners[i : i+3] {
			v, at := &vertices[c], len(d.vertices)
			for _, k := range last {
				if d.vertices[k] == *v {
					at = int(k)
					break
				}
			}
			if at == len(d.vertices) {
				d.vertices = append(d.vertices, *v)
			}
			d.indices = append(d.indices, uint32(at))
		}
	}
}

// drawLayerBodies keeps painter order. Only a different source or opacity
// separates consecutive bodies into different resolves.
func (r *Renderer) drawLayerBodies(dst *ebiten.Image) {
	l := &r.worldMesh.layer
	for rest := l.bodies; len(rest) > 0; {
		first, n := rest[0], 1
		for n < len(rest) && rest[n].paint == first.paint && rest[n].fade == first.fade {
			n++
		}
		r.drawLayerRun(dst, rest[:n])
		rest = rest[n:]
	}
	clear(l.bodies)
	l.bodies = l.bodies[:0]
}

func (r *Renderer) drawLayerRun(dst *ebiten.Image, bodies []*layerBody) {
	l := &r.worldMesh.layer
	paint, fade := bodies[0].paint, bodies[0].fade
	var bounds image.Rectangle
	program := worldProgram
	l.vertices, l.indices = l.vertices[:0], l.indices[:0]
	for _, body := range bodies {
		body.paint = nil
		bounds = bounds.Union(body.bounds)
		if body.ship {
			program = worldShipProgram
		}
		base := uint32(len(l.vertices))
		l.vertices = append(l.vertices, body.vertices...)
		for _, i := range body.indices {
			l.indices = append(l.indices, base+i)
		}
	}
	r.bindWorldMaterialUniforms()
	opts := r.worldMesh.opts
	opts.Images[3] = paint
	r.resolveWorldLayer(dst, bounds, l.vertices, l.indices, shaderProgram(program), &opts, 1-fade)
}

func (r *Renderer) drawWorldLayer(dst *ebiten.Image) {
	m := &r.worldMesh
	r.bindWorldMaterialUniforms()
	r.drawOnWorldLayer(dst, m.vertices, m.indices, shaderProgram(worldProgram), &m.opts)
}

// drawOnWorldLayer draws a world mesh on the supersampled layer and resolves
// it onto the view. It moves the vertices.
func (r *Renderer) drawOnWorldLayer(dst *ebiten.Image, verts []ebiten.Vertex, indices []uint16, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	l := &r.worldMesh.layer
	var corners []uint32
	if p := worldRaster(dst); p != nil {
		verts, corners = projectWorldDraw(p, verts, indices, false, true)
	} else {
		l.indices = l.indices[:0]
		for _, i := range indices {
			l.indices = append(l.indices, uint32(i))
		}
		corners = l.indices
	}
	if len(corners) == 0 {
		return
	}
	x0, y0, x1, y1 := verts[0].DstX, verts[0].DstY, verts[0].DstX, verts[0].DstY
	for i := 1; i < len(verts); i++ {
		x, y := verts[i].DstX, verts[i].DstY
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	bounds := image.Rect(int(math.Floor(float64(x0))), int(math.Floor(float64(y0))), int(math.Ceil(float64(x1))), int(math.Ceil(float64(y1))))
	r.passWorldLayer(dst, bounds, verts, corners, shader, op)
}

// passWorldLayer draws a mesh in view pixels, bent already, on the
// supersampled layer and resolves it onto the view. It moves the vertices.
func (r *Renderer) passWorldLayer(dst *ebiten.Image, bounds image.Rectangle, verts []ebiten.Vertex, indices []uint32, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions) {
	r.resolveWorldLayer(dst, bounds, verts, indices, shader, op, 1)
}

func (r *Renderer) resolveWorldLayer(dst *ebiten.Image, bounds image.Rectangle, verts []ebiten.Vertex, indices []uint32, shader *ebiten.Shader, op *ebiten.DrawTrianglesShaderOptions, opacity float64) {
	bounds = bounds.Intersect(dst.Bounds())
	if bounds.Empty() {
		return
	}
	layer := r.beginEquipmentLayer(dst.Bounds().Size(), bounds, verts)
	opts := worldShaderOptions(worldRaster(dst), op)
	transform := &r.worldMesh.layer.transform
	*transform = [3]float32{float32(bounds.Min.X), float32(bounds.Min.Y), 1. / volumeSampleScale}
	layer.DrawTrianglesShader32(verts, indices, shader, &opts)
	*transform = [3]float32{}
	r.compositeEquipment(dst, layer, bounds, opacity)
}
