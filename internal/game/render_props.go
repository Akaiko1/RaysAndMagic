package game

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

type propPose struct {
	model                   *propModel
	scale, co, si, progress float64
	fired                   bool        // the model's effects run with its progress
	filled                  uint8       // the sockets that shine, a bit each: a receiver's elements, or a stand's well
	figure                  standFigure // what floats over a stand
	aim                     modelMotion // how a monster's parts stand
	flash, fade             float64     // the red of a fresh hit, and how much of a wreck is gone
}

// sceneryPropFront is the nearest painter depth of one drawn scenery prop: its
// sprite's depth, or that of its model's nearest face or of a figure over it.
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
		if s.spriteType != SpriteTypeMonster && s.spriteType != SpriteTypeDodge {
			continue
		}
		tx, ty := s.monsterTile(ts)
		key := s.depthPerp
		for _, p := range r.sceneryPropFronts {
			if p.depth-sceneryPropPaintGap < key && r.game.sceneryPropUnderMonster(p.npc, tx, ty) {
				key = p.depth - sceneryPropPaintGap
			}
		}
		s.paintAt(key)
	}
}

// Rendering, lighting and picking always switch representation together.
func (g *MMGame) usesPropModel(npc *character.NPC) bool {
	return npc.PropModel != nil && (npc.PropModel.AlwaysSolid() || g.props3DEnabled())
}

// drawsNPC is false for a pure interaction anchor (an invisible portal gate):
// it has no art, and its tile shows through instead.
func (g *MMGame) drawsNPC(npc *character.NPC) bool {
	return g.usesPropModel(npc) || normalizedAuthoredSpriteName(npc.Sprite) != ""
}

// propPose is the NPC's model as it stands now.
func (g *MMGame) propPose(npc *character.NPC) propPose {
	figure, stands := g.standFigureOf(npc)
	filled, _ := g.receiverElements(npc)
	return g.poseWith(npc, figure, stands, filled, cachedGemModel)
}

// poseWith is the NPC's model with a figure over it, if it stands for one, or
// with these bowls filled. A stand's stones are cut to the colour of its
// figure, and its well shines while the figure burns. build gives the model.
func (g *MMGame) poseWith(npc *character.NPC, figure standFigure, stands bool, filled uint8, build func(character.NPCPropModel, [3]int) *propModel) propPose {
	var gem [3]int
	if stands {
		gem = figure.tint()
		if figure.there && figure.power > 0 {
			filled = 1
		}
	}
	m := build(*npc.PropModel, gem)
	height, _ := config.ResolveSizeClassTiles(g.config.Graphics.SizeClasses, npc.SizeClass)
	angle := npc.PropModel.Yaw()
	if _, _, yaw, ok := g.doorwayOf(npc); ok {
		angle += yaw // a gate lies across its doorway
	}
	if npc.Site != nil && npc.Site.Kind == character.SiteDisguise {
		if d, ok := g.treeBesideNPC(npc); ok {
			angle = math.Atan2(float64(d[1]), float64(d[0])) + math.Pi/2 // the model leans north, this one on its bamboo
		}
	}
	progress := g.propUseProgress(npc)
	if m.switches {
		filled = 1 << int(progress)
	}
	return propPose{model: m, scale: height / m.height, co: math.Cos(angle), si: math.Sin(angle), progress: progress, filled: filled, figure: figure}
}

// deviceSwitched reports a device in its second state: an open gate, or the
// switch of a mechanism that has been thrown.
func (g *MMGame) deviceSwitched(npc *character.NPC) bool {
	if character.IsDoor(npc) {
		return g.npcDoorOpen(g.world, npc)
	}
	control := npc.AdventureControl()
	return control != "" && g.switchThrown(g.world, npc, control)
}

func (g *MMGame) propUseProgress(npc *character.NPC) float64 {
	p := 0.0
	if !npc.PropModel.UsedUp() {
		if g.deviceSwitched(npc) {
			p = 1
		}
		return p
	}
	if npc.Visited {
		p = 1
		if npc.PropUseStarted > 0 {
			p = math.Max(0, math.Min(1, float64(g.frameCount-(npc.PropUseStarted-1))/float64(g.config.GetTPS())/npc.PropModel.UseSeconds))
		}
	}
	return mathutil.SmoothStep(p)
}

// propLeaving reports a gathered prop still on its way off. A loaded game never
// shows one: only the use itself starts its motion.
func (g *MMGame) propLeaving(npc *character.NPC) bool {
	return npc.PropUseStarted > 0 && g.usesPropModel(npc) && g.propUseProgress(npc) < 1
}

// eachFaceBackToFront visits the pose's faces and its flame's (eachFlameFace)
// far to near as seen from eye (modelEye), the order the painter draws them
// in; a still pose with a flame draws from the tree that holds both. While
// parts move, their faces, far to near among themselves, pass through each
// moving part's tree in turn, then the flame's, then the still faces' tree;
// waves, listed far to near, pass with them.
func (pose propPose) eachFaceBackToFront(eye worldModelPoint, waves []worldModelTriangle, s *worldFaceMerge, visit func(*worldModelTriangle)) {
	if faces, ok := pose.restFaces(); ok {
		if faces == propTreeUnopened && pose.lit() {
			faces = propTreeLit
		}
		pose.faceTree(faces).eachBackToFrontAmong(eye, waves, s, visit)
		return
	}
	pose.eachMovingFaceBackToFront(eye, waves, s, visit)
}

// eachMovingFaceBackToFront is eachFaceBackToFront while parts move.
func (pose propPose) eachMovingFaceBackToFront(eye worldModelPoint, waves []worldModelTriangle, s *worldFaceMerge, visit func(*worldModelTriangle)) {
	s.moving = append(s.moving[:0], waves...)
	merge := func(tree *worldFaceTree, move propTransform) {
		s.merged = s.merged[:0]
		tree.eachBackToFrontAmong(move.toLocal(eye), s.moving, s, func(f *worldModelTriangle) {
			s.merged = append(s.merged, move.face(*f))
		})
		s.moving, s.merged = s.merged, s.moving
	}
	for _, part := range pose.placedParts(eye, s) {
		move := part.move
		// The part's tree holds it at the pose's scale, unturned, unmoved.
		move.scale /= pose.scale
		tree := pose.faceTree(pose.model.partTree(part.index))
		if pose.model.apart && !pose.model.isHousing(part.index) {
			localEye := move.toLocal(eye)
			tree.eachBackToFront(localEye, func(f *worldModelTriangle) {
				if _, hidden := f.facing(localEye); pose.model.housing && hidden {
					return
				}
				s.moving = append(s.moving, move.face(*f))
			})
			continue
		}
		for k, f := range s.moving {
			s.moving[k] = move.localFace(f)
		}
		merge(tree, move)
	}
	if pose.lit() {
		merge(pose.faceTree(propTreeFlame), propTransform{turn: propTurn(1, 0), scale: 1})
	}
	base := pose.faceTree(propTreeBase)
	if pose.aim.fit > 0 {
		// The still faces of a fitted model are the shade under all the others.
		stand := pose.grown(pose.aim.stand())
		stand.scale /= pose.scale // their tree has it already
		base.eachBackToFront(stand.toLocal(eye), func(f *worldModelTriangle) {
			shade := stand.face(*f)
			visit(&shade)
		})
		for i := range s.moving {
			visit(&s.moving[i])
		}
		return
	}
	base.eachBackToFrontAmong(eye, s.moving, s, visit)
}

// placedPart is a moving part still in the scene, posed; away is its pivot's
// squared distance from the eye.
type placedPart struct {
	index int
	move  propTransform
	away  float64
}

func (m *propModel) isHousing(index int) bool {
	return m.housing && index == len(m.parts)-1
}

// placedParts poses the model's moving parts in the order they are taken in:
// as authored, or the far ones first when they lie apart.
func (pose propPose) placedParts(eye worldModelPoint, s *worldFaceMerge) []placedPart {
	s.parts = s.parts[:0]
	for i := range pose.model.parts {
		part := &pose.model.parts[i]
		if move, ok := pose.partTransform(part); ok {
			d := move.point(part.pivot).minus(eye)
			s.parts = append(s.parts, placedPart{i, move, d.dot(d)})
		}
	}
	if pose.model.apart {
		parts := s.parts
		if len(parts) > 0 && pose.model.isHousing(parts[len(parts)-1].index) {
			parts = parts[:len(parts)-1]
		}
		slices.SortStableFunc(parts, func(a, b placedPart) int { return cmp.Compare(b.away, a.away) })
	}
	return s.parts
}

// partTree names the face tree of part i: its own, or the first part's that
// shares its body.
func (m *propModel) partTree(i int) int {
	for j := range i {
		if len(m.parts[j].faces) > 0 && len(m.parts[i].faces) > 0 && &m.parts[j].faces[0] == &m.parts[i].faces[0] {
			return propTreePart + j
		}
	}
	return propTreePart + i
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

// aims reports a monster model: its parts, all of them aimed, never come to rest.
func (m *propModel) aims() bool { return len(m.parts) > 0 && m.parts[0].aimed != nil }

// restFaces is the tree a still pose draws from: every pose of a model
// without moving parts, and the unopened and spent poses of one with them.
func (pose propPose) restFaces() (int, bool) {
	switch {
	case pose.model.aims():
		return 0, false
	case len(pose.model.parts) == 0 || pose.progress == 0:
		return propTreeUnopened, true
	case pose.model.settled > 0 && pose.progress >= pose.model.settled:
		return propTreeSpent, true
	}
	return 0, false
}

// faceTrees lists every tree the pose can draw from.
func (pose propPose) faceTrees() []int {
	var trees []int
	if !pose.model.aims() {
		trees = append(trees, propTreeUnopened)
	}
	if len(pose.model.flame) > 0 {
		trees = append(trees, propTreeLit)
	}
	if len(pose.model.parts) > 0 {
		if pose.model.settled > 0 {
			trees = append(trees, propTreeSpent)
		}
		trees = append(trees, propTreeBase)
		if len(pose.model.flame) > 0 {
			trees = append(trees, propTreeFlame)
		}
		for i := range pose.model.parts {
			if tree := pose.model.partTree(i); tree == propTreePart+i {
				trees = append(trees, tree)
			}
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
		s.tree.Store(buildWorldFaceTree(list, pose.model.faceStrip()))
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

// propRoll turns y towards z by the angle of cos co, sin si, about +x.
func propRoll(co, si float64) [3]worldModelPoint {
	return [3]worldModelPoint{{1, 0, 0}, {0, co, -si}, {0, si, co}}
}

// propPitch lowers +x by the angle of cos co, sin si, about the axis across it.
func propPitch(co, si float64) [3]worldModelPoint {
	return [3]worldModelPoint{{co, 0, si}, {0, 1, 0}, {-si, 0, co}}
}

func (t propTransform) vector(v worldModelPoint) worldModelPoint {
	r := t.turn
	return worldModelPoint{r[0].dot(v), r[1].dot(v), r[2].dot(v)}
}

func (t propTransform) point(p worldModelPoint) worldModelPoint {
	q := t.vector(p)
	return worldModelPoint{q.x*t.scale + t.shift.x, q.y*t.scale + t.shift.y, q.z*t.scale + t.shift.z}
}

// turnColumns is the rotation that takes the axes to these three.
func turnColumns(c [3]worldModelPoint) [3]worldModelPoint {
	return [3]worldModelPoint{{c[0].x, c[1].x, c[2].x}, {c[0].y, c[1].y, c[2].y}, {c[0].z, c[1].z, c[2].z}}
}

// unturn is vector's inverse: the turn's transpose.
func (t propTransform) unturn(v worldModelPoint) worldModelPoint {
	r := t.turn
	return propTransform{turn: turnColumns(r)}.vector(v)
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
	if f.rounded {
		for i, n := range f.round {
			f.round[i] = t.unturn(n)
		}
	}
	f.fit = f.fit.scaled(1 / t.scale)
	return f
}

func (t propTransform) face(f worldModelTriangle) worldModelTriangle {
	for i, p := range f.points {
		f.points[i] = t.point(p)
	}
	f.center = t.point(f.center)
	f.normal = t.vector(f.normal)
	if f.rounded {
		for i, n := range f.round {
			f.round[i] = t.vector(n)
		}
	}
	f.fit = f.fit.scaled(t.scale)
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
// part has left the scene. A part with its own motion moves in the
// model's space, then turns and scales with the pose; an aimed part takes only
// the scale, its turn is its aim.
func (pose propPose) partTransform(part *propPart) (propTransform, bool) {
	if part.aimed != nil {
		t, shows := part.aimed(pose.aim)
		return pose.grown(t), shows
	}
	if part.gone && pose.progress > 0 {
		return propTransform{}, false
	}
	t := part.pose(pose.progress)
	if t.scale == 0 {
		return propTransform{}, false
	}
	return t.then(propTransform{turn: propTurn(pose.co, pose.si), scale: pose.scale}), true
}

// grown is a motion in model units at the size of the pose.
func (pose propPose) grown(t propTransform) propTransform {
	t.scale *= pose.scale
	t.shift = worldModelPoint{t.shift.x * pose.scale, t.shift.y * pose.scale, t.shift.z * pose.scale}
	return t
}

// modelOutsideView is where a model standing at x, y lies in camera space
// (cameraSpaceXY), and whether none of it can show: it lies wholly behind the
// camera, or its reach wholly beside the view.
func (g *MMGame) modelOutsideView(x, y, behind, reach float64) (ox, oz float64, outside bool) {
	ox, oz, ok := g.renderHelper.cameraSpaceXY(x, y)
	return ox, oz, !ok || oz < -behind || propOutsideView(ox, oz, reach, g.cameraBasis().halfFovTan)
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
	key       propProjectionKey
	projected bool // faces are the key's; they wait until a wall lets the model show
	faces     []worldMeshFace
	body      layerBody // faces as a layered model draws them
	depth     float64   // where the painter puts a layered model
	bounds    hoverHaloFlat
	nearest   float64
	ready     bool
}

// At most three lanes on the render pool. Only independent projections run
// there. Publication and all GPU calls stay in painter order.
const maxPropLanes = 3

type propProjectionJob struct {
	modelOwner
	paint      *ebiten.Image
	fade       float64
	paintAhead float64 // how far before its own depth the body is painted
	key        propProjectionKey
	canCull    bool
	visible    bool
}

// shownBuild is the build of a model standing at x, y that the camera sees:
// its far one beyond farModelTiles. Drawing and picking both ask it.
func (g *MMGame) shownBuild(m *propModel, x, y float64) *propModel {
	if m.far != nil && math.Hypot(x-g.camera.X, y-g.camera.Y) > farModelTiles*g.config.GetTileSize() {
		return m.far
	}
	return m
}

// queueModel adds a placed model to the frame's projection jobs.
func (r *Renderer) queueModel(owner modelOwner, pose propPose, placement modelPlacement, brightness float64, canCull bool) *propProjectionJob {
	m := &r.worldMesh
	pose.model = r.game.shownBuild(pose.model, placement.x, placement.y)
	if npc := owner.npc; npc != nil && npc.PropModel != nil && npc.PropModel.Screens() {
		m.monitors.sprite = normalizedAuthoredSpriteName(npc.Sprite)
	}
	i := len(m.propJobs)
	if i == len(m.projectedProps) {
		// A slot past the count kept its face storage (collectPropModels).
		if i < cap(m.projectedProps) {
			m.projectedProps = m.projectedProps[:i+1]
		} else {
			m.projectedProps = append(m.projectedProps, projectedProp{})
		}
	}
	key := propProjectionKey{modelPlacement: placement, pose: pose, panini: r.game.widePaniniProjection(), brightness: brightness}
	if m.projectedProps[i].key != key {
		m.changedProps++
	}
	m.propJobs = append(m.propJobs, propProjectionJob{modelOwner: owner, key: key, canCull: canCull})
	if npc := owner.npc; npc != nil && npc.Type == character.NPCTypeSerpentPortal {
		m.propJobs[i].paint = r.game.sprites.GetSprite(normalizedAuthoredSpriteName(npc.Sprite))
	}
	return &m.propJobs[i]
}

// startPropModels queues the frame's props and the dressing at the feet of
// obstacles and starts their projection beside what is drawn before them. The
// lanes read the walls' depths, so those must be final, and the trees must be
// placed. collectPropModels takes the result; a frame that ends before it must
// still call joinProps.
func (r *Renderer) startPropModels() {
	g := r.game
	if g.world == nil {
		return
	}
	r.queueTerrainEdges()
	ts := g.config.GetTileSize()
	m := &r.worldMesh
	clear(m.propJobs) // of the props they point at
	m.propJobs, m.changedProps, m.propsQueued = m.propJobs[:0], 0, true
	m.monitors.sprite = ""
	clear(r.floatingShapes)
	r.floatingShapes = r.floatingShapes[:0]
	for _, npc := range g.world.NPCs {
		if !g.usesPropModel(npc) || g.npcAbsent(npc) {
			continue
		}
		dist := math.Hypot(npc.X-g.camera.X, npc.Y-g.camera.Y)
		if dist > g.camera.ViewDist+ts {
			continue
		}
		pose := g.propPose(npc)
		r.placeFloatingShapes(npc, pose)
		pose.figure = standFigure{} // the model itself does not change with it
		// A whole-object extent test retains triangles crossing the near
		// plane. Wholly beside the view, every face would be dropped after it
		// was posed, lit and projected (projectTriangle).
		reach := pose.model.reach * pose.scale * ts
		ox, oz, outside := g.modelOutsideView(npc.X, npc.Y, max(pose.scale*ts*1.5, reach), reach)
		if outside {
			continue
		}
		brightness := r.calculateBrightnessWithTorchLight(npc.X, npc.Y, dist)
		r.queueModel(modelOwner{npc: npc}, pose, r.placedModel(npc.X, npc.Y, ox, oz, ts).modelPlacement, brightness, npc.ActiveWard() == nil)
	}
	m.startProps(g, 0, propLanes(m.changedProps))
}

func (r *Renderer) collectPropModels() {
	g := r.game
	if g.world == nil {
		return
	}
	m := &r.worldMesh
	if !m.propsQueued {
		r.startPropModels()
	}
	m.joinProps()
	m.takeFootEdges()
	props := len(m.propJobs)
	for i, job := range m.propJobs {
		// A model that walls hide covers nobody, and one never projected has
		// no depth yet. A warded one is not culled: its motes reach past it.
		if depth := m.projectedProps[i].bounds.depth; job.visible && npcIsSceneryProp(job.npc) && !math.IsInf(depth, 1) {
			r.sceneryPropFronts = append(r.sceneryPropFronts, sceneryPropFront{npc: job.npc, depth: depth})
		}
	}
	for _, s := range r.floatingShapes {
		if !npcIsSceneryProp(s.npc) {
			continue
		}
		own := slices.IndexFunc(r.sceneryPropFronts, func(p sceneryPropFront) bool { return p.npc == s.npc })
		if own < 0 { // its model shows no face
			own = len(r.sceneryPropFronts)
			r.sceneryPropFronts = append(r.sceneryPropFronts, sceneryPropFront{npc: s.npc, depth: s.paint})
		}
		r.sceneryPropFronts[own].depth = min(r.sceneryPropFronts[own].depth, s.paint)
	}
	// A trap parts where the monster in it finally paints (bodyWithin). Traps
	// take the slots after the props: one laid or sprung leaves theirs.
	r.paintMonstersOverSceneryProps(r.unifiedSprites)
	changed := m.changedProps
	r.queueTraps()
	r.queueMonsterModels()
	jobs := m.propJobs
	// Props leaving view free their slots but not the face storage, which
	// the next prop to come into view projects into.
	for i := len(jobs); i < len(m.projectedProps); i++ {
		slot := &m.projectedProps[i]
		*slot = projectedProp{faces: slot.faces[:0], body: slot.body.emptied()}
	}
	m.projectedProps = m.projectedProps[:len(jobs)]
	m.projectProps(g, props, propLanes(m.changedProps-changed))
	// Of two faces level in depth the first paints first: a trap's lies under
	// the prop standing on it.
	add := func(i int) {
		job := &jobs[i]
		if !job.visible {
			return
		}
		firstFace, slot := len(m.faces), &m.projectedProps[i]
		slot.body.paint, slot.body.fade = job.paint, job.fade
		m.paintFaces(slot)
		if len(m.faces) > firstFace {
			m.faces[firstFace].depth -= job.paintAhead
		}
		// The face range feeds the hover rim, which outlines what the pointer
		// picks (the body and its flame), and a ward's motes.
		if last := len(m.faces); last > firstFace && job.modelOwner != (modelOwner{}) {
			m.props = append(m.props, propFaceRange{modelOwner: job.modelOwner, first: firstFace, last: last, faces: slot.faces})
		}
	}
	for i := props; i < len(jobs); i++ {
		add(i)
	}
	for i := range props {
		add(i)
	}
	// Do not retain their owners after a map change.
	clear(jobs)
	m.propJobs = jobs[:0]
}

// paintFaces adds a projected model to the faces the painter sorts: a layered
// one as one body, any other face by face.
func (m *worldMeshRenderer) paintFaces(slot *projectedProp) {
	if slot.key.pose.model.layered && len(slot.faces) > 0 {
		m.faces = append(m.faces, worldMeshFace{depth: slot.depth, layered: true, body: &slot.body})
		return
	}
	m.faces = append(m.faces, slot.faces...)
}

// queueTraps adds the armed traps and the ones still bursting.
func (r *Renderer) queueTraps() {
	g := r.game
	ts := g.config.GetTileSize()
	queue := func(key, mapKey string, tx, ty int, fired bool, progress float64) {
		def, ok := config.GetTrapDefinition(key)
		if !ok || !mapKeyOnCurrentWorld(mapKey) {
			return
		}
		x, y := TileCenterFromTile(tx, ty, ts)
		if math.Hypot(x-g.camera.X, y-g.camera.Y) > g.camera.ViewDist+2*ts {
			return
		}
		// Every trap and its burst fit within a tile of its centre.
		if ox, oz, outside := g.modelOutsideView(x, y, ts, ts); !outside {
			placement := r.placedModel(x, y, ox, oz, ts).modelPlacement
			placement.within = r.bodyWithin(ox, oz, ts/2)
			r.queueModel(modelOwner{}, trapPose(def, fired, progress), placement, 1, true)
		}
	}
	for _, t := range g.traps {
		queue(t.Key, t.MapKey, t.TileX, t.TileY, false, 0)
	}
	for _, t := range g.trapBursts {
		p := float64(g.frameCount-t.born) / float64(g.config.GetTPS()) / trapBurstSeconds
		if p >= 0 && p < 1 {
			queue(t.key, t.mapKey, t.tx, t.ty, true, p)
		}
	}
}

// bodyWithin is the painter depth of the body standing within reach of a model
// at x, z in camera space (cameraSpaceXY), zero without one: the one nearest
// its middle, an actor before the loot and the fallen at its feet. The
// frame's sprites are collected before its models.
func (r *Renderer) bodyWithin(x, z, reach float64) float64 {
	half, side := float64(r.game.worldWidth())/2, reach/r.game.cameraBasis().halfFovTan
	within, nearest, actor := 0., reach, false
	for i := range r.unifiedSprites {
		s := &r.unifiedSprites[i]
		stands := false
		switch s.spriteType {
		case SpriteTypeMonster:
			stands = true
		case SpriteTypeNPC:
			// A facade's slices carry the metrics of the whole building.
			if s.npc.GridSpanTiles >= 2 {
				continue
			}
			stands = npcIsPerson(s.npc)
		case SpriteTypeMonsterCorpse, SpriteTypeGroundContainer:
		default:
			continue
		}
		off := math.Abs(s.depthPerp - z)
		if off >= reach || math.Abs((s.screenXF/half-1)*s.depthPerp-x) >= side+s.sizeF/2/half*s.depthPerp {
			continue
		}
		if stands && !actor || stands == actor && off < nearest {
			within, nearest, actor = s.paintDepth(), off, stands
		}
	}
	return within
}

// propBehindWalls proves that the whole model fails the wall test in
// world_material.kageinc. Use the nearest possible vertex, never a centroid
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

// propLanes is how many lanes this many changed projections are worth.
func propLanes(changed int) int {
	return max(1, min(changed, maxPropLanes, runtime.GOMAXPROCS(0)))
}

// projectProps projects the jobs from first on and returns when all are done.
func (m *worldMeshRenderer) projectProps(g *MMGame, first, lanes int) {
	if lanes > 1 {
		m.startProps(g, first, lanes)
	} else {
		m.projectInline(g, first)
	}
	m.joinProps()
}

func (m *worldMeshRenderer) projectInline(g *MMGame, first int) {
	m.laneGame, m.laneRaster, m.laneFirst, m.laneStride = g, activeWorldRaster, first, 1
	defer func() { m.laneGame, m.laneRaster = nil, nil }()
	m.RunLane(0)
}

// startProps starts projecting the jobs from first on. All read the same
// camera and wall buffers. Each lane owns its scratch and each job owns a
// separate, reusable face buffer. One lane more takes the feet of obstacles.
func (m *worldMeshRenderer) startProps(g *MMGame, first, lanes int) {
	feet := 0
	if m.feet.queued && len(m.feet.jobs) > 0 {
		feet = 1
	}
	if first >= len(m.propJobs) {
		lanes = 0
	}
	if lanes+feet == 0 {
		return
	}
	if g.threading == nil || g.threading.ParallelRenderer == nil {
		m.projectInline(g, first)
		return
	}
	m.laneGame, m.laneRaster, m.laneFirst, m.laneStride = g, activeWorldRaster, first, lanes
	g.threading.ParallelRenderer.StartLanes(lanes+feet, m)
}

// joinProps waits for the lanes in progress, if there are any. The queue is
// taken with them.
func (m *worldMeshRenderer) joinProps() {
	m.propsQueued = false
	if g := m.laneGame; g != nil {
		defer func() { m.laneGame, m.laneRaster = nil, nil }()
		g.threading.ParallelRenderer.JoinLanes()
	}
}

// RunLane projects every laneStride-th job of its lane, or the feet of obstacles
// past those lanes (rendering.LaneWork).
func (m *worldMeshRenderer) RunLane(lane int) {
	if lane == m.laneStride {
		m.feet.project(m.laneRaster)
		return
	}
	for i := m.laneFirst + lane; i < len(m.propJobs); i += m.laneStride {
		job := &m.propJobs[i]
		slot := &m.projectedProps[i]
		job.visible = slot.project(m.laneGame, job.key, job.canCull, m.laneRaster, &m.lanes[lane])
	}
}

// propLane is one lane's reusable storage.
type propLane struct {
	overlap worldOverlapScratch
	merge   worldFaceMerge
	builder worldModelBuilder // its triangles hold a pose's effects
	raster  paniniRasterizer  // the frame's tables with this lane's scratch
	flat    []ebiten.Vertex   // a body's faces before they are bent, and
	corners []uint32          // the indices of that many corners in a row
}

// box is the view rectangle the model's reach and top keep it in, and its
// nearest depth; ok is false for one that comes up to the camera.
func (key *propProjectionKey) box() (flat hoverHaloFlat, nearest float64, ok bool) {
	size := key.pose.scale * key.ts
	reach, top := key.pose.model.reach*size, key.pose.model.top*size
	// Across the view it is measured in halves of the view (cameraSpaceXY).
	side := key.pose.model.reach * key.pose.scale * math.Hypot(key.axisX[0], key.axisY[0])
	x, z := key.origin[0], key.origin[1]
	nearest = z - reach
	if nearest <= worldModelNear {
		return flat, nearest, false
	}
	flat = hoverHaloFlat{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
	half := float64(key.view.width) * .5
	for _, far := range [2]float64{nearest, z + reach} {
		flat.left, flat.right = min(flat.left, half*(1+(x-side)/far)), max(flat.right, half*(1+(x+side)/far))
		flat.top = min(flat.top, key.view.horizon+key.view.focal*(eyeHeightTiles*key.ts-top)/far)
		flat.bottom = max(flat.bottom, key.view.horizon+key.view.focal*eyeHeightTiles*key.ts/far)
	}
	return flat, nearest, true
}

func (slot *projectedProp) project(g *MMGame, key propProjectionKey, canCull bool, raster *paniniRasterizer, lane *propLane) bool {
	if slot.key != key {
		slot.key, slot.projected, slot.ready = key, false, false
		slot.faces = slot.faces[:0]
	}
	if !slot.projected {
		if key.pose.model.layered && canCull {
			if bounds, nearest, ok := key.box(); ok && g.propBehindWalls(bounds, nearest, key.panini) {
				return false
			}
		}
		slot.projected = true
		b := &lane.builder
		b.place(key.modelPlacement, &slot.faces)
		b.projectProp(key.pose, key.brightness, &lane.merge)
		slot.depth = b.bodyDepth()
		slot.bounds, _, slot.nearest = propFaceBounds(slot.faces)
		slot.bounds.faces = nil
	}
	// Walls and wards can change while the model and camera stand still.
	if canCull && g.propBehindWalls(slot.bounds, slot.nearest, key.panini) {
		return false
	}
	if key.pose.model.layered {
		// The faces of a body painted as one share a depth and keep their tree's order.
		if !slot.ready || !slot.body.through(raster) {
			slot.body.build(slot.faces, raster, lane)
		}
	} else if !slot.ready {
		lane.overlap.order(slot.faces, worldOverlapView{key.view.width, key.view.height, key.panini})
	}
	slot.ready = true
	return true
}

// placeSeed sets apart the flames of models standing in different places.
func (b *worldModelBuilder) placeSeed() float64 { return auraHash(int(b.x), int(b.y), 17, 31) }

func (b *worldModelBuilder) projectProp(pose propPose, brightness float64, s *worldFaceMerge) {
	b.layered = pose.model.layered
	if pose.model.backdrop {
		b.behind = pose.model.reach * pose.scale * b.ts
	}
	if pose.fade > 0 {
		b.alpha = 1 - pose.fade
	}
	light := hitTint(brightness, pose.flash)
	scorch := 1 - .72*pose.aim.wreck // a wreck goes dark
	if pose.lit() {
		b.fireScale, b.fireSeed = pose.scale, b.placeSeed()
	}
	if pose.fired {
		// The whole mechanism fades over the last quarter of its burst.
		b.progress, b.alpha = pose.progress, min(1, (1-pose.progress)*4)
		if pose.model.waves != nil {
			pose.model.waves(b)
		}
	}
	pose.eachFaceBackToFront(b.view.eye, b.triangles, s, func(own *worldModelTriangle) {
		if _, hidden := own.facing(b.view.eye); hidden {
			return
		}
		f := *own
		if worldVolume(f.material) {
			// A tree holds its flame lit; it fades as the fire burns down.
			f.alpha = pose.flameAlpha()
			b.projectTriangle(&f)
			return
		}
		if pose.model.hearth {
			pose.burnt(&f)
		}
		if f.socket > 0 && pose.filled>>(f.socket-1)&1 == 0 {
			f.rgb = shadeRGB(f.rgb, float64(f.dark))
		}
		switch f.fit.look {
		case fitBell:
			f.fit.seed = tallyPulse(pose.aim.strike)
		case fitBellPaint:
			f.rgb = [3]int{255, 255, 255} // paint supplies albedo; send only the light
		}
		if scorch < 1 {
			f.rgb = shadeRGB(f.rgb, scorch)
		}
		if !f.selfLit() {
			for i, k := range light {
				f.rgb[i] = max(0, min(255, int(float64(f.rgb[i])*k)))
			}
			if pose.model.hearth {
				pose.fireGlow(&f)
			}
		}
		b.projectTriangle(&f)
	})
	if pose.fired && pose.model.plume != nil {
		pose.model.plume(b)
	}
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

// modelRay goes from the eye through a screen point, in the tiles of a model
// standing somewhere (modelEye): the inverse of the production world
// projection. nearest is where it first meets the model, in perpendicular
// camera depth as the wall columns are.
type modelRay struct {
	x, y                 int
	origin, dir, forward worldModelPoint
	nearest              float64
}

func (g *MMGame) modelRayTo(wx, wy float64, x, y int) modelRay {
	b := g.cameraBasis()
	dx, dy := standeeRayAtScreenX(float64(x)+.5, g.worldWidth(), b.dirX, b.dirY, b.planeX, b.planeY)
	return modelRay{x: x, y: y, origin: g.modelEye(wx, wy), nearest: math.Inf(1), forward: worldModelPoint{b.dirX, b.dirY, 0},
		dir: worldModelPoint{dx, dy, (g.viewHorizon() - float64(y) - .5) / g.viewFocal()}}
}

// passes reports a ray that comes within reach tiles of the model's axis.
func (m *modelRay) passes(reach float64) bool {
	return math.Abs(m.origin.x*m.dir.y-m.origin.y*m.dir.x) <= reach*math.Hypot(m.dir.x, m.dir.y)
}

// meet tries a face. The shade under a model is no part of it to point at.
func (m *modelRay) meet(f worldModelTriangle) {
	if f.material == worldShadow {
		return
	}
	if t, ok := worldTriangleRay(m.origin, m.dir, f.points); ok && t < m.nearest {
		m.nearest = t
	}
}

// meetPose tries the pose's faces. A moving part is tried in its own units,
// where its faces need no posing; the turned ray counts depth as before.
func (m *modelRay) meetPose(pose propPose) {
	if faces, ok := pose.restFaces(); ok {
		pose.faceTree(faces).eachFace(m.meet)
		return
	}
	pose.eachPosedBaseFace(m.meet)
	for i := range pose.model.parts {
		part := &pose.model.parts[i]
		move, ok := pose.partTransform(part)
		if !ok {
			continue
		}
		dir := move.unturn(m.dir)
		local := modelRay{origin: move.toLocal(m.origin), dir: worldModelPoint{dir.x / move.scale, dir.y / move.scale, dir.z / move.scale}, nearest: m.nearest}
		for _, f := range part.faces {
			local.meet(f)
		}
		m.nearest = local.nearest
	}
}

// modelRayDepth is the depth, in world units, at which the ray meets what it
// has been tried on, unless nothing or a wall is there first.
func (g *MMGame) modelRayDepth(m modelRay) (float64, bool) {
	depth := m.nearest * g.config.GetTileSize()
	return depth, !math.IsInf(depth, 1) && !g.wallHides(m.x, depth, worldWallDepthSlack, float64(m.y)+.5)
}

func (g *MMGame) propModelHitTest(npc *character.NPC, x, y int) bool {
	if x < 0 || x >= g.worldWidth() || y < 0 || y >= g.worldHeight() {
		return false
	}
	ray := g.modelRayTo(npc.X, npc.Y, x, y)
	pose := g.propPose(npc)
	pose.model = g.shownBuild(pose.model, npc.X, npc.Y)
	ray.meetPose(pose)
	pose.eachFlameFace(ray.meet)
	eachFloatingShape(npc, pose, func(s floatingShape) {
		if t, ok := s.hit(ray.origin, ray.dir, ray.forward); ok && t < ray.nearest {
			ray.nearest = t
		}
	})
	_, ok := g.modelRayDepth(ray)
	return ok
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
