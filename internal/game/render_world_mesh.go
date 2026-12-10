package game

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// World geometry lives in tile units: X/Y follow the map and Z rises from the
// floor. Individual faces join the scene painter, so actors and foliage retain
// their silhouettes. The material clips each fragment against the wall depth.
type worldModelPoint struct{ x, y, z float64 }
type worldMeshFace struct {
	vertices [3]ebiten.Vertex
	depth    float64
}
type worldMeshRenderer struct {
	shader   *ebiten.Shader
	opts     ebiten.DrawTrianglesShaderOptions
	clock    [1]float32
	viewport [3]float32
	forward  [3]float32
	walls    *ebiten.Image
	pixels   []byte
	faces    []worldMeshFace
	order    []int
	nextFace int
	vertices []ebiten.Vertex
	indices  []uint16
	warmed   bool
	models   map[string]trapCachedModel
	builder  worldModelBuilder
	// props holds each prop model's face range this frame; hover is the
	// hovered one's (hoverProp). Each rim column paints where the face giving
	// it its depth paints: painted is the painter depth of the last of the
	// prop's faces drawn, rimmed how far the rim has followed them.
	props []propFaceRange
	hover struct {
		first, last     int
		painted, rimmed float64
		pending         bool
	}
}

// propFaceRange is a prop model's faces [first, last) in worldMeshRenderer.faces.
type propFaceRange struct {
	npc         *character.NPC
	first, last int
}

// hoverProp arms the rim of npc's prop model, if it drew one this frame.
func (m *worldMeshRenderer) hoverProp(npc *character.NPC) {
	m.hover.first, m.hover.last, m.hover.rimmed, m.hover.pending = 0, 0, math.Inf(1), false
	for _, p := range m.props {
		if npc != nil && p.npc == npc {
			m.hover.first, m.hover.last = p.first, p.last
			return
		}
	}
}

type trapBurst struct {
	key, mapKey string
	tx, ty      int
	born        int64
}

// World mesh materials: world_material.kage branches on them by name and
// TestShaderConstantsMatchGo keeps its const block equal.
const (
	worldIron  = iota // metal; iron, brass and steel shade alike (scratched,
	worldBrass        // specular) and differ only in their authored colour
	worldSteel
	worldGlass      // transparent cyan glass
	worldSand       // flowing hourglass sand and lit seams
	worldGlow       // slowly shimmering glow
	worldEmber      // coal bed
	worldPlume      // world-oriented flame plume planes
	worldWood       // grain, knots and plank joints
	worldStone      // stone grain
	worldFlame      // the camp flame volume
	worldPlaster    // dry plaster infill
	worldWindow     // warm light behind window leadwork
	worldGlacier    // dense blue ice
	worldFrost      // frost crystallizing across a tile
	worldSunPyre    // Destroy Undead's solar lightning
	worldTorchFlame // the camp flame volume with a torch's teardrop profile
	worldPaper      // lantern paper lit from inside
	worldPlanks
	worldCrateStrap
	worldTimber
	worldAshlar
	worldSlate
	worldCrateBrace
)

// worldTwoSided reports the materials drawn from both sides; every other
// material culls its back faces.
func worldTwoSided(material int) bool {
	switch material {
	case worldGlass, worldSand, worldGlow, worldEmber, worldPlume:
		return true
	}
	return false
}

// worldFaceUV reports the materials whose shader reads the face coordinates
// the model authors (surfaceQuad); every other material gets planar ones.
func worldFaceUV(material int) bool {
	switch material {
	case worldPlanks, worldCrateStrap, worldTimber, worldSlate, worldWindow, worldCrateBrace:
		return true
	}
	return false
}

const trapBurstSeconds = .85

func (g *MMGame) startTrapBurst(t PlacedTrap) {
	g.trapBursts = append(g.trapBursts, trapBurst{key: t.Key, mapKey: t.MapKey, tx: t.TileX, ty: t.TileY, born: g.frameCount})
}

var trapModels = map[string]func(*worldModelBuilder){
	"cleave_blades": (*worldModelBuilder).cleave,
	"bear_jaws":     (*worldModelBuilder).bear,
	"stasis_rings":  (*worldModelBuilder).stasis,
	"blast_coals":   (*worldModelBuilder).blast,
}

func validateTrapFxStyles() {
	if config.GlobalTrapConfig == nil {
		return
	}
	for key, def := range config.GlobalTrapConfig.Traps {
		if trapModels[def.ArmedFx] == nil {
			panic(fmt.Sprintf("trap %q: unknown armed_fx %q", key, def.ArmedFx))
		}
	}
}

func (r *Renderer) ensureWorldMaterial() error {
	m := &r.worldMesh
	if m.shader != nil {
		return nil
	}
	if err := compileShader(&m.shader, "world_material.kage"); err != nil {
		return err
	}
	m.opts.Blend = ebiten.BlendSourceOver
	m.opts.Uniforms = map[string]any{"Time": m.clock[:], "Viewport": m.viewport[:], "CameraForward": m.forward[:]}
	return nil
}

func (r *Renderer) prepareWorldMaterial() {
	m := &r.worldMesh
	w, h := r.game.worldWidth(), r.game.worldHeight()
	if m.walls == nil || m.walls.Bounds().Dx() != w {
		if m.walls != nil {
			m.walls.Deallocate()
		}
		m.walls = ebiten.NewImage(w, 2)
		m.pixels = make([]byte, 8*w)
	}
	scale := math.Max(r.game.camera.ViewDist, 64) * 2
	m.clock[0] = float32(r.game.worldSeconds())
	m.forward = [3]float32{float32(math.Cos(r.game.camera.Angle)), float32(math.Sin(r.game.camera.Angle)), float32(r.game.config.GetTileSize())}
	m.viewport = [3]float32{float32(w), float32(h), float32(scale)}
	for x := 0; x < w; x++ {
		d := scale
		if x < len(r.game.depthBuffer) {
			d = r.game.depthBuffer[x]
		}
		code := uint16(math.Round(math.Min(1, math.Max(0, d/scale)) * 65535))
		top := 0.0
		if x < len(r.game.wallTopBuffer) {
			top = r.game.wallTopBuffer[x]
		}
		m.pixels[x*4], m.pixels[x*4+1] = byte(code>>8), byte(code)
		m.pixels[x*4+2], m.pixels[x*4+3] = 0, 255
		// Keep both depth and wall top at 16-bit precision in opaque texels.
		// Encoding top in alpha would corrupt RGB through premultiplication.
		topCode := uint16(math.Round(math.Max(0, math.Min(1, top/float64(h))) * 65535))
		i := (w + x) * 4
		m.pixels[i], m.pixels[i+1], m.pixels[i+2], m.pixels[i+3] = byte(topCode>>8), byte(topCode), 0, 255
	}
	m.walls.WritePixels(m.pixels)
	m.opts.Images[0] = m.walls
	m.opts.Images[1] = r.ensureFireNoise()
}

func (r *Renderer) drawWorldMaterialWarm(dst *ebiten.Image) {
	m := &r.worldMesh
	if m.warmed || r.ensureWorldMaterial() != nil {
		return
	}
	// Pipeline warmup must also work before a world or camera is available.
	if m.walls == nil {
		m.walls = ebiten.NewImage(1, 2)
		m.pixels = []byte{255, 255, 0, 255, 0, 0, 0, 255}
		m.walls.WritePixels(m.pixels)
	}
	m.viewport = [3]float32{1, 1, 1}
	m.opts.Images[0] = m.walls
	m.opts.Images[1] = r.ensureFireNoise()
	v := [3]ebiten.Vertex{{DstX: 0, DstY: 0, Custom2: 1}, {DstX: 1, DstY: 0, Custom2: 1}, {DstX: 0, DstY: 1, Custom2: 1}}
	worldDrawTrianglesShader(dst, v[:], weaponTriangleIndices, m.shader, &m.opts)
	m.warmed = true
}

func (r *Renderer) collectTrapModels() {
	m := &r.worldMesh
	g := r.game
	if g.world == nil || len(g.traps)+len(g.trapBursts) == 0 {
		return
	}
	ts := float64(g.config.GetTileSize())
	collect := func(key, mapKey string, tx, ty int, progress float64) {
		if !mapKeyOnCurrentWorld(mapKey) {
			return
		}
		def, ok := config.GetTrapDefinition(key)
		if !ok {
			return
		}
		draw := trapModels[def.ArmedFx]
		if draw == nil {
			return
		}
		x, y := (float64(tx)+.5)*ts, (float64(ty)+.5)*ts
		if math.Hypot(x-g.camera.X, y-g.camera.Y) > g.camera.ViewDist+2*ts {
			return
		}
		b := &m.builder
		*b = worldModelBuilder{r: r, x: x, y: y, ts: ts, progress: progress, alpha: 1, accent: def.BorderColor, triangles: b.triangles[:0]}
		// Reuse the common projection rule, then apply its affine basis to the
		// mesh. Camera trigonometry runs once per model, not for every vertex.
		ox, oz, ok := g.renderHelper.cameraSpaceXY(x, y)
		if !ok {
			return
		}
		xx, xz, _ := g.renderHelper.cameraSpaceXY(x+ts, y)
		yx, yz, _ := g.renderHelper.cameraSpaceXY(x, y+ts)
		b.origin, b.axisX, b.axisY = [2]float64{ox, oz}, [2]float64{xx - ox, xz - oz}, [2]float64{yx - ox, yz - oz}
		if progress >= 0 {
			b.alpha = math.Min(1, (1-progress)*4)
		}
		var triangles []worldModelTriangle
		if progress < 0 {
			if m.models == nil {
				m.models = make(map[string]trapCachedModel, len(trapModels))
			}
			cached, ready := m.models[def.ArmedFx]
			if !ready || cached.accent != def.BorderColor {
				draw(b)
				cached = trapCachedModel{accent: def.BorderColor, triangles: append(cached.triangles[:0], b.triangles...)}
				m.models[def.ArmedFx] = cached
			}
			triangles = cached.triangles
		} else {
			// Activation really deforms the model; reuse one scratch buffer.
			draw(b)
			triangles = b.triangles
		}
		for i := range triangles {
			b.projectTriangle(&triangles[i])
		}
	}
	for _, t := range g.traps {
		collect(t.Key, t.MapKey, t.TileX, t.TileY, -1)
	}
	for _, t := range g.trapBursts {
		p := float64(g.frameCount-t.born) / float64(g.config.GetTPS()) / trapBurstSeconds
		if p >= 0 && p < 1 {
			collect(t.key, t.mapKey, t.tx, t.ty, p)
		}
	}
}

func (r *Renderer) collectWorldModels() {
	m := &r.worldMesh
	m.faces = m.faces[:0]
	m.order, m.nextFace = m.order[:0], 0
	m.props, m.hover.first, m.hover.last, m.hover.pending = m.props[:0], 0, 0, false
	r.collectTrapModels()
	r.collectPropModels()
	r.collectWallTorchModels()
	r.collectGlacierModels()
	r.collectSunPyres()
	r.collectSolarFlares()
	if len(m.faces) > 0 {
		r.prepareWorldMaterial()
	}
	for i := range m.faces {
		m.order = append(m.order, i)
	}
	// Sort small indices instead of thousands of full scene sprite records.
	// Equal-depth faces retain their authored order deterministically.
	slices.SortFunc(m.order, func(a, b int) int {
		if c := comparePaintDepth(m.faces[a].depth, m.faces[b].depth); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
}

// Merge the face stream with the sprite painter, flushing only at an actual
// scenery/actor boundary. Transparent openings retain the correct background.
// A face level with the sprite in depth paints first.
func (r *Renderer) drawWorldFacesBefore(dst *ebiten.Image, depth float64) {
	m := &r.worldMesh
	if m.nextFace >= len(m.order) || comparePaintDepth(m.faces[m.order[m.nextFace]].depth, depth) > 0 {
		return
	}
	r.flushAuraCurtains(dst)
	for m.nextFace < len(m.order) && comparePaintDepth(m.faces[m.order[m.nextFace]].depth, depth) <= 0 {
		if len(m.vertices) > 60000 {
			r.flushWorldFaces(dst)
		}
		i := m.order[m.nextFace]
		own := i >= m.hover.first && i < m.hover.last
		if !own {
			r.drawPropModelHoverHalo(dst)
		}
		r.appendWorldFace(i)
		m.nextFace++
		if own {
			m.hover.painted, m.hover.pending = m.faces[i].depth, true
		}
	}
	r.drawPropModelHoverHalo(dst)
	r.flushWorldFaces(dst)
}

// drawPropModelHoverHalo rims the hovered prop model's columns whose faces
// are painted, before anything nearer paints: a sprite or another model
// between its faces covers the far faces' rim and not the near ones'. Its own
// faces never cover the rim, which lies outside them.
func (r *Renderer) drawPropModelHoverHalo(dst *ebiten.Image) {
	m := &r.worldMesh
	if !m.hover.pending {
		return
	}
	r.flushWorldFaces(dst)
	cols := hoverHaloColumns{banded: true, after: m.hover.rimmed, upTo: m.hover.painted}
	m.hover.rimmed, m.hover.pending = m.hover.painted, false
	faces := m.faces[m.hover.first:m.hover.last]
	flat := hoverHaloFlat{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1), depth: math.Inf(1), faces: faces}
	for _, f := range faces {
		flat.depth = math.Min(flat.depth, f.depth)
		for _, v := range f.vertices {
			x, y := float64(v.DstX), float64(v.DstY)
			flat.left, flat.right = math.Min(flat.left, x), math.Max(flat.right, x)
			flat.top, flat.bottom = math.Min(flat.top, y), math.Max(flat.bottom, y)
		}
	}
	r.drawHoverHalo(dst, r.game.config.Graphics.NPC.HoverHalo, r.hover.npc, &flat, cols, func(mask *ebiten.Image) {
		for i := m.hover.first; i < m.hover.last; i++ {
			r.appendWorldFace(i)
		}
		r.flushWorldFaces(mask)
	})
}

// Adjacent faces share one material submission without changing painter order.
func (r *Renderer) appendWorldFace(index int) {
	m := &r.worldMesh
	base := uint16(len(m.vertices))
	m.vertices = append(m.vertices, m.faces[index].vertices[:]...)
	m.indices = append(m.indices, base, base+1, base+2)
}
func (r *Renderer) flushWorldFaces(dst *ebiten.Image) {
	m := &r.worldMesh
	if len(m.indices) == 0 {
		return
	}
	if r.ensureWorldMaterial() == nil {
		worldDrawTrianglesShader(dst, m.vertices, m.indices, m.shader, &m.opts)
	}
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
}

// Static armed models cache tile-space topology, normals and material UVs.
// Only camera-dependent projection, visibility and lighting run every frame.
type worldModelTriangle struct {
	points         [3]worldModelPoint
	normal, center worldModelPoint
	uv             [3][2]float64
	rgb            [3]int
	material       int
	alpha          float64
}
type trapCachedModel struct {
	accent    [3]int
	triangles []worldModelTriangle
}
type worldModelBuilder struct {
	triangles                     []worldModelTriangle
	origin, axisX, axisY          [2]float64
	r                             *Renderer
	x, y, ts, progress, alpha     float64
	accent                        [3]int
	fireScale, fireSeed, fireBase float64
}

type worldClipPoint struct{ x, z, height, u, v float64 }

func (b *worldModelBuilder) triangle(a, c, d worldModelPoint, rgb [3]int, material int, alpha float64) {
	ux, uy, uz := c.x-a.x, c.y-a.y, c.z-a.z
	vx, vy, vz := d.x-a.x, d.y-a.y, d.z-a.z
	nx, ny, nz := uy*vz-uz*vy, uz*vx-ux*vz, ux*vy-uy*vx
	length := math.Sqrt(nx*nx + ny*ny + nz*nz)
	if length < 1e-10 {
		return
	}
	nx, ny, nz = nx/length, ny/length, nz/length
	flameWidth, flameBottom, flameHeight := 0.0, 0.0, 0.0
	if material == worldPlume {
		flameBottom = math.Min(a.z, math.Min(c.z, d.z))
		flameHeight = math.Max(a.z, math.Max(c.z, d.z)) - flameBottom
		for _, p := range [3]worldModelPoint{a, c, d} {
			flameWidth = math.Max(flameWidth, math.Abs(-ny*p.x+nx*p.y))
		}
	}
	face := worldModelTriangle{points: [3]worldModelPoint{a, c, d}, normal: worldModelPoint{nx, ny, nz}, center: worldModelPoint{(a.x + c.x + d.x) / 3, (a.y + c.y + d.y) / 3, (a.z + c.z + d.z) / 3}, rgb: rgb, material: material, alpha: alpha}
	for i, p := range face.points {
		u, v := p.x, p.y
		if math.Abs(nz) < .6 {
			if math.Abs(nx) > math.Abs(ny) {
				u, v = p.y, p.z
			} else {
				u, v = p.x, p.z
			}
		}
		if material == worldPlume {
			u, v = (-ny*p.x+nx*p.y)/flameWidth*.5, (p.z-flameBottom)/flameHeight
		}
		face.uv[i] = [2]float64{u, v}
	}
	b.triangles = append(b.triangles, face)
}

func (b *worldModelBuilder) projectTriangle(face *worldModelTriangle) {
	nx, ny, nz := face.normal.x, face.normal.y, face.normal.z
	mx, my, mz := face.center.x, face.center.y, face.center.z
	cam := b.r.game.camera
	ex, ey, ez := (cam.X-b.x)/b.ts-mx, (cam.Y-b.y)/b.ts-my, .5-mz
	facing := nx*ex + ny*ey + nz*ez
	if facing < 0 && !worldTwoSided(face.material) {
		return
	}
	if facing < 0 {
		nx, ny, nz = -nx, -ny, -nz
	}
	shade := .3 + .7*math.Max(0, nx*(-.35)+ny*(-.45)+nz*.82)
	eyeLength := math.Max(1e-6, math.Sqrt(ex*ex+ey*ey+ez*ez))
	spec := math.Pow(math.Max(0, (nx*(-.35+ex/eyeLength)+ny*(-.45+ey/eyeLength)+nz*(.82+ez/eyeLength))*.5), 12)
	var source [4]worldClipPoint
	for i, p := range face.points {
		xx := b.origin[0] + p.x*b.axisX[0] + p.y*b.axisY[0]
		zz := b.origin[1] + p.x*b.axisX[1] + p.y*b.axisY[1]
		source[i] = worldClipPoint{xx, zz, p.z * b.ts, face.uv[i][0], face.uv[i][1]}
	}
	// Clip triangles that cross the camera plane, retaining their full tile pose.
	var clipped [4]worldClipPoint
	n := 0
	for i := 0; i < 3; i++ {
		p, q := source[i], source[(i+1)%3]
		inside, next := p.z >= 1, q.z >= 1
		if inside {
			clipped[n] = p
			n++
		}
		if inside != next {
			t := (1 - p.z) / (q.z - p.z)
			clipped[n] = worldClipPoint{p.x + (q.x-p.x)*t, 1, p.height + (q.height-p.height)*t, p.u + (q.u-p.u)*t, p.v + (q.v-p.v)*t}
			n++
		}
	}
	w, h := float64(b.r.game.worldWidth()), b.r.game.viewFocal()
	for k := 1; k+1 < n; k++ {
		f := worldMeshFace{}
		for j, p := range [3]worldClipPoint{clipped[0], clipped[k], clipped[k+1]} {
			q := 1 / p.z
			sx, sy := w*.5*(1+p.x*q), b.r.game.viewHorizon()+h*(.5*b.ts-p.height)*q
			// Pixel-unit shaders add the source atlas origin. Keep coordinates
			// large enough to retain precision before the shader subtracts it.
			vertex := weaponMaterialVertex(sx, sy, p.u*q*1024, p.v*q*1024, face.rgb, face.alpha*b.alpha)
			vertex.Custom0, vertex.Custom1, vertex.Custom2, vertex.Custom3 = float32(shade), float32(spec), float32(q), float32(face.material)+.25
			if face.material == worldSunPyre {
				vertex.Custom0 = float32(b.progress)
			}
			if face.material == worldPaper {
				vertex.Custom0 = float32(math.Max(0, facing/eyeLength)) // how squarely the paper faces the eye
			}
			if face.material == worldFlame || face.material == worldTorchFlame {
				vertex.Custom0 = float32((p.height/b.ts - b.fireBase) * q)
				vertex.Custom1 = float32(face.alpha)
				vertex.Custom3 = float32(face.material) + .125 + float32(b.fireSeed)*.75
				vertex.ColorR = float32((cam.X - b.x) / b.ts)
				vertex.ColorG = float32((cam.Y - b.y) / b.ts)
				vertex.ColorB = float32(.5 - b.fireBase)
				vertex.ColorA = float32(b.fireScale)
			}
			f.vertices[j] = vertex
			f.depth += p.z / 3
		}
		v := f.vertices
		if math.Max(float64(v[0].DstX), math.Max(float64(v[1].DstX), float64(v[2].DstX))) < 0 || math.Min(float64(v[0].DstX), math.Min(float64(v[1].DstX), float64(v[2].DstX))) > w {
			continue
		}
		if math.Max(float64(v[0].DstY), math.Max(float64(v[1].DstY), float64(v[2].DstY))) < 0 || math.Min(float64(v[0].DstY), math.Min(float64(v[1].DstY), float64(v[2].DstY))) > float64(b.r.game.worldHeight()) {
			continue
		}
		b.r.worldMesh.faces = append(b.r.worldMesh.faces, f)
	}
}
func (b *worldModelBuilder) quad(a, c, d, e worldModelPoint, rgb [3]int, mat int, alpha float64) {
	b.triangle(a, c, d, rgb, mat, alpha)
	b.triangle(a, d, e, rgb, mat, alpha)
}
