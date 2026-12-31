package game

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// World geometry lives in tile units: X/Y follow the map and Z rises from the
// floor. Individual faces join the scene painter, so actors and foliage retain
// their silhouettes. The material clips each fragment against the wall depth.
type worldModelPoint struct{ x, y, z float64 }

// Model points share the volume meshes' vector arithmetic (cross3,
// triangleNormal, triangleCenter) through vec and worldPointOf.
func (p worldModelPoint) vec() [3]float64 { return [3]float64{p.x, p.y, p.z} }

func worldPointOf(v [3]float64) worldModelPoint { return worldModelPoint{v[0], v[1], v[2]} }

func (p worldModelPoint) minus(q worldModelPoint) worldModelPoint {
	return worldModelPoint{p.x - q.x, p.y - q.y, p.z - q.z}
}

func (p worldModelPoint) dot(q worldModelPoint) float64 { return p.x*q.x + p.y*q.y + p.z*q.z }

func (p worldModelPoint) cross(q worldModelPoint) worldModelPoint {
	return worldPointOf(cross3(p.vec(), q.vec()))
}

// along is p moved k times d.
func (p worldModelPoint) along(d worldModelPoint, k float64) worldModelPoint {
	return worldModelPoint{p.x + d.x*k, p.y + d.y*k, p.z + d.z*k}
}

// unit is the direction of p, one tile long. p must not be zero.
func (p worldModelPoint) unit() worldModelPoint {
	n := math.Sqrt(p.dot(p))
	return worldModelPoint{p.x / n, p.y / n, p.z / n}
}

// axes is the frame a round part is built in: p's direction and the two
// directions across it. The first one across lies level.
func (p worldModelPoint) axes() (along, side, up worldModelPoint) {
	along = p.unit()
	side = worldModelPoint{-along.y, along.x, 0}
	if math.Abs(along.z) > .95 {
		side = worldModelPoint{1, 0, 0}.along(along, -along.x)
	}
	side = side.unit()
	return along, side, along.cross(side)
}

// worldTriangleNormal is triangleNormal of model points.
func worldTriangleNormal(a, b, c worldModelPoint) worldModelPoint {
	return worldPointOf(triangleNormal(a.vec(), b.vec(), c.vec()))
}

// worldTriangleCenter is triangleCenter of model points.
func worldTriangleCenter(a, b, c worldModelPoint) worldModelPoint {
	return worldPointOf(triangleCenter(a.vec(), b.vec(), c.vec()))
}

type worldMeshFace struct {
	vertices [3]ebiten.Vertex
	depth    float64
	// after, when pinned, is the tree arm this face must follow: in front of
	// the arm's plane but no nearer than the arm (placeAmongArms).
	after  spritePaintKey
	pinned bool
	// natural is the depth of a face placeAmongArms moved, which keeps the
	// faces moved onto one arm in their own order; zero for a face in place.
	natural float64
	// layered faces draw on the supersampled layer (drawWorldLayer).
	layered bool
	// body, when set, stands for a layered model's whole mesh: one place in the
	// painter order, its faces already in their own.
	body *layerBody
}

// paintsBefore reports whether the face paints ahead of the sprite with this
// key. A face level with the sprite paints first unless it is pinned after an
// arm the sprite does not follow.
func (f *worldMeshFace) paintsBefore(s spritePaintKey) bool {
	if c := comparePaintDepth(f.depth, s.paint); c != 0 {
		return c < 0
	}
	return !f.pinned || compareSpritePaintKeys(f.after, s) < 0
}

// treeArmBound is a split tree arm as the world faces see it: its painter
// key, its screen columns with and without the slab's thickness (treeArm) and
// its centre-to-end segment in camera space.
type treeArmBound struct {
	key            spritePaintKey
	lo, hi         int
	left, right    float32
	x0, z0, x1, z1 float64
}

// recordTreeArm keeps a split arm for placeAmongArms.
func (r *Renderer) recordTreeArm(key spritePaintKey, centerX, centerY float64, arm treeArm) {
	h := r.game.renderHelper
	if arm.lo > arm.hi || h == nil {
		return
	}
	x0, z0, ok0 := h.cameraSpaceXY(centerX, centerY)
	x1, z1, ok1 := h.cameraSpaceXY(arm.endX, arm.endY)
	if !ok0 || !ok1 {
		return
	}
	r.treeArms = append(r.treeArms, treeArmBound{key, arm.lo, arm.hi, arm.left, arm.right, x0, z0, x1, z1})
	r.treeArmReach = max(r.treeArmReach, math.Hypot(arm.endX-centerX, arm.endY-centerY))
}

// appendArmsNear appends to dst this frame's tree arms that can reach the tile.
func (r *Renderer) appendArmsNear(x, y int, ts float64, dst []treeArmBound) []treeArmBound {
	if len(r.treeArms) == 0 {
		return dst
	}
	// Dressing stays within about half a tile beyond its own tile.
	radius := max(1, int(math.Ceil(r.treeArmReach/ts+.6))-1)
	for ty := y - radius; ty <= y+radius; ty++ {
		for tx := x - radius; tx <= x+radius; tx++ {
			if span, ok := r.treeArmTiles[[2]int{tx, ty}]; ok {
				dst = append(dst, r.treeArms[span[0]:span[1]]...)
			}
		}
	}
	return dst
}

// armsAround finds the arms that bound a face spanning screen X lo..hi in the
// paint order: after is the last of those it lies in front of, before the
// first of those that hide it. (x, z) is the face centroid in camera space.
// With centreLines an arm counts only where its centre line passes over the
// face, not where its thickness alone does.
func armsAround(lo, hi float32, x, z float64, arms []treeArmBound, centreLines bool) (after, before *treeArmBound) {
	for i := range arms {
		a := &arms[i]
		if centreLines {
			if min(a.right, hi) <= max(a.left, lo) {
				continue
			}
		} else if float32(a.hi+1) < lo || float32(a.lo) > hi {
			continue
		}
		ux, uz := a.x1-a.x0, a.z1-a.z0
		face := sideOfLine(x, z, a.x0, a.z0, ux, uz)
		eye := sideOfLine(0, 0, a.x0, a.z0, ux, uz)
		switch side := face * eye; {
		case side > 0:
			if after == nil || compareSpritePaintKeys(a.key, after.key) > 0 {
				after = a
			}
		case side < 0:
			if before == nil || compareSpritePaintKeys(a.key, before.key) < 0 {
				before = a
			}
		}
	}
	return after, before
}

// placeAmongArms keeps a face on its own side of every tree arm it overlaps
// on screen, whatever its centroid depth says: behind the arm's plane it
// paints before the arm, in front of it after. No depth serves a face in
// front of one arm and behind another that paints no later. Such a face is
// left alone and cut, inside it, is where one of the two arms ends: the parts
// on either side are to be placed on their own. Where the two arms cover the
// whole face together, the one it is in front of wins.
func placeAmongArms(f *worldMeshFace, x, z float64, arms []treeArmBound) (cut float32, split bool) {
	lo, hi, _, _ := triangleBounds(&f.vertices)
	conflict := func(after, before *treeArmBound) bool {
		return after != nil && before != nil && compareSpritePaintKeys(after.key, before.key) >= 0
	}
	after, before := armsAround(lo, hi, x, z, arms, false)
	if conflict(after, before) {
		after, before = armsAround(lo, hi, x, z, arms, true)
	}
	if conflict(after, before) {
		if cut = max(after.left, before.left); cut > lo {
			return cut, true
		}
		if cut = min(after.right, before.right); cut < hi {
			return cut, true
		}
	}
	natural := f.depth
	if before != nil && comparePaintDepth(f.depth, before.key.paint) > 0 {
		f.depth = before.key.paint
	}
	if after != nil && comparePaintDepth(f.depth, after.key.paint) <= 0 {
		f.depth, f.after, f.pinned = after.key.paint, after.key, true
	}
	if f.depth != natural {
		f.natural = natural
	}
	return 0, false
}

type worldMeshRenderer struct {
	opts           ebiten.DrawTrianglesShaderOptions
	clock          [1]float32
	viewport       [3]float32
	forward        [3]float32
	walls          *ebiten.Image
	monitors       monitorPictures
	nearestWall    uint16
	pixels         []byte
	depthVerts     []ebiten.Vertex
	depthIndices   []uint32
	faces          []worldMeshFace
	order          []int
	rest           faceRun // the faces after the feet's
	projectedProps []projectedProp
	propJobs       []propProjectionJob
	changedProps   int  // this frame's jobs whose slot holds another projection
	propsQueued    bool // startPropModels ran and collectPropModels has not yet
	// The game, first job and lane count of the lanes in progress; no game
	// without any.
	laneGame   *MMGame
	laneRaster *paniniRasterizer // the projection the frame draws through, or nil
	laneFirst  int
	laneStride int
	nextFace   int
	vertices   []ebiten.Vertex
	indices    []uint16
	// Under a view projection the feet's faces, bent already, queue in bent:
	// the plain ones queued before them are bent first (bendQueued).
	bent    bentFaces
	warmed  bool
	layer   worldMeshLayer
	terrain map[edgeVariant]edgeMesh
	builder worldModelBuilder
	// props holds each prop model's face range this frame; hover is the
	// hovered one's (hoverProp). Each rim column paints where the face giving
	// it its depth paints: painted is the painter depth of the last of the
	// prop's faces drawn, rimmed how far the rim has followed them.
	props   []propFaceRange
	feet    footEdges
	waiting waitingFaces
	// wards are the warded prop models' motes this frame (placeWards).
	wards []propWard
	lanes [maxPropLanes]propLane
	hover struct {
		propFaceRange
		painted, rimmed float64
		pending         bool
		figures         bool // rimmed by what floats over it alone
		// Under a view projection the hovered prop's faces are projected
		// once a frame, for the scene and the rim's mask alike. projected
		// holds them in painter order: face first+i is the rank[i]-th of
		// them. queued is the run of them waiting to be drawn: ranks
		// [from, to) and their indices, counted from the run's first vertex.
		projected bentFaces
		rank      []int
		ready     *paniniRasterizer // the projection they went through this frame
		queued    struct {
			from, to int
			indices  []uint32
		}
	}
}

// modelOwner is whose model it is: an NPC's, a living monster's, or nobody's
// (a trap, a wreck).
type modelOwner struct {
	npc     *character.NPC
	monster *monster.Monster3D
}

// propFaceRange is an owned model: its range [first, last) in
// worldMeshRenderer.faces as collected (the painter may draw other faces
// between them), and its faces as projected.
type propFaceRange struct {
	modelOwner
	first, last int
	faces       []worldMeshFace
}

// propWard is a warded prop model's motes: the far side before its first
// painted face, the near side after its last (positions in order), on the
// rectangle its faces cover.
type propWard struct {
	effect      string
	first, last int
	flat        hoverHaloFlat
	far         float64
}

// placeWards finds each warded prop model's first and last painted face.
// A spent object has no active ward.
func (m *worldMeshRenderer) placeWards() {
	m.wards = m.wards[:0]
	for _, p := range m.props {
		if p.npc == nil {
			continue
		}
		ward := p.npc.ActiveWard()
		if ward == nil {
			continue
		}
		w := propWard{effect: ward.Effect, first: -1}
		for k, i := range m.order {
			if i >= p.first && i < p.last {
				if w.first < 0 {
					w.first = k
				}
				w.last = k
			}
		}
		w.flat, w.far, _ = propFaceBounds(p.faces)
		m.wards = append(m.wards, w)
	}
}

// propFaceBounds is the screen rectangle a prop model's faces cover, their
// nearest and farthest painter depths and the nearest actual vertex. Only
// the latter bounds the per-fragment depth tested by world_material.kageinc.
func propFaceBounds(faces []worldMeshFace) (flat hoverHaloFlat, far, nearest float64) {
	flat = hoverHaloFlat{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1), depth: math.Inf(1), faces: faces}
	far = math.Inf(-1)
	var maxQ float32
	for i := range faces {
		f := &faces[i]
		flat.depth, far = min(flat.depth, f.depth), max(far, f.depth)
		for j := range f.vertices {
			v := &f.vertices[j]
			maxQ = max(maxQ, v.Custom2)
			x, y := float64(v.DstX), float64(v.DstY)
			flat.left, flat.right = min(flat.left, x), max(flat.right, x)
			flat.top, flat.bottom = min(flat.top, y), max(flat.bottom, y)
		}
	}
	if maxQ > 0 {
		nearest = 1 / float64(maxQ)
	}
	return flat, far, nearest
}

// drawPropWards draws the motes of the warded models whose first (back) or
// last (front) painted face is at position k, as drawParticles does for a
// sprite: centred on the faces' rectangle, as large as its longer side, the
// far side tested against walls at the farthest depth, the near at the
// nearest.
func (r *Renderer) drawPropWards(dst *ebiten.Image, k int, back bool) {
	for i := range r.worldMesh.wards {
		w := &r.worldMesh.wards[i]
		if back && w.first != k || !back && w.last != k {
			continue
		}
		r.flushWorldFaces(dst)
		s := UnifiedSpriteRenderData{screenXF: (w.flat.left + w.flat.right) / 2, bottomF: w.flat.bottom,
			sizeF: max(w.flat.right-w.flat.left, w.flat.bottom-w.flat.top), depthPerp: w.flat.depth}
		if back {
			s.depthPerp = w.far
		}
		r.drawParticles(dst, s, w.effect, back)
	}
}

// hoverProp arms the rim of owner's model, if it drew one this frame.
func (m *worldMeshRenderer) hoverProp(owner modelOwner) {
	m.hover.propFaceRange, m.hover.rimmed, m.hover.pending = propFaceRange{}, math.Inf(1), false
	m.hover.ready = nil
	for _, p := range m.props {
		if p.modelOwner == owner {
			m.hover.propFaceRange = p
			return
		}
	}
}

type trapBurst struct {
	key, mapKey string
	tx, ty      int
	born        int64
}

// World mesh materials: world_material.kageinc branches on them by name and
// TestShaderConstantsMatchGo keeps its const block equal. The warship's stand
// last (worldShipMaterial).
const (
	worldIron  = iota // metal; iron, brass and steel shade alike (scratched,
	worldBrass        // specular) and differ only in their authored colour
	worldSteel
	worldGlass      // hourglass crystal
	worldSand       // lit seams
	worldGlow       // time wave
	worldEmber      // coal bed
	worldSparks     // flying embers
	worldWood       // grain, knots and plank joints
	worldStone      // stone grain
	worldFlame      // the camp flame volume
	worldPlaster    // dry plaster infill
	worldWindow     // warm light behind window leadwork
	worldTorchFlame // the camp flame volume with a torch's teardrop profile
	worldPaper      // lantern paper lit from inside
	worldPlanks
	worldTimber
	worldAshlar
	worldSlate
	worldLoreStrip
	worldLoreBurst
	worldLoreWave
	worldLamp // luminous glass or crystal, with local coordinates about the core
	worldFurnace
	worldReservoir
	worldCrystal
	worldCoil
	worldGrass
	worldVineLeaf
	worldShale
	worldDrift
	worldRootShade
	worldPetal
	worldBlade
	worldShoot
	worldPollen
	worldLavaSpike
	worldForged
	worldHoned
	worldDial
	worldCore
	worldShadow
	worldStream
	worldTempleStone // the ruins' limestone, in blocks counted by its coordinates
	worldTempleJade  // panels between pilasters, gold stepwork at their corners
	worldTempleGold  // gilt bronze gone green in its creases
	worldTempleDial  // the receiver's inlaid top
	worldHull        // riveted plates of the warship, counted by its coordinates
	worldLaser       // the beams of a shield gate, over a pane of 0..1
	worldScreen      // a lit chart, over a pane of -1..1 (screenPane)
	worldHologram    // a thing drawn in light, its second coordinate the height
	worldFitting     // a face that knows its own size and finish (faceFit)
	worldFoliage     // the same, thin and seen from both sides
	worldMonitor     // a picture of the monitor sheet, over a pane of -1..1 (litPane)
	worldWagasa      // pleat number across the shade, height along the shaft
	worldDishWater   // the pool inside the lip, in radii
	worldCrownLeaf   // across the midrib and along the leaf
)

// The programs that paint a world mesh. Every pixel pays for the longest
// program it might run, so the warship's materials have one of their own; a
// layered model alone may wear them (layerBody.ship).
const (
	worldProgram     = "world_material.kage"
	worldShipProgram = "world_material_ship.kage"
)

func worldShipMaterial(mat int) bool { return mat >= worldHull }

// The ground cover materials can use projective interpolation in Panini.
func worldProjectiveCover(mat int) bool { return mat == worldGrass || mat == worldRootShade }

// The fraction beside the material id: a whole face, or a part cut off one
// (appendAmongArms).
const (
	worldWholeFace = .25
	worldPartFace  = .5
)

// worldCoverFace reports a face appendCoverTriangle can take: it reads the
// texture corners of a whole face, which a part has lost.
func worldCoverFace(custom3 float32) bool {
	mat := int(custom3)
	return worldProjectiveCover(mat) && custom3 != float32(mat)+worldPartFace
}

func worldLampCore(mat int) bool { return mat >= worldLamp && mat <= worldCoil }

// worldSelfLit reports the materials that shine by themselves: the light of
// their place does not dim them.
func worldSelfLit(mat int) bool {
	return mat == worldEmber || mat >= worldLaser && mat <= worldHologram || mat == worldMonitor || worldLampCore(mat)
}

// selfLit is worldSelfLit for a face, whose finish may burn too.
func (f *worldModelTriangle) selfLit() bool {
	return worldSelfLit(f.material) || worldFitted(f.material) && f.fit.look == fitCoal
}

// worldVolume reports the materials drawn as a volume seen through their
// faces (flames): they hide nothing inside them.
func worldVolume(material int) bool {
	return material == worldFlame || material == worldTorchFlame
}

// worldLoreFront reports the Monster Lore materials whose shader draws a
// travelling front (loreFront in world_material.kageinc).
func worldLoreFront(material int) bool {
	return material == worldLoreStrip || material == worldLoreBurst || material == worldLoreWave
}

// worldTwoSided reports the materials drawn from both sides; every other
// material culls its back faces.
func worldTwoSided(material int) bool {
	switch material {
	case worldGlass, worldSand, worldGlow, worldEmber, worldSparks, worldLoreWave, worldGrass, worldVineLeaf, worldDrift, worldRootShade, worldPetal, worldBlade, worldPollen, worldLaser, worldFoliage, worldCrownLeaf:
		return true
	}
	return false
}

// worldLayered reports the materials of a trap's mechanism, drawn on the
// supersampled layer (drawWorldLayer): a trap can be a few pixels tall, its
// teeth and rims thinner than one. Its shadow, flame and sparks have soft
// edges and go straight to the scene.
func worldLayered(material int) bool {
	switch material {
	case worldGlass, worldGlow, worldForged, worldHoned, worldDial, worldCore, worldStream:
		return true
	}
	return false
}

// worldLayerBand is how far, in tiles, each half of a layered model paints
// from its middle: about half a trap's radius.
const worldLayerBand = .17

// layerDepth is the painter depth of a layered face this deep. The halves of
// a model beyond its middle and before it each paint at one depth, so what
// stands in the mechanism goes between them, and the grass around it splits
// the model into two layer passes at most, not one per blade. A body standing
// in the model parts it at its own depth instead.
func (b *worldModelBuilder) layerDepth(depth float64) float64 {
	middle, band := b.origin[1], worldLayerBand*b.ts
	far, near := middle+band, middle-band
	if b.within > 0 {
		middle = b.within
		far, near = max(far, middle+sceneryPropPaintGap), min(near, middle-sceneryPropPaintGap)
	}
	if depth > middle {
		return far
	}
	return near
}

// worldFaceUV reports the materials whose shader reads the face coordinates
// the model authors (surfaceQuad); every other material gets planar ones.
func worldFaceUV(material int) bool {
	switch material {
	case worldPlanks, worldTimber, worldSlate, worldWindow, worldTempleStone, worldTempleJade, worldTempleGold, worldHull, worldLaser, worldScreen, worldHologram, worldFitting, worldFoliage, worldMonitor, worldWagasa, worldDishWater, worldCrownLeaf:
		return true
	}
	return false
}

const trapBurstSeconds = .85

func (g *MMGame) startTrapBurst(t PlacedTrap) {
	g.trapBursts = append(g.trapBursts, trapBurst{key: t.Key, mapKey: t.MapKey, tx: t.TileX, ty: t.TileY, born: g.frameCount})
}

var trapModels = map[string]func(*trapBuilder){
	"cleave_blades": (*trapBuilder).cleave,
	"bear_jaws":     (*trapBuilder).bear,
	"stasis_rings":  (*trapBuilder).stasis,
	"blast_coals":   (*trapBuilder).blast,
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

// bindWorldMaterialUniforms binds the world material's uniforms once; the
// warm-up, the ordinary and the projected draws share them.
func (r *Renderer) bindWorldMaterialUniforms() {
	m := &r.worldMesh
	if m.opts.Uniforms != nil {
		return
	}
	m.opts.Blend = ebiten.BlendSourceOver
	m.opts.Uniforms = map[string]any{"Time": m.clock[:], "Viewport": m.viewport[:], "CameraForward": m.forward[:], "WorldLayer": m.layer.transform[:]}
}

func worldWallDepthScale(distance float64) float64 { return math.Max(distance, 64) * 2 }

func wallDepthCode(distance, scale float64) uint16 {
	return uint16(math.Round(math.Min(1, math.Max(0, distance/scale)) * 65535))
}

// The two depth rows change every frame. Sharing a sprite atlas would
// include the distance to unrelated uploads in the staging texture on
// Metal and DirectX 12, even when this update is only a few kilobytes.
func newWorldDepthImage(width int) *ebiten.Image {
	return ebiten.NewImageWithOptions(image.Rect(0, 0, width, 2), &ebiten.NewImageOptions{Unmanaged: true})
}

func (r *Renderer) prepareWorldMaterial() {
	m := &r.worldMesh
	w, h := r.game.worldWidth(), r.game.worldHeight()
	if m.walls == nil || m.walls.Bounds().Dx() != w {
		if m.walls != nil {
			m.walls.Deallocate()
		}
		m.walls = newWorldDepthImage(w)
		m.pixels = make([]byte, 8*w)
	}
	scale := worldWallDepthScale(r.game.camera.ViewDist)
	m.clock[0] = float32(r.game.worldSeconds())
	basis := r.cameraBasis()
	m.forward = [3]float32{float32(basis.dirX), float32(basis.dirY), float32(r.game.config.GetTileSize())}
	m.viewport = [3]float32{float32(w), float32(h), float32(scale)}
	m.nearestWall = math.MaxUint16
	for x := 0; x < w; x++ {
		d := scale
		if x < len(r.game.depthBuffer) {
			d = r.game.depthBuffer[x]
		}
		code := wallDepthCode(d, scale)
		m.nearestWall = min(m.nearestWall, code)
		top := r.sceneryWallTop(x)
		m.pixels[x*4], m.pixels[x*4+1] = byte(code>>8), byte(code)
		m.pixels[x*4+2], m.pixels[x*4+3] = 0, 255
		// Keep both depth and wall top at 16-bit precision in opaque texels.
		// Encoding top in alpha would corrupt RGB through premultiplication.
		topCode := uint16(math.Round(math.Max(0, math.Min(1, top/float64(h))) * 65535))
		i := (w + x) * 4
		m.pixels[i], m.pixels[i+1], m.pixels[i+2], m.pixels[i+3] = byte(topCode>>8), byte(topCode), 0, 255
	}
	// Only the hanging geometry sees through upper recesses. Store its
	// depth in the two unused blue bytes without changing ground occlusion.
	if len(r.atmosphere.vault.groups) > 0 {
		step := r.game.config.Graphics.ColumnsPerRay()
		for index, ray := range r.rayHitResults {
			code := wallDepthCode(ray.upperDepth(scale), scale)
			for x := index * step; x < min(w, (index+1)*step); x++ {
				m.pixels[x*4+2], m.pixels[(w+x)*4+2] = byte(code>>8), byte(code)
			}
		}
	}
	m.uploadWallDepth(r.whiteImg)
	m.opts.Images[0] = m.walls
	m.opts.Images[1] = r.ensureFireNoise()
	m.opts.Images[2] = r.monitorSheet()
}

// Ebitengine's OpenGL driver calls glFinish before a texture update after
// drawing. Keep both opaque depth rows in the draw queue on that backend.
// Each constant run covers whole texels. Copy all three data bytes exactly,
// including the upper wall depth split across the two blue channels.
func (m *worldMeshRenderer) uploadWallDepth(white *ebiten.Image) {
	if white == nil || !usingOpenGL() {
		m.walls.WritePixels(m.pixels)
		return
	}
	verts, indices := m.depthVerts[:0], m.depthIndices[:0]
	w := m.walls.Bounds().Dx()
	for y := range m.walls.Bounds().Dy() {
		row := m.pixels[4*w*y : 4*w*(y+1)]
		for x := 0; x < w; {
			r, g, b := row[4*x], row[4*x+1], row[4*x+2]
			end := x + 1
			for end < w && row[4*end] == r && row[4*end+1] == g && row[4*end+2] == b {
				end++
			}
			tl := ebiten.Vertex{
				DstX: float32(x), DstY: float32(y), SrcX: .5, SrcY: .5,
				ColorR: float32(r) / 255, ColorG: float32(g) / 255, ColorB: float32(b) / 255, ColorA: 1,
			}
			tr := tl
			tr.DstX = float32(end)
			bl, br := tl, tr
			bl.DstY++
			br.DstY++
			verts, indices = appendQuad(verts, indices, &[4]ebiten.Vertex{tl, tr, bl, br})
			x = end
		}
	}
	m.depthVerts, m.depthIndices = verts, indices
	m.walls.DrawTriangles32(verts, indices, white, &ebiten.DrawTrianglesOptions{Blend: ebiten.BlendCopy, DisableMipmaps: true})
}

func (r *Renderer) drawWorldMaterialWarm(dst *ebiten.Image) {
	m := &r.worldMesh
	if m.warmed {
		return
	}
	r.bindWorldMaterialUniforms()
	// Pipeline warmup must also work before a world or camera is available.
	if m.walls == nil {
		m.walls = newWorldDepthImage(1)
		m.pixels = []byte{255, 255, 0, 255, 0, 0, 0, 255}
		m.walls.WritePixels(m.pixels)
	}
	m.viewport = [3]float32{1, 1, 1}
	m.opts.Images[0] = m.walls
	m.opts.Images[1] = r.ensureFireNoise()
	for _, program := range [...]string{worldProgram, worldShipProgram} {
		v := [3]ebiten.Vertex{{DstX: 0, DstY: 0, Custom2: 1}, {DstX: 1, DstY: 0, Custom2: 1}, {DstX: 0, DstY: 1, Custom2: 1}}
		worldDrawTrianglesShader(dst, v[:], weaponTriangleIndices, shaderProgram(program), &m.opts)
	}
	m.warmed = true
}

// Camera-space axes shared by tile models, props and traps.
func (r *Renderer) placedModel(x, y, ox, oz, ts float64) *worldModelBuilder {
	g := r.game
	h := g.renderHelper
	xx, xz, _ := h.cameraSpaceXY(x+ts, y)
	yx, yz, _ := h.cameraSpaceXY(x, y+ts)
	placement := modelPlacement{
		view: modelProjection{g.modelEye(x, y), g.viewHorizon(), g.viewFocal(), float32(g.worldWidth()), float32(g.worldHeight())},
		x:    x, y: y, ts: ts, origin: [2]float64{ox, oz},
		axisX: [2]float64{xx - ox, xz - oz}, axisY: [2]float64{yx - ox, yz - oz},
	}
	b := &r.worldMesh.builder
	b.place(placement, &r.worldMesh.faces)
	return b
}

// place starts a model at placement, projecting into faces; only the
// triangles' storage carries over.
func (b *worldModelBuilder) place(placement modelPlacement, faces *[]worldMeshFace) {
	*b = worldModelBuilder{modelPlacement: placement, faces: faces, alpha: 1, triangles: b.triangles[:0]}
}

// Map dressing follows the authored floor. Fly and Water Walk must not
// change the footprint of a tree or the walls that carry a torch.
func authoredWalkableTile(w *world.World3D, x, y int) bool {
	if w == nil || world.GlobalTileManager == nil || x < 0 || y < 0 || x >= w.Width || y >= w.Height {
		return false
	}
	data := world.GlobalTileManager.GetTileData(w.GetTileAtGrid(x, y))
	return data != nil && data.Walkable
}

func (r *Renderer) collectWorldModels() {
	m := &r.worldMesh
	m.faces, m.feet.drawn = m.faces[:0], 0
	m.nextFace = 0
	m.waiting.places = m.waiting.places[:0]
	clear(m.props) // of what they point at
	m.props, m.hover.propFaceRange, m.hover.pending, m.hover.figures = m.props[:0], propFaceRange{}, false, false
	r.collectPropModels()
	r.collectWallTorchModels()
	r.collectLoreFronts()
	r.collectSolarFlares()
	r.collectStalactites()
	if len(m.faces) > 0 || len(r.water.sides) > 0 || r.atmosphere.weather.kind == config.WeatherCodeFog || r.atmosphere.hasLight() {
		r.prepareWorldMaterial()
	}
	m.sortFaces()
	m.placeWards()
}

// sortFaces puts the faces' indices in paint order, far to near
// (compareFacePaint): the feet's come sorted, the rest is sorted here and merged
// with them. Of faces level in every key the feet's paint last.
func (m *worldMeshRenderer) sortFaces() {
	feet, rest := m.feet.run.places[:m.feet.drawn], &m.rest
	if changed := rest.sort(m.faces[len(feet):]); !changed && !m.feet.moved && len(m.order) == len(m.faces) {
		return
	}
	m.feet.moved = false
	m.order = slices.Grow(m.order[:0], len(m.faces))
	next := 0
	for _, place := range rest.places {
		for next < len(feet) && compareFacePlaces(feet[next], place, m.feet.run.keys, rest.keys) < 0 {
			m.order = append(m.order, feet[next].index)
			next++
		}
		m.order = append(m.order, len(feet)+place.index)
	}
	for _, place := range feet[next:] {
		m.order = append(m.order, place.index)
	}
}

// faceRun is a stretch of faces in paint order. Small places are sorted instead
// of thousands of full scene records.
type faceRun struct {
	keys   []faceSortKey // in the faces' own order
	places []facePlace   // in paint order
}

// facePlace is a face by its place in its run.
type facePlace struct {
	depth float64
	index int
}

// sort puts faces in paint order; faces level in every key keep their authored
// one. It reports false when the last order still holds: that is exactly while
// the sequence of sort keys is unchanged.
func (run *faceRun) sort(faces []worldMeshFace) (changed bool) {
	changed = len(run.keys) != len(faces)
	run.keys = slices.Grow(run.keys[:0], len(faces))[:len(faces)]
	for i := range faces {
		// Reuse the keys for every comparison so sorting does not walk the
		// vertex buffers.
		if key := faces[i].sortKey(); changed || key != run.keys[i] {
			run.keys[i], changed = key, true
		}
	}
	if !changed {
		return false
	}
	run.places = slices.Grow(run.places[:0], len(faces))[:len(faces)]
	for i := range run.places {
		run.places[i] = facePlace{run.keys[i].depth, i}
	}
	slices.SortFunc(run.places, func(a, b facePlace) int {
		if c := compareFacePlaces(a, b, run.keys, run.keys); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})
	return true
}

// compareFacePlaces is compareFacePaint for places of runs with these keys. The
// depth beside the index settles nearly every pair.
func compareFacePlaces(a, b facePlace, aKeys, bKeys []faceSortKey) int {
	if c := comparePaintDepth(a.depth, b.depth); c != 0 {
		return c
	}
	return compareFacePaint(&aKeys[a.index], &bKeys[b.index])
}

// faceSortKey is what the face painter order reads of a face.
type faceSortKey struct {
	depth, natural float64
	after          spritePaintKey
	pinned         bool
}

// triangleBounds is a triangle's box on the screen.
func triangleBounds(v *[3]ebiten.Vertex) (left, right, top, bottom float32) {
	a, b, c := &v[0], &v[1], &v[2]
	return min(a.DstX, b.DstX, c.DstX), max(a.DstX, b.DstX, c.DstX), min(a.DstY, b.DstY, c.DstY), max(a.DstY, b.DstY, c.DstY)
}

func (f *worldMeshFace) sortKey() faceSortKey {
	return faceSortKey{f.depth, f.natural, f.after, f.pinned}
}

// naturalDepth is the face's depth before placeAmongArms moved it.
func (f *faceSortKey) naturalDepth() float64 {
	if f.natural != 0 {
		return f.natural
	}
	return f.depth
}

// compareFacePaint is the face painter order, far to near, in step with
// paintsBefore.
func compareFacePaint(a, b *faceSortKey) int {
	if c := comparePaintDepth(a.depth, b.depth); c != 0 {
		return c
	}
	if a.pinned != b.pinned {
		if a.pinned {
			return 1
		}
		return -1
	}
	if a.pinned {
		if c := compareSpritePaintKeys(a.after, b.after); c != 0 {
			return c
		}
	}
	if a.natural == 0 && b.natural == 0 {
		return 0 // The primary depth comparison already resolved this tie.
	}
	return comparePaintDepth(a.naturalDepth(), b.naturalDepth())
}

func (m *worldMeshRenderer) paintsBefore(s spritePaintKey) bool {
	return m.nextFace < len(m.order) && m.faces[m.order[m.nextFace]].paintsBefore(s)
}

// Merge the face stream with the sprite painter, flushing only at an actual
// scenery/actor boundary. Transparent openings retain the correct background.
// place is the sprite's place in the painter order, or paintsLast.
func (r *Renderer) drawWorldFacesBefore(dst *ebiten.Image, sprite spritePaintKey, place int) {
	r.queueWorldFacesBefore(sprite, place)
	r.drawWaitingFaces(dst)
}

// waitingFaces are the faces due before the sprites already painted that no
// sprite has parted yet: the feet of a row of trees go out in one draw.
type waitingFaces struct {
	places []int // in worldMeshRenderer.order
	// edges tells that all of them dress the foot of an obstacle, and columns
	// has a bit for every waitColumn screen columns they reach into.
	edges   bool
	columns []uint64
}

// waitColumn is how many screen columns share a bit of waitingFaces.columns.
const waitColumn = 8

// reach is the bits of columns left..right.
func (w *waitingFaces) reach(left, right float32) (from, to int) {
	return int(max(left, 0)) / waitColumn, min(int(max(right, 0))/waitColumn, len(w.columns)*64-1)
}

func (w *waitingFaces) mark(left, right float32) {
	from, to := w.reach(left, right)
	for i := from; i <= to; i++ {
		w.columns[i/64] |= 1 << (i % 64)
	}
}

func (w *waitingFaces) meets(left, right float32) bool {
	from, to := w.reach(left, right)
	for i := from; i <= to; i++ {
		if w.columns[i/64]&(1<<(i%64)) != 0 {
			return true
		}
	}
	return false
}

// queueWorldFacesBefore lets the faces due before the sprite wait. A face level
// with the sprite in depth paints first unless it is pinned after a tree arm
// the sprite does not follow (paintsBefore).
func (r *Renderer) queueWorldFacesBefore(sprite spritePaintKey, place int) {
	m := &r.worldMesh
	w := &m.waiting
	for ; m.paintsBefore(sprite); m.nextFace++ {
		i := m.order[m.nextFace]
		edge := m.edgeFace(i)
		var left, right float32
		if edge {
			var top, bottom float32
			left, right, top, bottom = triangleBounds(&m.faces[i].vertices)
			if r.edgeCovered(left, right, top, bottom, place) {
				continue
			}
		}
		if len(w.places) == 0 {
			w.edges = true
			words := r.game.worldWidth()/waitColumn/64 + 1
			w.columns = slices.Grow(w.columns[:0], words)[:words]
			clear(w.columns)
		}
		w.places = append(w.places, m.nextFace)
		w.edges = w.edges && edge
		if w.edges {
			w.mark(left-1, right+1)
		}
	}
}

// outlasts reports whether the waiting faces may be drawn after the tree arm
// at this place: it is painted beside all of them, or not at all.
func (r *Renderer) outlasts(s *UnifiedSpriteRenderData, place int) bool {
	w := &r.worldMesh.waiting
	if !w.edges || s.spriteType != SpriteTypeTree || !s.treeArmOnly || s.panelArms != 0 ||
		!r.crossedTileDrawsAsStandee(world.GlobalTileManager.GetRenderType(s.tileType)) {
		return false
	}
	slab, ok := r.crossArmSlab(s)
	if !ok {
		return true
	}
	left, right := max(slab.minX, s.treeArmLo), min(slab.maxX, s.treeArmHi)
	if left > right || !w.meets(float32(left-1), float32(right+2)) {
		return true
	}
	if !r.treeCover.ready {
		return false
	}
	r.treeCover.place = uint16(place + 1)
	hidden := r.armHidden(&slab, left, right)
	r.treeCover.place = 0
	return hidden
}

func (r *Renderer) drawWaitingFaces(dst *ebiten.Image) {
	m := &r.worldMesh
	if len(m.waiting.places) == 0 {
		return
	}
	r.flushCrossSheet()
	r.flushAuraCurtains(dst)
	r.flushDeckSides(dst)
	for _, place := range m.waiting.places {
		i := m.order[place]
		if len(m.vertices) > 60000 {
			r.flushWorldFaces(dst)
		}
		own := i >= m.hover.first && i < m.hover.last
		if !own {
			r.drawPropModelHoverHalo(dst)
		}
		r.drawPropWards(dst, place, true)
		r.appendWorldFace(dst, i)
		r.drawPropWards(dst, place, false)
		if own {
			m.hover.painted, m.hover.pending = m.faces[i].depth, true
		}
	}
	m.waiting.places = m.waiting.places[:0]
	r.drawPropModelHoverHalo(dst)
	r.flushWorldFaces(dst)
}

// paintsLast stands for a place after every sprite: no tree paints over it.
const paintsLast = math.MaxUint16

// edgeFace reports whether face i belongs to the foot of an obstacle.
func (m *worldMeshRenderer) edgeFace(i int) bool { return i < m.feet.drawn }

// edgeCovered reports whether a face of the foot of an obstacle, by its box on
// the screen, shows nowhere: it lies beside the view, where a tree arm cut it,
// or near trees painted from place on hide all of it.
func (r *Renderer) edgeCovered(left, right, top, bottom float32, place int) bool {
	return right <= 0 || left >= float32(r.game.worldWidth()) ||
		r.treeCover.hides(float64(left), float64(right), float64(top), float64(bottom), uint16(place))
}

// hoveredPropRim rims the hovered model: the faces it drew and what floats over
// them, in one silhouette. cols limits the rim to a part of it.
func (r *Renderer) hoveredPropRim(dst *ebiten.Image, cols hoverHaloColumns) {
	m := &r.worldMesh
	flat, _, _ := propFaceBounds(m.hover.faces)
	figures := func(visit func(floatingShape)) {
		for _, s := range r.floatingShapes {
			if s.npc == r.hover.npc {
				visit(s)
			}
		}
	}
	figures(func(s floatingShape) {
		left, top, right, bottom := r.game.floatingBounds(&s, false)
		flat.left, flat.top, flat.right, flat.bottom = min(flat.left, left), min(flat.top, top), max(flat.right, right), max(flat.bottom, bottom)
		flat.depth = min(flat.depth, s.depth)
	})
	glow, owner := r.game.config.Graphics.NPC.HoverHalo, any(r.hover.npc)
	if r.hover.monster != nil {
		glow, owner = r.game.config.Graphics.Monster.HoverHalo, r.hover.monster
	}
	r.drawHoverHalo(dst, glow, owner, &flat, cols, func(mask *ebiten.Image) {
		if p := worldRaster(mask); p != nil && !m.hoversBody() {
			m.projectHoveredFaces(p)
			r.drawProjectedWorldFaces(mask, p, m.hover.projected.vertices, m.hover.projected.indices)
		} else {
			for i := m.hover.first; i < m.hover.last; i++ {
				r.appendWorldFace(mask, i)
			}
			r.flushWorldFaces(mask)
		}
		figures(func(s floatingShape) { r.drawFloatingShape(mask, s, true) })
	})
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
	// A body is painted whole, and maybe ahead of its own faces (paintAhead).
	cols := hoverHaloColumns{banded: !m.hoversBody(), after: m.hover.rimmed, upTo: m.hover.painted}
	m.hover.rimmed, m.hover.pending = m.hover.painted, false
	r.hoveredPropRim(dst, cols)
}

// worldOverlapScratch is order's reusable storage: the faces'
// screen triangles, and a grid of screen cells listing the faces placed in
// each so far, nearest last.
type worldOverlapScratch struct {
	faces   []worldScreenTriangle
	visible worldScreenPolygon // the part of the face being placed inside the view
	cells   [][]worldOverlapEntry
	near    []float64 // per cell, the nearest painter depth in it
	seen    []uint32  // per face, the stamp of the last face tested against it
	stamp   uint32
}

type worldScreenTriangle struct {
	box    [4]float32 // left, top, right, bottom
	corner [3][2]float32
	normal [3][2]float32 // unit edge normals, pointing inside
	flat   bool          // thinner than worldOverlapSlack: overlaps nothing
}

// worldScreenPolygon is a convex screen polygon: a triangle clipped by the
// view's four edges.
type worldScreenPolygon struct {
	n      int
	box    [4]float32 // left, top, right, bottom
	corner [7][2]float32
	normal [7][2]float32 // unit edge normals, pointing inside
}

type worldOverlapEntry struct {
	depth float64
	face  int32
}

// worldOverlapGridDivisor sets the grid at sqrt(faces)/divisor cells a side:
// finer cells cost more cells per face, coarser ones more faces per cell.
// Measured on the shipped prop models; an algorithm trade-off, not content.
const worldOverlapGridDivisor = 2

// worldOverlapSlack is how far, in pixels, one triangle may reach into
// another and still only touch it: faces sharing an edge do not overlap.
const worldOverlapSlack = 1e-3

// worldOverlapView is the part of the perspective view where overlaps
// count: columns [0, w], and over any run of columns the rows some column of
// it shows on screen. Without Panini that is every row of [0, h]; Panini
// moves rows near the centre column off the top and bottom of the screen.
type worldOverlapView struct {
	w, h       float32
	projection paniniProjection
}

// rows is the band of perspective rows shown in some column of [left, right],
// widened by paniniKnotError: the rasterizer's strip map places geometry up
// to that far from the exact projection the band comes from (on views up to
// 172 degrees; RENDERING.md says what wider ones keep).
func (v *worldOverlapView) rows(left, right float32) (top, bottom float32) {
	t, b := v.projection.sourceRows(float64(left), float64(right), float64(v.h))
	if v.projection.distance == 0 {
		return float32(t), float32(b)
	}
	return max(0, float32(t-paniniKnotError)), min(v.h, float32(b+paniniKnotError))
}

// shows reports whether the part of p inside t reaches a row its column
// shows. Under Panini the rows shown dip toward the horizon at the centre
// column, so two faces each shown at an end can overlap only off screen.
// How far a point lies below the top row shown, and above the bottom one, is
// convex in the point, so over a convex region each is largest at a corner:
// the region reaches the shown rows iff a corner lies below the top row and
// a corner above the bottom row (between those two it crosses the band).
func (v *worldOverlapView) shows(t *worldScreenTriangle, p *worldScreenPolygon) bool {
	if v.projection.distance == 0 {
		return true
	}
	var a, b [10][2]float32
	in, out := &a, &b
	n := copy(in[:], p.corner[:p.n])
	for k := range 3 {
		inside := func(c [2]float32) float32 {
			return t.normal[k][0]*(c[0]-t.corner[k][0]) + t.normal[k][1]*(c[1]-t.corner[k][1])
		}
		m := 0
		for i := range n {
			c, d := in[i], in[(i+1)%n]
			dc, dd := inside(c), inside(d)
			if dc >= 0 {
				out[m], m = c, m+1
			}
			if (dc < 0 && dd > 0) || (dc > 0 && dd < 0) {
				f := dc / (dc - dd)
				out[m], m = [2]float32{c[0] + (d[0]-c[0])*f, c[1] + (d[1]-c[1])*f}, m+1
			}
		}
		if m < 3 {
			return true // overlaps found area float32 cannot cut out: keep the order
		}
		in, out, n = out, in, m
	}
	above, below := false, false
	for _, c := range in[:n] {
		top, bottom := v.rows(c[0], c[0])
		above, below = above || c[1] >= top, below || c[1] <= bottom
	}
	return above && below
}

// order makes faces, listed in paint order, keep that order wherever two of
// them overlap on screen: a face's painter depth drops to the nearest depth
// among the earlier faces it overlaps inside the view. The others keep their
// own depths, so sprites still sort among them by position, and a floor wash
// (infinitely deep) stays under them all. The painter sorts every face by
// depth and keeps equal ones in index order.
func (s *worldOverlapScratch) order(faces []worldMeshFace, view worldOverlapView) {
	n := len(faces)
	if n < 2 {
		return
	}

	s.faces = s.faces[:0]
	lo := [2]float32{float32(math.Inf(1)), float32(math.Inf(1))}
	hi := [2]float32{float32(math.Inf(-1)), float32(math.Inf(-1))}
	for i := range faces {
		t := newWorldScreenTriangle(&faces[i].vertices)
		s.faces = append(s.faces, t)
		lo = [2]float32{min(lo[0], t.box[0]), min(lo[1], t.box[1])}
		hi = [2]float32{max(hi[0], t.box[2]), max(hi[1], t.box[3])}
	}
	// The centre column has the narrowest visible band under Panini.
	// If the entire model fits there, every intersection is on a visible
	// row, so the ordinary rectangular overlap test gives the same order.
	if view.projection.distance != 0 && view.projection.horizon >= 0 && view.projection.horizon <= float64(view.h) {
		center := float32(view.projection.center)
		if top, bottom := view.rows(center, center); lo[1] >= top && hi[1] <= bottom {
			view.projection = paniniProjection{}
		}
	}
	// A face cut at the camera plane reaches far off screen (projectTriangle);
	// the cells cover only the view, and each face goes in by its part inside it.
	lo = [2]float32{max(lo[0], 0), max(lo[1], 0)}
	hi = [2]float32{min(hi[0], view.w), min(hi[1], view.h)}
	g := max(1, min(64, int(math.Sqrt(float64(n)))/worldOverlapGridDivisor))
	cw, ch := max(1e-3, (hi[0]-lo[0])/float32(g)), max(1e-3, (hi[1]-lo[1])/float32(g))
	cell := func(v, origin, size float32) int { return min(g-1, max(0, int((v-origin)/size))) }
	if cap(s.cells) < g*g {
		s.cells, s.near = make([][]worldOverlapEntry, g*g), make([]float64, g*g)
	}
	s.cells, s.near = s.cells[:g*g], s.near[:g*g]
	for c := range s.cells {
		s.cells[c], s.near[c] = s.cells[c][:0], math.Inf(1)
	}
	if cap(s.seen) < n {
		s.seen, s.stamp = make([]uint32, n), 0
	}
	s.seen = s.seen[:n]
	for j := range n {
		t := &s.faces[j]
		if t.flat || math.IsInf(faces[j].depth, 1) || !s.visible.clip(t, &view) {
			continue
		}
		if s.stamp++; s.stamp == 0 {
			clear(s.seen[:cap(s.seen)])
			s.stamp = 1
		}
		v := &s.visible.box
		x0, x1 := cell(v[0], lo[0], cw), cell(v[2], lo[0], cw)
		y0, y1 := cell(v[1], lo[1], ch), cell(v[3], lo[1], ch)
		face := &faces[j]
		depth := face.depth
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				if s.near[y*g+x] >= depth {
					continue
				}
				// Nearest first: the first overlap is the nearest in this cell.
				list := s.cells[y*g+x]
				for k := len(list) - 1; k >= 0 && list[k].depth < depth; k-- {
					i := list[k].face
					if s.seen[i] == s.stamp {
						continue
					}
					s.seen[i] = s.stamp
					if o := &s.faces[i]; o.meets(&s.visible.box) && o.overlaps(&s.visible) && view.shows(o, &s.visible) {
						depth = list[k].depth
						break
					}
				}
			}
		}
		face.depth = depth
		entry := worldOverlapEntry{depth, int32(j)}
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				c := y*g + x
				list := append(s.cells[c], entry)
				k := len(list) - 1
				for ; k > 0 && list[k-1].depth < depth; k-- {
					list[k] = list[k-1]
				}
				list[k] = entry
				s.cells[c], s.near[c] = list, list[len(list)-1].depth
			}
		}
	}
}

func newWorldScreenTriangle(v *[3]ebiten.Vertex) worldScreenTriangle {
	left, right, top, bottom := triangleBounds(v)
	t := worldScreenTriangle{
		box:    [4]float32{left, top, right, bottom},
		corner: [3][2]float32{{v[0].DstX, v[0].DstY}, {v[1].DstX, v[1].DstY}, {v[2].DstX, v[2].DstY}},
	}
	c := &t.corner
	area := (c[1][0]-c[0][0])*(c[2][1]-c[0][1]) - (c[2][0]-c[0][0])*(c[1][1]-c[0][1])
	if worldScreenSliver(area, c[:]) {
		t.flat = true
		return t
	}
	sign := float32(1)
	if area < 0 {
		sign = -1
	}
	for k := range 3 {
		ex, ey := c[(k+1)%3][0]-c[k][0], c[(k+1)%3][1]-c[k][1]
		scale := sign / float32(math.Sqrt(float64(ex*ex+ey*ey)))
		t.normal[k] = [2]float32{-ey * scale, ex * scale}
	}
	return t
}

// clip sets p to the part of t inside view and reports whether it has any
// area. The rows come from the columns the face keeps once cut to the view's
// sides.
func (p *worldScreenPolygon) clip(t *worldScreenTriangle, view *worldOverlapView) bool {
	w := view.w
	if top, bottom := view.rows(max(0, t.box[0]), min(w, t.box[2])); t.box[0] >= 0 && t.box[2] <= w && t.box[1] >= top && t.box[3] <= bottom {
		p.n, p.box = 3, t.box
		copy(p.corner[:], t.corner[:])
		copy(p.normal[:], t.normal[:])
		return true
	}
	// In float64 a cut lands within a hair of its true place, so only corners
	// that are one in fact merge, and a thin face keeps its true width until
	// worldScreenSliver judges it.
	var a, b [7][2]float64
	in, out := &a, &b
	n := 3
	for i, c := range t.corner {
		in[i] = [2]float64{float64(c[0]), float64(c[1])}
	}
	var top, bottom float64
	for edge := range 4 {
		if edge == 2 {
			left, right := in[0][0], in[0][0]
			for _, c := range in[1:n] {
				left, right = min(left, c[0]), max(right, c[0])
			}
			t32, b32 := view.rows(float32(left), float32(right))
			top, bottom = float64(t32), float64(b32)
		}
		// Signed distance inside the edge: left, right, top, bottom.
		inside := func(c [2]float64) float64 {
			return [4]float64{c[0], float64(w) - c[0], c[1] - top, bottom - c[1]}[edge]
		}
		line := [4]float64{0, float64(w), top, bottom}[edge]
		m := 0
		for i := range n {
			a, b := in[i], in[(i+1)%n]
			da, db := inside(a), inside(b)
			if da >= 0 {
				out[m], m = a, m+1
			}
			// Only a side crossing the edge is cut, and the cut lies on the
			// edge exactly: a corner already on it stays the one corner there.
			if (da < 0 && db > 0) || (da > 0 && db < 0) {
				f := da / (da - db)
				c := [2]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f}
				c[edge/2] = line
				out[m], m = c, m+1
			}
		}
		n = 0
		for _, c := range out[:m] {
			if n == 0 || !worldScreenSame(c, in[n-1]) {
				in[n], n = c, n+1
			}
		}
		if n > 1 && worldScreenSame(in[n-1], in[0]) {
			n--
		}
		if n < 3 {
			return false
		}
	}
	// Twice the area about the first corner.
	area := 0.
	o := in[0]
	for i := range n {
		a, b := in[i], in[(i+1)%n]
		area += (a[0]-o[0])*(b[1]-o[1]) - (b[0]-o[0])*(a[1]-o[1])
	}
	if worldScreenSliver(area, in[:n]) {
		return false
	}
	sign := 1.
	if area < 0 {
		sign = -1
	}
	p.n = n
	p.box = [4]float32{float32(o[0]), float32(o[1]), float32(o[0]), float32(o[1])}
	for k := range n {
		c, d := in[k], in[(k+1)%n]
		ex, ey := d[0]-c[0], d[1]-c[1]
		scale := sign / math.Sqrt(ex*ex+ey*ey)
		p.normal[k] = [2]float32{float32(-ey * scale), float32(ex * scale)}
		p.corner[k] = [2]float32{float32(c[0]), float32(c[1])}
		p.box = [4]float32{min(p.box[0], p.corner[k][0]), min(p.box[1], p.corner[k][1]), max(p.box[2], p.corner[k][0]), max(p.box[3], p.corner[k][1])}
	}
	return true
}

// worldClipMerge is how close, in pixels, two corners of a clipped face lie
// to count as one: far above the error of a float64 cut at 4K, far below the
// width worldScreenSliver lets a face keep (worldOverlapSlack).
const worldClipMerge = 1e-6

func worldScreenSame(a, b [2]float64) bool {
	dx, dy := a[0]-b[0], a[1]-b[1]
	return dx*dx+dy*dy <= worldClipMerge*worldClipMerge
}

// worldScreenSliver reports whether a convex polygon with these corners and
// twice its signed area is no thicker than worldOverlapSlack across its
// longest edge: whatever it crosses, it only touches.
func worldScreenSliver[F float32 | float64](area F, corners [][2]F) bool {
	longest := F(0)
	for i, a := range corners {
		b := corners[(i+1)%len(corners)]
		longest = max(longest, (b[0]-a[0])*(b[0]-a[0])+(b[1]-a[1])*(b[1]-a[1]))
	}
	return area*area <= worldOverlapSlack*worldOverlapSlack*longest
}

// meets reports the triangle's screen bounds overlapping box.
func (t *worldScreenTriangle) meets(box *[4]float32) bool {
	return t.box[0] < box[2] && box[0] < t.box[2] && t.box[1] < box[3] && box[1] < t.box[3]
}

// outsideWorldEdge tests the first three corners of either polygon. Most
// faces are unclipped, so these are usually all the corners.
func outsideWorldEdge(c *[3][2]float32, n, o [2]float32) bool {
	return n[0]*(c[0][0]-o[0])+n[1]*(c[0][1]-o[1]) <= worldOverlapSlack &&
		n[0]*(c[1][0]-o[0])+n[1]*(c[1][1]-o[1]) <= worldOverlapSlack &&
		n[0]*(c[2][0]-o[0])+n[1]*(c[2][1]-o[1]) <= worldOverlapSlack
}

// overlaps reports the triangle and p sharing area: no edge of either
// leaves the other wholly outside it.
func (t *worldScreenTriangle) overlaps(p *worldScreenPolygon) bool {
	for k := range 3 {
		n, o := t.normal[k], t.corner[k]
		if !outsideWorldEdge((*[3][2]float32)(p.corner[:]), n, o) {
			continue
		}
		outside := true
		for i := 3; outside && i < p.n; i++ {
			outside = n[0]*(p.corner[i][0]-o[0])+n[1]*(p.corner[i][1]-o[1]) <= worldOverlapSlack
		}
		if outside {
			return false
		}
	}
	for k := range p.n {
		if outsideWorldEdge(&t.corner, p.normal[k], p.corner[k]) {
			return false
		}
	}
	return true
}

// hoversBody reports a hovered model that paints as one body.
func (m *worldMeshRenderer) hoversBody() bool {
	return m.hover.first < m.hover.last && m.faces[m.hover.first].body != nil
}

// projectHoveredFaces projects the hovered prop's faces through p, once a frame.
func (m *worldMeshRenderer) projectHoveredFaces(p *paniniRasterizer) {
	h := &m.hover
	if h.ready == p {
		return
	}
	h.ready = p
	h.projected.reset()
	h.rank = slices.Grow(h.rank[:0], h.last-h.first)[:h.last-h.first]
	for _, i := range m.order {
		if i < h.first || i >= h.last {
			continue
		}
		h.rank[i-h.first] = len(h.projected.ends)
		h.projected.add(p, &m.faces[i])
	}
}

// bentFaces are faces through a view projection, one after another: the i-th
// stops at ends[i] in vertices and indices.
type bentFaces struct {
	vertices []ebiten.Vertex
	indices  []uint32
	ends     [][2]int
}

func (b *bentFaces) reset() {
	b.vertices, b.indices, b.ends = b.vertices[:0], b.indices[:0], b.ends[:0]
}

// start is where the i-th face starts in vertices and indices.
func (b *bentFaces) start(i int) [2]int {
	if i == 0 {
		return [2]int{}
	}
	return b.ends[i-1]
}

func (b *bentFaces) add(p *paniniRasterizer, face *worldMeshFace) {
	b.vertices, b.indices = projectWorldTrianglesInto(p, face.vertices[:], weaponTriangleIndices, b.vertices, b.indices)
	b.ends = append(b.ends, [2]int{len(b.vertices), len(b.indices)})
}

// bendQueued bends the plain faces queued so far behind those in m.bent.
func (m *worldMeshRenderer) bendQueued(p *paniniRasterizer) {
	if len(m.indices) == 0 {
		return
	}
	m.bent.vertices, m.bent.indices = projectWorldTrianglesInto(p, m.vertices, m.indices, m.bent.vertices, m.bent.indices)
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
}

// Adjacent faces share one material submission without changing painter
// order. The hovered prop's faces, unless layered, queue as they were projected
// for its rim; a run of them and a run of other faces are submitted apart.
func (r *Renderer) appendWorldFace(dst *ebiten.Image, index int) {
	m := &r.worldMesh
	if body := m.faces[index].body; body != nil {
		if len(m.layer.bodies) == 0 {
			r.flushWorldFaces(dst)
		}
		m.layer.bodies = append(m.layer.bodies, body)
		return
	}
	if len(m.layer.bodies) != 0 {
		r.flushWorldFaces(dst)
	}
	h := &m.hover
	p := worldRaster(dst)
	layered := m.faces[index].layered
	if layered != m.layer.queued {
		r.flushWorldFaces(dst)
		m.layer.queued = layered
	}
	if p == nil && !m.opts.AntiAlias && !layered {
		// Classic and Wide already have final pixel coordinates. Panini
		// applies the same test after projection. Keep the original faces
		// for sorting, picking and the hover outline in every view.
		v := &m.faces[index].vertices
		x := [3]float32{v[0].DstX, v[1].DstX, v[2].DstX}
		y := [3]float32{v[0].DstY, v[1].DstY, v[2].DstY}
		if emptyPixelBounds(&x, &y) {
			return
		}
	}
	if p != nil && !layered && index >= h.first && index < h.last {
		if len(m.indices)+len(m.bent.indices) != 0 {
			r.flushWorldFaces(dst)
		}
		m.projectHoveredFaces(p)
		rank := h.rank[index-h.first]
		if len(h.queued.indices) != 0 && rank != h.queued.to {
			r.flushWorldFaces(dst)
		}
		if len(h.queued.indices) == 0 {
			h.queued.from = rank
		}
		h.queued.to = rank + 1
		base := uint32(h.projected.start(h.queued.from)[0])
		for _, v := range h.projected.indices[h.projected.start(rank)[1]:h.projected.ends[rank][1]] {
			h.queued.indices = append(h.queued.indices, v-base)
		}
		return
	}
	if len(h.queued.indices) != 0 {
		r.flushWorldFaces(dst)
	}
	if p != nil && m.edgeFace(index) && m.feet.bentBy == p {
		m.bendQueued(p)
		from, to := m.feet.bent.start(index), m.feet.bent.ends[index]
		shift := uint32(len(m.bent.vertices) - from[0])
		m.bent.vertices = append(m.bent.vertices, m.feet.bent.vertices[from[0]:to[0]]...)
		for _, v := range m.feet.bent.indices[from[1]:to[1]] {
			m.bent.indices = append(m.bent.indices, v+shift)
		}
		return
	}
	base := uint16(len(m.vertices))
	m.vertices = append(m.vertices, m.faces[index].vertices[:]...)
	m.indices = append(m.indices, base, base+1, base+2)
}

func (r *Renderer) flushWorldFaces(dst *ebiten.Image) {
	m := &r.worldMesh
	r.drawLayerBodies(dst)
	if queued := &m.hover.queued; len(queued.indices) != 0 {
		vertices := m.hover.projected.vertices[m.hover.projected.start(queued.from)[0]:m.hover.projected.ends[queued.to-1][0]]
		r.drawProjectedWorldFaces(dst, worldRaster(dst), vertices, queued.indices)
		queued.indices = queued.indices[:0]
	}
	if len(m.indices)+len(m.bent.indices) == 0 {
		return
	}
	if m.layer.queued {
		r.drawWorldLayer(dst)
		m.layer.queued = false
	} else if p := worldRaster(dst); p != nil {
		m.bendQueued(p)
		r.drawProjectedWorldFaces(dst, p, m.bent.vertices, m.bent.indices)
		m.bent.reset()
	} else {
		r.bindWorldMaterialUniforms()
		worldDrawTrianglesShader(dst, m.vertices, m.indices, shaderProgram(worldProgram), &m.opts)
	}
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
}

// drawProjectedWorldFaces submits faces p has already projected.
func (r *Renderer) drawProjectedWorldFaces(dst *ebiten.Image, p *paniniRasterizer, vertices []ebiten.Vertex, indices []uint32) {
	if len(indices) == 0 {
		return
	}
	r.bindWorldMaterialUniforms()
	opts := worldShaderOptions(p, &r.worldMesh.opts)
	dst.DrawTrianglesShader32(vertices, indices, shaderProgram(worldProgram), &opts)
}

// Static armed models cache tile-space topology, normals and material UVs. A
// prop's or trap's projection and light are kept while its key holds
// (propProjectionKey); only visibility is tested again every frame.
type worldModelTriangle struct {
	points         [3]worldModelPoint
	normal, center worldModelPoint
	uv             [3][2]float64
	rgb            [3]int
	material       int
	alpha          float64
	// socket, counted from 1, is what lights this face when it shines
	// (propPose); dark is the share of its colour the face keeps without.
	socket int8
	dark   float32
	// A rounded face is a flat piece of a curved surface: round is where the
	// surface faces at each corner, and light runs smoothly between them.
	rounded bool
	round   [3]worldModelPoint
	fit     faceFit
	// part, counted from 1, is the convex part of its model the face was built
	// as; 0 leaves the face tree to find it by the corners faces share.
	part uint16
	// A buried face closes the part where it stands on another: it is never
	// drawn, but what reaches into the part behind it is hidden (worldClipHidden).
	buried bool
}

// Constant for a model during a draw. The builder is reset at each placement.
type modelProjection struct {
	eye            worldModelPoint
	horizon, focal float64
	width, height  float32
}

type modelPlacement struct {
	view                 modelProjection
	origin, axisX, axisY [2]float64
	x, y, ts             float64
	within               float64 // painter depth of the body standing in the model, or 0 (bodyWithin)
}

type worldModelBuilder struct {
	modelPlacement
	faces                         *[]worldMeshFace
	triangles                     []worldModelTriangle
	progress, alpha               float64
	accent                        [3]int
	fireScale, fireSeed, fireBase float64
	fill                          float64 // diffuse light from a fixture's own emitter
	front                         float64 // a lore front's pace (spellWorldStyles front)
	// arms are the tree arms the faces keep their side of (placeAmongArms).
	arms    []treeArmBound
	layered bool // the model draws as propModel.layered says
	// behind is how far past its middle a layered model paints: a backdrop's
	// reach, else 0.
	behind float64
	parts  uint16 // how many convex parts it has (nextPart)
	coarse bool   // builds propModel.far: the kit leaves out what is too small to see there
}

type worldClipPoint struct{ x, z, height, u, v, shade, spec float64 }

func (b *worldModelBuilder) triangle(a, c, d worldModelPoint, rgb [3]int, material int, alpha float64) {
	n := worldTriangleNormal(a, c, d)
	length := math.Sqrt(n.dot(n))
	if length < 1e-10 {
		return
	}
	nx, ny, nz := n.x/length, n.y/length, n.z/length
	face := worldModelTriangle{points: [3]worldModelPoint{a, c, d}, normal: worldModelPoint{nx, ny, nz}, center: worldTriangleCenter(a, c, d), rgb: rgb, material: material, alpha: alpha}
	for i, p := range face.points {
		u, v := p.x, p.y
		if math.Abs(nz) < .6 {
			if math.Abs(nx) > math.Abs(ny) {
				u, v = p.y, p.z
			} else {
				u, v = p.x, p.z
			}
		}
		if material == worldGlass || material == worldStream {
			u, v = p.x+p.y*.6, p.z
		}
		face.uv[i] = [2]float64{u, v}
	}
	b.triangles = append(b.triangles, face)
}

// worldWallDepthSlack is how far behind the wall's drawn face, in world units,
// a mesh fragment still shows; wall_column.kageinc repeats it.
const worldWallDepthSlack = .07

const (
	worldModelNear = 1.0
	worldUVScale   = 1024 // pixel-unit atlas precision, paired with world_material.kageinc
)

// clipNear appends to dst the part of a convex polygon at least near away from
// the eye. between is the point the share t of the way from p to q.
func clipNear[T any](dst, polygon []T, near float64, depth func(T) float64, between func(p, q T, t float64) T) []T {
	for i, p := range polygon {
		q := polygon[(i+1)%len(polygon)]
		from, to := depth(p), depth(q)
		if from >= near {
			dst = append(dst, p)
		}
		if (from >= near) != (to >= near) {
			dst = append(dst, between(p, q, (near-from)/(to-from)))
		}
	}
	return dst
}

// facing is how far before the face's plane the eye stands. A face turned away
// is hidden, unless it is drawn from both sides.
func (f *worldModelTriangle) facing(eye worldModelPoint) (facing float64, hidden bool) {
	facing = f.normal.dot(eye.minus(f.center))
	return facing, f.buried || facing < 0 && !worldTwoSided(f.material)
}

// bodyDepth is the one painter depth of a layered model.
func (b *worldModelBuilder) bodyDepth() float64 { return b.origin[1] + b.behind }

func (b *worldModelBuilder) projectTriangle(face *worldModelTriangle) {
	if facing, hidden := face.facing(b.view.eye); !hidden {
		b.projectFacing(face, facing, face.rgb, face.alpha)
	}
}

// projectFacing is projectTriangle for a face known to show; facing is its
// distance from the eye (worldModelTriangle.facing).
func (b *worldModelBuilder) projectFacing(face *worldModelTriangle, facing float64, rgb [3]int, alpha float64) {
	nx, ny, nz := face.normal.x, face.normal.y, face.normal.z
	mx, my, mz := face.center.x, face.center.y, face.center.z
	view := b.view
	eye := view.eye
	ex, ey, ez := eye.x-mx, eye.y-my, eye.z-mz
	if facing < 0 {
		nx, ny, nz = -nx, -ny, -nz
	}
	shade := .3 + .7*math.Max(0, nx*(-.35)+ny*(-.45)+nz*.82)
	shade += (1 - shade) * b.fill
	fitted := worldFitted(face.material)
	// Ground cover stores pattern variation here. Stalactites use it
	// for clipping at the lower wall lip.
	eyeLength, spec := 0., b.fireSeed
	if !fitted && (face.material < worldGrass || face.material > worldLavaSpike) {
		eyeLength = math.Max(1e-6, math.Sqrt(ex*ex+ey*ey+ez*ez))
		spec = glint(nx*(-.35+ex/eyeLength) + ny*(-.45+ey/eyeLength) + nz*(.82+ez/eyeLength))
	}
	// Shade and material are constant across a face, including any vertices
	// introduced by clipping. Volume height is perspective-correct per vertex.
	vertex := weaponMaterialVertex(0, 0, 0, 0, rgb, alpha*b.alpha)
	vertex.Custom0, vertex.Custom1, vertex.Custom3 = float32(shade), float32(spec), float32(face.material)+worldWholeFace
	if worldLoreFront(face.material) {
		vertex.Custom0, vertex.Custom1 = float32(b.progress), float32(b.front)
	}
	if face.material == worldGlass || face.material == worldHologram {
		vertex.Custom1 = float32(math.Abs(facing) / eyeLength)
	}
	if face.material == worldPaper || worldLampCore(face.material) {
		vertex.Custom0 = float32(math.Max(0, facing/eyeLength))
		if face.material != worldPaper {
			vertex.Custom1 = float32(b.fireSeed)
		}
	}
	volume := worldVolume(face.material)
	if volume {
		vertex.Custom1 = float32(alpha)
		vertex.Custom3 = float32(face.material) + .125 + float32(b.fireSeed)*.75
		vertex.ColorR, vertex.ColorG, vertex.ColorB, vertex.ColorA = float32(eye.x), float32(eye.y), float32(eye.z-b.fireBase), float32(b.fireScale)
	}
	var source [3]worldClipPoint
	for i, p := range face.points {
		xx := b.origin[0] + p.x*b.axisX[0] + p.y*b.axisY[0]
		zz := b.origin[1] + p.x*b.axisX[1] + p.y*b.axisY[1]
		source[i] = worldClipPoint{xx, zz, p.z * b.ts, face.uv[i][0], face.uv[i][1], shade, spec}
		if fitted {
			n := worldModelPoint{nx, ny, nz}
			if face.rounded {
				n = face.round[i]
				if facing < 0 {
					n = worldModelPoint{-n.x, -n.y, -n.z}
				}
			}
			source[i].shade, source[i].spec = fittingLight(n, eye.minus(p), p.z)
		}
	}
	if fitted {
		face.fit.pack(&vertex)
	}
	// Only faces crossing the camera plane need a second polygon.
	const near = worldModelNear
	points := source[:]
	var clipped [4]worldClipPoint
	if min(source[0].z, source[1].z, source[2].z) < near {
		points = clipNear(clipped[:0], points, near, func(p worldClipPoint) float64 { return p.z }, func(p, q worldClipPoint, t float64) worldClipPoint {
			return worldClipPoint{p.x + (q.x-p.x)*t, near, p.height + (q.height-p.height)*t, p.u + (q.u-p.u)*t, p.v + (q.v-p.v)*t, p.shade + (q.shade-p.shade)*t, p.spec + (q.spec-p.spec)*t}
		})
	}
	for k := 1; k+1 < len(points); k++ {
		f := worldMeshFace{}
		for j, p := range [3]worldClipPoint{points[0], points[k], points[k+1]} {
			q := 1 / p.z
			vertex.DstX = float32(float64(view.width) * .5 * (1 + p.x*q))
			vertex.DstY = float32(view.horizon + view.focal*(eyeHeightTiles*b.ts-p.height)*q)
			// Keep the existing pixel-unit atlas precision.
			vertex.SrcX, vertex.SrcY = float32(p.u*q*worldUVScale), float32(p.v*q*worldUVScale)
			vertex.Custom2 = float32(q)
			if fitted {
				vertex.Custom0, vertex.Custom1 = float32(p.shade*q), float32(p.spec*q)
			}
			if face.material == worldLavaSpike {
				// Reciprocal distance at which this ray clears the lower course.
				vertex.Custom1 = float32((p.height/b.ts - eyeHeightTiles) * q / (1 - eyeHeightTiles))
			}
			if volume {
				vertex.Custom0 = float32((p.height/b.ts - b.fireBase) * q)
			}
			f.vertices[j] = vertex
			f.depth += p.z / 3
		}
		left, right, top, bottom := triangleBounds(&f.vertices)
		if right < 0 || left > view.width || bottom < 0 || top > view.height {
			continue
		}
		if len(b.arms) > 0 { // ground dressing: a plain opaque or shade material
			b.appendAmongArms(&f, (points[0].x+points[k].x+points[k+1].x)/3)
			continue
		}
		if b.layered {
			f.depth, f.layered = b.bodyDepth(), true
		} else if face.material == worldLoreStrip || face.material == worldLoreBurst || face.material == worldShadow {
			// Paint the floor wash before any upright geometry, including
			// its own flames. Wall clipping uses true per-pixel depth.
			f.depth = math.Inf(1)
		} else if worldLayered(face.material) {
			f.depth, f.layered = b.layerDepth(f.depth), true
		}
		*b.faces = append(*b.faces, f)
	}
}

// appendAmongArms adds a face of the ground dressing, cut where placeAmongArms
// asks. x is its centroid across the view, f.depth its centroid depth; the
// parts of a face keep both.
func (b *worldModelBuilder) appendAmongArms(f *worldMeshFace, x float64) {
	cut, split := placeAmongArms(f, x, f.depth, b.arms)
	if !split {
		*b.faces = append(*b.faces, *f)
		return
	}
	for j := range f.vertices {
		f.vertices[j].Custom3 = float32(int(f.vertices[j].Custom3)) + worldPartFace
	}
	var clipped [4]ebiten.Vertex
	for _, right := range [2]bool{false, true} {
		part := clipVertexPolygon(clipped[:0], f.vertices[:], 0, cut, right)
		for k := 1; k+1 < len(part); k++ {
			piece := *f
			piece.vertices = [3]ebiten.Vertex{part[0], part[k], part[k+1]}
			if v := &piece.vertices; !surfaceFlat(&v[0], &v[1], &v[2]) { // the cut ran through a corner
				b.appendAmongArms(&piece, x)
			}
		}
	}
}
func (b *worldModelBuilder) quad(a, c, d, e worldModelPoint, rgb [3]int, mat int, alpha float64) {
	b.triangle(a, c, d, rgb, mat, alpha)
	b.triangle(a, d, e, rgb, mat, alpha)
}
