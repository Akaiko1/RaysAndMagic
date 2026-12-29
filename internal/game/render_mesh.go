package game

import (
	"image"
	"image/color"
	"math"
	"slices"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

// Cached object-space triangles. The component origin gives outward normals
// even for mirrored hands; material selects a surface in the supplied shader.
type modelFace struct {
	a, b, c, origin [3]float64
	rgb             [3]int
	material        int
	surface         *modelSurface
}

// Optional authored vertex normals/UVs keep curved surfaces smooth while the
// geometric face normal still owns culling. Nil preserves faceted equipment.
type modelSurface struct {
	normals [3][3]float64
	uv      [3][2]float64
}

// Compiled geometry keeps only unique vertices and outward unit normals.
// Construction and degenerate-face rejection happen once, on first use. A
// posed mesh keeps its rest coordinates in uv, so inlay never slides as its
// points move; nil uses each point's own x,y.
type volumeMesh struct {
	points [][3]float64
	uv     [][2]float64
	faces  []volumeMeshFace
}

// One draw indexes its vertices with uint16, three per visible face.
const maxVolumeMeshFaces = (math.MaxUint16 + 1) / 3

type volumeMeshFace struct {
	vertices [3]int
	normal   [3]float64
	rgb      [3]int
	material int
	surface  *modelSurface
}
type volumeMeshCache[K comparable] struct {
	mu     sync.Mutex
	meshes map[K]*volumeMesh
}

func (c *volumeMeshCache[K]) get(key K, build func(K) []modelFace) *volumeMesh {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.meshes[key]; m != nil {
		return m
	}
	m := compileVolumeMesh(build(key))
	if c.meshes == nil {
		c.meshes = make(map[K]*volumeMesh)
	}
	c.meshes[key] = m
	return m
}

// cross3 is the right-hand cross product of u and v.
func cross3(u, v [3]float64) [3]float64 {
	return [3]float64{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
}

// axisFrame completes a camera-space axis into a frame whose second vector
// stays level, so a flying body turns without rolling. A zero axis points away.
func axisFrame(axis [3]float64) (a, b, c [3]float64) {
	a, b = [3]float64{0, 0, 1}, [3]float64{1, 0, 0}
	if length := math.Sqrt(axis[0]*axis[0] + axis[1]*axis[1] + axis[2]*axis[2]); length >= .001 {
		a = [3]float64{axis[0] / length, axis[1] / length, axis[2] / length}
	}
	if level := math.Hypot(a[0], a[2]); level >= .001 {
		b = [3]float64{a[2] / level, 0, -a[0] / level}
	}
	return a, b, cross3(a, b)
}

// triangleNormal is the unnormalized right-hand normal of a, b, c.
func triangleNormal(a, b, c [3]float64) [3]float64 {
	return cross3([3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}, [3]float64{c[0] - a[0], c[1] - a[1], c[2] - a[2]})
}

// triangleCenter is the centroid of a, b, c.
func triangleCenter(a, b, c [3]float64) [3]float64 {
	return [3]float64{(a[0] + b[0] + c[0]) / 3, (a[1] + b[1] + c[1]) / 3, (a[2] + b[2] + c[2]) / 3}
}

// outwardNormal is a face's unit normal pointing away from its origin; false
// for a degenerate face.
func outwardNormal(f modelFace) ([3]float64, bool) {
	n := triangleNormal(f.a, f.b, f.c)
	length := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	if length < 1e-8 {
		return n, false
	}
	outward, center := 0.0, triangleCenter(f.a, f.b, f.c)
	for k := range n {
		outward += n[k] * (center[k] - f.origin[k])
	}
	if outward < 0 {
		length = -length
	}
	return [3]float64{n[0] / length, n[1] / length, n[2] / length}, true
}

func compileVolumeMesh(raw []modelFace) *volumeMesh {
	m := &volumeMesh{}
	points := make(map[[3]float64]int)
	for _, f := range raw {
		normal, ok := outwardNormal(f)
		if !ok {
			continue
		}
		face := volumeMeshFace{normal: normal, rgb: f.rgb, material: f.material, surface: f.surface}
		for i, p := range [3][3]float64{f.a, f.b, f.c} {
			index, ok := points[p]
			if !ok {
				index = len(m.points)
				points[p] = index
				m.points = append(m.points, p)
			}
			face.vertices[i] = index
		}
		m.faces = append(m.faces, face)
	}
	return m
}

// One mesh point as this frame sees it. Faces drawn one after another in one
// material share its vertex in the depth passes; another material starts a new one.
type projectedVolumePoint struct {
	screenX, screenY float64
	z, w             float64 // camera depth in model units, perspective divisor
	u, v             float32
	interval         float32 // place inside the material interval of custom.w
	visible          bool
	shared           bool // sharedVertex and sharedMaterial are set
	sharedVertex     uint16
	sharedMaterial   int
}

// Rows of a rigid model-to-camera transform. UV reflection is independent of
// geometry reflection: metal and directional spell materials use different UVs.
type volumeTransform struct {
	rotation volumeRotation
	uvY      float64
	depth    bool // Detailed equipment resolves true per-pixel depth.
}
type volumeRotation [3][3]float64

// normal turns a model-space normal to the camera, as a vertex carries it.
func (m *volumeRotation) normal(n *[3]float64) (x, y, z float32) {
	return float32(m[0][0]*n[0] + m[0][1]*n[1] + m[0][2]*n[2]),
		float32(m[1][0]*n[0] + m[1][1]*n[1] + m[1][2]*n[2]),
		float32(m[2][0]*n[0] + m[2][1]*n[1] + m[2][2]*n[2])
}

type volumeFaceOrder struct {
	depth float64
	index int
}

// Camera-local solids share perspective, face culling, ordering and submission.
// The projected local origin stays fixed at (x,y), so its authored tip path is
// also the exact ribbon/contact path. No combat position is changed here. A
// depth-resolved solid also leaves its shared vertices in rangedDepthVerts and
// rangedDepthIdx.
func (r *Renderer) prepareCameraVolume(view image.Rectangle, x, y, size, alpha float64, transform volumeTransform, mesh *volumeMesh, tint [3]int, materialBase int, equipment bool) ([]ebiten.Vertex, []uint16, image.Rectangle) {
	halfW, halfH, focal := r.cameraVolumeProjection(view, equipment)

	rotation, scale := &transform.rotation, size/focal
	points := r.litVolumePoints[:0]
	for i := range mesh.points {
		p := &mesh.points[i]
		u, v := p[0], p[1]
		if mesh.uv != nil {
			u, v = mesh.uv[i][0], mesh.uv[i][1]
		}
		px := rotation[0][0]*p[0] + rotation[0][1]*p[1] + rotation[0][2]*p[2]
		py := rotation[1][0]*p[0] + rotation[1][1]*p[1] + rotation[1][2]*p[2]
		pz := rotation[2][0]*p[0] + rotation[2][1]*p[1] + rotation[2][2]*p[2]
		w := 1 + pz*scale
		points = append(points, projectedVolumePoint{
			screenX: halfW + (x-halfW+px*size)/w, screenY: halfH + (y-halfH+py*size)/w,
			z: pz, w: w, u: float32(u), v: float32(v * transform.uvY), interval: .25,
		})
	}
	// The eye in model space culls a face with its authored normal and any of
	// its points, so hidden faces are never turned to the camera.
	anchorX, anchorY := (x-halfW)/focal, (y-halfH)/focal
	var eye [3]float64
	for k := range eye {
		eye[k] = rotation[0][k]*anchorX + rotation[1][k]*anchorY + rotation[2][k]
	}
	order := r.litVolumeOrder[:0]
	for i := range mesh.faces {
		f := &mesh.faces[i]
		n, p := &f.normal, &mesh.points[f.vertices[0]]
		if n[0]*(eye[0]+p[0]*scale)+n[1]*(eye[1]+p[1]*scale)+n[2]*(eye[2]+p[2]*scale) >= 0 {
			continue
		}
		a, b, c := &points[f.vertices[0]], &points[f.vertices[1]], &points[f.vertices[2]]
		if min(a.w, b.w, c.w) <= .02 {
			continue
		}
		a.visible, b.visible, c.visible = true, true, true
		order = append(order, volumeFaceOrder{depth: (a.z + b.z + c.z) / 3, index: i})
	}

	// Per-pixel depth needs no CPU face sort. Simple melee solids keep their
	// existing centroid order.
	if !transform.depth {
		slices.SortFunc(order, func(a, b volumeFaceOrder) int {
			if a.depth > b.depth {
				return -1
			}
			if a.depth < b.depth {
				return 1
			}
			return 0
		})
	}

	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	near, far := math.Inf(-1), math.Inf(1)
	// Bounds visit each visible vertex once, not once for every incident face.
	for i := range points {
		p := &points[i]
		if !p.visible {
			continue
		}
		minX, maxX = min(minX, p.screenX), max(maxX, p.screenX)
		minY, maxY = min(minY, p.screenY), max(maxY, p.screenY)
		near, far = max(near, 1/p.w), min(far, 1/p.w)
	}
	if transform.depth {
		// Reciprocal depth is affine after perspective projection. Keep it
		// inside the material interval, away from floor boundaries.
		span := max(near-far, 1e-8)
		for i := range points {
			if p := &points[i]; p.visible {
				p.interval = .125 + .75*float32((near-1/p.w)/span)
			}
		}
	}

	verts, indices := r.standeeVerts[:0], r.standeeIdx[:0]
	depthVerts, depthIndices := r.rangedDepthVerts[:0], r.rangedDepthIdx[:0]
	faceAlpha := alpha
	if equipment {
		faceAlpha = 1
	}
	// Content tests keep every shipped model inside the index range. An
	// oversized mesh drops faces (the farthest when sorted) rather than
	// wrapping indices.
	order = order[max(0, len(order)-maxVolumeMeshFaces):]
	for _, entry := range order {
		f := &mesh.faces[entry.index]
		// custom.w carries the material id; volume_vertex.kageinc reads it.
		material := materialBase + f.material
		face := weaponMaterialVertex(0, 0, 0, 0, [3]int{f.rgb[0] * tint[0] / 255, f.rgb[1] * tint[1] / 255, f.rgb[2] * tint[2] / 255}, faceAlpha)
		face.Custom0, face.Custom1, face.Custom2 = rotation.normal(&f.normal)
		base := uint16(len(verts))
		for corner, vertex := range f.vertices {
			p := &points[vertex]
			v := face
			v.DstX, v.DstY, v.SrcX, v.SrcY = float32(p.screenX), float32(p.screenY), p.u, p.v
			v.Custom3 = float32(material) + p.interval
			if s := f.surface; s != nil {
				v.Custom0, v.Custom1, v.Custom2 = rotation.normal(&s.normals[corner])
				v.SrcX, v.SrcY = float32(s.uv[corner][0]), float32(s.uv[corner][1]*transform.uvY)
			}
			verts = append(verts, v)
			if !transform.depth {
				continue
			}
			if !p.shared || p.sharedMaterial != material {
				p.shared, p.sharedMaterial, p.sharedVertex = true, material, uint16(len(depthVerts))
				depthVerts = append(depthVerts, v)
			}
			depthIndices = append(depthIndices, p.sharedVertex)
		}
		indices = append(indices, base, base+1, base+2)
	}
	r.standeeVerts, r.standeeIdx = verts[:0], indices[:0]
	r.rangedDepthVerts, r.rangedDepthIdx = depthVerts, depthIndices
	r.litVolumeOrder, r.litVolumePoints = order[:0], points[:0]
	if len(indices) == 0 {
		return verts, indices, image.Rectangle{}
	}
	bounds := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX)), int(math.Ceil(maxY))).Inset(-1).Intersect(view)
	return verts, indices, bounds
}

// cameraVolumeProjection is the perspective a camera-local solid uses in a
// view: its projection centre and focal length.
func (r *Renderer) cameraVolumeProjection(view image.Rectangle, equipment bool) (cx, cy, focal float64) {
	cx, cy = float64(view.Dx())*.5, float64(view.Dy())*.5
	focal = cx
	if r.game != nil && r.game.camera != nil {
		focal = r.game.viewFocal()
		cy = r.game.viewHorizon()
		if equipment && r.game.combatPreferences.WideView {
			// Equipment lives in a stable camera-local frame. The world's HUD
			// clearance changes with UI scale; it must not rescale held weapons.
			v := r.game.config.Graphics.View
			viewport := float64(view.Dy()) * v.WideWeaponViewportRatio
			focal, cy = viewport*v.WideFocalRatio, viewport*v.WideHorizonRatio
		}
	}
	return cx + float64(view.Min.X), cy + float64(view.Min.Y), focal
}

// Supersample opaque equipment and fade the resolved solid once. The same
// pass handles edge coverage and opacity, without transparent inner surfaces.
const volumeSampleScale = 2

func (r *Renderer) drawCameraVolume(dst *ebiten.Image, x, y, size, alpha float64, transform volumeTransform, shader *ebiten.Shader, opts *ebiten.DrawTrianglesShaderOptions, mesh *volumeMesh, tint [3]int, materialBase int, equipment bool) {
	verts, indices, bounds := r.prepareCameraVolume(dst.Bounds(), x, y, size, alpha, transform, mesh, tint, materialBase, equipment)
	if len(indices) == 0 || bounds.Empty() {
		return
	}
	opts.Blend = ebiten.BlendSourceOver
	if !equipment {
		if r.flash.depth > 0 {
			r.drawFlashFaces(dst, verts, shader, opts)
			return
		}
		worldDrawTrianglesShader(dst, verts, indices, shader, opts)
		return
	}
	layer := r.beginEquipmentLayer(dst.Bounds().Size(), bounds, verts)
	o := worldShaderOptions(nil, opts)
	layer.DrawTrianglesShader(verts, indices, shader, &o)
	r.compositeEquipment(dst, layer, bounds, alpha)
}

// Camera-local equipment resolves once into a supersampled layer, preserving
// edges and applying its fade after opaque faces; World Panini does not change
// it. beginEquipmentLayer readies that layer for a body projected into bounds
// of a view of the given size and moves the vertices into layer space.
func (r *Renderer) beginEquipmentLayer(view image.Point, bounds image.Rectangle, verts []ebiten.Vertex) *ebiten.Image {
	r.resizeVolumeLayer(view)
	layer := r.ensureVolumeLayer(bounds.Size())
	r.fillEquipmentRect(layer, bounds, ebiten.BlendClear)
	moveToEquipmentLayer(verts, bounds)
	return layer
}

func moveToEquipmentLayer(verts []ebiten.Vertex, bounds image.Rectangle) {
	for i := range verts {
		verts[i].DstX = (verts[i].DstX - float32(bounds.Min.X)) * volumeSampleScale
		verts[i].DstY = (verts[i].DstY - float32(bounds.Min.Y)) * volumeSampleScale
	}
}

// fillEquipmentRect fills only the sampled rectangle of a layer: one reused
// allocation, no per-frame SubImages. Padding keeps the linear resolve off
// stale pixels.
func (r *Renderer) fillEquipmentRect(layer *ebiten.Image, bounds image.Rectangle, blend ebiten.Blend) {
	r.volumeClearOpts.GeoM.Reset()
	r.volumeClearOpts.GeoM.Scale(float64(bounds.Dx()*volumeSampleScale), float64(bounds.Dy()*volumeSampleScale))
	r.volumeClearOpts.Blend = blend
	layer.DrawImage(r.whiteImg, &r.volumeClearOpts)
}

// compositeEquipment draws the resolved layer back over bounds, fading the
// solid once.
func (r *Renderer) compositeEquipment(dst, layer *ebiten.Image, bounds image.Rectangle, alpha float64) {
	w, h := float64(bounds.Dx()*volumeSampleScale), float64(bounds.Dy()*volumeSampleScale)
	for i, p := range [4][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		r.volumeQuad[i] = ebiten.Vertex{DstX: float32(float64(bounds.Min.X) + p[0]*float64(bounds.Dx())), DstY: float32(float64(bounds.Min.Y) + p[1]*float64(bounds.Dy())), SrcX: float32(p[0] * w), SrcY: float32(p[1] * h), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: float32(alpha)}
	}
	r.volumeCompositeOpts.Filter = ebiten.FilterLinear
	r.volumeCompositeOpts.DisableMipmaps = true
	dst.DrawTriangles(r.volumeQuad[:], quadIndices, layer, &r.volumeCompositeOpts)
}

// Capacity follows the largest observed body footprint in viewport-height
// units. Resizing both grows and shrinks the allocation, without changing model
// scale or sample density. A quarter viewport height is only the initial cache
// reserve: larger bodies grow it from their actual projected bounds.
func (r *Renderer) resizeVolumeLayer(view image.Point) {
	if view == r.volumeLayerView && r.litVolumeLayer != nil {
		return
	}
	r.volumeLayerView = view
	if r.volumeLayerExtent == [2]float64{} {
		r.volumeLayerExtent = [2]float64{.25, .25}
	}
	size := image.Pt(
		min(view.X, int(math.Ceil(r.volumeLayerExtent[0]*float64(view.Y)))),
		min(view.Y, int(math.Ceil(r.volumeLayerExtent[1]*float64(view.Y)))),
	)
	r.allocateVolumeLayer(r.volumeLayerCapacity(size))
}

// Round capacity, not vertices or UVs. Small pose changes reuse the same target.
func (r *Renderer) volumeLayerCapacity(size image.Point) image.Point {
	const bucket = 64
	return image.Pt(
		min(r.volumeLayerView.X, (size.X+bucket-1)/bucket*bucket)*volumeSampleScale,
		min(r.volumeLayerView.Y, (size.Y+bucket-1)/bucket*bucket)*volumeSampleScale,
	)
}

func (r *Renderer) ensureVolumeLayer(size image.Point) *ebiten.Image {
	r.volumeLayerExtent[0] = max(r.volumeLayerExtent[0], float64(size.X)/float64(r.volumeLayerView.Y))
	r.volumeLayerExtent[1] = max(r.volumeLayerExtent[1], float64(size.Y)/float64(r.volumeLayerView.Y))
	capacity := r.volumeLayerCapacity(size)
	if r.litVolumeLayer != nil {
		old := r.litVolumeLayer.Bounds().Size()
		capacity.X, capacity.Y = max(capacity.X, old.X), max(capacity.Y, old.Y)
	}
	r.allocateVolumeLayer(capacity)
	return r.litVolumeLayer
}

// releaseEquipmentLayers frees the equipment resolve targets: the shared
// supersampled layer and the two ranged depth reductions.
func (r *Renderer) releaseEquipmentLayers() {
	if r.litVolumeLayer != nil {
		r.litVolumeLayer.Deallocate()
		r.litVolumeLayer = nil
	}
	for i, layer := range r.rangedDepthLayers {
		if layer != nil {
			layer.Deallocate()
			r.rangedDepthLayers[i] = nil
		}
	}
}

func (r *Renderer) allocateVolumeLayer(size image.Point) {
	if r.litVolumeLayer != nil && r.litVolumeLayer.Bounds().Size() == size {
		return
	}
	if r.litVolumeLayer != nil {
		r.litVolumeLayer.Deallocate()
	}
	// This target alternates between writes and reads. Keep dedicated backing
	// instead of migrating it between Ebitengine's destination/source atlases.
	r.litVolumeLayer = ebiten.NewImageWithOptions(image.Rectangle{Max: size}, &ebiten.NewImageOptions{Unmanaged: true})
	// Warm the allocation and render-target pipeline before the first swing.
	var quad [4]ebiten.Vertex
	for i, p := range [4][2]float32{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		quad[i] = ebiten.Vertex{DstX: p[0], DstY: p[1], Custom2: -1, Custom3: .25}
	}
	r.litVolumeLayer.DrawTrianglesShader(quad[:], quadIndices, shaderProgram("weapon_body.kage"), nil)
	if r.whiteImg == nil {
		r.whiteImg = ebiten.NewImage(1, 1)
		r.whiteImg.Fill(color.White)
	}
}

// Six inset faces, twelve bevel strips and eight corner triangles. The
// same topology is used for each joint; only its proportions and pose differ.
func beveledBoxFaces(center, half [3]float64, bevel, roll float64, face func([3]float64, [3]float64, [3]float64, [3]float64)) {
	transform := func(p [3]float64) [3]float64 {
		return [3]float64{center[0] + p[0], center[1] + p[1]*math.Cos(roll) - p[2]*math.Sin(roll), center[2] + p[1]*math.Sin(roll) + p[2]*math.Cos(roll)}
	}
	emit := func(a, b, c [3]float64) { face(transform(a), transform(b), transform(c), center) }
	for axis := 0; axis < 3; axis++ {
		u, v := (axis+1)%3, (axis+2)%3
		for side := -1; side <= 1; side += 2 {
			var pts [4][3]float64
			for k, p := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
				pts[k][axis] = float64(side) * half[axis]
				pts[k][u], pts[k][v] = p[0]*(half[u]-bevel), p[1]*(half[v]-bevel)
			}
			emit(pts[0], pts[1], pts[2])
			emit(pts[0], pts[2], pts[3])
		}
	}
	// Bevel strips join the inset faces. Corner gaps close with triangles.
	for edge := 0; edge < 3; edge++ {
		u, v := (edge+1)%3, (edge+2)%3
		for su := -1; su <= 1; su += 2 {
			for sv := -1; sv <= 1; sv += 2 {
				var q [4][3]float64
				for i := range q {
					se := 1.0
					if i == 0 || i == 3 {
						se = -1
					}
					q[i][edge] = se * (half[edge] - bevel)
					if i < 2 {
						q[i][u] = float64(su) * half[u]
						q[i][v] = float64(sv) * (half[v] - bevel)
					} else {
						q[i][u] = float64(su) * (half[u] - bevel)
						q[i][v] = float64(sv) * half[v]
					}
				}
				emit(q[0], q[1], q[2])
				emit(q[0], q[2], q[3])
			}
		}
	}
	for sx := -1; sx <= 1; sx += 2 {
		for sy := -1; sy <= 1; sy += 2 {
			for sz := -1; sz <= 1; sz += 2 {
				var q [3][3]float64
				signs := [3]float64{float64(sx), float64(sy), float64(sz)}
				for i := range q {
					for j := 0; j < 3; j++ {
						h := half[j] - bevel
						if i == j {
							h = half[j]
						}
						q[i][j] = signs[j] * h
					}
				}
				emit(q[0], q[1], q[2])
			}
		}
	}
}
