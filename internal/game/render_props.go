package game

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
)

type propPose struct {
	model                   *propModel
	scale, co, si, progress float64
}

// sceneryPropFront is the nearest painter depth of one drawn scenery prop:
// its sprite's depth, or its model's nearest face.
type sceneryPropFront struct {
	npc   *character.NPC
	depth float64
}

// sceneryPropPaintGap keeps a monster strictly ahead of the props it covers.
const sceneryPropPaintGap = 1e-3

func npcIsSceneryProp(npc *character.NPC) bool {
	return npcRenderCatOf(npc) == catScenery
}

// sceneryPropUnderMonster is the one same-tile rule for painter and pointer:
// a scenery prop (barrel, chest, box pile) on the tile a monster is drawn on
// stays behind that monster and never takes its press. Depth cannot decide
// it: both stand near the tile centre and tie exactly after a TB snap.
func (g *MMGame) sceneryPropUnderMonster(npc *character.NPC, monsterTileX, monsterTileY int) bool {
	ts := float64(g.config.GetTileSize())
	return npcIsSceneryProp(npc) && TileIndex(npc.X, ts) == monsterTileX && TileIndex(npc.Y, ts) == monsterTileY
}

// monsterTile is the tile a monster sprite is drawn on (its visual position).
func (s *UnifiedSpriteRenderData) monsterTile(ts float64) (int, int) {
	return TileIndex(s.monsterRenderX, ts), TileIndex(s.monsterRenderY, ts)
}

// paintMonstersOverSceneryProps pulls each monster's paint key just ahead of
// every scenery prop on its tile. Its geometry stays at depthPerp.
func (r *Renderer) paintMonstersOverSceneryProps(sprites []UnifiedSpriteRenderData) {
	if len(r.sceneryPropFronts) == 0 {
		return
	}
	ts := float64(r.game.config.GetTileSize())
	for i := range sprites {
		s := &sprites[i]
		if s.spriteType != SpriteTypeMonster {
			continue
		}
		tx, ty := s.monsterTile(ts)
		key := s.depthPerp
		for _, p := range r.sceneryPropFronts {
			if p.depth-sceneryPropPaintGap < key && r.game.sceneryPropUnderMonster(p.npc, tx, ty) {
				key = p.depth - sceneryPropPaintGap
			}
		}
		s.paintAhead = s.depthPerp - key
	}
}

// Rendering, lighting and picking always switch representation together.
func (g *MMGame) usesPropModel(npc *character.NPC) bool {
	return npc.PropModel != nil && g.props3DEnabled()
}

func (g *MMGame) propPose(npc *character.NPC) propPose {
	m := cachedPropModel(*npc.PropModel)
	height, _ := config.ResolveSizeClassTiles(g.config.Graphics.SizeClasses, npc.SizeClass)
	p := g.propUseProgress(npc)
	angle := npc.PropModel.YawDegrees * math.Pi / 180
	return propPose{m, height / m.height, math.Cos(angle), math.Sin(angle), p}
}

func (g *MMGame) propUseProgress(npc *character.NPC) float64 {
	p := 0.0
	if npc.Visited {
		p = 1
		if npc.PropUseStarted > 0 {
			p = math.Max(0, math.Min(1, float64(g.frameCount-(npc.PropUseStarted-1))/float64(g.config.GetTPS())/npc.PropModel.UseSeconds))
		}
	}
	return mathutil.SmoothStep(p)
}

// One posed triangle stream serves both drawing and ray picking. A still
// pose takes its faces from a cached tree; a moving one is posed afresh.
func (pose propPose) eachFace(visit func(worldModelTriangle)) {
	if faces, ok := pose.restFaces(); ok {
		pose.faceTree(faces).eachFace(visit)
		return
	}
	pose.eachPosedFace(visit)
}

// eachFaceBackToFront visits the pose's faces and its flame's (eachFlameFace)
// far to near as seen from eye (modelEye), the order the painter draws them
// in; a still pose with a flame draws from the tree that holds both. While
// parts move, their faces, far to near among themselves, pass through each
// moving part's tree in turn, then the flame's, then the still faces' tree.
func (pose propPose) eachFaceBackToFront(eye worldModelPoint, visit func(worldModelTriangle)) {
	if faces, ok := pose.restFaces(); ok {
		if faces == propTreeUnopened && pose.lit() {
			faces = propTreeLit
		}
		pose.faceTree(faces).eachBackToFront(eye, visit)
		return
	}
	var moving []worldModelTriangle
	for i := range pose.model.parts {
		move, ok := pose.partTransform(&pose.model.parts[i])
		if !ok {
			continue
		}
		// The part's tree holds it scaled, unturned, unmoved.
		move.scale = 1
		for k, f := range moving {
			moving[k] = move.localFace(f)
		}
		var merged []worldModelTriangle
		pose.faceTree(propTreePart+i).eachBackToFrontAmong(move.toLocal(eye), moving, func(f worldModelTriangle) {
			merged = append(merged, move.face(f))
		})
		moving = merged
	}
	if pose.lit() {
		var merged []worldModelTriangle
		pose.faceTree(propTreeFlame).eachBackToFrontAmong(eye, moving, func(f worldModelTriangle) {
			merged = append(merged, f)
		})
		moving = merged
	}
	pose.faceTree(propTreeBase).eachBackToFrontAmong(eye, moving, visit)
}

// A model's face trees, by whose faces they hold: every face in the
// unopened or the spent pose, the faces that never move, the unopened pose's
// with its flame (drawn while it burns), the flame's alone, or one part's.
const (
	propTreeUnopened = iota
	propTreeSpent
	propTreeBase
	propTreeLit
	propTreeFlame
	propTreePart // plus the part's index
)

// propTreeKey names a face tree of a model. Pose trees hold their faces posed
// (scaled and turned); a part's tree holds the part scaled in model axes, so
// co and si stay zero.
type propTreeKey struct {
	faces         int
	scale, co, si float64
}

// propTreeSlot builds its tree once; the tree is published atomically, so a
// build can be watched from another goroutine without waiting on it.
type propTreeSlot struct {
	once sync.Once
	tree atomic.Pointer[worldFaceTree]
}

// restFaces is the tree a still pose draws from: every pose of a model
// without moving parts, and the unopened and spent poses of one with them.
func (pose propPose) restFaces() (int, bool) {
	switch {
	case len(pose.model.parts) == 0 || pose.progress == 0:
		return propTreeUnopened, true
	case pose.progress == 1:
		return propTreeSpent, true
	}
	return 0, false
}

// faceTrees lists every tree the pose can draw from.
func (pose propPose) faceTrees() []int {
	trees := []int{propTreeUnopened}
	if len(pose.model.flame) > 0 {
		trees = append(trees, propTreeLit)
	}
	if len(pose.model.parts) > 0 {
		trees = append(trees, propTreeSpent, propTreeBase)
		if len(pose.model.flame) > 0 {
			trees = append(trees, propTreeFlame)
		}
		for i := range pose.model.parts {
			trees = append(trees, propTreePart+i)
		}
	}
	return trees
}

// faceTree is one of the pose's face trees, built on first use; a build
// already running (prepareMapRenderPropTrees) is waited for.
func (pose propPose) faceTree(faces int) *worldFaceTree {
	key := propTreeKey{faces: faces, scale: pose.scale, co: pose.co, si: pose.si}
	if faces >= propTreePart {
		key.co, key.si = 0, 0
	}
	slot, ok := pose.model.trees.Load(key)
	if !ok {
		slot, _ = pose.model.trees.LoadOrStore(key, &propTreeSlot{})
	}
	s := slot.(*propTreeSlot)
	s.once.Do(func() {
		var list []worldModelTriangle
		collect := func(f worldModelTriangle) { list = append(list, f) }
		switch faces {
		case propTreeUnopened, propTreeSpent:
			still := pose
			still.progress = float64(faces - propTreeUnopened)
			still.eachPosedFace(collect)
		case propTreeBase:
			pose.eachPosedBaseFace(collect)
		case propTreeLit, propTreeFlame:
			still := pose
			still.progress = 0
			if faces == propTreeLit {
				still.eachPosedFace(collect)
			}
			still.eachFlameFace(collect)
		default:
			size := propTransform{turn: propTurn(1, 0), scale: pose.scale}
			for _, f := range pose.model.parts[faces-propTreePart].faces {
				collect(size.face(f))
			}
		}
		s.tree.Store(buildWorldFaceTree(list))
	})
	return s.tree.Load()
}

// modelEye is the camera in the units of a world model standing at x, y:
// tiles about that point, with the eye's height.
func (g *MMGame) modelEye(x, y float64) worldModelPoint {
	ts := g.config.GetTileSize()
	return worldModelPoint{(g.camera.X - x) / ts, (g.camera.Y - y) / ts, eyeHeightTiles}
}

// propTransform poses a model point: turned, scaled, then shifted.
type propTransform struct {
	turn  [3]worldModelPoint // rows of a rotation
	scale float64
	shift worldModelPoint
}

// propTurn is the turn about the vertical axis by the angle of cos co, sin si.
func propTurn(co, si float64) [3]worldModelPoint {
	return [3]worldModelPoint{{co, -si, 0}, {si, co, 0}, {0, 0, 1}}
}

func (t propTransform) vector(v worldModelPoint) worldModelPoint {
	r := t.turn
	return worldModelPoint{r[0].dot(v), r[1].dot(v), r[2].dot(v)}
}

func (t propTransform) point(p worldModelPoint) worldModelPoint {
	q := t.vector(p)
	return worldModelPoint{q.x*t.scale + t.shift.x, q.y*t.scale + t.shift.y, q.z*t.scale + t.shift.z}
}

// unturn is vector's inverse: the turn's transpose.
func (t propTransform) unturn(v worldModelPoint) worldModelPoint {
	r := t.turn
	return propTransform{turn: [3]worldModelPoint{{r[0].x, r[1].x, r[2].x}, {r[0].y, r[1].y, r[2].y}, {r[0].z, r[1].z, r[2].z}}}.vector(v)
}

// toLocal takes a posed point back to model units.
func (t propTransform) toLocal(p worldModelPoint) worldModelPoint {
	return t.unturn(worldModelPoint{(p.x - t.shift.x) / t.scale, (p.y - t.shift.y) / t.scale, (p.z - t.shift.z) / t.scale})
}

// localFace takes a posed face back to model units.
func (t propTransform) localFace(f worldModelTriangle) worldModelTriangle {
	for i, p := range f.points {
		f.points[i] = t.toLocal(p)
	}
	f.center = t.toLocal(f.center)
	f.normal = t.unturn(f.normal)
	return f
}

func (t propTransform) face(f worldModelTriangle) worldModelTriangle {
	for i, p := range f.points {
		f.points[i] = t.point(p)
	}
	f.center = t.point(f.center)
	f.normal = t.vector(f.normal)
	return f
}

func (pose propPose) eachPosedBaseFace(visit func(worldModelTriangle)) {
	still := propTransform{turn: propTurn(pose.co, pose.si), scale: pose.scale}
	for _, f := range pose.model.base {
		visit(still.face(f))
	}
}

func (pose propPose) eachPosedFace(visit func(worldModelTriangle)) {
	pose.eachPosedBaseFace(visit)
	for i := range pose.model.parts {
		part := &pose.model.parts[i]
		if move, ok := pose.partTransform(part); ok {
			for _, f := range part.faces {
				visit(move.face(f))
			}
		}
	}
}

// partTransform poses a moving part at the pose's progress; false once the
// part has left the scene.
func (pose propPose) partTransform(part *propPart) (propTransform, bool) {
	angle, dx, dy, dz := 0.0, 0.0, 0.0, 0.0
	if part.falling {
		if pose.progress >= .9 {
			return propTransform{}, false
		}
		t := math.Min(1, pose.progress/.82)
		fall := mathutil.SmoothStep((t - .25) / .75)
		angle = fall * .78
		dy = -propCrateFall * mathutil.SmoothStep(t/.65)
		// Slide across the short local Y axis, then tumble around X.
		// Both lower lids move during the same opening interval.
		floorCenter := part.size*(.5*math.Abs(math.Cos(angle))+.43*math.Abs(math.Sin(angle))) + .018
		dz = -math.Min(part.pivot.z-floorCenter, .95*fall*fall)
	} else {
		t := pose.progress
		slide := mathutil.SmoothStep(t / .35)
		lean := mathutil.SmoothStep((t - .35) / .65)
		angle = part.side * lean * math.Pi / 3
		dx = part.side * (part.size*.5*slide + part.size*.5*math.Cos(angle)*lean)
		finalZ := part.size*.5*math.Abs(math.Sin(angle)) + .027
		dz = (finalZ - part.pivot.z) * lean
	}
	co, si := math.Cos(part.yaw), math.Sin(part.yaw)
	ca, sa := math.Cos(angle), math.Sin(angle)
	// Into the part's own axes, tumble, slide, and back; then the pose's turn.
	turn := func(p worldModelPoint) worldModelPoint {
		p.x, p.y = p.x*co+p.y*si, -p.x*si+p.y*co
		if part.falling {
			p.y, p.z = p.y*ca-p.z*sa, p.y*sa+p.z*ca
		} else {
			p.x, p.z = p.x*ca+p.z*sa, -p.x*sa+p.z*ca
		}
		p.x, p.y = p.x*co-p.y*si, p.x*si+p.y*co
		return propTransform{turn: propTurn(pose.co, pose.si), scale: 1}.vector(p)
	}
	columns := [3]worldModelPoint{turn(worldModelPoint{1, 0, 0}), turn(worldModelPoint{0, 1, 0}), turn(worldModelPoint{0, 0, 1})}
	move := propTransform{scale: pose.scale}
	move.turn = [3]worldModelPoint{
		{columns[0].x, columns[1].x, columns[2].x},
		{columns[0].y, columns[1].y, columns[2].y},
		{columns[0].z, columns[1].z, columns[2].z},
	}
	// The pivot stays where it was, carried by the slide.
	slide := worldModelPoint{dx*co - dy*si, dx*si + dy*co, dz}
	rest := move.vector(part.pivot)
	carried := propTransform{turn: propTurn(pose.co, pose.si), scale: 1}.vector(worldModelPoint{part.pivot.x + slide.x, part.pivot.y + slide.y, part.pivot.z + slide.z})
	move.shift = worldModelPoint{(carried.x - rest.x) * pose.scale, (carried.y - rest.y) * pose.scale, (carried.z - rest.z) * pose.scale}
	return move, true
}

// propOutsideView reports a prop none of whose points can project onto the
// screen. x and z are its origin in camera space (cameraSpaceXY: the screen's
// edges lie at x = -z and x = z), reach its horizontal radius in world units.
// A point projects to x/z, with z never under the near plane's 1.
func propOutsideView(x, z, reach, halfFovTan float64) bool {
	far := max(z+reach, 1)
	side := reach / halfFovTan
	return x-side > far || x+side < -far
}

// Cache projected geometry only. The live NPC, hover range, ward, material
// clock and scene ordering are resolved again on every draw. Slot identities
// are by projection inputs, so an object entering the view can only cause a miss.
type propProjectionKey struct {
	modelPlacement
	pose       propPose
	panini     paniniProjection
	brightness float64
}

type projectedProp struct {
	key     propProjectionKey
	faces   []worldMeshFace
	bounds  hoverHaloFlat
	nearest float64
	ready   bool
}

// At most three lanes on the render pool. Only independent projections run
// there. Publication and all GPU calls stay in painter order.
const maxPropLanes = 3

type propProjectionJob struct {
	npc     *character.NPC
	key     propProjectionKey
	canCull bool
	visible bool
}

func (r *Renderer) collectPropModels() {
	g := r.game
	if g.world == nil {
		return
	}
	ts := g.config.GetTileSize()
	m := &r.worldMesh
	panini := g.widePaniniProjection()
	jobs := m.propJobs[:0]
	changed := 0
	for _, npc := range g.world.NPCs {
		if !g.usesPropModel(npc) || g.npcAbsent(npc) {
			continue
		}
		dist := math.Hypot(npc.X-g.camera.X, npc.Y-g.camera.Y)
		if dist > g.camera.ViewDist+ts {
			continue
		}
		ox, oz, ok := g.renderHelper.cameraSpaceXY(npc.X, npc.Y)
		if !ok {
			continue
		}
		pose := g.propPose(npc)
		// A whole-object extent test retains triangles crossing the near plane.
		if oz < -pose.scale*ts*1.5 {
			continue
		}
		// Wholly left or right of the view: every face would be dropped after
		// it was posed, lit and projected (projectTriangle).
		if propOutsideView(ox, oz, pose.model.reach*pose.scale*ts, g.cameraBasis().halfFovTan) {
			continue
		}
		brightness := r.calculateBrightnessWithTorchLight(npc.X, npc.Y, dist)

		b := r.placedModel(npc.X, npc.Y, ox, oz, ts)
		if len(jobs) == len(m.projectedProps) {
			// A slot past the count kept its face storage (see below).
			if len(jobs) < cap(m.projectedProps) {
				m.projectedProps = m.projectedProps[:len(jobs)+1]
			} else {
				m.projectedProps = append(m.projectedProps, projectedProp{})
			}
		}

		key := propProjectionKey{modelPlacement: b.modelPlacement, pose: pose, panini: panini, brightness: brightness}
		if m.projectedProps[len(jobs)].key != key {
			changed++
		}
		jobs = append(jobs, propProjectionJob{npc: npc, key: key, canCull: npc.ActiveWard() == nil})
	}
	// Props leaving view free their slots but not the face storage, which
	// the next prop to come into view projects into.
	for i := len(jobs); i < len(m.projectedProps); i++ {
		slot := &m.projectedProps[i]
		*slot = projectedProp{faces: slot.faces[:0]}
	}
	m.projectedProps = m.projectedProps[:len(jobs)]
	m.propJobs = jobs
	lanes := max(1, min(changed, maxPropLanes, runtime.GOMAXPROCS(0)))
	m.projectProps(g, lanes)
	for i, job := range jobs {
		npc, slot := job.npc, &m.projectedProps[i]
		// Keep the original front for same-tile actors even when walls
		// hide every fragment. Wards extend beyond their owner.
		if npcIsSceneryProp(npc) && !math.IsInf(slot.bounds.depth, 1) {
			r.sceneryPropFronts = append(r.sceneryPropFronts, sceneryPropFront{npc: npc, depth: slot.bounds.depth})
		}
		if !job.visible {
			continue
		}
		firstFace := len(m.faces)
		m.faces = append(m.faces, slot.faces...)
		// The face range feeds the hover rim, which outlines what the pointer
		// picks (the body and its flame), and a ward's motes.
		if last := len(m.faces); last > firstFace {
			m.props = append(m.props, propFaceRange{npc: npc, first: firstFace, last: last})
		}
	}
	// Do not retain NPCs after a map change.
	clear(jobs)
	m.propJobs = jobs[:0]
}

// propBehindWalls proves that the whole model fails the wall test in
// world_material.kage. Use the nearest possible vertex, never a centroid
// or a painter depth. Leave a border for raster and inverse projection
// rounding, and keep any model reaching above even one wall column.
func (g *MMGame) propBehindWalls(bounds hoverHaloFlat, nearest float64, panini paniniProjection) bool {
	w := g.worldWidth()
	if nearest <= worldModelNear || bounds.top < 1 || w <= 0 || len(g.depthBuffer) < w || len(g.wallTopBuffer) < w {
		return false
	}
	left, right, top := bounds.left, bounds.right, bounds.top
	if panini.distance != 0 {
		// Only use the strip error bound inside the view and below
		// the rasterizer's FOV limit (paniniKnotError).
		if left < 0 || right > float64(w) || panini.focal <= 0 || panini.center > panini.focal*math.Tan(86*math.Pi/180) {
			return false
		}
		x0, y0 := panini.presentedPoint(left, top)
		x1, y1 := panini.presentedPoint(right, top)
		// The highest displayed point is at an end or the centre. A
		// one-pixel border covers knot error and raster rounding. Map
		// back to all columns and the highest row the shader can read.
		y := min(y0, y1, panini.presentedY(max(left, min(right, panini.center)), top)) - 1
		left, right = panini.sourceColumns(max(0, x0-1), min(float64(w), x1+1))
		top = min(y, panini.sourceEdgeY(left, right, y))
	}
	// The wall texture rounds to 16 bits. Include its full depth step
	// and the fragment shader's comparison tolerance.
	slack := 1 + worldWallDepthScale(g.camera.ViewDist)/65535
	for x := max(0, int(math.Floor(left))-1); x <= min(w-1, int(math.Ceil(right))+1); x++ {
		if g.depthBuffer[x] <= 0 || !g.wallHides(x, nearest, slack, top-1) {
			return false
		}
	}
	return true
}

// All jobs read the same camera and wall buffers. Each lane owns its
// overlap grid and each job owns a separate, reusable face buffer.
func (m *worldMeshRenderer) projectProps(g *MMGame, lanes int) {
	m.laneGame, m.laneStride = g, max(1, lanes)
	defer func() { m.laneGame = nil }()
	if g.threading == nil || g.threading.ParallelRenderer == nil || lanes <= 1 {
		m.laneStride = 1
		m.RunLane(0)
		return
	}
	g.threading.ParallelRenderer.RunLanes(lanes, m)
}

// RunLane projects every laneStride-th job from lane (rendering.LaneWork).
func (m *worldMeshRenderer) RunLane(lane int) {
	for i := lane; i < len(m.propJobs); i += m.laneStride {
		job := &m.propJobs[i]
		slot := &m.projectedProps[i]
		job.visible = slot.project(m.laneGame, job.key, job.canCull, &m.overlap[lane])
	}
}

func (slot *projectedProp) project(g *MMGame, key propProjectionKey, canCull bool, scratch *worldOverlapScratch) bool {
	if slot.key != key {
		slot.key, slot.ready = key, false
		slot.faces = slot.faces[:0]
		b := worldModelBuilder{modelPlacement: key.modelPlacement, faces: &slot.faces, alpha: 1}
		b.projectProp(key.pose, key.brightness)
		slot.bounds, _, slot.nearest = propFaceBounds(slot.faces)
		slot.bounds.faces = nil
	}
	// Walls and wards can change while the model and camera stand still.
	if canCull && g.propBehindWalls(slot.bounds, slot.nearest, key.panini) {
		return false
	}
	if !slot.ready {
		scratch.order(slot.faces, worldOverlapView{key.view.width, key.view.height, key.panini})
		slot.ready = true
	}
	return true
}

func (b *worldModelBuilder) projectProp(pose propPose, brightness float64) {
	if pose.lit() {
		b.fireScale = pose.scale
		b.fireSeed = auraHash(int(b.x), int(b.y), 17, 31)
	}
	pose.eachFaceBackToFront(b.view.eye, func(f worldModelTriangle) {
		if worldVolume(f.material) {
			// A tree holds its flame lit; it fades as the fire burns down.
			f.alpha = pose.flameAlpha()
			b.projectTriangle(&f)
			return
		}
		if pose.model.charredWood && f.material == worldWood {
			for i := range f.rgb {
				f.rgb[i] = int(float64(f.rgb[i])*(1-pose.progress) + 32*pose.progress)
			}
		}
		if f.material == worldEmber {
			if pose.progress >= 1 {
				f.material = worldStone
				f.rgb = [3]int{55, 49, 43}
			} else {
				f.alpha = 1
				for i := range f.rgb {
					f.rgb[i] = int(float64(f.rgb[i]) * (1 - pose.progress))
				}
			}
		}
		if f.material != worldEmber {
			for i := range f.rgb {
				f.rgb[i] = int(math.Min(255, float64(f.rgb[i])*brightness))
			}
		}
		b.projectTriangle(&f)
	})
}

// lit reports a pose whose model has a flame still burning.
func (pose propPose) lit() bool {
	return len(pose.model.flame) > 0 && pose.progress < 1
}

// flameAlpha is how opaque the flame is: it fades as the fire burns down.
func (pose propPose) flameAlpha() float64 {
	return 1 - pose.progress
}

// Picking uses the same conservative volume as the flame shader. Clicking
// a visible tongue remains an interaction with its campfire, not empty space.
func (pose propPose) eachFlameFace(visit func(worldModelTriangle)) {
	if !pose.lit() {
		return
	}

	for _, f := range pose.model.flame {
		for i, p := range f.points {
			p = worldModelPoint{p.x * pose.scale, p.y * pose.scale, p.z * pose.scale}
			f.points[i] = p
			f.uv[i] = [2]float64{p.x, p.y}
		}
		f.center = worldModelPoint{f.center.x * pose.scale, f.center.y * pose.scale, f.center.z * pose.scale}
		f.alpha = pose.flameAlpha()
		visit(f)
	}
}

// The inverse of the production world projection. Intersection distance is
// perpendicular camera depth, matching wall columns, including low wall tops.
func (g *MMGame) propModelHitTest(npc *character.NPC, x, y int) bool {
	if x < 0 || x >= g.worldWidth() || y < 0 || y >= g.worldHeight() {
		return false
	}
	ts := g.config.GetTileSize()
	b := g.cameraBasis()
	rayX, rayY := standeeRayAtScreenX(float64(x)+.5, g.worldWidth(), b.dirX, b.dirY, b.planeX, b.planeY)
	ray := worldModelPoint{rayX, rayY, (g.viewHorizon() - float64(y) - .5) / g.viewFocal()}
	origin := g.modelEye(npc.X, npc.Y)
	nearest := math.Inf(1)
	testFace := func(f worldModelTriangle) {
		if t, ok := worldTriangleRay(origin, ray, f.points); ok && t < nearest {
			nearest = t
		}
	}
	pose := g.propPose(npc)
	pose.eachFace(testFace)
	pose.eachFlameFace(testFace)
	if math.IsInf(nearest, 1) {
		return false
	}
	if g.wallHides(x, nearest*ts, .07, float64(y)+.5) {
		return false
	}
	return true
}

func worldTriangleRay(origin, ray worldModelPoint, p [3]worldModelPoint) (float64, bool) {
	e1, e2 := p[1].minus(p[0]), p[2].minus(p[0])
	h := ray.cross(e2)
	det := e1.dot(h)
	if math.Abs(det) < 1e-9 {
		return 0, false
	}
	s := origin.minus(p[0])
	u := s.dot(h) / det
	if u < 0 || u > 1 {
		return 0, false
	}
	q := s.cross(e1)
	v := ray.dot(q) / det
	if v < 0 || u+v > 1 {
		return 0, false
	}
	t := e2.dot(q) / det
	return t, t > 0
}

func (r *Renderer) collectPropLights() {
	g := r.game
	if g.world == nil {
		return
	}
	for _, npc := range g.world.NPCs {
		if !g.usesPropModel(npc) || npc.PropModel.LightRadiusTiles <= 0 || g.npcAbsent(npc) {
			continue
		}
		radius := npc.PropModel.LightRadiusTiles * g.config.GetTileSize()
		if math.Hypot(npc.X-g.camera.X, npc.Y-g.camera.Y) > g.camera.ViewDist+radius {
			continue
		}
		intensity := npc.PropModel.LightIntensity * (1 - g.propUseProgress(npc))
		if intensity <= 0 {
			continue
		}
		clock := r.game.worldSeconds() + auraHash(int(npc.X), int(npc.Y), 7, 5)*11
		intensity *= .91 + .06*math.Sin(clock*4.7) + .03*math.Sin(clock*9.1)
		r.activeLights = append(r.activeLights, LightSource{X: npc.X, Y: npc.Y, Radius: radius, Intensity: intensity})
	}
}
