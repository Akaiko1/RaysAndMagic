package game

import (
	"image"
	"maps"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/character"
)

// gateSamples is how many samples of a building lie on a pixel, each way.
const gateSamples = 2

// In tiles.
const (
	gateNear  = .02  // a face is cut this far before the eye
	gateShade = .37  // how far a building darkens the ground about it
	gateReach = 5.   // none of it lies further from its middle
	gateOpen  = 128. // a depth behind everything
)

// gateKnotError is how far, in pixels, the first pass may miss the view's
// projection: half the way between two samples. The second pass has the exact
// one, and no edge of a building joins an edge of the world.
const gateKnotError = .25

// gateView is a building on this frame's view. The first pass lays its faces,
// far to near, on the layer: the depth and the code of what shows. The second
// colours that (surface), in as many slots of the painter's order (batches)
// as the trees and dunes standing before the building part it into.
type gateView struct {
	npc *character.NPC
	cut gateCut

	ready   bool
	bounds  image.Rectangle // what the faces cover, in pixels of the view
	layer   *ebiten.Image
	lens    gateLens
	mesh    gateBatch
	rim     hoverHaloFlat // filled by mask
	walls   []gateWall    // of each column of bounds
	far     []float64     // the depth the column is parted down to
	batches []gateBatch
	program string
	surface ebiten.DrawTrianglesShaderOptions
	middle  float64 // depth of the facade's middle, which the shaders count from
	turned  float64 // how much of the facade's breadth runs along the view
}

// gateWall hides what lies deeper than depth from row top down.
type gateWall struct{ depth, top float32 }

type gateBatch struct {
	v []ebiten.Vertex
	i []uint32
}

func (b *gateBatch) reset() { b.v, b.i = b.v[:0], b.i[:0] }

// releaseGateLayers frees the layers, each four times the view.
func (r *Renderer) releaseGateLayers() {
	for i := range r.gateViews {
		if layer := r.gateViews[i].layer; layer != nil {
			layer.Deallocate()
		}
	}
	r.gateViews, r.gateBounds = nil, r.gateBounds[:0]
	r.gateRaster.target = nil
}

func (r *Renderer) prepareGates(sprites []UnifiedSpriteRenderData) {
	if len(r.gateBounds) == 0 {
		return
	}
	for i := range r.gateBounds {
		m := &r.gateViews[i]
		for len(m.batches) <= len(sprites) {
			m.batches = append(m.batches, gateBatch{})
		}
		for j := range m.batches {
			m.batches[j].reset()
		}
	}
	for i := range sprites {
		s := &sprites[i]
		if s.facade == nil || s.sprite == nil {
			continue
		}
		if m := r.gateFor(s.npc); m != nil {
			if !m.ready {
				picture, _, _ := r.selectNPCIdleSpriteFrame(s.sprite, r.game.frameCount)
				r.prepareGate(m, picture)
			}
			r.prepareGatePart(m, i, sprites)
		}
	}
}

// gateLens places points of a building before the eye.
type gateLens struct {
	eye                   worldModelPoint
	ahead, across         worldModelPoint // across is half the view, a tile away
	width, horizon, focal float64
}

// face appends a convex face, cut where it reaches the eye.
func (b *gateBatch) face(l *gateLens, points []worldModelPoint, code int) {
	var seen, cut [5]worldModelPoint // across in halves of the view, depth, height over the eye
	wide := l.across.dot(l.across)
	for i, p := range points {
		d := p.minus(l.eye)
		seen[i] = worldModelPoint{d.dot(l.across) / wide, d.dot(l.ahead), d.z}
	}
	at := clipNear(cut[:0], seen[:len(points)], gateNear, func(p worldModelPoint) float64 { return p.y },
		func(p, q worldModelPoint, t float64) worldModelPoint { return p.along(q.minus(p), t) })
	var piece [5]ebiten.Vertex
	for i, p := range at {
		x := float32(l.width / 2 * (1 + p.x/p.y))
		piece[i] = ebiten.Vertex{DstX: x, DstY: float32(l.horizon - l.focal*p.z/p.y),
			Custom0: float32(1 / p.y), Custom1: float32(code), Custom2: 1, Custom3: x}
	}
	b.v, b.i = appendConvex(b.v, b.i, piece[:len(at)])
}

// building appends the faces of a building turned to the eye, far to near.
func (b *gateBatch) building(l *gateLens, solids *gateBuilding) {
	solids.tree().eachBackToFront(l.eye, func(f *worldModelTriangle) {
		if f.normal.dot(l.eye.minus(f.points[0])) > 0 {
			b.face(l, f.points[:], f.rgb[0])
		}
	})
}

// bend takes the mesh to the view p draws. That one stretches each strip of
// columns by a scale whose reciprocal runs straight, so the reciprocal depth
// times the scale, and the scale, run straight over a bent face.
func (b *gateBatch) bend(p, world *paniniRasterizer) {
	p.knotError, p.attributeDrift = gateKnotError, math.MaxFloat64
	p.configure(world.target, world.projection)
	v, i := projectWorldDraw(p, b.v, b.i, false, true)
	b.v, b.i = append(b.v[:0], v...), append(b.i[:0], i...)
	for i := range b.v {
		v := &b.v[i]
		v.Custom2 = float32(p.columnMagnification(float64(v.Custom3)))
		v.Custom0 *= v.Custom2
	}
}

// layOut takes the mesh to the layer and tells which pixels of view it covers.
func (b *gateBatch) layOut(view image.Rectangle) image.Rectangle {
	x0, y0, x1, y1 := float32(view.Max.X), float32(view.Max.Y), float32(view.Min.X), float32(view.Min.Y)
	for i := range b.v {
		v := &b.v[i]
		x0, y0, x1, y1 = min(x0, v.DstX), min(y0, v.DstY), max(x1, v.DstX), max(y1, v.DstY)
		v.DstX, v.DstY = v.DstX*gateSamples, v.DstY*gateSamples
	}
	x0, y0 = max(x0, float32(view.Min.X)), max(y0, float32(view.Min.Y))
	x1, y1 = min(x1, float32(view.Max.X)), min(y1, float32(view.Max.Y))
	if x0 >= x1 || y0 >= y1 {
		return image.Rectangle{}
	}
	return image.Rect(int(x0), int(y0), int(math.Ceil(float64(x1))), int(math.Ceil(float64(y1))))
}

// prepareGate draws a building's first pass and binds what its second reads.
func (r *Renderer) prepareGate(m *gateView, sprite *ebiten.Image) {
	g, n := r.game, m.npc
	view := image.Rect(0, 0, g.worldWidth(), g.worldHeight())
	ts := g.config.GetTileSize()
	basis := g.cameraBasis()
	l := &m.lens
	*l = gateLens{
		eye:     m.cut.turn(g.modelEye(m.cut.x, m.cut.y)),
		ahead:   m.cut.turn(worldModelPoint{basis.dirX, basis.dirY, 0}),
		across:  m.cut.turn(worldModelPoint{basis.planeX, basis.planeY, 0}),
		width:   float64(view.Dx()),
		horizon: g.viewHorizon(),
		focal:   g.viewFocal(),
	}
	l.eye.y -= m.cut.front / ts
	m.middle, m.turned = -l.eye.dot(l.ahead), math.Abs(l.ahead.x)
	m.ready = true

	building := gateBuildings[n.FacadeModel]
	const side = facadeModelTiles / 2.
	m.mesh.reset()
	m.mesh.face(l, []worldModelPoint{
		gatePoint(-side-gateShade, 0, -gateShade), gatePoint(side+gateShade, 0, -gateShade),
		gatePoint(side+gateShade, 0, facadeModelTiles), gatePoint(-side-gateShade, 0, facadeModelTiles),
	}, 0)
	m.mesh.building(l, building)
	raster := activeWorldRaster
	if raster != nil {
		m.mesh.bend(&r.gateRaster, raster)
	}
	m.bounds = m.mesh.layOut(view)
	if m.bounds.Empty() {
		return
	}

	if size := view.Size().Mul(gateSamples); m.layer == nil || m.layer.Bounds().Size() != size {
		if m.layer != nil {
			m.layer.Deallocate()
		}
		m.layer = ebiten.NewImage(size.X, size.Y)
	}
	op := ebiten.DrawTrianglesShaderOptions{Blend: ebiten.BlendCopy, Uniforms: map[string]any{"OriginDepth": float32(m.middle)}}
	blank := m.bounds
	blank.Min, blank.Max = blank.Min.Mul(gateSamples), blank.Max.Mul(gateSamples)
	at := func(x, y int) ebiten.Vertex { return ebiten.Vertex{DstX: float32(x), DstY: float32(y)} }
	corners := [4]ebiten.Vertex{at(blank.Min.X, blank.Min.Y), at(blank.Max.X, blank.Min.Y), at(blank.Min.X, blank.Max.Y), at(blank.Max.X, blank.Max.Y)}
	faces := shaderProgram("gate_face.kage")
	m.layer.DrawTrianglesShader32(corners[:], quadIndices32, faces, &op)
	m.layer.DrawTrianglesShader32(m.mesh.v, m.mesh.i, faces, &op)

	light := r.calculateBrightnessWithTorchLight(n.X, n.Y, Distance(n.X, n.Y, g.camera.X, g.camera.Y))
	m.program = building.shader
	m.surface = ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
		"OriginDepth": float32(m.middle),
		"Eye":         []float32{float32(l.eye.x), float32(l.eye.z), float32(l.eye.y)},
		"Dirs":        []float32{float32(l.ahead.x), float32(l.ahead.y), float32(l.across.x), float32(l.across.y)},
		"Scene":       []float32{float32(l.width), float32(l.horizon), float32(l.focal), float32(light)},
	}}
	if pulse := r.crystalShimmerOptions(n, sprite); pulse != nil {
		maps.Copy(m.surface.Uniforms, pulse.Uniforms)
	}
	m.surface = worldShaderOptions(raster, &m.surface)
	m.surface.Images[0], m.surface.Images[1] = m.layer, sprite

	// The walls outside the building's cut still hide what lies behind them.
	pano := g.widePaniniProjection()
	m.walls = m.walls[:0]
	for x := m.bounds.Min.X; x < m.bounds.Max.X; x++ {
		u, _ := pano.sourcePoint(float64(x)+.5, l.horizon)
		k := max(0, min(view.Dx()-1, int(u)))
		wall := gateWall{depth: gateOpen}
		if d := g.depthBuffer[k]/ts - m.middle; d < gateReach && g.depthBuffer[k] > 0 {
			wall = gateWall{float32(d), float32(r.sceneryWallTop(k))}
		}
		m.walls = append(m.walls, wall)
	}
}

// prepareGatePart lays out the second pass over the columns of one part of the
// facade: each pixel between the planes of the foliage and dunes that stand
// there. The silhouette of each arm is still the game's own.
func (r *Renderer) prepareGatePart(m *gateView, slot int, sprites []UnifiedSpriteRenderData) {
	g, part := r.game, sprites[slot].facade
	w, ts := g.worldWidth(), g.config.GetTileSize()
	pano, horizon := g.widePaniniProjection(), g.viewHorizon()
	project := func(x int) float64 { v, _ := pano.presentedPoint(float64(x), horizon); return v }
	lo := max(m.bounds.Min.X, int(math.Round(project(max(part.lo, 0)))))
	hi := min(m.bounds.Max.X, int(math.Round(project(min(part.hi, w-1)+1))))
	if hi <= lo {
		return
	}
	m.far = m.far[:0]
	for range hi - lo {
		m.far = append(m.far, gateOpen)
	}
	far, start := m.far, slot
	near := m.middle - facadeModelTiles*.5*m.turned + min(0., facadeModelTiles*m.lens.ahead.y)
	nearest := near - .4
	for i, key := range r.spritePaintKeys {
		if key.paint/ts < near-.5 {
			break
		}
		if key.paint/ts > m.middle+2*m.turned+5 {
			continue
		}
		s := &sprites[i]
		if !s.treeArmOnly || s.emptyTreeArm() {
			continue
		}
		ab := r.treeArmTiles[[2]int{s.tileX, s.tileY}]
		for _, arm := range r.treeArms[ab[0]:ab[1]] {
			if arm.key.index != key.index {
				continue
			}
			from := max(lo, int(math.Floor(project(max(0, arm.lo)))))
			to := min(hi, int(math.Ceil(project(min(w-1, arm.hi)+1))))
			for col := from; col < to; col++ {
				px, _ := pano.sourcePoint(float64(col)+.5, horizon)
				k := px*2/float64(w) - 1
				den := (arm.x1 - arm.x0) - k*(arm.z1-arm.z0)
				t := 0.
				if math.Abs(den) > .00001 {
					t = min(1., max(0., (k*arm.z0-arm.x0)/den))
				}
				d := (arm.z0 + (arm.z1-arm.z0)*t) / ts
				if d >= far[col-lo] || d > m.middle+2*m.turned+4 {
					continue
				}
				m.show(&m.batches[i], col, d-m.middle, far[col-lo]-m.middle, true)
				far[col-lo] = d
				if d > nearest {
					start = max(start, i+1)
				}
			}
		}
	}
	for i, d := range far {
		m.show(&m.batches[start], lo+i, -gateOpen, d-m.middle, true)
	}
}

// show adds column x of the building to a batch, between two depths counted
// from the facade's middle, with the shade it lays on the ground or without.
func (m *gateView) show(b *gateBatch, x int, from, to float64, shade bool) {
	wall := m.walls[x-m.bounds.Min.X]
	v := func(x, y int) ebiten.Vertex {
		v := ebiten.Vertex{DstX: float32(x), DstY: float32(y), SrcX: gateSamples * float32(x), SrcY: gateSamples * float32(y),
			Custom0: float32(from), Custom1: float32(to), Custom2: wall.depth, Custom3: wall.top}
		if shade {
			v.ColorA = 1
		}
		return v
	}
	quad := [4]ebiten.Vertex{v(x, m.bounds.Min.Y), v(x+1, m.bounds.Min.Y), v(x, m.bounds.Max.Y), v(x+1, m.bounds.Max.Y)}
	// Most neighbouring columns show the same: extend their quad.
	if n := len(b.v); n > 0 {
		if last := b.v[n-1]; last == quad[2] {
			b.v[n-3], b.v[n-1] = quad[1], quad[3]
			return
		}
	}
	b.v, b.i = appendQuad(b.v, b.i, &quad)
}

func (m *gateView) draw(dst *ebiten.Image, b *gateBatch) {
	if len(b.i) > 0 {
		dst.DrawTrianglesShader32(b.v, b.i, shaderProgram(m.program), &m.surface)
	}
}

// mask draws all of the building that no wall hides, and lays out its hover
// rim.
func (m *gateView) mask(dst *ebiten.Image, tileSize float64) {
	m.mesh.reset()
	m.mesh.building(&m.lens, gateBuildings[m.npc.FacadeModel])
	faces := m.rim.faces[:0]
	for i := 0; i < len(m.mesh.i); i += 3 {
		f := worldMeshFace{depth: m.middle * tileSize}
		for k := range f.vertices {
			f.vertices[k] = m.mesh.v[m.mesh.i[i+k]]
			f.vertices[k].Custom2 = f.vertices[k].Custom0 / float32(tileSize)
		}
		faces = append(faces, f)
	}
	m.rim, _, _ = propFaceBounds(faces)
	m.mesh.reset()
	for x := m.bounds.Min.X; x < m.bounds.Max.X; x++ {
		m.show(&m.mesh, x, -gateOpen, gateOpen, false)
	}
	m.draw(dst, &m.mesh)
}

// hit reports whether pixel (x, y) of the unwarped view shows the building.
func (m *gateView) hit(g *MMGame, x, y int) bool {
	if !m.ready {
		return false
	}
	py := float64(y) + .5
	sx, sy := g.widePaniniProjection().presentedPoint(float64(x)+.5, py)
	if !image.Pt(int(math.Floor(sx)), int(math.Floor(sy))).In(m.bounds) {
		return false
	}
	ray := g.modelRayTo(m.cut.x, m.cut.y, x, y)
	ray.origin, ray.dir = m.lens.eye, m.cut.turn(ray.dir)
	faces := gateBuildings[m.npc.FacadeModel].tree().faces
	for i := range faces {
		ray.meet(faces[i])
	}
	wall := m.walls[int(sx)-m.bounds.Min.X]
	return !math.IsInf(ray.nearest, 1) && (ray.nearest-m.middle <= float64(wall.depth) || py < float64(wall.top))
}

func (m *gateView) paintsAt(slot int) bool { return m.ready && len(m.batches[slot].i) != 0 }

func (r *Renderer) drawGateSlot(screen *ebiten.Image, slot int) {
	for j := range r.gateBounds {
		m := &r.gateViews[j]
		if !m.paintsAt(slot) {
			continue
		}
		if slot < len(r.spritePaintKeys) {
			r.drawWorldFacesBefore(screen, r.spritePaintKeys[slot], slot)
		}
		r.flushCrossSheet()
		r.flushAuraCurtains(screen)
		r.flushDeckSides(screen)
		m.draw(screen, &m.batches[slot])
	}
}
